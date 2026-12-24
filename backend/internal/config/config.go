package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	ProviderMock   = "mock"
	ProviderOllama = "ollama"
	ProviderOpenAI = "openai"
)

// Config holds process-level settings for the API server.
type Config struct {
	AppEnv                 string
	HTTPAddr               string
	PublicOrigin           string
	AIProvider             string
	LogLevel               string
	DatabaseURL            string
	SessionSecret          string
	CookieSecure           bool
	SessionIdleTimeout     time.Duration
	SessionAbsoluteTimeout time.Duration
	AuthBootstrap          bool
	AuthBootstrapPassword  string
	FileStorageDir         string
	OllamaBaseURL          string
	OllamaChatModel        string
	OllamaEmbeddingModel   string
	OllamaVisionModel      string
	OpenAIBaseURL          string
	OpenAIAPIKey           string
	OpenAIChatModel        string
	OpenAIEmbeddingModel   string
	OpenAIVisionModel      string
	EmbeddingDimensions    int
	PreprocessVersion      string
	ReadTimeout            time.Duration
	WriteTimeout           time.Duration
	IdleTimeout            time.Duration
	ShutdownTimeout        time.Duration
	UploadRateLimit        int
	ChatRateLimit          int
	RateLimitWindow        time.Duration
}

// Load reads configuration from the environment and applies safe defaults.
func Load() (Config, error) {
	provider := strings.ToLower(getenv("AI_PROVIDER", ProviderMock))
	cfg := Config{
		AppEnv:                 getenv("APP_ENV", "development"),
		HTTPAddr:               getenv("HTTP_ADDR", ":8080"),
		PublicOrigin:           getenv("PUBLIC_ORIGIN", "http://runwell.localhost"),
		AIProvider:             provider,
		LogLevel:               strings.ToLower(getenv("LOG_LEVEL", "info")),
		DatabaseURL:            getenv("DATABASE_URL", ""),
		SessionSecret:          getenv("SESSION_SECRET", ""),
		CookieSecure:           getenvBool("COOKIE_SECURE", false),
		SessionIdleTimeout:     getenvDuration("SESSION_IDLE_TIMEOUT", 30*time.Minute),
		SessionAbsoluteTimeout: getenvDuration("SESSION_ABSOLUTE_TIMEOUT", 12*time.Hour),
		AuthBootstrap:          getenvBool("AUTH_BOOTSTRAP", false),
		AuthBootstrapPassword:  getenv("AUTH_BOOTSTRAP_PASSWORD", ""),
		FileStorageDir:         getenv("FILE_STORAGE_DIR", "./var/uploads"),
		OllamaBaseURL:          getenv("OLLAMA_BASE_URL", "http://localhost:11434"),
		OllamaChatModel:        getenv("OLLAMA_CHAT_MODEL", "gemma3:latest"),
		OllamaEmbeddingModel:   getenv("OLLAMA_EMBEDDING_MODEL", "nomic-embed-text"),
		OllamaVisionModel:      getenv("OLLAMA_VISION_MODEL", ""),
		OpenAIBaseURL:          getenv("OPENAI_BASE_URL", "https://api.openai.com/v1"),
		OpenAIAPIKey:           getenv("OPENAI_API_KEY", ""),
		OpenAIChatModel:        getenv("OPENAI_CHAT_MODEL", "gpt-4o-mini"),
		OpenAIEmbeddingModel:   getenv("OPENAI_EMBEDDING_MODEL", "text-embedding-3-small"),
		OpenAIVisionModel:      getenv("OPENAI_VISION_MODEL", ""),
		EmbeddingDimensions:    getenvInt("EMBEDDING_DIMENSIONS", defaultDimensions(provider)),
		PreprocessVersion:      getenv("PREPROCESS_VERSION", "v1"),
		ReadTimeout:            15 * time.Second,
		WriteTimeout:           120 * time.Second,
		IdleTimeout:            60 * time.Second,
		ShutdownTimeout:        10 * time.Second,
		UploadRateLimit:        getenvInt("UPLOAD_RATE_LIMIT", 30),
		ChatRateLimit:          getenvInt("CHAT_RATE_LIMIT", 60),
		RateLimitWindow:        getenvDuration("RATE_LIMIT_WINDOW", time.Minute),
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate rejects unknown providers and missing required secrets.
func (c Config) Validate() error {
	if strings.TrimSpace(c.HTTPAddr) == "" {
		return fmt.Errorf("HTTP_ADDR must not be empty")
	}
	switch c.AIProvider {
	case ProviderMock, ProviderOllama, ProviderOpenAI:
	default:
		return fmt.Errorf("AI_PROVIDER must be mock, ollama, or openai")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("LOG_LEVEL must be debug, info, warn, or error")
	}
	if strings.TrimSpace(c.PublicOrigin) == "" {
		return fmt.Errorf("PUBLIC_ORIGIN must not be empty")
	}
	if strings.TrimSpace(c.DatabaseURL) == "" {
		return fmt.Errorf("DATABASE_URL must not be empty")
	}
	if len(strings.TrimSpace(c.SessionSecret)) < 16 {
		return fmt.Errorf("SESSION_SECRET must be at least 16 characters")
	}
	if c.AuthBootstrap && strings.TrimSpace(c.AuthBootstrapPassword) == "" {
		return fmt.Errorf("AUTH_BOOTSTRAP_PASSWORD is required when AUTH_BOOTSTRAP is true")
	}
	if c.AppEnv == "production" && !c.CookieSecure {
		return fmt.Errorf("COOKIE_SECURE must be true in production")
	}
	if c.AppEnv == "production" && c.AIProvider != ProviderOpenAI {
		return fmt.Errorf("AI_PROVIDER must be openai in production")
	}
	if c.AIProvider == ProviderOpenAI && strings.TrimSpace(c.OpenAIAPIKey) == "" {
		return fmt.Errorf("OPENAI_API_KEY is required when AI_PROVIDER=openai")
	}
	if c.AIProvider == ProviderOllama && strings.TrimSpace(c.OllamaBaseURL) == "" {
		return fmt.Errorf("OLLAMA_BASE_URL is required when AI_PROVIDER=ollama")
	}
	if c.EmbeddingDimensions <= 0 {
		return fmt.Errorf("EMBEDDING_DIMENSIONS must be positive")
	}
	if c.UploadRateLimit <= 0 {
		return fmt.Errorf("UPLOAD_RATE_LIMIT must be positive")
	}
	if c.ChatRateLimit <= 0 {
		return fmt.Errorf("CHAT_RATE_LIMIT must be positive")
	}
	if c.RateLimitWindow <= 0 {
		return fmt.Errorf("RATE_LIMIT_WINDOW must be positive")
	}
	return nil
}

func defaultDimensions(provider string) int {
	switch provider {
	case ProviderOllama:
		return 768
	case ProviderOpenAI:
		return 1536
	default:
		return 32
	}
}

func getenv(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func getenvBool(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func getenvDuration(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func getenvInt(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}
