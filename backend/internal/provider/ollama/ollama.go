package ollama

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/dani-vaibhav/runwell/internal/provider"
)

// Config holds Ollama adapter settings. The process never starts or configures Ollama.
type Config struct {
	BaseURL           string
	ChatModel         string
	EmbeddingModel    string
	VisionModel       string
	Dimensions        int
	PreprocessVersion string
	HTTPClient        *http.Client
}

// Adapter talks to a user-managed Ollama HTTP API.
type Adapter struct {
	cfg    Config
	client *http.Client
}

// New constructs an Ollama adapter.
func New(cfg Config) *Adapter {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "http://localhost:11434"
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.ChatModel == "" {
		cfg.ChatModel = "gemma3:latest"
	}
	if cfg.EmbeddingModel == "" {
		cfg.EmbeddingModel = "nomic-embed-text"
	}
	if cfg.Dimensions <= 0 {
		cfg.Dimensions = 768
	}
	if cfg.PreprocessVersion == "" {
		cfg.PreprocessVersion = provider.PreprocessV1
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	return &Adapter{cfg: cfg, client: client}
}

func (a *Adapter) Identity() provider.Identity {
	return provider.Identity{
		Provider:          provider.KindOllama,
		Model:             a.cfg.EmbeddingModel,
		Dimensions:        a.cfg.Dimensions,
		PreprocessVersion: a.cfg.PreprocessVersion,
	}
}

func (a *Adapter) Chat(ctx context.Context, req provider.ChatRequest) (provider.ChatResponse, error) {
	payload := map[string]any{
		"model":    a.cfg.ChatModel,
		"stream":   false,
		"messages": ollamaMessages(req.Messages),
	}
	var decoded struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := a.post(ctx, "/api/chat", payload, &decoded); err != nil {
		return provider.ChatResponse{}, err
	}
	return provider.ChatResponse{Content: decoded.Message.Content}, nil
}

func (a *Adapter) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	payload := map[string]any{
		"model": a.cfg.EmbeddingModel,
		"input": texts,
	}
	var decoded struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := a.post(ctx, "/api/embed", payload, &decoded); err != nil {
		return nil, err
	}
	if len(decoded.Embeddings) != len(texts) {
		return nil, fmt.Errorf("ollama returned %d embeddings for %d texts", len(decoded.Embeddings), len(texts))
	}
	return decoded.Embeddings, nil
}

func (a *Adapter) Describe(ctx context.Context, contentType string, image []byte) (string, error) {
	if strings.TrimSpace(a.cfg.VisionModel) == "" {
		return "", fmt.Errorf("OLLAMA_VISION_MODEL is not configured")
	}
	payload := map[string]any{
		"model":  a.cfg.VisionModel,
		"stream": false,
		"messages": []map[string]any{{
			"role":    "user",
			"content": "Describe this image for an operations knowledge base.",
			"images":  []string{base64.StdEncoding.EncodeToString(image)},
		}},
	}
	var decoded struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := a.post(ctx, "/api/chat", payload, &decoded); err != nil {
		return "", err
	}
	_ = contentType
	return decoded.Message.Content, nil
}

func (a *Adapter) post(ctx context.Context, path string, payload any, dest any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("ollama %s returned %d", path, resp.StatusCode)
	}
	return json.Unmarshal(raw, dest)
}

func ollamaMessages(messages []provider.Message) []map[string]string {
	out := make([]map[string]string, 0, len(messages))
	for _, message := range messages {
		out = append(out, map[string]string{"role": message.Role, "content": message.Content})
	}
	return out
}
