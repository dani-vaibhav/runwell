package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/dani-vaibhav/runwell/internal/authz"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/go-chi/chi/v5"
)

type collectionResponse struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type createCollectionRequest struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

func (s *Server) handleListCollections(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	collections, err := s.store.ListCollections(r.Context())
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to list collections")
		return
	}

	out := make([]collectionResponse, 0, len(collections))
	for _, collection := range collections {
		grant, err := s.grantFor(r.Context(), collection.ID, user.ID)
		if err != nil {
			WriteError(w, http.StatusInternalServerError, "internal_error", "unable to list collections")
			return
		}
		decision := authz.CanRead(user, grant)
		if !decision.Allowed {
			continue
		}
		out = append(out, publicCollection(collection))
	}
	WriteJSON(w, http.StatusOK, map[string]any{"collections": out})
}

func (s *Server) handleGetCollection(w http.ResponseWriter, r *http.Request) {
	collection, ok := s.loadReadableCollection(w, r)
	if !ok {
		return
	}
	WriteJSON(w, http.StatusOK, publicCollection(collection))
}

func (s *Server) handleCreateCollection(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if !authz.CanAdmin(user) {
		WriteError(w, http.StatusForbidden, "forbidden", "administrator access required")
		return
	}
	var req createCollectionRequest
	if err := decodeJSON(r, &req); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "slug and name are required")
		return
	}
	req.Slug = strings.TrimSpace(req.Slug)
	req.Name = strings.TrimSpace(req.Name)
	if req.Slug == "" || req.Name == "" {
		WriteError(w, http.StatusBadRequest, "invalid_request", "slug and name are required")
		return
	}
	collection, err := s.store.CreateCollection(r.Context(), store.Collection{Slug: req.Slug, Name: req.Name})
	if errors.Is(err, store.ErrConflict) {
		WriteError(w, http.StatusConflict, "conflict", "collection slug already exists")
		return
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to create collection")
		return
	}
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  user.ID,
		Action:       "collection.create",
		ResourceType: "collection",
		ResourceID:   collection.ID,
		Metadata:     map[string]string{"slug": collection.Slug},
	})
	WriteJSON(w, http.StatusCreated, publicCollection(collection))
}

func (s *Server) loadReadableCollection(w http.ResponseWriter, r *http.Request) (store.Collection, bool) {
	return s.loadCollection(w, r, false)
}

func (s *Server) loadWritableCollection(w http.ResponseWriter, r *http.Request) (store.Collection, bool) {
	return s.loadCollection(w, r, true)
}

func (s *Server) loadCollection(w http.ResponseWriter, r *http.Request, write bool) (store.Collection, bool) {
	user := currentUser(r)
	collectionID := chi.URLParam(r, "collectionID")
	collection, err := s.store.GetCollection(r.Context(), collectionID)
	if errors.Is(err, store.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "not_found", "collection not found")
		return store.Collection{}, false
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to load collection")
		return store.Collection{}, false
	}

	grant, err := s.grantFor(r.Context(), collection.ID, user.ID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to authorize collection")
		return store.Collection{}, false
	}

	read := authz.CanRead(user, grant)
	if !read.Allowed {
		WriteError(w, http.StatusNotFound, "not_found", "collection not found")
		return store.Collection{}, false
	}
	if read.Bypass {
		s.auditBypass(r, "collection.read", collection.ID)
	}
	if write {
		decision := authz.CanWrite(user, grant)
		if !decision.Allowed {
			WriteError(w, http.StatusForbidden, "forbidden", "collection write access required")
			return store.Collection{}, false
		}
		if decision.Bypass {
			s.auditBypass(r, "collection.write", collection.ID)
		}
	}
	return collection, true
}

func (s *Server) auditBypass(r *http.Request, action, collectionID string) {
	user := currentUser(r)
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  user.ID,
		Action:       "admin.bypass",
		ResourceType: "collection",
		ResourceID:   collectionID,
		Metadata:     map[string]string{"operation": action},
	})
}

func publicCollection(collection store.Collection) collectionResponse {
	return collectionResponse{ID: collection.ID, Slug: collection.Slug, Name: collection.Name}
}
