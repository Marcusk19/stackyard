package server

import "time"

type clock struct {
	now   func() time.Time
	after func(time.Duration, func())
}

var realClock = clock{
	now:   time.Now,
	after: func(d time.Duration, f func()) { time.AfterFunc(d, f) },
}
