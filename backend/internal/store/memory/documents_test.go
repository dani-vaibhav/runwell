package memory

import (
	"context"
	"testing"

	"github.com/dani-vaibhav/runwell/internal/store"
)

func TestLatestReadyRetrievalPrefersCurrentPointer(t *testing.T) {
	db := New()
	ctx := context.Background()
	collection, err := db.CreateCollection(ctx, store.Collection{Slug: "support", Name: "Support"})
	if err != nil {
		t.Fatalf("collection: %v", err)
	}
	index, err := db.EnsureActiveIndex(ctx, store.EmbeddingIndex{Provider: "mock", Model: "mock-embed", Dimensions: 2, PreprocessVersion: "v1"})
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	_, v1, _, err := db.PutReadyVersion(ctx, store.ReadyVersionInput{
		CollectionID:   collection.ID,
		Filename:       "runbook.md",
		ChecksumSHA256: "aaa",
		ContentType:    "text/plain",
		Chunks:         []string{"old ready text"},
		Embeddings:     [][]float32{{1, 0}},
	})
	if err != nil {
		t.Fatalf("v1: %v", err)
	}
	doc, v2, _, err := db.PutReadyVersion(ctx, store.ReadyVersionInput{
		CollectionID:   collection.ID,
		Filename:       "runbook.md",
		ChecksumSHA256: "bbb",
		ContentType:    "text/plain",
		Chunks:         []string{"new ready text"},
		Embeddings:     [][]float32{{0, 1}},
	})
	if err != nil {
		t.Fatalf("v2: %v", err)
	}
	hits, err := db.RetrieveLatestReady(ctx, []string{collection.ID}, index.ID, []float32{0, 1}, 5)
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	if len(hits) != 1 || hits[0].VersionID != v2.ID {
		t.Fatalf("expected v2 hits, got %+v", hits)
	}

	if err := db.SetVersionStatus(ctx, v2.ID, store.VersionFailed); err != nil {
		t.Fatalf("fail v2: %v", err)
	}
	if err := db.SetCurrentReadyVersion(ctx, doc.ID, v1.ID); err != nil {
		t.Fatalf("restore v1: %v", err)
	}
	hits, err = db.RetrieveLatestReady(ctx, []string{collection.ID}, index.ID, []float32{1, 0}, 5)
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	if len(hits) != 1 || hits[0].VersionID != v1.ID {
		t.Fatalf("failed v2 must leave v1 retrievable, got %+v", hits)
	}
}
