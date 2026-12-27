package server

import "time"

type clock struct {
	now   func() time.Time
	after func(time.Duration, func()) (stop func() bool)
}

var realClock = clock{
	now:   time.Now,
	after: func(d time.Duration, f func()) func() bool { return time.AfterFunc(d, f).Stop },
}
