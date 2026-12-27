package server

import (
	"net/netip"
	"sync"
	"time"
)

const (
	freeGuesses = 5
	firstWait   = time.Second
	longestWait = 30 * time.Second
	forgetAfter = 15 * time.Minute
	maxGuessers = 1024
)

type guesser netip.Prefix

var (
	thisMachine  = guesser(netip.MustParsePrefix("127.0.0.0/8"))
	everyoneElse = guesser{}
)

type wrongGuesses struct {
	count     int
	last      time.Time
	waitUntil time.Time
}

type guessLimiter struct {
	clock clock
	mu    sync.Mutex
	wrong map[guesser]wrongGuesses
}

type outcome int

const (
	guessRight outcome = iota
	guessWrong
	guessRefused
)

func newGuessLimiter(c clock) *guessLimiter {
	return &guessLimiter{clock: c, wrong: map[guesser]wrongGuesses{}}
}

func guesserAt(a netip.Addr) guesser {
	a = a.Unmap().WithZone("")
	switch {
	case !a.IsValid():
		return everyoneElse
	case a.IsLoopback():
		return thisMachine
	case a.Is4():
		return guesser(netip.PrefixFrom(a, 32))
	}
	return guesser(netip.PrefixFrom(a, 64).Masked())
}

func waitAfter(wrong int) time.Duration {
	if wrong < freeGuesses {
		return 0
	}
	wait := firstWait
	for range wrong - freeGuesses {
		wait = min(2*wait, longestWait)
	}
	return wait
}

func (l *guessLimiter) guess(from guesser, isRight func() bool) (outcome, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.now()
	if _, known := l.wrong[from]; !known && len(l.wrong) >= maxGuessers {
		l.forgetQuiet(now)
		if len(l.wrong) >= maxGuessers {
			from = everyoneElse
		}
	}
	w := l.wrong[from]
	if now.Before(w.waitUntil) {
		return guessRefused, w.waitUntil.Sub(now)
	}
	if isRight() {
		delete(l.wrong, from)
		return guessRight, 0
	}
	if w.quiet(now) {
		w.count = 0
	}
	w.count++
	wait := waitAfter(w.count)
	w.last, w.waitUntil = now, now.Add(wait)
	l.wrong[from] = w
	return guessWrong, wait
}

func (w wrongGuesses) quiet(now time.Time) bool { return now.Sub(w.last) >= forgetAfter }

func (l *guessLimiter) forgetQuiet(now time.Time) {
	for from, w := range l.wrong {
		if w.quiet(now) {
			delete(l.wrong, from)
		}
	}
}
