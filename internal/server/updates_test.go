package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Marcusk19/stackyard/internal/compose"
	"github.com/Marcusk19/stackyard/internal/registry"
	"github.com/Marcusk19/stackyard/internal/stack"
)

func TestUpdates(t *testing.T) {
	bin, dir := t.TempDir(), t.TempDir()
	docker := strings.Replace(fakeDocker, `"Config":{"Labels":{"com.docker.compose.project":"app"`, `"Image":"i","Created":"2100-01-01T00:00:00Z","Config":{"Image":"x","Labels":{"com.docker.compose.project":"app"`, 1)
	docker = strings.Replace(docker, `"exec aa "`, `"image inspect "*) echo '[{"Id":"i","RepoTags":["x:latest"],"RepoDigests":["x@sha256:old"]}]' ;;`+"\n"+`"exec aa "`, 1)
	put(t, filepath.Join(bin, "docker"), docker)
	os.Chmod(filepath.Join(bin, "docker"), 0o755)
	put(t, filepath.Join(dir, "compose.yaml"), "")
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	reg, err := stack.Open(filepath.Join(t.TempDir(), "s.json"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := reg.Add(stack.Stack{Engine: "docker", Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	s := New(reg, compose.Detect(t.Context()), "", "", fstest.MapFS{})
	var asked atomic.Int32
	reply := make(chan string)
	s.updates = registry.NewChecker(func(_ context.Context, ref string) (string, error) {
		asked.Add(1)
		if ref != "docker.io/library/x:latest" {
			t.Errorf("asked about %s", ref)
		}
		return <-reply, nil
	}, s.feed.publish)
	h := s.Handler()
	call := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/stacks"+path, nil)
		r.Host = "localhost"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	state := func() registry.State {
		t.Helper()
		var got struct{ Stack stackView }
		if err := json.Unmarshal(call("GET", "/"+st.ID).Body.Bytes(), &got); err != nil || len(got.Stack.Services) != 1 || got.Stack.Services[0].Update == nil {
			t.Fatalf("got %+v, %v", got, err)
		}
		if got.Stack.Pending || got.Stack.Services[0].NewImage {
			t.Error("an update in the registry is not a change that a deploy would make")
		}
		return got.Stack.Services[0].Update.State
	}
	changes, stop := s.feed.subscribe()
	defer stop()

	if body := call("GET", "").Body.String(); !strings.Contains(body, `"update":null`) || asked.Load() != 0 {
		t.Errorf("the list asked %d registries: %s", asked.Load(), body)
	}
	if got := state(); got != "" { // the registry has not replied, so waiting would hang here
		t.Errorf("before the reply: %q", got)
	}
	reply <- "sha256:new"
	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatal("the page was never told")
	}
	if got := state(); got != registry.Available || asked.Load() != 1 {
		t.Errorf("after the reply: %q, asked %d times", got, asked.Load())
	}
	go func() { reply <- "sha256:old" }()
	if w := call("POST", "/"+st.ID+"/updates"); w.Code != 204 {
		t.Errorf("check again: got %d %s", w.Code, w.Body)
	}
	if got := state(); got != registry.Current || asked.Load() != 2 {
		t.Errorf("after checking again: %q, asked %d times", got, asked.Load())
	}
	if w := call("POST", "/nope/updates"); w.Code != 404 {
		t.Errorf("unknown stack: got %d", w.Code)
	}
}
