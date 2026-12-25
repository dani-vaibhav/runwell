package postgres

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var tableNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func (s *Store) EnsureActiveIndex(ctx context.Context, index store.EmbeddingIndex) (store.EmbeddingIndex, error) {
	current, err := s.GetActiveIndex(ctx)
	if err == nil {
		return current, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return store.EmbeddingIndex{}, err
	}
	if index.ID == "" {
		index.ID = uuid.NewString()
	}
	if index.PhysicalTable == "" {
		index.PhysicalTable = "emb_" + strings.ReplaceAll(index.ID, "-", "")
	}
	if !tableNamePattern.MatchString(index.PhysicalTable) {
		return store.EmbeddingIndex{}, fmt.Errorf("invalid physical table name")
	}
	if index.Dimensions <= 0 {
		return store.EmbeddingIndex{}, fmt.Errorf("embedding dimensions must be positive")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return store.EmbeddingIndex{}, err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			chunk_id UUID PRIMARY KEY REFERENCES chunks(id) ON DELETE CASCADE,
			embedding vector(%d) NOT NULL
		)`, index.PhysicalTable, index.Dimensions))
	if err != nil {
		return store.EmbeddingIndex{}, err
	}
	_, err = tx.Exec(ctx, fmt.Sprintf(`
		CREATE INDEX IF NOT EXISTS %s_hnsw_idx ON %s USING hnsw (embedding vector_cosine_ops)`,
		index.PhysicalTable, index.PhysicalTable))
	if err != nil {
		return store.EmbeddingIndex{}, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO embedding_indexes (id, provider, model, dimensions, preprocess_version, status, physical_table)
		VALUES ($1, $2, $3, $4, $5, 'active', $6)
		RETURNING id`,
		index.ID, index.Provider, index.Model, index.Dimensions, index.PreprocessVersion, index.PhysicalTable,
	).Scan(&index.ID)
	if err != nil {
		return store.EmbeddingIndex{}, err
	}
	index.Status = store.IndexActive
	if err := tx.Commit(ctx); err != nil {
		return store.EmbeddingIndex{}, err
	}
	return index, nil
}

func (s *Store) GetActiveIndex(ctx context.Context) (store.EmbeddingIndex, error) {
	var index store.EmbeddingIndex
	err := s.pool.QueryRow(ctx, `
		SELECT id, provider, model, dimensions, preprocess_version, status, physical_table
		FROM embedding_indexes WHERE status = 'active'`).
		Scan(&index.ID, &index.Provider, &index.Model, &index.Dimensions, &index.PreprocessVersion, &index.Status, &index.PhysicalTable)
	return index, mapErr(err)
}

func (s *Store) PutReadyVersion(ctx context.Context, input store.ReadyVersionInput) (store.Document, store.DocumentVersion, bool, error) {
	if existing, err := s.GetVersionByChecksum(ctx, input.CollectionID, input.ChecksumSHA256); err == nil {
		if _, err := s.pool.Exec(ctx, `UPDATE documents SET deleted_at = NULL WHERE id = $1`, existing.DocumentID); err != nil {
			return store.Document{}, store.DocumentVersion{}, false, err
		}
		doc, docErr := s.GetDocument(ctx, existing.DocumentID)
		return doc, existing, true, docErr
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.Document{}, store.DocumentVersion{}, false, err
	}

	index, err := s.GetActiveIndex(ctx)
	if err != nil {
		return store.Document{}, store.DocumentVersion{}, false, err
	}
	if !tableNamePattern.MatchString(index.PhysicalTable) {
		return store.Document{}, store.DocumentVersion{}, false, fmt.Errorf("invalid physical table name")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return store.Document{}, store.DocumentVersion{}, false, err
	}
	defer tx.Rollback(ctx)

	var doc store.Document
	err = tx.QueryRow(ctx, `
		SELECT id, collection_id, filename, COALESCE(current_ready_version_id::text, ''), deleted_at IS NOT NULL
		FROM documents WHERE collection_id = $1 AND filename = $2`, input.CollectionID, input.Filename).
		Scan(&doc.ID, &doc.CollectionID, &doc.Filename, &doc.CurrentReadyVersionID, &doc.Deleted)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `
			INSERT INTO documents (collection_id, filename) VALUES ($1, $2)
			RETURNING id, collection_id, filename`, input.CollectionID, input.Filename).
			Scan(&doc.ID, &doc.CollectionID, &doc.Filename)
	}
	if err != nil {
		return store.Document{}, store.DocumentVersion{}, false, err
	}

	var nextNumber int
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(version_number), 0) + 1 FROM document_versions WHERE document_id = $1`, doc.ID).
		Scan(&nextNumber); err != nil {
		return store.Document{}, store.DocumentVersion{}, false, err
	}

	var version store.DocumentVersion
	if input.VersionID == "" {
		err = tx.QueryRow(ctx, `
			INSERT INTO document_versions (
				document_id, collection_id, version_number, checksum_sha256, filename, content_type, storage_key, status
			) VALUES ($1, $2, $3, $4, $5, $6, $7, 'ready')
			RETURNING id, document_id, collection_id, version_number, checksum_sha256, filename, content_type, storage_key, status`,
			doc.ID, input.CollectionID, nextNumber, input.ChecksumSHA256, input.Filename, input.ContentType, input.StorageKey,
		).Scan(&version.ID, &version.DocumentID, &version.CollectionID, &version.VersionNumber, &version.ChecksumSHA256, &version.Filename, &version.ContentType, &version.StorageKey, &version.Status)
	} else {
		err = tx.QueryRow(ctx, `
			INSERT INTO document_versions (
				id, document_id, collection_id, version_number, checksum_sha256, filename, content_type, storage_key, status
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'ready')
			RETURNING id, document_id, collection_id, version_number, checksum_sha256, filename, content_type, storage_key, status`,
			input.VersionID, doc.ID, input.CollectionID, nextNumber, input.ChecksumSHA256, input.Filename, input.ContentType, input.StorageKey,
		).Scan(&version.ID, &version.DocumentID, &version.CollectionID, &version.VersionNumber, &version.ChecksumSHA256, &version.Filename, &version.ContentType, &version.StorageKey, &version.Status)
	}
	if isUniqueViolation(err) {
		return store.Document{}, store.DocumentVersion{}, false, store.ErrConflict
	}
	if err != nil {
		return store.Document{}, store.DocumentVersion{}, false, err
	}

	for i, content := range input.Chunks {
		var chunkID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO chunks (document_version_id, document_id, collection_id, index_id, chunk_index, content)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, version.ID, doc.ID, input.CollectionID, index.ID, i, content).Scan(&chunkID); err != nil {
			return store.Document{}, store.DocumentVersion{}, false, err
		}
		if i >= len(input.Embeddings) {
			return store.Document{}, store.DocumentVersion{}, false, fmt.Errorf("missing embedding for chunk %d", i)
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`INSERT INTO %s (chunk_id, embedding) VALUES ($1, $2::vector)`, index.PhysicalTable),
			chunkID, vectorLiteral(input.Embeddings[i])); err != nil {
			return store.Document{}, store.DocumentVersion{}, false, err
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE documents SET current_ready_version_id = $2, deleted_at = NULL WHERE id = $1`, doc.ID, version.ID); err != nil {
		return store.Document{}, store.DocumentVersion{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return store.Document{}, store.DocumentVersion{}, false, err
	}
	doc.CurrentReadyVersionID = version.ID
	doc.Deleted = false
	return doc, version, false, nil
}

func (s *Store) GetDocument(ctx context.Context, id string) (store.Document, error) {
	var doc store.Document
	err := s.pool.QueryRow(ctx, `
		SELECT id, collection_id, filename, COALESCE(current_ready_version_id::text, ''), deleted_at IS NOT NULL
		FROM documents WHERE id = $1 AND deleted_at IS NULL`, id).
		Scan(&doc.ID, &doc.CollectionID, &doc.Filename, &doc.CurrentReadyVersionID, &doc.Deleted)
	return doc, mapErr(err)
}

func (s *Store) GetDocumentByFilename(ctx context.Context, collectionID, filename string) (store.Document, error) {
	var doc store.Document
	err := s.pool.QueryRow(ctx, `
		SELECT id, collection_id, filename, COALESCE(current_ready_version_id::text, ''), deleted_at IS NOT NULL
		FROM documents WHERE collection_id = $1 AND filename = $2 AND deleted_at IS NULL`, collectionID, filename).
		Scan(&doc.ID, &doc.CollectionID, &doc.Filename, &doc.CurrentReadyVersionID, &doc.Deleted)
	return doc, mapErr(err)
}

func (s *Store) ListDocuments(ctx context.Context, collectionID string) ([]store.Document, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, collection_id, filename, COALESCE(current_ready_version_id::text, ''), deleted_at IS NOT NULL
		FROM documents WHERE collection_id = $1 AND deleted_at IS NULL ORDER BY filename`, collectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	docs := make([]store.Document, 0)
	for rows.Next() {
		var doc store.Document
		if err := rows.Scan(&doc.ID, &doc.CollectionID, &doc.Filename, &doc.CurrentReadyVersionID, &doc.Deleted); err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
	return docs, rows.Err()
}

func (s *Store) GetVersion(ctx context.Context, id string) (store.DocumentVersion, error) {
	var version store.DocumentVersion
	err := s.pool.QueryRow(ctx, `
		SELECT id, document_id, collection_id, version_number, checksum_sha256, filename, content_type, storage_key, status
		FROM document_versions WHERE id = $1`, id).
		Scan(&version.ID, &version.DocumentID, &version.CollectionID, &version.VersionNumber, &version.ChecksumSHA256, &version.Filename, &version.ContentType, &version.StorageKey, &version.Status)
	return version, mapErr(err)
}

func (s *Store) ListVersions(ctx context.Context, documentID string) ([]store.DocumentVersion, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, document_id, collection_id, version_number, checksum_sha256, filename, content_type, storage_key, status
		FROM document_versions WHERE document_id = $1 ORDER BY version_number`, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	versions := make([]store.DocumentVersion, 0)
	for rows.Next() {
		var version store.DocumentVersion
		if err := rows.Scan(&version.ID, &version.DocumentID, &version.CollectionID, &version.VersionNumber, &version.ChecksumSHA256, &version.Filename, &version.ContentType, &version.StorageKey, &version.Status); err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}

func (s *Store) GetVersionByChecksum(ctx context.Context, collectionID, checksum string) (store.DocumentVersion, error) {
	var version store.DocumentVersion
	err := s.pool.QueryRow(ctx, `
		SELECT id, document_id, collection_id, version_number, checksum_sha256, filename, content_type, storage_key, status
		FROM document_versions WHERE collection_id = $1 AND checksum_sha256 = $2`, collectionID, checksum).
		Scan(&version.ID, &version.DocumentID, &version.CollectionID, &version.VersionNumber, &version.ChecksumSHA256, &version.Filename, &version.ContentType, &version.StorageKey, &version.Status)
	return version, mapErr(err)
}

func (s *Store) SetVersionStatus(ctx context.Context, versionID, status string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE document_versions SET status = $2 WHERE id = $1`, versionID, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) SetCurrentReadyVersion(ctx context.Context, documentID, versionID string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE documents SET current_ready_version_id = $2 WHERE id = $1`, documentID, versionID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) RetrieveLatestReady(ctx context.Context, collectionIDs []string, indexID string, query []float32, limit int) ([]store.RetrievalHit, error) {
	index, err := s.GetActiveIndex(ctx)
	if err != nil {
		return nil, err
	}
	if index.ID != indexID {
		return nil, fmt.Errorf("retrieval requested a non-active index")
	}
	if !tableNamePattern.MatchString(index.PhysicalTable) {
		return nil, fmt.Errorf("invalid physical table name")
	}
	if limit <= 0 {
		limit = 5
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(`
		WITH scoped AS MATERIALIZED (
			SELECT c.id AS chunk_id, d.id AS document_id, v.id AS version_id, d.filename, c.content, e.embedding
			FROM documents d
			JOIN document_versions v ON v.id = d.current_ready_version_id
			JOIN chunks c ON c.document_version_id = v.id AND c.index_id = $2
			JOIN %s e ON e.chunk_id = c.id
			WHERE d.collection_id = ANY($3)
			  AND c.collection_id = ANY($3)
			  AND d.deleted_at IS NULL
			  AND v.status = 'ready'
		)
		SELECT chunk_id, document_id, version_id, filename, content, (embedding <=> $1::vector) AS distance
		FROM scoped
		ORDER BY embedding <=> $1::vector
		LIMIT $4`, index.PhysicalTable), vectorLiteral(query), indexID, collectionIDs, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []store.RetrievalHit
	for rows.Next() {
		var hit store.RetrievalHit
		var distance float32
		if err := rows.Scan(&hit.ChunkID, &hit.DocumentID, &hit.VersionID, &hit.Filename, &hit.Content, &distance); err != nil {
			return nil, err
		}
		hit.Score = 1 - distance
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}

func vectorLiteral(values []float32) string {
	parts := make([]string, len(values))
	for i, value := range values {
		parts[i] = fmt.Sprintf("%g", value)
	}
	return "[" + strings.Join(parts, ",") + "]"
}
