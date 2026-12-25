package memory

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/google/uuid"
)

// Store is an in-memory Store used by unit tests.
type Store struct {
	mu           sync.Mutex
	users        map[string]store.User
	usersByMail  map[string]string
	sessions     map[string]store.Session
	sessionByTok map[string]string
	collections  map[string]store.Collection
	permissions  map[string]store.Permission
	audit        []store.AuditEvent

	activeIndex        store.EmbeddingIndex
	documents          map[string]store.Document
	documentsByName    map[string]store.Document
	versions           map[string]store.DocumentVersion
	versionsByChecksum map[string]store.DocumentVersion
	versionsByDoc      map[string][]store.DocumentVersion
	nextVersion        map[string]int
	chunks             map[string][]store.Chunk
	jobs               map[string]store.IngestJob
	indexes            []store.EmbeddingIndex
	conversations      map[string]store.Conversation
	messages           map[string][]store.Message
	evalRuns           []store.EvalRun
}

// New returns an empty memory store.
func New() *Store {
	return &Store{
		users:        make(map[string]store.User),
		usersByMail:  make(map[string]string),
		sessions:     make(map[string]store.Session),
		sessionByTok: make(map[string]string),
		collections:  make(map[string]store.Collection),
		permissions:  make(map[string]store.Permission),
	}
}

func (s *Store) Ping(context.Context) error { return nil }

func (s *Store) CreateUser(_ context.Context, user store.User) (store.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user.Email = normalizeEmail(user.Email)
	if _, exists := s.usersByMail[user.Email]; exists {
		return store.User{}, store.ErrConflict
	}
	if user.ID == "" {
		user.ID = uuid.NewString()
	}
	s.users[user.ID] = user
	s.usersByMail[user.Email] = user.ID
	return user, nil
}

func (s *Store) GetUserByEmail(_ context.Context, email string) (store.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.usersByMail[normalizeEmail(email)]
	if !ok {
		return store.User{}, store.ErrNotFound
	}
	return s.users[id], nil
}

func (s *Store) GetUserByID(_ context.Context, id string) (store.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	user, ok := s.users[id]
	if !ok {
		return store.User{}, store.ErrNotFound
	}
	return user, nil
}

func (s *Store) ListUsers(_ context.Context) ([]store.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]store.User, 0, len(s.users))
	for _, user := range s.users {
		out = append(out, user)
	}
	return out, nil
}

func (s *Store) CreateSession(_ context.Context, session store.Session) (store.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if session.ID == "" {
		session.ID = uuid.NewString()
	}
	s.sessions[session.ID] = session
	s.sessionByTok[string(session.TokenHash)] = session.ID
	return session, nil
}

func (s *Store) GetSessionByTokenHash(_ context.Context, tokenHash []byte) (store.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.sessionByTok[string(tokenHash)]
	if !ok {
		return store.Session{}, store.ErrNotFound
	}
	return s.sessions[id], nil
}

func (s *Store) TouchSession(_ context.Context, id string, seenAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[id]
	if !ok {
		return store.ErrNotFound
	}
	session.LastSeenAt = seenAt
	s.sessions[id] = session
	return nil
}

func (s *Store) UpdateSessionCSRF(_ context.Context, id string, csrfHash []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[id]
	if !ok {
		return store.ErrNotFound
	}
	session.CSRFTokenHash = csrfHash
	s.sessions[id] = session
	return nil
}

func (s *Store) RevokeSession(_ context.Context, id string, revokedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[id]
	if !ok {
		return store.ErrNotFound
	}
	session.RevokedAt = &revokedAt
	s.sessions[id] = session
	return nil
}

func (s *Store) CreateCollection(_ context.Context, collection store.Collection) (store.Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.collections {
		if existing.Slug == collection.Slug {
			return store.Collection{}, store.ErrConflict
		}
	}
	if collection.ID == "" {
		collection.ID = uuid.NewString()
	}
	s.collections[collection.ID] = collection
	return collection, nil
}

func (s *Store) GetCollection(_ context.Context, id string) (store.Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	collection, ok := s.collections[id]
	if !ok {
		return store.Collection{}, store.ErrNotFound
	}
	collection.DocumentCount = s.documentCountLocked(id)
	return collection, nil
}

func (s *Store) ListCollections(_ context.Context) ([]store.Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]store.Collection, 0, len(s.collections))
	for _, collection := range s.collections {
		collection.DocumentCount = s.documentCountLocked(collection.ID)
		out = append(out, collection)
	}
	return out, nil
}

func (s *Store) UpdateCollection(_ context.Context, collection store.Collection) (store.Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.collections[collection.ID]
	if !ok {
		return store.Collection{}, store.ErrNotFound
	}
	existing.Name = collection.Name
	s.collections[collection.ID] = existing
	existing.DocumentCount = s.documentCountLocked(collection.ID)
	return existing, nil
}

func (s *Store) DeleteCollection(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.collections[id]; !ok {
		return store.ErrNotFound
	}
	delete(s.collections, id)
	for key, permission := range s.permissions {
		if permission.CollectionID == id {
			delete(s.permissions, key)
		}
	}
	s.ensureDocs()
	for docID, doc := range s.documents {
		if doc.CollectionID != id {
			continue
		}
		delete(s.documents, docID)
		delete(s.documentsByName, filenameKey(doc.CollectionID, doc.Filename))
		for _, version := range s.versionsByDoc[docID] {
			delete(s.versions, version.ID)
			delete(s.versionsByChecksum, checksumKey(version.CollectionID, version.ChecksumSHA256))
			delete(s.chunks, version.ID)
		}
		delete(s.versionsByDoc, docID)
		delete(s.nextVersion, docID)
	}
	if s.conversations != nil {
		for conversationID, conversation := range s.conversations {
			if conversation.CollectionID == id {
				delete(s.conversations, conversationID)
				delete(s.messages, conversationID)
			}
		}
	}
	return nil
}

func (s *Store) documentCountLocked(collectionID string) int {
	count := 0
	for _, doc := range s.documents {
		if doc.CollectionID == collectionID && !doc.Deleted {
			count++
		}
	}
	return count
}

func permKey(collectionID, userID string) string { return collectionID + ":" + userID }

func (s *Store) UpsertPermission(_ context.Context, permission store.Permission) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.permissions[permKey(permission.CollectionID, permission.UserID)] = permission
	return nil
}

func (s *Store) GetPermission(_ context.Context, collectionID, userID string) (store.Permission, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	permission, ok := s.permissions[permKey(collectionID, userID)]
	if !ok {
		return store.Permission{}, store.ErrNotFound
	}
	return permission, nil
}

func (s *Store) ListPermissionsForUser(_ context.Context, userID string) ([]store.Permission, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []store.Permission
	for _, permission := range s.permissions {
		if permission.UserID == userID {
			out = append(out, permission)
		}
	}
	return out, nil
}

func (s *Store) ListPermissionsForCollection(_ context.Context, collectionID string) ([]store.Permission, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []store.Permission
	for _, permission := range s.permissions {
		if permission.CollectionID == collectionID {
			out = append(out, permission)
		}
	}
	return out, nil
}

func (s *Store) AppendAudit(_ context.Context, event store.AuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audit = append(s.audit, event)
	return nil
}

func (s *Store) ListAudit(_ context.Context) ([]store.AuditEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]store.AuditEvent, len(s.audit))
	copy(out, s.audit)
	return out, nil
}

func (s *Store) Close() {}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
