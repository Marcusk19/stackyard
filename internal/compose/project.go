package compose

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/Marcusk19/stackyard/internal/dotenv"
	"github.com/Marcusk19/stackyard/internal/jobs"
)

// Project is what a compose command needs to know about a stack.
type Project struct {
	Dir   string   // where commands run, and where .env is
	Root  string   // what relative paths and the default name are based on
	Files []string // absolute, in merge order
	Name  string   // only when it differs from what the tool would choose
}

// Service is one service after the compose tool resolved the files.
type Service struct {
	Name     string   `json:"name"`
	Image    string   `json:"image"`
	Build    bool     `json:"build"`
	Profiles []string `json:"profiles"`
	Hash     string   `json:"-"` // empty when the tool cannot report it

	// Refers is set when the service borrows from another one, such as its
	// network. Compose swaps those references for container IDs before it stamps
	// the hash, so the hash can never be compared.
	Refers bool `json:"-"`

	needs   []string // services started along with this one
	noPull  bool
	keeps   bool // a pull skips the image once it is here
	noStart bool
}

// Model is a resolved compose project.
type Model struct {
	Name     string
	Services []Service
}

func (e Engine) args(p Project, files []string, extra ...string) []string {
	a := slices.Clone(e.compose)
	if e.v2 {
		a = append(a, "--project-directory", p.Root)
	}
	if p.Name != "" {
		a = append(a, "-p", p.Name)
	}
	for _, f := range files {
		a = append(a, "-f", f)
	}
	return append(a, extra...)
}

// Model resolves the project, including services behind inactive profiles.
func (e Engine) Model(ctx context.Context, p Project) (Model, error) {
	flags := e.allProfiles(p)
	var (
		wg      sync.WaitGroup
		hashes  = map[string]string{}
		hashErr error
	)
	if e.v2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out []byte
			out, hashErr = output(ctx, p.Dir, nil, e.args(p, p.Files, append(flags, "config", "--hash", "*")...)...)
			for line := range strings.Lines(string(out)) {
				if f := strings.Fields(line); len(f) == 2 {
					hashes[f[0]] = f[1]
				}
			}
		}()
	}
	out, err := output(ctx, p.Dir, nil, e.args(p, p.Files, append(flags, "config")...)...)
	wg.Wait()
	if err != nil {
		return Model{}, err
	}
	if hashErr != nil {
		return Model{}, hashErr
	}

	var doc struct {
		Name     string
		Services map[string]struct {
			Image    string
			Build    any
			Profiles []string

			NetworkMode string `yaml:"network_mode"`
			Pid, Ipc    string
			VolumesFrom []any `yaml:"volumes_from"`

			DependsOn  yaml.Node `yaml:"depends_on"`
			Links      []string
			PullPolicy string `yaml:"pull_policy"`
			Scale      *int
			Deploy     struct{ Replicas *int }
		}
	}
	if err := yaml.Unmarshal(out, &doc); err != nil {
		return Model{}, fmt.Errorf("read resolved config: %w", err)
	}
	m := Model{Name: p.Name}
	if m.Name == "" {
		m.Name = doc.Name
	}
	if m.Name == "" {
		m.Name = defaultName(p.Dir, p.Root)
	}
	for name, s := range doc.Services {
		refers := func(v string) bool { return strings.HasPrefix(v, "service:") }
		zero := func(n *int) bool { return n != nil && *n == 0 }
		m.Services = append(m.Services, Service{
			Name: name, Image: s.Image, Build: s.Build != nil, Profiles: s.Profiles, Hash: hashes[name],
			Refers:  refers(s.NetworkMode) || refers(s.Pid) || refers(s.Ipc) || len(s.VolumesFrom) > 0,
			needs:   append(names(s.DependsOn), linked(s.Links)...),
			noPull:  s.PullPolicy == "never" || s.PullPolicy == "build",
			keeps:   e.v2 && (s.PullPolicy == "missing" || s.PullPolicy == "if_not_present") && !strings.HasSuffix(fullRef(s.Image), ":latest"),
			noStart: zero(s.Scale) || zero(s.Deploy.Replicas),
		})
	}
	slices.SortFunc(m.Services, func(a, b Service) int { return strings.Compare(a.Name, b.Name) })
	return m, nil
}

// names reads depends_on, which is either a list or a map.
func names(n yaml.Node) []string {
	var list []string
	if n.Kind == yaml.SequenceNode {
		_ = n.Decode(&list)
	}
	if n.Kind == yaml.MappingNode {
		for i := 0; i < len(n.Content); i += 2 {
			list = append(list, n.Content[i].Value)
		}
	}
	return list
}

func linked(links []string) []string {
	var list []string
	for _, l := range links {
		name, _, _ := strings.Cut(l, ":")
		list = append(list, name)
	}
	return list
}

// allProfiles returns flags that make every service visible.
func (e Engine) allProfiles(p Project) []string {
	if e.v2 {
		return []string{"--profile", "*"}
	}
	var flags []string
	for _, name := range profiles(p.Files) {
		flags = append(flags, "--profile", name)
	}
	return flags
}

// profiles lists the profile names used in the files themselves, because only
// Compose v2 understands a wildcard profile.
func profiles(files []string) []string {
	var names []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var doc struct {
			Services map[string]struct{ Profiles []string }
		}
		if yaml.Unmarshal(b, &doc) != nil {
			continue
		}
		for _, s := range doc.Services {
			names = append(names, s.Profiles...)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

var notNameChar = regexp.MustCompile(`[^-_a-z0-9]`)

// defaultName is for tools that do not report the name they chose.
func defaultName(dir, root string) string {
	if name, ok := dotenv.Lookup(dir, "COMPOSE_PROJECT_NAME"); ok && name != "" {
		return name
	}
	return notNameChar.ReplaceAllString(strings.ToLower(filepath.Base(root)), "")
}

// Check validates the project as if file already held content.
func (e Engine) Check(ctx context.Context, p Project, file, content string) error {
	files := slices.Clone(p.Files)
	if i := slices.Index(files, file); i >= 0 {
		files[i] = "-"
		dir := p.Dir
		if !e.v2 {
			dir = p.Root // without --project-directory, paths follow where it runs
		}
		_, err := output(ctx, dir, []byte(content), e.args(p, files, "config")...)
		return err
	}
	tmp, err := os.CreateTemp("", "stackyard-env-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := io.WriteString(tmp, content); err != nil {
		return err
	}
	_, err = output(ctx, p.Dir, nil, e.args(p, files, "--env-file", tmp.Name(), "config")...)
	return err
}

// Action is something a user can run on a stack.
type Action string

const (
	Deploy   Action = "deploy"   // apply the files, pulling only what is missing
	Pull     Action = "pull"     // fetch images, leave containers alone
	Redeploy Action = "redeploy" // fetch images, then apply
	Restart  Action = "restart"
	Stop     Action = "stop"
	Down     Action = "down"
	Cleanup  Action = "cleanup" // apply, and remove containers the files no longer mention
)

var serviceName = regexp.MustCompile(`^[a-zA-Z0-9_.][a-zA-Z0-9_.-]*$`)

// commands returns the compose command lines for an action, in order.
func (e Engine) commands(p Project, a Action, services []string) ([][]string, error) {
	if len(services) > 0 && (a == Down || a == Cleanup) {
		return nil, fmt.Errorf("%s applies to the whole stack", a)
	}
	for _, s := range services {
		if !serviceName.MatchString(s) {
			return nil, fmt.Errorf("%q is not a service name", s)
		}
	}
	// Without its profile a running service would survive stop and down, and
	// could not be addressed by name.
	var profile []string
	if len(services) > 0 || a == Stop || a == Down {
		profile = e.allProfiles(p)
	}
	cmd := func(args ...string) []string {
		return e.args(p, p.Files, slices.Concat(profile, args, services)...)
	}
	pull := cmd("pull", "--ignore-buildable")
	if e.json {
		pull = slices.Insert(pull, len(e.compose), "--progress", "json")
	}
	switch a {
	case Deploy:
		return [][]string{cmd("up", "-d")}, nil
	case Pull:
		if e.v2 {
			return [][]string{pull}, nil
		}
		return nil, nil // Perform pulls for these tools
	case Redeploy:
		if e.v2 {
			// A whole-stack redeploy makes what runs match the files.
			if len(services) == 0 {
				return [][]string{pull, cmd("up", "-d", "--remove-orphans")}, nil
			}
			return [][]string{pull, cmd("up", "-d")}, nil
		}
		// Other tools only recreate when the YAML changed, so a new image
		// would be downloaded and then never used.
		return [][]string{cmd("up", "-d", "--force-recreate")}, nil
	case Restart:
		return [][]string{cmd("restart")}, nil
	case Stop:
		return [][]string{cmd("stop")}, nil
	case Down:
		return [][]string{cmd("down", "--remove-orphans")}, nil
	case Cleanup:
		if e.v2 {
			return [][]string{cmd("up", "-d", "--remove-orphans")}, nil
		}
		return [][]string{cmd("up", "-d")}, nil // Perform removes for these tools
	}
	return nil, fmt.Errorf("unknown action %q", a)
}

// Validate reports whether Perform would accept the action.
func (e Engine) Validate(p Project, a Action, services []string) error {
	_, err := e.commands(p, a, services)
	return err
}

// Perform runs an action, streaming what it does to w.
func (e Engine) Perform(ctx context.Context, p Project, m Model, a Action, services []string, w Output) error {
	commands, err := e.commands(p, a, services)
	if err != nil {
		return err
	}
	pulls := a == Pull || a == Redeploy
	at := jobs.Progress{Phase: jobs.Pulling}
	pulled := func(done, total, percent int) {
		if pulls {
			at.Done, at.Total, at.Percent = done, total, percent
			w.SetProgress(at)
		}
	}
	pulled(0, 0, 0)
	ups := a == Deploy || a == Redeploy || a == Cleanup
	targets := m.targets(services)
	if !e.v2 && (ups || a == Pull) {
		// These tools may report success when a pull fails, or remove the old
		// containers before they find out. Get the images first, or stop here.
		if err := e.pullImages(ctx, p, targets, pulls, w, pulled); err != nil {
			return err
		}
	}
	var before []Container
	if !e.v2 && ups {
		if before, err = e.Containers(ctx); err != nil {
			return err
		}
		if a == Deploy && slices.ContainsFunc(before, func(c Container) bool {
			return c.Project == m.Name && c.NewImage && slices.ContainsFunc(targets, func(s Service) bool { return s.Name == c.Service })
		}) {
			commands, err = e.commands(p, Redeploy, services) // plain up would ignore the new image
			if err != nil {
				return err
			}
		}
	}
	if e.v2 && pulls {
		share := 1.0
		if a == Redeploy {
			share = pullShare
		}
		log := newPullLog(w, share, pulled)
		err := echo(ctx, p.Dir, log, commands[0])
		log.flush()
		if err != nil {
			// With Podman the error may leave out which image it is about.
			for _, s := range m.Services {
				if slices.Contains(log.failed, s.Name) {
					fmt.Fprintf(w, "%s uses the image %s\n", s.Name, s.Image)
				}
			}
			return err
		}
		commands = commands[1:]
	}
	if a == Redeploy {
		at.Phase, at.Percent = jobs.Updating, 100*pullShare
		w.SetProgress(at)
	}
	for _, args := range commands {
		if err := echo(ctx, p.Dir, w, args); err != nil {
			return err
		}
	}
	if !e.v2 && ups {
		if err := e.confirmStarted(ctx, m, targets, before); err != nil {
			return err
		}
	}
	if !e.v2 && (a == Cleanup || a == Redeploy && len(services) == 0) {
		// These tools may count services with an inactive profile as orphans.
		return e.removeOrphans(ctx, p, m, w)
	}
	return nil
}

func (e Engine) removeOrphans(ctx context.Context, p Project, m Model, w io.Writer) error {
	list, err := e.Containers(ctx)
	if err != nil {
		return err
	}
	args := []string{e.cli, "rm", "-f"}
	for _, c := range list {
		if c.Project == m.Name && !slices.ContainsFunc(m.Services, func(s Service) bool { return s.Name == c.Service }) {
			args = append(args, c.Name)
		}
	}
	if len(args) == 3 {
		return nil
	}
	return echo(ctx, p.Dir, w, args)
}

// targets are the services an action touches: the named ones, or all without a
// profile, and everything those need.
func (m Model) targets(names []string) []Service {
	if len(names) > 0 {
		names = slices.Clone(names)
		for i := 0; i < len(names); i++ {
			for _, s := range m.Services {
				for _, need := range s.needs {
					if s.Name == names[i] && !slices.Contains(names, need) {
						names = append(names, need)
					}
				}
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(m.Services), func(s Service) bool {
		if len(names) > 0 {
			return !slices.Contains(names, s.Name)
		}
		return len(s.Profiles) > 0
	})
}

func (e Engine) pullImages(ctx context.Context, p Project, targets []Service, always bool, w io.Writer, pulled func(done, total, percent int)) error {
	var refs []string
	for _, s := range targets {
		if s.Build || s.Image == "" || s.noPull {
			continue
		}
		ref, err := interpolate(s.Image, p.Dir)
		if err != nil {
			return fmt.Errorf("image of %s: %w", s.Name, err)
		}
		if !slices.Contains(refs, ref) {
			refs = append(refs, ref)
		}
	}
	local := map[string]localImage{}
	if !always {
		local = e.localImages(ctx, refs)
	}
	for i, ref := range refs {
		pulled(i, len(refs), 0)
		if local[fullRef(ref)].id != "" {
			continue
		}
		if err := echo(ctx, p.Dir, w, []string{e.cli, "pull", ref}); err != nil {
			return fmt.Errorf("could not pull %s, so no container was changed: %w", ref, err)
		}
	}
	pulled(len(refs), len(refs), 0)
	return nil
}

// confirmStarted checks the result, because these tools can fail and still exit
// with 0. A container that is not running must at least have run since before.
func (e Engine) confirmStarted(ctx context.Context, m Model, targets []Service, before []Container) error {
	list, err := e.Containers(ctx)
	if err != nil {
		return err
	}
	for _, s := range targets {
		if !s.noStart && !slices.ContainsFunc(list, func(c Container) bool {
			return c.Project == m.Name && c.Service == s.Name && started(c, before)
		}) {
			return fmt.Errorf("%s did not start, see the output", s.Name)
		}
	}
	return nil
}

func started(c Container, before []Container) bool {
	if c.State == "running" {
		return true
	}
	if slices.Contains([]string{"created", "configured", "initialized"}, c.State) {
		return false
	}
	return !slices.ContainsFunc(before, func(o Container) bool { return o.ID == c.ID && o.Started.Equal(c.Started) })
}

func echo(ctx context.Context, dir string, w io.Writer, args []string) error {
	fmt.Fprintf(w, "$ %s\n", strings.Join(args, " "))
	return Run(ctx, dir, w, args)
}

// Run executes one command line, streaming its output to w.
func Run(ctx context.Context, dir string, w io.Writer, args []string) error {
	cmd := command(ctx, dir, args...)
	cmd.Stdout, cmd.Stderr = w, w
	return cmd.Run()
}
