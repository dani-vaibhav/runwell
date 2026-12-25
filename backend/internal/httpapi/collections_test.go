package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/store/memory"
)

func TestCollectionCreateRenameDeleteAndCounts(t *testing.T) {
	db := memory.New()
	ctx := context.Background()
	if err := auth.BootstrapUsers(ctx, db, "runwell-dev"); err != nil {
		t.Fatalf("bootstrap users: %v", err)
	}
	if err := auth.BootstrapCollections(ctx, db); err != nil {
		t.Fatalf("bootstrap collections: %v", err)
	}
	srv := New(testConfig(), slog.New(slog.NewTextHandler(io.Discard, nil)), db)

	viewerCookie, viewerCSRF := login(t, srv, auth.BootstrapViewerEmail, "runwell-dev")
	editorCookie, editorCSRF := login(t, srv, auth.BootstrapEditorEmail, "runwell-dev")

	if rec := doJSON(srv, http.MethodPost, "/api/v1/collections", map[string]string{"name": "Incident Reports"}, viewerCookie, viewerCSRF); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer create status = %d", rec.Code)
	}

	create := doJSON(srv, http.MethodPost, "/api/v1/collections", map[string]string{"name": "Incident Reports"}, editorCookie, editorCSRF)
	if create.Code != http.StatusCreated {
		t.Fatalf("editor create status = %d body=%s", create.Code, create.Body.String())
	}
	var created collectionResponse
	if err := json.Unmarshal(create.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.Name != "Incident Reports" || created.Slug != "incident-reports" || created.DocumentCount != 0 {
		t.Fatalf("created collection = %+v", created)
	}

	listed := listCollections(t, srv, editorCookie)
	found := false
	for _, collection := range listed {
		if collection.ID == created.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("editor collections missing created collection: %+v", listed)
	}

	rename := doJSON(srv, http.MethodPatch, "/api/v1/collections/"+created.ID, map[string]string{"name": "Architecture Documents"}, editorCookie, editorCSRF)
	if rename.Code != http.StatusOK {
		t.Fatalf("rename status = %d body=%s", rename.Code, rename.Body.String())
	}
	var renamed collectionResponse
	if err := json.Unmarshal(rename.Body.Bytes(), &renamed); err != nil {
		t.Fatalf("decode rename: %v", err)
	}
	if renamed.Name != "Architecture Documents" {
		t.Fatalf("renamed collection = %+v", renamed)
	}

	del := doJSON(srv, http.MethodDelete, "/api/v1/collections/"+created.ID, nil, editorCookie, editorCSRF)
	if del.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body=%s", del.Code, del.Body.String())
	}
	if rec := doJSON(srv, http.MethodGet, "/api/v1/collections/"+created.ID, nil, editorCookie, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted collection status = %d", rec.Code)
	}
}
