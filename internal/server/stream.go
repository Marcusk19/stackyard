package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/Marcusk19/stackyard/internal/compose"
	"github.com/Marcusk19/stackyard/internal/jobs"
)

// feed tells open browser tabs that something changed. It carries no data:
// tabs fetch the state again, so there is one way to read it.
type feed struct {
	mu   sync.Mutex
	subs map[chan struct{}]bool
}

func newFeed() *feed { return &feed{subs: map[chan struct{}]bool{}} }

func (f *feed) publish() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for c := range f.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (f *feed) subscribe() (<-chan struct{}, func()) {
	c := make(chan struct{}, 1)
	f.mu.Lock()
	f.subs[c] = true
	f.mu.Unlock()
	return c, func() { f.mu.Lock(); delete(f.subs, c); f.mu.Unlock() }
}

func (f *feed) idle() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.subs) == 0
}

// Watch publishes to the feed when containers change, until ctx ends.
func (s *Server) Watch(ctx context.Context) {
	seen := map[string]bool{}
	for _, e := range s.engines {
		if !seen[e.CLI()] {
			seen[e.CLI()] = true
			go s.watchEngine(ctx, e)
		}
	}
}

func (s *Server) watchEngine(ctx context.Context, e compose.Engine) {
	poke := make(chan struct{}, 1)
	signal := func() {
		select {
		case poke <- struct{}{}:
		default:
		}
	}
	go func() {
		for ctx.Err() == nil {
			// Returns when the engine stops or cannot stream events. The
			// wait then doubles as slow polling.
			_ = e.Events(ctx, signal)
			signal()
			sleep(ctx, 5*time.Second)
		}
	}()
	last := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-poke:
		}
		if s.feed.idle() {
			continue
		}
		// Health checks make engines chatty, so only pass on real changes.
		if now := fingerprint(ctx, e); now != last {
			last = now
			s.feed.publish()
		}
		sleep(ctx, 700*time.Millisecond)
	}
}

func fingerprint(ctx context.Context, e compose.Engine) string {
	list, err := e.Containers(ctx)
	if err != nil {
		return "error: " + err.Error()
	}
	b, _ := json.Marshal(list)
	return string(b)
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// sse writes server-sent events. Writes are safe from several goroutines.
type sse struct {
	mu sync.Mutex
	w  http.ResponseWriter
	rc *http.ResponseController
}

func startSSE(w http.ResponseWriter) *sse {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	s := &sse{w: w, rc: http.NewResponseController(w)}
	w.WriteHeader(http.StatusOK)
	s.rc.Flush()
	return s
}

func (s *sse) send(event string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, b); err != nil {
		return err
	}
	return s.rc.Flush()
}

func (s *Server) streamEvents(w http.ResponseWriter, r *http.Request) error {
	changes, stop := s.feed.subscribe()
	defer stop()
	out := startSSE(w)
	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	for {
		event := "changed"
		select {
		case <-r.Context().Done():
			return nil
		case <-changes:
		case <-beat.C:
			event = "beat"
		}
		if out.send(event, nil) != nil {
			return nil
		}
	}
}

func (s *Server) streamJob(w http.ResponseWriter, r *http.Request) error {
	j := s.jobs.Latest(r.PathValue("id"))
	if j == nil {
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	out := startSSE(w)
	pos := 0
	for {
		lines, next, info, more := j.Next(pos)
		pos = next
		if out.send("output", map[string]any{"job": info, "lines": append([]string{}, lines...)}) != nil {
			return nil
		}
		if info.State != jobs.Running {
			return nil
		}
		select {
		case <-r.Context().Done():
			return nil
		case <-more:
			sleep(r.Context(), 50*time.Millisecond) // batch bursts of lines
		}
	}
}

func (s *Server) streamLogs(w http.ResponseWriter, r *http.Request) error {
	_, e, _, err := s.target(r)
	if err != nil {
		return err
	}
	// Only containers from compose projects, and never a flag in disguise.
	list, err := e.Containers(r.Context())
	if err != nil {
		return err
	}
	id := r.PathValue("container")
	found := false
	for _, c := range list {
		found = found || c.ID == id
	}
	if !found {
		return httpError{http.StatusNotFound, "that container no longer exists"}
	}
	out := startSSE(w)
	_ = e.Logs(r.Context(), id, &logWriter{out: out})
	return out.send("end", nil)
}

func (s *Server) streamStackLogs(w http.ResponseWriter, r *http.Request) error {
	_, e, p, err := s.target(r)
	if err != nil {
		return err
	}
	out := startSSE(w)
	_ = e.StackLogs(r.Context(), p, &logWriter{out: out})
	return out.send("end", nil)
}

// logWriter sends whole lines, so a character is never split across events.
type logWriter struct {
	out  *sse
	rest []byte
}

func (l *logWriter) Write(p []byte) (int, error) {
	l.rest = append(l.rest, p...)
	i := bytes.LastIndexByte(l.rest, '\n')
	if i < 0 {
		return len(p), nil
	}
	err := l.out.send("log", string(l.rest[:i+1]))
	l.rest = append([]byte(nil), l.rest[i+1:]...)
	return len(p), err
}
