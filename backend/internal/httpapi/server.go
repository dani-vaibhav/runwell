package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/dani-vaibhav/runwell/internal/auth"
	"github.com/dani-vaibhav/runwell/internal/buildinfo"
	"github.com/dani-vaibhav/runwell/internal/config"
	"github.com/dani-vaibhav/runwell/internal/provider"
	"github.com/dani-vaibhav/runwell/internal/providerfactory"
	"github.com/dani-vaibhav/runwell/internal/rag"
	"github.com/dani-vaibhav/runwell/internal/storage"
	"github.com/dani-vaibhav/runwell/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

const (
	sessionCookieName = "runwell_session"
	csrfCookieName    = "runwell_csrf"
)

type contextKey int

const (
	ctxUserKey contextKey = iota
	ctxSessionKey
)

// Server is the Runwell HTTP API.
type Server struct {
	cfg           config.Config
	logger        *slog.Logger
	store         store.Store
	files         *storage.FS
	providers     provider.Registry
	retriever     *rag.Service
	chat          *rag.ChatService
	limiter       *auth.LoginLimiter
	uploadLimiter *auth.RequestLimiter
	chatLimiter   *auth.RequestLimiter
	metrics       metrics
	version       string
	http          *http.Server
}

// New constructs an API server with routing, logging, and timeouts.
func New(cfg config.Config, logger *slog.Logger, db store.Store) *Server {
	if cfg.AIProvider == "" {
		cfg.AIProvider = config.ProviderMock
	}
	if cfg.EmbeddingDimensions <= 0 {
		cfg.EmbeddingDimensions = 32
	}
	if cfg.PreprocessVersion == "" {
		cfg.PreprocessVersion = "v1"
	}
	providers, err := providerfactory.NewRegistry(cfg)
	if err != nil {
		providers, _ = providerfactory.NewRegistry(config.Config{AIProvider: config.ProviderMock, EmbeddingDimensions: 32, PreprocessVersion: "v1"})
	}
	identity := providers.Embedding.Identity()
	_, _ = db.EnsureActiveIndex(context.Background(), store.EmbeddingIndex{
		Provider:          identity.Provider,
		Model:             identity.Model,
		Dimensions:        identity.Dimensions,
		PreprocessVersion: identity.PreprocessVersion,
	})
	files, _ := storage.NewFS(cfg.FileStorageDir)
	if files == nil {
		dir, _ := os.MkdirTemp("", "runwell-uploads-")
		files, _ = storage.NewFS(dir)
	}
	retriever := rag.New(db, providers.Embedding)
	return NewWithDeps(cfg, logger, db, files, providers, retriever, rag.NewChat(db, retriever, providers.Chat))
}

// NewWithDeps constructs an API server with storage and retrieval dependencies.
func NewWithDeps(cfg config.Config, logger *slog.Logger, db store.Store, files *storage.FS, providers provider.Registry, retriever *rag.Service, chat *rag.ChatService) *Server {
	if logger == nil {
		logger = slog.Default()
	}

	if cfg.UploadRateLimit <= 0 {
		cfg.UploadRateLimit = 30
	}
	if cfg.ChatRateLimit <= 0 {
		cfg.ChatRateLimit = 60
	}
	if cfg.RateLimitWindow <= 0 {
		cfg.RateLimitWindow = time.Minute
	}

	s := &Server{
		cfg:           cfg,
		logger:        logger,
		store:         db,
		files:         files,
		providers:     providers,
		retriever:     retriever,
		chat:          chat,
		limiter:       auth.NewLoginLimiter(5, 15*time.Minute),
		uploadLimiter: auth.NewRequestLimiter(cfg.UploadRateLimit, cfg.RateLimitWindow),
		chatLimiter:   auth.NewRequestLimiter(cfg.ChatRateLimit, cfg.RateLimitWindow),
		version:       buildinfo.Version,
	}
	s.http = &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}
	return s
}

// Handler exposes the router for tests.
func (s *Server) Handler() http.Handler {
	return s.http.Handler
}

func (s *Server) routes() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(propagateRequestID)
	r.Use(middleware.RealIP)
	r.Use(s.securityHeaders)
	r.Use(s.logRequests)
	r.Use(middleware.Recoverer)
	r.Use(middleware.RequestSize(11 << 20))

	r.Get("/healthz", s.handleLive)
	r.Get("/readyz", s.handleReady)
	r.Get("/metrics", s.handleMetrics)

	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/healthz", s.handleLive)
		r.Get("/readyz", s.handleReady)

		r.Group(func(r chi.Router) {
			r.Use(s.requireOriginOnWrite)
			r.Post("/auth/login", s.handleLogin)

			r.Group(func(r chi.Router) {
				r.Use(s.requireAuth)
				r.Get("/auth/me", s.handleMe)
				r.Get("/auth/csrf", s.handleCSRF)

				r.Group(func(r chi.Router) {
					r.Use(s.requireCSRF)
					r.Post("/auth/logout", s.handleLogout)
					r.Get("/collections", s.handleListCollections)
					r.Get("/collections/{collectionID}", s.handleGetCollection)
					r.Post("/collections", s.handleCreateCollection)
					r.Patch("/collections/{collectionID}", s.handleUpdateCollection)
					r.Delete("/collections/{collectionID}", s.handleDeleteCollection)
					r.Get("/collections/{collectionID}/documents", s.handleListDocuments)
					r.With(s.limitUploads).Post("/collections/{collectionID}/documents", s.handleUploadDocument)
					r.Delete("/collections/{collectionID}/documents/{documentID}", s.handleDeleteDocument)
					r.Post("/collections/{collectionID}/retrieve", s.handleRetrieve)
					r.With(s.limitChat).Post("/collections/{collectionID}/chat", s.handleChat)
					r.Get("/collections/{collectionID}/conversations", s.handleListConversations)
					r.Get("/conversations/{conversationID}/messages", s.handleListMessages)
					r.Get("/documents/{documentID}", s.handleGetDocument)
					r.Get("/documents/{documentID}/versions/{versionID}", s.handleGetVersion)
					r.Get("/documents/{documentID}/versions/{versionID}/content", s.handleDownloadDocument)
					r.Get("/ingest-jobs/{jobID}", s.handleGetJob)

					r.Group(func(r chi.Router) {
						r.Use(s.requireAdmin)
						r.Get("/admin/users", s.handleListUsers)
						r.Post("/admin/users", s.handleCreateUser)
						r.Get("/admin/collections/{collectionID}/permissions", s.handleListPermissions)
						r.Put("/admin/collections/{collectionID}/permissions/{userID}", s.handleUpsertPermission)
						r.Get("/admin/audit", s.handleListAudit)
						r.Get("/admin/indexes", s.handleListIndexes)
						r.Post("/admin/indexes/reindex", s.handleReindex)
						r.Post("/admin/indexes/rollback", s.handleRollbackIndex)
						r.Post("/admin/eval", s.handleEval)
					})
				})
			})
		})

		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			WriteError(w, http.StatusNotFound, "not_found", "route not found")
		})
	})

	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusNotFound, "not_found", "route not found")
	})
	return r
}

func propagateRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := middleware.GetReqID(r.Context()); id != "" {
			w.Header().Set("X-Request-ID", id)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		if r.URL.Path != "/metrics" {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) limitUploads(next http.Handler) http.Handler {
	return s.limitRequests(s.uploadLimiter, next)
}

func (s *Server) limitChat(next http.Handler) http.Handler {
	return s.limitRequests(s.chatLimiter, next)
}

func (s *Server) limitRequests(limiter *auth.RequestLimiter, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := currentUser(r).ID + "|" + clientIP(r)
		if !limiter.Allow(key, time.Now().UTC()) {
			s.metrics.limited.Add(1)
			WriteError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		s.metrics.requests.Add(1)
		if ww.Status() >= 500 {
			s.metrics.errors.Add(1)
		}
		s.logger.Info("request",
			"request_id", middleware.GetReqID(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"status", ww.Status(),
			"bytes", ww.BytesWritten(),
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

func currentUser(r *http.Request) store.User {
	user, _ := r.Context().Value(ctxUserKey).(store.User)
	return user
}

func currentSession(r *http.Request) store.Session {
	session, _ := r.Context().Value(ctxSessionKey).(store.Session)
	return session
}

// ListenAndServe starts the HTTP server.
func (s *Server) ListenAndServe() error {
	err := s.http.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Shutdown stops accepting new requests and waits for in-flight work.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.http.Shutdown(ctx)
}
