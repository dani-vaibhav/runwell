package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the Postgres implementation of store.Store.
type Store struct {
	pool *pgxpool.Pool
}

// Open connects to Postgres and retries until the context is done.
func Open(ctx context.Context, dsn string) (*Store, error) {
	return openWithRetry(ctx, dsn, time.Second, openOnce)
}

func openOnce(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
	}
	s := &Store{pool: pool}
	if err := s.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func openWithRetry(ctx context.Context, dsn string, interval time.Duration, open func(context.Context, string) (*Store, error)) (*Store, error) {
	if interval <= 0 {
		interval = time.Second
	}
	var last error
	for {
		store, err := open(ctx, dsn)
		if err == nil {
			return store, nil
		}
		last = err
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			if last != nil {
				return nil, last
			}
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
}

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *Store) Close() { s.pool.Close() }

// Pool exposes the underlying pool for migrations.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

func (s *Store) CreateUser(ctx context.Context, user store.User) (store.User, error) {
	user.Email = normalizeEmail(user.Email)
	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (email, password_hash, global_role)
		VALUES ($1, $2, $3)
		RETURNING id`, user.Email, user.PasswordHash, user.GlobalRole).Scan(&user.ID)
	if isUniqueViolation(err) {
		return store.User{}, store.ErrConflict
	}
	return user, err
}

func (s *Store) GetUserByEmail(ctx context.Context, email string) (store.User, error) {
	var user store.User
	err := s.pool.QueryRow(ctx, `
		SELECT id, email, password_hash, global_role FROM users WHERE email = $1`, normalizeEmail(email)).
		Scan(&user.ID, &user.Email, &user.PasswordHash, &user.GlobalRole)
	return user, mapErr(err)
}

func (s *Store) GetUserByID(ctx context.Context, id string) (store.User, error) {
	var user store.User
	err := s.pool.QueryRow(ctx, `
		SELECT id, email, password_hash, global_role FROM users WHERE id = $1`, id).
		Scan(&user.ID, &user.Email, &user.PasswordHash, &user.GlobalRole)
	return user, mapErr(err)
}

func (s *Store) ListUsers(ctx context.Context) ([]store.User, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, email, password_hash, global_role FROM users ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []store.User
	for rows.Next() {
		var user store.User
		if err := rows.Scan(&user.ID, &user.Email, &user.PasswordHash, &user.GlobalRole); err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	return users, rows.Err()
}

func (s *Store) CreateSession(ctx context.Context, session store.Session) (store.Session, error) {
	err := s.pool.QueryRow(ctx, `
		INSERT INTO sessions (user_id, token_hash, csrf_token_hash, created_at, last_seen_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id`,
		session.UserID, session.TokenHash, session.CSRFTokenHash, session.CreatedAt, session.LastSeenAt, session.ExpiresAt,
	).Scan(&session.ID)
	return session, err
}

func (s *Store) GetSessionByTokenHash(ctx context.Context, tokenHash []byte) (store.Session, error) {
	var session store.Session
	err := s.pool.QueryRow(ctx, `
		SELECT id, user_id, token_hash, csrf_token_hash, created_at, last_seen_at, expires_at, revoked_at
		FROM sessions WHERE token_hash = $1`, tokenHash).
		Scan(&session.ID, &session.UserID, &session.TokenHash, &session.CSRFTokenHash, &session.CreatedAt, &session.LastSeenAt, &session.ExpiresAt, &session.RevokedAt)
	return session, mapErr(err)
}

func (s *Store) TouchSession(ctx context.Context, id string, seenAt time.Time) error {
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET last_seen_at = $2 WHERE id = $1`, id, seenAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateSessionCSRF(ctx context.Context, id string, csrfHash []byte) error {
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET csrf_token_hash = $2 WHERE id = $1`, id, csrfHash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) RevokeSession(ctx context.Context, id string, revokedAt time.Time) error {
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET revoked_at = $2 WHERE id = $1`, id, revokedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) CreateCollection(ctx context.Context, collection store.Collection) (store.Collection, error) {
	err := s.pool.QueryRow(ctx, `
		INSERT INTO collections (slug, name) VALUES ($1, $2) RETURNING id`, collection.Slug, collection.Name).
		Scan(&collection.ID)
	if isUniqueViolation(err) {
		return store.Collection{}, store.ErrConflict
	}
	return collection, err
}

func (s *Store) GetCollection(ctx context.Context, id string) (store.Collection, error) {
	var collection store.Collection
	err := s.pool.QueryRow(ctx, `
		SELECT c.id, c.slug, c.name, COUNT(d.id) FILTER (WHERE d.deleted_at IS NULL)
		FROM collections c
		LEFT JOIN documents d ON d.collection_id = c.id
		WHERE c.id = $1
		GROUP BY c.id, c.slug, c.name`, id).
		Scan(&collection.ID, &collection.Slug, &collection.Name, &collection.DocumentCount)
	return collection, mapErr(err)
}

func (s *Store) ListCollections(ctx context.Context) ([]store.Collection, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.slug, c.name, COUNT(d.id) FILTER (WHERE d.deleted_at IS NULL)
		FROM collections c
		LEFT JOIN documents d ON d.collection_id = c.id
		GROUP BY c.id, c.slug, c.name
		ORDER BY c.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var collections []store.Collection
	for rows.Next() {
		var collection store.Collection
		if err := rows.Scan(&collection.ID, &collection.Slug, &collection.Name, &collection.DocumentCount); err != nil {
			return nil, err
		}
		collections = append(collections, collection)
	}
	return collections, rows.Err()
}

func (s *Store) UpdateCollection(ctx context.Context, collection store.Collection) (store.Collection, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE collections SET name = $2 WHERE id = $1`, collection.ID, collection.Name)
	if err != nil {
		return store.Collection{}, err
	}
	if tag.RowsAffected() == 0 {
		return store.Collection{}, store.ErrNotFound
	}
	return s.GetCollection(ctx, collection.ID)
}

func (s *Store) DeleteCollection(ctx context.Context, id string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE documents SET current_ready_version_id = NULL WHERE collection_id = $1`, id); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM collections WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return tx.Commit(ctx)
}

func (s *Store) UpsertPermission(ctx context.Context, permission store.Permission) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO collection_permissions (collection_id, user_id, access)
		VALUES ($1, $2, $3)
		ON CONFLICT (collection_id, user_id) DO UPDATE SET access = EXCLUDED.access`,
		permission.CollectionID, permission.UserID, permission.Access)
	return err
}

func (s *Store) GetPermission(ctx context.Context, collectionID, userID string) (store.Permission, error) {
	var permission store.Permission
	err := s.pool.QueryRow(ctx, `
		SELECT collection_id, user_id, access FROM collection_permissions
		WHERE collection_id = $1 AND user_id = $2`, collectionID, userID).
		Scan(&permission.CollectionID, &permission.UserID, &permission.Access)
	return permission, mapErr(err)
}

func (s *Store) ListPermissionsForUser(ctx context.Context, userID string) ([]store.Permission, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT collection_id, user_id, access FROM collection_permissions WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPermissions(rows)
}

func (s *Store) ListPermissionsForCollection(ctx context.Context, collectionID string) ([]store.Permission, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT collection_id, user_id, access FROM collection_permissions WHERE collection_id = $1`, collectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanPermissions(rows)
}

func (s *Store) AppendAudit(ctx context.Context, event store.AuditEvent) error {
	if event.Metadata == nil {
		event.Metadata = map[string]string{}
	}
	meta, err := json.Marshal(event.Metadata)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO audit_events (actor_user_id, action, resource_type, resource_id, metadata)
		VALUES ($1, $2, $3, $4, $5)`,
		nullIfEmpty(event.ActorUserID), event.Action, event.ResourceType, event.ResourceID, meta)
	return err
}

func (s *Store) ListAudit(ctx context.Context) ([]store.AuditEvent, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT COALESCE(actor_user_id::text, ''), action, resource_type, COALESCE(resource_id, ''), metadata
		FROM audit_events ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var events []store.AuditEvent
	for rows.Next() {
		var event store.AuditEvent
		var raw []byte
		if err := rows.Scan(&event.ActorUserID, &event.Action, &event.ResourceType, &event.ResourceID, &raw); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &event.Metadata)
		events = append(events, event)
	}
	return events, rows.Err()
}

func scanPermissions(rows pgx.Rows) ([]store.Permission, error) {
	var permissions []store.Permission
	for rows.Next() {
		var permission store.Permission
		if err := rows.Scan(&permission.CollectionID, &permission.UserID, &permission.Access); err != nil {
			return nil, err
		}
		permissions = append(permissions, permission)
	}
	return permissions, rows.Err()
}

func mapErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
