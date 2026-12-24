package httpapi

import "net/http"

type healthResponse struct {
	Status   string `json:"status"`
	Service  string `json:"service"`
	Version  string `json:"version"`
	Provider string `json:"provider,omitempty"`
}

func (s *Server) handleLive(w http.ResponseWriter, _ *http.Request) {
	WriteJSON(w, http.StatusOK, healthResponse{
		Status:  "ok",
		Service: "runwell-api",
		Version: s.version,
	})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		WriteError(w, http.StatusServiceUnavailable, "not_ready", "database is unavailable")
		return
	}
	if err := s.store.Ping(r.Context()); err != nil {
		WriteError(w, http.StatusServiceUnavailable, "not_ready", "database is unavailable")
		return
	}
	WriteJSON(w, http.StatusOK, healthResponse{
		Status:   "ready",
		Service:  "runwell-api",
		Version:  s.version,
		Provider: s.cfg.AIProvider,
	})
}
