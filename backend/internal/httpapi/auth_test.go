package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/dani-vaibhav/runwell/internal/store/memory"
)

func TestAuthAndCollectionIsolation(t *testing.T) {
	db := memory.New()
	ctx := context.Background()
	if err := auth.BootstrapUsers(ctx, db, "runwell-dev"); err != nil {
		t.Fatalf("bootstrap users: %v", err)
	}
	if err := auth.BootstrapCollections(ctx, db); err != nil {
		t.Fatalf("bootstrap collections: %v", err)
	}
	srv := New(testConfig(), slog.New(slog.NewTextHandler(io.Discard, nil)), db)

	if rec := doJSON(srv, http.MethodGet, "/api/v1/collections", nil, nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated collections status = %d", rec.Code)
	}
	if rec := doJSON(srv, http.MethodGet, "/api/v1/documents/doc/versions/ver/content", nil, nil, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated download status = %d", rec.Code)
	}

	viewerCookie, viewerCSRF := login(t, srv, auth.BootstrapViewerEmail, "runwell-dev")
	editorCookie, editorCSRF := login(t, srv, auth.BootstrapEditorEmail, "runwell-dev")
	adminCookie, adminCSRF := login(t, srv, auth.BootstrapAdminEmail, "runwell-dev")

	collections := listCollections(t, srv, viewerCookie)
	if len(collections) != 1 || collections[0].Slug != auth.CollectionSupportSlug {
		t.Fatalf("viewer collections = %+v", collections)
	}
	supportID := collections[0].ID

	oncall := collectionBySlug(t, db, auth.CollectionOnCallSlug)
	if rec := doJSON(srv, http.MethodGet, "/api/v1/collections/"+oncall.ID, nil, viewerCookie, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("viewer isolated collection status = %d", rec.Code)
	}
	if rec := doJSON(srv, http.MethodPost, "/api/v1/collections/"+supportID+"/retrieve", map[string]string{"query": "db"}, viewerCookie, viewerCSRF); rec.Code != http.StatusOK {
		t.Fatalf("viewer retrieve status = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doJSON(srv, http.MethodPost, "/api/v1/collections/"+supportID+"/documents", map[string]string{"name": "runbook"}, viewerCookie, viewerCSRF); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer upload status = %d", rec.Code)
	}
	if rec := doJSON(srv, http.MethodPost, "/api/v1/collections/"+oncall.ID+"/retrieve", map[string]string{"query": "db"}, editorCookie, editorCSRF); rec.Code != http.StatusNotFound {
		t.Fatalf("editor isolated retrieve status = %d", rec.Code)
	}
	if rec := doJSON(srv, http.MethodPost, "/api/v1/collections/"+supportID+"/documents", map[string]string{"name": "runbook"}, editorCookie, editorCSRF); rec.Code != http.StatusBadRequest {
		t.Fatalf("editor upload status = %d body=%s", rec.Code, rec.Body.String())
	}

	if rec := doJSON(srv, http.MethodPost, "/api/v1/collections/"+supportID+"/documents", map[string]string{"name": "runbook"}, editorCookie, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("missing csrf status = %d", rec.Code)
	}
	csrfRec := doJSON(srv, http.MethodGet, "/api/v1/auth/csrf", nil, editorCookie, "")
	if csrfRec.Code != http.StatusOK {
		t.Fatalf("csrf refresh status = %d", csrfRec.Code)
	}
	var refreshed struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.Unmarshal(csrfRec.Body.Bytes(), &refreshed); err != nil {
		t.Fatalf("decode csrf refresh: %v", err)
	}
	var refreshedCookie *http.Cookie
	for _, cookie := range csrfRec.Result().Cookies() {
		if cookie.Name == csrfCookieName {
			refreshedCookie = cookie
		}
	}
	if refreshedCookie == nil || refreshedCookie.Value != refreshed.CSRFToken {
		t.Fatalf("csrf refresh cookie = %+v token=%s", refreshedCookie, refreshed.CSRFToken)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	req.AddCookie(editorCookie)
	req.Header.Set("X-CSRF-Token", editorCSRF)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing origin status = %d", rec.Code)
	}

	adminCollections := listCollections(t, srv, adminCookie)
	if len(adminCollections) != 2 {
		t.Fatalf("admin collections = %+v", adminCollections)
	}
	if rec := doJSON(srv, http.MethodGet, "/api/v1/collections/"+oncall.ID, nil, adminCookie, ""); rec.Code != http.StatusOK {
		t.Fatalf("admin bypass read status = %d", rec.Code)
	}
	events, err := db.ListAudit(ctx)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if !hasAudit(events, "admin.bypass") {
		t.Fatal("expected admin bypass to be audited")
	}

	viewer, err := db.GetUserByEmail(ctx, auth.BootstrapViewerEmail)
	if err != nil {
		t.Fatalf("viewer user: %v", err)
	}
	if rec := doJSON(srv, http.MethodPut, "/api/v1/admin/collections/"+oncall.ID+"/permissions/"+viewer.ID, map[string]string{"access": "viewer"}, adminCookie, adminCSRF); rec.Code != http.StatusOK {
		t.Fatalf("grant permission status = %d body=%s", rec.Code, rec.Body.String())
	}
	events, err = db.ListAudit(ctx)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if !hasAudit(events, "permission.upsert") {
		t.Fatal("expected permission change to be audited")
	}
	if rec := doJSON(srv, http.MethodGet, "/api/v1/collections/"+oncall.ID, nil, viewerCookie, ""); rec.Code != http.StatusOK {
		t.Fatalf("viewer granted collection status = %d", rec.Code)
	}

	if rec := doJSON(srv, http.MethodGet, "/api/v1/admin/users", nil, viewerCookie, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer admin users status = %d", rec.Code)
	}
}

func TestLoginRejectsBadPassword(t *testing.T) {
	db := memory.New()
	if err := auth.BootstrapUsers(context.Background(), db, "runwell-dev"); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	srv := New(testConfig(), slog.New(slog.NewTextHandler(io.Discard, nil)), db)
	rec := doJSON(srv, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    auth.BootstrapAdminEmail,
		"password": "wrong",
	}, nil, "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d", rec.Code)
	}
}

func login(t *testing.T, srv *Server, email, password string) (*http.Cookie, string) {
	t.Helper()
	rec := doJSON(srv, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    email,
		"password": password,
	}, nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s status = %d body=%s", email, rec.Code, rec.Body.String())
	}
	var body sessionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("login decode: %v", err)
	}
	var sessionCookie *http.Cookie
	var csrfCookie *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		switch cookie.Name {
		case sessionCookieName:
			sessionCookie = cookie
		case csrfCookieName:
			csrfCookie = cookie
		}
	}
	if sessionCookie == nil {
		t.Fatal("login did not set a session cookie")
	}
	if sessionCookie.HttpOnly != true || sessionCookie.Secure {
		t.Fatalf("cookie flags = %+v", sessionCookie)
	}
	if csrfCookie == nil || csrfCookie.Value != body.CSRFToken || csrfCookie.HttpOnly {
		t.Fatalf("csrf cookie = %+v", csrfCookie)
	}
	return sessionCookie, body.CSRFToken
}

func listCollections(t *testing.T, srv *Server, cookie *http.Cookie) []collectionResponse {
	t.Helper()
	rec := doJSON(srv, http.MethodGet, "/api/v1/collections", nil, cookie, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list collections status = %d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Collections []collectionResponse `json:"collections"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode collections: %v", err)
	}
	return body.Collections
}

func collectionBySlug(t *testing.T, db store.Store, slug string) store.Collection {
	t.Helper()
	collections, err := db.ListCollections(context.Background())
	if err != nil {
		t.Fatalf("list collections: %v", err)
	}
	for _, collection := range collections {
		if collection.Slug == slug {
			return collection
		}
	}
	t.Fatalf("collection %s not found", slug)
	return store.Collection{}
}

func doJSON(srv *Server, method, path string, payload any, cookie *http.Cookie, csrf string) *httptest.ResponseRecorder {
	var body io.Reader
	if payload != nil {
		raw, _ := json.Marshal(payload)
		body = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, body)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", "http://runwell.localhost")
	}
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

func hasAudit(events []store.AuditEvent, action string) bool {
	for _, event := range events {
		if event.Action == action {
			return true
		}
	}
	return false
}
