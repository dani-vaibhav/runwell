package config

import "testing"

func setRequired(t *testing.T) {
	t.Helper()
	t.Setenv("DATABASE_URL", "postgres://runwell:runwell@localhost:5432/runwell?sslmode=disable")
	t.Setenv("SESSION_SECRET", "replace-with-local-secret")
	t.Setenv("AUTH_BOOTSTRAP", "false")
	t.Setenv("COOKIE_SECURE", "false")
	t.Setenv("APP_ENV", "development")
}

func TestLoadDefaults(t *testing.T) {
	setRequired(t)
	t.Setenv("HTTP_ADDR", "")
	t.Setenv("PUBLIC_ORIGIN", "")
	t.Setenv("AI_PROVIDER", "")
	t.Setenv("LOG_LEVEL", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Fatalf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.AIProvider != ProviderMock {
		t.Fatalf("AIProvider = %q", cfg.AIProvider)
	}
	if cfg.PublicOrigin != "http://runwell.localhost" {
		t.Fatalf("PublicOrigin = %q", cfg.PublicOrigin)
	}
	if cfg.CookieSecure {
		t.Fatal("local cookies must omit Secure by default")
	}
	if cfg.UploadRateLimit != 30 || cfg.ChatRateLimit != 60 {
		t.Fatalf("rate limits = %d/%d", cfg.UploadRateLimit, cfg.ChatRateLimit)
	}
}

func TestLoadRejectsUnknownProvider(t *testing.T) {
	setRequired(t)
	t.Setenv("AI_PROVIDER", "anthropic")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid AI_PROVIDER to fail")
	}
}

func TestLoadAcceptsOllamaProvider(t *testing.T) {
	setRequired(t)
	t.Setenv("AI_PROVIDER", "ollama")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.AIProvider != ProviderOllama {
		t.Fatalf("AIProvider = %q", cfg.AIProvider)
	}
	if cfg.OllamaBaseURL != "http://localhost:11434" {
		t.Fatalf("OllamaBaseURL = %q", cfg.OllamaBaseURL)
	}
	if cfg.EmbeddingDimensions != 768 {
		t.Fatalf("EmbeddingDimensions = %d", cfg.EmbeddingDimensions)
	}
}

func TestLoadRequiresOpenAIKey(t *testing.T) {
	setRequired(t)
	t.Setenv("AI_PROVIDER", "openai")
	t.Setenv("OPENAI_API_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("expected openai without API key to fail")
	}
}

func TestLoadRequiresSessionSecret(t *testing.T) {
	setRequired(t)
	t.Setenv("SESSION_SECRET", "short")
	if _, err := Load(); err == nil {
		t.Fatal("expected short SESSION_SECRET to fail")
	}
}

func TestProductionRequiresSecureCookies(t *testing.T) {
	setRequired(t)
	t.Setenv("APP_ENV", "production")
	t.Setenv("COOKIE_SECURE", "false")
	if _, err := Load(); err == nil {
		t.Fatal("expected production without Secure cookies to fail")
	}
}
