package auth

import (
	"sync"
	"time"
)

// Limiter allows a number of events per window; the rest are refused. The panel only listens
// on this device, so one counter for everybody is enough.
type Limiter struct {
	max    int
	window time.Duration

	mu    sync.Mutex
	start time.Time
	count int
}

// NewLimiter returns a limiter of max events per window.
func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{max: max, window: window}
}

// Allow counts one event and reports whether it is within the limit.
func (l *Limiter) Allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.start) >= l.window {
		l.start, l.count = now, 0
	}
	l.count++
	return l.count <= l.max
}
