package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	sessionLife = 12 * time.Hour
	checkEvery  = time.Minute
	maxSessions = 100

	plainCookie  = "stackyard"
	secureCookie = "__Host-stackyard"
)

type tokenHash [sha256.Size]byte

type session struct {
	started time.Time
	ended   context.Context
	end     func()
}

// The monotonic clock stops while the machine sleeps, and the wall clock can be set back.
func (s session) left(now time.Time) time.Duration {
	return sessionLife - max(now.Sub(s.started), now.Round(0).Sub(s.started.Round(0)))
}

type sessions struct {
	clock  clock
	mu     sync.Mutex
	byHash map[tokenHash]session
}

func newSessions(c clock) *sessions {
	return &sessions{clock: c, byHash: map[tokenHash]session{}}
}

func hashToken(token string) tokenHash { return sha256.Sum256([]byte(token)) }

func (s *sessions) start() (token string) {
	random := make([]byte, 32)
	rand.Read(random)
	token = base64.RawURLEncoding.EncodeToString(random)
	hash := hashToken(token)

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.byHash) >= maxSessions {
		s.endOldest()
	}
	ended, end := context.WithCancel(context.Background())
	s.byHash[hash] = session{started: s.clock.now(), ended: ended, end: end}
	s.endWhenOver(hash, checkEvery)
	return token
}

func (s *sessions) endWhenOver(hash tokenHash, wait time.Duration) {
	s.clock.after(wait, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		found, ok := s.byHash[hash]
		if !ok {
			return
		}
		if left := found.left(s.clock.now()); left > 0 {
			s.endWhenOver(hash, min(left, checkEvery))
			return
		}
		found.end()
		delete(s.byHash, hash)
	})
}

func (s *sessions) endOldest() {
	var oldest tokenHash
	var started time.Time
	for hash, each := range s.byHash {
		if started.IsZero() || each.started.Before(started) {
			oldest, started = hash, each.started
		}
	}
	s.byHash[oldest].end()
	delete(s.byHash, oldest)
}

func (s *sessions) end(hash tokenHash) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if found, ok := s.byHash[hash]; ok {
		found.end()
		delete(s.byHash, hash)
	}
}

func (s *sessions) endOf(r *http.Request) {
	for _, c := range r.CookiesNamed(cookieName(r)) {
		s.end(hashToken(c.Value))
	}
}

func (s *sessions) of(r *http.Request) (session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range r.CookiesNamed(cookieName(r)) {
		if found, ok := s.byHash[hashToken(c.Value)]; ok && found.left(s.clock.now()) > 0 {
			return found, true
		}
	}
	return session{}, false
}

func browserUsesHTTPS(r *http.Request) bool {
	nearestBrowser, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return r.TLS != nil || strings.EqualFold(strings.TrimSpace(nearestBrowser), "https")
}

func cookieName(r *http.Request) string {
	if browserUsesHTTPS(r) {
		return secureCookie
	}
	return plainCookie
}

func sessionCookie(r *http.Request, token string) *http.Cookie {
	c := &http.Cookie{
		Name:     cookieName(r),
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionLife.Seconds()),
		Secure:   browserUsesHTTPS(r),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	}
	if token == "" {
		c.MaxAge = -1
	}
	return c
}
