package provider_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dani-vaibhav/runwell/internal/config"
	"github.com/dani-vaibhav/runwell/internal/provider"
	"github.com/dani-vaibhav/runwell/internal/provider/mock"
	"github.com/dani-vaibhav/runwell/internal/provider/ollama"
	"github.com/dani-vaibhav/runwell/internal/provider/openai"
	"github.com/dani-vaibhav/runwell/internal/providerfactory"
)

func TestMockEmbeddingIdentityAndDeterminism(t *testing.T) {
	adapter := mock.New(8, provider.PreprocessV1)
	first, err := adapter.Embed(context.Background(), []string{"restart checkout"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	second, err := adapter.Embed(context.Background(), []string{"restart checkout"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if adapter.Identity().Dimensions != 8 || len(first[0]) != 8 {
		t.Fatalf("dimensions = %d len=%d", adapter.Identity().Dimensions, len(first[0]))
	}
	for i := range first[0] {
		if first[0][i] != second[0][i] {
			t.Fatal("mock embeddings must be deterministic")
		}
	}
	other := mock.New(16, provider.PreprocessV1)
	if adapter.Identity().Equal(other.Identity()) {
		t.Fatal("different dimensions must be different spaces")
	}
}

func TestFactoryDefaults(t *testing.T) {
	mockRegistry, err := providerfactory.NewRegistry(config.Config{AIProvider: config.ProviderMock, EmbeddingDimensions: 32, PreprocessVersion: "v1"})
	if err != nil {
		t.Fatalf("mock registry: %v", err)
	}
	if mockRegistry.Kind != provider.KindMock {
		t.Fatalf("kind = %q", mockRegistry.Kind)
	}

	ollamaRegistry, err := providerfactory.NewRegistry(config.Config{AIProvider: config.ProviderOllama})
	if err != nil {
		t.Fatalf("ollama registry: %v", err)
	}
	if ollamaRegistry.Embedding.Identity().Provider != provider.KindOllama {
		t.Fatal("expected ollama embedding identity")
	}

	openaiRegistry, err := providerfactory.NewRegistry(config.Config{AIProvider: config.ProviderOpenAI, OpenAIAPIKey: "test"})
	if err != nil {
		t.Fatalf("openai registry: %v", err)
	}
	if openaiRegistry.Kind != provider.KindOpenAI {
		t.Fatalf("kind = %q", openaiRegistry.Kind)
	}
}

func TestOllamaAdapterUsesConfiguredBaseURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/embed":
			_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": [][]float32{{0.1, 0.2}}})
		case "/api/chat":
			_ = json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": "ok"}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := ollama.New(ollama.Config{BaseURL: server.URL, Dimensions: 2, HTTPClient: server.Client()})
	vectors, err := adapter.Embed(context.Background(), []string{"hello"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if len(vectors) != 1 || len(vectors[0]) != 2 {
		t.Fatalf("vectors = %#v", vectors)
	}
	chat, err := adapter.Chat(context.Background(), provider.ChatRequest{Messages: []provider.Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if chat.Content != "ok" {
		t.Fatalf("chat = %q", chat.Content)
	}
}

func TestOpenAIAdapterUsesConfiguredBaseURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("authorization = %q", got)
		}
		body, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/embeddings":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"index": 0, "embedding": []float32{0.3, 0.4}}},
			})
		case "/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]string{"content": "described"}}},
			})
		default:
			t.Errorf("unexpected path %s body %s", r.URL.Path, body)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	adapter := openai.New(openai.Config{
		BaseURL:    server.URL,
		APIKey:     "test-key",
		Dimensions: 2,
		HTTPClient: server.Client(),
	})
	vectors, err := adapter.Embed(context.Background(), []string{"hello"})
	if err != nil {
		t.Fatalf("embed: %v", err)
	}
	if len(vectors[0]) != 2 {
		t.Fatalf("vector = %#v", vectors[0])
	}
	desc, err := adapter.Describe(context.Background(), "image/png", []byte("png"))
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	if desc != "described" {
		t.Fatalf("describe = %q", desc)
	}
}
