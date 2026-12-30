package stack

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func demo(t *testing.T) Stack {
	t.Helper()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "compose.yaml"), "services: {}\n")
	return Stack{Dir: dir}
}

func TestDiscoverPicksOneBaseAndItsOverride(t *testing.T) {
	s := demo(t)
	write(t, filepath.Join(s.Dir, "docker-compose.yml"), "")
	write(t, filepath.Join(s.Dir, "compose.override.yml"), "")
	got := Discover(s.Dir)
	if len(got) != 2 || got[0] != "compose.yaml" || got[1] != "compose.override.yml" {
		t.Fatalf("got %v", got)
	}
}

func TestWriteRefusesWhenDiskChanged(t *testing.T) {
	s := demo(t)
	files, err := s.ReadFiles()
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(s.Dir, "compose.yaml"), "theirs\n")
	if _, err := s.WriteFile("compose.yaml", "mine\n", files[0].Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("got %v, want conflict", err)
	}
	b, _ := os.ReadFile(filepath.Join(s.Dir, "compose.yaml"))
	if string(b) != "theirs\n" {
		t.Fatalf("file was overwritten: %q", b)
	}
}

func TestWriteOnlyTouchesTheStacksOwnFiles(t *testing.T) {
	s := demo(t)
	write(t, filepath.Join(s.Dir, "secret.txt"), "x")
	for _, name := range []string{"secret.txt", "../x", "/etc/passwd", "", "./.env"} {
		if _, err := s.WriteFile(name, "mine", ""); !errors.Is(err, ErrNoFile) {
			t.Errorf("%q: got %v, want ErrNoFile", name, err)
		}
	}
}

func TestNewEnvFileIsPrivateAndNeverClobbers(t *testing.T) {
	s := demo(t)
	if _, err := s.WriteFile(EnvFile, "A=1\n", ""); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(filepath.Join(s.Dir, EnvFile))
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
	if _, err := s.WriteFile(EnvFile, "A=2\n", ""); !errors.Is(err, ErrConflict) {
		t.Errorf("got %v, want conflict", err)
	}
}

func TestWriteKeepsSymlinkAndMode(t *testing.T) {
	s := demo(t)
	real := filepath.Join(t.TempDir(), "real.yaml")
	link := filepath.Join(s.Dir, "compose.yaml")
	write(t, real, "a")
	os.Chmod(real, 0o640)
	os.Remove(link)
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteFile("compose.yaml", "b", revision([]byte("a"))); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(link); fi.Mode()&os.ModeSymlink == 0 {
		t.Error("symlink was replaced")
	}
	b, _ := os.ReadFile(real)
	if fi, _ := os.Stat(real); string(b) != "b" || fi.Mode().Perm() != 0o640 {
		t.Errorf("content %q mode %v", b, fi.Mode())
	}
}

func TestRegistryPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "stacks.json")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.Add(demo(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Add(Stack{Dir: s.Dir}); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate: got %v", err)
	}
	if _, err := r.Add(Stack{Dir: t.TempDir()}); err == nil {
		t.Error("a folder without a compose file was accepted")
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := again.Get(s.ID); err != nil || got.Dir != s.Dir {
		t.Fatalf("got %v, %v", got, err)
	}
	if err := again.Remove(s.ID); err != nil || len(again.List()) != 0 {
		t.Fatalf("remove: %v", err)
	}
}

func TestDiscoverFollowsComposeFileInEnv(t *testing.T) {
	s := demo(t)
	write(t, filepath.Join(s.Dir, ".env"), "COMPOSE_FILE=compose.yaml:prod.yaml\n")
	if got := Discover(s.Dir); len(got) != 2 || got[1] != "prod.yaml" {
		t.Fatalf("got %v", got)
	}
}

func TestNonTextFileIsNotEditable(t *testing.T) {
	s := demo(t)
	write(t, filepath.Join(s.Dir, ".env"), "PW=caf\xe9\n")
	files, err := s.ReadFiles()
	if err != nil || len(files) != 2 || files[1].Problem == "" || files[0].Content == "" {
		t.Fatalf("got %+v, %v", files, err)
	}
	if _, err := s.WriteFile(EnvFile, "PW=x\n", ""); !errors.Is(err, ErrNotText) {
		t.Fatalf("got %v", err)
	}
}

func limitedRegistry(t *testing.T) (r *Registry, top, out string) {
	t.Helper()
	base := t.TempDir()
	top, out = filepath.Join(base, "stacks"), filepath.Join(base, "stacks-old")
	for _, dir := range []string{filepath.Join(top, "app"), filepath.Join(out, "app")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "compose.yaml"), "services: {}\n")
	}
	r, err := Open(filepath.Join(base, "s.json"))
	if err != nil {
		t.Fatal(err)
	}
	r.Limit(top)
	return r, top, out
}

func link(t *testing.T, to, at string) {
	t.Helper()
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

func TestStacksStayInsideTheStacksFolder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, top, out string) Stack
		ok    bool
	}{
		{"a normal stack", func(t *testing.T, top, out string) Stack {
			return Stack{Dir: top + "/app"}
		}, true},
		{"the stacks folder itself", func(t *testing.T, top, out string) Stack {
			write(t, top+"/compose.yaml", "")
			return Stack{Dir: top}
		}, true},
		{"a name that only starts with dots", func(t *testing.T, top, out string) Stack {
			os.Rename(top+"/app", top+"/..app")
			return Stack{Dir: top + "/..app"}
		}, true},
		{"links that stay inside", func(t *testing.T, top, out string) Stack {
			link(t, "app", top+"/alias")
			write(t, top+"/shared.yaml", "")
			link(t, "../shared.yaml", top+"/app/compose.override.yaml")
			return Stack{Dir: top + "/alias"}
		}, true},
		{"a sibling with the same prefix", func(t *testing.T, top, out string) Stack {
			return Stack{Dir: out + "/app"}
		}, false},
		{"a file by absolute path", func(t *testing.T, top, out string) Stack {
			return Stack{Dir: top + "/app", Files: []string{out + "/app/compose.yaml"}}
		}, false},
		{"a file through ..", func(t *testing.T, top, out string) Stack {
			return Stack{Dir: top + "/app", Files: []string{"compose.yaml", "../../stacks-old/app/compose.yaml"}}
		}, false},
		{"a folder through ..", func(t *testing.T, top, out string) Stack {
			return Stack{Dir: top + "/../stacks-old/app"}
		}, false},
		{"a linked file", func(t *testing.T, top, out string) Stack {
			link(t, out+"/app/compose.yaml", top+"/app/compose.override.yaml")
			return Stack{Dir: top + "/app"}
		}, false},
		{"a linked folder", func(t *testing.T, top, out string) Stack {
			link(t, out+"/app", top+"/linked")
			return Stack{Dir: top + "/linked"}
		}, false},
		{"a linked .env", func(t *testing.T, top, out string) Stack {
			write(t, out+"/secret", "A=1\n")
			link(t, out+"/secret", top+"/app/.env")
			return Stack{Dir: top + "/app"}
		}, false},
		{"a .env linked to a missing file", func(t *testing.T, top, out string) Stack {
			link(t, out+"/later", top+"/app/.env")
			return Stack{Dir: top + "/app"}
		}, false},
		{"links in a circle", func(t *testing.T, top, out string) Stack {
			link(t, ".env", top+"/app/.env")
			return Stack{Dir: top + "/app"}
		}, false},
		{"a circle through a missing folder", func(t *testing.T, top, out string) Stack {
			link(t, "missing/../.env", top+"/app/.env")
			return Stack{Dir: top + "/app"}
		}, false},
		{"COMPOSE_FILE", func(t *testing.T, top, out string) Stack {
			write(t, top+"/app/.env", "COMPOSE_FILE=compose.yaml:"+out+"/app/compose.yaml\n")
			return Stack{Dir: top + "/app"}
		}, false},
		{"COMPOSE_FILE with a project folder outside", func(t *testing.T, top, out string) Stack {
			link(t, top+"/app/compose.yaml", out+"/back.yaml")
			write(t, top+"/app/.env", "COMPOSE_FILE="+out+"/back.yaml\n")
			return Stack{Dir: top + "/app"}
		}, false},
		{"a linked .env in the project folder", func(t *testing.T, top, out string) Stack {
			os.Mkdir(top+"/app/sub", 0o755)
			write(t, top+"/app/sub/compose.yaml", "")
			write(t, out+"/secret", "A=1\n")
			link(t, out+"/secret", top+"/app/sub/.env")
			write(t, top+"/app/.env", "COMPOSE_FILE=sub/compose.yaml\n")
			return Stack{Dir: top + "/app"}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, top, out := limitedRegistry(t)
			s := tc.setup(t, top, out)
			free, err := Open(filepath.Join(t.TempDir(), "s.json"))
			if err != nil {
				t.Fatal(err)
			}
			for limit, r := range map[bool]*Registry{false: free, true: r} {
				want := tc.ok || !limit
				_, err := r.Add(s)
				if want != (err == nil) || !want && !errors.Is(err, ErrOutside) {
					t.Errorf("limit %v: add: got %v", limit, err)
				}
				if _, err := r.Bound(s).ReadFiles(); want != (err == nil) || !want && !errors.Is(err, ErrOutside) {
					t.Errorf("limit %v: read: got %v", limit, err)
				}
			}
		})
	}
}

func TestASavedStackOutsideIsRefusedButRemovable(t *testing.T) {
	r, top, out := limitedRegistry(t)
	r.Limit("")
	bad, err := r.Add(Stack{Dir: out + "/app"})
	if err != nil {
		t.Fatal(err)
	}
	good, err := r.Add(Stack{Dir: top + "/app"})
	if err != nil {
		t.Fatal(err)
	}
	r, err = Open(r.path)
	if err != nil {
		t.Fatal(err)
	}
	r.Limit(top)
	if list := r.List(); len(list) != 2 {
		t.Fatalf("list: %v", list)
	}
	for _, s := range r.List() {
		if _, err := s.ComposeFiles(); errors.Is(err, ErrOutside) != (s.ID == bad.ID) {
			t.Errorf("%s: got %v", s.Dir, err)
		}
	}
	bad, _ = r.Get(bad.ID)
	for _, name := range []string{"compose.yaml", EnvFile} {
		if _, err := bad.WriteFile(name, "mine", ""); !errors.Is(err, ErrOutside) {
			t.Errorf("write %s: got %v", name, err)
		}
	}
	if err := r.Remove(bad.ID); err != nil || len(r.List()) != 1 || r.List()[0].ID != good.ID {
		t.Errorf("remove: %v, left %v", err, r.List())
	}
}

func TestLimitedWrites(t *testing.T) {
	r, top, out := limitedRegistry(t)
	s, err := r.Add(Stack{Dir: top + "/app"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.WriteFile(EnvFile, "COMPOSE_FILE="+out+"/app/compose.yaml\n", ""); !errors.Is(err, ErrOutside) {
		t.Errorf("COMPOSE_FILE: got %v", err)
	}
	rev, err := s.WriteFile(EnvFile, "A=1\n", "")
	if err != nil {
		t.Fatalf("new .env: %v", err)
	}
	if _, err := s.WriteFile("compose.yaml", "mine\n", revision([]byte("services: {}\n"))); err != nil {
		t.Errorf("compose file: %v", err)
	}
	write(t, out+"/secret", "A=1\n")
	os.Remove(top + "/app/.env")
	link(t, out+"/secret", top+"/app/.env")
	if _, err := s.WriteFile(EnvFile, "A=2\n", rev); !errors.Is(err, ErrOutside) {
		t.Errorf("linked .env: got %v", err)
	}
	if b, _ := os.ReadFile(out + "/secret"); string(b) != "A=1\n" {
		t.Errorf("the outside file now holds %q", b)
	}
}

// The kernel follows a link before "..", while cleaning a path drops both.
func TestDotsAfterALinkDoNotLeadOut(t *testing.T) {
	r, top, out := limitedRegistry(t)
	link(t, out+"/app", top+"/app/out")
	write(t, top+"/app/.env", "COMPOSE_FILE=compose.yaml:"+top+"/app/out/../new.yaml\n")
	s := r.Bound(Stack{Dir: top + "/app"})
	if _, err := s.WriteFile(top+"/app/out/../new.yaml", "x", ""); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(out + "/new.yaml"); err == nil {
		t.Error("wrote outside")
	}
	if _, err := os.Stat(top + "/app/new.yaml"); err != nil {
		t.Error(err)
	}
}

func TestStacksFolderCanBeALink(t *testing.T) {
	r, top, out := limitedRegistry(t)
	alias := filepath.Join(t.TempDir(), "alias")
	link(t, top, alias)
	r.Limit(alias)
	for dir, want := range map[string]bool{alias + "/app": true, top + "/app": true, out + "/app": false} {
		if _, err := r.Bound(Stack{Dir: dir}).ComposeFiles(); want != (err == nil) {
			t.Errorf("%s: got %v", dir, err)
		}
	}
}

func TestMissingStacksFolderAllowsNothing(t *testing.T) {
	r, top, _ := limitedRegistry(t)
	r.Limit(top + "/gone")
	for _, dir := range []string{top + "/app", top + "/gone/app"} {
		if _, err := r.Bound(Stack{Dir: dir}).ComposeFiles(); !errors.Is(err, ErrOutside) {
			t.Errorf("%s: got %v", dir, err)
		}
	}
}
