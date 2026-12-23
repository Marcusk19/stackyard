// Package stack owns which directories are stacks and the text of their files.
package stack

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Marcusk19/stackyard/internal/dotenv"
)

var (
	ErrNotFound = errors.New("stack not found")
	ErrExists   = errors.New("that stack is already on the dashboard")
	ErrConflict = errors.New("the file changed on disk since you opened it")
	ErrNoFile   = errors.New("not one of this stack's files")
	ErrNotText  = errors.New("this file is not UTF-8 text, so editing it here would damage it")
)

// Stack points at a compose project on disk. Files and Project stay empty
// unless the stack was started with names the compose tool would not pick itself.
type Stack struct {
	ID      string   `json:"id"`
	Engine  string   `json:"engine"`
	Dir     string   `json:"dir"`
	Files   []string `json:"files,omitempty"`
	Project string   `json:"project,omitempty"`
}

// File is one editable file. An empty Revision means it does not exist yet.
// Problem says why a file cannot be edited.
type File struct {
	Name     string    `json:"name"`
	Content  string    `json:"content"`
	Revision string    `json:"revision"`
	Problem  string    `json:"problem"`
	ModTime  time.Time `json:"-"`
}

const EnvFile = ".env"

var baseNames = []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml", "podman-compose.yaml", "podman-compose.yml"}
var overrideNames = []string{"compose.override.yaml", "compose.override.yml", "docker-compose.override.yml", "docker-compose.override.yaml"}

// Discover returns the compose files a compose tool would load from dir.
func Discover(dir string) []string {
	if list, ok := dotenv.Lookup(dir, "COMPOSE_FILE"); ok && list != "" {
		sep, _ := dotenv.Lookup(dir, "COMPOSE_PATH_SEPARATOR")
		if sep == "" {
			sep = string(filepath.ListSeparator)
		}
		return strings.Split(list, sep)
	}
	var found []string
	for _, names := range [][]string{baseNames, overrideNames} {
		for _, n := range names {
			if fi, err := os.Stat(filepath.Join(dir, n)); err == nil && fi.Mode().IsRegular() {
				found = append(found, n)
				break
			}
		}
		if len(found) == 0 {
			return nil
		}
	}
	return found
}

// ComposeFiles returns absolute paths of the stack's compose files, in merge order.
func (s Stack) ComposeFiles() ([]string, error) {
	names := s.Files
	if len(names) == 0 {
		names = Discover(s.Dir)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no compose file in %s", s.Dir)
	}
	paths := make([]string, len(names))
	for i, n := range names {
		paths[i] = s.abs(n)
	}
	return paths, nil
}

func (s Stack) abs(name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(s.Dir, name)
}

// Path maps a client-supplied name to a path, only for files the stack owns.
func (s Stack) Path(name string) (string, error) {
	if name == EnvFile {
		return s.abs(name), nil
	}
	files, err := s.ComposeFiles()
	if err != nil {
		return "", err
	}
	if p := s.abs(name); slices.Contains(files, p) {
		return p, nil
	}
	return "", ErrNoFile
}

// ReadFiles returns every editable file, .env last.
func (s Stack) ReadFiles() ([]File, error) {
	paths, err := s.ComposeFiles()
	if err != nil {
		return nil, err
	}
	var out []File
	for _, p := range append(paths, s.abs(EnvFile)) {
		name := p
		if rel, err := filepath.Rel(s.Dir, p); err == nil && !strings.HasPrefix(rel, "..") {
			name = rel
		}
		f, err := read(p)
		if err != nil {
			f = File{Problem: err.Error()}
		}
		f.Name = name
		out = append(out, f)
	}
	return out, nil
}

func read(path string) (File, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return File{}, nil
	}
	if err != nil {
		return File{}, err
	}
	if !utf8.Valid(b) {
		return File{}, ErrNotText
	}
	fi, err := os.Stat(path)
	if err != nil {
		return File{}, err
	}
	return File{Content: string(b), Revision: revision(b), ModTime: fi.ModTime()}, nil
}

func revision(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

var writeMu sync.Mutex

// WriteFile replaces a file atomically if it still has the revision the caller read.
func (s Stack) WriteFile(name, content, rev string) (string, error) {
	path, err := s.Path(name)
	if err != nil {
		return "", err
	}
	writeMu.Lock()
	defer writeMu.Unlock()

	cur, err := read(path)
	if err != nil {
		return "", err
	}
	if cur.Revision != rev {
		return "", ErrConflict
	}
	// Replace the target of a symlink, not the link itself.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	mode := os.FileMode(0o644)
	if name == EnvFile {
		mode = 0o600
	}
	fi, statErr := os.Stat(path)
	if statErr == nil {
		mode = fi.Mode().Perm()
	}
	if err := writeAtomic(path, []byte(content), mode, fi); err != nil {
		return "", err
	}
	return revision([]byte(content)), nil
}

func writeAtomic(path string, b []byte, mode os.FileMode, old os.FileInfo) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".stackyard-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if old != nil {
		if err := keepOwner(tmp, old); err != nil {
			return fmt.Errorf("keep file owner: %w", err)
		}
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Registry is the saved list of stacks.
type Registry struct {
	mu     sync.Mutex
	path   string
	stacks []Stack
}

// Open loads the registry; a missing file is an empty registry.
func Open(path string) (*Registry, error) {
	r := &Registry{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &r.stacks); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

func (r *Registry) List() []Stack {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.stacks)
}

func (r *Registry) Get(id string) (Stack, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range r.stacks {
		if s.ID == id {
			return s, nil
		}
	}
	return Stack{}, ErrNotFound
}

// Add checks the stack exists on disk, gives it a stable ID and saves it.
func (r *Registry) Add(s Stack) (Stack, error) {
	if !filepath.IsAbs(s.Dir) {
		return Stack{}, errors.New("the directory must be an absolute path")
	}
	s.Dir = filepath.Clean(s.Dir)
	files, err := s.ComposeFiles()
	if err != nil {
		return Stack{}, err
	}
	for _, f := range files {
		if fi, err := os.Stat(f); err != nil {
			return Stack{}, err
		} else if !fi.Mode().IsRegular() {
			return Stack{}, fmt.Errorf("%s is not a file", f)
		}
	}
	key := sha256.Sum256([]byte(strings.Join(append([]string{s.Dir, s.Project}, s.Files...), "\x00")))
	s.ID = hex.EncodeToString(key[:6])

	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.ContainsFunc(r.stacks, func(o Stack) bool { return o.ID == s.ID }) {
		return Stack{}, ErrExists
	}
	return s, r.save(append(slices.Clone(r.stacks), s))
}

// SetEngine changes the engine a stack uses.
func (r *Registry) SetEngine(id, engine string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := slices.Clone(r.stacks)
	for i := range next {
		if next[i].ID == id {
			next[i].Engine = engine
			return r.save(next)
		}
	}
	return ErrNotFound
}

// Remove forgets a stack. Files and containers are untouched.
func (r *Registry) Remove(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	next := slices.DeleteFunc(slices.Clone(r.stacks), func(s Stack) bool { return s.ID == id })
	if len(next) == len(r.stacks) {
		return ErrNotFound
	}
	return r.save(next)
}

func (r *Registry) save(next []Stack) error {
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return err
	}
	if err := writeAtomic(r.path, b, 0o600, nil); err != nil {
		return err
	}
	r.stacks = next
	return nil
}
