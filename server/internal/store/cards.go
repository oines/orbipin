package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

var ErrCardNotFound = errors.New("card not found")

// Presentation metadata is a projection. Never put UI flags in the JS state.
func (s *Store) Enrich(surfaces []model.Surface) error {
	if len(surfaces) == 0 {
		return nil
	}
	ids := make([]string, len(surfaces))
	positions := make(map[string]int, len(surfaces))
	for i, sf := range surfaces {
		ids[i] = sf.ID
		positions[sf.ID] = i
	}
	args, _ := json.Marshal(ids)
	aggregate, idsQuery := "group_concat", "SELECT value FROM json_each(?)"
	if s.hosted {
		aggregate, idsQuery = "string_agg", "SELECT json_array_elements_text(?::json)"
	}
	rows, err := s.db.Query(`SELECT s.id,COALESCE(c.paused,0),COALESCE(c.removed,0),COALESCE(c.locations,'["widget","live_activity","menu_bar"]'),
  COALESCE(p.name,''),COALESCE(p.enabled,1),COALESCE(p.permissions,''),
  (SELECT `+aggregate+`(CASE t.kind WHEN 'interval' THEN 'Every '||(t.config ->> 'everySeconds')||'s' WHEN 'cron' THEN (t.config ->> 'expr') WHEN 'webhook' THEN 'Webhook' ELSE t.kind END,' · ') FROM triggers t WHERE t.program_id=s.program_id AND t.enabled=1 AND t.kind!='action')
  FROM surfaces s LEFT JOIN programs p ON p.id=s.program_id LEFT JOIN card_preferences c ON c.card_id=s.card_id
  WHERE s.id IN (`+idsQuery+`)`, string(args))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, locations, perms, name string
		var rule sql.NullString
		var paused, removed, enabled bool
		if err := rows.Scan(&id, &paused, &removed, &locations, &name, &enabled, &perms, &rule); err != nil {
			return err
		}
		sf := &surfaces[positions[id]]
		sf.Paused = paused || !enabled
		sf.Removed = removed
		sf.ProgramDisabled = !enabled
		sf.ProgramName = name
		sf.Rule = rule.String
		if err = json.Unmarshal([]byte(locations), &sf.Locations); err != nil {
			return err
		}
		if perms != "" {
			var p model.Permissions
			if err = json.Unmarshal([]byte(perms), &p); err != nil {
				return err
			}
			sf.Permissions = &p
		}
	}
	return rows.Err()
}

func (s *Store) PresentedSurface(id string) (*model.Surface, error) {
	sf, err := s.GetSurface(id)
	if err != nil {
		return nil, err
	}
	return s.enrichedSurface(sf)
}

// A content-free routing row must be accessible only to the push dispatcher.
func (s *Store) DeliverySurface(id string) (*model.Surface, error) {
	sf, err := scanSurface(s.db.QueryRow("SELECT "+surfaceCols+" FROM surfaces WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSurfaceNotFound
	}
	if err != nil {
		return nil, err
	}
	if sf.Status == "retiring" {
		return sf, nil
	}
	return s.enrichedSurface(sf)
}

func (s *Store) enrichedSurface(sf *model.Surface) (*model.Surface, error) {
	list := []model.Surface{*sf}
	if err := s.Enrich(list); err != nil {
		return nil, err
	}
	return &list[0], nil
}

func (s *Store) SetCardPreferences(id string, in model.CardPatch) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM surfaces WHERE card_id=? AND status NOT IN ('removed','retiring'))", id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrCardNotFound
	}
	if _, err = tx.Exec("INSERT INTO card_preferences(card_id) VALUES(?) ON CONFLICT DO NOTHING", id); err != nil {
		return err
	}
	var paused, removed bool
	var locations string
	if err = tx.QueryRow("SELECT paused,removed,locations FROM card_preferences WHERE card_id=?", id).Scan(&paused, &removed, &locations); err != nil {
		return err
	}
	before := paused || removed || !strings.Contains(locations, `"live_activity"`)
	if in.Paused != nil {
		paused = *in.Paused
	}
	if in.Locations != nil {
		raw, err := json.Marshal(*in.Locations)
		if err != nil {
			return err
		}
		locations = string(raw)
	}
	if err = tx.changeWidgets(func() error {
		_, err := tx.Exec("UPDATE card_preferences SET paused=?,locations=? WHERE card_id=?", boolInt(paused), locations, id)
		return err
	}); err != nil {
		return err
	}
	resume := before && !paused && !removed && strings.Contains(locations, `"live_activity"`)
	if err = queueChanged(tx, "card_id", id, resume); err != nil {
		return err
	}
	return tx.Commit()
}

func queueProgramChange(tx *transaction, id string, enabled bool) error {
	return queueChanged(tx, "program_id", id, enabled)
}

// A resumed Live Activity must not inherit the previous remote start receipt.
func queueChanged(tx *transaction, field, id string, resume bool) error {
	if field != "card_id" && field != "program_id" {
		return fmt.Errorf("invalid change scope")
	}
	if _, err := tx.Exec("UPDATE surfaces SET version=version+1, cycle=cycle+? WHERE "+field+"=? AND status='active'", boolInt(resume), id); err != nil {
		return err
	}
	rows, err := tx.Query("SELECT "+surfaceCols+" FROM surfaces WHERE "+field+"=? AND status='active'", id)
	if err != nil {
		return err
	}
	var changed []model.Surface
	for rows.Next() {
		sf, err := scanSurface(rows)
		if err != nil {
			rows.Close()
			return err
		}
		changed = append(changed, *sf)
	}
	if err = rows.Close(); err != nil {
		return err
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, sf := range changed {
		if err = QueueDelivery(tx, sf); err != nil {
			return err
		}
	}
	return nil
}
