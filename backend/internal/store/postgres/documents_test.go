package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/dani-vaibhav/runwell/internal/migrate"
	"github.com/dani-vaibhav/runwell/internal/store"
)

func TestPostgresLatestReadyRetrieval(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := migrate.Apply(ctx, db.Pool()); err != nil {
		db.Close()
		t.Fatalf("migrate: %v", err)
	}

	index, err := db.GetActiveIndex(ctx)
	if err != nil {
		index, err = db.EnsureActiveIndex(ctx, store.EmbeddingIndex{
			Provider: "mock", Model: "mock-embed", Dimensions: 32, PreprocessVersion: "v1",
		})
	}
	if err != nil {
		db.Close()
		t.Fatalf("index: %v", err)
	}
	left := unitVector(index.Dimensions, 0)
	right := unitVector(index.Dimensions, 1)
	collection, err := db.CreateCollection(ctx, store.Collection{Slug: "pg-retrieve-" + time.Now().Format("150405.000"), Name: "PG Retrieve"})
	if err != nil {
		db.Close()
		t.Fatalf("collection: %v", err)
	}
	defer func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM collections WHERE id = $1`, collection.ID)
		db.Close()
	}()

	_, v1, reused, err := db.PutReadyVersion(ctx, store.ReadyVersionInput{
		CollectionID: collection.ID, Filename: "runbook.md", ChecksumSHA256: "aaa-" + collection.ID,
		ContentType: "text/plain", StorageKey: "k1", Chunks: []string{"old ready text"}, Embeddings: [][]float32{left},
	})
	if err != nil || reused {
		t.Fatalf("v1: reused=%v err=%v", reused, err)
	}
	doc, v2, _, err := db.PutReadyVersion(ctx, store.ReadyVersionInput{
		CollectionID: collection.ID, Filename: "runbook.md", ChecksumSHA256: "bbb-" + collection.ID,
		ContentType: "text/plain", StorageKey: "k2", Chunks: []string{"new ready text"}, Embeddings: [][]float32{right},
	})
	if err != nil {
		t.Fatalf("v2: %v", err)
	}
	_, reusedVersion, reused, err := db.PutReadyVersion(ctx, store.ReadyVersionInput{
		CollectionID: collection.ID, Filename: "other.md", ChecksumSHA256: "bbb-" + collection.ID,
		ContentType: "text/plain", StorageKey: "k3", Chunks: []string{"new ready text"}, Embeddings: [][]float32{right},
	})
	if err != nil || !reused || reusedVersion.ID != v2.ID {
		t.Fatalf("checksum reuse failed: reused=%v version=%s err=%v", reused, reusedVersion.ID, err)
	}

	hits, err := db.RetrieveLatestReady(ctx, []string{collection.ID}, index.ID, right, 5)
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	if len(hits) == 0 || hits[0].VersionID != v2.ID {
		t.Fatalf("expected latest ready v2, got %+v", hits)
	}

	if err := db.SetVersionStatus(ctx, v2.ID, store.VersionFailed); err != nil {
		t.Fatalf("fail v2: %v", err)
	}
	if err := db.SetCurrentReadyVersion(ctx, doc.ID, v1.ID); err != nil {
		t.Fatalf("restore v1: %v", err)
	}
	hits, err = db.RetrieveLatestReady(ctx, []string{collection.ID}, index.ID, left, 5)
	if err != nil {
		t.Fatalf("retrieve after failure: %v", err)
	}
	if len(hits) == 0 || hits[0].VersionID != v1.ID {
		t.Fatalf("failed v2 must leave v1 retrievable, got %+v", hits)
	}
}

func TestPostgresChecksumReuseRestoresDeletedDocument(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := migrate.Apply(ctx, db.Pool()); err != nil {
		db.Close()
		t.Fatalf("migrate: %v", err)
	}
	index, err := db.GetActiveIndex(ctx)
	if err != nil {
		index, err = db.EnsureActiveIndex(ctx, store.EmbeddingIndex{
			Provider: "mock", Model: "mock-embed", Dimensions: 32, PreprocessVersion: "v1",
		})
	}
	if err != nil {
		db.Close()
		t.Fatalf("index: %v", err)
	}

	collection, err := db.CreateCollection(ctx, store.Collection{Slug: "pg-restore-" + time.Now().Format("150405.000"), Name: "PG Restore"})
	if err != nil {
		db.Close()
		t.Fatalf("collection: %v", err)
	}
	defer func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM collections WHERE id = $1`, collection.ID)
		db.Close()
	}()

	checksum := "restore-" + collection.ID
	doc, _, _, err := db.PutReadyVersion(ctx, store.ReadyVersionInput{
		CollectionID: collection.ID, Filename: "checkout-failover.md", ChecksumSHA256: checksum,
		ContentType: "text/markdown", StorageKey: "k-restore", Chunks: []string{"restore me"}, Embeddings: [][]float32{unitVector(index.Dimensions, 0)},
	})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := db.SoftDeleteDocument(ctx, doc.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	restored, _, reused, err := db.PutReadyVersion(ctx, store.ReadyVersionInput{
		CollectionID: collection.ID, Filename: "checkout-failover.md", ChecksumSHA256: checksum,
		ContentType: "text/markdown", StorageKey: "k-restore", Chunks: []string{"restore me"}, Embeddings: [][]float32{unitVector(index.Dimensions, 0)},
	})
	if err != nil || !reused || restored.ID != doc.ID || restored.Deleted {
		t.Fatalf("restore = %+v reused=%v err=%v", restored, reused, err)
	}
}

func TestPostgresQueueUploadAndChecksumReuse(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	db, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := migrate.Apply(ctx, db.Pool()); err != nil {
		db.Close()
		t.Fatalf("migrate: %v", err)
	}

	collection, err := db.CreateCollection(ctx, store.Collection{Slug: "pg-upload-" + time.Now().Format("150405.000"), Name: "PG Upload"})
	if err != nil {
		db.Close()
		t.Fatalf("collection: %v", err)
	}
	defer func() {
		_, _ = db.Pool().Exec(context.Background(), `DELETE FROM collections WHERE id = $1`, collection.ID)
		db.Close()
	}()

	queued, err := db.QueueUpload(ctx, store.ReadyVersionInput{
		CollectionID: collection.ID, Filename: "payments.md", ChecksumSHA256: "upload-" + collection.ID,
		ContentType: "text/markdown", StorageKey: "uploads/" + collection.ID,
	})
	if err != nil {
		t.Fatalf("queue: %v", err)
	}
	if queued.Reused || queued.Job.ID == "" || queued.Version.Status != store.VersionQueued {
		t.Fatalf("queued upload = %+v", queued)
	}

	reused, err := db.QueueUpload(ctx, store.ReadyVersionInput{
		CollectionID: collection.ID, Filename: "payments-copy.md", ChecksumSHA256: "upload-" + collection.ID,
		ContentType: "text/markdown", StorageKey: "uploads/" + collection.ID + "-copy",
	})
	if err != nil {
		t.Fatalf("reuse: %v", err)
	}
	if !reused.Reused || reused.Version.ID != queued.Version.ID {
		t.Fatalf("checksum reuse = %+v", reused)
	}

	docs, err := db.ListDocuments(ctx, collection.ID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(docs) != 1 || docs[0].Filename != "payments.md" {
		t.Fatalf("documents = %+v", docs)
	}
}

func unitVector(dimensions, axis int) []float32 {
	vec := make([]float32, dimensions)
	if dimensions == 0 {
		return vec
	}
	if axis >= dimensions {
		axis = 0
	}
	vec[axis] = 1
	return vec
}
