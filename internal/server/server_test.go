package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Marcusk19/stackyard/internal/compose"
	"github.com/Marcusk19/stackyard/internal/stack"
)

func newServer(t *testing.T, password string) http.Handler {
	t.Helper()
	reg, err := stack.Open(filepath.Join(t.TempDir(), "s.json"))
	if err != nil {
		t.Fatal(err)
	}
	return New(reg, nil, password, "", fstest.MapFS{"index.html": {Data: []byte("hi")}}).Handler()
}

func TestGuard(t *testing.T) {
	for _, tc := range []struct {
		name, password, method, host string
		header                       map[string]string
		want                         int
	}{
		{"local", "", "GET", "localhost:8420", nil, 200},
		{"local ip", "", "GET", "127.0.0.1:8420", nil, 200},
		{"rebound dns name", "", "GET", "evil.example:8420", nil, 403},
		{"cross-site write", "", "DELETE", "localhost:8420", map[string]string{"Origin": "https://evil.example"}, 403},
		{"cross-site fetch metadata", "", "DELETE", "localhost:8420", map[string]string{"Sec-Fetch-Site": "cross-site"}, 403},
		{"other local port", "", "DELETE", "localhost:8420", map[string]string{"Origin": "http://localhost:3000"}, 403},
		{"same-origin write", "", "DELETE", "localhost:8420", map[string]string{"Origin": "http://localhost:8420", "Sec-Fetch-Site": "same-origin"}, 404},
		{"no password sent", "pw", "GET", "box.lan", nil, 401},
		{"wrong password", "pw", "GET", "box.lan", map[string]string{"Authorization": "Basic eDpubw=="}, 401},
		{"right password", "pw", "GET", "box.lan", map[string]string{"Authorization": "Basic eDpwdw=="}, 200},
		{"password does not excuse cross-site", "pw", "DELETE", "box.lan", map[string]string{"Authorization": "Basic eDpwdw==", "Origin": "https://evil.example"}, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "/api/stacks", nil)
			if tc.method == "DELETE" {
				r = httptest.NewRequest(tc.method, "/api/stacks/nope", nil)
			}
			r.Host = tc.host
			for k, v := range tc.header {
				r.Header.Set(k, v)
			}
			w := httptest.NewRecorder()
			newServer(t, tc.password).ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Errorf("got %d %s, want %d", w.Code, strings.TrimSpace(w.Body.String()), tc.want)
			}
		})
	}
}

func TestDrift(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name       string
		svc, ctr   string
		editedLate bool
		want       Drift
	}{
		{"same hash wins over file time", "a", "a", true, DriftNone},
		{"different hash", "a", "b", false, DriftConfig},
		{"no hash, file untouched", "", "", false, DriftNone},
		{"no hash, file edited", "", "", true, DriftFile},
		{"only one side has a hash", "a", "", true, DriftFile},
	} {
		edited := now.Add(-time.Hour)
		if tc.editedLate {
			edited = now.Add(time.Hour)
		}
		if got := drift(compose.Service{Hash: tc.svc}, compose.Container{Hash: tc.ctr, Created: now}, edited); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestOtherOwner(t *testing.T) {
	mine, other := t.TempDir(), t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(mine, link); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{mine: "", other: other, link: "", "/gone/away": "", "": ""} {
		list := []compose.Container{{Project: "app", Dir: dir}, {Project: "else", Dir: other}}
		if got := otherOwner(mine, compose.Model{Name: "app"}, list, false); got != want {
			t.Errorf("%q: got %q, want %q", dir, got, want)
		}
	}
}

func TestRootFollowsTheFirstComposeFile(t *testing.T) {
	if got := root(stack.Stack{Dir: "/s"}, []string{"/s/sub/a.yml", "/s/b.yml"}); got != "/s/sub" {
		t.Errorf("got %s", got)
	}
	if got := root(stack.Stack{Dir: "/s", Files: []string{"/x/a.yml"}}, []string{"/x/a.yml"}); got != "/s" {
		t.Errorf("pinned: got %s", got)
	}
}

func TestUnseenFolderCountsAsAnotherOwnerInAContainer(t *testing.T) {
	list := []compose.Container{{Project: "app", Dir: "/not/mounted"}}
	if got := otherOwner(t.TempDir(), compose.Model{Name: "app"}, list, true); got != "/not/mounted" {
		t.Errorf("got %q", got)
	}
}

func TestHealthNeedsNoPassword(t *testing.T) {
	r := httptest.NewRequest("GET", "/healthz", nil)
	r.Host = "box.lan"
	w := httptest.NewRecorder()
	newServer(t, "pw").ServeHTTP(w, r)
	if w.Code != 200 {
		t.Errorf("got %d", w.Code)
	}
}

func TestWillNotStopItself(t *testing.T) {
	id := strings.Repeat("ab", 32)
	f := filepath.Join(t.TempDir(), "mountinfo")
	os.WriteFile(f, []byte("612 600 254:1 /var/lib/docker/containers/"+id+"/hostname /etc/hostname rw - ext4 /dev/vda1 rw\n"), 0o600)
	s := &Server{self: ownContainer(f)}
	list := []compose.Container{{ID: id, Project: "home", Service: "stackyard"}, {ID: "x", Project: "home", Service: "web"}}
	for _, tc := range []struct {
		project  string
		action   compose.Action
		services []string
		want     bool
	}{
		{"home", compose.Redeploy, nil, true}, {"home", compose.Down, nil, true}, {"home", compose.Restart, []string{"stackyard"}, true},
		{"home", compose.Pull, nil, false}, {"home", compose.Redeploy, []string{"web"}, false}, {"other", compose.Down, nil, false},
	} {
		if got := s.hostsUs(compose.Model{Name: tc.project}, tc.action, tc.services, list); got != tc.want {
			t.Errorf("%+v: got %v", tc, got)
		}
	}
}
