package memory

import (
	"context"
	"time"

	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/google/uuid"
)

func (s *Store) QueueUpload(_ context.Context, input store.ReadyVersionInput) (store.QueuedUpload, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureDocs()
	s.ensureJobs()

	if existing, ok := s.versionsByChecksum[checksumKey(input.CollectionID, input.ChecksumSHA256)]; ok {
		doc := s.documents[existing.DocumentID]
		doc.Deleted = false
		s.documents[doc.ID] = doc
		s.documentsByName[filenameKey(doc.CollectionID, doc.Filename)] = doc
		return store.QueuedUpload{
			Document: doc,
			Version:  existing,
			Job:      s.jobByVersion(existing.ID),
			Reused:   true,
		}, nil
	}

	doc, ok := s.documentsByName[filenameKey(input.CollectionID, input.Filename)]
	if !ok {
		doc = store.Document{ID: uuid.NewString(), CollectionID: input.CollectionID, Filename: input.Filename}
	}
	doc.Deleted = false
	versionID := input.VersionID
	if versionID == "" {
		versionID = uuid.NewString()
	}
	version := store.DocumentVersion{
		ID:             versionID,
		DocumentID:     doc.ID,
		CollectionID:   input.CollectionID,
		VersionNumber:  s.nextVersion[doc.ID] + 1,
		ChecksumSHA256: input.ChecksumSHA256,
		Filename:       input.Filename,
		ContentType:    input.ContentType,
		StorageKey:     input.StorageKey,
		Status:         store.VersionQueued,
	}
	s.nextVersion[doc.ID] = version.VersionNumber
	s.documents[doc.ID] = doc
	s.documentsByName[filenameKey(input.CollectionID, input.Filename)] = doc
	s.versions[version.ID] = version
	s.versionsByChecksum[checksumKey(input.CollectionID, input.ChecksumSHA256)] = version
	s.versionsByDoc[doc.ID] = append(s.versionsByDoc[doc.ID], version)

	job := store.IngestJob{
		ID:                uuid.NewString(),
		DocumentVersionID: version.ID,
		Status:            store.JobQueued,
		AvailableAt:       time.Now().UTC(),
	}
	s.jobs[job.ID] = job
	return store.QueuedUpload{Document: doc, Version: version, Job: job}, nil
}

func (s *Store) GetJob(_ context.Context, id string) (store.IngestJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureJobs()
	job, ok := s.jobs[id]
	if !ok {
		return store.IngestJob{}, store.ErrNotFound
	}
	return job, nil
}

func (s *Store) GetJobByVersion(_ context.Context, versionID string) (store.IngestJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureJobs()
	job := s.jobByVersion(versionID)
	if job.ID == "" {
		return store.IngestJob{}, store.ErrNotFound
	}
	return job, nil
}

func (s *Store) ClaimJob(_ context.Context, _ time.Duration) (store.IngestJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureJobs()
	now := time.Now().UTC()
	for id, job := range s.jobs {
		if job.Status == store.JobQueued && !job.AvailableAt.After(now) {
			job.Status = store.JobRunning
			job.Attempts++
			s.jobs[id] = job
			if version, ok := s.versions[job.DocumentVersionID]; ok && version.Status != store.VersionReady {
				version.Status = store.VersionProcessing
				s.versions[version.ID] = version
				s.replaceVersion(version)
			}
			return job, nil
		}
	}
	return store.IngestJob{}, store.ErrNotFound
}

func (s *Store) CompleteJob(_ context.Context, jobID, versionID string, chunks []string, embeddings [][]float32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureDocs()
	s.ensureJobs()
	job, ok := s.jobs[jobID]
	if !ok {
		return store.ErrNotFound
	}
	version, ok := s.versions[versionID]
	if !ok {
		return store.ErrNotFound
	}
	version.Status = store.VersionReady
	s.versions[versionID] = version
	s.versionsByChecksum[checksumKey(version.CollectionID, version.ChecksumSHA256)] = version
	for i, item := range s.versionsByDoc[version.DocumentID] {
		if item.ID == versionID {
			s.versionsByDoc[version.DocumentID][i] = version
		}
	}
	doc := s.documents[version.DocumentID]
	doc.CurrentReadyVersionID = version.ID
	s.documents[doc.ID] = doc
	s.documentsByName[filenameKey(doc.CollectionID, doc.Filename)] = doc
	s.chunks[version.ID] = nil
	for i, content := range chunks {
		chunk := store.Chunk{
			ID:                uuid.NewString(),
			DocumentVersionID: version.ID,
			DocumentID:        version.DocumentID,
			CollectionID:      version.CollectionID,
			IndexID:           s.activeIndex.ID,
			ChunkIndex:        i,
			Content:           content,
		}
		if i < len(embeddings) {
			chunk.Embedding = append([]float32(nil), embeddings[i]...)
		}
		s.chunks[version.ID] = append(s.chunks[version.ID], chunk)
	}
	job.Status = store.JobSucceeded
	s.jobs[jobID] = job
	return nil
}

func (s *Store) FailJob(_ context.Context, jobID, versionID, message string, retryAt time.Time, terminal bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureJobs()
	job, ok := s.jobs[jobID]
	if !ok {
		return store.ErrNotFound
	}
	job.LastError = message
	job.AvailableAt = retryAt
	if terminal {
		job.Status = store.JobFailed
		if version, ok := s.versions[versionID]; ok && version.Status != store.VersionReady {
			version.Status = store.VersionFailed
			s.versions[versionID] = version
			s.replaceVersion(version)
		}
	} else {
		job.Status = store.JobQueued
	}
	s.jobs[jobID] = job
	return nil
}

func (s *Store) SoftDeleteDocument(_ context.Context, documentID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureDocs()
	doc, ok := s.documents[documentID]
	if !ok || doc.Deleted {
		return store.ErrNotFound
	}
	doc.Deleted = true
	s.documents[documentID] = doc
	return nil
}

func (s *Store) ListReadyVersions(_ context.Context) ([]store.DocumentVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureDocs()
	var out []store.DocumentVersion
	for _, version := range s.versions {
		doc := s.documents[version.DocumentID]
		if version.Status == store.VersionReady && !doc.Deleted {
			out = append(out, version)
		}
	}
	return out, nil
}

func (s *Store) CreateBuildingIndex(_ context.Context, index store.EmbeddingIndex) (store.EmbeddingIndex, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if index.ID == "" {
		index.ID = uuid.NewString()
	}
	index.Status = store.IndexBuilding
	s.indexes = append(s.indexes, index)
	return index, nil
}

func (s *Store) ListIndexes(_ context.Context) ([]store.EmbeddingIndex, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]store.EmbeddingIndex{}, s.indexes...)
	if s.activeIndex.ID != "" {
		found := false
		for _, index := range out {
			if index.ID == s.activeIndex.ID {
				found = true
			}
		}
		if !found {
			out = append(out, s.activeIndex)
		}
	}
	return out, nil
}

func (s *Store) ActivateIndex(_ context.Context, indexID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var next store.EmbeddingIndex
	for i, index := range s.indexes {
		if index.Status == store.IndexActive {
			index.Status = store.IndexRetired
			s.indexes[i] = index
		}
		if index.ID == indexID {
			index.Status = store.IndexActive
			s.indexes[i] = index
			next = index
		}
	}
	if s.activeIndex.ID != "" && s.activeIndex.ID != indexID {
		s.activeIndex.Status = store.IndexRetired
	}
	if next.ID == "" && s.activeIndex.ID == indexID {
		next = s.activeIndex
		next.Status = store.IndexActive
	}
	if next.ID == "" {
		return store.ErrNotFound
	}
	s.activeIndex = next
	return nil
}

func (s *Store) RollbackIndex(ctx context.Context) (store.EmbeddingIndex, error) {
	s.mu.Lock()
	var previous store.EmbeddingIndex
	for i := len(s.indexes) - 1; i >= 0; i-- {
		if s.indexes[i].Status == store.IndexRetired {
			previous = s.indexes[i]
			break
		}
	}
	s.mu.Unlock()
	if previous.ID == "" {
		return store.EmbeddingIndex{}, store.ErrNotFound
	}
	if err := s.ActivateIndex(ctx, previous.ID); err != nil {
		return store.EmbeddingIndex{}, err
	}
	previous.Status = store.IndexActive
	return previous, nil
}

func (s *Store) InsertIndexedChunks(_ context.Context, versionID, indexID string, chunks []string, embeddings [][]float32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureDocs()
	kept := s.chunks[versionID][:0]
	for _, chunk := range s.chunks[versionID] {
		if chunk.IndexID != indexID {
			kept = append(kept, chunk)
		}
	}
	s.chunks[versionID] = kept
	version := s.versions[versionID]
	for i, content := range chunks {
		chunk := store.Chunk{
			ID:                uuid.NewString(),
			DocumentVersionID: versionID,
			DocumentID:        version.DocumentID,
			CollectionID:      version.CollectionID,
			IndexID:           indexID,
			ChunkIndex:        i,
			Content:           content,
		}
		if i < len(embeddings) {
			chunk.Embedding = append([]float32(nil), embeddings[i]...)
		}
		s.chunks[versionID] = append(s.chunks[versionID], chunk)
	}
	return nil
}

func (s *Store) CreateConversation(_ context.Context, conversation store.Conversation) (store.Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureChat()
	if conversation.ID == "" {
		conversation.ID = uuid.NewString()
	}
	if conversation.Title == "" {
		conversation.Title = "New conversation"
	}
	s.conversations[conversation.ID] = conversation
	return conversation, nil
}

func (s *Store) GetConversation(_ context.Context, id string) (store.Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureChat()
	conversation, ok := s.conversations[id]
	if !ok {
		return store.Conversation{}, store.ErrNotFound
	}
	return conversation, nil
}

func (s *Store) ListConversations(_ context.Context, userID, collectionID string) ([]store.Conversation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureChat()
	out := make([]store.Conversation, 0)
	for _, conversation := range s.conversations {
		if conversation.UserID == userID && conversation.CollectionID == collectionID {
			out = append(out, conversation)
		}
	}
	return out, nil
}

func (s *Store) AppendMessage(_ context.Context, message store.Message) (store.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureChat()
	if message.ID == "" {
		message.ID = uuid.NewString()
	}
	s.messages[message.ConversationID] = append(s.messages[message.ConversationID], message)
	return message, nil
}

func (s *Store) ListMessages(_ context.Context, conversationID string) ([]store.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureChat()
	messages := s.messages[conversationID]
	if messages == nil {
		return []store.Message{}, nil
	}
	return append([]store.Message(nil), messages...), nil
}

func (s *Store) SaveCitations(_ context.Context, messageID string, citations []store.Citation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureChat()
	for conversationID, messages := range s.messages {
		for i, message := range messages {
			if message.ID == messageID {
				message.Citations = append([]store.Citation(nil), citations...)
				s.messages[conversationID][i] = message
			}
		}
	}
	return nil
}

func (s *Store) SaveEvalRun(_ context.Context, run store.EvalRun) (store.EvalRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if run.ID == "" {
		run.ID = uuid.NewString()
	}
	s.evalRuns = append(s.evalRuns, run)
	return run, nil
}

func (s *Store) ensureJobs() {
	if s.jobs == nil {
		s.jobs = make(map[string]store.IngestJob)
	}
}

func (s *Store) ensureChat() {
	if s.conversations == nil {
		s.conversations = make(map[string]store.Conversation)
		s.messages = make(map[string][]store.Message)
	}
}

func (s *Store) jobByVersion(versionID string) store.IngestJob {
	for _, job := range s.jobs {
		if job.DocumentVersionID == versionID {
			return job
		}
	}
	return store.IngestJob{}
}

func (s *Store) replaceVersion(version store.DocumentVersion) {
	s.versionsByChecksum[checksumKey(version.CollectionID, version.ChecksumSHA256)] = version
	for i, item := range s.versionsByDoc[version.DocumentID] {
		if item.ID == version.ID {
			s.versionsByDoc[version.DocumentID][i] = version
		}
	}
}
