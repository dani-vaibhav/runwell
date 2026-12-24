package ingest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dani-vaibhav/runwell/internal/provider"
	"github.com/dani-vaibhav/runwell/internal/rag"
	"github.com/dani-vaibhav/runwell/internal/storage"
	"github.com/dani-vaibhav/runwell/internal/store"
)

const maxAttempts = 5

// Worker claims ingest jobs and activates ready versions.
type Worker struct {
	store     store.Store
	files     *storage.FS
	embedding provider.EmbeddingProvider
	vision    provider.VisionProvider
}

// NewWorker constructs an ingest worker.
func NewWorker(db store.Store, files *storage.FS, embedding provider.EmbeddingProvider, vision provider.VisionProvider) *Worker {
	return &Worker{store: db, files: files, embedding: embedding, vision: vision}
}

// Run claims jobs until the context is cancelled.
func (w *Worker) Run(ctx context.Context) error {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := w.ProcessOnce(ctx); err != nil && !errors.Is(err, store.ErrNotFound) && ctx.Err() == nil {
			// Keep polling after individual job failures.
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// ProcessOnce claims and processes a single job when one is available.
func (w *Worker) ProcessOnce(ctx context.Context) error {
	job, err := w.store.ClaimJob(ctx, 2*time.Minute)
	if err != nil {
		return err
	}
	if err := w.process(ctx, job); err != nil {
		terminal := job.Attempts >= maxAttempts
		retryAt := time.Now().UTC().Add(time.Duration(1<<job.Attempts) * time.Second)
		_ = w.store.FailJob(ctx, job.ID, job.DocumentVersionID, err.Error(), retryAt, terminal)
		return err
	}
	return nil
}

func (w *Worker) process(ctx context.Context, job store.IngestJob) error {
	version, err := w.store.GetVersion(ctx, job.DocumentVersionID)
	if err != nil {
		return err
	}
	if w.files == nil {
		return fmt.Errorf("file storage is unavailable")
	}
	data, err := w.files.Get(version.StorageKey)
	if err != nil {
		return err
	}
	text, err := ExtractText(ctx, version.Filename, version.ContentType, data, w.vision)
	if err != nil {
		return err
	}
	chunks := rag.ChunkText(text)
	if len(chunks) == 0 {
		return fmt.Errorf("no extractable text")
	}
	vectors, err := w.embedding.Embed(ctx, chunks)
	if err != nil {
		return err
	}
	return w.store.CompleteJob(ctx, job.ID, version.ID, chunks, vectors)
}

// Reindex rebuilds a new physical embedding space and activates it after validation.
func Reindex(ctx context.Context, db store.Store, files *storage.FS, embedding provider.EmbeddingProvider, vision provider.VisionProvider) (store.EmbeddingIndex, error) {
	identity := embedding.Identity()
	index, err := db.CreateBuildingIndex(ctx, store.EmbeddingIndex{
		Provider:          identity.Provider,
		Model:             identity.Model,
		Dimensions:        identity.Dimensions,
		PreprocessVersion: identity.PreprocessVersion,
	})
	if err != nil {
		return store.EmbeddingIndex{}, err
	}
	versions, err := db.ListReadyVersions(ctx)
	if err != nil {
		return store.EmbeddingIndex{}, err
	}
	for _, version := range versions {
		data, err := files.Get(version.StorageKey)
		if err != nil {
			return store.EmbeddingIndex{}, fmt.Errorf("read %s: %w", version.Filename, err)
		}
		text, err := ExtractText(ctx, version.Filename, version.ContentType, data, vision)
		if err != nil {
			return store.EmbeddingIndex{}, err
		}
		chunks := rag.ChunkText(text)
		vectors, err := embedding.Embed(ctx, chunks)
		if err != nil {
			return store.EmbeddingIndex{}, err
		}
		if err := db.InsertIndexedChunks(ctx, version.ID, index.ID, chunks, vectors); err != nil {
			return store.EmbeddingIndex{}, err
		}
	}
	if err := db.ActivateIndex(ctx, index.ID); err != nil {
		return store.EmbeddingIndex{}, err
	}
	index.Status = store.IndexActive
	return index, nil
}
