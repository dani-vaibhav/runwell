package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FS stores immutable version bytes on disk.
type FS struct {
	root string
}

// NewFS creates the storage root if needed.
func NewFS(root string) (*FS, error) {
	if strings.TrimSpace(root) == "" {
		return nil, fmt.Errorf("storage root is required")
	}
	if err := os.MkdirAll(root, 0o750); err != nil {
		return nil, err
	}
	return &FS{root: root}, nil
}

// Key builds a collection-scoped storage key from IDs.
func Key(collectionID, versionID string) string {
	return filepath.ToSlash(filepath.Join("collections", collectionID, "versions", versionID))
}

// Put writes bytes for a storage key.
func (s *FS) Put(key string, data []byte) error {
	path, err := s.resolve(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o640)
}

// Get reads bytes for a storage key.
func (s *FS) Get(key string) ([]byte, error) {
	path, err := s.resolve(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// Delete removes bytes for a storage key when present.
func (s *FS) Delete(key string) error {
	path, err := s.resolve(key)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *FS) resolve(key string) (string, error) {
	clean := filepath.Clean("/" + key)
	clean = strings.TrimPrefix(clean, "/")
	if clean == "." || strings.Contains(clean, "..") {
		return "", fmt.Errorf("invalid storage key")
	}
	return filepath.Join(s.root, clean), nil
}
