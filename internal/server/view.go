package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Marcusk19/stackyard/internal/compose"
	"github.com/Marcusk19/stackyard/internal/jobs"
	"github.com/Marcusk19/stackyard/internal/registry"
	"github.com/Marcusk19/stackyard/internal/stack"
)

// Drift says how a service differs from its running containers.
type Drift string

const (
	DriftNone   Drift = ""
	DriftConfig Drift = "config" // the compose tool confirms the config changed
	DriftFile   Drift = "file"   // files are newer than the container; the tool cannot say more
)

type serviceView struct {
	compose.Service
	Containers []compose.Container `json:"containers"`
	Drift      Drift               `json:"drift"`
	NewImage   bool                `json:"newImage"`

	// Update says whether the registry has an image that this machine does not.
	// It is nil for a service without a tag to check, and in lists of stacks.
	Update *registry.Status `json:"update"`
}

type stackView struct {
	stack.Stack
	Name      string              `json:"name"`
	Root      string              `json:"root"`    // what ./ means in the compose files
	Visible   string              `json:"visible"` // the top folder of the host that we can see
	Status    string              `json:"status"`  // running, partial, stopped, down, invalid, outside, clash, unknown
	Running   int                 `json:"running"`
	Total     int                 `json:"total"`
	Pending   bool                `json:"pending"` // a deploy would change something
	Error     string              `json:"error"`
	Services  []serviceView       `json:"services"`
	Leftovers []compose.Container `json:"leftovers"` // containers the files no longer mention
	Job       *jobs.Info          `json:"job"`
}

func missingEngine(id string) string {
	if id == "podman-compose" {
		return "Stackyard no longer supports podman-compose. Choose another engine under \"Run with\"."
	}
	return id + " did not answer when Stackyard started. Install or start it, then restart Stackyard."
}

type snapshot struct {
	containers []compose.Container
	err        error
}

// snapshots asks each needed CLI for its containers once.
func (s *Server) snapshots(ctx context.Context, stacks []stack.Stack) map[string]snapshot {
	out := map[string]snapshot{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	seen := map[string]bool{}
	for _, st := range stacks {
		e, ok := s.engine(st.Engine)
		if !ok || seen[e.CLI()] {
			continue
		}
		seen[e.CLI()] = true
		wg.Add(1)
		go func() {
			defer wg.Done()
			list, err := e.Containers(ctx)
			mu.Lock()
			out[e.CLI()] = snapshot{list, err}
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func (s *Server) views(ctx context.Context, stacks []stack.Stack) []stackView {
	snaps := s.snapshots(ctx, stacks)
	out := make([]stackView, len(stacks))
	limit := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, st := range stacks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			limit <- struct{}{}
			defer func() { <-limit }()
			out[i] = s.view(ctx, st, snaps)
		}()
	}
	wg.Wait()
	return out
}

func (s *Server) view(ctx context.Context, st stack.Stack, snaps map[string]snapshot) stackView {
	v := stackView{Stack: st, Name: st.Project, Services: []serviceView{}, Leftovers: []compose.Container{}}
	if v.Name == "" {
		v.Name = filepath.Base(st.Dir)
	}
	p, err := project(st)
	v.Root, v.Visible = p.Root, "/"
	if s.boxed {
		// Everything else we see is our own container, not the host.
		v.Visible = p.Root
		if s.stacks != "" {
			v.Visible = filepath.Clean(s.stacks)
		}
	}
	if j := s.jobs.Latest(st.ID); j != nil {
		info := j.Info()
		v.Job = &info
	}
	if errors.Is(err, stack.ErrOutside) {
		v.Status, v.Error = "outside", err.Error()
		return v
	}
	e, ok := s.engine(st.Engine)
	if !ok {
		v.Status, v.Error = "unknown", missingEngine(st.Engine)
		return v
	}
	snap := snaps[e.CLI()]

	var model compose.Model
	if err == nil {
		model, err = e.Model(ctx, p)
	}
	if err != nil {
		v.Status, v.Error = "invalid", err.Error()
		if snap.err != nil { // some tools cannot even read files without their engine
			v.Status, v.Error = "unknown", snap.err.Error()
		}
		for _, c := range snap.containers {
			if c.Dir == p.Root && (st.Project == "" || c.Project == st.Project) {
				v.count(c)
				v.Leftovers = append(v.Leftovers, c)
			}
		}
		return v
	}
	v.Name = model.Name
	if dir := otherOwner(p.Root, model, snap.containers, s.boxed); dir != "" {
		v.Status, v.Error = "clash", clashMessage(model.Name, dir)
		return v
	}
	edited := newest(st)

	byService := map[string][]compose.Container{}
	for _, c := range snap.containers {
		if c.Project == model.Name {
			byService[c.Service] = append(byService[c.Service], c)
			v.count(c)
		}
	}
	deployed := v.Total > 0
	for _, svc := range model.Services {
		sv := serviceView{Service: svc, Containers: byService[svc.Name]}
		delete(byService, svc.Name)
		for _, c := range sv.Containers {
			sv.NewImage = sv.NewImage || c.NewImage
			if d := drift(svc, c, edited); d != DriftNone {
				sv.Drift = d
			}
		}
		if len(sv.Containers) == 0 {
			sv.Containers = []compose.Container{}
			if len(svc.Profiles) == 0 {
				v.Total++
				v.Pending = v.Pending || deployed
			}
		}
		v.Pending = v.Pending || sv.NewImage || sv.Drift != DriftNone
		v.Services = append(v.Services, sv)
	}
	for _, list := range byService {
		v.Leftovers = append(v.Leftovers, list...)
	}
	slices.SortFunc(v.Leftovers, func(a, b compose.Container) int { return strings.Compare(a.Name, b.Name) })

	switch {
	case snap.err != nil:
		v.Status, v.Error = "unknown", snap.err.Error()
		v.Pending = false
	case !deployed:
		v.Status = "down"
	case v.Running == 0:
		v.Status = "stopped"
	case v.Running < v.Total:
		v.Status = "partial"
	default:
		v.Status = "running"
	}
	return v
}

// addUpdates adds what is known about newer images. That can make the checker
// ask a registry, so it is only for a stack that someone opened.
func (s *Server) addUpdates(v *stackView) {
	for i := range v.Services {
		svc := &v.Services[i]
		if ref, digests := svc.Tag(svc.Containers); ref != "" {
			status := s.updates.Look(ref, digests)
			svc.Update = &status
		}
	}
}

// otherOwner returns the folder of another stack that already uses this
// project name. Engines tell projects apart by name only, so acting on one
// would replace or remove the other's containers. A folder that no longer
// exists does not count, since the stack was probably moved here. In a container
// that cannot be told from a folder that is not mounted, so there it counts.
func otherOwner(root string, m compose.Model, list []compose.Container, boxed bool) string {
	here, err := os.Stat(root)
	if err != nil {
		return ""
	}
	for _, c := range list {
		if c.Project != m.Name || c.Dir == "" || c.Dir == root {
			continue
		}
		there, err := os.Stat(c.Dir)
		if err == nil && !os.SameFile(here, there) || err != nil && boxed {
			return c.Dir
		}
	}
	return ""
}

func clashMessage(name, dir string) string {
	return fmt.Sprintf("The project name %q is already used by the containers of %s. Add a top-level \"name:\" with a different name to one of the two compose files.", name, dir)
}

// has reports whether a container, given by its full ID, belongs to this stack.
func (v stackView) has(id string) bool {
	match := func(c compose.Container) bool { return c.ID == id }
	return slices.ContainsFunc(v.Leftovers, match) ||
		slices.ContainsFunc(v.Services, func(s serviceView) bool { return slices.ContainsFunc(s.Containers, match) })
}

func (v *stackView) count(c compose.Container) {
	v.Total++
	if c.State == "running" && c.Health != "unhealthy" {
		v.Running++
	}
}

func drift(svc compose.Service, c compose.Container, edited time.Time) Drift {
	if svc.Refers {
		return DriftNone
	}
	if svc.Hash != "" && c.Hash != "" {
		if svc.Hash != c.Hash {
			return DriftConfig
		}
		return DriftNone
	}
	if edited.After(c.Created) {
		return DriftFile
	}
	return DriftNone
}

func newest(st stack.Stack) time.Time {
	var t time.Time
	files, _ := st.ReadFiles()
	for _, f := range files {
		if f.ModTime.After(t) {
			t = f.ModTime
		}
	}
	return t
}

// root is the folder a compose tool treats as the project's. It follows the first
// file, which COMPOSE_FILE can put in a subfolder. Stacks with pinned files were
// imported from running containers, whose folder is already the right one.
func root(st stack.Stack, files []string) string {
	if len(st.Files) == 0 && len(files) > 0 {
		return filepath.Dir(files[0])
	}
	return st.Dir
}

func project(st stack.Stack) (compose.Project, error) {
	files, err := st.ComposeFiles()
	return compose.Project{Dir: st.Dir, Root: root(st, files), Files: files, Name: st.Project}, err
}

type suggestion struct {
	Engine  string   `json:"engine"`
	Project string   `json:"project"`
	Dir     string   `json:"dir"`
	Files   []string `json:"files"`
}

// suggestions lists compose projects engines know about that are not registered.
func (s *Server) suggestions(ctx context.Context) []suggestion {
	known := s.registry.List()
	out := []suggestion{}
	done := map[string]bool{}
	for _, e := range s.engines {
		if done[e.CLI()] {
			continue
		}
		done[e.CLI()] = true
		list, err := e.Containers(ctx)
		if err != nil {
			continue
		}
		for _, c := range list {
			sg := suggestion{Engine: e.ID, Project: c.Project, Dir: c.Dir, Files: c.Files}
			same := func(o suggestion) bool { return o.Project == sg.Project && o.Dir == sg.Dir }
			registered := func(st stack.Stack) bool {
				p, _ := project(st)
				return (st.Dir == sg.Dir || p.Root == sg.Dir) && (st.Project == "" || st.Project == sg.Project)
			}
			if sg.Dir == "" || slices.ContainsFunc(out, same) || slices.ContainsFunc(known, registered) {
				continue
			}
			if _, err := s.registry.Bound(stack.Stack{Dir: sg.Dir, Files: sg.Files}).ReadFiles(); err != nil || !allExist(sg) {
				continue
			}
			out = append(out, sg)
		}
	}
	return out
}
