package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
)

func requestTestDevice(t *testing.T, s *Store, platform string) string {
	t.Helper()
	tx, err := s.db.Begin()
	mustPG(t, err)
	d, err := registerDevice(tx, model.Device{Name: "Phone", Platform: platform}, &model.Pairing{}, true, model.NowMs())
	mustPG(t, err)
	return d.Device.ID
}

func requestTestAgent(t *testing.T, s *Store) string {
	t.Helper()
	_, a, err := s.CreateToken("Example", "agent", nil)
	mustPG(t, err)
	return a.ID
}

func requestTestInput(key string) model.RequestInput {
	return model.RequestInput{Key: key, Type: "calendar.list", Reason: "Private reason", Params: map[string]any{}}
}

func TestRequestRoutingPrivacyAndClaims(t *testing.T) {
	for _, mode := range []string{"sqlite", "postgres"} {
		t.Run(mode, func(t *testing.T) {
			var s, other *Store
			var p *Postgres
			if mode == "sqlite" {
				s = executionDB(t, filepath.Join(t.TempDir(), "requests.db"))
			} else {
				p = pgDirectory(t)
				s, _ = account(t, p)
				other, _ = account(t, p)
			}
			a, b := requestTestAgent(t, s), requestTestAgent(t, s)
			old, d := requestTestDevice(t, s, "ios"), requestTestDevice(t, s, "ios")
			mustPG(t, s.UpdateDevicePushToken(old, "app", NewID("old")))
			token := NewID("route")
			mustPG(t, s.UpdateDevicePushToken(d, "app", token))
			in := requestTestInput("key")
			if _, err := s.CreateRequest(a, in); !errors.Is(err, ErrRequestDevice) {
				t.Fatalf("sent request to unregistered phone: %v", err)
			}
			if err := s.RegisterRequestDevice(requestTestDevice(t, s, "macos"), 1, []string{in.Type}); !errors.Is(err, ErrRequestDevice) {
				t.Fatal("Mac registered")
			}
			if err := s.RegisterRequestDevice(old, 2, []string{in.Type}); !errors.Is(err, ErrRequestDevice) {
				t.Fatal("unrecognized version registered")
			}
			mustPG(t, s.RegisterRequestDevice(d, 1, []string{in.Type, in.Type}))
			caps, err := s.RequestCapabilities()
			mustPG(t, err)
			if !slices.Equal(caps, []string{in.Type}) {
				t.Fatal(caps)
			}
			r, err := s.CreateRequest(a, in)
			mustPG(t, err)
			if r.Status != "pending" || r.SourceType != "agent" || r.Source != "Example" || r.Reason != in.Reason {
				t.Fatal(r)
			}
			duplicate, err := s.CreateRequest(a, in)
			mustPG(t, err)
			if duplicate.ID != r.ID || duplicate.ExpiresAt != r.ExpiresAt {
				t.Fatal("retry created another request")
			}
			changed := in
			changed.Reason = "different"
			if _, err := s.CreateRequest(a, changed); !errors.Is(err, ErrRequestConflict) {
				t.Fatal("conflicting idempotency key accepted", err)
			}
			if _, err := s.GetRequest(b, r.ID); !errors.Is(err, ErrRequestUnavailable) {
				t.Fatal("foreign agent read request", err)
			}
			if _, err := s.CancelRequest(b, r.ID); !errors.Is(err, ErrRequestUnavailable) {
				t.Fatal("foreign agent cancelled request", err)
			}
			if _, err := s.GetDeviceRequest(old, r.ID); !errors.Is(err, ErrRequestUnavailable) {
				t.Fatal("wrong phone read request", err)
			}
			if _, err := s.ClaimRequest(old, r.ID, "nonce"); !errors.Is(err, ErrRequestUnavailable) {
				t.Fatal("wrong phone claimed request", err)
			}
			if other != nil {
				if _, err := other.GetRequest(a, r.ID); !errors.Is(err, ErrRequestUnavailable) {
					t.Fatal("other tenant saw request", err)
				}
				ready, err := p.DueDeliveryWorkspaces(t.Context(), model.NowMs())
				mustPG(t, err)
				if !slices.Contains(ready, s.WorkspaceID()) || slices.Contains(ready, other.WorkspaceID()) {
					t.Fatal("scheduler lost request")
				}
			}
			now := model.NowMs()
			push, err := s.ClaimRequestDelivery(now)
			mustPG(t, err)
			if push == nil || push.Token != token || push.ID != r.ID {
				t.Fatal("incorrect delivery")
			}
			mustPG(t, s.CompleteRequestDelivery(*push, now+1000))
			retry, err := s.ClaimRequestDelivery(now + 1000)
			mustPG(t, err)
			if retry == nil || retry.ID != push.ID || retry.Attempt != 2 {
				t.Fatal("lost retry")
			}
			mustPG(t, s.CompleteRequestDelivery(*retry, 0))
			if late, err := s.ClaimRequestDelivery(now + 2000); err != nil || late != nil {
				t.Fatal("duplicate push", late, err)
			}
			bReq, err := s.CreateRequest(b, in)
			mustPG(t, err)
			if bReq.ID == r.ID {
				t.Fatal("agent keys shared")
			}
			_, err = s.CancelRequest(b, bReq.ID)
			mustPG(t, err)
			list, err := s.ListDeviceRequests(d)
			mustPG(t, err)
			if len(list) != 1 || list[0].ID != r.ID {
				t.Fatal("incorrect inbox")
			}
			receipt := model.RequestResult{Status: "completed", Data: json.RawMessage(`{"title":"PRIVATE"}`)}
			if _, err := s.FinishRequest(d, r.ID, "", receipt); !errors.Is(err, ErrRequestConflict) {
				t.Fatal("unclaimed completion accepted")
			}
			var wg sync.WaitGroup
			errs := make([]error, 2)
			for i := range errs {
				wg.Go(func() { _, errs[i] = s.ClaimRequest(d, r.ID, fmt.Sprint(i)) })
			}
			wg.Wait()
			winner := 0
			if errs[0] != nil {
				winner = 1
			}
			if errs[winner] != nil || !errors.Is(errs[1-winner], ErrRequestConflict) {
				t.Fatal("two executions", errs)
			}
			claim := fmt.Sprint(winner)
			again, err := s.ClaimRequest(d, r.ID, claim)
			mustPG(t, err)
			if again.Status != "executing" {
				t.Fatal("claim retry failed")
			}
			if _, err = s.CancelRequest(a, r.ID); !errors.Is(err, ErrRequestConflict) {
				t.Fatal("in-flight cancellation accepted")
			}
			if _, err = s.FinishRequest(d, r.ID, "wrong", receipt); !errors.Is(err, ErrRequestConflict) {
				t.Fatal("receipt accepted for wrong claim")
			}
			for range 2 {
				_, err = s.FinishRequest(d, r.ID, claim, receipt)
				mustPG(t, err)
			}
			done, err := s.GetRequest(a, r.ID)
			mustPG(t, err)
			if done.Status != "completed" || done.Result == nil || string(done.Result.Data) != string(receipt.Data) {
				t.Fatal(done)
			}
			if other != nil {
				var raw string
				mustPG(t, s.db.QueryRow("SELECT input||result FROM apple_requests WHERE id=?", r.ID).Scan(&raw))
				if strings.Contains(raw, in.Reason) || strings.Contains(raw, "PRIVATE") {
					t.Fatal("plaintext request persisted")
				}
				var rows int
				mustPG(t, p.pool.QueryRow("SELECT count(*) FROM apple_requests").Scan(&rows))
				if rows != 0 {
					t.Fatal("requests visible outside a tenant")
				}
			}
			mustPG(t, s.RevokeToken(a))
			if _, err = s.GetDeviceRequest(d, r.ID); !errors.Is(err, ErrRequestUnavailable) {
				t.Fatal("revocation leaked request")
			}
		})
	}
}

func TestRequestProgramResultBoundToVersion(t *testing.T) {
	for _, mode := range []string{"sqlite", "postgres"} {
		t.Run(mode, func(t *testing.T) {
			var s *Store
			if mode == "sqlite" {
				s = executionDB(t, filepath.Join(t.TempDir(), "requests.db"))
			} else {
				s, _ = account(t, pgDirectory(t))
			}
			d := requestTestDevice(t, s, "ios")
			in := requestTestInput("one")
			p, err := s.CreateProgram(CreateProgramData{Name: "weekly", Enabled: true, Metadata: model.ProgramMetadata{DisplayName: "Agenda"}, Permissions: model.Permissions{Requests: true}})
			mustPG(t, err)
			job, v := notificationJob(t, s, p.ID)
			if err := s.CommitExecutionWithRequests(job, v, StateChanges{"n": []byte("1")}, nil, []model.RequestInput{in}); !errors.Is(err, ErrRequestDevice) {
				t.Fatal("missing phone", err)
			}
			if _, ok, err := s.StateGet(p.ID, "n"); err != nil || ok {
				t.Fatal("partial commit")
			}
			mustPG(t, s.RegisterRequestDevice(d, 1, []string{in.Type}))
			mustPG(t, s.CommitExecutionWithRequests(job, v, nil, nil, []model.RequestInput{in}))
			list, err := s.ListDeviceRequests(d)
			mustPG(t, err)
			if len(list) != 1 || list[0].SourceType != "program" || list[0].Source != "Agenda" {
				t.Fatal("unexpected source", list)
			}
			id := list[0].ID
			if _, err := s.GetRequest(requestTestAgent(t, s), id); !errors.Is(err, ErrRequestUnavailable) {
				t.Fatal("agent read program result")
			}
			_, err = s.ClaimRequest(d, id, "nonce")
			mustPG(t, err)
			for range 2 {
				_, err = s.FinishRequest(d, id, "nonce", model.RequestResult{Status: "completed", Data: json.RawMessage(`{"title":"PRIVATE"}`)})
				mustPG(t, err)
			}
			cb := claimJobs(t, s, model.NowMs(), 1)[0]
			if cb.Kind != "request" || cb.ProgramID != p.ID || !strings.Contains(string(cb.Payload), "PRIVATE") || !strings.Contains(string(cb.Payload), id) {
				t.Fatal("incomplete callback", cb)
			}
			saved, err := s.GetJob(cb.ID)
			mustPG(t, err)
			if string(saved.Payload) != "{}" {
				t.Fatal("private data copied into job row")
			}
			if err := s.CommitExecutionWithRequests(cb, v, nil, nil, []model.RequestInput{in}); !errors.Is(err, ErrRequestLimit) {
				t.Fatal("nested request accepted")
			}
			_, err = s.LoadExecution(cb)
			mustPG(t, err)
			off := model.Permissions{}
			_, err = s.UpdateProgram(p.ID, UpdateProgramData{Permissions: &off})
			mustPG(t, err)
			if _, err := s.LoadExecution(cb); !errors.Is(err, ErrAttemptSuperseded) {
				t.Fatal("new source received old data", err)
			}
			claimJobs(t, s, model.NowMs()+5000, 0)
			job, v = notificationJob(t, s, p.ID)
			if err := s.CommitExecutionWithRequests(job, v, nil, nil, []model.RequestInput{in}); err == nil {
				t.Fatal("unauthorized request accepted")
			}
		})
	}
}

func TestRequestExpiryAndQuota(t *testing.T) {
	s := executionDB(t, filepath.Join(t.TempDir(), "requests.db"))
	a, d := requestTestAgent(t, s), requestTestDevice(t, s, "ios")
	in := requestTestInput("expired")
	mustPG(t, s.RegisterRequestDevice(d, 1, []string{in.Type}))
	r, err := s.CreateRequest(a, in)
	mustPG(t, err)
	_, err = s.db.Exec("UPDATE apple_requests SET expires_at=0 WHERE id=?", r.ID)
	mustPG(t, err)
	if _, err := s.ClaimRequest(d, r.ID, "late"); !errors.Is(err, ErrRequestConflict) {
		t.Fatal("claimed expired")
	}
	expired, err := s.GetRequest(a, r.ID)
	mustPG(t, err)
	if expired.Status != "expired" {
		t.Fatal(expired.Status)
	}
	r, err = s.CreateRequest(a, requestTestInput("in-flight"))
	mustPG(t, err)
	_, err = s.ClaimRequest(d, r.ID, "nonce")
	mustPG(t, err)
	_, err = s.ClaimRequestDelivery(model.NowMs() + requestExecution.Milliseconds())
	mustPG(t, err)
	failed, err := s.GetRequest(a, r.ID)
	mustPG(t, err)
	if failed.Status != "failed" || failed.Result == nil || failed.Result.Error != "outcome_unknown" {
		t.Fatal("uncertain write was replayable")
	}
	var first string
	for i := range requestPendingLimit {
		r, err = s.CreateRequest(a, requestTestInput(fmt.Sprint(i)))
		mustPG(t, err)
		if i == 0 {
			first = r.ID
		}
	}
	if _, err = s.CreateRequest(a, requestTestInput("over")); !errors.Is(err, ErrRequestLimit) {
		t.Fatal("pending limit not enforced")
	}
	_, err = s.FinishRequest(d, first, "", model.RequestResult{Status: "rejected"})
	mustPG(t, err)
	for i := requestPendingLimit + 2; i < requestHourLimit; i++ {
		in = requestTestInput(fmt.Sprint(i))
		r, err = s.CreateRequest(a, in)
		mustPG(t, err)
		_, err = s.CancelRequest(a, r.ID)
		mustPG(t, err)
	}
	if _, err = s.CreateRequest(a, requestTestInput("over")); !errors.Is(err, ErrRequestLimit) {
		t.Fatal("hourly limit not enforced")
	}
	if _, err = s.CreateRequest(a, in); err != nil {
		t.Fatal("retry failed at quota", err)
	}
	_, err = s.db.Exec("UPDATE request_work SET created_at=created_at-?", (24 * time.Hour).Milliseconds())
	mustPG(t, err)
	_, err = s.CreateRequest(a, requestTestInput("new"))
	mustPG(t, err)
	if _, err = s.GetRequest(a, r.ID); !errors.Is(err, ErrRequestUnavailable) {
		t.Fatal("raw input survived pruning")
	}
}

func TestRequestDeliveryRouteRecheckAndRevocation(t *testing.T) {
	p := pgDirectory(t)
	s, _ := account(t, p)
	other, _ := account(t, p)
	a := requestTestAgent(t, s)
	first, second, foreign := requestTestDevice(t, s, "ios"), requestTestDevice(t, s, "ios"), requestTestDevice(t, other, "ios")
	in := requestTestInput("route")
	token := NewID("route")
	for _, d := range []string{first, second} {
		mustPG(t, s.RegisterRequestDevice(d, 1, []string{in.Type}))
		mustPG(t, s.UpdateDevicePushToken(d, "app", NewID("unused")))
	}
	mustPG(t, p.TouchDeviceDirect(t.Context(), s.WorkspaceID(), first, model.NowMs()+1000))
	mustPG(t, s.UpdateDevicePushToken(first, "app", token))
	r, err := s.CreateRequest(a, in)
	mustPG(t, err)
	items, err := s.ListDeviceRequests(first)
	mustPG(t, err)
	if len(items) != 1 || items[0].ID != r.ID {
		t.Fatal("not routed to most recently active supported phone")
	}
	mustPG(t, other.UpdateDevicePushToken(foreign, "app", token))
	work, err := s.ClaimRequestDelivery(model.NowMs())
	mustPG(t, err)
	if work == nil || work.Token != "" {
		t.Fatal("sent to transferred APNs token")
	}
	if work, err = s.ClaimRequestDelivery(model.NowMs()); err != nil || work != nil {
		t.Fatal("unexpected fanout", err)
	}
	mustPG(t, s.RevokeDevice(first))
	_, err = s.ClaimRequestDelivery(model.NowMs())
	mustPG(t, err)
	got, err := s.GetRequest(a, r.ID)
	mustPG(t, err)
	if got.Status != "cancelled" {
		t.Fatal("revoked request remains pending")
	}
	if _, err = s.GetDeviceRequest(second, r.ID); !errors.Is(err, ErrRequestUnavailable) {
		t.Fatal("request migrated", err)
	}
}

func TestRequestCallbackBackpressureAndExpiry(t *testing.T) {
	s, _ := account(t, pgDirectory(t))
	d := requestTestDevice(t, s, "ios")
	in := requestTestInput("capacity")
	mustPG(t, s.RegisterRequestDevice(d, 1, []string{in.Type}))
	p, err := s.CreateProgram(CreateProgramData{Name: "agenda", Enabled: true, Permissions: model.Permissions{Requests: true}})
	mustPG(t, err)
	job, v := notificationJob(t, s, p.ID)
	mustPG(t, s.CommitExecutionWithRequests(job, v, nil, nil, []model.RequestInput{in}))
	list, err := s.ListDeviceRequests(d)
	mustPG(t, err)
	if len(list) != 1 {
		t.Fatal("missing device request")
	}
	for range MaxQueuedJobs {
		queueTestJob(t, s, p.ID)
	}
	got, err := s.FinishRequest(d, list[0].ID, "", model.RequestResult{Status: "rejected"})
	mustPG(t, err)
	if got.Status != "rejected" {
		t.Fatal("receipt lost on full queue")
	}
	_, err = s.db.Exec("DELETE FROM jobs WHERE status='pending'")
	mustPG(t, err)
	now := model.NowMs() + 6000
	_, err = s.ClaimRequestDelivery(now)
	mustPG(t, err)
	cb := claimJobs(t, s, now, 1)[0]
	if cb.Kind != "request" || !strings.Contains(string(cb.Payload), "rejected") {
		t.Fatal("missing callback after capacity restored")
	}
	mustPG(t, s.CommitExecution(cb, v, nil, nil))
	job, v = notificationJob(t, s, p.ID)
	mustPG(t, s.CommitExecutionWithRequests(job, v, nil, nil, []model.RequestInput{in}))
	now = model.NowMs() + time.Hour.Milliseconds()
	_, err = s.ClaimRequestDelivery(now)
	mustPG(t, err)
	cb = claimJobs(t, s, now, 1)[0]
	if cb.Kind != "request" || !strings.Contains(string(cb.Payload), "expired") {
		t.Fatal("missed expiration callback")
	}
}
