package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/google/uuid"
)

func (s *Store) CreateBuildingIndex(ctx context.Context, index store.EmbeddingIndex) (store.EmbeddingIndex, error) {
	if index.ID == "" {
		index.ID = uuid.NewString()
	}
	if index.PhysicalTable == "" {
		index.PhysicalTable = "emb_" + strings.ReplaceAll(index.ID, "-", "")
	}
	if !tableNamePattern.MatchString(index.PhysicalTable) {
		return store.EmbeddingIndex{}, fmt.Errorf("invalid physical table name")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return store.EmbeddingIndex{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			chunk_id UUID PRIMARY KEY REFERENCES chunks(id) ON DELETE CASCADE,
			embedding vector(%d) NOT NULL
		)`, index.PhysicalTable, index.Dimensions)); err != nil {
		return store.EmbeddingIndex{}, err
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(`
		CREATE INDEX IF NOT EXISTS %s_hnsw_idx ON %s USING hnsw (embedding vector_cosine_ops)`,
		index.PhysicalTable, index.PhysicalTable)); err != nil {
		return store.EmbeddingIndex{}, err
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO embedding_indexes (id, provider, model, dimensions, preprocess_version, status, physical_table)
		VALUES ($1,$2,$3,$4,$5,'building',$6) RETURNING id`,
		index.ID, index.Provider, index.Model, index.Dimensions, index.PreprocessVersion, index.PhysicalTable,
	).Scan(&index.ID); err != nil {
		return store.EmbeddingIndex{}, err
	}
	index.Status = store.IndexBuilding
	return index, tx.Commit(ctx)
}

func (s *Store) ListIndexes(ctx context.Context) ([]store.EmbeddingIndex, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, provider, model, dimensions, preprocess_version, status, physical_table
		FROM embedding_indexes ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	indexes := make([]store.EmbeddingIndex, 0)
	for rows.Next() {
		var index store.EmbeddingIndex
		if err := rows.Scan(&index.ID, &index.Provider, &index.Model, &index.Dimensions, &index.PreprocessVersion, &index.Status, &index.PhysicalTable); err != nil {
			return nil, err
		}
		indexes = append(indexes, index)
	}
	return indexes, rows.Err()
}

func (s *Store) ActivateIndex(ctx context.Context, indexID string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE embedding_indexes SET status = 'retired' WHERE status = 'active'`); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE embedding_indexes SET status = 'active' WHERE id = $1`, indexID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return tx.Commit(ctx)
}

func (s *Store) RollbackIndex(ctx context.Context) (store.EmbeddingIndex, error) {
	var previous store.EmbeddingIndex
	err := s.pool.QueryRow(ctx, `
		SELECT id, provider, model, dimensions, preprocess_version, status, physical_table
		FROM embedding_indexes WHERE status = 'retired' ORDER BY created_at DESC LIMIT 1`).
		Scan(&previous.ID, &previous.Provider, &previous.Model, &previous.Dimensions, &previous.PreprocessVersion, &previous.Status, &previous.PhysicalTable)
	if err != nil {
		return store.EmbeddingIndex{}, mapErr(err)
	}
	if err := s.ActivateIndex(ctx, previous.ID); err != nil {
		return store.EmbeddingIndex{}, err
	}
	previous.Status = store.IndexActive
	return previous, nil
}

func (s *Store) InsertIndexedChunks(ctx context.Context, versionID, indexID string, chunks []string, embeddings [][]float32) error {
	var index store.EmbeddingIndex
	err := s.pool.QueryRow(ctx, `
		SELECT id, provider, model, dimensions, preprocess_version, status, physical_table
		FROM embedding_indexes WHERE id = $1`, indexID).
		Scan(&index.ID, &index.Provider, &index.Model, &index.Dimensions, &index.PreprocessVersion, &index.Status, &index.PhysicalTable)
	if err != nil {
		return mapErr(err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := insertChunks(ctx, tx, versionID, index, chunks, embeddings); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
