package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

var (
	ErrSurfaceNotFound = errors.New("surface not found")
)

const surfaceCols = `id, program_id, key, title, presentations, view, status, version, created_at, updated_at, ended_at, expires_at, card_id, card_key, card_title, card_symbol, cycle, local_widget`

// Reuse the existing column without migrating or executing a legacy
// definition. Only a tagged record opts into the pure v2 script runtime.
const scriptFormat = "surface-script-v2"

type storedScript struct {
	Format string          `json:"format"`
	Script string          `json:"script"`
	Data   json.RawMessage `json:"data"`
}

func scanSurface(row rowScanner) (*model.Surface, error) {
	var sf model.Surface
	var pid, key sql.NullString
	var presentations, viewJSON, local string
	var created, updated, ended, expires sql.NullInt64
	if err := row.Scan(&sf.ID, &pid, &key, &sf.Title, &presentations, &viewJSON, &sf.Status, &sf.Version, &created, &updated, &ended, &expires, &sf.CardID, &sf.CardKey, &sf.CardTitle, &sf.CardSymbol, &sf.Cycle, &local); err != nil {
		return nil, err
	}
	if pid.Valid {
		sf.ProgramID = &pid.String
	}
	sf.Removed = sf.Status == "removed"
	if key.Valid {
		sf.Key = &key.String
	}
	_ = json.Unmarshal([]byte(presentations), &sf.Presentations)
	if sf.Presentations == nil {
		sf.Presentations = []string{"widget"}
	}
	sf.View = json.RawMessage(viewJSON)
	if local != "" {
		var script storedScript
		if err := json.Unmarshal([]byte(local), &script); err != nil {
			return nil, err
		}
		if script.Format == scriptFormat {
			sf.Script, sf.Data = script.Script, script.Data
		} else {
			sf.LegacyWidget = true
		}
	}
	sf.CreatedAt = model.FormatMs(created.Int64)
	sf.UpdatedAt = model.FormatMs(updated.Int64)
	if ended.Valid {
		sf.EndedAt = model.FormatMs(ended.Int64)
	}
	if expires.Valid {
		sf.ExpiresAt = model.FormatMs(expires.Int64)
	}
	return &sf, nil
}

func (s *Store) GetSurface(id string) (*model.Surface, error) {
	return s.GetSurfaceForWriter(id, "")
}

// A producer may still update an ID cached in its own script state. Let it
// recognize its empty tombstone without exposing it through the read APIs.
func (s *Store) GetSurfaceForWriter(id, owner string) (*model.Surface, error) {
	sf, err := scanSurface(s.db.QueryRow(`SELECT `+surfaceCols+` FROM surfaces WHERE id = ? AND status!='retiring'
		AND (status!='removed' OR program_id=?)`, id, owner))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSurfaceNotFound
	}
	return sf, err
}

func (s *Store) ListSurfaces(status string, limit int) ([]model.Surface, error) {
	return s.ListSurfacesFiltered(status, "", "", limit)
}

func (s *Store) ListSurfacesFiltered(status, cardID, programID string, limit int) ([]model.Surface, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	q := `SELECT ` + surfaceCols + ` FROM surfaces WHERE status NOT IN ('retiring','removed')`
	args := []any{}
	if status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	if cardID != "" {
		q += ` AND card_id = ?`
		args = append(args, cardID)
	}
	if programID != "" {
		q += ` AND program_id = ?`
		args = append(args, programID)
	}
	q += ` ORDER BY updated_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Surface{}
	for rows.Next() {
		sf, err := scanSurface(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sf)
	}
	return out, rows.Err()
}

func (s *Store) ActiveSurfaces(nowMs int64) ([]model.Surface, error) {
	rows, err := s.db.Query(`SELECT `+surfaceCols+` FROM surfaces WHERE status = 'active' AND (expires_at IS NULL OR expires_at > ?) ORDER BY updated_at DESC`, nowMs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Surface{}
	for rows.Next() {
		sf, err := scanSurface(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sf)
	}
	return out, rows.Err()
}

// ActiveSurfacesForProgram returns active surfaces owned by a program.
func (s *Store) ActiveSurfacesForProgram(programID string) ([]model.Surface, error) {
	rows, err := s.db.Query(`SELECT `+surfaceCols+` FROM surfaces WHERE program_id = ? AND status = 'active' ORDER BY updated_at DESC`, programID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Surface{}
	for rows.Next() {
		sf, err := scanSurface(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sf)
	}
	return out, rows.Err()
}

// ExpireSurfaces ends all active surfaces whose expires_at has passed.
func (s *Store) ExpireSurfaces(nowMs int64) ([]model.Surface, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT `+surfaceCols+` FROM surfaces WHERE status = 'active' AND expires_at IS NOT NULL AND expires_at <= ?`, nowMs)
	if err != nil {
		return nil, err
	}
	var expired []model.Surface
	for rows.Next() {
		sf, err := scanSurface(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		expired = append(expired, *sf)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range expired {
		if _, err := tx.Exec(`UPDATE surfaces SET status = 'ended', ended_at = ?, updated_at = ?, version = version + 1 WHERE id = ?`, nowMs, nowMs, expired[i].ID); err != nil {
			return nil, err
		}
		expired[i].Status = "ended"
		expired[i].EndedAt = model.FormatMs(nowMs)
		expired[i].UpdatedAt = model.FormatMs(nowMs)
		expired[i].Version++
	}
	for _, sf := range expired {
		if err := QueueDelivery(tx, sf); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return expired, nil
}

// SurfaceChange is an optimistic, validated write. The same commit path is
// used by a direct HTTP operation and by a complete JS execution.
type SurfaceChange struct {
	Surface         model.Surface
	PreviousVersion int
}

var ErrSurfaceConflict = errors.New("surface changed before commit")

func (s *Store) FindSurface(programID *string, key string) (*model.Surface, error) {
	sf, err := scanSurface(s.db.QueryRow(`SELECT `+surfaceCols+` FROM surfaces WHERE program_id IS NOT DISTINCT FROM ? AND key=? ORDER BY created_at DESC LIMIT 1`, programID, key))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return sf, err
}

func (s *Store) CommitSurfaces(changes []SurfaceChange) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = ApplySurfaces(tx, changes); err != nil {
		return err
	}
	return tx.Commit()
}

func optionalTime(iso string) any {
	if iso == "" {
		return nil
	}
	n, _ := model.ParseTime(iso)
	return n
}

func ApplySurfaces(tx *transaction, changes []SurfaceChange) error {
	if len(changes) == 0 {
		return nil
	}
	// A deletion can race a running job, or a later run can publish a new
	// presentation with the deleted cardKey. Drop just that output before
	// checking quotas or optimistic versions so unrelated work can commit.
	var visible []SurfaceChange
	for i, change := range changes {
		sf := change.Surface
		if sf.ProgramID != nil {
			var removed bool
			if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM surfaces WHERE status='removed' AND program_id=?
				AND (id=? OR card_id=? OR key=?))`, sf.ProgramID, sf.ID, sf.CardID, sf.Key).Scan(&removed); err != nil {
				return err
			}
			if removed {
				changes[i].Surface.Removed = true
				if visible == nil {
					visible = append(make([]SurfaceChange, 0, len(changes)), changes[:i]...)
				}
				continue
			}
		}
		if visible != nil {
			visible = append(visible, change)
		}
	}
	if visible != nil {
		changes = visible
	}
	if len(changes) == 0 {
		return nil
	}
	if err := tx.checkSurfaceBudget(changes); err != nil {
		return err
	}
	return tx.changeWidgets(func() error { return tx.writeSurfaces(changes) })
}

func (tx *transaction) writeSurfaces(changes []SurfaceChange) error {
	for _, change := range changes {
		sf := change.Surface
		var local string
		if sf.LegacyWidget {
			return ErrSurfaceConflict
		}
		if sf.Script != "" {
			if sf.ProgramID != nil || len(sf.Presentations) != 1 || sf.Presentations[0] != "widget" {
				return ErrSurfaceConflict
			}
			// Escaping every '&' in an input URL could push a valid document
			// over its byte limit the next time the script is edited.
			var blob strings.Builder
			encoder := json.NewEncoder(&blob)
			encoder.SetEscapeHTML(false)
			if err := encoder.Encode(storedScript{Format: scriptFormat, Script: sf.Script, Data: sf.Data}); err != nil {
				return err
			}
			local = blob.String()
		}
		pres, err := json.Marshal(sf.Presentations)
		if err != nil {
			return err
		}
		if change.PreviousVersion == 0 {
			if sf.Key != nil {
				var exists bool
				if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM surfaces WHERE program_id IS NOT DISTINCT FROM ? AND key=?)", sf.ProgramID, sf.Key).Scan(&exists); err != nil {
					return err
				}
				if exists {
					return ErrSurfaceConflict
				}
			}
			_, err = tx.Exec(`INSERT INTO surfaces(`+surfaceCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				sf.ID, sf.ProgramID, sf.Key, sf.Title, string(pres), string(sf.View), sf.Status, sf.Version, optionalTime(sf.CreatedAt), optionalTime(sf.UpdatedAt), optionalTime(sf.EndedAt), optionalTime(sf.ExpiresAt), sf.CardID, sf.CardKey, sf.CardTitle, sf.CardSymbol, sf.Cycle, local)
		} else {
			res, updateErr := tx.Exec(`UPDATE surfaces SET title=?, presentations=?,view=?,status=?,version=?,updated_at=?,ended_at=?,expires_at=?,card_id=?,card_key=?,card_title=?,card_symbol=?,cycle=?,local_widget=?
    WHERE id=? AND version=? AND program_id IS NOT DISTINCT FROM ?`, sf.Title, string(pres), string(sf.View), sf.Status, sf.Version, optionalTime(sf.UpdatedAt), optionalTime(sf.EndedAt), optionalTime(sf.ExpiresAt), sf.CardID, sf.CardKey, sf.CardTitle, sf.CardSymbol, sf.Cycle, local, sf.ID, change.PreviousVersion, sf.ProgramID)
			if updateErr != nil {
				return updateErr
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return ErrSurfaceConflict
			}
		}
		if err != nil {
			return err
		}
		if err = QueueDelivery(tx, sf); err != nil {
			return err
		}
	}
	return nil
}
