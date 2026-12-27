package server

import (
	"fmt"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	logWindow         = time.Minute
	maxLinesPerWindow = 30
	maxForwardedBytes = 100
)

type failureLog struct {
	clock  clock
	printf func(format string, args ...any)

	mu       sync.Mutex
	since    time.Time
	lines    int
	unlisted int
}

func (l *failureLog) add(r *http.Request, wait time.Duration) {
	line := "Failed login from " + describePeer(r) + "."
	if wait > 0 {
		line += fmt.Sprintf(" Refusing logins from this address for %s.", wait)
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.now()
	if now.Sub(l.since) >= logWindow {
		l.since, l.lines = now, 0
	}
	if l.lines < maxLinesPerWindow {
		l.lines++
		l.printf("%s", line)
		return
	}
	if l.unlisted == 0 {
		l.clock.after(l.since.Add(logWindow).Sub(now), l.reportUnlisted)
	}
	l.unlisted++
}

func (l *failureLog) reportUnlisted() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.printf("%d more failed logins were not listed.", l.unlisted)
	l.unlisted = 0
}

func peerAddr(r *http.Request) netip.Addr {
	peer, _ := netip.ParseAddrPort(r.RemoteAddr)
	return peer.Addr().Unmap()
}

func describePeer(r *http.Request) string {
	peer := "an unknown address"
	if a := peerAddr(r); a.IsValid() {
		peer = a.String()
	}
	forwarded := strings.Join(r.Header.Values("X-Forwarded-For"), ", ")
	if forwarded == "" {
		return peer
	}
	return fmt.Sprintf("%s (X-Forwarded-For, as claimed by the client or proxy: %s)", peer, quoteEnd(forwarded, maxForwardedBytes))
}

func quoteEnd(s string, limit int) string {
	if cut := len(s) - limit; cut > 0 {
		s = "..." + s[cut:]
	}
	return strconv.QuoteToASCII(s)
}
