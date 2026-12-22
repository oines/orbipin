package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
)

func targetFixture(t *testing.T, run func(*testing.T, *Store)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) { run(t, executionDB(t, filepath.Join(t.TempDir(), "targets.db"))) })
	t.Run("postgres", func(t *testing.T) { s, _ := account(t, pgDirectory(t)); run(t, s) })
}

func TestRequestRecipientSnapshotAndDeviceReceipts(t *testing.T) {
	targetFixture(t, func(t *testing.T, s *Store) {
		a := requestTestAgent(t, s)
		phone, pad := requestTestDevice(t, s, "ios"), requestTestDevice(t, s, "ipados")
		legacy := requestTestDevice(t, s, "ios")
		in := requestTestInput("fanout")
		mustPG(t, s.RegisterRequestDevice(legacy, 1, []string{in.Type}))
		original, err := s.CreateRequest(a, requestTestInput("legacy"))
		mustPG(t, err)
		// Exact state left by the v1 service.
		_, err = s.db.Exec("DELETE FROM request_targets WHERE request_id=?", original.ID)
		mustPG(t, err)
		for _, d := range []string{phone, pad} {
			mustPG(t, s.RegisterRequestDevice(d, 2, []string{in.Type}))
			mustPG(t, s.UpdateDevicePushToken(d, "app", "token"+d))
		}
		r, err := s.CreateRequest(a, in)
		mustPG(t, err)
		late := requestTestDevice(t, s, "ios")
		mustPG(t, s.RegisterRequestDevice(late, 2, []string{in.Type}))
		same, err := s.CreateRequest(a, in)
		mustPG(t, err)
		if same.ID != r.ID {
			t.Fatal("idempotent retry created another request")
		}
		for _, d := range []string{late, legacy} {
			if _, err = s.GetDeviceRequest(d, r.ID); !errors.Is(err, ErrRequestUnavailable) {
				t.Fatal("unauthorized recipient", err)
			}
		}
		for _, d := range []string{phone, pad} {
			list, err := s.ListDeviceRequests(d)
			mustPG(t, err)
			if len(list) != 1 || list[0].ID != r.ID {
				t.Fatal("wrong inbox", list)
			}
			if _, err = s.GetDeviceRequest(d, original.ID); !errors.Is(err, ErrRequestUnavailable) {
				t.Fatal("legacy request migrated")
			}
		}
		now := model.NowMs()
		first, err := s.ClaimRequestDelivery(now)
		mustPG(t, err)
		second, err := s.ClaimRequestDelivery(now)
		mustPG(t, err)
		if first == nil || second == nil || first.DeviceID == second.DeviceID || first.Token != "token"+first.DeviceID || second.Token != "token"+second.DeviceID || !first.Interactive || !second.Interactive {
			t.Fatal("expected two independent deliveries")
		}
		mustPG(t, s.CompleteRequestDelivery(*first, 0))
		mustPG(t, s.CompleteRequestDelivery(*second, now+100))
		retry, err := s.ClaimRequestDelivery(now + 100)
		mustPG(t, err)
		if retry == nil || retry.DeviceID != second.DeviceID || retry.Attempt != 2 {
			t.Fatal("cross-device retry")
		}
		mustPG(t, s.CompleteRequestDelivery(*second, now+120))
		if next, err := s.ClaimRequestDelivery(now + 150); err != nil || next != nil {
			t.Fatal("stale lease reactivated", err)
		}
		// Claiming with the same nonce on two devices must not admit both.
		devices := []string{phone, pad}
		errs := make([]error, 2)
		var wg sync.WaitGroup
		for i, d := range devices {
			wg.Go(func() { _, errs[i] = s.ClaimRequest(d, r.ID, "shared-nonce") })
		}
		wg.Wait()
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatal("expected one claim", errs)
		}
		winner, loser := phone, pad
		if errs[0] != nil {
			winner, loser = pad, phone
		}
		receipt := model.RequestResult{Status: "completed", Data: json.RawMessage(`[{"id":"sensitive-calendar"}]`)}
		if _, err = s.FinishRequest(loser, r.ID, "shared-nonce", receipt); !errors.Is(err, ErrRequestUnavailable) {
			t.Fatal("loser wrote a receipt", err)
		}
		_, err = s.FinishRequest(winner, r.ID, "shared-nonce", receipt)
		mustPG(t, err)
		if _, err = s.GetDeviceRequest(loser, r.ID); !errors.Is(err, ErrRequestUnavailable) {
			t.Fatal("loser read receipt", err)
		}
		mustPG(t, s.CompleteRequestDelivery(*retry, now+200))
		if next, err := s.ClaimRequestDelivery(now + 500); err != nil || next != nil {
			t.Fatal("delivery after resolution", err)
		}
		for _, d := range devices {
			list, err := s.ListDeviceRequests(d)
			mustPG(t, err)
			if len(list) != 0 {
				t.Fatal("stale request")
			}
		}
	})
}

func TestRequestObjectOwnershipAndBatch(t *testing.T) {
	targetFixture(t, func(t *testing.T, s *Store) {
		a, b := requestTestAgent(t, s), requestTestAgent(t, s)
		phone, pad := requestTestDevice(t, s, "ios"), requestTestDevice(t, s, "ipados")
		for _, d := range []string{phone, pad} {
			mustPG(t, s.RegisterRequestDevice(d, 2, []string{"alarm.create", "alarm.update", "alarm.cancel", "alarms.list"}))
		}
		r, err := s.CreateRequest(a, model.RequestInput{Key: "batch", Reason: "Add", Type: "alarm.create", Items: []map[string]any{{"title": "one", "time": "07:00"}, {"title": "two", "time": "07:30"}}})
		mustPG(t, err)
		_, err = s.ClaimRequest(pad, r.ID, "nonce")
		mustPG(t, err)
		_, err = s.FinishRequest(pad, r.ID, "nonce", model.RequestResult{Status: "partial", Data: json.RawMessage(`[{"index":0,"status":"completed","data":{"id":"private-pad-id"}},{"index":1,"status":"skipped"}]`)})
		mustPG(t, err)
		update := model.RequestInput{Type: "alarm.update", Key: "later", Reason: "Move", Params: map[string]any{"id": "private-pad-id", "time": "08:00"}}
		if _, err = s.CreateRequest(b, update); !errors.Is(err, ErrRequestReference) {
			t.Fatal("foreign principal used a private ID", err)
		}
		owned, err := s.CreateRequest(a, update)
		mustPG(t, err)
		if _, err = s.GetDeviceRequest(phone, owned.ID); !errors.Is(err, ErrRequestUnavailable) {
			t.Fatal("disclosed local ID", err)
		}
		_, err = s.GetDeviceRequest(pad, owned.ID)
		mustPG(t, err)
		l, err := s.CreateRequest(a, model.RequestInput{Type: "alarms.list", Reason: "Check", Key: "list"})
		mustPG(t, err)
		_, err = s.ClaimRequest(phone, l.ID, "nonce")
		mustPG(t, err)
		_, err = s.FinishRequest(phone, l.ID, "nonce", model.RequestResult{Status: "completed", Data: json.RawMessage(`[{"id":"phone-id"}]`)})
		mustPG(t, err)
		batch := model.RequestInput{Type: "alarm.cancel", Reason: "Cancel both", Key: "cancel", Items: []map[string]any{{"id": "phone-id"}, {"id": "private-pad-id"}}}
		if _, err = s.CreateRequest(a, batch); !errors.Is(err, ErrRequestReference) {
			t.Fatal("mixed device batch", err)
		}
		var count int
		mustPG(t, s.db.QueryRow("SELECT count(*) FROM request_references WHERE ref_hash LIKE '%private%'").Scan(&count))
		if count != 0 {
			t.Fatal("plaintext reference")
		}
		mustPG(t, s.RevokeDevice(pad))
		update.Key = "new"
		if _, err = s.CreateRequest(a, update); !errors.Is(err, ErrRequestReference) {
			t.Fatal("revoked ID migrated", err)
		}
	})
}

func TestRequestRejectRacesAndLimitedPreview(t *testing.T) {
	targetFixture(t, func(t *testing.T, s *Store) {
		a := requestTestAgent(t, s)
		phone, pad := requestTestDevice(t, s, "ios"), requestTestDevice(t, s, "ipados")
		in := model.RequestInput{Type: "timer.start", Key: "tea", Reason: "PRIVATE", Params: map[string]any{"durationSeconds": float64(60)}}
		mustPG(t, s.RegisterRequestDevice(phone, 2, []string{in.Type}, in.Type))
		mustPG(t, s.RegisterRequestDevice(pad, 2, []string{in.Type}))
		for _, d := range []string{phone, pad} {
			mustPG(t, s.UpdateDevicePushToken(d, "app", "token"+d))
		}
		r, err := s.CreateRequest(a, in)
		mustPG(t, err)
		for range 2 {
			d, err := s.ClaimRequestDelivery(model.NowMs())
			mustPG(t, err)
			if d == nil || (d.DeviceID == phone) != (d.Preview != nil) {
				t.Fatal("quick approval not scoped")
			}
			mustPG(t, s.CompleteRequestDelivery(*d, 0))
		}
		var claim, reject error
		var wg sync.WaitGroup
		wg.Go(func() { _, claim = s.ClaimRequest(phone, r.ID, "claim") })
		wg.Go(func() { _, reject = s.FinishRequest(pad, r.ID, "", model.RequestResult{Status: "rejected"}) })
		wg.Wait()
		if (claim == nil) == (reject == nil) {
			t.Fatal("expected single decision", claim, reject)
		}
		in.Key = "drop"
		r, err = s.CreateRequest(a, in)
		mustPG(t, err)
		mustPG(t, s.RegisterRequestDevice(phone, 2, nil))
		d, err := s.ClaimRequestDelivery(model.NowMs() + time.Second.Milliseconds())
		mustPG(t, err)
		if d != nil && d.Token == "" {
			d, err = s.ClaimRequestDelivery(model.NowMs() + 1000)
			mustPG(t, err)
		}
		if d == nil || d.DeviceID != pad || d.Token == "" {
			t.Fatal("lost remaining device", d)
		}
		_, err = s.FinishRequest(pad, r.ID, "", model.RequestResult{Status: "rejected"})
		mustPG(t, err)
		_, err = s.FinishRequest(pad, r.ID, "", model.RequestResult{Status: "rejected"})
		mustPG(t, err)
	})
}

func TestRequestLoginDoesNotInheritDecisionOrRetry(t *testing.T) {
	targetFixture(t, func(t *testing.T, s *Store) {
		agent := requestTestAgent(t, s)
		phone, pad := requestTestDevice(t, s, "ios"), requestTestDevice(t, s, "ipados")
		kinds := []string{"timer.start"}
		base := model.RequestInput{Type: "timer.start", Params: map[string]any{"durationSeconds": float64(90)}, Key: "device-change", Reason: "Tea"}
		for _, d := range []string{phone, pad} {
			mustPG(t, s.RegisterRequestDevice(d, 2, kinds, kinds...))
		}
		mustPG(t, s.UpdateDevicePushToken(phone, "app", "private-route"))
		r, err := s.CreateRequest(agent, base)
		mustPG(t, err)
		work, err := s.ClaimRequestDelivery(model.NowMs())
		mustPG(t, err)
		if work == nil || work.DeviceID != phone || work.Preview == nil {
			t.Fatal("missing opted-in delivery")
		}
		// Disable previews before a retry. The original delivery is not proof
		// of permission to include private text in subsequent attempts.
		mustPG(t, s.RegisterRequestDevice(phone, 2, kinds))
		retryAt := model.NowMs() + 100
		mustPG(t, s.CompleteRequestDelivery(*work, retryAt))
		retry, err := s.ClaimRequestDelivery(retryAt)
		mustPG(t, err)
		if retry == nil || retry.Preview != nil {
			t.Fatal("preview survived opt-out")
		}
		mustPG(t, s.RevokeDevice(phone))
		newPhone := requestTestDevice(t, s, "ios")
		mustPG(t, s.RegisterRequestDevice(newPhone, 2, kinds, kinds...))
		mustPG(t, s.UpdateDevicePushToken(newPhone, "app", "private-route"))
		mustPG(t, s.CompleteRequestDelivery(*retry, retryAt+100))
		if work, err = s.ClaimRequestDelivery(retryAt + 100); err != nil || work != nil && work.Token != "" {
			t.Fatal("credential transfer inherited push", err)
		}
		same, err := s.CreateRequest(agent, base)
		mustPG(t, err)
		if same.ID != r.ID || same.Status != "pending" {
			t.Fatal("retry changed recipient snapshot")
		}
		for _, d := range []string{phone, newPhone} {
			if _, err = s.ClaimRequest(d, r.ID, "nonce"); !errors.Is(err, ErrRequestUnavailable) {
				t.Fatal("login inherited approval", err)
			}
			if _, err = s.FinishRequest(d, r.ID, "", model.RequestResult{Status: "rejected"}); !errors.Is(err, ErrRequestUnavailable) {
				t.Fatal("login inherited rejection", err)
			}
		}
		_, err = s.ClaimRequest(pad, r.ID, "nonce")
		mustPG(t, err)
		_, err = s.ClaimRequest(pad, r.ID, "nonce")
		mustPG(t, err)
		_, err = s.ClaimRequest(pad, r.ID, "repeated-tap")
		if !errors.Is(err, ErrRequestConflict) {
			t.Fatal("duplicate tap acquired a second claim", err)
		}
		mustPG(t, s.RevokeDevice(pad))
		_, err = s.ClaimRequestDelivery(model.NowMs())
		mustPG(t, err)
		got, err := s.GetRequest(agent, r.ID)
		mustPG(t, err)
		if got.Status != "failed" || got.Result == nil || got.Result.Error != "outcome_unknown" {
			t.Fatal("executing request reassigned on sign-out")
		}
		if _, err = s.GetDeviceRequest(newPhone, r.ID); !errors.Is(err, ErrRequestUnavailable) {
			t.Fatal("login inherited result", err)
		}
	})
}
