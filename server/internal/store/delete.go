package store

import (
	"database/sql"
	"errors"

	"github.com/orbipin/orbipin/server/internal/model"
)

var ErrProgramCard = errors.New("card belongs to a program")

// DeleteCard deletes every presentation of a standalone card. A program owns
// its outputs, so an old client cannot accidentally delete a running program.
func (s *Store) DeleteCard(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count, owned int
	if err := tx.QueryRow("SELECT count(*),count(program_id) FROM surfaces WHERE card_id=? AND status!='retiring'", id).Scan(&count, &owned); err != nil {
		return err
	}
	if count == 0 {
		return ErrCardNotFound
	}
	if owned > 0 {
		return ErrProgramCard
	}
	if _, err := tx.eraseOutputs("card_id", id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteProgram erases outputs before the foreign key loses their owner.
func (s *Store) DeleteProgram(id string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var exists string
	if err := tx.QueryRow("SELECT id FROM programs WHERE id=?", id).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return 0, ErrProgramNotFound
	} else if err != nil {
		return 0, err
	}
	count, err := tx.eraseOutputs("program_id", id)
	if err != nil {
		return 0, err
	}
	if err := tx.unlinkWidgets(id); err != nil {
		return 0, err
	}
	// Keep only an opaque job counter until the hourly quota window closes.
	for _, q := range []string{
		"UPDATE notification_outbox SET due=NULL,title='',body='',tap_url='',tap_trigger='',tap_params='',tap_state='',device_id=NULL,route_hash='',key_hash='',version_id='' WHERE program_id=?",
		"DELETE FROM events WHERE program_id=?",
		"DELETE FROM programs WHERE id=?",
	} {
		if _, err = tx.Exec(q, id); err != nil {
			return 0, err
		}
	}
	return count, tx.Commit()
}

// eraseOutputs accepts only a constant column from DeleteCard or DeleteProgram.
// The existing APNs queue requires a surface FK. Only outstanding invalidations
// need an anonymous routing record; no card content or restore path survives.
func (tx *transaction) eraseOutputs(field, id string) (int, error) {
	if field != "card_id" && field != "program_id" {
		return 0, ErrCardNotFound
	}
	rows, err := tx.Query("SELECT "+surfaceCols+" FROM surfaces WHERE "+field+"=? AND status!='retiring'", id)
	if err != nil {
		return 0, err
	}
	var surfaces []model.Surface
	for rows.Next() {
		sf, e := scanSurface(rows)
		if e != nil {
			rows.Close()
			return 0, e
		}
		surfaces = append(surfaces, *sf)
	}
	if err = rows.Close(); err != nil {
		return 0, err
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	now := model.NowMs()
	for _, sf := range surfaces {
		if _, err = tx.Exec("DELETE FROM card_preferences WHERE card_id=?", sf.CardID); err != nil {
			return 0, err
		}
		if _, err = tx.Exec("DELETE FROM delivery_queue WHERE surface_id=?", sf.ID); err != nil {
			return 0, err
		}
		// Delete immediately unless a device still needs a widget reload or an end.
		if sf.Status != "active" {
			sf.Presentations = nil
		}
		if err = QueueDelivery(tx, sf); err != nil {
			return 0, err
		}
		for _, q := range []string{
			"DELETE FROM events WHERE surface_id=?",
			"DELETE FROM delivery_logs WHERE surface_id=?",
			"DELETE FROM live_activities WHERE ended_at IS NOT NULL AND surface_id=?",
		} {
			if _, err = tx.Exec(q, sf.ID); err != nil {
				return 0, err
			}
		}
		if _, err = tx.Exec(`UPDATE surfaces SET program_id=NULL,key=NULL,local_widget='',card_id='',card_key='',card_title='',card_symbol='',
   title='',view='{"version":2,"root":{"type":"spacer"}}',presentations='[]',status='retiring',
   version=version+1,ended_at=?,updated_at=?,expires_at=NULL WHERE id=?`, now, now, sf.ID); err != nil {
			return 0, err
		}
		if err = tx.clearRetired(sf.ID); err != nil {
			return 0, err
		}
	}
	return len(surfaces), nil
}

func (tx *transaction) clearRetired(id string) error {
	// SQLite does not have a cascade on live_activities in legacy databases.
	if _, err := tx.Exec("DELETE FROM surfaces WHERE status='retiring' AND id=? AND NOT EXISTS (SELECT 1 FROM delivery_queue WHERE surface_id=?)", id, id); err != nil {
		return err
	}
	if tx.db.scope == "" {
		_, err := tx.Exec("DELETE FROM live_activities WHERE surface_id=? AND NOT EXISTS(SELECT 1 FROM surfaces WHERE id=?)", id, id)
		return err
	}
	return nil
}

func (tx *transaction) unlinkWidgets(id string) error {
	rows, err := tx.Query("SELECT " + surfaceCols + " FROM surfaces WHERE local_widget<>'' AND status='active'")
	if err != nil {
		return err
	}
	defer rows.Close()
	var changes []SurfaceChange
	for rows.Next() {
		sf, e := scanSurface(rows)
		if e != nil {
			return e
		}
		if sf.LocalWidget != nil && sf.LocalWidget.AutomationID == id {
			sf.LocalWidget.AutomationID = ""
			sf.Version++
			sf.UpdatedAt = model.FormatMs(model.NowMs())
			changes = append(changes, SurfaceChange{Surface: *sf, PreviousVersion: sf.Version - 1})
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	return ApplySurfaces(tx, changes)
}
