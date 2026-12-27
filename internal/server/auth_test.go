package server

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
	"unsafe"

	"github.com/Marcusk19/stackyard/internal/compose"
	"github.com/Marcusk19/stackyard/internal/jobs"
	"github.com/Marcusk19/stackyard/internal/stack"
)

type fakeTimer struct {
	at time.Time
	f  func()
}

type fakeClock struct {
	mu     sync.Mutex
	time   time.Time
	timers map[*fakeTimer]bool
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.time
}

func (c *fakeClock) after(d time.Duration, f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.timers[&fakeTimer{c.time.Add(d), f}] = true
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.time = c.time.Add(d)
	var due []func()
	for timer := range c.timers {
		if !timer.at.After(c.time) {
			due = append(due, timer.f)
			delete(c.timers, timer)
		}
	}
	c.mu.Unlock()
	for _, f := range due {
		f()
	}
}

// moveWall moves only the wall clock, as a machine that sleeps or a clock that is set does. Timers and the monotonic clock stay.
func (c *fakeClock) moveWall(t *testing.T, by time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	before := c.time
	// A time.Time with a monotonic reading keeps its wall seconds from bit 30 of its first word.
	*(*uint64)(unsafe.Pointer(&c.time)) += uint64(int64(by/time.Second)) << 30
	if c.time.Sub(before) != 0 || c.time.Round(0).Sub(before.Round(0)) != by {
		t.Fatal("cannot move the wall clock alone, because time.Time changed")
	}
}

type authTest struct {
	*testing.T
	clock *fakeClock
	srv   *Server
	h     http.Handler
	logMu sync.Mutex
	log   []string
}

func newAuthTest(t *testing.T, password string) *authTest {
	t.Helper()
	reg, err := stack.Open(filepath.Join(t.TempDir(), "s.json"))
	if err != nil {
		t.Fatal(err)
	}
	a := &authTest{T: t, clock: &fakeClock{time: time.Unix(1_800_000_000, 0), timers: map[*fakeTimer]bool{}}}
	a.srv = New(reg, nil, password, "", fstest.MapFS{"index.html": {Data: []byte("page")}, "app.js": {Data: []byte("js")}})
	a.srv.auth = newAuth(password, clock{a.clock.now, a.clock.after}, func(format string, args ...any) {
		a.logMu.Lock()
		defer a.logMu.Unlock()
		a.log = append(a.log, fmt.Sprintf(format, args...))
	})
	a.h = a.srv.Handler()
	return a
}

type change func(*http.Request)

func basic(password string) change { return func(r *http.Request) { r.SetBasicAuth("x", password) } }
func from(addr string) change      { return func(r *http.Request) { r.RemoteAddr = addr } }
func header(k, v string) change    { return func(r *http.Request) { r.Header.Set(k, v) } }
func with(c *http.Cookie) change   { return func(r *http.Request) { r.AddCookie(c) } }

func (a *authTest) do(method, path, body string, changes ...change) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "box.lan"
	for _, c := range changes {
		c(r)
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w
}

func (a *authTest) login(password string, changes ...change) *httptest.ResponseRecorder {
	return a.do("POST", "/api/session", `{"password":"`+password+`"}`, changes...)
}

func (a *authTest) cookie(changes ...change) *http.Cookie {
	a.Helper()
	w := a.login("pw", changes...)
	if cookies := w.Result().Cookies(); w.Code == 204 && len(cookies) == 1 {
		return cookies[0]
	}
	a.Fatalf("login: got %d %s", w.Code, w.Body)
	return nil
}

func (a *authTest) want(what string, w *httptest.ResponseRecorder, code int) {
	a.Helper()
	if w.Code != code {
		a.Errorf("%s: got %d %s, want %d", what, w.Code, strings.TrimSpace(w.Body.String()), code)
	}
}

func TestOnlyThePageIsOpenWithoutALogin(t *testing.T) {
	a := newAuthTest(t, "pw")
	for path, code := range map[string]int{
		"/": 200, "/app.js": 200, "/healthz": 200, "/api/session": 200,
		"/api/stacks": 401, "/api/events": 401, "/api/stacks/x/job/stream": 401, "/api/stacks/x/logs/y": 401,
		"/api/browse": 401, "/api/nope": 401, "/api/": 401, "/api/session/x": 401, "/%61pi/stacks": 401,
	} {
		w := a.do("GET", path, "")
		a.want(path, w, code)
		if w.Header().Get("WWW-Authenticate") != "" {
			t.Errorf("%s makes the browser show its own prompt", path)
		}
	}
	a.want("write to the page", a.do("POST", "/", ""), 405)
	a.want("other method on the session", a.do("PUT", "/api/session", "{}"), 401)
}

func TestLoginGivesASession(t *testing.T) {
	a := newAuthTest(t, "pw")
	if got := a.do("GET", "/api/session", "").Body.String(); got != `{"active":false,"password":true}`+"\n" {
		t.Errorf("before: %s", got)
	}
	c := a.cookie()
	a.want("with session", a.do("GET", "/api/stacks", "", with(c)), 200)
	if got := a.do("GET", "/api/session", "", with(c)).Body.String(); got != `{"active":true,"password":true}`+"\n" {
		t.Errorf("after: %s", got)
	}
	a.want("made-up token", a.do("GET", "/api/stacks", "", with(&http.Cookie{Name: plainCookie, Value: strings.Repeat("A", 43)})), 401)
	a.want("a bad cookie beside the good one", a.do("GET", "/api/stacks", "", with(&http.Cookie{Name: plainCookie, Value: "x"}), with(c)), 200)
	if other := a.cookie(); other.Value == c.Value || len(c.Value) != 43 {
		t.Errorf("tokens: %q %q", c.Value, other.Value)
	}
}

func TestCookieFlags(t *testing.T) {
	viaTLS := func(r *http.Request) { r.TLS = &tls.ConnectionState{} }
	for _, tc := range []struct {
		name   string
		scheme change
		https  bool
	}{
		{"plain", func(*http.Request) {}, false},
		{"proxy without tls", header("X-Forwarded-Proto", "http"), false},
		{"tls", viaTLS, true},
		{"proxy with tls", header("X-Forwarded-Proto", "https"), true},
		{"two proxies", header("X-Forwarded-Proto", "https, http"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAuthTest(t, "pw")
			c := a.cookie(tc.scheme)
			name := map[bool]string{false: "stackyard", true: "__Host-stackyard"}[tc.https]
			if c.Name != name || c.Secure != tc.https || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" || c.MaxAge != 12*60*60 {
				t.Errorf("got %s", c)
			}
			a.want("same scheme", a.do("GET", "/api/stacks", "", with(c), tc.scheme), 200)
			gone := a.do("DELETE", "/api/session", "", with(c), tc.scheme).Result().Cookies()[0]
			if gone.Name != name || gone.MaxAge != -1 || gone.Value != "" || gone.Secure != tc.https || gone.Path != "/" {
				t.Errorf("clearing: got %s", gone)
			}
		})
	}
	a := newAuthTest(t, "pw")
	planted := a.cookie()
	a.want("a sibling subdomain can set the plain name", a.do("GET", "/api/stacks", "", with(planted), viaTLS), 401)
}

func TestSessionsExpireHoweverBusyTheyAre(t *testing.T) {
	a := newAuthTest(t, "pw")
	c := a.cookie()
	for range 11 {
		a.clock.advance(time.Hour)
		a.want("in use", a.do("GET", "/api/stacks", "", with(c)), 200)
	}
	a.clock.advance(time.Hour - time.Second)
	a.want("just before", a.do("GET", "/api/stacks", "", with(c)), 200)
	a.clock.advance(time.Second)
	a.want("after 12 hours", a.do("GET", "/api/stacks", "", with(c)), 401)
	if n := len(a.srv.auth.sessions.byHash); n != 0 {
		t.Errorf("%d expired sessions kept", n)
	}
}

func TestSessionsEndWhenEitherClockSays12Hours(t *testing.T) {
	a := newAuthTest(t, "pw")
	a.clock.time = time.Now()
	slept := a.cookie()
	a.clock.moveWall(t, 13*time.Hour)
	a.want("after the machine slept for 13 hours", a.do("GET", "/api/stacks", "", with(slept)), 401)

	setBack := a.cookie()
	a.clock.moveWall(t, -time.Hour)
	a.clock.advance(sessionLife - time.Second)
	a.want("just before, with the clock set back", a.do("GET", "/api/stacks", "", with(setBack)), 200)
	a.clock.advance(time.Second)
	a.want("12 hours later, with the clock set back", a.do("GET", "/api/stacks", "", with(setBack)), 401)
}

func TestLogoutEndsOnlyThatSession(t *testing.T) {
	a := newAuthTest(t, "pw")
	mine, other := a.cookie(), a.cookie()
	a.want("logout", a.do("DELETE", "/api/session", "", with(mine)), 204)
	a.want("stolen copy", a.do("GET", "/api/stacks", "", with(mine)), 401)
	a.want("other browser", a.do("GET", "/api/stacks", "", with(other)), 200)
	a.want("logout again", a.do("DELETE", "/api/session", "", with(mine)), 204)
}

func TestLoggingInAgainReplacesTheSession(t *testing.T) {
	a := newAuthTest(t, "pw")
	old := a.cookie()
	a.cookie(with(old))
	a.want("old session", a.do("GET", "/api/stacks", "", with(old)), 401)
}

func TestSessionsAreBounded(t *testing.T) {
	a := newAuthTest(t, "pw")
	first := a.cookie()
	a.clock.advance(time.Second)
	second := a.cookie()
	for range maxSessions - 1 {
		a.clock.advance(time.Second)
		a.cookie()
	}
	if n := len(a.srv.auth.sessions.byHash); n != maxSessions {
		t.Errorf("%d sessions", n)
	}
	a.want("oldest", a.do("GET", "/api/stacks", "", with(first)), 401)
	a.want("next", a.do("GET", "/api/stacks", "", with(second)), 200)
}

func TestScriptsUseBasicAuth(t *testing.T) {
	a := newAuthTest(t, "pw")
	a.want("right", a.do("GET", "/api/stacks", "", basic("pw")), 200)
	for _, wrong := range []string{"", "p", "pwd", "PW", strings.Repeat("pw", 5000)} {
		b := newAuthTest(t, "pw")
		b.want("wrong", b.do("GET", "/api/stacks", "", basic(wrong)), 401)
		b.want("as user name", b.do("GET", "/api/stacks", "", func(r *http.Request) { r.SetBasicAuth("pw", wrong) }), 401)
	}
	if got := a.do("GET", "/api/stacks", "", basic("pw")).Result().Cookies(); len(got) != 0 {
		t.Errorf("scripts got a cookie: %v", got)
	}
}

func TestBrowsersMustUseTheLoginPage(t *testing.T) {
	a := newAuthTest(t, "pw")
	for name, browser := range map[string]change{
		"fetch metadata":            header("Sec-Fetch-Site", "same-origin"),
		"plain http to the network": header("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Chrome/141.0.0.0 Safari/537.36"),
	} {
		for range 2 * freeGuesses {
			a.want(name+", remembered password", a.do("GET", "/api/stacks", "", basic("pw"), browser), 401)
			a.want(name+", old password", a.do("GET", "/api/stacks", "", basic("wrong"), browser), 401)
		}
		a.want(name+", with a session", a.do("GET", "/api/stacks", "", basic("wrong"), browser, with(a.cookie())), 200)
	}
	a.want("curl", a.do("GET", "/api/stacks", "", basic("pw"), header("User-Agent", "curl/8.11.1")), 200)
	a.want("node", a.do("GET", "/api/stacks", "", basic("pw"), header("User-Agent", "node"), header("Sec-Fetch-Mode", "cors")), 200)
	if len(a.log) != 0 {
		t.Errorf("logged %q", a.log)
	}
}

func TestOtherSitesCannotLogInOrOut(t *testing.T) {
	a := newAuthTest(t, "pw")
	c := a.cookie()
	for _, h := range []change{
		header("Origin", "https://evil.example"), header("Origin", "http://other.box.lan"), header("Origin", "null"),
		header("Sec-Fetch-Site", "cross-site"), header("Sec-Fetch-Site", "same-site"),
	} {
		a.want("login", a.login("pw", h), 403)
		a.want("logout", a.do("DELETE", "/api/session", "", with(c), h), 403)
		a.want("write", a.do("DELETE", "/api/stacks/x", "", with(c), h), 403)
		for range 2 * freeGuesses {
			a.want("guess", a.login("wrong", h), 403)
		}
	}
	a.want("still logged in", a.do("GET", "/api/stacks", "", with(c)), 200)
	a.want("not counted as guesses", a.login("pw", header("Origin", "http://box.lan"), header("Sec-Fetch-Site", "same-origin")), 204)
}

func TestGuessingIsSlowedDown(t *testing.T) {
	form := func(a *authTest, pw string) *httptest.ResponseRecorder { return a.login(pw) }
	script := func(a *authTest, pw string) *httptest.ResponseRecorder {
		return a.do("GET", "/api/stacks", "", basic(pw))
	}
	for name, try := range map[string]func(*authTest, string) *httptest.ResponseRecorder{"form": form, "script": script} {
		t.Run(name, func(t *testing.T) {
			a := newAuthTest(t, "pw")
			c := a.cookie()
			for i := range freeGuesses {
				a.want(fmt.Sprint("guess ", i), try(a, "wrong"), 401)
			}
			for _, seconds := range []int{1, 2, 4, 8, 16, 30, 30} {
				for _, other := range []func(*authTest, string) *httptest.ResponseRecorder{form, script} {
					w := other(a, "pw")
					a.want("right password while waiting", w, 429)
					if got := w.Header().Get("Retry-After"); got != fmt.Sprint(seconds) {
						t.Errorf("Retry-After: got %s, want %d", got, seconds)
					}
				}
				a.want("session while waiting", a.do("GET", "/api/stacks", "", with(c)), 200)
				a.want("session with a wrong password on top", a.do("GET", "/api/stacks", "", with(c), basic("wrong")), 200)
				a.clock.advance(time.Duration(seconds) * time.Second)
				a.want("one more guess", try(a, "wrong"), 401)
			}
			a.clock.advance(longestWait)
			if w := try(a, "pw"); w.Code >= 400 {
				t.Errorf("right password after the wait: got %d", w.Code)
			}
			for range freeGuesses {
				a.want("fresh start after success", try(a, "wrong"), 401)
			}
			a.want("and slowed down again", try(a, "wrong"), 429)
			a.clock.advance(forgetAfter)
			for range freeGuesses {
				a.want("fresh start after a quiet time", try(a, "wrong"), 401)
			}
		})
	}
}

func TestRequestsWithoutAPasswordAreNotGuesses(t *testing.T) {
	a := newAuthTest(t, "pw")
	for range 3 * freeGuesses {
		a.want("no password", a.do("GET", "/api/stacks", ""), 401)
		a.want("stale cookie", a.do("GET", "/api/stacks", "", with(&http.Cookie{Name: plainCookie, Value: "old"})), 401)
		a.want("other scheme", a.do("GET", "/api/stacks", "", header("Authorization", "Bearer x")), 401)
		a.want("empty form", a.login(""), 400)
		a.want("broken form", a.do("POST", "/api/session", "{"), 400)
		a.want("huge form", a.login(strings.Repeat("x", maxLoginBody)), 400)
		a.want("state", a.do("GET", "/api/session", "", basic("wrong")), 200)
	}
	a.want("login", a.login("pw"), 204)
	if len(a.log) != 0 {
		t.Errorf("logged %q", a.log)
	}
}

func TestGuessersAreToldApartByDirectAddress(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		same bool
	}{
		{"192.0.2.1:1", "192.0.2.1:2", true},
		{"192.0.2.1:1", "192.0.2.2:1", false},
		{"192.0.2.1:1", "[::ffff:192.0.2.1]:1", true},
		{"[2001:db8:1:2::1]:1", "[2001:db8:1:2:ffff::9]:1", true},
		{"[2001:db8:1:2::1]:1", "[2001:db8:1:3::1]:1", false},
		{"127.0.0.1:1", "127.9.8.7:1", true},
		{"127.0.0.1:1", "[::1]:1", true},
	} {
		a := newAuthTest(t, "pw")
		for i := range freeGuesses {
			a.want("guess", a.login("wrong", from(tc.a), header("X-Forwarded-For", fmt.Sprint("10.0.0.", i))), 401)
		}
		a.want(tc.a+" itself", a.login("pw", from(tc.a), header("X-Forwarded-For", "10.9.9.9")), 429)
		a.want(tc.a+" then "+tc.b, a.login("pw", from(tc.b)), map[bool]int{true: 429, false: 204}[tc.same])
	}
}

func TestParallelGuessesCannotSlipThrough(t *testing.T) {
	a := newAuthTest(t, "pw")
	var judged, refused atomic.Int32
	var all sync.WaitGroup
	start := make(chan struct{})
	for i := range 300 {
		all.Add(1)
		go func() {
			defer all.Done()
			<-start
			w := a.login("wrong")
			if i%2 == 0 {
				w = a.do("GET", "/api/stacks", "", basic("wrong"))
			}
			switch w.Code {
			case 401:
				judged.Add(1)
			case 429:
				refused.Add(1)
			}
		}()
	}
	close(start)
	all.Wait()
	if judged.Load() > freeGuesses || refused.Load() < 300-freeGuesses {
		t.Errorf("%d guesses were judged, %d refused", judged.Load(), refused.Load())
	}
}

func TestManyAddressesShareOneLimitOnceTheTableIsFull(t *testing.T) {
	fake := &fakeClock{time: time.Unix(1_800_000_000, 0)}
	l := newGuessLimiter(clock{now: fake.now})
	wrong, right := func() bool { return false }, func() bool { return true }
	address := func(i int) guesser {
		return guesserAt(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}))
	}
	judged := 0
	for i := range 3 * maxGuessers {
		if result, _ := l.guess(address(i), wrong); result == guessWrong {
			judged++
		}
	}
	if judged != maxGuessers+freeGuesses || len(l.wrong) != maxGuessers+1 {
		t.Errorf("judged %d guesses, remember %d addresses", judged, len(l.wrong))
	}
	if result, _ := l.guess(address(0), right); result != guessRight {
		t.Error("an address in the table has its own limit")
	}
	fake.advance(forgetAfter)
	l.guess(address(1<<20), wrong)
	if len(l.wrong) != 1 {
		t.Errorf("quiet addresses are kept: %d", len(l.wrong))
	}
}

func TestFailedLoginsAreLogged(t *testing.T) {
	a := newAuthTest(t, "pw")
	a.login("hunter2", from("192.0.2.7:55"))
	a.do("GET", "/api/stacks", "", basic("hunter2"), from("[2001:db8::7]:55"), header("X-Forwarded-For", "1.2.3.4\r\nFailed login\x1b[2J\u202e"))
	a.login("hunter2", from("192.0.2.8:55"), header("X-Forwarded-For", strings.Repeat("9", 100_000)+", 5.6.7.8"))
	want := []string{
		`Failed login from 192.0.2.7.`,
		`Failed login from 2001:db8::7 (X-Forwarded-For, as claimed by the client or proxy: "1.2.3.4\r\nFailed login\x1b[2J\u202e").`,
		`Failed login from 192.0.2.8 (X-Forwarded-For, as claimed by the client or proxy: "...` + strings.Repeat("9", 91) + `, 5.6.7.8").`,
	}
	if !slices.Equal(a.log, want) {
		t.Errorf("got\n%s", strings.Join(a.log, "\n"))
	}
	for range freeGuesses {
		a.login("hunter2", from("192.0.2.7:55"))
	}
	if last := a.log[len(a.log)-1]; last != "Failed login from 192.0.2.7. Refusing logins from this address for 1s." || len(a.log) != 7 {
		t.Errorf("wait: got %d lines, last %s", len(a.log), last)
	}
	if all := strings.Join(a.log, ""); strings.Contains(all, "hunter2") || strings.Contains(all, "Basic") {
		t.Error("a password was logged")
	}
}

func TestAFloodDoesNotFillTheLog(t *testing.T) {
	a := newAuthTest(t, "pw")
	for i := range 200 {
		a.login("wrong", from(fmt.Sprintf("10.0.0.%d:1", i)))
	}
	if len(a.log) != maxLinesPerWindow {
		t.Errorf("%d lines", len(a.log))
	}
	a.clock.advance(logWindow)
	if last := a.log[len(a.log)-1]; last != "170 more failed logins were not listed." || len(a.log) != maxLinesPerWindow+1 {
		t.Errorf("%d lines, last %s", len(a.log), last)
	}
	a.login("wrong", from("10.0.1.1:1"))
	if last := a.log[len(a.log)-1]; last != "Failed login from 10.0.1.1." {
		t.Errorf("next window: %s", last)
	}
}

func TestWithoutAPasswordThereIsNoLogin(t *testing.T) {
	a := newAuthTest(t, "")
	local := func(r *http.Request) { r.Host = "localhost:8420" }
	a.want("api", a.do("GET", "/api/stacks", "", local), 200)
	a.want("another name", a.do("GET", "/", ""), 403)
	a.want("another name for the session", a.do("GET", "/api/session", ""), 403)
	if got := a.do("GET", "/api/session", "", local).Body.String(); got != `{"active":true,"password":false}`+"\n" {
		t.Errorf("state: %s", got)
	}
	for _, w := range []*httptest.ResponseRecorder{a.login("any", local), a.do("DELETE", "/api/session", "", local)} {
		a.want("login and logout", w, 204)
		if len(w.Result().Cookies()) != 0 {
			t.Error("set a cookie")
		}
	}
}

const chattyDocker = `#!/bin/sh
case "$*" in
"compose version") echo "Docker Compose version v2.0.0" ;;
"ps "*) echo aa ;;
"inspect "*) echo '[{"Id":"aa","Name":"/a","State":{"Status":"running"},"Config":{"Labels":{"com.docker.compose.project":"app","com.docker.compose.service":"web"}}}]' ;;
"logs "*) while :; do echo tick; sleep 0.05; done ;;
esac
`

func TestStreamsEndWithTheirSession(t *testing.T) {
	bin, dir := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(bin, "docker"), []byte(chattyDocker), 0o755)
	os.WriteFile(filepath.Join(dir, "compose.yaml"), []byte("name: app\nservices: {web: {image: x}}\n"), 0o644)
	t.Setenv("PATH", bin+":/usr/bin:/bin")

	for name, stop := range map[string]func(*authTest, *http.Cookie){
		"logout": func(a *authTest, c *http.Cookie) { a.do("DELETE", "/api/session", "", with(c)) },
		"expiry": func(a *authTest, _ *http.Cookie) { a.clock.advance(sessionLife) },
		"expiry while the machine slept": func(a *authTest, _ *http.Cookie) {
			a.clock.moveWall(a.T, 13*time.Hour)
			a.clock.advance(time.Minute)
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newAuthTest(t, "pw")
			a.clock.time = time.Now()
			a.srv.engines = compose.Detect(t.Context())
			st, err := a.srv.registry.Add(stack.Stack{Engine: "docker", Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			finishJob := make(chan struct{})
			job, err := a.srv.jobs.Start(st.ID, "p", "deploy", nil, func(ctx context.Context, out io.Writer) error {
				fmt.Fprintln(out, "working")
				select {
				case <-finishJob:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			if err != nil {
				t.Fatal(err)
			}
			web := httptest.NewServer(a.h)
			t.Cleanup(web.Close)
			open := func(path string, change change) *bufio.Reader {
				r, _ := http.NewRequestWithContext(t.Context(), "GET", web.URL+path, nil)
				change(r)
				res, err := web.Client().Do(r)
				if err != nil || res.StatusCode != 200 {
					t.Fatalf("%s: %v %v", path, res, err)
				}
				t.Cleanup(func() { res.Body.Close() })
				return bufio.NewReader(res.Body)
			}

			c := a.cookie()
			streams := map[string]*bufio.Reader{}
			for path, first := range map[string]string{"/api/events": "changed", "/api/stacks/" + st.ID + "/job/stream": "output", "/api/stacks/" + st.ID + "/logs/aa": "log"} {
				streams[path] = open(path, with(c))
				if first == "changed" {
					a.srv.feed.publish()
				}
				if line, err := streams[path].ReadString('\n'); line != "event: "+first+"\n" {
					t.Fatalf("%s: got %q %v", path, line, err)
				}
			}
			script := open("/api/events", basic("pw"))

			stop(a, c)
			for path, stream := range streams {
				done := make(chan string)
				go func() { rest, _ := io.ReadAll(stream); done <- string(rest) }()
				select {
				case rest := <-done:
					if strings.Contains(rest, "event: end") {
						t.Errorf("%s claims the container stopped", path)
					}
				case <-time.After(20 * time.Second):
					t.Fatalf("%s is still open", path)
				}
			}
			a.srv.feed.publish()
			if line, _ := script.ReadString('\n'); line != "event: changed\n" {
				t.Errorf("a script's stream ended too: %q", line)
			}
			if state := job.Info().State; state != jobs.Running {
				t.Errorf("the job is %s", state)
			}
			close(finishJob)
			a.srv.jobs.Shutdown(t.Context())
			if state := job.Info().State; state != jobs.Succeeded {
				t.Errorf("the job ended as %s", state)
			}
		})
	}
}
