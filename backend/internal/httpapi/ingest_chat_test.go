package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/ingest"
	"github.com/dani-vaibhav/runwell/internal/providerfactory"
	"github.com/dani-vaibhav/runwell/internal/rag"
	"github.com/dani-vaibhav/runwell/internal/storage"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/dani-vaibhav/runwell/internal/store/memory"
)

func TestUploadIngestChatAndReindex(t *testing.T) {
	db := memory.New()
	ctx := context.Background()
	if err := auth.BootstrapUsers(ctx, db, "runwell-dev"); err != nil {
		t.Fatalf("bootstrap users: %v", err)
	}
	if err := auth.BootstrapCollections(ctx, db); err != nil {
		t.Fatalf("bootstrap collections: %v", err)
	}
	cfg := testConfig()
	providers, err := providerfactory.NewRegistry(cfg)
	if err != nil {
		t.Fatalf("providers: %v", err)
	}
	identity := providers.Embedding.Identity()
	if _, err := db.EnsureActiveIndex(ctx, store.EmbeddingIndex{
		Provider:          identity.Provider,
		Model:             identity.Model,
		Dimensions:        identity.Dimensions,
		PreprocessVersion: identity.PreprocessVersion,
	}); err != nil {
		t.Fatalf("index: %v", err)
	}
	files, err := storage.NewFS(t.TempDir())
	if err != nil {
		t.Fatalf("storage: %v", err)
	}
	if err := rag.SeedReadyDocument(ctx, db, files, providers.Embedding); err != nil {
		t.Fatalf("seed: %v", err)
	}
	retriever := rag.New(db, providers.Embedding)
	srv := NewWithDeps(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), db, files, providers, retriever, rag.NewChat(db, retriever, providers.Chat))
	worker := ingest.NewWorker(db, files, providers.Embedding, providers.Vision)

	support := collectionBySlug(t, db, auth.CollectionSupportSlug)
	viewerCookie, viewerCSRF := login(t, srv, auth.BootstrapViewerEmail, "runwell-dev")
	if rec := doUpload(srv, support.ID, "notes.md", "viewer cannot write", viewerCookie, viewerCSRF); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer upload status = %d", rec.Code)
	}

	editorCookie, editorCSRF := login(t, srv, auth.BootstrapEditorEmail, "runwell-dev")
	upload := doUpload(srv, support.ID, "payments.md", "Restart the payments worker after a queue stall.", editorCookie, editorCSRF)
	if upload.Code != http.StatusAccepted {
		t.Fatalf("upload status = %d body=%s", upload.Code, upload.Body.String())
	}
	var queued struct {
		JobID     string `json:"job_id"`
		VersionID string `json:"version_id"`
		Status    string `json:"status"`
		Reused    bool   `json:"reused"`
	}
	if err := json.Unmarshal(upload.Body.Bytes(), &queued); err != nil {
		t.Fatalf("decode upload: %v", err)
	}
	if queued.JobID == "" || queued.Status != store.VersionQueued {
		t.Fatalf("queued upload = %+v", queued)
	}

	reuse := doUpload(srv, support.ID, "payments-copy.md", "Restart the payments worker after a queue stall.", editorCookie, editorCSRF)
	if reuse.Code != http.StatusOK {
		t.Fatalf("checksum reuse status = %d body=%s", reuse.Code, reuse.Body.String())
	}

	if err := worker.ProcessOnce(ctx); err != nil {
		t.Fatalf("process job: %v", err)
	}
	jobRec := doJSON(srv, http.MethodGet, "/api/v1/ingest-jobs/"+queued.JobID, nil, editorCookie, "")
	if jobRec.Code != http.StatusOK {
		t.Fatalf("job status = %d body=%s", jobRec.Code, jobRec.Body.String())
	}
	var job store.IngestJob
	if err := json.Unmarshal(jobRec.Body.Bytes(), &job); err != nil {
		t.Fatalf("decode job: %v", err)
	}
	if job.Status != store.JobSucceeded {
		t.Fatalf("job = %+v", job)
	}

	retrieve := doJSON(srv, http.MethodPost, "/api/v1/collections/"+support.ID+"/retrieve", map[string]string{"query": "payments worker"}, editorCookie, editorCSRF)
	if retrieve.Code != http.StatusOK || !strings.Contains(retrieve.Body.String(), "payments.md") {
		t.Fatalf("retrieve after ingest status=%d body=%s", retrieve.Code, retrieve.Body.String())
	}

	chat := doJSON(srv, http.MethodPost, "/api/v1/collections/"+support.ID+"/chat", map[string]string{
		"question": "How do I recover the payments worker?",
	}, editorCookie, editorCSRF)
	if chat.Code != http.StatusOK {
		t.Fatalf("chat status = %d body=%s", chat.Code, chat.Body.String())
	}
	if !strings.Contains(chat.Body.String(), "event: citation") || !strings.Contains(chat.Body.String(), "event: done") {
		t.Fatalf("chat sse = %s", chat.Body.String())
	}

	conversations := doJSON(srv, http.MethodGet, "/api/v1/collections/"+support.ID+"/conversations", nil, editorCookie, "")
	if conversations.Code != http.StatusOK || !strings.Contains(conversations.Body.String(), "payments") {
		t.Fatalf("conversations status=%d body=%s", conversations.Code, conversations.Body.String())
	}

	doc, err := db.GetDocumentByFilename(ctx, support.ID, "payments.md")
	if err != nil {
		t.Fatalf("document: %v", err)
	}
	if rec := doJSON(srv, http.MethodDelete, "/api/v1/collections/"+support.ID+"/documents/"+doc.ID, nil, editorCookie, editorCSRF); rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d", rec.Code)
	}
	if rec := doJSON(srv, http.MethodGet, "/api/v1/documents/"+doc.ID, nil, editorCookie, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted document status = %d", rec.Code)
	}

	adminCookie, adminCSRF := login(t, srv, auth.BootstrapAdminEmail, "runwell-dev")
	before, err := db.GetActiveIndex(ctx)
	if err != nil {
		t.Fatalf("active index: %v", err)
	}
	reindex := doJSON(srv, http.MethodPost, "/api/v1/admin/indexes/reindex", map[string]string{}, adminCookie, adminCSRF)
	if reindex.Code != http.StatusOK {
		t.Fatalf("reindex status = %d body=%s", reindex.Code, reindex.Body.String())
	}
	after, err := db.GetActiveIndex(ctx)
	if err != nil {
		t.Fatalf("active after reindex: %v", err)
	}
	if after.ID == before.ID {
		t.Fatal("reindex must activate a new embedding space")
	}
	hits, err := retriever.Retrieve(ctx, support.ID, "database failover", 5)
	if err != nil {
		t.Fatalf("retrieve after reindex: %v", err)
	}
	if len(hits) == 0 {
		t.Fatal("expected retrieval after reindex")
	}
	for _, hit := range hits {
		version, err := db.GetVersion(ctx, hit.VersionID)
		if err != nil {
			t.Fatalf("version: %v", err)
		}
		_ = version
	}

	rollback := doJSON(srv, http.MethodPost, "/api/v1/admin/indexes/rollback", map[string]string{}, adminCookie, adminCSRF)
	if rollback.Code != http.StatusOK {
		t.Fatalf("rollback status = %d body=%s", rollback.Code, rollback.Body.String())
	}
	restored, err := db.GetActiveIndex(ctx)
	if err != nil {
		t.Fatalf("active after rollback: %v", err)
	}
	if restored.ID != before.ID {
		t.Fatalf("rollback active = %s want %s", restored.ID, before.ID)
	}

	evalRec := doJSON(srv, http.MethodPost, "/api/v1/admin/eval", map[string]string{}, adminCookie, adminCSRF)
	if evalRec.Code != http.StatusOK {
		t.Fatalf("eval status = %d body=%s", evalRec.Code, evalRec.Body.String())
	}
	var report map[string]float64
	if err := json.Unmarshal(evalRec.Body.Bytes(), &report); err != nil {
		t.Fatalf("decode eval: %v", err)
	}
	if report["recall"] <= 0 {
		t.Fatalf("eval report = %+v", report)
	}

	if rec := doJSON(srv, http.MethodPost, "/api/v1/admin/eval", map[string]string{}, editorCookie, editorCSRF); rec.Code != http.StatusForbidden {
		t.Fatalf("editor eval status = %d", rec.Code)
	}
}

func doUpload(srv *Server, collectionID, filename, body string, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, _ := writer.CreateFormFile("file", filename)
	_, _ = part.Write([]byte(body))
	_ = writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/collections/"+collectionID+"/documents", &buf)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Origin", "http://runwell.localhost")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}
