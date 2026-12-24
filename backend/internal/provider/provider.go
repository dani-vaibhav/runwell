package provider

import "context"

const (
	KindMock   = "mock"
	KindOllama = "ollama"
	KindOpenAI = "openai"

	PreprocessV1 = "v1"
)

// Identity names one embedding space.
type Identity struct {
	Provider          string `json:"provider"`
	Model             string `json:"model"`
	Dimensions        int    `json:"dimensions"`
	PreprocessVersion string `json:"preprocess_version"`
}

// Equal reports whether two identities describe the same embedding space.
func (i Identity) Equal(other Identity) bool {
	return i.Provider == other.Provider &&
		i.Model == other.Model &&
		i.Dimensions == other.Dimensions &&
		i.PreprocessVersion == other.PreprocessVersion
}

// Message is a chat turn.
type Message struct {
	Role    string
	Content string
}

// ChatRequest is a provider-agnostic completion request.
type ChatRequest struct {
	Messages []Message
}

// ChatResponse is a provider-agnostic completion result.
type ChatResponse struct {
	Content string
}

// ChatProvider generates assistant text.
type ChatProvider interface {
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}

// EmbeddingProvider turns text into vectors in one embedding space.
type EmbeddingProvider interface {
	Identity() Identity
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// VisionProvider describes an image.
type VisionProvider interface {
	Describe(ctx context.Context, contentType string, image []byte) (string, error)
}

// Registry is the set of provider ports used by RAG code.
type Registry struct {
	Kind      string
	Chat      ChatProvider
	Embedding EmbeddingProvider
	Vision    VisionProvider
}
