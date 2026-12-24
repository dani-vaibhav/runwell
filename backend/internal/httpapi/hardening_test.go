package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/providerfactory"
	"github.com/dani-vaibhav/runwell/internal/rag"
	"github.com/dani-vaibhav/runwell/internal/storage"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/dani-vaibhav/runwell/internal/store/memory"
)

func TestSecurityHeadersAndMetrics(t *testing.T) {
	srv := testServer(t)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("health status = %d", rec.Code)
	}
	for _, header := range []string{
		"X-Content-Type-Options",
		"X-Frame-Options",
		"Referrer-Policy",
		"Permissions-Policy",
		"Cross-Origin-Opener-Policy",
		"Content-Security-Policy",
		"Cache-Control",
	} {
		if rec.Header().Get(header) == "" {
			t.Fatalf("missing %s", header)
		}
	}

	metrics := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	metricsRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(metricsRec, metrics)
	if metricsRec.Code != http.StatusOK {
		t.Fatalf("metrics status = %d", metricsRec.Code)
	}
	if !strings.Contains(metricsRec.Body.String(), "runwell_http_requests_total") {
		t.Fatalf("metrics body = %s", metricsRec.Body.String())
	}
}

func TestUploadAndChatRateLimitsAndAudit(t *testing.T) {
	db := memory.New()
	ctx := context.Background()
	if err := auth.BootstrapUsers(ctx, db, "runwell-dev"); err != nil {
		t.Fatalf("bootstrap users: %v", err)
	}
	if err := auth.BootstrapCollections(ctx, db); err != nil {
		t.Fatalf("bootstrap collections: %v", err)
	}
	cfg := testConfig()
	cfg.UploadRateLimit = 1
	cfg.ChatRateLimit = 1
	cfg.RateLimitWindow = time.Minute
	srv := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), db)

	editorCookie, editorCSRF := login(t, srv, auth.BootstrapEditorEmail, "runwell-dev")
	support := collectionBySlug(t, db, auth.CollectionSupportSlug)

	firstUpload := doUpload(srv, support.ID, "one.md", "first upload", editorCookie, editorCSRF)
	if firstUpload.Code != http.StatusAccepted && firstUpload.Code != http.StatusOK {
		t.Fatalf("first upload status = %d body=%s", firstUpload.Code, firstUpload.Body.String())
	}
	secondUpload := doUpload(srv, support.ID, "two.md", "second upload", editorCookie, editorCSRF)
	if secondUpload.Code != http.StatusTooManyRequests {
		t.Fatalf("second upload status = %d body=%s", secondUpload.Code, secondUpload.Body.String())
	}

	firstChat := doJSON(srv, http.MethodPost, "/api/v1/collections/"+support.ID+"/chat", map[string]string{
		"question": "How do I restore checkout?",
	}, editorCookie, editorCSRF)
	if firstChat.Code != http.StatusOK {
		t.Fatalf("first chat status = %d body=%s", firstChat.Code, firstChat.Body.String())
	}
	secondChat := doJSON(srv, http.MethodPost, "/api/v1/collections/"+support.ID+"/chat", map[string]string{
		"question": "How do I restore checkout again?",
	}, editorCookie, editorCSRF)
	if secondChat.Code != http.StatusTooManyRequests {
		t.Fatalf("second chat status = %d body=%s", secondChat.Code, secondChat.Body.String())
	}

	if rec := doJSON(srv, http.MethodPost, "/api/v1/auth/logout", nil, editorCookie, editorCSRF); rec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d", rec.Code)
	}

	events, err := db.ListAudit(ctx)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	for _, action := range []string{"auth.login", "auth.logout", "document.upload", "chat.complete"} {
		if !hasAudit(events, action) {
			t.Fatalf("missing audit action %s", action)
		}
	}
}

func TestDownloadIsAudited(t *testing.T) {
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
	viewerCookie, _ := login(t, srv, auth.BootstrapViewerEmail, "runwell-dev")
	support := collectionBySlug(t, db, auth.CollectionSupportSlug)
	doc, err := db.GetDocumentByFilename(ctx, support.ID, "checkout-failover.md")
	if err != nil {
		t.Fatalf("document: %v", err)
	}
	if rec := doJSON(srv, http.MethodGet, "/api/v1/documents/"+doc.ID+"/versions/"+doc.CurrentReadyVersionID+"/content", nil, viewerCookie, ""); rec.Code != http.StatusOK {
		t.Fatalf("download status = %d body=%s", rec.Code, rec.Body.String())
	}
	events, err := db.ListAudit(ctx)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if !hasAudit(events, "document.download") {
		t.Fatal("expected document download to be audited")
	}
}
