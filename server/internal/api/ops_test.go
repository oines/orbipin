package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/orbipin/orbipin/server/internal/opsmetrics"
)

func TestOpsOnlyCountsAPI(t *testing.T) {
	opsmetrics.Local.Drain()
	handler := logged(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}), io.Discard)
	for _, path := range []string{"/readyz", "/api/v1/health", "/privacy", "/api/v1/hooks/private-token"} {
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	s, users := opsmetrics.Local.Drain()
	var report opsmetrics.Report
	report.Add(s)
	if v := report.Values(); len(users) != 0 || v["http_requests"] != 1 || v["http_429"] != 1 || v["http_4xx"] != 1 {
		t.Fatalf("API report: %+v", v)
	}
}
