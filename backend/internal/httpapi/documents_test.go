package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/provider/mock"
	"github.com/dani-vaibhav/runwell/internal/rag"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/dani-vaibhav/runwell/internal/store/memory"
	"github.com/google/uuid"
)

func TestRetrievalUsesLatestReadyVersionAndIsolatesCollections(t *testing.T) {
	db := memory.New()
	ctx := context.Background()
	if err := auth.BootstrapUsers(ctx, db, "runwell-dev"); err != nil {
		t.Fatalf("bootstrap users: %v", err)
	}
	if err := auth.BootstrapCollections(ctx, db); err != nil {
		t.Fatalf("bootstrap collections: %v", err)
	}
	srv := New(testConfig(), slog.New(slog.NewTextHandler(io.Discard, nil)), db)
	embed := mock.New(32, "v1")

	support := collectionBySlug(t, db, auth.CollectionSupportSlug)
	oncall := collectionBySlug(t, db, auth.CollectionOnCallSlug)

	v1 := putReady(t, db, embed, support.ID, "failover.md", "version one still mentions cache warmup")
	v2 := putReady(t, db, embed, support.ID, "failover.md", "version two restarts the checkout API")
	_ = putReady(t, db, embed, oncall.ID, "oncall.md", "on-call playbook for pager escalation")

	if err := db.SetVersionStatus(ctx, v2.ID, store.VersionFailed); err != nil {
		t.Fatalf("fail v2: %v", err)
	}
	if err := db.SetCurrentReadyVersion(ctx, v2.DocumentID, v1.ID); err != nil {
		t.Fatalf("keep v1 ready: %v", err)
	}

	viewerCookie, viewerCSRF := login(t, srv, auth.BootstrapViewerEmail, "runwell-dev")
	rec := doJSON(srv, http.MethodPost, "/api/v1/collections/"+support.ID+"/retrieve", map[string]string{"query": "checkout API"}, viewerCookie, viewerCSRF)
	if rec.Code != http.StatusOK {
		t.Fatalf("retrieve status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Results []store.RetrievalHit `json:"results"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Results) == 0 {
		t.Fatal("expected latest ready retrieval hits")
	}
	for _, hit := range body.Results {
		if hit.VersionID == v2.ID {
			t.Fatal("failed v2 must stay out of default retrieval")
		}
		if hit.Filename == "oncall.md" {
			t.Fatal("retrieval leaked an unauthorized collection")
		}
	}

	if rec := doJSON(srv, http.MethodGet, "/api/v1/documents/"+v1.DocumentID+"/versions/"+v1.ID+"/content", nil, viewerCookie, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("download without stored bytes status = %d", rec.Code)
	}

	editorCookie, _ := login(t, srv, auth.BootstrapEditorEmail, "runwell-dev")
	if rec := doJSON(srv, http.MethodGet, "/api/v1/documents/"+v1.DocumentID, nil, editorCookie, ""); rec.Code != http.StatusOK {
		t.Fatalf("editor document status = %d", rec.Code)
	}

	isolatedCookie, _ := login(t, srv, auth.BootstrapViewerEmail, "runwell-dev")
	oncallDoc := documentByFilename(t, db, oncall.ID, "oncall.md")
	if rec := doJSON(srv, http.MethodGet, "/api/v1/documents/"+oncallDoc.ID, nil, isolatedCookie, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("viewer isolated document status = %d", rec.Code)
	}
}

func TestChecksumReuseDoesNotCreateSecondVersion(t *testing.T) {
	db := memory.New()
	ctx := context.Background()
	if err := auth.BootstrapUsers(ctx, db, "runwell-dev"); err != nil {
		t.Fatalf("bootstrap users: %v", err)
	}
	if err := auth.BootstrapCollections(ctx, db); err != nil {
		t.Fatalf("bootstrap collections: %v", err)
	}
	_ = New(testConfig(), slog.New(slog.NewTextHandler(io.Discard, nil)), db)
	embed := mock.New(32, "v1")
	support := collectionBySlug(t, db, auth.CollectionSupportSlug)
	first := putReady(t, db, embed, support.ID, "reuse.md", "same bytes")
	second := putReady(t, db, embed, support.ID, "other.md", "same bytes")
	if first.ID != second.ID {
		t.Fatal("same collection checksum must reuse the existing version")
	}
	versions, err := db.ListVersions(ctx, first.DocumentID)
	if err != nil {
		t.Fatalf("list versions: %v", err)
	}
	if len(versions) != 1 {
		t.Fatalf("versions = %d", len(versions))
	}
}

func putReady(t *testing.T, db store.Store, embed *mock.Adapter, collectionID, filename, body string) store.DocumentVersion {
	t.Helper()
	sum := sha256.Sum256([]byte(body))
	chunks := rag.ChunkText(body)
	vectors, err := embed.Embed(context.Background(), chunks)
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	_, version, _, err := db.PutReadyVersion(context.Background(), store.ReadyVersionInput{
		VersionID:      uuid.NewString(),
		CollectionID:   collectionID,
		Filename:       filename,
		ChecksumSHA256: hex.EncodeToString(sum[:]),
		ContentType:    "text/markdown",
		StorageKey:     "collections/" + collectionID + "/versions/" + filename,
		Chunks:         chunks,
		Embeddings:     vectors,
	})
	if err != nil {
		t.Fatalf("put ready version: %v", err)
	}
	return version
}

func documentByFilename(t *testing.T, db store.Store, collectionID, filename string) store.Document {
	t.Helper()
	doc, err := db.GetDocumentByFilename(context.Background(), collectionID, filename)
	if err != nil {
		t.Fatalf("document %s: %v", filename, err)
	}
	return doc
}
