package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
)

const maxLoginBody = 64 << 10

type auth struct {
	password [sha256.Size]byte
	sessions *sessions
	guesses  *guessLimiter
	failures *failureLog
}

func newAuth(password string, c clock, printf func(string, ...any)) *auth {
	if password == "" {
		return nil
	}
	return &auth{
		password: sha256.Sum256([]byte(password)),
		sessions: newSessions(c),
		guesses:  newGuessLimiter(c),
		failures: &failureLog{clock: c, printf: printf},
	}
}

type handler = func(http.ResponseWriter, *http.Request) error

func (s *Server) routes(api, page http.Handler) http.Handler {
	mux := http.NewServeMux()
	for pattern, h := range map[string]handler{
		"GET /api/session":    s.sessionState,
		"POST /api/session":   s.login,
		"DELETE /api/session": s.logout,
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := h(w, r); err != nil {
				writeError(w, err)
			}
		})
	}
	mux.Handle("/api/", s.needLogin(api))
	static := http.NewServeMux()
	static.Handle("GET /", page)
	mux.Handle("/", static)
	return mux
}

type sessionKey struct{}

func (s *Server) needLogin(next http.Handler) http.Handler {
	if s.auth == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if found, ok := s.auth.sessions.of(r); ok {
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, found)))
			return
		}
		_, password, given := r.BasicAuth()
		if !given || fromBrowser(r) {
			writeError(w, httpError{http.StatusUnauthorized, "Wrong or missing password."})
			return
		}
		if err := s.auth.check(w, r, password); err != nil {
			writeError(w, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Browsers send no Sec-Fetch headers over plain HTTP to a network address.
func fromBrowser(r *http.Request) bool {
	return r.Header.Get("Sec-Fetch-Site") != "" || strings.HasPrefix(r.UserAgent(), "Mozilla/")
}

func (a *auth) check(w http.ResponseWriter, r *http.Request, password string) error {
	given := sha256.Sum256([]byte(password))
	result, wait := a.guesses.guess(guesserAt(peerAddr(r)), func() bool {
		return subtle.ConstantTimeCompare(given[:], a.password[:]) == 1
	})
	switch result {
	case guessRight:
		return nil
	case guessWrong:
		a.failures.add(r, wait)
		return httpError{http.StatusUnauthorized, "Wrong password."}
	default:
		seconds := int(math.Ceil(wait.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		return httpError{http.StatusTooManyRequests, fmt.Sprintf("Too many wrong passwords. Try again in %d s.", seconds)}
	}
}

func (s *Server) sessionState(w http.ResponseWriter, r *http.Request) error {
	active := s.auth == nil
	if !active {
		_, active = s.auth.sessions.of(r)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"password": s.auth != nil, "active": active})
	return nil
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) error {
	if s.auth != nil {
		r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
		var in struct{ Password string }
		if err := readJSON(r, &in); err != nil {
			return err
		}
		if in.Password == "" {
			return bad("Enter the password.")
		}
		if err := s.auth.check(w, r, in.Password); err != nil {
			return err
		}
		s.auth.sessions.endOf(r)
		http.SetCookie(w, sessionCookie(r, s.auth.sessions.start()))
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) error {
	if s.auth != nil {
		s.auth.sessions.endOf(r)
		http.SetCookie(w, sessionCookie(r, ""))
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func untilLogout(h handler) handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		opened, ok := r.Context().Value(sessionKey{}).(session)
		if !ok {
			return h(w, r)
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer context.AfterFunc(opened.ended, cancel)()
		return h(w, r.WithContext(ctx))
	}
}
