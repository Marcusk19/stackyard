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
	maxSessions = 100

	plainCookie  = "stackyard"
	secureCookie = "__Host-stackyard"
)

type tokenHash [sha256.Size]byte

type session struct {
	expires time.Time
	ended   context.Context
	end     func()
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
	ended, cancel := context.WithCancel(context.Background())
	stopTimer := s.clock.after(sessionLife, func() { s.end(hash) })
	s.byHash[hash] = session{
		expires: s.clock.now().Add(sessionLife),
		ended:   ended,
		end:     func() { stopTimer(); cancel() },
	}
	return token
}

func (s *sessions) endOldest() {
	var oldest tokenHash
	var expires time.Time
	for hash, each := range s.byHash {
		if expires.IsZero() || each.expires.Before(expires) {
			oldest, expires = hash, each.expires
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
		if found, ok := s.byHash[hashToken(c.Value)]; ok && s.clock.now().Before(found.expires) {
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
