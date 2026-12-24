package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/dani-vaibhav/runwell/internal/eval"
	"github.com/dani-vaibhav/runwell/internal/ingest"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/go-chi/chi/v5"
)

type chatRequest struct {
	Question       string `json:"question"`
	ConversationID string `json:"conversation_id"`
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	collection, ok := s.loadReadableCollection(w, r)
	if !ok {
		return
	}
	if s.chat == nil {
		WriteError(w, http.StatusServiceUnavailable, "not_ready", "chat is unavailable")
		return
	}
	var req chatRequest
	if err := decodeJSON(r, &req); err != nil || req.Question == "" {
		WriteError(w, http.StatusBadRequest, "invalid_request", "question is required")
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		WriteError(w, http.StatusInternalServerError, "internal_error", "streaming is unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	answer, err := s.chat.Reply(r.Context(), currentUser(r), collection.ID, req.ConversationID, req.Question)
	if err != nil {
		writeSSE(w, "error", map[string]string{"message": "unable to complete chat"})
		flusher.Flush()
		return
	}
	for _, citation := range answer.Citations {
		writeSSE(w, "citation", citation)
		flusher.Flush()
	}
	writeSSE(w, "token", map[string]string{"text": answer.Message.Content})
	flusher.Flush()
	writeSSE(w, "done", map[string]any{
		"conversation_id": answer.Conversation.ID,
		"message_id":      answer.Message.ID,
	})
	flusher.Flush()
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  currentUser(r).ID,
		Action:       "chat.complete",
		ResourceType: "conversation",
		ResourceID:   answer.Conversation.ID,
		Metadata:     map[string]string{"collection_id": collection.ID},
	})
}

func (s *Server) handleListConversations(w http.ResponseWriter, r *http.Request) {
	collection, ok := s.loadReadableCollection(w, r)
	if !ok {
		return
	}
	conversations, err := s.store.ListConversations(r.Context(), currentUser(r).ID, collection.ID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to list conversations")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"conversations": conversations})
}

func (s *Server) handleListMessages(w http.ResponseWriter, r *http.Request) {
	conversation, err := s.store.GetConversation(r.Context(), chi.URLParam(r, "conversationID"))
	if errors.Is(err, store.ErrNotFound) || (err == nil && conversation.UserID != currentUser(r).ID) {
		WriteError(w, http.StatusNotFound, "not_found", "conversation not found")
		return
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to load conversation")
		return
	}
	collection, err := s.store.GetCollection(r.Context(), conversation.CollectionID)
	if err != nil || !s.authorizeCollection(w, r, collection, false) {
		return
	}
	messages, err := s.store.ListMessages(r.Context(), conversation.ID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to list messages")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"messages": messages})
}

func (s *Server) handleListIndexes(w http.ResponseWriter, r *http.Request) {
	indexes, err := s.store.ListIndexes(r.Context())
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "unable to list indexes")
		return
	}
	WriteJSON(w, http.StatusOK, map[string]any{"indexes": indexes})
}

func (s *Server) handleReindex(w http.ResponseWriter, r *http.Request) {
	if s.files == nil {
		WriteError(w, http.StatusServiceUnavailable, "not_ready", "file storage is unavailable")
		return
	}
	index, err := ingest.Reindex(r.Context(), s.store, s.files, s.providers.Embedding, s.providers.Vision)
	if err != nil {
		s.logger.Error("reindex failed", "error", err)
		WriteError(w, http.StatusInternalServerError, "internal_error", "reindex failed")
		return
	}
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  currentUser(r).ID,
		Action:       "index.reindex",
		ResourceType: "embedding_index",
		ResourceID:   index.ID,
	})
	WriteJSON(w, http.StatusOK, index)
}

func (s *Server) handleRollbackIndex(w http.ResponseWriter, r *http.Request) {
	index, err := s.store.RollbackIndex(r.Context())
	if errors.Is(err, store.ErrNotFound) {
		WriteError(w, http.StatusNotFound, "not_found", "no retired index is available")
		return
	}
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "rollback failed")
		return
	}
	_ = s.store.AppendAudit(r.Context(), store.AuditEvent{
		ActorUserID:  currentUser(r).ID,
		Action:       "index.rollback",
		ResourceType: "embedding_index",
		ResourceID:   index.ID,
	})
	WriteJSON(w, http.StatusOK, index)
}

func (s *Server) handleEval(w http.ResponseWriter, r *http.Request) {
	if s.retriever == nil || s.chat == nil {
		WriteError(w, http.StatusServiceUnavailable, "not_ready", "evaluation is unavailable")
		return
	}
	collection, err := lookupCollectionBySlug(r, s.store, "support-runbooks")
	if err != nil {
		WriteError(w, http.StatusNotFound, "not_found", "support collection not found")
		return
	}
	report, err := eval.Run(r.Context(), s.store, s.retriever, s.chat, currentUser(r), collection.ID)
	if err != nil {
		WriteError(w, http.StatusInternalServerError, "internal_error", "evaluation failed")
		return
	}
	metrics := map[string]float64{
		"precision":             report.Precision,
		"recall":                report.Recall,
		"citation_correctness":  report.CitationCorrectness,
		"relevance":             report.Relevance,
		"hallucination_rate":    report.HallucinationRate,
		"latency_ms":            report.LatencyMS,
	}
	_, _ = s.store.SaveEvalRun(r.Context(), store.EvalRun{Status: "succeeded", Metrics: metrics})
	WriteJSON(w, http.StatusOK, report)
}

func writeSSE(w http.ResponseWriter, event string, payload any) {
	raw, _ := json.Marshal(payload)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
}

func lookupCollectionBySlug(r *http.Request, db store.Store, slug string) (store.Collection, error) {
	collections, err := db.ListCollections(r.Context())
	if err != nil {
		return store.Collection{}, err
	}
	for _, collection := range collections {
		if collection.Slug == slug {
			return collection, nil
		}
	}
	return store.Collection{}, store.ErrNotFound
}
