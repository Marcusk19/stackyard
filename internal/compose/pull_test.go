package compose

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Marcusk19/stackyard/internal/jobs"
)

// step is a reported "done of total, percent".
type step struct{ done, total, percent int }

// replay feeds a recording from testdata to a pullLog in small pieces.
func replay(t *testing.T, file string, share float64) (log []string, steps []step) {
	t.Helper()
	b, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	l := newPullLog(&out, share, func(done, total, percent int) {
		if s := (step{done, total, percent}); len(steps) == 0 || steps[len(steps)-1] != s {
			steps = append(steps, s)
		}
	})
	for piece := range slices.Chunk(b, 50) {
		if n, err := l.Write(piece); n != len(piece) || err != nil {
			t.Fatal(n, err)
		}
	}
	l.flush()
	return strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n"), steps
}

func TestPullProgress(t *testing.T) {
	for _, tc := range []struct {
		file  string
		sized bool // the tool reports sizes
		last  step
	}{
		{"pull-5.8.1.txt", true, step{2, 2, 90}},
		{"pull-2.40.3.txt", true, step{2, 2, 90}},
		{"pull-2.29.0.txt", false, step{1, 1, 0}},
		{"pull-2.27.0.txt", false, step{2, 2, 0}},
		{"pull-2.27.0-podman.txt", false, step{2, 2, 0}},
		{"skip-5.8.1.txt", false, step{1, 1, 0}},
		{"bad-tag-5.8.1.txt", false, step{0, 2, 0}},
		{"bad-tag-2.40.3.txt", false, step{0, 2, 0}},
		{"bad-tag-2.27.0.txt", false, step{0, 2, 0}},
	} {
		t.Run(tc.file, func(t *testing.T) {
			log, steps := replay(t, tc.file, pullShare)
			if got := steps[len(steps)-1]; got != tc.last {
				t.Errorf("ended at %v, want %v", got, tc.last)
			}
			between := 0
			for _, s := range steps {
				if s.percent > 0 && s.percent < 90 {
					between++
				}
				if s.percent >= 90 && s.done < s.total {
					t.Errorf("%v is full too early", s)
				}
			}
			if tc.sized != (between > 3) {
				t.Errorf("%d steps between empty and full: %v", between, steps)
			}
			for _, line := range log {
				if strings.Contains(line, "{") || strings.Contains(line, `\u003e`) {
					t.Errorf("not for people: %s", line)
				}
			}
		})
	}
}

func TestPullLogReadsLikeCompose(t *testing.T) {
	const image = "public.ecr.aws/docker/library/httpd:2.4-alpine"
	log, _ := replay(t, "pull-5.8.1.txt", 1)
	var layer []string
	for _, line := range log {
		if strings.HasPrefix(line, " 6a2692df188f ") {
			layer = append(layer, line)
		}
	}
	want := []string{
		" 6a2692df188f Pulling fs layer", " 6a2692df188f Downloading 5.845MB", " 6a2692df188f Download complete",
		" 6a2692df188f Extracting", " 6a2692df188f Pull complete",
	}
	if !slices.Equal(layer, want) {
		t.Errorf("got %q", layer)
	}
	if log[0] != " Image "+image+" Pulling" || log[len(log)-1] != " Image "+image+" Pulled" {
		t.Errorf("from %q to %q", log[0], log[len(log)-1])
	}
}

func TestPullLogHasNoLinePerTick(t *testing.T) {
	var out strings.Builder
	l := newPullLog(&out, 1, func(int, int, int) {})
	fmt.Fprintln(l, `{"id":"Image a","status":"Working","text":"Pulling"}`)
	for n := range 1000 {
		fmt.Fprintf(l, `{"id":"l1","parent_id":"Image a","status":"Working","text":"Downloading","current":%d,"total":1000000}`+"\n", n*1000)
	}
	if want := " Image a Pulling\n l1 Downloading 1MB\n"; out.String() != want {
		t.Errorf("got %q", out.String())
	}
}

func TestPullLogKeepsErrorsAndOtherLines(t *testing.T) {
	const why = `failed to resolve reference "public.ecr.aws/docker/library/busybox:no-such-tag": public.ecr.aws/docker/library/busybox:no-such-tag: not found`
	for file, id := range map[string]string{"bad-tag-5.8.1.txt": "Image public.ecr.aws/docker/library/busybox:no-such-tag", "bad-tag-2.40.3.txt": "a", "bad-tag-2.27.0.txt": "a"} {
		log, _ := replay(t, file, 1)
		for _, want := range []string{" " + id + " Error " + why, "Error response from daemon: " + why} {
			if !slices.Contains(log, want) {
				t.Errorf("%s: no line %q in %q", file, want, log)
			}
		}
	}
	for in, want := range map[string]string{
		"$ docker compose pull":             "$ docker compose pull",
		"  indented, 10% {odd}  ":           "  indented, 10% {odd}  ",
		`{"some":"other tool"}`:             `{"some":"other tool"}`,
		`{"id":"cut off`:                    `{"id":"cut off`,
		`{"error":true,"message":"a\nb"}`:   "a\nb",
		`{"error":true}`:                    "",
		`{"id":"b","status":"Interrupted"}`: " b Interrupted",
		`{"level":"warning","msg":"The \"A\" variable is not set.","time":"2026-12-30T16:48:10Z"}`: `time="2026-12-30T16:48:10Z" level=warning msg="The \"A\" variable is not set."`,
	} {
		var out strings.Builder
		l := newPullLog(&out, 1, func(int, int, int) {})
		fmt.Fprintln(l, in)
		if strings.TrimSuffix(out.String(), "\n") != want {
			t.Errorf("%s: got %q", in, out.String())
		}
	}
}

func TestImageFraction(t *testing.T) {
	for name, tc := range map[string]struct {
		layers []layer
		want   float64
	}{
		"nothing known":                         {[]layer{{}, {}}, 0},
		"half of one":                           {[]layer{{size: 100, got: .5}}, .4},
		"weighed by size":                       {[]layer{{size: 900}, {size: 100, got: 1, unpacked: 1}}, .1},
		"unknown counts as the largest":         {[]layer{{size: 100, got: 1}, {}}, .4},
		"already here, never had a size":        {[]layer{{got: 1, unpacked: 1}, {size: 100, got: .5}}, .4},
		"all downloaded is not all of the work": {[]layer{{size: 5, got: 1}, {size: 5, got: 1}}, .8},
	} {
		i := image{layers: map[string]*layer{}}
		for n, l := range tc.layers {
			i.layers[fmt.Sprint(n)] = &l
		}
		if got := i.fraction(); got < tc.want-.001 || got > tc.want+.001 {
			t.Errorf("%s: got %.3f, want %.3f", name, got, tc.want)
		}
	}
}

func TestReportsJSON(t *testing.T) {
	for in, want := range map[string]bool{
		"Docker Compose version v2.27.0": false, "Docker Compose version 2.27.0+ds1-0ubuntu1": false, "Docker Compose version v2.28.1": false,
		"Docker Compose version v2.29.0": true, "Docker Compose version v5.8.1": true, "Docker Compose version dev": false,
	} {
		if got := reportsJSON(in); got != want {
			t.Errorf("%s: got %v", in, got)
		}
	}
}

func TestOnlyPullAsksForJSON(t *testing.T) {
	e := v2
	e.json = true
	want := []string{
		"docker compose --progress json --project-directory /s -f /s/compose.yaml pull --ignore-buildable",
		"docker compose --project-directory /s -f /s/compose.yaml up -d --remove-orphans",
	}
	if got := lines(t, e, Redeploy); !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

type recorder struct {
	strings.Builder
	steps []jobs.Progress
}

func (r *recorder) SetProgress(p jobs.Progress) { r.steps = append(r.steps, p) }

// Runs the commands with a stand-in for the compose tool.
func TestPerformReportsPhases(t *testing.T) {
	dir := t.TempDir()
	tool := dir + "/tool"
	os.WriteFile(tool, []byte("#!/bin/sh\ncase \"$*\" in\n*pull*) printf ' web Pulling \\n web Pulled \\n'; [ ! -e \"$0.bad\" ] || { printf ' web Error manifest unknown\\n db Error context canceled\\n'; exit 18; } ;;\n*) echo started ;;\nesac\n"), 0o755)
	e := Engine{cli: tool, compose: []string{tool}, v2: true}
	p := Project{Dir: dir, Root: dir}
	m := Model{Services: []Service{{Name: "db", Image: "postgres:17"}, {Name: "web", Image: "nginx:no-such-tag"}}}
	var out recorder
	run := func(a Action) ([]jobs.Progress, error) {
		out = recorder{}
		err := e.Perform(t.Context(), p, m, a, nil, &out)
		return slices.Compact(out.steps), err
	}
	pulls := []jobs.Progress{{Phase: jobs.Pulling}, {Phase: jobs.Pulling, Total: 1}, {Phase: jobs.Pulling, Done: 1, Total: 1}}
	if got, err := run(Pull); err != nil || !slices.Equal(got, pulls) {
		t.Errorf("pull: %+v, %v", got, err)
	}
	if got, err := run(Redeploy); err != nil || !slices.Equal(got, append(slices.Clone(pulls), jobs.Progress{Phase: jobs.Updating, Done: 1, Total: 1, Percent: 90})) {
		t.Errorf("redeploy: %+v, %v", got, err)
	}
	if got, err := run(Deploy); err != nil || got != nil {
		t.Errorf("deploy: %+v, %v", got, err)
	}
	os.WriteFile(tool+".bad", nil, 0o644)
	if got, err := run(Redeploy); err == nil || !slices.Equal(got, pulls) {
		t.Errorf("failed pull: %+v, %v", got, err)
	}
	if want := " db Error context canceled\nweb uses the image nginx:no-such-tag\n"; !strings.HasSuffix(out.String(), want) {
		t.Errorf("failed pull: %q", out.String())
	}
}
