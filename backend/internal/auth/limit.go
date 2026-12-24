package auth

import (
	"sync"
	"time"
)

// LoginLimiter throttles failed login attempts.
type LoginLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	window   time.Duration
	max      int
}

// NewLoginLimiter creates a sliding-window limiter.
func NewLoginLimiter(max int, window time.Duration) *LoginLimiter {
	return &LoginLimiter{
		attempts: make(map[string][]time.Time),
		window:   window,
		max:      max,
	}
}

// Allow reports whether another login attempt may proceed.
func (l *LoginLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.attempts[key] = prune(l.attempts[key], now.Add(-l.window))
	return len(l.attempts[key]) < l.max
}

// Fail records a failed attempt.
func (l *LoginLimiter) Fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.attempts[key] = append(prune(l.attempts[key], now.Add(-l.window)), now)
}

// Reset clears failures after a successful login.
func (l *LoginLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}

// RequestLimiter throttles requests in a sliding window.
type RequestLimiter struct {
	mu     sync.Mutex
	hits   map[string][]time.Time
	window time.Duration
	max    int
}

// NewRequestLimiter creates a sliding-window request limiter.
func NewRequestLimiter(max int, window time.Duration) *RequestLimiter {
	if max <= 0 {
		max = 60
	}
	if window <= 0 {
		window = time.Minute
	}
	return &RequestLimiter{
		hits:   make(map[string][]time.Time),
		window: window,
		max:    max,
	}
}

// Allow records a request and reports whether it may proceed.
func (l *RequestLimiter) Allow(key string, now time.Time) bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hits[key] = prune(l.hits[key], now.Add(-l.window))
	if len(l.hits[key]) >= l.max {
		return false
	}
	l.hits[key] = append(l.hits[key], now)
	return true
}

func prune(values []time.Time, cutoff time.Time) []time.Time {
	out := values[:0]
	for _, value := range values {
		if value.After(cutoff) {
			out = append(out, value)
		}
	}
	return out
}
