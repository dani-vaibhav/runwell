package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/authz"
	"github.com/dani-vaibhav/runwell/internal/store"
)

func (s *Server) requireOriginOnWrite(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isMutating(r.Method) && !auth.OriginAllowed(r, s.cfg.PublicOrigin) {
			WriteError(w, http.StatusForbidden, "origin_rejected", "request origin is not allowed")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			WriteError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
			return
		}

		session, err := s.store.GetSessionByTokenHash(r.Context(), auth.HashToken(s.cfg.SessionSecret, cookie.Value))
		if err != nil {
			WriteError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
			return
		}

		now := time.Now().UTC()
		if session.RevokedAt != nil || now.After(session.ExpiresAt) || now.Sub(session.LastSeenAt) > s.cfg.SessionIdleTimeout {
			_ = s.store.RevokeSession(r.Context(), session.ID, now)
			WriteError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
			return
		}

		user, err := s.store.GetUserByID(r.Context(), session.UserID)
		if err != nil {
			WriteError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
			return
		}
		_ = s.store.TouchSession(r.Context(), session.ID, now)
		session.LastSeenAt = now

		ctx := context.WithValue(r.Context(), ctxUserKey, user)
		ctx = context.WithValue(ctx, ctxSessionKey, session)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isMutating(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		token := r.Header.Get("X-CSRF-Token")
		session := currentSession(r)
		if token == "" || !auth.TokensEqual(auth.HashToken(s.cfg.SessionSecret, token), session.CSRFTokenHash) {
			WriteError(w, http.StatusForbidden, "csrf_rejected", "CSRF token is missing or invalid")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !authz.CanAdmin(currentUser(r)) {
			WriteError(w, http.StatusForbidden, "forbidden", "administrator access required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) grantFor(ctx context.Context, collectionID, userID string) (*store.Permission, error) {
	permission, err := s.store.GetPermission(ctx, collectionID, userID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &permission, nil
}

func isMutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}
