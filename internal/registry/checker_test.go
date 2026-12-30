package registry

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestLookNeverWaitsAndAsksOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var asked, news atomic.Int32
		c := NewChecker(func(context.Context, string) (string, error) {
			asked.Add(1)
			time.Sleep(time.Second)
			return v2, nil
		}, func() { news.Add(1) })
		began := time.Now()
		for range 5 {
			if s := c.Look("x.io/app:1", []string{v1}); s != (Status{}) {
				t.Errorf("before the answer: %+v", s)
			}
		}
		done := c.Check("x.io/app:1", []string{v1})
		if time.Since(began) != 0 {
			t.Error("looking waited for the registry")
		}
		<-done
		synctest.Wait()
		if s := c.Look("x.io/app:1", []string{v1}); s.State != Available || s.Checked.IsZero() || asked.Load() != 1 || news.Load() != 1 {
			t.Errorf("got %+v after %d questions and %d updates", s, asked.Load(), news.Load())
		}
		// The same answer again is no news.
		<-c.Check("x.io/app:1", []string{v1})
		synctest.Wait()
		if asked.Load() != 2 || news.Load() != 1 {
			t.Errorf("%d questions, %d updates", asked.Load(), news.Load())
		}
	})
}

func TestAnswersAge(t *testing.T) {
	for _, tc := range []struct {
		err  error
		keep time.Duration
	}{{nil, keepAnswer}, {errors.New("down"), keepFailure}} {
		synctest.Test(t, func(t *testing.T) {
			var asked atomic.Int32
			c := NewChecker(func(context.Context, string) (string, error) { asked.Add(1); return v1, tc.err }, func() {})
			look := func(want int32) {
				t.Helper()
				c.Look("x.io/app:1", []string{v1})
				synctest.Wait()
				if asked.Load() != want {
					t.Errorf("%v: asked %d times, want %d", tc.err, asked.Load(), want)
				}
			}
			look(1)
			time.Sleep(tc.keep - time.Second)
			look(1)
			time.Sleep(time.Second)
			look(2)
		})
	}
}

// The registry moved on after the last check, and then the user pulled. The old
// answer is neither of the two images and must not count as an update.
func TestAPullOutdatesTheAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := v1
		c := NewChecker(func(context.Context, string) (string, error) { return now, nil }, func() {})
		<-c.Check("x.io/app:1", []string{v1})
		now = v2
		if s := c.Look("x.io/app:1", []string{v2}); s.State != "" {
			t.Errorf("right after the pull: %+v", s)
		}
		synctest.Wait()
		if s := c.Look("x.io/app:1", []string{v2}); s.State != Current {
			t.Errorf("once asked: %+v", s)
		}
	})
}

func TestStates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewChecker(func(_ context.Context, ref string) (string, error) {
			if ref == "bad" {
				return "", errors.New("x.io could not be reached")
			}
			return v2, nil
		}, func() {})
		// Podman keeps the digest of the index next to the platform's own.
		for _, tc := range []struct {
			ref   string
			local []string
			want  State
		}{{"a", []string{v1, v2}, Current}, {"a", []string{v1}, Available}, {"bad", []string{v1}, Unknown}, {"a", nil, Unknown}} {
			<-c.Check(tc.ref, tc.local)
			if s := c.Look(tc.ref, tc.local); s.State != tc.want || (s.Reason != "") != (tc.want == Unknown) {
				t.Errorf("%s %v: got %+v", tc.ref, tc.local, s)
			}
		}
	})
}

func TestLimits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var running, most atomic.Int32
		c := NewChecker(func(ctx context.Context, _ string) (string, error) {
			most.Store(max(most.Load(), running.Add(1)))
			defer running.Add(-1)
			<-ctx.Done() // a registry that never answers
			return "", errors.New("late")
		}, func() {})
		var all []<-chan struct{}
		for i := range 3 * atOnce {
			all = append(all, c.Check(string(rune('a'+i)), []string{v1}))
		}
		began := time.Now()
		for _, done := range all {
			<-done
		}
		if most.Load() != atOnce || time.Since(began) != 3*patience {
			t.Errorf("%d at once, done after %s", most.Load(), time.Since(began))
		}
		time.Sleep(forget + time.Second)
		<-c.Check("new", []string{v1})
		if len(c.known) != 1 {
			t.Errorf("still remembers %d images", len(c.known))
		}
	})
}
