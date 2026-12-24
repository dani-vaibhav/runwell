package mock

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/dani-vaibhav/runwell/internal/provider"
)

const defaultDimensions = 32

// Adapter is a deterministic in-process provider for tests and Kubernetes.
type Adapter struct {
	identity provider.Identity
}

// New constructs a mock adapter.
func New(dimensions int, preprocessVersion string) *Adapter {
	if dimensions <= 0 {
		dimensions = defaultDimensions
	}
	if preprocessVersion == "" {
		preprocessVersion = provider.PreprocessV1
	}
	return &Adapter{identity: provider.Identity{
		Provider:          provider.KindMock,
		Model:             "mock-embed",
		Dimensions:        dimensions,
		PreprocessVersion: preprocessVersion,
	}}
}

func (a *Adapter) Identity() provider.Identity { return a.identity }

func (a *Adapter) Chat(_ context.Context, req provider.ChatRequest) (provider.ChatResponse, error) {
	if len(req.Messages) == 0 {
		return provider.ChatResponse{Content: "mock: empty prompt"}, nil
	}
	last := req.Messages[len(req.Messages)-1].Content
	return provider.ChatResponse{Content: "mock: " + last}, nil
}

func (a *Adapter) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		out[i] = hashedVector(a.identity.Dimensions, a.identity.PreprocessVersion+"|"+text)
	}
	return out, nil
}

func (a *Adapter) Describe(_ context.Context, contentType string, image []byte) (string, error) {
	return fmt.Sprintf("mock image %s (%d bytes)", contentType, len(image)), nil
}

func hashedVector(dimensions int, text string) []float32 {
	sum := sha256.Sum256([]byte(strings.TrimSpace(text)))
	vec := make([]float32, dimensions)
	var norm float64
	for i := 0; i < dimensions; i++ {
		block := sha256.Sum256(append(sum[:], byte(i), byte(i>>8)))
		value := float64(int32(binary.BigEndian.Uint32(block[:4]))) / float64(math.MaxInt32)
		vec[i] = float32(value)
		norm += value * value
	}
	if norm == 0 {
		vec[0] = 1
		return vec
	}
	scale := float32(1 / math.Sqrt(norm))
	for i := range vec {
		vec[i] *= scale
	}
	return vec
}
