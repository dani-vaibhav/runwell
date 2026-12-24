package auth

import (
	"testing"
	"time"
)

func TestRequestLimiterBlocksAfterMax(t *testing.T) {
	limiter := NewRequestLimiter(2, time.Minute)
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	if !limiter.Allow("user|ip", now) || !limiter.Allow("user|ip", now.Add(time.Second)) {
		t.Fatal("expected the first two requests to pass")
	}
	if limiter.Allow("user|ip", now.Add(2*time.Second)) {
		t.Fatal("expected the third request to be limited")
	}
	if !limiter.Allow("other|ip", now.Add(2*time.Second)) {
		t.Fatal("expected a different key to pass")
	}
	if !limiter.Allow("user|ip", now.Add(time.Minute+time.Second)) {
		t.Fatal("expected the window to expire")
	}
}
