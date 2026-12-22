package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

var ErrEventTargetDeleted = errors.New("event target was deleted")

func (s *Store) InsertEvent(e *model.Event) error {
	if e.ID == "" {
		e.ID = NewID("evt")
	}
	now := model.NowMs()
	e.CreatedAt = model.FormatMs(now)
	if len(e.Data) == 0 {
		e.Data = json.RawMessage(`{}`)
	}
	if e.Level == "" {
		e.Level = "info"
	}
	// A job or push can finish after the owner deletes its program.
	query := `INSERT INTO events(id, type, level, program_id, surface_id, device_id, message, data, created_at)
 SELECT ?, ?, ?, ?, ?, ?, ?, ?, ? WHERE TRUE`
	args := []any{e.ID, e.Type, e.Level, e.ProgramID, e.SurfaceID, e.DeviceID, e.Message, string(e.Data), now}
	if e.ProgramID != nil {
		query += " AND EXISTS (SELECT 1 FROM programs WHERE id=?)"
		args = append(args, *e.ProgramID)
	}
	if e.SurfaceID != nil {
		query += " AND EXISTS (SELECT 1 FROM surfaces WHERE id=? AND status NOT IN ('retiring','removed'))"
		args = append(args, *e.SurfaceID)
	}
	result, err := s.db.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrEventTargetDeleted
	}
	return nil
}

func (s *Store) ListEvents(f model.EventFilter) ([]model.Event, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	var where []string
	var args []any
	if f.Type != "" {
		where = append(where, "type = ?")
		args = append(args, f.Type)
	}
	if f.ProgramID != "" {
		where = append(where, "program_id = ?")
		args = append(args, f.ProgramID)
	}
	if f.SurfaceID != "" {
		where = append(where, "surface_id = ?")
		args = append(args, f.SurfaceID)
	}
	if f.BeforeID != "" {
		var before int64
		err := s.db.QueryRow(`SELECT created_at FROM events WHERE id = ?`, f.BeforeID).Scan(&before)
		if err == nil {
			where = append(where, "(created_at < ? OR (created_at = ? AND id < ?))")
			args = append(args, before, before, f.BeforeID)
		}
	}
	q := `SELECT id, type, level, program_id, surface_id, device_id, message, data, created_at FROM events`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, f.Limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Event{}
	for rows.Next() {
		var e model.Event
		var pid, sid, did sql.NullString
		var data string
		var created int64
		if err := rows.Scan(&e.ID, &e.Type, &e.Level, &pid, &sid, &did, &e.Message, &data, &created); err != nil {
			return nil, err
		}
		e.ProgramID = nullStr(pid)
		e.SurfaceID = nullStr(sid)
		e.DeviceID = nullStr(did)
		e.Data = json.RawMessage(data)
		e.CreatedAt = model.FormatMs(created)
		out = append(out, e)
	}
	return out, rows.Err()
}
