package jobs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"
	"time"
)

func wait(t *testing.T, j *Job) (lines []string, info Info) {
	t.Helper()
	pos := 0
	for {
		more, next, info, changed := j.Next(pos)
		pos, lines = next, append(lines, more...)
		if info.State != Running {
			return lines, info
		}
		select {
		case <-changed:
		case <-time.After(5 * time.Second):
			t.Fatal("job did not finish")
		}
	}
}

func TestOneJobPerStack(t *testing.T) {
	m := NewManager(func() {})
	release := make(chan struct{})
	block := func(context.Context, *Job) error { <-release; return nil }
	j, err := m.Start("a", "pa", "pull", nil, block)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start("a", "pa", "pull", nil, block); !errors.Is(err, ErrBusy) {
		t.Errorf("same stack: got %v", err)
	}
	if _, err := m.Start("b", "pb", "pull", nil, block); err != nil {
		t.Errorf("other stack: got %v", err)
	}
	if _, err := m.Start("c", "pa", "pull", nil, block); !errors.Is(err, ErrBusy) {
		t.Errorf("same project from another folder: got %v", err)
	}
	close(release)
	wait(t, j)
	if _, err := m.Start("a", "pa", "pull", nil, block); err != nil {
		t.Errorf("after finishing: got %v", err)
	}
}

func TestOutputIsCleanAndComplete(t *testing.T) {
	m := NewManager(func() {})
	j, _ := m.Start("a", "pa", "pull", nil, func(_ context.Context, w *Job) error {
		io.WriteString(w, "one\ntw")
		io.WriteString(w, "o\n10%\r100%\r\n\x1b[32mgreen\x1b[0m\nlast")
		return errors.New("exit 1")
	})
	lines, info := wait(t, j)
	if want := []string{"one", "two", "100%", "green", "last"}; !slices.Equal(lines, want) {
		t.Errorf("got %q", lines)
	}
	if info.State != Failed || info.Error != "exit 1" {
		t.Errorf("got %+v", info)
	}
}

func TestLateReaderOfLongOutput(t *testing.T) {
	m := NewManager(func() {})
	j, _ := m.Start("a", "pa", "pull", nil, func(_ context.Context, w *Job) error {
		for i := range maxLines + 100 {
			fmt.Fprintln(w, i)
		}
		return nil
	})
	wait(t, j)
	lines, _, _, _ := j.Next(0)
	if len(lines) != maxLines || lines[0] != "100" {
		t.Errorf("got %d lines from %s", len(lines), lines[0])
	}
}

func TestProgressNeverGoesBackAndIsFullOnlyOnSuccess(t *testing.T) {
	for name, fail := range map[string]error{"succeeds": nil, "fails": errors.New("exit 1")} {
		m := NewManager(func() {})
		var seen []int
		j, _ := m.Start("a", "pa", "pull", nil, func(_ context.Context, j *Job) error {
			for _, percent := range []int{0, 40, 30, 100, 0} {
				_, _, _, more := j.Next(0)
				j.SetProgress(Progress{Phase: Pulling, Done: 1, Total: 2, Percent: percent})
				seen = append(seen, j.Info().Progress.Percent)
				select {
				case <-more:
				default:
					if n := len(seen); n < 2 || seen[n-1] != seen[n-2] {
						t.Errorf("%s: readers did not hear about %d", name, percent)
					}
				}
			}
			return fail
		})
		_, info := wait(t, j)
		if want := []int{0, 40, 40, 99, 99}; !slices.Equal(seen, want) {
			t.Errorf("%s: got %v", name, seen)
		}
		if want := map[bool]int{true: 100, false: 99}[fail == nil]; info.Progress.Percent != want {
			t.Errorf("%s: ended at %d", name, info.Progress.Percent)
		}
		j.SetProgress(Progress{Percent: 5})
		if *j.Info().Progress != *info.Progress {
			t.Errorf("%s: changed after the end", name)
		}
	}
}

func TestCancelAndShutdown(t *testing.T) {
	m := NewManager(func() {})
	untilDone := func(ctx context.Context, _ *Job) error { <-ctx.Done(); return ctx.Err() }
	j, _ := m.Start("a", "pa", "pull", nil, untilDone)
	m.Cancel("a")
	if _, info := wait(t, j); info.State != Canceled {
		t.Errorf("got %v", info.State)
	}
	j, _ = m.Start("b", "pb", "pull", nil, untilDone)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	m.Shutdown(ctx)
	if j.Info().State != Canceled {
		t.Error("shutdown left a job running")
	}
	if _, err := m.Start("c", "pc", "pull", nil, untilDone); err == nil {
		t.Error("started a job during shutdown")
	}
}

func TestAloneAndJobsKeepEachOtherOut(t *testing.T) {
	m := NewManager(func() {})
	release := make(chan struct{})
	job := func(context.Context, *Job) error { <-release; return nil }
	never := func(context.Context) error { t.Error("ran beside a job"); return nil }

	j, _ := m.Start("a", "docker/pa", "pull", nil, job)
	if err := m.Alone(never); !errors.Is(err, ErrRunning) {
		t.Errorf("while a job runs: got %v", err)
	}
	close(release)
	wait(t, j)

	failed := errors.New("no")
	err := m.Alone(func(context.Context) error {
		if _, err := m.Start("a", "docker/pa", "pull", nil, job); !errors.Is(err, ErrReserved) {
			t.Errorf("job meanwhile: got %v", err)
		}
		if err := m.Alone(never); !errors.Is(err, ErrReserved) {
			t.Errorf("second one meanwhile: got %v", err)
		}
		return failed
	})
	if err != failed {
		t.Errorf("got %v", err)
	}
	if j, err = m.Start("a", "docker/pa", "pull", nil, job); err != nil {
		t.Errorf("job afterwards: got %v", err)
	}
	wait(t, j)
}

func TestShutdownInterruptsAlone(t *testing.T) {
	m := NewManager(func() {})
	started, ended := make(chan struct{}), make(chan error)
	go func() {
		ended <- m.Alone(func(ctx context.Context) error { close(started); <-ctx.Done(); return ctx.Err() })
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	go m.Shutdown(ctx)
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
}
