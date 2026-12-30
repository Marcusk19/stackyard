package registry

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var (
	v1   = "sha256:" + strings.Repeat("1", 64)
	v2   = "sha256:" + strings.Repeat("2", 64)
	auth = "Basic " + base64.StdEncoding.EncodeToString([]byte("me:s3cret"))
)

func config(t *testing.T, content string) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(f, []byte(strings.ReplaceAll(content, "LOGIN", strings.TrimPrefix(auth, "Basic "))), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

// wire answers requests by "METHOD scheme://host/path" and records what was sent.
type wire struct {
	answers map[string]func(r *http.Request) *http.Response
	sent    []string
}

func (w *wire) RoundTrip(r *http.Request) (*http.Response, error) {
	key := r.Method + " " + r.URL.Scheme + "://" + r.URL.Host + r.URL.Path
	w.sent = append(w.sent, strings.TrimSpace(key+" "+r.Header.Get("Authorization")))
	if f := w.answers[key]; f != nil {
		res := f(r)
		res.Request = r
		return res, nil
	}
	return nil, errors.New("connection refused")
}

func answer(code int, body string, header ...string) func(*http.Request) *http.Response {
	return func(*http.Request) *http.Response {
		h := http.Header{}
		for i := 0; i < len(header); i += 2 {
			h.Add(header[i], header[i+1])
		}
		return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body))}
	}
}

// needs answers with the digest only when the right header comes along.
func needs(want, realm string) func(*http.Request) *http.Response {
	return func(r *http.Request) *http.Response {
		if r.Header.Get("Authorization") == want {
			return answer(200, "", "Docker-Content-Digest", v2)(r)
		}
		return answer(401, "", "WWW-Authenticate", realm)(r)
	}
}

func TestParse(t *testing.T) {
	for ref, want := range map[string]string{
		"docker.io/library/nginx:latest": "https://registry-1.docker.io/v2/library/nginx/manifests/latest",
		"ghcr.io/me/app:v1.2":            "https://ghcr.io/v2/me/app/manifests/v1.2",
		"reg.lan:5000/a/b:1":             "https://reg.lan:5000/v2/a/b/manifests/1",
		"localhost:5000/app:latest":      "http://localhost:5000/v2/app/manifests/latest",
		"127.0.0.1:5000/app:latest":      "http://127.0.0.1:5000/v2/app/manifests/latest",
		"[::1]:5000/app:latest":          "http://[::1]:5000/v2/app/manifests/latest",
		"localhost.evil.io/app:latest":   "https://localhost.evil.io/v2/app/manifests/latest",
	} {
		if img, err := parse(ref); err != nil || img.url() != want {
			t.Errorf("%s: got %s, %v", ref, img.url(), err)
		}
	}
	for _, ref := range []string{"", "nginx", "x.io/app", "u:p@x.io/app:1", "x.io/../app:1", "x.io/app?x:1", "x.io/app:1/2", "x.io#/app:1", "x.io/a b:1"} {
		if img, err := parse(ref); err == nil {
			t.Errorf("%q was accepted as %s", ref, img.url())
		}
	}
}

// A real server, for the headers that Go adds or drops by itself.
func TestTokenFlow(t *testing.T) {
	for name, tc := range map[string]struct{ config, login string }{
		"anonymous":                  {`{}`, ""},
		"with login":                 {`{"auths":{"HOST":{"auth":"LOGIN"}}}`, auth},
		"login for another registry": {`{"auths":{"ghcr.io":{"auth":"LOGIN"}}}`, ""},
	} {
		var host, got string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/token":
				got = r.Header.Get("Authorization")
				if q := r.URL.Query(); q.Get("service") != "reg, inc" || q.Get("scope") != "repository:me/app:pull" || q.Get("keep") != "1" {
					t.Errorf("%s: asked for %s", name, r.URL.RawQuery)
				}
				io.WriteString(w, `{"access_token":"tok"}`)
			case r.Method != "HEAD" || r.URL.Path != "/v2/me/app/manifests/1" || !strings.Contains(r.Header.Get("Accept"), "image.index.v1+json"):
				t.Errorf("%s: unexpected %s %s", name, r.Method, r.URL)
			case r.Header.Get("Authorization") == "Bearer tok":
				w.Header().Set("Docker-Content-Digest", v2)
			default:
				w.Header().Add("WWW-Authenticate", "Basic realm=x")
				w.Header().Add("WWW-Authenticate", `Bearer realm="http://`+host+`/token?keep=1",service="reg, inc",scope="repository:other:push"`)
				w.WriteHeader(401)
			}
		}))
		host = strings.TrimPrefix(srv.URL, "http://")
		c := newClient(http.DefaultTransport, config(t, strings.ReplaceAll(tc.config, "HOST", host)))
		if d, err := c.Digest(t.Context(), host+"/me/app:1"); d != v2 || err != nil || got != tc.login {
			t.Errorf("%s: got %q, %v, token asked with %q", name, d, err, got)
		}
		srv.Close()
	}
}

func TestDockerHub(t *testing.T) {
	for _, key := range []string{"https://index.docker.io/v1/", "docker.io"} {
		w := &wire{answers: map[string]func(*http.Request) *http.Response{
			"HEAD https://registry-1.docker.io/v2/library/nginx/manifests/1": needs("Bearer tok", `Bearer realm="https://auth.docker.io/token",service="registry.docker.io"`),
			"GET https://auth.docker.io/token":                               answer(200, `{"token":"tok"}`),
		}}
		d, err := newClient(w, config(t, `{"auths":{"`+key+`":{"auth":"LOGIN"}}}`)).Digest(t.Context(), "docker.io/library/nginx:1")
		if d != v2 || err != nil || len(w.sent) != 3 || !strings.HasSuffix(w.sent[1], auth) {
			t.Errorf("%s: got %q, %v, sent %q", key, d, err, w.sent)
		}
	}
}

func TestWhereLoginsGo(t *testing.T) {
	const mine, reg = `{"auths":{"x.io":{"auth":"LOGIN"},"localhost:5000":{"auth":"LOGIN"}}}`, "HEAD https://x.io/v2/app/manifests/1"
	manifest := answer(200, "", "Docker-Content-Digest", v2)
	to := func(url string) func(*http.Request) *http.Response { return answer(307, "", "Location", url) }
	basic := func(r *http.Request) *http.Response {
		if r.Header.Get("Authorization") == "" {
			return answer(401, "", "WWW-Authenticate", `Basic realm="x"`)(r)
		}
		return to("https://cdn.x.io/m")(r)
	}
	for name, tc := range map[string]struct {
		ref     string
		answers map[string]func(*http.Request) *http.Response
		ok      bool
		logins  string // the hosts that may see the login
	}{
		"basic":                         {"x.io/app:1", map[string]func(*http.Request) *http.Response{reg: needs(auth, `Basic realm="x"`)}, true, "https://x.io"},
		"plain http on this machine":    {"localhost:5000/app:1", map[string]func(*http.Request) *http.Response{"HEAD http://localhost:5000/v2/app/manifests/1": needs(auth, `Basic realm="x"`)}, true, "http://localhost:5000"},
		"redirect to a subdomain":       {"x.io/app:1", map[string]func(*http.Request) *http.Response{reg: basic, "HEAD https://cdn.x.io/m": manifest}, true, "https://x.io"},
		"redirect to plain http":        {"x.io/app:1", map[string]func(*http.Request) *http.Response{reg: to("http://x.io/m"), "HEAD http://x.io/m": manifest}, false, ""},
		"redirect to this machine":      {"x.io/app:1", map[string]func(*http.Request) *http.Response{reg: to("http://localhost/m"), "HEAD http://localhost/m": manifest}, false, ""},
		"another host asks after that":  {"x.io/app:1", map[string]func(*http.Request) *http.Response{reg: to("https://evil.io/m"), "HEAD https://evil.io/m": answer(401, "", "WWW-Authenticate", `Basic realm="x"`)}, false, ""},
		"token over plain http":         {"x.io/app:1", map[string]func(*http.Request) *http.Response{reg: needs("Bearer tok", `Bearer realm="http://x.io/token"`), "GET http://x.io/token": answer(200, `{"token":"tok"}`)}, false, ""},
		"token from plain http nearby":  {"x.io/app:1", map[string]func(*http.Request) *http.Response{reg: needs("Bearer tok", `Bearer realm="http://localhost/token"`), "GET http://localhost/token": answer(200, `{"token":"tok"}`)}, false, ""},
		"token service sends elsewhere": {"x.io/app:1", map[string]func(*http.Request) *http.Response{reg: needs("Bearer tok", `Bearer realm="https://x.io/token"`), "GET https://x.io/token": to("https://evil.io/token"), "GET https://evil.io/token": answer(200, `{"token":"tok"}`)}, true, "https://x.io"},
	} {
		w := &wire{answers: tc.answers}
		d, err := newClient(w, config(t, mine)).Digest(t.Context(), tc.ref)
		if (d == v2) != tc.ok || (err == nil) != tc.ok {
			t.Errorf("%s: got %q, %v", name, d, err)
		}
		if err != nil && strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%s: the error tells the password: %v", name, err)
		}
		seen := ""
		for _, s := range w.sent {
			if f := strings.SplitN(s, " ", 3); len(f) == 3 && f[2] == auth {
				seen = f[1][:strings.Index(f[1], "/")+2] + strings.Split(f[1], "/")[2]
				if seen != tc.logins {
					t.Errorf("%s: the login went to %s", name, f[1])
				}
			}
		}
		if seen != tc.logins {
			t.Errorf("%s: the login went to %q, want %q. Sent %q", name, seen, tc.logins, w.sent)
		}
	}
}

func TestProblems(t *testing.T) {
	const reg, realm = "HEAD https://x.io/v2/app/manifests/1", `Bearer realm="https://x.io/token"`
	helper, saved := `{"credsStore":"desktop","auths":{"x.io":{}}}`, `{"auths":{"https://x.io":{"auth":"LOGIN"}}}`
	token := func(code int, body string) map[string]func(*http.Request) *http.Response {
		return map[string]func(*http.Request) *http.Response{reg: needs("Bearer tok", realm), "GET https://x.io/token": answer(code, body)}
	}
	only := func(code int, header ...string) map[string]func(*http.Request) *http.Response {
		return map[string]func(*http.Request) *http.Response{reg: answer(code, "", header...)}
	}
	for _, tc := range []struct {
		config  string
		answers map[string]func(*http.Request) *http.Response
		want    string
	}{
		{"", nil, "x.io could not be reached"},
		{"", only(200), "did not say which image"},
		{"", only(200, "Docker-Content-Digest", "sha256:nope"), "did not say which image"},
		{"", only(401), "x.io needs a login"},
		{"", only(404), "x.io does not have this tag"},
		{"", only(429), "x.io is limiting requests"},
		{"", only(503), "error 503"},
		{"", token(429, ""), "x.io is limiting requests"},
		{"", token(403, ""), "x.io needs a login"},
		{"", token(500, ""), "login service of x.io could not be reached"},
		{"", token(200, "<html>"), "login service of x.io could not be reached"},
		{"", token(200, `{"token":"old"}`), "x.io needs a login"},
		{saved, token(401, ""), "x.io refused the login"},
		{helper, token(401, ""), "credential helper"},
		{`{"credHelpers":{"x.io":"ecr-login"}}`, only(401), "credential helper"},
		{helper, token(200, `{"token":"tok"}`), ""}, // a public image needs no login
		{`not json`, token(200, `{"token":"tok"}`), ""},
	} {
		d, err := newClient(&wire{answers: tc.answers}, config(t, tc.config)).Digest(t.Context(), "x.io/app:1")
		if tc.want == "" && (d != v2 || err != nil) || tc.want != "" && (err == nil || d != "" || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%s: got %q, %v", tc.want, d, err)
		}
	}
}
