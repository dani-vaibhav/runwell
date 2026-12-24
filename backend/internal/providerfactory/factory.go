package providerfactory

import (
	"fmt"
	"strings"

	"github.com/dani-vaibhav/runwell/internal/config"
	"github.com/dani-vaibhav/runwell/internal/provider"
	"github.com/dani-vaibhav/runwell/internal/provider/mock"
	"github.com/dani-vaibhav/runwell/internal/provider/ollama"
	"github.com/dani-vaibhav/runwell/internal/provider/openai"
)

// NewRegistry builds chat, embedding, and vision adapters from process config.
func NewRegistry(cfg config.Config) (provider.Registry, error) {
	switch strings.ToLower(cfg.AIProvider) {
	case config.ProviderMock, "":
		adapter := mock.New(cfg.EmbeddingDimensions, cfg.PreprocessVersion)
		return provider.Registry{Kind: provider.KindMock, Chat: adapter, Embedding: adapter, Vision: adapter}, nil
	case config.ProviderOllama:
		adapter := ollama.New(ollama.Config{
			BaseURL:           cfg.OllamaBaseURL,
			ChatModel:         cfg.OllamaChatModel,
			EmbeddingModel:    cfg.OllamaEmbeddingModel,
			VisionModel:       cfg.OllamaVisionModel,
			Dimensions:        cfg.EmbeddingDimensions,
			PreprocessVersion: cfg.PreprocessVersion,
		})
		return provider.Registry{Kind: provider.KindOllama, Chat: adapter, Embedding: adapter, Vision: adapter}, nil
	case config.ProviderOpenAI:
		adapter := openai.New(openai.Config{
			BaseURL:           cfg.OpenAIBaseURL,
			APIKey:            cfg.OpenAIAPIKey,
			ChatModel:         cfg.OpenAIChatModel,
			EmbeddingModel:    cfg.OpenAIEmbeddingModel,
			VisionModel:       cfg.OpenAIVisionModel,
			Dimensions:        cfg.EmbeddingDimensions,
			PreprocessVersion: cfg.PreprocessVersion,
		})
		return provider.Registry{Kind: provider.KindOpenAI, Chat: adapter, Embedding: adapter, Vision: adapter}, nil
	default:
		return provider.Registry{}, fmt.Errorf("unsupported AI provider %q", cfg.AIProvider)
	}
}
