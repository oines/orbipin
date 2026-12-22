package store

import (
	"database/sql"
	"errors"
	"slices"

	"github.com/orbipin/orbipin/server/internal/model"
)

// One durable wake-up per device, surface and channel. A later version replaces
// the pending work. A receipt for an older sequence cannot delete its successor.
type Delivery struct {
	Sequence                     int64
	DeviceID, SurfaceID, Channel string
	Attempts                     int
}

// PostgreSQL cannot replace rows implicitly. Assign a new sequence number
// on every replacement so delayed acknowledgements cannot erase newer work.
func (tx *transaction) deliveryInsert(values string) string {
	const insert = "INTO delivery_queue(surface_id,device_id,channel)"
	if tx.db.scope == "" {
		return "INSERT OR REPLACE " + insert + values
	}
	return "INSERT " + insert + values +
		" ON CONFLICT(workspace_id,surface_id,device_id,channel) DO UPDATE SET seq=DEFAULT, attempts=0, due=0"
}

func QueueDelivery(tx *transaction, sf model.Surface) error {
	widget := slices.Contains(sf.Presentations, "widget")
	live := slices.Contains(sf.Presentations, "live_activity")
	// A removed presentation still needs one last invalidation.
	if _, err := tx.Exec(tx.deliveryInsert(`
  SELECT ?,d.id,'widget' FROM devices d WHERE d.revoked_at IS NULL AND d.widget_push_token!=''
   AND (? OR EXISTS(SELECT 1 FROM delivery_logs WHERE device_id=d.id AND surface_id=? AND kind='widget_push' AND status='sent'))`), sf.ID, widget, sf.ID); err != nil {
		return err
	}
	_, err := tx.Exec(tx.deliveryInsert(`
  SELECT ?,d.id,'live' FROM devices d WHERE d.revoked_at IS NULL AND ((? AND d.live_activity_start_token!='') OR
  EXISTS(SELECT 1 FROM live_activities WHERE device_id=d.id AND surface_id=? AND ended_at IS NULL))`), sf.ID, live, sf.ID)
	return err
}

func (s *Store) NextDelivery(now int64) (*Delivery, error) {
	var d Delivery
	err := s.db.QueryRow("SELECT seq,device_id,surface_id,channel,attempts FROM delivery_queue WHERE due<=? ORDER BY seq LIMIT 1", now).Scan(&d.Sequence, &d.DeviceID, &d.SurfaceID, &d.Channel, &d.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &d, err
}

func (s *Store) CompleteDelivery(d Delivery, retryAt int64) error {
	if retryAt > 0 {
		_, err := s.db.Exec("UPDATE delivery_queue SET attempts=attempts+1,due=? WHERE seq=?", retryAt, d.Sequence)
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM delivery_queue WHERE seq=?", d.Sequence); err != nil {
		return err
	}
	if err = tx.clearRetired(d.SurfaceID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) InsertDelivery(deviceID, surfaceID, kind, token, status, msg string, size int) error {
	sf, err := s.GetSurface(surfaceID)
	if err != nil {
		return err
	}
	return s.RecordDelivery(deviceID, surfaceID, sf.Cycle, kind, token, status, msg, size)
}

func (s *Store) RecordDelivery(deviceID, surfaceID string, cycle int, kind, token, status, msg string, size int) error {
	// Notifications have no surface. Widget and Live Activity receipts must
	// still belong to a visible database row when their APNs call completes.
	_, err := s.db.Exec(`INSERT INTO delivery_logs(id,device_id,surface_id,cycle,kind,token_suffix,status,error,payload_bytes,created_at)
 SELECT ?,?,?,?,?,?,?,?,?,? WHERE ? OR EXISTS (SELECT 1 FROM surfaces WHERE id=? AND status NOT IN ('retiring','removed'))`,
		NewID("dlv"), deviceID, surfaceID, cycle, kind, tokenSuffix(token), status, msg, size, model.NowMs(),
		kind == "notification" && surfaceID == "", surfaceID)
	return err
}

func (s *Store) Started(deviceID, surfaceID string, cycle int) (bool, error) {
	var ok bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM delivery_logs WHERE device_id=? AND surface_id=? AND cycle=? AND kind='liveactivity_start' AND status='sent')`, deviceID, surfaceID, cycle).Scan(&ok)
	return ok, err
}
