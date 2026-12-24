package httpapi

import (
	"fmt"
	"net/http"
	"sync/atomic"
)

type metrics struct {
	requests atomic.Uint64
	errors   atomic.Uint64
	limited  atomic.Uint64
}

func (s *Server) handleMetrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "# TYPE runwell_http_requests_total counter\nrunwell_http_requests_total %d\n", s.metrics.requests.Load())
	fmt.Fprintf(w, "# TYPE runwell_http_errors_total counter\nrunwell_http_errors_total %d\n", s.metrics.errors.Load())
	fmt.Fprintf(w, "# TYPE runwell_http_rate_limited_total counter\nrunwell_http_rate_limited_total %d\n", s.metrics.limited.Load())
}
