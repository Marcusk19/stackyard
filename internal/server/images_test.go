package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Marcusk19/stackyard/internal/compose"
	"github.com/Marcusk19/stackyard/internal/jobs"
	"github.com/Marcusk19/stackyard/internal/stack"
)

// fakeEngines puts shell scripts in place of the container tools.
func fakeEngines(t *testing.T, scripts map[string]string) *Server {
	t.Helper()
	bin := t.TempDir()
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	reg, err := stack.Open(filepath.Join(t.TempDir(), "s.json"))
	if err != nil {
		t.Fatal(err)
	}
	engines := compose.Detect(context.Background())
	if len(engines) != len(scripts) {
		t.Fatalf("got engines %v", engines)
	}
	return New(reg, engines, "", "", fstest.MapFS{})
}

const imagesDocker = `case "$*" in
"compose version") echo "Docker Compose version v5" ;;
"system df --format {{json .}}") echo '{"Type":"Images","Size":"30MB"}' ;;
"system df -v --format {{json .Images}}") echo '[{"ID":"sha256:aa","Repository":"web","Tag":"1","Size":"20MB","SharedSize":"0B","UniqueSize":"20MB","Containers":"1"},{"ID":"sha256:bb","Repository":"<none>","Tag":"<none>","Size":"10MB","SharedSize":"0B","UniqueSize":"10MB","Containers":"0"}]' ;;
"image inspect aa bb") echo '[]' ;;
*) echo "unexpected: $*" >&2; exit 1 ;;
esac`

func TestListImages(t *testing.T) {
	s := fakeEngines(t, map[string]string{"docker": imagesDocker, "nerdctl": `[ "$1" = compose ] && exit 0
echo 'level=fatal msg="unknown subcommand \"df\" for \"system\""' >&2; exit 1`})
	r := httptest.NewRequest("GET", "/api/images", nil)
	r.Host = "localhost"
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	var got []imagesView
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got) != 2 {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
	if u := got[0].Usage; got[0].Engine != "docker" || u == nil || u.Total != 30e6 || u.Unused != 10e6 || len(u.Images) != 2 {
		t.Errorf("docker: got %+v", got[0])
	}
	if want := "This version of nerdctl cannot tell how much space images take up. Update it to see them here."; got[1].Usage != nil || got[1].Error != want {
		t.Errorf("old nerdctl: got %+v", got[1])
	}
}

// Its unused image is gone after a prune. The marker file shows that one ran.
const pruneDocker = `case "$*" in
"compose version") echo "Docker Compose version v5" ;;
"system df --format {{json .}}") echo '{"Type":"Images","Size":"30MB"}' ;;
"system df -v --format {{json .Images}}")
  used='{"ID":"sha256:aa","Repository":"web","Tag":"1","Size":"20MB","SharedSize":"0B","UniqueSize":"20MB","Containers":"1"}'
  old='{"ID":"sha256:bb","Repository":"old","Tag":"1","Size":"10MB","SharedSize":"0B","UniqueSize":"10MB","Containers":"0"}'
  if [ -e "$0.pruned" ]; then echo "[$used]"; else echo "[$used,$old]"; fi ;;
"image inspect "*) echo '[]' ;;
"image prune --all --force") : > "$0.pruned"; echo "Total reclaimed space: 9.5MB" ;;
*) echo "unexpected: $*" >&2; exit 1 ;;
esac`

func TestPruneImages(t *testing.T) {
	s := fakeEngines(t, map[string]string{"docker": pruneDocker})
	marker := filepath.Join(os.Getenv("PATH"), "docker.pruned")
	post := func(body string, header ...string) (int, string) {
		r := httptest.NewRequest("POST", "/api/images/prune", strings.NewReader(body))
		r.Host = "localhost"
		if len(header) == 2 {
			r.Header.Set(header[0], header[1])
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	const good = `{"engine":"docker","images":["bb"]}`

	release := make(chan struct{})
	j, err := s.jobs.Start("a", "docker/a", "redeploy", nil, func(context.Context, io.Writer) error { <-release; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if code, body := post(good); code != 409 || !strings.Contains(body, "A stack job is running") {
		t.Errorf("during a job: got %d %s", code, body)
	}
	close(release)
	for j.Info().State == jobs.Running {
		time.Sleep(time.Millisecond)
	}
	for _, tc := range []struct {
		name, body string
		code       int
		header     []string
	}{
		{"other site", good, 403, []string{"Origin", "https://evil.example"}},
		{"unknown engine", `{"engine":"rm","images":["bb"]}`, 400, nil},
		{"image that was not shown", `{"engine":"docker","images":[]}`, 409, nil},
	} {
		if code, body := post(tc.body, tc.header...); code != tc.code {
			t.Errorf("%s: got %d %s", tc.name, code, body)
		}
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a refused request removed images")
	}

	code, body := post(good)
	var got compose.Pruned
	json.Unmarshal([]byte(body), &got)
	if _, err := os.Stat(marker); err != nil || code != 200 || got.Removed != 1 || got.Freed != 9.5e6 || len(got.Usage.Images) != 1 {
		t.Errorf("got %d %s, %v", code, body, err)
	}
}
