package compose

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Marcusk19/stackyard/internal/jobs"
)

// Output receives what an action prints. Pulls and redeploys also report how
// far they got.
type Output interface {
	io.Writer
	SetProgress(jobs.Progress)
}

// pullShare is how much of a redeploy's bar the pull fills.
const pullShare = 0.9

var versionNumber = regexp.MustCompile(`version v?(\d+)\.(\d+)`)

// reportsJSON reads the output of "compose version". Before 2.29 Compose
// refuses "--progress json" and pulls nothing.
func reportsJSON(version string) bool {
	m := versionNumber.FindStringSubmatch(version)
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return major > 2 || major == 2 && minor >= 29
}

// event is one line of "--progress json". Compose 5 puts a state in Status and
// the rest in Details. Compose 2 has no Details and puts the rest in Status.
type event struct {
	ID      string
	Parent  string `json:"parent_id"` // the image of a layer. Compose 2.29 leaves it out
	Text    string
	Status  string
	Details string
	Current int64
	Total   int64
	Error   bool // the last line of a failure, without a Message after a cancel
	Message string
	Level   string // a warning from Compose itself, with Msg and Time
	Msg     string
	Time    string
}

var drawnBar = regexp.MustCompile(`^\[[=> ]*\]\s*`)

func parseEvent(line string) (event, bool) {
	var e event
	if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &e) != nil || !e.Error && e.ID+e.Msg == "" {
		return event{}, false
	}
	if e.Status != "" && !slices.Contains([]string{"Working", "Done", "Warning", "Error"}, e.Status) {
		e.Details = drawnBar.ReplaceAllString(e.Status, "")
	}
	return e, true
}

// String words the event the way Compose does without "--progress json".
func (e event) String() string {
	if e.Error {
		return e.Message
	}
	if e.Msg != "" {
		return fmt.Sprintf("time=%q level=%s msg=%q", e.Time, e.Level, e.Msg)
	}
	details := e.Details
	switch {
	case e.Text == "Downloading" && e.Total > 0:
		details = size(e.Total)
	case e.Text == "Downloading":
		details = details[strings.LastIndex(details, "/")+1:]
	case e.Text == "Extracting", details == "0B": // seconds, or nothing
		details = ""
	}
	return " " + strings.Join(strings.Fields(e.ID+" "+e.Text+" "+details), " ")
}

func size(n int64) string {
	f, units := float64(n), []string{"B", "kB", "MB", "GB", "TB"}
	for f >= 1000 && len(units) > 1 {
		f, units = f/1000, units[1:]
	}
	return fmt.Sprintf("%.4g%s", f, units[0])
}

// layer holds how much of a layer was downloaded and unpacked, from 0 to 1.
type layer struct {
	size          int64 // 0 while unknown
	got, unpacked float64
}

type image struct {
	done   bool
	layers map[string]*layer
}

// fraction says how much of the image is here. A layer whose size is not known
// yet counts as the largest one, so the bar is late rather than early.
func (i *image) fraction() float64 {
	if i.done {
		return 1
	}
	var largest int64
	for _, l := range i.layers {
		largest = max(largest, l.size)
	}
	var here, all float64
	for _, l := range i.layers {
		s := l.size
		if s == 0 && l.got < 1 {
			s = largest
		}
		all += float64(s)
		here += float64(s) * (0.8*l.got + 0.2*l.unpacked)
	}
	if all == 0 {
		return 0
	}
	return here / all
}

// pullLog reads what "compose pull" prints, with or without "--progress json".
// It passes on lines for people and keeps count.
type pullLog struct {
	out    io.Writer
	report func(done, total, percent int)
	share  float64

	rest   []byte
	said   map[string]string // the last text of each image and layer
	images map[string]*image
	failed []string // services or images the tool blamed
}

func newPullLog(out io.Writer, share float64, report func(done, total, percent int)) *pullLog {
	return &pullLog{out: out, share: share, report: report, said: map[string]string{}, images: map[string]*image{}}
}

func (l *pullLog) Write(p []byte) (int, error) {
	l.rest = append(l.rest, p...)
	for {
		line, rest, found := bytes.Cut(l.rest, []byte("\n"))
		if !found {
			return len(p), nil
		}
		l.rest = rest
		if err := l.line(string(line)); err != nil {
			return len(p), err
		}
	}
}

// flush handles a last line without a line break.
func (l *pullLog) flush() {
	if len(l.rest) > 0 {
		_ = l.line(string(l.rest))
		l.rest = nil
	}
}

var (
	plainImage = regexp.MustCompile(`^ (.+) (Pulling|Pulled)\s*$`)
	plainError = regexp.MustCompile(`^ (\S+) (Error) (.+)$`)
)

func (l *pullLog) line(line string) error {
	e, isEvent := parseEvent(line)
	if isEvent {
		line = e.String()
	} else if m := plainImage.FindStringSubmatch(line); m != nil {
		e = event{ID: m[1], Text: m[2]}
	} else if m := plainError.FindStringSubmatch(line); m != nil {
		e = event{ID: m[1], Text: m[2], Details: m[3]}
	}
	l.track(e)
	l.count()
	if isEvent && e.ID != "" {
		// Downloads repeat the same text many times a second.
		key, text := e.Parent+"\n"+e.ID, e.Text
		if text == "" {
			text = e.Details
		}
		if l.said[key] == text {
			return nil
		}
		l.said[key] = text
	}
	if isEvent && line == "" {
		return nil
	}
	_, err := io.WriteString(l.out, line+"\n")
	return err
}

func (l *pullLog) track(e event) {
	if e.Parent == "" {
		// Compose 5 may say "Skipped" about an image it then pulls for another
		// service, so only these two count.
		switch i := l.images[e.ID]; {
		case e.Text == "Pulling" && i == nil:
			l.images[e.ID] = &image{layers: map[string]*layer{}}
		case e.Text == "Pulled" && i != nil:
			i.done = true
		case e.Text == "Error" && !strings.Contains(e.Details, "context canceled"): // another one failed first
			l.failed = append(l.failed, e.ID)
		}
		return
	}
	i := l.images[e.Parent]
	if i == nil {
		return
	}
	y := i.layers[e.ID]
	if y == nil {
		y = &layer{}
		i.layers[e.ID] = y
	}
	part := 0.0
	if e.Total > 0 {
		part = min(max(float64(e.Current)/float64(e.Total), 0), 1)
	}
	switch e.Text {
	case "Downloading":
		y.size, y.got = max(e.Total, 0), part
	case "Download complete":
		y.got = 1
	case "Extracting":
		y.got, y.unpacked = 1, part
	case "Pull complete", "Already exists":
		y.got, y.unpacked = 1, 1
	}
}

func (l *pullLog) count() {
	done, sum, sized := 0, 0.0, false
	for _, i := range l.images {
		if i.done {
			done++
		}
		sum += i.fraction()
		for _, y := range i.layers {
			sized = sized || y.size > 0
		}
	}
	percent := 0
	if sized {
		percent = int(100 * l.share * sum / float64(len(l.images)))
	}
	l.report(done, len(l.images), percent)
}
