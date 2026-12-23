package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
)

func pgDirectory(t *testing.T) *Postgres {
	t.Helper()
	dsn := os.Getenv("ORBIPIN_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("set ORBIPIN_TEST_POSTGRES to a disposable PostgreSQL database with a non-superuser owner")
	}
	p, err := OpenPostgres(t.Context(), dsn)
	mustPG(t, err)
	t.Cleanup(func() { p.Close() })
	v, err := NewVault(make([]byte, 32))
	mustPG(t, err)
	p.UseVault(v)
	return p
}

func account(t *testing.T, p *Postgres) (*Store, string) {
	t.Helper()
	sub := NewID("sub")
	s, err := p.AppleWorkspace(t.Context(), sub)
	mustPG(t, err)
	t.Cleanup(func() {
		if err := p.DeleteAccount(context.Background(), s.WorkspaceID(), sub); err != nil && !errors.Is(err, sql.ErrNoRows) {
			t.Error(err)
		}
	})
	return s, sub
}

func mustPG(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestPostgresIsolationAndAccountLifecycle(t *testing.T) {
	ctx := t.Context()
	p := pgDirectory(t)
	// Force reuse, including after failed FK checks and aborted transactions.
	p.pool.SetMaxOpenConns(1)
	a, sub := account(t, p)
	b, other := account(t, p)
	again, err := p.AppleWorkspace(ctx, sub)
	mustPG(t, err)
	if a.WorkspaceID() != again.WorkspaceID() || a.WorkspaceID() == b.WorkspaceID() {
		t.Fatal("account identity mismatch")
	}
	session, err := a.RegisterDevice(model.Device{Name: "Phone", Platform: "ios"})
	mustPG(t, err)
	if !session.Device.CanManage || !session.Device.IsAdmin {
		t.Fatal("missing management session")
	}
	agent, meta, err := a.CreateToken("Agent", "agent", nil)
	mustPG(t, err)
	for _, cred := range []string{session.Token, session.ManagementToken, agent} {
		id, err := p.TokenWorkspace(ctx, HashToken(cred))
		mustPG(t, err)
		if id != a.WorkspaceID() {
			t.Fatal("credential routed to wrong workspace")
		}
		foreign, err := b.FindToken(HashToken(cred))
		mustPG(t, err)
		if foreign != nil {
			t.Fatal("foreign credential visible")
		}
	}
	if err := b.RevokeDevice(session.Device.ID); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("foreign revoke: %v", err)
	}
	own, err := a.CreateProgram(CreateProgramData{Name: "Same name", Enabled: true, Triggers: []TriggerSpec{{Kind: "webhook", Enabled: true}}})
	mustPG(t, err)
	_, err = b.CreateProgram(CreateProgramData{Name: "Same name", Enabled: true})
	mustPG(t, err)
	if _, err = b.GetProgramDetail(own.ID); !errors.Is(err, ErrProgramNotFound) {
		t.Fatalf("foreign program: %v", err)
	}
	if _, _, err = b.EnqueueJob(EnqueueJobData{ProgramID: own.ID, IdempotencyKey: "key"}); err == nil {
		t.Fatal("cross-tenant job inserted")
	}
	key := own.Triggers[0].WebhookKey
	id, err := p.HookWorkspace(ctx, key)
	mustPG(t, err)
	if id != a.WorkspaceID() {
		t.Fatal("hook routed to wrong workspace")
	}
	if hook, err := b.FindWebhookTrigger(key); err != nil || hook != nil {
		t.Fatalf("hook visible to another account: %v", err)
	}

	// Even a query that completely omits its WHERE clause must fail closed.
	var rows int
	mustPG(t, p.pool.QueryRow("SELECT count(*) FROM programs").Scan(&rows))
	if rows != 0 {
		t.Fatal("workspace survived pool release")
	}
	if _, err = a.db.Exec("UPDATE programs SET workspace_id=?", b.WorkspaceID()); err == nil {
		t.Fatal("RLS accepted a foreign write")
	}
	if err = p.DeleteAccount(ctx, a.WorkspaceID(), other); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("wrong Apple subject deleted account")
	}
	mustPG(t, a.RevokeToken(meta.ID))
	mustPG(t, a.RevokeDevice(session.Device.ID))
	for _, raw := range []string{session.Token, session.ManagementToken, agent} {
		if _, err = p.TokenWorkspace(ctx, HashToken(raw)); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("revoked credential survived")
		}
	}
	mustPG(t, p.DeleteAccount(ctx, a.WorkspaceID(), sub))
	if _, err = p.Workspace(ctx, a.WorkspaceID()); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("deleted account still visible")
	}
	if _, err = p.HookWorkspace(ctx, key); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("hook survived deletion")
	}
	if _, err = a.RegisterDevice(model.Device{}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("stale store recreated a session")
	}
	programs, err := b.ListPrograms()
	mustPG(t, err)
	if len(programs) != 1 {
		t.Fatal("another tenant was modified")
	}
}

func TestPostgresProgramReadsDoNotWaitForAccountWriter(t *testing.T) {
	s, _ := account(t, pgDirectory(t))
	before, err := s.CreateProgram(CreateProgramData{
		Name: "before", Source: "original", Enabled: true,
		Triggers: []TriggerSpec{{Kind: "webhook", Enabled: true}},
	})
	mustPG(t, err)

	// Begin holds FOR NO KEY UPDATE on this account until both readers
	// finish. Change all three tables used to assemble a program detail.
	writer, err := s.db.Begin()
	mustPG(t, err)
	defer writer.Rollback()
	for _, query := range []string{
		"UPDATE programs SET name='after' WHERE id=?",
		"UPDATE program_versions SET source='replacement' WHERE program_id=?",
		"DELETE FROM triggers WHERE program_id=?",
	} {
		_, err = writer.Exec(query, before.ID)
		mustPG(t, err)
	}
	done := make(chan error, 2)
	go func() {
		got, err := s.ListPrograms()
		if err == nil && (len(got) != 1 || !reflect.DeepEqual(got[0], before.ProgramSummary)) {
			err = errors.New("ListPrograms did not return the committed program and triggers")
		}
		done <- err
	}()
	go func() {
		got, err := s.GetProgramDetail(before.ID)
		if err == nil && !reflect.DeepEqual(got, before) {
			err = errors.New("GetProgramDetail did not return the committed source and metadata")
		}
		done <- err
	}()
	deadline := time.After(2 * time.Second)
	for range 2 {
		select {
		case err := <-done:
			mustPG(t, err)
		case <-deadline:
			t.Fatal("a program reader blocked on the account writer")
		}
	}
	mustPG(t, writer.Commit())
	after, err := s.GetProgramDetail(before.ID)
	mustPG(t, err)
	if after.Name != "after" || after.Source != "replacement" || len(after.Triggers) != 0 {
		t.Fatal("a new transaction did not see the committed edit")
	}
}

func TestPostgresAutomationAndDelivery(t *testing.T) {
	p := pgDirectory(t)
	a, _ := account(t, p)
	b, _ := account(t, p)
	sess, err := a.RegisterDevice(model.Device{Name: "Phone", Platform: "ios"})
	mustPG(t, err)
	device := sess.Device.ID
	mustPG(t, a.UpdateDevicePushToken(device, "widget", "widget"))
	mustPG(t, a.UpdateDevicePushToken(device, "live_activity_start", "live"))
	slot := int64(100)
	task, err := a.CreateProgram(CreateProgramData{Name: "Schedule", Enabled: true,
		Permissions: model.Permissions{Secrets: []string{"api"}},
		Triggers: []TriggerSpec{
			{Kind: "interval", Enabled: true, NextRunAtMs: &slot, Config: map[string]any{"everySeconds": 300}},
			{Kind: "action", Enabled: true, Config: map[string]any{"actionId": "tap"}},
		}})
	mustPG(t, err)
	clicks, err := a.ActionTriggers(&task.ID, "tap")
	mustPG(t, err)
	if len(clicks) != 1 {
		t.Fatalf("action triggers: %d", len(clicks))
	}
	mustPG(t, a.SetSecret("api", "value"))
	mustPG(t, b.SetSecret("api", "different"))
	mustPG(t, a.GrantSecrets(task.ID, 1, []string{"api"}))
	checkDue := func(now int64, want bool) {
		t.Helper()
		ids, err := p.DueWorkspaces(t.Context(), now)
		mustPG(t, err)
		if slices.Contains(ids, a.WorkspaceID()) != want || slices.Contains(ids, b.WorkspaceID()) {
			t.Fatalf("unexpected workspaces for %d", now)
		}
	}
	checkDue(99, false)
	checkDue(100, true)
	due, err := a.DueScheduleTriggers(100)
	mustPG(t, err)
	if len(due) != 1 {
		t.Fatal("expected one trigger")
	}
	mustPG(t, a.AdvanceSchedule(EnqueueJobData{ProgramID: task.ID, TriggerID: &due[0].ID, Kind: "trigger", RunAtMs: 100, IdempotencyKey: "once"}, 100, 1000))
	jobs := claimJobs(t, a, 100, 1)
	def, err := a.LoadExecution(jobs[0])
	mustPG(t, err)
	v, ok, err := a.ProgramSecret(task.ID, def.VersionID, "api")
	if err != nil || !ok || v != "value" {
		t.Fatalf("credential lookup: %v", err)
	}
	key := "card"
	surface := model.Surface{ID: "s1", ProgramID: &task.ID, Key: &key, Status: "active", Cycle: 1, Version: 1,
		Presentations: []string{"widget", "live_activity"}, View: []byte("{}"), CreatedAt: model.FormatMs(100), UpdatedAt: model.FormatMs(100)}
	surface.CardID = key
	mustPG(t, a.CommitExecution(jobs[0], def.VersionID, StateChanges{"score": []byte("1")}, []SurfaceChange{{Surface: surface}}))
	state, err := a.StateList(task.ID, "s")
	mustPG(t, err)
	if string(state["score"]) != "1" {
		t.Fatal("state missing")
	}
	sf, err := a.PresentedSurface("s1")
	mustPG(t, err)
	if sf.Rule != "Every 300s" {
		t.Fatalf("missing schedule %q", sf.Rule)
	}
	_, err = a.UpsertLiveActivity(device, sf, "activity", "push")
	mustPG(t, err)
	pending, err := a.NextDelivery(101)
	mustPG(t, err)
	if pending == nil {
		t.Fatal("expected a pending delivery")
	}
	paused := true
	mustPG(t, a.SetCardPreferences(key, model.CardPatch{Paused: &paused}))
	mustPG(t, a.CompleteDelivery(*pending, 0))
	checkDue(101, true)
	for n := 0; n < 2; n++ {
		current, err := a.NextDelivery(101)
		mustPG(t, err)
		if current == nil || current.Sequence == pending.Sequence {
			t.Fatal("new notification erased by stale receipt")
		}
		mustPG(t, a.CompleteDelivery(*current, 0))
	}
	checkDue(101, false)
	_, err = a.DeleteProgram(task.ID)
	mustPG(t, err)
}

func TestPostgresRetentionKeepsLeasesReceiptsAndIdempotency(t *testing.T) {
	p := pgDirectory(t)
	a, _ := account(t, p)
	sess, err := a.RegisterDevice(model.Device{Name: "Phone", Platform: "ios"})
	mustPG(t, err)
	task, err := a.CreateProgram(CreateProgramData{Name: "retention", Enabled: true, Triggers: []TriggerSpec{{Kind: "action", Enabled: true}}})
	mustPG(t, err)
	action := EnqueueJobData{ProgramID: task.ID, TriggerID: &task.Triggers[0].ID, Kind: "action", IdempotencyKey: "action", RunAtMs: 100}
	actionID, _, err := a.EnqueueJob(action)
	mustPG(t, err)
	mustPG(t, a.SkipAttempt(claimJobs(t, a, 100, 1)[0], "finished"))
	finished := queueTestJob(t, a, task.ID)
	mustPG(t, a.SkipAttempt(claimJobs(t, a, 100, 1)[0], "finished"))
	running := queueTestJob(t, a, task.ID)
	pending := queueTestJob(t, a, task.ID)
	claimJobs(t, a, 100, 1)
	sf := model.Surface{ID: "surface", Status: "active", Cycle: 1, Version: 1, View: []byte("{}"), Presentations: []string{"widget"}, CreatedAt: model.FormatMs(1), UpdatedAt: model.FormatMs(1)}
	mustPG(t, a.CommitSurfaces([]SurfaceChange{{Surface: sf}}))
	for _, kind := range []string{"liveactivity_start", "widget_push", "widget_push", "liveactivity_update"} {
		mustPG(t, a.RecordDelivery(sess.Device.ID, sf.ID, sf.Cycle, kind, "", "sent", "", 0))
	}
	mustPG(t, a.InsertEvent(&model.Event{Type: "old"}))
	for _, stmt := range []string{
		"UPDATE jobs SET updated_at=5",
		"UPDATE events SET created_at=5",
		"UPDATE delivery_logs SET created_at=5",
	} {
		_, err = a.db.Exec(stmt)
		mustPG(t, err)
	}
	_, err = a.db.Exec("UPDATE jobs SET updated_at=? WHERE id=?", time.Now().Add(-15*24*time.Hour).UnixMilli(), actionID)
	mustPG(t, err)
	mustPG(t, a.InsertEvent(&model.Event{Type: "recent"}))
	cutoff := time.Now().Add(-3 * 24 * time.Hour).UnixMilli()
	mustPG(t, p.Prune(t.Context(), cutoff))
	for _, id := range []string{running, pending} {
		if j, err := a.GetJob(id); err != nil || j == nil {
			t.Fatalf("live job missing: %v", err)
		}
	}
	if j, err := a.GetJob(finished); err != nil || j != nil {
		t.Fatalf("terminal job not removed: %v", err)
	}
	id, created, err := a.EnqueueJob(action)
	if err != nil || created || id != actionID {
		t.Fatal("action replayed after pruning")
	}
	events, err := a.ListEvents(model.EventFilter{})
	if err != nil || len(events) != 1 || events[0].Type != "recent" {
		t.Fatalf("events: %+v %v", events, err)
	}
	started, err := a.Started(sess.Device.ID, sf.ID, 1)
	if err != nil || !started {
		t.Fatalf("lost current live activity receipt: %v", err)
	}
	var kept int
	mustPG(t, a.db.QueryRow("SELECT COUNT(*) FROM delivery_logs").Scan(&kept))
	if kept != 2 {
		t.Fatalf("expected one receipt per channel, got %d", kept)
	}
	_, err = a.db.Exec("UPDATE jobs SET updated_at=? WHERE id=?", time.Now().Add(-31*24*time.Hour).UnixMilli(), actionID)
	mustPG(t, err)
	_, err = a.db.Exec(`INSERT INTO events(id,type,created_at)
        SELECT 'event-'||n,'program.log',?::bigint+n FROM generate_series(1,?::integer) n`, model.NowMs(), maxHistoryRows+1)
	mustPG(t, err)
	mustPG(t, a.pruneHistory(t.Context(), cutoff))
	if j, err := a.GetJob(actionID); err != nil || j != nil {
		t.Fatalf("stale action idempotency record retained: %v", err)
	}
	mustPG(t, a.db.QueryRow("SELECT COUNT(*) FROM events").Scan(&kept))
	if kept != maxHistoryRows {
		t.Fatalf("event backlog retained: %d", kept)
	}
}

func TestPostgresPushTransferDoesNotRevokeSession(t *testing.T) {
	p := pgDirectory(t)
	a, _ := account(t, p)
	b, _ := account(t, p)
	register := func(db *Store) (*model.Pairing, *model.Surface) {
		session, err := db.RegisterDevice(model.Device{Name: "Phone", Platform: "ios"})
		mustPG(t, err)
		sf := model.Surface{ID: NewID("sf"), Status: "active", Cycle: 1, Version: 1, Presentations: []string{"widget", "live_activity"}, View: []byte("{}"), CreatedAt: model.FormatMs(100), UpdatedAt: model.FormatMs(100)}
		mustPG(t, db.CommitSurfaces([]SurfaceChange{{Surface: sf}}))
		return session, &sf
	}
	original, oldSurface := register(a)
	replacement, newSurface := register(b)
	oldID, newID := original.Device.ID, replacement.Device.ID
	token := NewID("app")
	mustPG(t, a.UpdateDevicePushToken(oldID, "app", token))
	mustPG(t, a.UpdateDevicePushToken(oldID, "widget", NewID("widget")))
	mustPG(t, a.UpdateDevicePushToken(oldID, "live_activity_start", NewID("start")))
	_, err := a.UpsertLiveActivity(oldID, oldSurface, "activity", NewID("update"))
	mustPG(t, err)
	mustPG(t, b.UpdateDevicePushToken(newID, "app", token+"0"))
	if app, _, _, err := a.DevicePushTokens(oldID); err != nil || app != token {
		t.Fatalf("partial match affected unrelated installation: %v", err)
	}
	mustPG(t, b.UpdateDevicePushToken(newID, "app", token))
	if app, widget, start, err := a.DevicePushTokens(oldID); err != nil || app != "" || widget != "" || start != "" {
		t.Fatalf("old installation still routed: %v", err)
	}
	if app, _, _, err := b.DevicePushTokens(newID); err != nil || app != token {
		t.Fatalf("new installation not routed: %v", err)
	}
	if records, err := a.ActiveLiveActivitiesForSurface(oldSurface.ID); err != nil || len(records) != 0 {
		t.Fatal("old activity can still be updated")
	}
	if work, err := a.NextDelivery(model.NowMs()); err != nil || work != nil {
		t.Fatal("old queue was not cleared")
	}
	// An activity can re-register before the installation's app token arrives.
	update := NewID("update")
	_, err = a.UpsertLiveActivity(oldID, oldSurface, "next", update)
	mustPG(t, err)
	_, err = b.UpsertLiveActivity(newID, newSurface, "new", update)
	mustPG(t, err)
	if records, err := a.ActiveLiveActivitiesForSurface(oldSurface.ID); err != nil || len(records) != 0 {
		t.Fatal("activity token still routed to two accounts")
	}
	if id, err := p.TokenWorkspace(t.Context(), HashToken(original.ManagementToken)); err != nil || id != a.WorkspaceID() {
		t.Fatal("a push token changed management authority")
	}
}

func TestPostgresCompetingPushOwners(t *testing.T) {
	p := pgDirectory(t)
	a, _ := account(t, p)
	b, _ := account(t, p)
	sessions := make(map[*Store]string)
	for _, db := range []*Store{a, b} {
		session, err := db.RegisterDevice(model.Device{Name: "Phone", Platform: "ios"})
		mustPG(t, err)
		sessions[db] = session.Device.ID
	}
	token := NewID("start")
	start := make(chan struct{})
	done := make(chan error, 2)
	for db, id := range sessions {
		go func() {
			<-start
			done <- db.UpdateDevicePushToken(id, "live_activity_start", token)
		}()
	}
	close(start)
	mustPG(t, <-done)
	mustPG(t, <-done)
	owners := 0
	for db, id := range sessions {
		_, _, route, err := db.DevicePushTokens(id)
		mustPG(t, err)
		if route == token {
			owners++
		}
	}
	if owners != 1 {
		t.Fatalf("found %d owners after concurrent registration", owners)
	}
}
