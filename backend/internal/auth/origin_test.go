package auth

import (
	"net/http"
	"testing"
)

func TestOriginAllowed(t *testing.T) {
	req, _ := http.NewRequest(http.MethodPost, "/api/v1/auth/login", nil)
	req.Header.Set("Origin", "http://runwell.localhost")
	if !OriginAllowed(req, "http://runwell.localhost") {
		t.Fatal("expected matching origin to pass")
	}

	req.Header.Set("Origin", "http://evil.example")
	if OriginAllowed(req, "http://runwell.localhost") {
		t.Fatal("expected foreign origin to fail")
	}

	req.Header.Del("Origin")
	req.Header.Set("Referer", "http://runwell.localhost/login")
	if !OriginAllowed(req, "http://runwell.localhost") {
		t.Fatal("expected matching referer to pass")
	}
}
