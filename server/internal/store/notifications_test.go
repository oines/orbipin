package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
)

func notificationJob(t *testing.T, db *Store, program string) (model.Job, string) {
	t.Helper()
	queueTestJob(t, db, program)
	job := claimJobs(t, db, 100, 1)[0]
	def, err := db.LoadExecution(job)
	mustPG(t, err)
	return job, def.VersionID
}

func notificationProgram(t *testing.T, db *Store) string {
	t.Helper()
	p, err := db.CreateProgram(CreateProgramData{Name: NewID("notify"), Enabled: true, Permissions: model.Permissions{Notifications: true}})
	mustPG(t, err)
	return p.ID
}

func putNotification(t *testing.T, db *Store, program, key string) {
	t.Helper()
	job, version := notificationJob(t, db, program)
	mustPG(t, db.CommitExecution(job, version, nil, nil, model.Notification{Key: key, Title: "Test", Body: "Message"}))
}

func TestNotificationQuotaRollbackAndDedup(t *testing.T) {
	db := executionDB(t, filepath.Join(t.TempDir(), "test.db"))
	prg := notificationProgram(t, db)
	other := notificationProgram(t, db)
	alert := model.Notification{Key: "first", Title: "Notice", Body: "Message"}
	job, version := notificationJob(t, db, prg)
	if err := db.CommitExecution(job, version, nil, nil, alert, alert); !errors.Is(err, ErrNotificationLimit) {
		t.Fatalf("accepted two alerts: %v", err)
	}
	mustPG(t, db.CommitExecution(job, version, nil, nil, alert))
	if err := db.CommitExecution(job, version, nil, nil, alert); !errors.Is(err, ErrAttemptSuperseded) {
		t.Fatalf("replayed completed job: %v", err)
	}
	putNotification(t, db, prg, "first")   // duplicate across two distinct jobs
	putNotification(t, db, other, "first") // different program
	for i := 2; i < notificationLimit; i++ {
		putNotification(t, db, other, fmt.Sprint(i))
	}
	// A duplicate remains harmless at the quota. Deleting that program
	// must not reset the workspace-wide hourly counter.
	putNotification(t, db, other, "first")
	_, err := db.DeleteProgram(prg)
	mustPG(t, err)
	job, version = notificationJob(t, db, other)
	alert.Key = "over"
	if err := db.CommitExecution(job, version, StateChanges{"value": []byte("1")}, nil, alert); !errors.Is(err, ErrNotificationLimit) {
		t.Fatalf("quota not enforced: %v", err)
	}
	if _, ok, err := db.StateGet(other, "value"); err != nil || ok {
		t.Fatal("quota failure leaked state")
	}
	_, err = db.db.Exec("UPDATE notification_outbox SET created_at=created_at-?", time.Hour.Milliseconds())
	mustPG(t, err)
	mustPG(t, db.CommitExecution(job, version, nil, nil, alert))
	_, err = db.db.Exec("UPDATE notification_outbox SET created_at=created_at-?", notificationWindow.Milliseconds())
	mustPG(t, err)
	putNotification(t, db, other, "over")
	var count int
	mustPG(t, db.db.QueryRow("SELECT count(*) FROM notification_outbox").Scan(&count))
	if count != 1 {
		t.Fatal("24h history not expired")
	}
}

func TestNotificationLeaseAndExpiry(t *testing.T) {
	db := executionDB(t, filepath.Join(t.TempDir(), "test.db"))
	_, err := db.db.Exec("INSERT INTO devices(id,name,platform,created_at,app_push_token) VALUES('dev','Phone','ios',1,'original')")
	mustPG(t, err)
	prg := notificationProgram(t, db)
	putNotification(t, db, prg, "lease")
	now := model.NowMs()
	first, err := db.ClaimNotification(now)
	mustPG(t, err)
	if first == nil || first.Token != "original" || first.Attempt != 1 {
		t.Fatal("missing delivery")
	}
	if n, err := db.ClaimNotification(now); err != nil || n != nil {
		t.Fatal("claimed an existing lease")
	}
	now += notificationLease.Milliseconds()
	next, err := db.ClaimNotification(now)
	mustPG(t, err)
	if next == nil || next.ID != first.ID || next.Attempt != 2 {
		t.Fatal("lost pending delivery across lease expiry")
	}
	mustPG(t, db.CompleteNotification(*first, 0))
	mustPG(t, db.CompleteNotification(*next, now+1000))
	mustPG(t, db.CompleteNotification(*next, 0)) // duplicate receipt cannot cancel a rescheduled attempt
	mustPG(t, db.UpdateDevicePushToken("dev", "app", "replacement"))
	replaced, err := db.ClaimNotification(now + 1000)
	mustPG(t, err)
	if replaced == nil || replaced.Token != "" || replaced.Body != "" || replaced.SkipReason == "" {
		t.Fatal("sent to a replacement route")
	}
	mustPG(t, db.CompleteNotification(*replaced, 0))
	putNotification(t, db, prg, "expired")
	expired, err := db.ClaimNotification(model.NowMs() + notificationTTL.Milliseconds())
	mustPG(t, err)
	if expired == nil || expired.Token != "" || expired.SkipReason != "notification expired" {
		t.Fatal("sent a stale alert")
	}
	mustPG(t, db.CompleteNotification(*expired, 0))
	var retained int
	mustPG(t, db.db.QueryRow("SELECT count(*) FROM notification_outbox WHERE title<>'' OR body<>'' OR route_hash<>'' OR due IS NOT NULL").Scan(&retained))
	if retained != 0 {
		t.Fatal("retained notification contents")
	}
}

func TestNotificationPostgresIsolationAndTransfer(t *testing.T) {
	p := pgDirectory(t)
	a, _ := account(t, p)
	b, _ := account(t, p)
	devA, err := a.RegisterDevice(model.Device{Name: "A", Platform: "ios"})
	mustPG(t, err)
	devB, err := b.RegisterDevice(model.Device{Name: "B", Platform: "ios"})
	mustPG(t, err)
	token := NewID("route")
	mustPG(t, a.UpdateDevicePushToken(devA.Device.ID, "app", token))
	program := notificationProgram(t, a)
	putNotification(t, a, program, "ready")
	due, err := p.DueWorkspaces(t.Context(), model.NowMs())
	mustPG(t, err)
	if !slices.Contains(due, a.WorkspaceID()) || slices.Contains(due, b.WorkspaceID()) {
		t.Fatal("outbox missing from scheduler or exposed across accounts")
	}
	if n, err := b.ClaimNotification(model.NowMs()); err != nil || n != nil {
		t.Fatal("segregation failure")
	}
	mustPG(t, b.UpdateDevicePushToken(devB.Device.ID, "app", token))
	n, err := a.ClaimNotification(model.NowMs())
	mustPG(t, err)
	if n == nil || n.Token != "" || n.SkipReason == "" {
		t.Fatal("sent to an installation that changed accounts")
	}
	mustPG(t, a.CompleteNotification(*n, 0))
	putNotification(t, b, notificationProgram(t, b), "ready")
	mustPG(t, b.RevokeDevice(devB.Device.ID))
	n, err = b.ClaimNotification(model.NowMs())
	mustPG(t, err)
	if n == nil || n.Token != "" || n.SkipReason == "" {
		t.Fatal("revoked installation received delivery")
	}
	_, err = a.DeleteProgram(program)
	mustPG(t, err)
}

func TestNotificationLimitsRetriesAndProgramChanges(t *testing.T) {
	db := executionDB(t, filepath.Join(t.TempDir(), "test.db"))
	_, err := db.db.Exec("INSERT INTO devices(id,name,platform,created_at,app_push_token) VALUES('dev','Phone','ios',1,'app')")
	mustPG(t, err)
	prg := notificationProgram(t, db)
	putNotification(t, db, prg, "retry")
	now := model.NowMs()
	for expected := 1; expected <= 3; expected++ {
		n, err := db.ClaimNotification(now)
		mustPG(t, err)
		if n == nil || n.SkipReason != "" || n.Attempt != expected {
			t.Fatal("missing expected delivery")
		}
		now += 1000
		mustPG(t, db.CompleteNotification(*n, now))
	}
	if n, err := db.ClaimNotification(now); err != nil || n != nil {
		t.Fatal("unbounded notification retries")
	}
	putNotification(t, db, prg, "edited")
	permissions := model.DefaultPermissions()
	_, err = db.UpdateProgram(prg, UpdateProgramData{Permissions: &permissions})
	mustPG(t, err)
	n, err := db.ClaimNotification(model.NowMs())
	mustPG(t, err)
	if n == nil || n.SkipReason == "" || n.Token != "" {
		t.Fatal("alert sent after editing the program")
	}
	job, version := notificationJob(t, db, prg)
	if err := db.CommitExecution(job, version, nil, nil, model.Notification{Key: "over", Title: "Check", Body: "Denied"}); err == nil {
		t.Fatal("accepted a notification after permission removal")
	}
}

func TestChangingOnlyNotificationPermissionRotatesApproval(t *testing.T) {
	db := executionDB(t, filepath.Join(t.TempDir(), "test.db"))
	id := notificationProgram(t, db)
	for _, tc := range []struct {
		enabled bool
		version int
	}{{false, 2}, {true, 3}, {true, 3}} {
		want, version := tc.enabled, tc.version
		permissions := model.Permissions{Notifications: want}
		prg, err := db.UpdateProgram(id, UpdateProgramData{Permissions: &permissions})
		mustPG(t, err)
		if prg.LatestVersion != version || prg.Permissions.Notifications != want {
			t.Fatalf("version %d, notifications %v; want version %d, notifications %v", prg.LatestVersion, prg.Permissions.Notifications, version, want)
		}
	}
}

func TestTapNotificationDeliveryLifecycle(t *testing.T) {
	for _, mode := range []string{"sqlite", "postgres"} {
		t.Run(mode, func(t *testing.T) {
			var db *Store
			if mode == "postgres" {
				p := pgDirectory(t)
				db, _ = account(t, p)
				session, err := db.RegisterDevice(model.Device{Platform: "ios"})
				mustPG(t, err)
				mustPG(t, db.UpdateDevicePushToken(session.Device.ID, "app", NewID("token")))
			} else {
				path := filepath.Join(t.TempDir(), "legacy.db")
				old := executionDB(t, path)
				_, err := old.db.Exec("DROP TRIGGER drop_notification_actions")
				mustPG(t, err)
				for _, col := range []string{"tap_url", "tap_state", "tap_params", "tap_trigger"} {
					_, err = old.db.Exec("ALTER TABLE notification_outbox DROP COLUMN " + col)
					mustPG(t, err)
				}
				_, err = old.db.Exec("INSERT INTO devices(id,name,platform,created_at,app_push_token) VALUES('dev','Phone','ios',1,'app')")
				mustPG(t, err)
				// Simulate a pending alert from a pre-tap database.
				_, err = old.db.Exec(`INSERT INTO notification_outbox(id,job_id,version_id,key_hash,created_at,route_hash,title,body,due)
					VALUES('old','job','v','k',0,'','title','body',NULL)`)
				mustPG(t, err)
				mustPG(t, old.Close())
				db = executionDB(t, path)
				var tap string
				mustPG(t, db.db.QueryRow("SELECT tap_url FROM notification_outbox WHERE id='old'").Scan(&tap))
				if tap != "" {
					t.Fatal("upgraded a legacy alert with an unexpected URL")
				}
			}
			program := notificationProgram(t, db)
			const target = "myapp://invoice/42?token=private"
			put := func(key string) {
				job, version := notificationJob(t, db, program)
				n := model.Notification{Key: key, Title: "title", Body: "body", OnTap: &model.NotificationTap{URL: target}}
				mustPG(t, db.CommitExecution(job, version, nil, nil, n))
			}
			empty := func() {
				t.Helper()
				var retained int
				mustPG(t, db.db.QueryRow("SELECT count(*) FROM notification_outbox WHERE tap_url<>''").Scan(&retained))
				if retained != 0 {
					t.Fatal("terminal alert retained its URL")
				}
			}
			put("sent")
			n, err := db.ClaimNotification(model.NowMs())
			mustPG(t, err)
			if n == nil || n.TapURL != target {
				t.Fatal("missing queued URL")
			}
			retry := model.NowMs() + 1000
			mustPG(t, db.CompleteNotification(*n, retry))
			next, err := db.ClaimNotification(retry)
			mustPG(t, err)
			if next == nil || next.TapURL != target || next.ID != n.ID {
				t.Fatal("retry lost URL or identity")
			}
			mustPG(t, db.CompleteNotification(*next, 0))
			empty()
			put("sent")
			empty()
			put("expired")
			expired, err := db.ClaimNotification(model.NowMs() + notificationTTL.Milliseconds())
			mustPG(t, err)
			if expired == nil || expired.TapURL != "" || expired.SkipReason == "" {
				t.Fatal("stale URL still deliverable")
			}
			empty()
			mustPG(t, db.CompleteNotification(*expired, 0))
			put("deleted")
			_, err = db.DeleteProgram(program)
			mustPG(t, err)
			empty()
		})
	}
}
