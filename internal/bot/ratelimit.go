package bot

import (
	"sync"
	"time"
)

// limiter is a sliding-window rate limit: at most max hits per key inside
// window. Keys are chat ids, which for this bot are also member identities.
type limiter struct {
	mu     sync.Mutex
	max    int
	window time.Duration
	hits   map[int64][]time.Time
	lastOK map[int64]time.Time
}

func newLimiter(max int, window time.Duration) *limiter {
	return &limiter{
		max:    max,
		window: window,
		hits:   make(map[int64][]time.Time),
		lastOK: make(map[int64]time.Time),
	}
}

// allow reports whether another message from key is inside the quota. When
// it returns false the caller must drop the message, not queue it.
func (l *limiter) allow(key int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	cut := now.Add(-l.window)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.max {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

// shouldWarn throttles the «کند شدی» notice to at most once per window so a
// burst cannot turn into a flood of warnings.
func (l *limiter) shouldWarn(key int64, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t, ok := l.lastOK[key]; ok && now.Sub(t) < l.window {
		return false
	}
	l.lastOK[key] = now
	return true
}

// forget drops a key's history. Called after a long idle stretch so the map
// cannot grow with every id the bot has ever seen.
func (l *limiter) forget(key int64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, key)
	delete(l.lastOK, key)
}
