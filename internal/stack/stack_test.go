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
