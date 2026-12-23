package compose

import (
	"bytes"
	"context"
	"io"
	"slices"
	"sync"
)

// Logs streams a container's recent and new log lines to w until ctx ends.
func (e Engine) Logs(ctx context.Context, containerID string, w io.Writer) error {
	return Run(ctx, "", w, []string{e.cli, "logs", "-f", "--tail", "300", containerID})
}

// StackLogs streams the log lines of every container in the project, each
// starting with its service.
func (e Engine) StackLogs(ctx context.Context, p Project, w io.Writer) error {
	if e.v2 {
		return Run(ctx, p.Dir, w, e.args(p, p.Files, append(e.allProfiles(p), "logs", "-f", "--tail", "100")...))
	}
	// podman-compose cannot follow several containers on a remote engine.
	m, err := e.Model(ctx, p)
	if err != nil {
		return err
	}
	list, err := e.Containers(ctx)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(c Container) bool { return c.Project != m.Name })
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, c := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = e.Logs(ctx, c.ID, &prefixer{mu: &mu, w: w, prefix: c.Service + " | "})
		}()
	}
	wg.Wait()
	return nil
}

// prefixer writes whole lines with a prefix. Writers that share mu may run at once.
type prefixer struct {
	mu     *sync.Mutex
	w      io.Writer
	prefix string
	rest   []byte
}

func (p *prefixer) Write(b []byte) (int, error) {
	p.rest = append(p.rest, b...)
	i := bytes.LastIndexByte(p.rest, '\n')
	if i < 0 {
		return len(b), nil
	}
	var out []byte
	for line := range bytes.Lines(p.rest[:i+1]) {
		out = append(append(out, p.prefix...), line...)
	}
	p.rest = append([]byte(nil), p.rest[i+1:]...)
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err := p.w.Write(out)
	return len(b), err
}
