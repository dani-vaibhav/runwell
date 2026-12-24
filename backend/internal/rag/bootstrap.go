package rag

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/provider"
	"github.com/dani-vaibhav/runwell/internal/storage"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/google/uuid"
)

const bootstrapFilename = "checkout-failover.md"

const bootstrapBody = "Support runbook: after a failed database failover, restart the checkout API, confirm /healthz, then return traffic to the pool."

// SeedReadyDocument inserts one ready support runbook when bootstrap is enabled.
func SeedReadyDocument(ctx context.Context, db store.Store, files *storage.FS, embedding provider.EmbeddingProvider) error {
	collection, err := collectionBySlug(ctx, db, auth.CollectionSupportSlug)
	if err != nil {
		return err
	}
	if _, err := db.GetDocumentByFilename(ctx, collection.ID, bootstrapFilename); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}

	sum := sha256.Sum256([]byte(bootstrapBody))
	checksum := hex.EncodeToString(sum[:])
	versionID := uuid.NewString()
	key := storage.Key(collection.ID, versionID)
	if files != nil {
		if err := files.Put(key, []byte(bootstrapBody)); err != nil {
			return err
		}
	}
	chunks := ChunkText(bootstrapBody)
	vectors, err := embedding.Embed(ctx, chunks)
	if err != nil {
		return err
	}
	_, _, _, err = db.PutReadyVersion(ctx, store.ReadyVersionInput{
		VersionID:      versionID,
		CollectionID:   collection.ID,
		Filename:       bootstrapFilename,
		ChecksumSHA256: checksum,
		ContentType:    "text/markdown",
		StorageKey:     key,
		Chunks:         chunks,
		Embeddings:     vectors,
	})
	return err
}

func collectionBySlug(ctx context.Context, db store.Store, slug string) (store.Collection, error) {
	collections, err := db.ListCollections(ctx)
	if err != nil {
		return store.Collection{}, err
	}
	for _, collection := range collections {
		if collection.Slug == slug {
			return collection, nil
		}
	}
	return store.Collection{}, fmt.Errorf("collection %s not found", slug)
}
