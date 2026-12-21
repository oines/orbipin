package core

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/opsmetrics"
	"github.com/orbipin/orbipin/server/internal/sandbox"
	"github.com/orbipin/orbipin/server/internal/store"
)

func TestOperationalStatsCountCallsAcrossRedirects(t *testing.T) {
	h := programHost{
		client: &http.Client{Transport: testTransport(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/blocked":
				return nil, errRestrictedTarget
			case "/hop":
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://reject.test"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
			case "/fail":
				return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("err"))}, nil
			default:
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
			}
		})},
		program: store.ExecutionProgram{Permissions: model.Permissions{HTTP: []string{"upstream.test"}}},
	}
	for _, path := range []string{"upstream.test/ok", "upstream.test/fail", "reject.test", "upstream.test/blocked", "upstream.test/hop"} {
		_, _ = h.Fetch(t.Context(), "https://"+path, nil)
	}
	if want := (opsmetrics.Fetch{Attempts: 4, Failed: 3, Blocked: 3, ResponseBytes: 5}); h.fetchStats != want {
		t.Fatalf("fetch counters %+v", h.fetchStats)
	}
}

func TestExecutionMetricsObserveFirstScheduledSlot(t *testing.T) {
	s := testExecutionService(t)
	now := int64(1700000000000)
	s.Clock = func() int64 { return now }
	name := "scheduled"
	source := `export function run() { orbipin.surface.publish({key:"a",title:"a", view:{version:2,root:{type:"text",text:"hello"}}}); }`
	spec := []model.TriggerInput{{Kind: "interval", Config: map[string]any{"everySeconds": 10}}}
	if _, err := s.CreateProgram(model.ProgramInput{Name: &name, Source: &source, Triggers: &spec}); err != nil {
		t.Fatal(err)
	}
	now += 10500
	if err := s.EnqueueDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	opsmetrics.Local.Drain()
	if n, err := s.ExecuteDueJobs(t.Context(), 1); err != nil || n != 1 {
		t.Fatalf("scheduled job: %d %v", n, err)
	}
	sample, _ := opsmetrics.Local.Drain()
	var report opsmetrics.Report
	report.Add(sample)
	if v := report.Values(); v["script_attempts"] != 1 || v["schedule_p95_ms"] != 500 || v["publish_p95_ms"] != 500 || v["schedule_starts"] != 1 {
		t.Fatalf("missing or incorrect lag: %+v", v)
	}
}

func TestScriptErrorTypesDoNotTrustGuestText(t *testing.T) {
	for _, tc := range []struct {
		cause    error
		expected opsmetrics.Outcome
	}{
		{context.DeadlineExceeded, opsmetrics.Timeout},
		{sandbox.ErrWorkerExit, opsmetrics.WorkerExit},
		{sandbox.ErrProtocol, opsmetrics.SandboxFailure},
		{sandbox.ErrQuota, opsmetrics.Quota},
		{errors.New(sandbox.ErrWorkerExit.Error()), opsmetrics.ScriptFailure},
		{errors.New(context.DeadlineExceeded.Error()), opsmetrics.ScriptFailure},
	} {
		if got := scriptOutcome(tc.cause); got != tc.expected {
			t.Fatal("error classification mismatch")
		}
	}
}
