package store

import (
	_ "embed"
	"fmt"
)

//go:embed sqlite_notifications.sql
var sqliteNotifications string

//go:embed sqlite_requests.sql
var sqliteRequests string

// Version zero is the original schema, including databases created before cards.
// Keep schema changes and the migration marker atomic even on an interrupted boot.
func (s *Store) upgrade() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > 2 {
		return fmt.Errorf("database schema %d is newer than supported version 2", version)
	}
	if version == 0 {
		if err = migrateCards(tx); err != nil {
			return fmt.Errorf("migrate to schema 1: %w", err)
		}
	}
	if version < 2 {
		if _, err = tx.Exec(`
 ALTER TABLE devices ADD COLUMN is_admin INTEGER NOT NULL DEFAULT 0;
 CREATE TABLE setup_codes (
   code_hash TEXT PRIMARY KEY,
   expires_at INTEGER NOT NULL,
   recovery INTEGER NOT NULL
 );
 CREATE INDEX tokens_device_kind_idx ON tokens(device_id,kind,revoked_at);
 PRAGMA user_version=2;`); err != nil {
			return fmt.Errorf("migrate to schema 2: %w", err)
		}
	}
	// Keep schema 2 readable by older binaries. Describe existing programs
	// only when an author supplies metadata, including for inactive programs.
	var hasMetadata bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('programs') WHERE name='metadata')").Scan(&hasMetadata); err != nil {
		return err
	}
	if !hasMetadata {
		if _, err = tx.Exec("ALTER TABLE programs ADD COLUMN metadata TEXT NOT NULL DEFAULT '{}'"); err != nil {
			return fmt.Errorf("install program metadata: %w", err)
		}
	}
	var hasWidgets bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('surfaces') WHERE name='local_widget')").Scan(&hasWidgets); err != nil {
		return err
	}
	if !hasWidgets {
		if _, err = tx.Exec("ALTER TABLE surfaces ADD COLUMN local_widget TEXT NOT NULL DEFAULT ''"); err != nil {
			return fmt.Errorf("install local widgets: %w", err)
		}
	}
	if _, err = tx.Exec(sqliteNotifications); err != nil {
		return fmt.Errorf("install notification outbox: %w", err)
	}
	if _, err = tx.Exec(sqliteRequests); err != nil {
		return fmt.Errorf("install device requests: %w", err)
	}
	for _, col := range []string{"tap_url", "tap_trigger", "tap_params", "tap_state"} {
		var present bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('notification_outbox') WHERE name=?)", col).Scan(&present); err != nil {
			return err
		}
		if !present {
			if _, err = tx.Exec("ALTER TABLE notification_outbox ADD COLUMN " + col + " TEXT NOT NULL DEFAULT ''"); err != nil {
				return fmt.Errorf("upgrade notification outbox: %w", err)
			}
		}
	}
	if _, err = tx.Exec(`CREATE TRIGGER IF NOT EXISTS drop_notification_actions
		AFTER UPDATE OF app_push_token,revoked_at ON devices
		WHEN lower(OLD.app_push_token)<>lower(NEW.app_push_token) OR NEW.revoked_at IS NOT NULL
		BEGIN
			UPDATE notification_outbox SET due=NULL,title='',body='',tap_url='',route_hash='',
				tap_state='',tap_params='',tap_trigger='' WHERE device_id=NEW.id AND tap_state<>'';
		END`); err != nil {
		return fmt.Errorf("install notification route cleanup: %w", err)
	}
	if _, err = tx.Exec("INSERT OR IGNORE INTO settings(key,value) VALUES('workspace_id',?)", NewID("ws")); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateCards(tx *transaction) error {
	_, err := tx.Exec(`
 ALTER TABLE tokens ADD COLUMN last_used_at INTEGER;
 ALTER TABLE surfaces ADD COLUMN card_id TEXT NOT NULL DEFAULT '';
 ALTER TABLE surfaces ADD COLUMN card_key TEXT NOT NULL DEFAULT '';
 ALTER TABLE surfaces ADD COLUMN card_title TEXT NOT NULL DEFAULT '';
 ALTER TABLE surfaces ADD COLUMN card_symbol TEXT NOT NULL DEFAULT '';
 ALTER TABLE surfaces ADD COLUMN cycle INTEGER NOT NULL DEFAULT 1;
 UPDATE surfaces SET card_id=id;
 CREATE INDEX surfaces_card_idx ON surfaces(card_id, status);
 ALTER TABLE delivery_logs ADD COLUMN cycle INTEGER NOT NULL DEFAULT 1;
 CREATE INDEX delivery_cycle_idx ON delivery_logs(device_id,surface_id,cycle,kind,status);
 ALTER TABLE live_activities ADD COLUMN cycle INTEGER NOT NULL DEFAULT 1;
 CREATE TABLE card_preferences (
    card_id TEXT PRIMARY KEY,
    paused INTEGER NOT NULL DEFAULT 0,
    removed INTEGER NOT NULL DEFAULT 0,
    locations TEXT NOT NULL DEFAULT '["widget","live_activity","menu_bar"]'
 );
 CREATE TABLE job_external_writes(job_id TEXT PRIMARY KEY REFERENCES jobs(id) ON DELETE CASCADE);
 CREATE INDEX jobs_program_status_idx ON jobs(program_id,status,run_at);
 CREATE TABLE secret_grants (
    program_id TEXT NOT NULL REFERENCES programs(id) ON DELETE CASCADE,
    version_id TEXT NOT NULL REFERENCES program_versions(id) ON DELETE CASCADE,
    name TEXT NOT NULL REFERENCES secrets(name) ON DELETE CASCADE,
    PRIMARY KEY (program_id,version_id,name)
 );
 CREATE TABLE delivery_queue(
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    surface_id TEXT NOT NULL REFERENCES surfaces(id) ON DELETE CASCADE,
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    channel TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    due INTEGER NOT NULL DEFAULT 0,
    UNIQUE(surface_id,device_id,channel)
 );
 CREATE INDEX delivery_due_idx ON delivery_queue(due,seq);
 PRAGMA user_version=1;`)
	return err
}
