package store

import (
	"encoding/json"
	"github.com/orbipin/orbipin/server/internal/model"
	"os"
	"strings"
	"testing"
	"time"
)

func TestProductCohortsAndResourceShares(t *testing.T) {
	p := productRollup{counts: counts{}, now: 101 * dayMS, day: 100, start: 20 * dayMS, durations: map[string][]int64{}}
	for i, account := range []accountUsage{
		{Login: 93*dayMS + 1, Days: map[int64]counts{100: {"action": 4, "automated": 1}, 92: {"automated": 0}}, First: counts{"create_agent": 93*dayMS + 2, "agent_output": 93*dayMS + 4}},
		{Login: 93*dayMS + 2, Days: map[int64]counts{100: {"job_timer": 200, "automated": 100}, 93: {"agent_issued": 1}}},
		{Login: 94 * dayMS, Days: map[int64]counts{100: {"job_manual": 2}}},
		{Login: 70 * dayMS, Days: map[int64]counts{70: {"create_example": 1}, 80: {"edit": 1}, 100: {"manual_run": 1}}},
		{Login: 10 * dayMS, Days: map[int64]counts{90: {"action": 1}, 100: {"job_failed": 1, "delivery_failed": 2}}},
	} {
		account.Stock = counts{"attempts": 2, "script_ms": int64(i+1) * 100, "active_cards": int64(i)}
		p.include(account)
	}
	got := p.finish()
	for k, want := range (counts{"dau": 2, "wau": 2, "mau": 4, "returning": 1, "lost": 2, "auto_week": 2, "active_and_auto": 1,
		"d7_base": 2, "d7_active": 1, "d7_auto": 2, "d7_eligible": 3, "d7_retained": 1, "d30_eligible": 1, "d30_retained": 1,
		"tracked": 4, "agent_ready": 1, "agent_ready_output": 1, "script_ms": 1500, "top_script_ms": 500, "resource_accounts": 5,
		"affected": 1, "active_cards_4_5": 1, "active_cards_0": 1}) {
		if got[k] != want {
			t.Errorf("%s = %d, want %d", k, got[k], want)
		}
	}
}

func TestProductHistoryPrivacy(t *testing.T) {
	db := pgDirectory(t)
	st, sub := account(t, db)
	other, _ := account(t, db)
	_, err := st.RegisterDevice(model.Device{Platform: "ios", Model: "iPhone", OSVersion: "18.6", Name: "private device"})
	mustPG(t, err)
	_, err = st.RegisterDevice(model.Device{Platform: "ipados", Model: "iPad", OSVersion: "arbitrary text", Name: "private device"})
	mustPG(t, err)
	p, err := st.CreateProgram(CreateProgramData{Name: "private title", Enabled: true, CreationPath: "agent", Source: "private code"})
	mustPG(t, err)
	_, _, err = st.EnqueueJob(EnqueueJobData{Kind: "webhook", ProgramID: p.ID, IdempotencyKey: NewID("request"), RunAtMs: 100})
	mustPG(t, err)
	job := claimJobs(t, st, 100, 1)[0]
	def, err := st.LoadExecution(job)
	mustPG(t, err)
	first := time.Now().UTC().Add(-time.Minute).UnixMilli()
	_, err = st.db.Exec("UPDATE devices SET created_at=?", first-1000)
	mustPG(t, err)
	sf := model.Surface{ID: NewID("s"), ProgramID: &p.ID, Status: "active", Title: "private title",
		Version: 1, CreatedAt: model.FormatMs(first), UpdatedAt: model.FormatMs(first), Presentations: []string{"widget"}, View: json.RawMessage(`{"version":2}`)}
	sf.CardID = NewID("c")
	changes := []SurfaceChange{{Surface: sf}}
	sf.ID = NewID("s")
	changes = append(changes, SurfaceChange{Surface: sf})
	mustPG(t, st.CommitExecution(job, def.VersionID, nil, changes))
	// A stale retry must never create another successful output.
	if st.CommitExecution(job, def.VersionID, nil, changes) == nil {
		t.Fatal("stale attempt")
	}
	for _, k := range []string{"automated", "agent_output", "agent_run", "job_webhook"} {
		var n int
		mustPG(t, st.db.QueryRow("SELECT sum(n) FROM product_days WHERE kind=?", k).Scan(&n))
		if n != 1 {
			t.Fatal("duplicate or missing measurement", k)
		}
	}
	read := func() Stats {
		r, err := ReadStats(t.Context(), os.Getenv("ORBIPIN_TEST_POSTGRES"), false)
		mustPG(t, err)
		bytes, err := json.Marshal(r)
		mustPG(t, err)
		for _, term := range []string{p.ID, st.WorkspaceID(), sub, "private title", "arbitrary text", "private code", "private device"} {
			if strings.Contains(string(bytes), term) {
				t.Fatal("private input in aggregate")
			}
		}
		return r
	}
	r := read()
	if r.Product["active_cards_1"] < 1 || r.Product["multi_device"] < 1 || r.Product["os_ios_18"] < 1 {
		t.Fatal("invalid inventory")
	}
	_, err = st.DeleteProgram(p.ID)
	mustPG(t, err)
	var ms int64
	mustPG(t, st.db.QueryRow("SELECT first_ms FROM product_first WHERE kind='card'").Scan(&ms))
	if ms != first {
		t.Fatal("lost activation time")
	}
	var n int
	mustPG(t, st.db.QueryRow("SELECT sum(n) FROM product_days WHERE kind='card_deleted'").Scan(&n))
	if n != 1 {
		t.Fatal("deleted layouts counted twice")
	}
	for _, s := range []string{"product_days", "product_first"} {
		mustPG(t, other.db.QueryRow("SELECT count(*) FROM "+s).Scan(&n))
		if n != 0 {
			t.Fatal("cross-tenant access")
		}
	}
	_, err = st.db.Exec("SELECT orbipin_measure('manual_run',?)", first-70*dayMS)
	mustPG(t, err)
	mustPG(t, st.pruneHistory(t.Context(), first-3*dayMS))
	mustPG(t, st.db.QueryRow("SELECT count(*) FROM product_days WHERE kind='manual_run'").Scan(&n))
	if n != 0 {
		t.Fatal("stale metric")
	}
	mustPG(t, db.DeleteAccount(t.Context(), st.WorkspaceID(), sub))
	if read().Accounts.SignedIn != r.Accounts.SignedIn-1 {
		t.Fatal("deleted account retained")
	}
}
