package ingest

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/dani-vaibhav/runwell/internal/provider"
)

const MaxUploadBytes = 10 << 20

var allowedExt = map[string]string{
	".txt":      "text/plain",
	".md":       "text/markdown",
	".markdown": "text/markdown",
	".csv":      "text/csv",
	".log":      "text/plain",
	".json":     "application/json",
	".png":      "image/png",
	".jpg":      "image/jpeg",
	".jpeg":     "image/jpeg",
}

// ValidateUpload checks size, extension, and sniffed MIME type.
func ValidateUpload(filename string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("file is empty")
	}
	if len(data) > MaxUploadBytes {
		return "", fmt.Errorf("file exceeds 10 MiB")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	want, ok := allowedExt[ext]
	if !ok {
		return "", fmt.Errorf("file type is not allowed")
	}
	sniffed := http.DetectContentType(data)
	if strings.HasPrefix(want, "image/") {
		if !strings.HasPrefix(sniffed, "image/") {
			return "", fmt.Errorf("image content does not match the filename")
		}
		return want, nil
	}
	if strings.HasPrefix(sniffed, "image/") || sniffed == "application/pdf" {
		return "", fmt.Errorf("file content does not match the filename")
	}
	if !utf8.Valid(data) && !bytes.Equal(bytes.ToValidUTF8(data, nil), data) {
		return "", fmt.Errorf("text file is not valid UTF-8")
	}
	return want, nil
}

// ExtractText turns an uploaded file into indexable text.
func ExtractText(ctx context.Context, filename, contentType string, data []byte, vision provider.VisionProvider) (string, error) {
	if strings.HasPrefix(contentType, "image/") {
		if vision == nil {
			return "", fmt.Errorf("vision provider is unavailable")
		}
		return vision.Describe(ctx, contentType, data)
	}
	_ = filename
	return string(data), nil
}
