package httpapi

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/store"
)

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userResponse struct {
	ID         string `json:"id"`
	Email      string `json:"email"`
	GlobalRole string `json:"global_role"`
}

type sessionResponse struct {
	User      userResponse `json:"user"`
	CSRFToken string       `json:"csrf_token"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "email and password are required")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" || req.Password == "" {
		WriteError(w, http.StatusBadRequest, "invalid_request", "email and password are required")
		return
	}

	now := time.Now().UTC()
	limitKey := email + "|" + clientIP(r)
	if !s.limiter.Allow(limitKey, now) {
		s.metrics.limited.Add(1)
		WriteError(w, http.StatusTooManyRequests, "rate_limited", "too many login attempts")
		return
	}

	user, err := s.store.GetUserByEmail(r.Context(), email)
	if err != nil {
		auth.DummyVerify(req.Password)
		s.limiter.Fail(limitKey, now)
		WriteError(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}
	if !auth.VerifyPassword(req.Password, user.PasswordHash) {
		s.limiter.Fail(limitKey, now)
		WriteError(w, http.StatusUnauthorized, "invalid_credentials", "invalid email or password")
		return
	}

	sessionToken, err := auth.NewToken()
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to create session")
		return
	}
	csrfToken, err := auth.NewToken()
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to create session")
		return
	}

	session, err := s.store.CreateSession(r.Context(), store.Session{
		UserID:        user.ID,
		TokenHash:     auth.HashToken(s.cfg.SessionSecret, sessionToken),
		CSRFTokenHash: auth.HashToken(s.cfg.SessionSecret, csrfToken),
		CreatedAt:     now,
		LastSeenAt:    now,
		ExpiresAt:     now.Add(s.cfg.SessionAbsoluteTimeout),
	})
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to create session")
		return
	}
	s.limiter.Reset(limitKey)
	maxAge := int(s.cfg.SessionAbsoluteTimeout.Seconds())
	http.SetCookie(w, s.sessionCookie(sessionToken, maxAge))
	http.SetCookie(w, s.csrfCookie(csrfToken, maxAge))
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  user.ID,
		Action:       "auth.login",
		ResourceType: "session",
		ResourceID:   session.ID,
	})
	WriteJSON(w, http.StatusOK, sessionResponse{
		User:      publicUser(user),
		CSRFToken: csrfToken,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	session := currentSession(r)
	_ = s.store.RevokeSession(r.Context(), session.ID, time.Now().UTC())
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  currentUser(r).ID,
		Action:       "auth.logout",
		ResourceType: "session",
		ResourceID:   session.ID,
	})
	http.SetCookie(w, s.sessionCookie("", -1))
	http.SetCookie(w, s.csrfCookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	WriteJSON(w, http.StatusOK, publicUser(currentUser(r)))
}

func (s *Server) handleCSRF(w http.ResponseWriter, r *http.Request) {
	token, err := auth.NewToken()
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to issue CSRF token")
		return
	}
	session := currentSession(r)
	if err := s.store.UpdateSessionCSRF(r.Context(), session.ID, auth.HashToken(s.cfg.SessionSecret, token)); err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to issue CSRF token")
		return
	}
	http.SetCookie(w, s.csrfCookie(token, int(s.cfg.SessionAbsoluteTimeout.Seconds())))
	WriteJSON(w, http.StatusOK, map[string]string{"csrf_token": token})
}

func (s *Server) sessionCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	}
}

func (s *Server) csrfCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     csrfCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: false,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	}
}

func publicUser(user store.User) userResponse {
	return userResponse{ID: user.ID, Email: user.Email, GlobalRole: user.GlobalRole}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func decodeJSON(r *http.Request, dest any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dest); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("unexpected trailing data")
	}
	return nil
}
