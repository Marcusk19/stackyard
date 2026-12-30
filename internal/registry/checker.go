package registry

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	keepAnswer  = 6 * time.Hour
	keepFailure = 15 * time.Minute
	forget      = 24 * time.Hour
	atOnce      = 6
	patience    = 20 * time.Second
)

type State string

const (
	Current   State = "current"
	Available State = "available" // the registry has another image under the tag
	Unknown   State = "unknown"   // could not check, and Reason says why
)

// Status is what is known about one image tag. The zero value means that
// nobody has asked yet.
type Status struct {
	State   State     `json:"state"`
	Reason  string    `json:"reason,omitempty"`
	Checked time.Time `json:"checked,omitzero"`
}

// Checker remembers what registries said. It asks only about images that
// someone looks at.
type Checker struct {
	ask     func(ctx context.Context, ref string) (string, error)
	changed func()
	now     func() time.Time
	slots   chan struct{}

	mu    sync.Mutex
	known map[string]*entry
}

type entry struct {
	status Status
	asking chan struct{} // closes when the running check ends, nil without one
}

// NewChecker calls changed when a check in the background finds something new.
func NewChecker(ask func(ctx context.Context, ref string) (string, error), changed func()) *Checker {
	return &Checker{ask: ask, changed: changed, now: time.Now, slots: make(chan struct{}, atOnce), known: map[string]*entry{}}
}

// Look returns what is known without waiting, and asks the registry when that
// is nothing or too old. local are the digests of the image on this machine.
func (c *Checker) Look(ref string, local []string) Status {
	if len(local) == 0 {
		return Status{State: Unknown, Reason: "the image on this machine did not come from a registry"}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entry(ref, local)
	keep := keepAnswer
	if e.status.State == Unknown {
		keep = keepFailure
	}
	if c.now().Sub(e.status.Checked) >= keep {
		c.start(e, ref, local)
	}
	return e.status
}

// Check asks the registry now. The channel closes when the answer is in.
func (c *Checker) Check(ref string, local []string) <-chan struct{} {
	if len(local) == 0 {
		done := make(chan struct{})
		close(done)
		return done
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.start(c.entry(ref, local), ref, local)
}

// entry finds an answer by the local image as well as the tag. After a pull
// the old answer may be older than the new image, so it must not count.
func (c *Checker) entry(ref string, local []string) *entry {
	key := ref + " " + strings.Join(local, " ")
	e := c.known[key]
	if e == nil {
		for k, old := range c.known {
			if old.asking == nil && c.now().Sub(old.status.Checked) > forget {
				delete(c.known, k)
			}
		}
		e = &entry{}
		c.known[key] = e
	}
	return e
}

func (c *Checker) start(e *entry, ref string, local []string) <-chan struct{} {
	if e.asking != nil {
		return e.asking
	}
	done := make(chan struct{})
	e.asking = done
	go func() {
		c.slots <- struct{}{}
		ctx, cancel := context.WithTimeout(context.Background(), patience)
		digest, err := c.ask(ctx, ref)
		cancel()
		<-c.slots

		s := Status{State: Available}
		if err != nil {
			s = Status{State: Unknown, Reason: err.Error()}
		} else if slices.Contains(local, digest) {
			s.State = Current
		}
		c.mu.Lock()
		news := s.State != e.status.State || s.Reason != e.status.Reason
		s.Checked = c.now()
		e.status, e.asking = s, nil
		c.mu.Unlock()
		close(done)
		if news {
			c.changed()
		}
	}()
	return done
}
