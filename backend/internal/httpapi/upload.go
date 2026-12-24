package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/dani-vaibhav/runwell/internal/ingest"
	"github.com/dani-vaibhav/runwell/internal/storage"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func (s *Server) handleUploadDocument(w http.ResponseWriter, r *http.Request) {
	collection, ok := s.loadWritableCollection(w, r)
	if !ok {
		return
	}
	if s.files == nil {
		WriteError(w, http.StatusServiceUnavailable, "not_ready", "file storage is unavailable")
		return
	}
	if err := r.ParseMultipartForm(ingest.MaxUploadBytes); err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "multipart file is required")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "multipart file is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, ingest.MaxUploadBytes+1))
	if err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", "unable to read upload")
		return
	}
	filename := filepath.Base(strings.TrimSpace(header.Filename))
	contentType, err := ingest.ValidateUpload(filename, data)
	if err != nil {
		WriteError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	sum := sha256.Sum256(data)
	checksum := hex.EncodeToString(sum[:])
	versionID := uuid.NewString()
	key := storage.Key(collection.ID, versionID)
	if err := s.files.Put(key, data); err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to store upload")
		return
	}
	queued, err := s.store.QueueUpload(r.Context(), store.ReadyVersionInput{
		VersionID:      versionID,
		CollectionID:   collection.ID,
		Filename:       filename,
		ChecksumSHA256: checksum,
		ContentType:    contentType,
		StorageKey:     key,
	})
	if err != nil {
		_ = s.files.Delete(key)
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to queue upload")
		return
	}
	if queued.Reused || queued.Version.ID != versionID {
		_ = s.files.Delete(key)
	}
	payload := map[string]any{
		"document_id": queued.Document.ID,
		"version_id":  queued.Version.ID,
		"filename":    queued.Version.Filename,
		"status":      queued.Version.Status,
		"reused":      queued.Reused,
	}
	if queued.Job.ID != "" {
		payload["job_id"] = queued.Job.ID
	}
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  currentUser(r).ID,
		Action:       "document.upload",
		ResourceType: "document",
		ResourceID:   queued.Document.ID,
		Metadata:     map[string]string{"filename": queued.Version.Filename, "reused": fmt.Sprintf("%t", queued.Reused)},
	})
	if queued.Reused {
		WriteJSON(w, http.StatusOK, payload)
		return
	}
	WriteJSON(w, http.StatusAccepted, payload)
}

func (s *Server) handleDeleteDocument(w http.ResponseWriter, r *http.Request) {
	collection, ok := s.loadWritableCollection(w, r)
	if !ok {
		return
	}
	doc, err := s.store.GetDocument(r.Context(), chi.URLParam(r, "documentID"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && doc.CollectionID != collection.ID) {
		WriteError(w, http.StatusNotFound, "not_found", "document not found")
		return
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to delete document")
		return
	}
	if err := s.store.SoftDeleteDocument(r.Context(), doc.ID); err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to delete document")
		return
	}
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  currentUser(r).ID,
		Action:       "document.delete",
		ResourceType: "document",
		ResourceID:   doc.ID,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.store.GetJob(r.Context(), chi.URLParam(r, "jobID"))
	if errors.Is(err, store.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "not_found", "ingest job not found")
		return
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to load ingest job")
		return
	}
	version, err := s.store.GetVersion(r.Context(), job.DocumentVersionID)
	if err != nil {
		WriteError(w, http.StatusNotFound, "not_found", "ingest job not found")
		return
	}
	collection, err := s.store.GetCollection(r.Context(), version.CollectionID)
	if err != nil || !s.authorizeCollection(w, r, collection, false) {
		return
	}
	WriteJSON(w, http.StatusOK, job)
}
