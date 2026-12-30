package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/Marcusk19/stackyard/internal/compose"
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
