package auth

import (
	"net/http"
	"net/url"
	"strings"
)

// OriginAllowed reports whether a mutating request comes from the public origin.
func OriginAllowed(r *http.Request, publicOrigin string) bool {
	publicOrigin = strings.TrimRight(strings.TrimSpace(publicOrigin), "/")
	if publicOrigin == "" {
		return false
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		return strings.TrimRight(origin, "/") == publicOrigin
	}
	referer := strings.TrimSpace(r.Header.Get("Referer"))
	if referer == "" {
		return false
	}
	parsed, err := url.Parse(referer)
	if err != nil {
		return false
	}
	return parsed.Scheme+"://"+parsed.Host == publicOrigin
}
