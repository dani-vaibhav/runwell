package httpapi

import (
	"errors"
	"net/http"

	"github.com/dani-vaibhav/runwell/internal/authz"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/go-chi/chi/v5"
)

type retrieveRequest struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

type documentResponse struct {
	ID                    string `json:"id"`
	CollectionID          string `json:"collection_id"`
	Filename              string `json:"filename"`
	CurrentReadyVersionID string `json:"current_ready_version_id,omitempty"`
}

type versionResponse struct {
	ID             string `json:"id"`
	DocumentID     string `json:"document_id"`
	CollectionID   string `json:"collection_id"`
	VersionNumber  int    `json:"version_number"`
	ChecksumSHA256 string `json:"checksum_sha256"`
	Filename       string `json:"filename"`
	ContentType    string `json:"content_type"`
	Status         string `json:"status"`
}

func (s *Server) handleListDocuments(w http.ResponseWriter, r *http.Request) {
	collection, ok := s.loadReadableCollection(w, r)
	if !ok {
		return
	}
	docs, err := s.store.ListDocuments(r.Context(), collection.ID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to list documents")
		return
	}
	out := make([]documentResponse, 0, len(docs))
	for _, doc := range docs {
		out = append(out, publicDocument(doc))
	}
	WriteJSON(w, http.StatusOK, map[string]any{"documents": out})
}

func (s *Server) handleGetDocument(w http.ResponseWriter, r *http.Request) {
	doc, _, ok := s.loadReadableDocument(w, r)
	if !ok {
		return
	}
	versions, err := s.store.ListVersions(r.Context(), doc.ID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to load document")
		return
	}
	history := make([]versionResponse, 0, len(versions))
	for _, version := range versions {
		history = append(history, publicVersion(version))
	}
	WriteJSON(w, http.StatusOK, map[string]any{
		"document": publicDocument(doc),
		"versions": history,
	})
}

func (s *Server) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	_, version, ok := s.loadReadableVersion(w, r)
	if !ok {
		return
	}
	WriteJSON(w, http.StatusOK, publicVersion(version))
}

func (s *Server) handleDownloadDocument(w http.ResponseWriter, r *http.Request) {
	_, version, ok := s.loadReadableVersion(w, r)
	if !ok {
		return
	}
	if s.files == nil {
		WriteError(w, http.StatusNotFound, "not_found", "document content not found")
		return
	}
	body, err := s.files.Get(version.StorageKey)
	if err != nil {
		WriteError(w, http.StatusNotFound, "not_found", "document content not found")
		return
	}
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  currentUser(r).ID,
		Action:       "document.download",
		ResourceType: "document_version",
		ResourceID:   version.ID,
		Metadata:     map[string]string{"document_id": version.DocumentID},
	})
	w.Header().Set("Content-Type", version.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func (s *Server) handleRetrieve(w http.ResponseWriter, r *http.Request) {
	collection, ok := s.loadReadableCollection(w, r)
	if !ok {
		return
	}
	var req retrieveRequest
	if err := decodeJSON(r, &req); err != nil || req.Query == "" {
		WriteError(w, http.StatusBadRequest, "invalid_request", "query is required")
		return
	}
	if s.retriever == nil {
		WriteError(w, http.StatusServiceUnavailable, "not_ready", "retrieval is unavailable")
		return
	}
	hits, err := s.retriever.Retrieve(r.Context(), collection.ID, req.Query, req.Limit)
	if err != nil {
		WriteError(w, http.StatusServiceUnavailable, "retrieval_failed", "unable to retrieve collection content")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"results": hits})
}

func (s *Server) loadReadableDocument(w http.ResponseWriter, r *http.Request) (store.Document, store.Collection, bool) {
	doc, err := s.store.GetDocument(r.Context(), chi.URLParam(r, "documentID"))
	if errors.Is(err, store.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "not_found", "document not found")
		return store.Document{}, store.Collection{}, false
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to load document")
		return store.Document{}, store.Collection{}, false
	}
	collection, err := s.store.GetCollection(r.Context(), doc.CollectionID)
	if err != nil {
		WriteError(w, http.StatusNotFound, "not_found", "document not found")
		return store.Document{}, store.Collection{}, false
	}
	if !s.authorizeCollection(w, r, collection, false) {
		return store.Document{}, store.Collection{}, false
	}
	return doc, collection, true
}

func (s *Server) loadReadableVersion(w http.ResponseWriter, r *http.Request) (store.Document, store.DocumentVersion, bool) {
	version, err := s.store.GetVersion(r.Context(), chi.URLParam(r, "versionID"))
	if errors.Is(err, store.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "not_found", "document version not found")
		return store.Document{}, store.DocumentVersion{}, false
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to load document version")
		return store.Document{}, store.DocumentVersion{}, false
	}
	if version.DocumentID != chi.URLParam(r, "documentID") {
		WriteError(w, http.StatusNotFound, "not_found", "document version not found")
		return store.Document{}, store.DocumentVersion{}, false
	}
	doc, err := s.store.GetDocument(r.Context(), version.DocumentID)
	if err != nil {
		WriteError(w, http.StatusNotFound, "not_found", "document not found")
		return store.Document{}, store.DocumentVersion{}, false
	}
	collection, err := s.store.GetCollection(r.Context(), doc.CollectionID)
	if err != nil {
		WriteError(w, http.StatusNotFound, "not_found", "document not found")
		return store.Document{}, store.DocumentVersion{}, false
	}
	if !s.authorizeCollection(w, r, collection, false) {
		return store.Document{}, store.DocumentVersion{}, false
	}
	return doc, version, true
}

func (s *Server) authorizeCollection(w http.ResponseWriter, r *http.Request, collection store.Collection, write bool) bool {
	user := currentUser(r)
	grant, err := s.grantFor(r.Context(), collection.ID, user.ID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to authorize collection")
		return false
	}
	read := authz.CanRead(user, grant)
	if !read.Allowed {
		WriteError(w, http.StatusNotFound, "not_found", "collection not found")
		return false
	}
	if read.Bypass {
		s.auditBypass(r, "collection.read", collection.ID)
	}
	if write {
		decision := authz.CanWrite(user, grant)
		if !decision.Allowed {
			WriteError(w, http.StatusForbidden, "forbidden", "collection write access required")
			return false
		}
		if decision.Bypass {
			s.auditBypass(r, "collection.write", collection.ID)
		}
	}
	return true
}

func publicDocument(doc store.Document) documentResponse {
	return documentResponse{
		ID:                    doc.ID,
		CollectionID:          doc.CollectionID,
		Filename:              doc.Filename,
		CurrentReadyVersionID: doc.CurrentReadyVersionID,
	}
}

func publicVersion(version store.DocumentVersion) versionResponse {
	return versionResponse{
		ID:             version.ID,
		DocumentID:     version.DocumentID,
		CollectionID:   version.CollectionID,
		VersionNumber:  version.VersionNumber,
		ChecksumSHA256: version.ChecksumSHA256,
		Filename:       version.Filename,
		ContentType:    version.ContentType,
		Status:         version.Status,
	}
}
