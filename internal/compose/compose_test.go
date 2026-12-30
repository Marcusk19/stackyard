package compose

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	v2      = Engine{ID: "docker", cli: "docker", compose: []string{"docker", "compose"}, v2: true}
	generic = Engine{ID: "nerdctl", cli: "nerdctl", compose: []string{"nerdctl", "compose"}}
	proj    = Project{Dir: "/s", Root: "/s", Files: []string{"/s/compose.yaml"}}
)

func lines(t *testing.T, e Engine, a Action, services ...string) []string {
	t.Helper()
	cmds, err := e.commands(proj, a, services)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range cmds {
		out = append(out, strings.Join(c, " "))
	}
	return out
}

func TestRedeployCommands(t *testing.T) {
	want := []string{
		"docker compose --project-directory /s -f /s/compose.yaml --profile * pull --ignore-buildable web",
		"docker compose --project-directory /s -f /s/compose.yaml --profile * up -d web",
	}
	if got := lines(t, v2, Redeploy, "web"); !slices.Equal(got, want) {
		t.Errorf("v2: %q", got)
	}
	// Other tools may ignore a new image unless told to recreate.
	want = []string{"nerdctl compose -f /s/compose.yaml up -d --force-recreate web"}
	if got := lines(t, generic, Redeploy, "web"); !slices.Equal(got, want) {
		t.Errorf("generic: %q", got)
	}
}

func TestCommandsRejectBadInput(t *testing.T) {
	for _, services := range [][]string{{"--volumes"}, {"-v"}, {"a b"}, {""}} {
		if _, err := v2.commands(proj, Deploy, services); err == nil {
			t.Errorf("%q was accepted", services)
		}
	}
	if _, err := v2.commands(proj, Down, []string{"web"}); err == nil {
		t.Error("down with a service was accepted")
	}
	if _, err := v2.commands(proj, "rm", nil); err == nil {
		t.Error("unknown action was accepted")
	}
}

func TestFullRef(t *testing.T) {
	for in, want := range map[string]string{
		"nginx":                     "docker.io/library/nginx:latest",
		"nginx:1":                   "docker.io/library/nginx:1",
		"docker.io/nginx:1":         "docker.io/library/nginx:1",
		"docker.io/library/nginx:1": "docker.io/library/nginx:1",
		"me/app":                    "docker.io/me/app:latest",
		"localhost/app":             "localhost/app:latest",
		"reg:5000/a/b":              "reg:5000/a/b:latest",
		"nginx@sha256:ab":           "docker.io/library/nginx@sha256:ab",
	} {
		if got := fullRef(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestDefaultName(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My App")
	os.Mkdir(dir, 0o755)
	if got := defaultName(dir, dir); got != "myapp" {
		t.Errorf("got %q", got)
	}
	os.WriteFile(filepath.Join(dir, ".env"), []byte("A=1\nCOMPOSE_PROJECT_NAME=\"shop\"\n"), 0o600)
	if got := defaultName(dir, dir); got != "shop" {
		t.Errorf("got %q", got)
	}
}

func TestStopAndDownReachProfileServices(t *testing.T) {
	file := filepath.Join(t.TempDir(), "compose.yaml")
	os.WriteFile(file, []byte("services: {a: {image: x}, b: {image: x, profiles: [tools]}}"), 0o644)
	p := Project{Dir: "/s", Root: "/s", Files: []string{file}}
	for a, want := range map[Action]bool{Stop: true, Down: true, Deploy: false, Redeploy: false} {
		cmds, _ := generic.commands(p, a, nil)
		if got := slices.Contains(cmds[len(cmds)-1], "tools"); got != want {
			t.Errorf("%s: profile passed = %v", a, got)
		}
	}
}

func TestInterpolate(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".env"), []byte("SY_TAG=1.2\nSY_EMPTY=\n"), 0o600)
	for in, want := range map[string]string{
		"a:$SY_TAG": "a:1.2", "a:${SY_TAG}": "a:1.2", "a:${SY_NO:-3}": "a:3", "a:${SY_EMPTY:-3}": "a:3", "a:${SY_EMPTY-3}": "a:",
		"a${SY_TAG:+-x}": "a-x", "a$$b": "a$b", "a:${SY_TAG:?need}": "a:1.2",
	} {
		if got, err := interpolate(in, dir); err != nil || got != want {
			t.Errorf("%s: got %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"a:${SY_NO:?need it}", "a:${SY_NO:-${SY_TAG}}"} {
		if got, err := interpolate(in, dir); err == nil {
			t.Errorf("%s: got %q, want an error", in, got)
		}
	}
}

func TestTargetsIncludeDependencies(t *testing.T) {
	m := Model{Services: []Service{{Name: "app", needs: []string{"db"}}, {Name: "db", needs: []string{"init"}}, {Name: "init"}, {Name: "other"}, {Name: "tool", Profiles: []string{"t"}}}}
	for _, tc := range []struct{ in, want []string }{
		{[]string{"app"}, []string{"app", "db", "init"}}, {[]string{"tool"}, []string{"tool"}}, {nil, []string{"app", "db", "init", "other"}},
	} {
		var got []string
		for _, s := range m.targets(tc.in) {
			got = append(got, s.Name)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%v: got %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestStarted(t *testing.T) {
	now := time.Now()
	old := []Container{{ID: "a", Started: now}}
	for name, tc := range map[string]struct {
		c    Container
		want bool
	}{
		"running":               {Container{ID: "a", State: "running", Started: now}, true},
		"still exited":          {Container{ID: "a", State: "exited", Started: now}, false},
		"ran again and exited":  {Container{ID: "a", State: "exited", Started: now.Add(1)}, true},
		"new one-shot finished": {Container{ID: "b", State: "exited", Started: now}, true},
		"never started":         {Container{ID: "b", State: "created"}, false},
	} {
		if got := started(tc.c, old); got != tc.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestOnlyWholeStackRedeployRemovesOrphans(t *testing.T) {
	for _, tc := range []struct {
		a        Action
		services []string
		want     bool
	}{{Redeploy, nil, true}, {Redeploy, []string{"web"}, false}, {Deploy, nil, false}} {
		got := strings.Contains(strings.Join(lines(t, v2, tc.a, tc.services...), "\n"), "--remove-orphans")
		if got != tc.want {
			t.Errorf("%s %v: got %v", tc.a, tc.services, got)
		}
	}
}

// Runs the listing in a local shell, through a stand-in for the engine's CLI.
func TestFolders(t *testing.T) {
	bin, dir := t.TempDir(), t.TempDir()
	cli := filepath.Join(bin, "engine")
	os.WriteFile(cli, []byte("#!/bin/sh\n[ \"$2\" = bare ] && { echo 'sh: not found' >&2; exit 127; }\nshift 2\nexec \"$@\"\n"), 0o755)
	odd := "$(touch hacked) 'x'\nb"
	for _, n := range []string{"plain", odd, ".hidden"} {
		os.Mkdir(filepath.Join(dir, n), 0o755)
	}
	os.WriteFile(filepath.Join(dir, "file"), nil, 0o644)
	os.Mkdir(filepath.Join(dir, "plain", "$(touch inner)"), 0o755)
	e := Engine{cli: cli}
	if got, err := e.Folders(t.Context(), "id", dir); err != nil || !slices.Equal(got, []string{odd, "plain"}) {
		t.Errorf("got %q, %v", got, err)
	}
	if got, err := e.Folders(t.Context(), "id", filepath.Join(dir, "plain", "$(touch inner)")); err != nil || len(got) != 0 {
		t.Errorf("empty folder: got %q, %v", got, err)
	}
	if _, err := e.Folders(t.Context(), "id", dir+"/nope"); err != ErrNoFolder {
		t.Errorf("missing folder: %v", err)
	}
	if _, err := e.Folders(t.Context(), "bare", dir); err != ErrNoShell {
		t.Errorf("no shell: %v", err)
	}
}

func TestTag(t *testing.T) {
	const a, b = "sha256:aa", "sha256:bb"
	for name, tc := range map[string]struct {
		svc     Service
		image   string // what the container was made from
		digests []string
		ref     string
		want    []string
	}{
		"docker":                 {Service{Image: "nginx"}, "nginx", []string{"nginx@" + a}, "docker.io/library/nginx:latest", []string{a}},
		"podman, both digests":   {Service{Image: "nginx:1"}, "docker.io/library/nginx:1", []string{"docker.io/library/nginx@" + b, "docker.io/library/nginx@" + a}, "docker.io/library/nginx:1", []string{a, b}},
		"other name, same image": {Service{Image: "ghcr.io/me/app"}, "ghcr.io/me/app", []string{"nginx@" + a}, "ghcr.io/me/app:latest", nil},
		"port in the name":       {Service{Image: "localhost:5000/app"}, "localhost:5000/app:latest", []string{"localhost:5000/app@" + a}, "localhost:5000/app:latest", []string{a}},
		"built":                  {Service{Image: "app", Build: true}, "app", []string{"app@" + a}, "", nil},
		"built by podman":        {Service{Image: "localhost/app"}, "localhost/app", []string{"localhost/app@" + a}, "", nil},
		"pinned":                 {Service{Image: "nginx:1@" + a}, "nginx:1@" + a, []string{"nginx@" + a}, "", nil},
		"never pulled":           {Service{Image: "nginx", noPull: true}, "nginx", []string{"nginx@" + a}, "", nil},
		"pulled only once":       {Service{Image: "nginx:1", keeps: true}, "nginx:1", []string{"nginx@" + a}, "", nil},
		"tag not deployed yet":   {Service{Image: "nginx:2"}, "nginx:1", []string{"nginx@" + a}, "", nil},
		"no image":               {Service{}, "", nil, "", nil},
	} {
		ref, digests := tc.svc.Tag([]Container{{Image: tc.image, digests: tc.digests}})
		if ref != tc.ref || !slices.Equal(digests, tc.want) {
			t.Errorf("%s: got %q %q", name, ref, digests)
		}
	}
	if ref, _ := (Service{Image: "nginx"}).Tag(nil); ref != "" {
		t.Errorf("not deployed: got %q", ref)
	}
}

func TestPullPolicies(t *testing.T) {
	bin, dir := t.TempDir(), t.TempDir()
	cli := filepath.Join(bin, "engine")
	os.WriteFile(cli, []byte("#!/bin/sh\ncat <<'Y'\nname: app\nservices:\n"+
		"  a: {image: 'x:1', pull_policy: never}\n  b: {image: 'x:1', pull_policy: missing}\n  c: {image: 'x', pull_policy: if_not_present}\n"+
		"  d: {image: 'x:1', pull_policy: daily}\n  e: {image: 'x:1'}\nY\n"), 0o755)
	for compose, want := range map[bool]string{true: "c d e", false: "b c d e"} { // other tools always pull
		m, err := Engine{cli: cli, compose: []string{cli}, v2: compose}.Model(t.Context(), Project{Dir: dir, Root: dir})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range m.Services {
			if ref, _ := s.Tag([]Container{{Image: s.Image}}); ref != "" {
				got = append(got, s.Name)
			}
		}
		if strings.Join(got, " ") != want {
			t.Errorf("Compose v2 %v: checks %v, want %s", compose, got, want)
		}
	}
}
