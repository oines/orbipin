package api

import (
	"bufio"
	"crypto/rand"
	"log"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/orbipin/orbipin/server/internal/opsmetrics"
)

const requestIDHeader = "X-Request-ID"

type statusRecorder struct {
	http.ResponseWriter
	status  int
	logger  *slog.Logger
	started time.Time
	id      string
	jobIDs  []string
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(data)
}

func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(r.ResponseWriter).Hijack()
}

func (r *statusRecorder) Flush() {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	_ = http.NewResponseController(r.ResponseWriter).Flush()
}

// Only collect IDs returned by a committed queue operation. A client-supplied
// action requestId is an idempotency key and must never enter the access log.
func recordJobs(w http.ResponseWriter, ids ...string) {
	if rec, ok := w.(*statusRecorder); ok {
		rec.jobIDs = ids
	}
}

func (rec *statusRecorder) logRequest(r *http.Request, status int) {
	route := r.Pattern
	// ServeMux may use a request path as the pattern on CONNECT redirects.
	if route == "" || r.Method == http.MethodConnect {
		route = "unmatched"
	}
	elapsed := time.Since(rec.started)
	if strings.HasPrefix(r.URL.Path, "/api/v1/") && r.URL.Path != "/api/v1/health" {
		// Includes the WebSocket handshake, never the socket lifetime.
		opsmetrics.Local.HTTP(status, elapsed)
	}
	attrs := []slog.Attr{
		slog.String("request_id", rec.id),
		slog.String("route", route),
		slog.Int("status", status),
		slog.Float64("duration_ms", float64(elapsed.Microseconds())/1000),
	}
	if len(rec.jobIDs) > 0 {
		attrs = append(attrs, slog.Any("job_ids", rec.jobIDs))
	}
	rec.logger.LogAttrs(r.Context(), slog.LevelInfo, "http.request", attrs...)
}

// WithLogging records only server-assigned identifiers and the route template.
// The request body, URL, user headers and internal errors can contain credentials.
func WithLogging(next http.Handler) http.Handler {
	logger := slog.New(slog.NewJSONHandler(log.Writer(), nil))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, logger: logger, started: time.Now(), id: rand.Text()}
		w.Header().Set(requestIDHeader, rec.id)
		r.Header.Set(requestIDHeader, rec.id)
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		if rec.status != http.StatusSwitchingProtocols {
			rec.logRequest(r, rec.status)
		}
	})
}
