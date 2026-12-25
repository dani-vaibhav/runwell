package store

import (
	"context"
	"errors"
	"time"
)

var (
	// ErrNotFound is returned when a requested row does not exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict is returned when a unique constraint would be violated.
	ErrConflict = errors.New("conflict")
)

const (
	RoleViewer = "viewer"
	RoleEditor = "editor"
	RoleAdmin  = "admin"

	AccessViewer = "viewer"
	AccessEditor = "editor"
)

// User is an application account.
type User struct {
	ID           string
	Email        string
	PasswordHash string
	GlobalRole   string
}

// Session is a server-managed login session.
type Session struct {
	ID            string
	UserID        string
	TokenHash     []byte
	CSRFTokenHash []byte
	CreatedAt     time.Time
	LastSeenAt    time.Time
	ExpiresAt     time.Time
	RevokedAt     *time.Time
}

// Collection is a named knowledge grouping.
type Collection struct {
	ID            string
	Slug          string
	Name          string
	DocumentCount int
}

// Permission grants a user access to one collection.
type Permission struct {
	CollectionID string
	UserID       string
	Access       string
}

// AuditEvent records a sensitive authorization action.
type AuditEvent struct {
	ActorUserID  string
	Action       string
	ResourceType string
	ResourceID   string
	Metadata     map[string]string
}

const (
	VersionQueued     = "queued"
	VersionProcessing = "processing"
	VersionReady      = "ready"
	VersionFailed     = "failed"

	IndexBuilding = "building"
	IndexActive   = "active"
	IndexRetired  = "retired"

	JobQueued    = "queued"
	JobRunning   = "running"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"
)

// Document is a logical file in a collection.
type Document struct {
	ID                    string
	CollectionID          string
	Filename              string
	CurrentReadyVersionID string
	Deleted               bool
}

// DocumentVersion is an immutable uploaded revision.
type DocumentVersion struct {
	ID             string
	DocumentID     string
	CollectionID   string
	VersionNumber  int
	ChecksumSHA256 string
	Filename       string
	ContentType    string
	StorageKey     string
	Status         string
}

// EmbeddingIndex identifies one physical vector space.
type EmbeddingIndex struct {
	ID                string `json:"id"`
	Provider          string `json:"provider"`
	Model             string `json:"model"`
	Dimensions        int    `json:"dimensions"`
	PreprocessVersion string `json:"preprocess_version"`
	Status            string `json:"status"`
	PhysicalTable     string `json:"physical_table,omitempty"`
}

// Chunk is a retrievable text span for one version and index.
type Chunk struct {
	ID                string
	DocumentVersionID string
	DocumentID        string
	CollectionID      string
	IndexID           string
	ChunkIndex        int
	Content           string
	Embedding         []float32
}

// RetrievalHit is a latest-ready chunk match.
type RetrievalHit struct {
	ChunkID    string  `json:"chunk_id"`
	DocumentID string  `json:"document_id"`
	VersionID  string  `json:"version_id"`
	Filename   string  `json:"filename"`
	Content    string  `json:"content"`
	Score      float32 `json:"score"`
}

// IngestJob tracks asynchronous processing of one document version.
type IngestJob struct {
	ID                string    `json:"id"`
	DocumentVersionID string    `json:"document_version_id"`
	Status            string    `json:"status"`
	Attempts          int       `json:"attempts"`
	AvailableAt       time.Time `json:"available_at"`
	LastError         string    `json:"last_error,omitempty"`
}

// QueuedUpload is the result of accepting a new document version.
type QueuedUpload struct {
	Document Document
	Version  DocumentVersion
	Job      IngestJob
	Reused   bool
}

// Conversation is a collection-scoped chat thread.
type Conversation struct {
	ID           string `json:"id"`
	UserID       string `json:"user_id"`
	CollectionID string `json:"collection_id"`
	Title        string `json:"title"`
}

// Message is one stored chat turn.
type Message struct {
	ID             string     `json:"id"`
	ConversationID string     `json:"conversation_id"`
	Role           string     `json:"role"`
	Content        string     `json:"content"`
	Citations      []Citation `json:"citations,omitempty"`
}

// Citation links an assistant message to a retrieved chunk.
type Citation struct {
	ChunkID    string  `json:"chunk_id"`
	DocumentID string  `json:"document_id,omitempty"`
	VersionID  string  `json:"version_id,omitempty"`
	Filename   string  `json:"filename,omitempty"`
	Content    string  `json:"content,omitempty"`
	Score      float32 `json:"score"`
}

// EvalRun stores one evaluation execution.
type EvalRun struct {
	ID      string            `json:"id"`
	Status  string            `json:"status"`
	Metrics map[string]float64 `json:"metrics"`
}

// ReadyVersionInput persists a successfully ingested immutable version.
type ReadyVersionInput struct {
	VersionID      string
	CollectionID   string
	Filename       string
	ChecksumSHA256 string
	ContentType    string
	StorageKey     string
	Chunks         []string
	Embeddings     [][]float32
}

// Store is the persistence boundary used by auth and authorization.
type Store interface {
	Ping(ctx context.Context) error
	CreateUser(ctx context.Context, user User) (User, error)
	GetUserByEmail(ctx context.Context, email string) (User, error)
	GetUserByID(ctx context.Context, id string) (User, error)
	ListUsers(ctx context.Context) ([]User, error)
	CreateSession(ctx context.Context, session Session) (Session, error)
	GetSessionByTokenHash(ctx context.Context, tokenHash []byte) (Session, error)
	TouchSession(ctx context.Context, id string, seenAt time.Time) error
	UpdateSessionCSRF(ctx context.Context, id string, csrfHash []byte) error
	RevokeSession(ctx context.Context, id string, revokedAt time.Time) error
	CreateCollection(ctx context.Context, collection Collection) (Collection, error)
	GetCollection(ctx context.Context, id string) (Collection, error)
	ListCollections(ctx context.Context) ([]Collection, error)
	UpdateCollection(ctx context.Context, collection Collection) (Collection, error)
	DeleteCollection(ctx context.Context, id string) error
	UpsertPermission(ctx context.Context, permission Permission) error
	GetPermission(ctx context.Context, collectionID, userID string) (Permission, error)
	ListPermissionsForUser(ctx context.Context, userID string) ([]Permission, error)
	ListPermissionsForCollection(ctx context.Context, collectionID string) ([]Permission, error)
	AppendAudit(ctx context.Context, event AuditEvent) error
	ListAudit(ctx context.Context) ([]AuditEvent, error)
	EnsureActiveIndex(ctx context.Context, index EmbeddingIndex) (EmbeddingIndex, error)
	GetActiveIndex(ctx context.Context) (EmbeddingIndex, error)
	PutReadyVersion(ctx context.Context, input ReadyVersionInput) (Document, DocumentVersion, bool, error)
	GetDocument(ctx context.Context, id string) (Document, error)
	GetDocumentByFilename(ctx context.Context, collectionID, filename string) (Document, error)
	ListDocuments(ctx context.Context, collectionID string) ([]Document, error)
	GetVersion(ctx context.Context, id string) (DocumentVersion, error)
	ListVersions(ctx context.Context, documentID string) ([]DocumentVersion, error)
	GetVersionByChecksum(ctx context.Context, collectionID, checksum string) (DocumentVersion, error)
	SetVersionStatus(ctx context.Context, versionID, status string) error
	SetCurrentReadyVersion(ctx context.Context, documentID, versionID string) error
	RetrieveLatestReady(ctx context.Context, collectionIDs []string, indexID string, query []float32, limit int) ([]RetrievalHit, error)
	QueueUpload(ctx context.Context, input ReadyVersionInput) (QueuedUpload, error)
	GetJob(ctx context.Context, id string) (IngestJob, error)
	GetJobByVersion(ctx context.Context, versionID string) (IngestJob, error)
	ClaimJob(ctx context.Context, lease time.Duration) (IngestJob, error)
	CompleteJob(ctx context.Context, jobID, versionID string, chunks []string, embeddings [][]float32) error
	FailJob(ctx context.Context, jobID, versionID, message string, retryAt time.Time, terminal bool) error
	SoftDeleteDocument(ctx context.Context, documentID string) error
	ListReadyVersions(ctx context.Context) ([]DocumentVersion, error)
	CreateBuildingIndex(ctx context.Context, index EmbeddingIndex) (EmbeddingIndex, error)
	ListIndexes(ctx context.Context) ([]EmbeddingIndex, error)
	ActivateIndex(ctx context.Context, indexID string) error
	RollbackIndex(ctx context.Context) (EmbeddingIndex, error)
	InsertIndexedChunks(ctx context.Context, versionID, indexID string, chunks []string, embeddings [][]float32) error
	CreateConversation(ctx context.Context, conversation Conversation) (Conversation, error)
	GetConversation(ctx context.Context, id string) (Conversation, error)
	ListConversations(ctx context.Context, userID, collectionID string) ([]Conversation, error)
	AppendMessage(ctx context.Context, message Message) (Message, error)
	ListMessages(ctx context.Context, conversationID string) ([]Message, error)
	SaveCitations(ctx context.Context, messageID string, citations []Citation) error
	SaveEvalRun(ctx context.Context, run EvalRun) (EvalRun, error)
	Close()
}
