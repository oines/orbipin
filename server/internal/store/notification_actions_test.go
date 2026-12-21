package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
)

func actionProgram(t *testing.T, s *Store) string {
	t.Helper()
	p, err := s.CreateProgram(CreateProgramData{Name: NewID("tap"), Enabled: true,
		Permissions: model.Permissions{Notifications: true},
		Triggers:    []TriggerSpec{{Kind: "action", Enabled: true, Config: map[string]any{"actionId": "review"}}}})
	mustPG(t, err)
	return p.ID
}

func stageAction(t *testing.T, s *Store, program string) *NotificationDelivery {
	t.Helper()
	job, v := notificationJob(t, s, program)
	mustPG(t, s.CommitExecution(job, v, nil, nil, model.Notification{
		Key: job.ID, Title: "Reminder", Body: "Review", OnTap: &model.NotificationTap{ActionID: "review", Params: map[string]string{"id": "private-value"}},
	}))
	n, err := s.ClaimNotification(model.NowMs())
	mustPG(t, err)
	if n == nil || n.SkipReason != "" || !n.HasAction || n.TapURL != "" {
		t.Fatal("missing action delivery")
	}
	return n
}

func TestNotificationActionConcurrentDevices(t *testing.T) {
	for _, mode := range []string{"sqlite", "postgres"} {
		t.Run(mode, func(t *testing.T) {
			var s, other *Store
			if mode == "postgres" {
				p := pgDirectory(t)
				s, _ = account(t, p)
				other, _ = account(t, p)
				for range 2 {
					phone, err := s.RegisterDevice(model.Device{Platform: "ios"})
					mustPG(t, err)
					mustPG(t, s.UpdateDevicePushToken(phone.Device.ID, "app", NewID("route")))
				}
			} else {
				s = executionDB(t, filepath.Join(t.TempDir(), "tap.db"))
				_, err := s.db.Exec(`INSERT INTO devices(id,name,platform,created_at,app_push_token)
					VALUES('dev','a','ios',1,'token'),('dev2','b','ios',2,'second')`)
				mustPG(t, err)
			}
			p := actionProgram(t, s)
			first := stageAction(t, s, p)
			if !errors.Is(s.SubmitNotificationAction(first.DeviceID, first.ID), ErrNotificationUnavailable) {
				t.Fatal("unsent alert accepted")
			}
			first.Accepted = true
			mustPG(t, s.CompleteNotification(*first, 0))
			second, err := s.ClaimNotification(model.NowMs())
			mustPG(t, err)
			if second == nil || !second.HasAction || first.DeviceID == second.DeviceID || second.ID == first.ID {
				t.Fatal("missing other device route")
			}
			second.Accepted = true
			mustPG(t, s.CompleteNotification(*second, 0))
			if !errors.Is(s.SubmitNotificationAction(second.DeviceID, first.ID), ErrNotificationUnavailable) {
				t.Fatal("wrong device accepted")
			}
			if other != nil && !errors.Is(other.SubmitNotificationAction(first.DeviceID, first.ID), ErrNotificationUnavailable) {
				t.Fatal("wrong workspace accepted")
			}
			done := make(chan error, 4)
			for _, route := range []*NotificationDelivery{first, second, first, second} {
				go func() { done <- s.SubmitNotificationAction(route.DeviceID, route.ID) }()
			}
			for range 4 {
				mustPG(t, <-done)
			}
			var count int
			mustPG(t, s.db.QueryRow("SELECT count(*) FROM jobs WHERE kind='action'").Scan(&count))
			if count != 1 {
				t.Fatal("duplicate jobs", count)
			}
			mustPG(t, s.db.QueryRow("SELECT count(*) FROM notification_outbox WHERE tap_params<>'' OR due IS NOT NULL OR tap_trigger<>'' OR route_hash<>''").Scan(&count))
			if count != 0 {
				t.Fatal("used alert retained parameters")
			}
			tap := claimJobs(t, s, model.NowMs(), 1)[0]
			var data struct {
				NotificationID, DeviceID, ActionID, SurfaceID string
				Params                                        map[string]string
			}
			mustPG(t, json.Unmarshal(tap.Payload, &data))
			if tap.Kind != "action" || tap.ProgramID != p || tap.TriggerID == nil || tap.MaxAttempts != 1 || data.ActionID != "review" || data.SurfaceID != "" || data.Params["id"] != "private-value" ||
				!(data.NotificationID == first.ID && data.DeviceID == first.DeviceID || data.NotificationID == second.ID && data.DeviceID == second.DeviceID) {
				t.Fatal("incorrect action payload")
			}
			def, err := s.LoadExecution(tap)
			mustPG(t, err)
			mustPG(t, s.CommitExecution(tap, def.VersionID, nil, nil))
			got, err := s.GetJob(tap.ID)
			mustPG(t, err)
			if string(got.Payload) != "{}" {
				t.Fatal("terminal job retained action params")
			}
		})
	}
}

func TestNotificationActionStaleReferences(t *testing.T) {
	for _, reason := range []string{"delivery_failed", "expired", "version", "disabled", "deleted", "trigger", "rotated", "queued_edit"} {
		t.Run(reason, func(t *testing.T) {
			s := executionDB(t, filepath.Join(t.TempDir(), "tap.db"))
			_, err := s.db.Exec("INSERT INTO devices(id,name,platform,created_at,app_push_token) VALUES('dev','a','ios',1,'token')")
			mustPG(t, err)
			p := actionProgram(t, s)
			n := stageAction(t, s, p)
			n.Accepted = reason != "delivery_failed"
			mustPG(t, s.CompleteNotification(*n, 0))
			switch reason {
			case "expired":
				_, err = s.db.Exec("UPDATE notification_outbox SET created_at=?", model.NowMs()-24*time.Hour.Milliseconds())
			case "queued_edit", "version":
				if reason == "queued_edit" {
					mustPG(t, s.SubmitNotificationAction(n.DeviceID, n.ID))
				}
				_, err = s.UpdateProgram(p, UpdateProgramData{Source: new("different")})
			case "disabled":
				_, err = s.UpdateProgram(p, UpdateProgramData{Enabled: new(false)})
			case "deleted":
				_, err = s.DeleteProgram(p)
			case "trigger":
				_, err = s.UpdateProgram(p, UpdateProgramData{Triggers: &[]TriggerSpec{}})
			case "rotated":
				err = s.UpdateDevicePushToken(n.DeviceID, "app", "replacement")
			}
			mustPG(t, err)
			if !errors.Is(s.SubmitNotificationAction(n.DeviceID, n.ID), ErrNotificationUnavailable) {
				t.Fatal("stale reference accepted")
			}
			var params string
			mustPG(t, s.db.QueryRow("SELECT tap_params FROM notification_outbox WHERE id=?", n.ID).Scan(&params))
			if params != "" {
				t.Fatal("stale parameters retained")
			}
			var jobs int
			mustPG(t, s.db.QueryRow("SELECT count(*) FROM jobs WHERE kind='action' AND (status!='skipped' OR payload!='{}')").Scan(&jobs))
			if jobs != 0 {
				t.Fatal("stale job queued")
			}
		})
	}
}

func TestNotificationActionRequiresMatchingTrigger(t *testing.T) {
	s := executionDB(t, filepath.Join(t.TempDir(), "tap.db"))
	p := notificationProgram(t, s)
	job, v := notificationJob(t, s, p)
	n := model.Notification{Key: "key", Title: "Title", Body: "Body", OnTap: &model.NotificationTap{ActionID: "secret-action"}}
	if err := s.CommitExecution(job, v, nil, nil, n); !errors.Is(err, ErrNotificationTrigger) || strings.Contains(err.Error(), "secret-action") {
		t.Fatal("accepted missing action or leaked it")
	}
}
