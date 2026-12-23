package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

var (
	ErrProgramNotFound = errors.New("program not found")
	ErrNameTaken       = errors.New("program name already exists")
)

type CreateProgramData struct {
	CreationPath string // server-assigned, never read from ProgramInput
	Metadata     model.ProgramMetadata
	Name         string
	Source       string
	Permissions  model.Permissions
	Triggers     []TriggerSpec
	Enabled      bool
}

type UpdateProgramData struct {
	DisplayName       *string
	Symbol            *string
	Behaviors         *[]string
	Actions           *map[string]string
	ExpectedUpdatedAt *int64
	Name              *string
	Source            *string
	Permissions       *model.Permissions
	Triggers          *[]TriggerSpec
	Enabled           *bool
}

// ApplyMetadata only touches fields sent by the caller. Map and array
// values replace a group, so dropped actions cannot linger across edits.
func (d UpdateProgramData) ApplyMetadata(m model.ProgramMetadata) model.ProgramMetadata {
	if d.DisplayName != nil {
		m.DisplayName = strings.TrimSpace(*d.DisplayName)
	}
	if d.Symbol != nil {
		m.Symbol = *d.Symbol
	}
	if d.Behaviors != nil {
		m.Behaviors = *d.Behaviors
	}
	if d.Actions != nil {
		m.Actions = *d.Actions
	}
	return m
}

func (s *Store) CreateProgram(d CreateProgramData) (*model.ProgramDetail, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	id := NewID("prg")
	if err := tx.insertProgram(id, NewID("prv"), d); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetProgramDetail(id)
}

func (tx *transaction) insertProgram(id, versionID string, d CreateProgramData) error {
	now := model.NowMs()
	permsJSON, _ := json.Marshal(d.Permissions.Normalize())
	metaJSON, _ := json.Marshal(d.Metadata)
	columns, args := "id,name,enabled,permissions,created_at,updated_at,metadata", "?,?,?,?,?,?,?"
	values := []any{id, d.Name, boolInt(d.Enabled), string(permsJSON), now, now, string(metaJSON)}
	if tx.db.scope != "" && d.CreationPath != "" {
		columns += ",creation_path"
		args += ",?"
		values = append(values, d.CreationPath)
	}
	if _, err := tx.Exec("INSERT INTO programs("+columns+") VALUES("+args+")", values...); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return ErrNameTaken
		}
		return err
	}
	if _, err := tx.Exec(`INSERT INTO program_versions(id, program_id, version, source, permissions, created_at) VALUES(?, ?, 1, ?, ?, ?)`,
		versionID, id, d.Source, string(permsJSON), now); err != nil {
		return err
	}
	if tx.db.scope != "" && len(d.Triggers) > MaxTriggers {
		return ErrTriggerLimit
	}
	for _, spec := range d.Triggers {
		if err := insertTrigger(tx, id, spec, now); err != nil {
			return err
		}
	}
	if err := tx.checkProgramLimits(id, true); err != nil {
		return err
	}
	return nil
}

func (s *Store) UpdateProgram(id string, d UpdateProgramData) (*model.ProgramDetail, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var name, source, permsJSON, metadataJSON string
	var enabled bool
	var version int
	var updated int64
	err = tx.QueryRow(`SELECT p.name,p.enabled,v.permissions,v.version,v.source,p.updated_at,p.metadata
        FROM programs p JOIN program_versions v ON v.program_id=p.id
        WHERE p.id=? ORDER BY v.version DESC LIMIT 1`, id).Scan(&name, &enabled, &permsJSON, &version, &source, &updated, &metadataJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProgramNotFound
	}
	if err != nil {
		return nil, err
	}

	if d.ExpectedUpdatedAt != nil && *d.ExpectedUpdatedAt != updated {
		return nil, ErrProgramChanged
	}
	previousEnabled := enabled
	if d.Name != nil {
		name = *d.Name
	}
	if d.Enabled != nil {
		enabled = *d.Enabled
	}

	// Version IDs bind both compiled code and explicit secret grants. A
	// metadata-only edit (including reordered permissions) keeps the version.
	var metadata model.ProgramMetadata
	if err := json.Unmarshal([]byte(metadataJSON), &metadata); err != nil {
		return nil, err
	}
	changed := false
	if d.Source != nil && *d.Source != source {
		source = *d.Source
		changed = true
		// A replacement script may behave differently even if the caller
		// does not know about descriptions. Retain its identity only.
		metadata.Behaviors, metadata.Actions = nil, nil
	}
	nextMetadata, _ := json.Marshal(d.ApplyMetadata(metadata))
	if d.Permissions != nil {
		var current model.Permissions
		if err := json.Unmarshal([]byte(permsJSON), &current); err != nil {
			return nil, err
		}
		next := d.Permissions.Normalize()
		if !permissionsEqual(next, current) {
			raw, err := json.Marshal(next)
			if err != nil {
				return nil, err
			}
			permsJSON = string(raw)
			changed = true
		}
	}

	// Strictly monotonic even when two edits land in one millisecond.
	now := max(model.NowMs(), updated+1)
	if err := tx.changeWidgets(func() error {
		_, err := tx.Exec(`UPDATE programs SET name=?,enabled=?,permissions=?,updated_at=?,metadata=? WHERE id=?`, name, boolInt(enabled), permsJSON, now, string(nextMetadata), id)
		return err
	}); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, ErrNameTaken
		}
		return nil, err
	}
	if changed {
		// Preserve the latest row from installations that still contain old
		// revisions. Rotate its identity so workers and pending alerts cannot
		// act on the previous source. A grant must never follow that change.
		if _, err := tx.Exec("DELETE FROM secret_grants WHERE program_id=?", id); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(`UPDATE program_versions SET id=?,version=version+1,source=?,permissions=?,created_at=?
            WHERE program_id=? AND version=?`, NewID("prv"), source, permsJSON, now, id, version); err != nil {
			return nil, err
		}
	}
	if d.Triggers != nil {
		if s.hosted && len(*d.Triggers) > MaxTriggers {
			return nil, ErrTriggerLimit
		}
		if err := reconcileTriggers(tx, id, *d.Triggers, now); err != nil {
			return nil, err
		}
		if err := tx.checkProgramLimits(id, false); err != nil {
			return nil, err
		}
	}
	if changed || !enabled {
		if err := tx.invalidateProgramRequests(id); err != nil {
			return nil, err
		}
	}
	if changed || !enabled || d.Triggers != nil {
		if err := tx.invalidateNotificationActions(id, changed || !enabled); err != nil {
			return nil, err
		}
	}
	if previousEnabled != enabled {
		if err := queueProgramChange(tx, id, enabled); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetProgramDetail(id)
}

func permissionsEqual(a, b model.Permissions) bool {
	a, b = a.Normalize(), b.Normalize()
	slices.Sort(a.HTTP)
	slices.Sort(b.HTTP)
	slices.Sort(a.Secrets)
	slices.Sort(b.Secrets)
	return a.State == b.State && a.Surfaces == b.Surfaces && a.Notifications == b.Notifications && a.Requests == b.Requests &&
		slices.Equal(a.HTTP, b.HTTP) && slices.Equal(a.Secrets, b.Secrets)
}

func (s *Store) ProgramEnabled(id string) (bool, error) {
	var enabled bool
	err := s.db.QueryRow("SELECT enabled FROM programs WHERE id=?", id).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrProgramNotFound
	}
	return enabled, err
}

const summaryQuery = `SELECT p.id,p.name,p.enabled,p.permissions,p.created_at,p.updated_at,p.metadata,
    (SELECT MAX(version) FROM program_versions WHERE program_id=p.id)
    FROM programs p`

func scanProgram(row rowScanner) (model.ProgramSummary, error) {
	var p model.ProgramSummary
	var raw, metadata string
	var created, updated int64
	if err := row.Scan(&p.ID, &p.Name, &p.Enabled, &raw, &created, &updated, &metadata, &p.LatestVersion); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(raw), &p.Permissions); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(metadata), &p.ProgramMetadata); err != nil {
		return p, err
	}
	p.Triggers = []model.Trigger{}
	p.CreatedAt = model.FormatMs(created)
	p.UpdatedAt = model.FormatMs(updated)
	return p, nil
}

func (s *Store) ListPrograms() ([]model.ProgramSummary, error) {
	tx, err := s.db.begin(false)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(summaryQuery + ` ORDER BY p.created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	programs := []model.ProgramSummary{}
	positions := map[string]int{}
	for rows.Next() {
		p, err := scanProgram(rows)
		if err != nil {
			return nil, err
		}
		positions[p.ID] = len(programs)
		programs = append(programs, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	triggers, err := readTriggers(tx.Query(`SELECT ` + triggerColumns + ` FROM triggers t ORDER BY t.created_at,t.id`))
	if err != nil {
		return nil, err
	}
	for _, trigger := range triggers {
		i, ok := positions[trigger.ProgramID]
		if !ok {
			return nil, ErrProgramNotFound
		}
		programs[i].Triggers = append(programs[i].Triggers, trigger)
	}
	return programs, nil
}

func (s *Store) GetProgramDetail(id string) (*model.ProgramDetail, error) {
	tx, err := s.db.begin(false)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	summary, err := scanProgram(tx.QueryRow(summaryQuery+` WHERE p.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrProgramNotFound
	}
	if err != nil {
		return nil, err
	}
	summary.Triggers, err = listTriggers(tx, id)
	if err != nil {
		return nil, err
	}
	p := model.ProgramDetail{ProgramSummary: summary}
	if err := tx.QueryRow("SELECT source FROM program_versions WHERE program_id=? AND version=?", id, summary.LatestVersion).Scan(&p.Source); err != nil {
		return nil, err
	}
	return &p, nil
}
