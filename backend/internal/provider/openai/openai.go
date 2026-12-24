package openai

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

// Config holds OpenAI adapter settings.
type Config struct {
	BaseURL           string
	APIKey            string
	ChatModel         string
	EmbeddingModel    string
	VisionModel       string
	Dimensions        int
	PreprocessVersion string
	HTTPClient        *http.Client
}

// Adapter talks to the OpenAI HTTP API.
type Adapter struct {
	cfg    Config
	client *http.Client
}

// New constructs an OpenAI adapter.
func New(cfg Config) *Adapter {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.openai.com/v1"
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.ChatModel == "" {
		cfg.ChatModel = "gpt-4o-mini"
	}
	if cfg.EmbeddingModel == "" {
		cfg.EmbeddingModel = "text-embedding-3-small"
	}
	if cfg.VisionModel == "" {
		cfg.VisionModel = cfg.ChatModel
	}
	if cfg.Dimensions <= 0 {
		cfg.Dimensions = 1536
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
		Provider:          provider.KindOpenAI,
		Model:             a.cfg.EmbeddingModel,
		Dimensions:        a.cfg.Dimensions,
		PreprocessVersion: a.cfg.PreprocessVersion,
	}
}

func (a *Adapter) Chat(ctx context.Context, req provider.ChatRequest) (provider.ChatResponse, error) {
	payload := map[string]any{
		"model":    a.cfg.ChatModel,
		"messages": openAIMessages(req.Messages),
	}
	var decoded chatResponse
	if err := a.post(ctx, "/chat/completions", payload, &decoded); err != nil {
		return provider.ChatResponse{}, err
	}
	if len(decoded.Choices) == 0 {
		return provider.ChatResponse{}, fmt.Errorf("openai returned no choices")
	}
	return provider.ChatResponse{Content: decoded.Choices[0].Message.Content}, nil
}

func (a *Adapter) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	payload := map[string]any{
		"model": a.cfg.EmbeddingModel,
		"input": texts,
	}
	var decoded struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
			Index     int       `json:"index"`
		} `json:"data"`
	}
	if err := a.post(ctx, "/embeddings", payload, &decoded); err != nil {
		return nil, err
	}
	if len(decoded.Data) != len(texts) {
		return nil, fmt.Errorf("openai returned %d embeddings for %d texts", len(decoded.Data), len(texts))
	}
	out := make([][]float32, len(texts))
	for _, item := range decoded.Data {
		if item.Index < 0 || item.Index >= len(out) {
			return nil, fmt.Errorf("openai embedding index %d is out of range", item.Index)
		}
		out[item.Index] = item.Embedding
	}
	return out, nil
}

func (a *Adapter) Describe(ctx context.Context, contentType string, image []byte) (string, error) {
	if contentType == "" {
		contentType = "image/png"
	}
	payload := map[string]any{
		"model": a.cfg.VisionModel,
		"messages": []map[string]any{{
			"role": "user",
			"content": []map[string]any{
				{"type": "text", "text": "Describe this image for an operations knowledge base."},
				{"type": "image_url", "image_url": map[string]string{
					"url": "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(image),
				}},
			},
		}},
	}
	var decoded chatResponse
	if err := a.post(ctx, "/chat/completions", payload, &decoded); err != nil {
		return "", err
	}
	if len(decoded.Choices) == 0 {
		return "", fmt.Errorf("openai returned no vision choices")
	}
	return decoded.Choices[0].Message.Content, nil
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

func (a *Adapter) post(ctx context.Context, path string, payload any, dest any) error {
	if strings.TrimSpace(a.cfg.APIKey) == "" {
		return fmt.Errorf("OPENAI_API_KEY is required")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.BaseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.cfg.APIKey)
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
		return fmt.Errorf("openai %s returned %d", path, resp.StatusCode)
	}
	return json.Unmarshal(raw, dest)
}

func openAIMessages(messages []provider.Message) []map[string]string {
	out := make([]map[string]string, 0, len(messages))
	for _, message := range messages {
		out = append(out, map[string]string{"role": message.Role, "content": message.Content})
	}
	return out
}
