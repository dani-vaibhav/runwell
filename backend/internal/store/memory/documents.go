package memory

import (
	"context"
	"math"
	"sort"

	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/google/uuid"
)

func (s *Store) EnsureActiveIndex(_ context.Context, index store.EmbeddingIndex) (store.EmbeddingIndex, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureDocs()
	if s.activeIndex.ID != "" {
		return s.activeIndex, nil
	}
	if index.ID == "" {
		index.ID = uuid.NewString()
	}
	index.Status = store.IndexActive
	if index.PhysicalTable == "" {
		index.PhysicalTable = "memory"
	}
	s.activeIndex = index
	s.indexes = append(s.indexes, index)
	return index, nil
}

func (s *Store) GetActiveIndex(_ context.Context) (store.EmbeddingIndex, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeIndex.ID == "" {
		return store.EmbeddingIndex{}, store.ErrNotFound
	}
	return s.activeIndex, nil
}

func (s *Store) PutReadyVersion(_ context.Context, input store.ReadyVersionInput) (store.Document, store.DocumentVersion, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureDocs()

	if existing, ok := s.versionsByChecksum[checksumKey(input.CollectionID, input.ChecksumSHA256)]; ok {
		doc := s.documents[existing.DocumentID]
		doc.Deleted = false
		s.documents[doc.ID] = doc
		s.documentsByName[filenameKey(doc.CollectionID, doc.Filename)] = doc
		return doc, existing, true, nil
	}

	doc, ok := s.documentsByName[filenameKey(input.CollectionID, input.Filename)]
	if !ok {
		doc = store.Document{
			ID:           uuid.NewString(),
			CollectionID: input.CollectionID,
			Filename:     input.Filename,
		}
	}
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
		Status:         store.VersionReady,
	}
	s.nextVersion[doc.ID] = version.VersionNumber
	doc.CurrentReadyVersionID = version.ID
	s.documents[doc.ID] = doc
	s.documentsByName[filenameKey(input.CollectionID, input.Filename)] = doc
	s.versions[version.ID] = version
	s.versionsByChecksum[checksumKey(input.CollectionID, input.ChecksumSHA256)] = version
	s.versionsByDoc[doc.ID] = append(s.versionsByDoc[doc.ID], version)

	for i, content := range input.Chunks {
		chunk := store.Chunk{
			ID:                uuid.NewString(),
			DocumentVersionID: version.ID,
			DocumentID:        doc.ID,
			CollectionID:      input.CollectionID,
			IndexID:           s.activeIndex.ID,
			ChunkIndex:        i,
			Content:           content,
		}
		if i < len(input.Embeddings) {
			chunk.Embedding = append([]float32(nil), input.Embeddings[i]...)
		}
		s.chunks[version.ID] = append(s.chunks[version.ID], chunk)
	}
	return doc, version, false, nil
}

func (s *Store) GetDocument(_ context.Context, id string) (store.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.documents[id]
	if !ok || doc.Deleted {
		return store.Document{}, store.ErrNotFound
	}
	return doc, nil
}

func (s *Store) GetDocumentByFilename(_ context.Context, collectionID, filename string) (store.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.documentsByName[filenameKey(collectionID, filename)]
	if !ok || doc.Deleted {
		return store.Document{}, store.ErrNotFound
	}
	return doc, nil
}

func (s *Store) ListDocuments(_ context.Context, collectionID string) ([]store.Document, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []store.Document
	for _, doc := range s.documents {
		if doc.CollectionID == collectionID && !doc.Deleted {
			out = append(out, doc)
		}
	}
	return out, nil
}

func (s *Store) GetVersion(_ context.Context, id string) (store.DocumentVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	version, ok := s.versions[id]
	if !ok {
		return store.DocumentVersion{}, store.ErrNotFound
	}
	return version, nil
}

func (s *Store) ListVersions(_ context.Context, documentID string) ([]store.DocumentVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]store.DocumentVersion(nil), s.versionsByDoc[documentID]...)
	return out, nil
}

func (s *Store) GetVersionByChecksum(_ context.Context, collectionID, checksum string) (store.DocumentVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	version, ok := s.versionsByChecksum[checksumKey(collectionID, checksum)]
	if !ok {
		return store.DocumentVersion{}, store.ErrNotFound
	}
	return version, nil
}

func (s *Store) SetVersionStatus(_ context.Context, versionID, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	version, ok := s.versions[versionID]
	if !ok {
		return store.ErrNotFound
	}
	version.Status = status
	s.versions[versionID] = version
	s.versionsByChecksum[checksumKey(version.CollectionID, version.ChecksumSHA256)] = version
	for i, item := range s.versionsByDoc[version.DocumentID] {
		if item.ID == versionID {
			s.versionsByDoc[version.DocumentID][i] = version
		}
	}
	return nil
}

func (s *Store) SetCurrentReadyVersion(_ context.Context, documentID, versionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.documents[documentID]
	if !ok {
		return store.ErrNotFound
	}
	doc.CurrentReadyVersionID = versionID
	s.documents[documentID] = doc
	s.documentsByName[filenameKey(doc.CollectionID, doc.Filename)] = doc
	return nil
}

func (s *Store) RetrieveLatestReady(_ context.Context, collectionIDs []string, indexID string, query []float32, limit int) ([]store.RetrievalHit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	allowed := map[string]struct{}{}
	for _, id := range collectionIDs {
		allowed[id] = struct{}{}
	}
	var hits []store.RetrievalHit
	for _, doc := range s.documents {
		if doc.Deleted || doc.CurrentReadyVersionID == "" {
			continue
		}
		if _, ok := allowed[doc.CollectionID]; !ok {
			continue
		}
		version := s.versions[doc.CurrentReadyVersionID]
		if version.Status != store.VersionReady {
			continue
		}
		for _, chunk := range s.chunks[version.ID] {
			if chunk.IndexID != indexID {
				continue
			}
			if chunk.CollectionID != "" {
				if _, ok := allowed[chunk.CollectionID]; !ok {
					continue
				}
			}
			hits = append(hits, store.RetrievalHit{
				ChunkID:    chunk.ID,
				DocumentID: doc.ID,
				VersionID:  version.ID,
				Filename:   doc.Filename,
				Content:    chunk.Content,
				Score:      cosine(query, chunk.Embedding),
			})
		}
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

func (s *Store) ensureDocs() {
	if s.documents != nil {
		return
	}
	s.documents = make(map[string]store.Document)
	s.documentsByName = make(map[string]store.Document)
	s.versions = make(map[string]store.DocumentVersion)
	s.versionsByChecksum = make(map[string]store.DocumentVersion)
	s.versionsByDoc = make(map[string][]store.DocumentVersion)
	s.nextVersion = make(map[string]int)
	s.chunks = make(map[string][]store.Chunk)
}

func filenameKey(collectionID, filename string) string { return collectionID + ":" + filename }

func checksumKey(collectionID, checksum string) string { return collectionID + ":" + checksum }

func cosine(a, b []float32) float32 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return float32(dot / (math.Sqrt(na) * math.Sqrt(nb)))
}
