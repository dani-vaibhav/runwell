package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/go-chi/chi/v5"
)

type createUserRequest struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	GlobalRole string `json:"global_role"`
}

type permissionRequest struct {
	Access string `json:"access"`
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers(r.Context())
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to list users")
		return
	}
	out := make([]userResponse, 0, len(users))
	for _, user := range users {
		out = append(out, publicUser(user))
	}
	WriteJSON(w, http.StatusOK, map[string]any{"users": out})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "email, password, and global_role are required")
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.GlobalRole = strings.ToLower(strings.TrimSpace(req.GlobalRole))
	if req.Email == "" || req.Password == "" || !validRole(req.GlobalRole) {
		WriteError(w, http.StatusBadRequest, "invalid_request", "email, password, and a valid global_role are required")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to create user")
		return
	}
	user, err := s.store.CreateUser(r.Context(), store.User{
		Email:        req.Email,
		PasswordHash: hash,
		GlobalRole:   req.GlobalRole,
	})
	if errors.Is(err, store.ErrConflict) {
		WriteError(w, http.StatusConflict, "conflict", "email already exists")
		return
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to create user")
		return
	}
	actor := currentUser(r)
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  actor.ID,
		Action:       "user.create",
		ResourceType: "user",
		ResourceID:   user.ID,
		Metadata:     map[string]string{"email": user.Email, "global_role": user.GlobalRole},
	})
	WriteJSON(w, http.StatusCreated, publicUser(user))
}

func (s *Server) handleListPermissions(w http.ResponseWriter, r *http.Request) {
	collectionID := chi.URLParam(r, "collectionID")
	if _, err := s.store.GetCollection(r.Context(), collectionID); errors.Is(err, store.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "not_found", "collection not found")
		return
	} else if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to list permissions")
		return
	}
	permissions, err := s.store.ListPermissionsForCollection(r.Context(), collectionID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to list permissions")
		return
	}
	out := make([]map[string]string, 0, len(permissions))
	for _, permission := range permissions {
		out = append(out, map[string]string{
			"collection_id": permission.CollectionID,
			"user_id":       permission.UserID,
			"access":        permission.Access,
		})
	}
	WriteJSON(w, http.StatusOK, map[string]any{"permissions": out})
}

func (s *Server) handleUpsertPermission(w http.ResponseWriter, r *http.Request) {
	collectionID := chi.URLParam(r, "collectionID")
	userID := chi.URLParam(r, "userID")
	if _, err := s.store.GetCollection(r.Context(), collectionID); errors.Is(err, store.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "not_found", "collection not found")
		return
	} else if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to update permission")
		return
	}
	if _, err := s.store.GetUserByID(r.Context(), userID); errors.Is(err, store.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "not_found", "user not found")
		return
	} else if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to update permission")
		return
	}

	var req permissionRequest
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "access is required")
		return
	}
	req.Access = strings.ToLower(strings.TrimSpace(req.Access))
	if req.Access != store.AccessViewer && req.Access != store.AccessEditor {
		WriteError(w, http.StatusBadRequest, "invalid_request", "access must be viewer or editor")
		return
	}

	permission := store.Permission{CollectionID: collectionID, UserID: userID, Access: req.Access}
	if err := s.store.UpsertPermission(r.Context(), permission); err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to update permission")
		return
	}
	actor := currentUser(r)
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  actor.ID,
		Action:       "permission.upsert",
		ResourceType: "collection",
		ResourceID:   collectionID,
		Metadata:     map[string]string{"user_id": userID, "access": req.Access},
	})
	WriteJSON(w, http.StatusOK, map[string]string{
		"collection_id": permission.CollectionID,
		"user_id":       permission.UserID,
		"access":        permission.Access,
	})
}

func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	events, err := s.store.ListAudit(r.Context())
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to list audit events")
		return
	}
	out := make([]map[string]any, 0, len(events))
	for _, event := range events {
		out = append(out, map[string]any{
			"actor_user_id": event.ActorUserID,
			"action":        event.Action,
			"resource_type": event.ResourceType,
			"resource_id":   event.ResourceID,
			"metadata":      event.Metadata,
		})
	}
	WriteJSON(w, http.StatusOK, map[string]any{"events": out})
}

func validRole(role string) bool {
	return role == store.RoleViewer || role == store.RoleEditor || role == store.RoleAdmin
}
