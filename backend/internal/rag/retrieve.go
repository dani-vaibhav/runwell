package rag

import (
	"context"
	"fmt"

	"github.com/dani-vaibhav/runwell/internal/provider"
	"github.com/dani-vaibhav/runwell/internal/store"
)

// Service retrieves latest ready chunks through provider ports only.
type Service struct {
	store     store.Store
	embedding provider.EmbeddingProvider
}

// New constructs a retrieval service.
func New(db store.Store, embedding provider.EmbeddingProvider) *Service {
	return &Service{store: db, embedding: embedding}
}

// Retrieve embeds the query and searches latest ready versions in one collection.
func (s *Service) Retrieve(ctx context.Context, collectionID, query string, limit int) ([]store.RetrievalHit, error) {
	if limit <= 0 {
		limit = 5
	}
	index, err := s.store.GetActiveIndex(ctx)
	if err != nil {
		return nil, err
	}
	identity := s.embedding.Identity()
	if index.Provider != identity.Provider || index.Model != identity.Model || index.Dimensions != identity.Dimensions || index.PreprocessVersion != identity.PreprocessVersion {
		return nil, fmt.Errorf("embedding space mismatch")
	}
	vectors, err := s.embedding.Embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 {
		return nil, fmt.Errorf("expected one query embedding")
	}
	return s.store.RetrieveLatestReady(ctx, []string{collectionID}, index.ID, vectors[0], limit)
}
