// Package server exposes stacks over HTTP and serves the browser app.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Marcusk19/stackyard/internal/compose"
	"github.com/Marcusk19/stackyard/internal/jobs"
	"github.com/Marcusk19/stackyard/internal/registry"
	"github.com/Marcusk19/stackyard/internal/stack"
)

type Server struct {
	registry *stack.Registry
	engines  []compose.Engine
	jobs     *jobs.Manager
	feed     *feed
	updates  *registry.Checker
	auth     *auth
	assets   fs.FS
	stacks   string   // where the folder picker starts
	self     string   // ID of the container we run in, or ""
	boxed    bool     // running in a container
	owned    sync.Map // stack, engine and container IDs that belong together
}

func New(reg *stack.Registry, engines []compose.Engine, password, stacksDir string, assets fs.FS) *Server {
	reg.Limit(stacksDir)
	s := &Server{registry: reg, engines: engines, auth: newAuth(password, realClock, log.Printf), assets: assets, feed: newFeed(),
		stacks: stacksDir, self: ownContainer("/proc/self/mountinfo"), boxed: inContainer()}
	s.jobs = jobs.NewManager(s.feed.publish)
	s.updates = registry.NewChecker(registry.NewClient().Digest, s.feed.publish)
	return s
}

func (s *Server) Jobs() *jobs.Manager { return s.jobs }

func (s *Server) engine(id string) (compose.Engine, bool) {
	i := slices.IndexFunc(s.engines, func(e compose.Engine) bool { return e.ID == id })
	if i < 0 {
		return compose.Engine{}, false
	}
	return s.engines[i], true
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, h func(http.ResponseWriter, *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := h(w, r); err != nil {
				writeError(w, err)
			}
		})
	}
	handle("GET /api/stacks", s.listStacks)
	handle("POST /api/stacks", s.addStack)
	handle("GET /api/stacks/{id}", s.getStack)
	handle("DELETE /api/stacks/{id}", s.removeStack)
	handle("PUT /api/stacks/{id}/engine", s.setEngine)
	handle("POST /api/stacks/{id}/check", s.checkFile)
	handle("PUT /api/stacks/{id}/file", s.saveFile)
	handle("POST /api/stacks/{id}/job", s.startJob)
	handle("DELETE /api/stacks/{id}/job", s.cancelJob)
	handle("POST /api/stacks/{id}/updates", s.checkUpdates)
	handle("GET /api/stacks/{id}/job/stream", untilLogout(s.streamJob))
	handle("GET /api/stacks/{id}/logs/{container}", untilLogout(s.streamLogs))
	handle("GET /api/stacks/{id}/folders/{container}", s.containerFolders)
	handle("GET /api/suggestions", s.listSuggestions)
	handle("GET /api/browse", s.browse)
	handle("GET /api/images", s.listImages)
	handle("POST /api/images/prune", s.pruneImages)
	handle("GET /api/events", untilLogout(s.streamEvents))
	outer := http.NewServeMux()
	outer.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok\n") })
	outer.Handle("/", s.guard(s.routes(mux, http.FileServerFS(s.assets))))
	return outer
}

type httpError struct {
	code int
	msg  string
}

func (e httpError) Error() string { return e.msg }

func bad(format string, a ...any) error {
	return httpError{http.StatusBadRequest, fmt.Sprintf(format, a...)}
}

func writeError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	var he httpError
	switch {
	case errors.As(err, &he):
		code = he.code
	case errors.Is(err, stack.ErrNotFound), errors.Is(err, stack.ErrNoFile), errors.Is(err, os.ErrNotExist):
		code = http.StatusNotFound
	case errors.Is(err, stack.ErrConflict), errors.Is(err, stack.ErrExists), errors.Is(err, stack.ErrNotText), errors.Is(err, jobs.ErrBusy),
		errors.Is(err, jobs.ErrRunning), errors.Is(err, jobs.ErrReserved), errors.Is(err, compose.ErrMoreUnused):
		code = http.StatusConflict
	case errors.Is(err, os.ErrPermission), errors.Is(err, stack.ErrOutside):
		code = http.StatusForbidden
	}
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func readJSON(r *http.Request, v any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, 4<<20))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return bad("bad request body: %v", err)
	}
	return nil
}

// guard keeps other websites and other machines from driving the engine.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("Cache-Control", "no-cache")

		if s.auth == nil {
			// Without a password, a DNS name that resolves to this machine
			// would let any web page in.
			if !IsLoopback(hostname(r.Host)) {
				writeError(w, httpError{http.StatusForbidden, "Open Stackyard at localhost, or set a password to use another address."})
				return
			}
		}
		if !sameOrigin(r) {
			writeError(w, httpError{http.StatusForbidden, "Requests from other sites are not allowed."})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

func hostname(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		return h
	}
	return strings.Trim(hostport, "[]")
}

// IsLoopback reports whether host only reaches this machine.
func IsLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) listStacks(w http.ResponseWriter, r *http.Request) error {
	engines := s.engines
	if engines == nil {
		engines = []compose.Engine{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"engines": engines,
		"stacks":  s.views(r.Context(), s.registry.List()),
	})
	return nil
}

func (s *Server) getStack(w http.ResponseWriter, r *http.Request) error {
	st, err := s.registry.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	files, err := st.ReadFiles()
	if err != nil {
		files = []stack.File{}
	}
	v := s.views(r.Context(), []stack.Stack{st})[0]
	s.addUpdates(&v)
	writeJSON(w, http.StatusOK, map[string]any{
		"stack": v,
		"files": files,
	})
	return nil
}

func (s *Server) addStack(w http.ResponseWriter, r *http.Request) error {
	var in suggestion
	if err := readJSON(r, &in); err != nil {
		return err
	}
	e, ok := s.engine(in.Engine)
	if !ok {
		return bad("%q is not an installed engine", in.Engine)
	}
	st := s.registry.Bound(stack.Stack{Engine: in.Engine, Dir: in.Dir, Files: in.Files})
	if in.Dir == "~" || strings.HasPrefix(in.Dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			st.Dir = filepath.Join(home, in.Dir[1:])
		}
	}
	// Only pin what the tool would not work out by itself, so an override
	// file added later is still picked up.
	auto, _ := s.registry.Bound(stack.Stack{Dir: st.Dir}).ComposeFiles()
	if given, err := st.ComposeFiles(); err == nil && slices.Equal(given, auto) {
		st.Files = nil
	}
	if in.Project != "" {
		p, err := project(st)
		if err != nil {
			return bad("%v", err)
		}
		if m, err := e.Model(r.Context(), p); err != nil || m.Name != in.Project {
			st.Project = in.Project
		}
	}
	st, err := s.registry.Add(st)
	if errors.Is(err, stack.ErrExists) {
		return err
	}
	if err != nil {
		return bad("%v", err)
	}
	s.feed.publish()
	writeJSON(w, http.StatusCreated, st)
	return nil
}

func allExist(sg suggestion) bool {
	for _, f := range sg.Files {
		if !filepath.IsAbs(f) {
			f = filepath.Join(sg.Dir, f)
		}
		if _, err := os.Stat(f); err != nil {
			return false
		}
	}
	return true
}

func (s *Server) removeStack(w http.ResponseWriter, r *http.Request) error {
	if err := s.registry.Remove(r.PathValue("id")); err != nil {
		return err
	}
	s.feed.publish()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) setEngine(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Engine string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if _, ok := s.engine(in.Engine); !ok {
		return bad("%q is not an installed engine", in.Engine)
	}
	if err := s.registry.SetEngine(r.PathValue("id"), in.Engine); err != nil {
		return err
	}
	s.feed.publish()
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// target loads what every stack operation needs.
func (s *Server) target(r *http.Request) (stack.Stack, compose.Engine, compose.Project, error) {
	st, err := s.registry.Get(r.PathValue("id"))
	if err != nil {
		return st, compose.Engine{}, compose.Project{}, err
	}
	e, ok := s.engine(st.Engine)
	if !ok {
		return st, e, compose.Project{}, bad("%s", missingEngine(st.Engine))
	}
	p, err := project(st)
	return st, e, p, err
}

type fileInput struct {
	Name     string
	Content  string
	Revision string
	Force    bool
}

func (s *Server) check(r *http.Request, in *fileInput) (stack.Stack, error, error) {
	st, e, p, err := s.target(r)
	if err != nil {
		return st, nil, err
	}
	if err := readJSON(r, in); err != nil {
		return st, nil, err
	}
	path, err := st.Path(in.Name)
	if err != nil {
		return st, nil, err
	}
	if in.Force {
		return st, nil, nil
	}
	return st, e.Check(r.Context(), p, path, in.Content), nil
}

func (s *Server) checkFile(w http.ResponseWriter, r *http.Request) error {
	var in fileInput
	_, problem, err := s.check(r, &in)
	if err != nil {
		return err
	}
	msg := ""
	if problem != nil {
		msg = problem.Error()
	}
	writeJSON(w, http.StatusOK, map[string]string{"problem": msg})
	return nil
}

func (s *Server) saveFile(w http.ResponseWriter, r *http.Request) error {
	var in fileInput
	st, problem, err := s.check(r, &in)
	if err != nil {
		return err
	}
	if problem != nil {
		return httpError{http.StatusUnprocessableEntity, problem.Error()}
	}
	rev, err := st.WriteFile(in.Name, in.Content, in.Revision)
	if err != nil {
		return err
	}
	s.feed.publish()
	writeJSON(w, http.StatusOK, map[string]string{"revision": rev})
	return nil
}

func (s *Server) startJob(w http.ResponseWriter, r *http.Request) error {
	st, e, p, err := s.target(r)
	if err != nil {
		return err
	}
	var in struct {
		Action   compose.Action
		Services []string
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := e.Validate(p, in.Action, in.Services); err != nil {
		return bad("%v", err)
	}
	m, err := e.Model(r.Context(), p)
	if err != nil {
		return bad("%v", err)
	}
	list, err := e.Containers(r.Context())
	if err != nil {
		return err
	}
	if dir := otherOwner(p.Root, m, list, s.boxed); dir != "" {
		return httpError{http.StatusConflict, clashMessage(m.Name, dir)}
	}
	if in.Action != compose.Pull && slices.ContainsFunc(list, func(c compose.Container) bool { return c.Project == m.Name && c.PodmanCompose }) {
		return httpError{http.StatusConflict, "This stack still has containers made by podman-compose, which Stackyard cannot replace. Run podman-compose down in " + st.Dir + " first, then deploy here. Named volumes stay."}
	}
	if s.hostsUs(m, in.Action, in.Services, list) {
		return httpError{http.StatusConflict, "Stackyard itself runs in this stack, so this would stop it halfway. Run docker compose pull && docker compose up -d in " + st.Dir + " on the host instead."}
	}
	j, err := s.jobs.Start(st.ID, e.CLI()+"/"+m.Name, string(in.Action), in.Services, func(ctx context.Context, out io.Writer) error {
		return e.Perform(ctx, p, m, in.Action, in.Services, out)
	})
	if err != nil {
		return err
	}
	s.feed.publish()
	writeJSON(w, http.StatusAccepted, j.Info())
	return nil
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) error {
	s.jobs.Cancel(r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// checkUpdates asks the registries again, and answers when they have.
func (s *Server) checkUpdates(w http.ResponseWriter, r *http.Request) error {
	st, err := s.registry.Get(r.PathValue("id"))
	if err != nil {
		return err
	}
	var asked []<-chan struct{}
	for _, svc := range s.views(r.Context(), []stack.Stack{st})[0].Services {
		if ref, digests := svc.Tag(svc.Containers); ref != "" {
			asked = append(asked, s.updates.Check(ref, digests))
		}
	}
	for _, done := range asked {
		select {
		case <-done:
		case <-r.Context().Done():
			return nil
		}
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) listSuggestions(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, s.suggestions(r.Context()))
	return nil
}

type dirEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Compose bool   `json:"compose"`
}

// browse lists the folders inside a folder, for the add-stack picker.
func (s *Server) browse(w http.ResponseWriter, r *http.Request) error {
	dir := r.URL.Query().Get("dir")
	if dir == "" {
		dir = s.stacks
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "/"
		}
		dir = home
	}
	if !filepath.IsAbs(dir) {
		return bad("the directory must be an absolute path")
	}
	dir = filepath.Clean(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	dirs := []dirEntry{}
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if !e.IsDir() {
			if e.Type()&fs.ModeSymlink == 0 {
				continue
			}
			if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
				continue
			}
		}
		dirs = append(dirs, dirEntry{e.Name(), path, len(stack.Discover(path)) > 0})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dir": dir, "parent": filepath.Dir(dir), "compose": len(stack.Discover(dir)) > 0, "dirs": dirs, "unseen": s.unseen(dir),
	})
	return nil
}

// containerFolders lists the folders inside a folder of one of the stack's
// running containers, for choosing where a volume goes.
func (s *Server) containerFolders(w http.ResponseWriter, r *http.Request) error {
	st, e, _, err := s.target(r)
	if err != nil {
		return err
	}
	dir := r.URL.Query().Get("dir")
	if !path.IsAbs(dir) {
		return bad("the directory must be an absolute path")
	}
	// Working out whose container it is takes a second, and never changes.
	id := r.PathValue("container")
	owned := [3]string{st.ID, st.Engine, id}
	if _, known := s.owned.Load(owned); !known {
		if !s.views(r.Context(), []stack.Stack{st})[0].has(id) {
			return httpError{http.StatusNotFound, "that container is not part of this stack"}
		}
		s.owned.Store(owned, true)
	}
	dir = path.Clean(dir)
	names, err := e.Folders(r.Context(), id, dir)
	switch {
	case errors.Is(err, compose.ErrNoFolder):
		return httpError{http.StatusNotFound, err.Error()}
	case errors.Is(err, compose.ErrNoShell):
		return httpError{http.StatusConflict, err.Error()}
	case err != nil:
		return err
	}
	dirs := []dirEntry{}
	for _, n := range names {
		dirs = append(dirs, dirEntry{Name: n, Path: path.Join(dir, n)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"dir": dir, "parent": path.Dir(dir), "compose": false, "dirs": dirs})
	return nil
}

// unseen reports whether a folder is part of our own container instead of the
// host, which a link inside the stacks folder can lead to.
func (s *Server) unseen(dir string) bool {
	if !s.boxed || s.stacks == "" {
		return false
	}
	top, err := filepath.EvalSymlinks(s.stacks)
	if err != nil {
		return true
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return true
	}
	rel, err := filepath.Rel(top, real)
	return err != nil || rel == ".." || strings.HasPrefix(rel, "../")
}
