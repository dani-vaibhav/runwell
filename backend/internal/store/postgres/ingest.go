package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Store) QueueUpload(ctx context.Context, input store.ReadyVersionInput) (store.QueuedUpload, error) {
	if existing, err := s.GetVersionByChecksum(ctx, input.CollectionID, input.ChecksumSHA256); err == nil {
		if _, err := s.pool.Exec(ctx, `UPDATE documents SET deleted_at = NULL WHERE id = $1`, existing.DocumentID); err != nil {
			return store.QueuedUpload{}, err
		}
		doc, docErr := s.documentByID(ctx, existing.DocumentID)
		job, _ := s.GetJobByVersion(ctx, existing.ID)
		return store.QueuedUpload{Document: doc, Version: existing, Job: job, Reused: true}, docErr
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.QueuedUpload{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return store.QueuedUpload{}, err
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
		return store.QueuedUpload{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE documents SET deleted_at = NULL WHERE id = $1`, doc.ID); err != nil {
		return store.QueuedUpload{}, err
	}

	var nextNumber int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version_number), 0) + 1 FROM document_versions WHERE document_id = $1`, doc.ID).Scan(&nextNumber); err != nil {
		return store.QueuedUpload{}, err
	}
	if input.VersionID == "" {
		input.VersionID = uuid.NewString()
	}
	var version store.DocumentVersion
	err = tx.QueryRow(ctx, `
		INSERT INTO document_versions (
			id, document_id, collection_id, version_number, checksum_sha256, filename, content_type, storage_key, status
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'queued')
		RETURNING id, document_id, collection_id, version_number, checksum_sha256, filename, content_type, storage_key, status`,
		input.VersionID, doc.ID, input.CollectionID, nextNumber, input.ChecksumSHA256, input.Filename, input.ContentType, input.StorageKey,
	).Scan(&version.ID, &version.DocumentID, &version.CollectionID, &version.VersionNumber, &version.ChecksumSHA256, &version.Filename, &version.ContentType, &version.StorageKey, &version.Status)
	if isUniqueViolation(err) {
		return store.QueuedUpload{}, store.ErrConflict
	}
	if err != nil {
		return store.QueuedUpload{}, err
	}
	var job store.IngestJob
	err = tx.QueryRow(ctx, `
		INSERT INTO ingest_jobs (document_version_id, status) VALUES ($1, 'queued')
		RETURNING id, document_version_id, status, attempts, available_at, COALESCE(last_error, '')`, version.ID).
		Scan(&job.ID, &job.DocumentVersionID, &job.Status, &job.Attempts, &job.AvailableAt, &job.LastError)
	if err != nil {
		return store.QueuedUpload{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return store.QueuedUpload{}, err
	}
	return store.QueuedUpload{Document: doc, Version: version, Job: job}, nil
}

func (s *Store) GetJob(ctx context.Context, id string) (store.IngestJob, error) {
	var job store.IngestJob
	err := s.pool.QueryRow(ctx, `
		SELECT id, document_version_id, status, attempts, available_at, COALESCE(last_error, '')
		FROM ingest_jobs WHERE id = $1`, id).
		Scan(&job.ID, &job.DocumentVersionID, &job.Status, &job.Attempts, &job.AvailableAt, &job.LastError)
	return job, mapErr(err)
}

func (s *Store) GetJobByVersion(ctx context.Context, versionID string) (store.IngestJob, error) {
	var job store.IngestJob
	err := s.pool.QueryRow(ctx, `
		SELECT id, document_version_id, status, attempts, available_at, COALESCE(last_error, '')
		FROM ingest_jobs WHERE document_version_id = $1 ORDER BY created_at DESC LIMIT 1`, versionID).
		Scan(&job.ID, &job.DocumentVersionID, &job.Status, &job.Attempts, &job.AvailableAt, &job.LastError)
	return job, mapErr(err)
}

func (s *Store) ClaimJob(ctx context.Context, lease time.Duration) (store.IngestJob, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return store.IngestJob{}, err
	}
	defer tx.Rollback(ctx)

	var job store.IngestJob
	err = tx.QueryRow(ctx, `
		SELECT id, document_version_id, status, attempts, available_at, COALESCE(last_error, '')
		FROM ingest_jobs
		WHERE (status = 'queued' AND available_at <= now())
		   OR (status = 'running' AND lease_until IS NOT NULL AND lease_until < now())
		ORDER BY available_at
		FOR UPDATE SKIP LOCKED
		LIMIT 1`).
		Scan(&job.ID, &job.DocumentVersionID, &job.Status, &job.Attempts, &job.AvailableAt, &job.LastError)
	if err != nil {
		return store.IngestJob{}, mapErr(err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE ingest_jobs SET status = 'running', attempts = attempts + 1, lease_until = now() + $2::interval
		WHERE id = $1`, job.ID, fmt.Sprintf("%d seconds", int(lease.Seconds()))); err != nil {
		return store.IngestJob{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE document_versions SET status = 'processing' WHERE id = $1 AND status <> 'ready'`, job.DocumentVersionID); err != nil {
		return store.IngestJob{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return store.IngestJob{}, err
	}
	job.Status = store.JobRunning
	job.Attempts++
	return job, nil
}

func (s *Store) CompleteJob(ctx context.Context, jobID, versionID string, chunks []string, embeddings [][]float32) error {
	index, err := s.GetActiveIndex(ctx)
	if err != nil {
		return err
	}
	version, err := s.GetVersion(ctx, versionID)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if err := insertChunks(ctx, tx, versionID, index, chunks, embeddings); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE document_versions SET status = 'ready' WHERE id = $1`, versionID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE documents SET current_ready_version_id = $2
		WHERE id = $1 AND (
			current_ready_version_id IS NULL OR current_ready_version_id IN (
				SELECT id FROM document_versions WHERE document_id = $1 AND version_number <= $3
			)
		)`, version.DocumentID, versionID, version.VersionNumber); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE ingest_jobs SET status = 'succeeded', lease_until = NULL, last_error = NULL WHERE id = $1`, jobID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) FailJob(ctx context.Context, jobID, versionID, message string, retryAt time.Time, terminal bool) error {
	status := store.JobQueued
	versionStatus := store.VersionQueued
	if terminal {
		status = store.JobFailed
		versionStatus = store.VersionFailed
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `
		UPDATE ingest_jobs SET status = $2, available_at = $3, last_error = $4, lease_until = NULL WHERE id = $1`,
		jobID, status, retryAt, message); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE document_versions SET status = $2 WHERE id = $1 AND status <> 'ready'`, versionID, versionStatus); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) SoftDeleteDocument(ctx context.Context, documentID string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE documents SET deleted_at = now() WHERE id = $1 AND deleted_at IS NULL`, documentID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) ListReadyVersions(ctx context.Context) ([]store.DocumentVersion, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT v.id, v.document_id, v.collection_id, v.version_number, v.checksum_sha256, v.filename, v.content_type, v.storage_key, v.status
		FROM document_versions v
		JOIN documents d ON d.id = v.document_id
		WHERE v.status = 'ready' AND d.deleted_at IS NULL
		ORDER BY v.created_at`)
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

func (s *Store) documentByID(ctx context.Context, id string) (store.Document, error) {
	var doc store.Document
	err := s.pool.QueryRow(ctx, `
		SELECT id, collection_id, filename, COALESCE(current_ready_version_id::text, ''), deleted_at IS NOT NULL
		FROM documents WHERE id = $1`, id).
		Scan(&doc.ID, &doc.CollectionID, &doc.Filename, &doc.CurrentReadyVersionID, &doc.Deleted)
	return doc, mapErr(err)
}

func insertChunks(ctx context.Context, tx pgx.Tx, versionID string, index store.EmbeddingIndex, chunks []string, embeddings [][]float32) error {
	if !tableNamePattern.MatchString(index.PhysicalTable) {
		return fmt.Errorf("invalid physical table name")
	}
	var documentID, collectionID string
	if err := tx.QueryRow(ctx, `SELECT document_id, collection_id FROM document_versions WHERE id = $1`, versionID).
		Scan(&documentID, &collectionID); err != nil {
		return err
	}
	for i, content := range chunks {
		var chunkID string
		if err := tx.QueryRow(ctx, `
			INSERT INTO chunks (document_version_id, document_id, collection_id, index_id, chunk_index, content)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (document_version_id, index_id, chunk_index) DO UPDATE SET content = EXCLUDED.content
			RETURNING id`, versionID, documentID, collectionID, index.ID, i, content).Scan(&chunkID); err != nil {
			return err
		}
		if i >= len(embeddings) {
			return fmt.Errorf("missing embedding for chunk %d", i)
		}
		if _, err := tx.Exec(ctx, fmt.Sprintf(`
			INSERT INTO %s (chunk_id, embedding) VALUES ($1, $2::vector)
			ON CONFLICT (chunk_id) DO UPDATE SET embedding = EXCLUDED.embedding`, index.PhysicalTable),
			chunkID, vectorLiteral(embeddings[i])); err != nil {
			return err
		}
	}
	return nil
}
