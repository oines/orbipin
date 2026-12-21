package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/orbipin/orbipin/server/internal/model"
)

var (
	ErrCardPaused     = errors.New("card is paused")
	ErrExampleChanged = errors.New("example changed before its first run")
)

const exampleRun = "example:"

type ExampleInstallation struct {
	ProgramID string
	JobID     string
	Created   bool
}

// InstallExample shares the normal program and job limits. The account lock
// spans both writes. A second tap sees either a pending job or its published
// card, including after a server restart.
func (s *Store) InstallExample(d CreateProgramData, alternateSource string, now int64) (ExampleInstallation, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return ExampleInstallation{}, err
	}
	defer tx.Rollback()
	var result ExampleInstallation
	var versionID, source, rawPermissions string
	var enabled bool
	var version int
	err = tx.QueryRow(`SELECT p.id,p.enabled,v.id,v.version,v.source,v.permissions
 FROM programs p JOIN program_versions v ON v.program_id=p.id WHERE p.name=?
 ORDER BY v.version DESC LIMIT 1`, d.Name).Scan(&result.ProgramID, &enabled, &versionID, &version, &source, &rawPermissions)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		// Every starter creates one widget. Fail early on known capacity limits.
		// Normal execution checks final usage again before publishing.
		if err := tx.checkAdditionalSurfaces(1); err != nil {
			return ExampleInstallation{}, err
		}
		if policy := tx.db.widgetPolicy; policy.Restricted() {
			used, err := tx.widgetCount(now)
			if err != nil {
				return ExampleInstallation{}, err
			}
			if err := policy.CheckChange(tx.db.scope, used, used+1); err != nil {
				return ExampleInstallation{}, err
			}
		}
		result.Created = true
		d.CreationPath = "example"
		result.ProgramID, versionID = NewID("prg"), NewID("prv")
		if err := tx.insertProgram(result.ProgramID, versionID, d); err != nil {
			return ExampleInstallation{}, err
		}
	case err != nil:
		return ExampleInstallation{}, err
	default:
		// A matching name alone never authorizes running an existing program.
		var permissions model.Permissions
		if version != 1 || (source != d.Source && source != alternateSource) ||
			json.Unmarshal([]byte(rawPermissions), &permissions) != nil || !permissionsEqual(permissions, d.Permissions) {
			return ExampleInstallation{}, ErrNameTaken
		}
		if !enabled {
			return ExampleInstallation{}, ErrProgramDisabled
		}
		triggers, err := listTriggers(tx, result.ProgramID)
		if err != nil {
			return ExampleInstallation{}, err
		}
		if !sameTriggers(triggers, d.Triggers) {
			return ExampleInstallation{}, ErrNameTaken
		}
		active, err := tx.exampleActive(result.ProgramID, now)
		if err != nil {
			return ExampleInstallation{}, err
		}
		if active {
			return result, nil
		}
		err = tx.QueryRow(`SELECT id FROM jobs WHERE program_id=? AND kind='manual'
        AND status IN ('pending','running') ORDER BY rowid LIMIT 1`, result.ProgramID).Scan(&result.JobID)
		if err == nil {
			return result, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return ExampleInstallation{}, err
		}
	}
	result.JobID, _, err = enqueueJob(tx, EnqueueJobData{
		ProgramID: result.ProgramID, Kind: "manual", RunAtMs: now,
		IdempotencyKey: exampleRun + versionID + ":" + NewID("req"),
	})
	if err != nil {
		return ExampleInstallation{}, err
	}
	return result, tx.Commit()
}

func sameTriggers(stored []model.Trigger, templates []TriggerSpec) bool {
	if len(stored) != len(templates) {
		return false
	}
	for _, spec := range templates {
		i := slices.IndexFunc(stored, func(t model.Trigger) bool {
			return t.Kind == spec.Kind && t.Enabled == spec.Enabled && triggerConfigJSON(t.Config) == triggerConfigJSON(spec.Config)
		})
		if i < 0 {
			return false
		}
		stored = slices.Delete(stored, i, i+1)
	}
	return true
}

// Preferences survive expiration. Preserve them even when the user taps
// the example again after the last timer has finished.
func (tx *transaction) exampleActive(programID string, now int64) (bool, error) {
	var active, removed, paused bool
	err := tx.QueryRow(`SELECT count(*) FILTER (WHERE s.status='active' AND (s.expires_at IS NULL OR s.expires_at>?))>0,
 coalesce(max(c.removed),0),coalesce(max(c.paused),0)
 FROM surfaces s LEFT JOIN card_preferences c ON c.card_id=s.card_id
 WHERE s.program_id=?`, now, programID).Scan(&active, &removed, &paused)
	switch {
	case err != nil:
		return false, err
	case removed:
		return false, ErrNameTaken
	case paused:
		return false, ErrCardPaused
	}
	return active, nil
}
