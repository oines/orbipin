package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

type TriggerSpec struct {
	Kind        string
	Config      map[string]any
	Enabled     bool
	NextRunAtMs *int64
}

func triggerConfigJSON(cfg map[string]any) string {
	if cfg == nil {
		return "{}"
	}
	if expr, ok := cfg["expr"].(string); ok {
		cfg = map[string]any{"expr": strings.Join(strings.Fields(expr), " ")}
	}
	b, _ := json.Marshal(cfg)
	return string(b)
}

func insertTrigger(tx *transaction, programID string, spec TriggerSpec, now int64) error {
	var key any
	if spec.Kind == "webhook" {
		var value [18]byte
		if _, err := rand.Read(value[:]); err != nil {
			return err
		}
		key = base64.RawURLEncoding.EncodeToString(value[:])
	}
	_, err := tx.Exec(`INSERT INTO triggers(id, program_id, kind, config, enabled, webhook_key, next_run_at, created_at)
        VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, NewID("trg"), programID, spec.Kind, triggerConfigJSON(spec.Config), boolInt(spec.Enabled), key, spec.NextRunAtMs, now)
	return err
}

// A trigger's stable identity is its kind and normalized configuration. Preserve
// the stored schedule, generated URL and id even when a client resends the list
// in another order. Repeated identical hooks are matched one-for-one.
func reconcileTriggers(tx *transaction, programID string, desired []TriggerSpec, now int64) error {
	current, err := listTriggers(tx, programID)
	if err != nil {
		return err
	}
	type identity struct {
		kind, config string
		enabled      bool
	}
	existing := make(map[identity][]string, len(current))
	for _, trigger := range current {
		key := identity{trigger.Kind, triggerConfigJSON(trigger.Config), trigger.Enabled}
		existing[key] = append(existing[key], trigger.ID)
	}
	for _, spec := range desired {
		key := identity{spec.Kind, triggerConfigJSON(spec.Config), spec.Enabled}
		if ids := existing[key]; len(ids) > 0 {
			existing[key] = ids[1:]
			continue
		}
		if err := insertTrigger(tx, programID, spec, now); err != nil {
			return err
		}
	}
	// Removing a trigger prevents new firings. Queued surface taps also
	// verify that their original trigger still exists before they run.
	for _, ids := range existing {
		for _, id := range ids {
			if _, err := tx.Exec("DELETE FROM triggers WHERE program_id = ? AND id = ?", programID, id); err != nil {
				return err
			}
		}
	}
	return nil
}

const triggerColumns = `t.id,t.program_id,t.kind,t.config,t.enabled,t.webhook_key,t.next_run_at`

func scanTrigger(row rowScanner) (model.Trigger, error) {
	var t model.Trigger
	var cfg string
	var key sql.NullString
	var next sql.NullInt64
	if err := row.Scan(&t.ID, &t.ProgramID, &t.Kind, &cfg, &t.Enabled, &key, &next); err != nil {
		return t, err
	}
	if err := json.Unmarshal([]byte(cfg), &t.Config); err != nil {
		return t, err
	}
	t.WebhookKey = key.String
	t.NextRunAtMs = nullInt(next)
	t.NextRunAt = model.FormatMsPtr(t.NextRunAtMs)
	return t, nil
}

type triggerRows interface {
	rowScanner
	Next() bool
	Err() error
	Close() error
}

func readTriggers(rows triggerRows, err error) ([]model.Trigger, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Trigger{}
	for rows.Next() {
		t, err := scanTrigger(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func listTriggers(tx *transaction, programID string) ([]model.Trigger, error) {
	return readTriggers(tx.Query(`SELECT `+triggerColumns+` FROM triggers t WHERE t.program_id=? ORDER BY t.created_at,t.id`, programID))
}

const enabledTriggers = `SELECT ` + triggerColumns + ` FROM triggers t JOIN programs p ON p.id=t.program_id WHERE t.enabled=1 AND p.enabled=1`

func (s *Store) DueScheduleTriggers(nowMs int64) ([]model.Trigger, error) {
	return readTriggers(s.db.Query(enabledTriggers+`
        AND t.kind IN ('interval','cron') AND t.next_run_at <= ?
        ORDER BY t.next_run_at ASC LIMIT 100`, nowMs))
}

func (s *Store) FindWebhookTrigger(key string) (*model.Trigger, error) {
	t, err := scanTrigger(s.db.QueryRow(enabledTriggers+` AND t.kind='webhook' AND t.webhook_key=?`, key))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.ProgramEnabled = true
	return &t, nil
}

func (s *Store) ActionTriggers(programID *string, actionID string) ([]model.Trigger, error) {
	q := enabledTriggers + ` AND t.kind='action' AND (t.config ->> 'actionId')=?`
	args := []any{actionID}
	if programID != nil {
		q += ` AND t.program_id=?`
		args = append(args, *programID)
	}
	return readTriggers(s.db.Query(q+" ORDER BY t.created_at", args...))
}
