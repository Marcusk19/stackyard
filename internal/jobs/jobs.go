// Package jobs runs stack actions in the background, one at a time per stack.
package jobs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"sync"
	"time"
)

var (
	ErrBusy     = errors.New("this stack already has a job running")
	ErrRunning  = errors.New("A stack job is running, and it may need images that no container uses yet. Try again when it is done.")
	ErrReserved = errors.New("Unused images are being removed. Try again when that is done.")
)

type State string

const (
	Running   State = "running"
	Succeeded State = "succeeded"
	Failed    State = "failed"
	Canceled  State = "canceled"
)

// Info describes a job at one moment.
type Info struct {
	ID       int        `json:"id"`
	Action   string     `json:"action"`
	Services []string   `json:"services"`
	State    State      `json:"state"`
	Error    string     `json:"error,omitempty"`
	Started  time.Time  `json:"started"`
	Finished *time.Time `json:"finished,omitempty"`
}

var errShutdown = errors.New("the server is shutting down")

const maxLines = 5000

// Job is one run. Readers follow it with Next, so a slow reader never loses lines.
type Job struct {
	mu      sync.Mutex
	info    Info
	lines   []string
	dropped int
	partial []byte
	changed chan struct{}
	cancel  context.CancelFunc
	project string
}

func (j *Job) Info() Info {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.info
}

// Next returns lines from position pos on, the next position, and a channel
// that closes when there is more to read.
func (j *Job) Next(pos int) (lines []string, next int, info Info, more <-chan struct{}) {
	j.mu.Lock()
	defer j.mu.Unlock()
	i := max(pos-j.dropped, 0)
	lines = append(lines, j.lines[min(i, len(j.lines)):]...)
	return lines, j.dropped + len(j.lines), j.info, j.changed
}

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

func (j *Job) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.partial = append(j.partial, p...)
	added := false
	for {
		i := bytes.IndexByte(j.partial, '\n')
		if i < 0 {
			break
		}
		j.addLine(j.partial[:i])
		j.partial = j.partial[i+1:]
		added = true
	}
	if added {
		j.wake()
	}
	return len(p), nil
}

func (j *Job) addLine(b []byte) {
	b = bytes.TrimRight(b, "\r")
	if i := bytes.LastIndexByte(b, '\r'); i >= 0 {
		b = b[i+1:]
	}
	j.lines = append(j.lines, ansi.ReplaceAllString(string(b), ""))
	if over := len(j.lines) - maxLines; over > 0 {
		j.lines = j.lines[over:]
		j.dropped += over
	}
}

func (j *Job) wake() {
	close(j.changed)
	j.changed = make(chan struct{})
}

func (j *Job) finish(err error, canceled bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.partial) > 0 {
		j.addLine(j.partial)
		j.partial = nil
	}
	now := time.Now()
	j.info.Finished = &now
	switch {
	case err == nil:
		j.info.State = Succeeded
	case canceled:
		j.info.State = Canceled
	default:
		j.info.State, j.info.Error = Failed, err.Error()
	}
	j.wake()
}

// Manager keeps the latest job of each stack.
type Manager struct {
	mu      sync.Mutex
	nextID  int
	jobs    map[string]*Job
	running sync.WaitGroup
	closed  bool
	onDone  func()
	alone   context.CancelFunc // set while Alone runs
}

// NewManager calls onDone after every job, so views can refresh.
func NewManager(onDone func()) *Manager {
	return &Manager{jobs: map[string]*Job{}, onDone: onDone}
}

// Start runs fn as the stack's job, or returns ErrBusy when the stack or
// another stack with the same engine project is already busy.
func (m *Manager) Start(stackID, project, action string, services []string, fn func(context.Context, io.Writer) error) (*Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, errShutdown
	}
	if m.alone != nil {
		return nil, ErrReserved
	}
	for id, j := range m.jobs {
		if (id == stackID || j.project == project) && j.Info().State == Running {
			return nil, ErrBusy
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.nextID++
	j := &Job{
		info:    Info{ID: m.nextID, Action: action, Services: services, State: Running, Started: time.Now()},
		changed: make(chan struct{}),
		cancel:  cancel,
		project: project,
	}
	m.jobs[stackID] = j
	m.running.Add(1)
	go func() {
		defer m.running.Done()
		defer cancel()
		err := fn(ctx, j)
		j.finish(err, ctx.Err() != nil)
		m.onDone()
	}()
	return j, nil
}

// Alone runs fn while no stack job runs, on any engine, since two command-line
// tools can lead to the same one. It fails at once instead of waiting.
func (m *Manager) Alone(fn func(context.Context) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errShutdown
	}
	if m.alone != nil {
		return ErrReserved
	}
	for _, j := range m.jobs {
		if j.Info().State == Running {
			return ErrRunning
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.alone = cancel
	m.running.Add(1)
	defer m.running.Done()
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.alone = nil }()
	return fn(ctx)
}

// Latest returns the stack's current or last job, or nil.
func (m *Manager) Latest(stackID string) *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.jobs[stackID]
}

// Cancel interrupts the stack's running job.
func (m *Manager) Cancel(stackID string) {
	if j := m.Latest(stackID); j != nil {
		j.cancel()
	}
}

// Shutdown lets running jobs finish until ctx ends, then interrupts them.
func (m *Manager) Shutdown(ctx context.Context) {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	done := make(chan struct{})
	go func() { m.running.Wait(); close(done) }()
	select {
	case <-done:
		return
	case <-ctx.Done():
	}
	m.mu.Lock()
	for _, j := range m.jobs {
		j.cancel()
	}
	if m.alone != nil {
		m.alone()
	}
	m.mu.Unlock()
	<-done
}
