package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/orbipin/orbipin/server/internal/model"
)

var (
	ErrPairingCodeInvalid = errors.New("pairing code is invalid or expired")
	ErrDeviceNotFound     = errors.New("device not found")
)

const deviceCols = `id, name, platform, model, os_version, capabilities, app_push_token, widget_push_token, live_activity_start_token, push_updated_at, created_at, last_seen_at, revoked_at,is_admin,
 EXISTS(SELECT 1 FROM tokens t WHERE t.device_id=devices.id AND t.kind='manager' AND t.revoked_at IS NULL)`

func (s *Store) ListDevices() ([]model.Device, error) {
	rows, err := s.db.Query(`SELECT ` + deviceCols + ` FROM devices ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Device{}
	now := model.NowMs()
	for rows.Next() {
		d, err := scanDevice(rows, now)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDevice(row rowScanner, now int64) (*model.Device, error) {
	var d model.Device
	var caps, appTok, widgetTok, startTok string
	var pushUpdated, lastSeen, created, revoked sql.NullInt64
	if err := row.Scan(&d.ID, &d.Name, &d.Platform, &d.Model, &d.OSVersion, &caps, &appTok, &widgetTok, &startTok, &pushUpdated, &created, &lastSeen, &revoked, &d.IsAdmin, &d.CanManage); err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(caps), &d.Capabilities)
	d.CreatedAt = model.FormatMs(created.Int64)
	d.LastSeenAt = model.FormatMsPtr(nullInt(lastSeen))
	d.RevokedAt = model.FormatMsPtr(nullInt(revoked))
	d.Online = lastSeen.Valid && now-lastSeen.Int64 < 90_000 && !revoked.Valid
	d.Push = model.DevicePush{
		App:               appTok != "",
		Widget:            widgetTok != "",
		LiveActivityStart: startTok != "",
		UpdatedAt:         model.FormatMsPtr(nullInt(pushUpdated)),
	}
	return &d, nil
}

func (s *Store) GetDevice(id string) (*model.Device, error) {
	row := s.db.QueryRow(`SELECT `+deviceCols+` FROM devices WHERE id = ?`, id)
	d, err := scanDevice(row, model.NowMs())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrDeviceNotFound
	}
	return d, err
}

func (s *Store) RenameDevice(id, name string) error {
	res, err := s.db.Exec(`UPDATE devices SET name = ? WHERE id = ? AND revoked_at IS NULL`, name, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrDeviceNotFound
	}
	return nil
}

func (s *Store) RevokeDevice(id string) error {
	now := model.NowMs()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Apple sign-in can always restore management after the last device signs out.
	if !s.hosted {
		if err = checkRoleChange(tx, id); err != nil {
			return err
		}
	}
	res, err := tx.Exec(`UPDATE devices SET revoked_at = ?, app_push_token='', widget_push_token='',live_activity_start_token='' WHERE id = ? AND revoked_at IS NULL`, now, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDeviceNotFound
	}
	if _, err := tx.Exec(`UPDATE tokens SET revoked_at = ? WHERE device_id = ? AND revoked_at IS NULL`, now, id); err != nil {
		return err
	}
	if err := s.invalidateDeviceRequests(tx, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE live_activities SET ended_at = ?, push_token='' WHERE device_id = ? AND ended_at IS NULL`, now, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) TouchDevice(id string) error {
	now := model.NowMs()
	_, err := s.db.Exec(`UPDATE devices SET last_seen_at = ? WHERE id = ? AND (last_seen_at IS NULL OR last_seen_at < ?)`, now, id, now-15000)
	return err
}

func (s *Store) ClearDevicePushToken(deviceID, kind, token string) error {
	if token == "" {
		return nil
	}
	var col string
	switch kind {
	case "app":
		col = "app_push_token"
	case "widget":
		col = "widget_push_token"
	case "live_activity_start":
		col = "live_activity_start_token"
	default:
		return fmt.Errorf("unsupported push token kind %q", kind)
	}
	_, err := s.db.Exec(`UPDATE devices SET `+col+` = '' WHERE id = ? AND `+col+` = ?`, deviceID, token)
	return err
}

func (s *Store) ClearLiveActivityToken(deviceID, activityID, token string) error {
	if token == "" {
		return nil
	}
	_, err := s.db.Exec(`UPDATE live_activities SET ended_at = ?, push_token = '' WHERE device_id = ? AND activity_id = ? AND push_token = ? AND ended_at IS NULL`, model.NowMs(), deviceID, activityID, token)
	return err
}

func (s *Store) UpdateDevicePushToken(deviceID, kind, token string) error {
	var col string
	switch kind {
	case "app":
		col = "app_push_token"
	case "widget":
		col = "widget_push_token"
	case "live_activity_start":
		col = "live_activity_start_token"
	default:
		return fmt.Errorf("unsupported push token kind %q", kind)
	}
	res, err := s.db.Exec(`UPDATE devices SET `+col+` = ?, push_updated_at = ? WHERE id = ? AND revoked_at IS NULL`, token, model.NowMs(), deviceID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrDeviceNotFound
	}
	return nil
}

// DevicePushTokens returns raw tokens for APNs delivery (internal use only).
func (s *Store) DevicePushTokens(deviceID string) (app, widget, liveStart string, err error) {
	err = s.db.QueryRow(`SELECT app_push_token, widget_push_token, live_activity_start_token FROM devices WHERE id = ?`, deviceID).Scan(&app, &widget, &liveStart)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", ErrDeviceNotFound
	}
	return
}

// Register a newly issued token once and enqueue the current view. The card
// may have changed between a push-to-start and the arrival of its update token.
func (s *Store) UpsertLiveActivity(deviceID string, sf *model.Surface, activityID, pushToken string) (bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var id, oldToken, oldSurface string
	var ended sql.NullInt64
	var cycle int
	now := model.NowMs()
	err = tx.QueryRow(`SELECT id,push_token,surface_id,cycle,ended_at FROM live_activities WHERE device_id=? AND activity_id=?`, deviceID, activityID).Scan(&id, &oldToken, &oldSurface, &cycle, &ended)
	created := errors.Is(err, sql.ErrNoRows)
	if !created && err != nil {
		return false, err
	}
	if !created && (oldSurface != sf.ID || cycle != sf.Cycle || ended.Valid) {
		return false, ErrSurfaceConflict
	}
	if !created && (oldToken == pushToken || pushToken == "") {
		return false, nil
	}
	arrayItems := "json_each"
	if s.hosted {
		arrayItems = "json_array_elements_text"
	}
	var allowed bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM surfaces s JOIN devices d ON d.id=? AND d.revoked_at IS NULL
 LEFT JOIN card_preferences c ON c.card_id=s.card_id LEFT JOIN programs p ON p.id=s.program_id
 WHERE s.id=? AND s.status='active' AND s.cycle=? AND coalesce(p.enabled,1)=1 AND coalesce(c.removed,0)=0 AND coalesce(c.paused,0)=0
 AND EXISTS(SELECT 1 FROM `+arrayItems+`(s.presentations) WHERE value='live_activity')
 AND (c.locations IS NULL OR EXISTS(SELECT 1 FROM `+arrayItems+`(c.locations) WHERE value='live_activity')))`, deviceID, sf.ID, sf.Cycle).Scan(&allowed)
	if err != nil {
		return false, err
	}
	if !allowed {
		return false, ErrSurfaceConflict
	}
	if created {
		_, err = tx.Exec(`INSERT INTO live_activities(id,device_id,surface_id,activity_id,push_token,created_at,updated_at,cycle) VALUES(?,?,?,?,?,?,?,?)`, NewID("lva"), deviceID, sf.ID, activityID, pushToken, now, now, sf.Cycle)
	} else {
		_, err = tx.Exec(`UPDATE live_activities SET push_token=?,updated_at=? WHERE id=?`, pushToken, now, id)
	}
	if err != nil {
		return false, err
	}
	if pushToken != "" {
		_, err = tx.Exec(tx.deliveryInsert(` VALUES(?,?,'live')`), sf.ID, deviceID)
		if err != nil {
			return false, err
		}
	}
	return created, tx.Commit()
}

func (s *Store) EndLiveActivity(deviceID, activityID string) error {
	_, err := s.db.Exec(`UPDATE live_activities SET ended_at = ?, push_token='' WHERE device_id = ? AND activity_id = ? AND ended_at IS NULL`, model.NowMs(), deviceID, activityID)
	return err
}

func (s *Store) ActiveLiveActivitiesForSurface(surfaceID string) ([]model.LiveActivityRecord, error) {
	rows, err := s.db.Query(`SELECT id, device_id, surface_id, activity_id, push_token, cycle FROM live_activities WHERE surface_id = ? AND ended_at IS NULL`, surfaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.LiveActivityRecord{}
	for rows.Next() {
		var r model.LiveActivityRecord
		if err := rows.Scan(&r.ID, &r.DeviceID, &r.SurfaceID, &r.ActivityID, &r.PushToken, &r.Cycle); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) MarkLiveActivitiesEnded(surfaceID string) error {
	_, err := s.db.Exec(`UPDATE live_activities SET ended_at = ? WHERE surface_id = ? AND ended_at IS NULL`, model.NowMs(), surfaceID)
	return err
}
