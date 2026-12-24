package rag

import (
	"strings"
	"unicode/utf8"
)

const defaultChunkSize = 500

// ChunkText splits text into retrieval chunks.
func ChunkText(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if utf8.RuneCountInString(text) <= defaultChunkSize {
		return []string{text}
	}
	runes := []rune(text)
	var chunks []string
	for start := 0; start < len(runes); start += defaultChunkSize {
		end := start + defaultChunkSize
		if end > len(runes) {
			end = len(runes)
		}
		chunks = append(chunks, strings.TrimSpace(string(runes[start:end])))
	}
	return chunks
}
