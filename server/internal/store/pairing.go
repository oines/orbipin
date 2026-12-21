package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

// A six-digit invitation always pairs an ordinary device. Only a setup code
// issued locally by the operator can bootstrap an administrator.
func (s *Store) CreatePairingCode() (string, int64, error) {
	if s.hosted {
		return "", 0, ErrPairingCodeInvalid
	}
	now := model.NowMs()
	expiry := now + 10*60*1000
	if _, err := s.db.Exec("DELETE FROM pairing_codes WHERE expires_at <= ?", now); err != nil {
		return "", 0, err
	}
	for range 5 {
		n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
		if err != nil {
			return "", 0, err
		}
		code := fmt.Sprintf("%06d", n.Int64())
		result, err := s.db.Exec("INSERT OR IGNORE INTO pairing_codes(code,expires_at,created_at) VALUES(?,?,?)", code, expiry, now)
		if err != nil {
			return "", 0, err
		}
		if count, err := result.RowsAffected(); err != nil {
			return "", 0, err
		} else if count == 1 {
			return code, expiry, nil
		}
	}
	return "", 0, fmt.Errorf("could not allocate pairing code")
}

func consumeInvitation(tx *transaction, code string, now int64) error {
	if len(code) != 6 {
		return ErrPairingCodeInvalid
	}
	res, err := tx.Exec("UPDATE pairing_codes SET used_at=? WHERE code=? AND used_at IS NULL AND expires_at>?", now, code, now)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrPairingCodeInvalid
	}
	return nil
}

// A recovery link has no effect until it is successfully redeemed. Revoke all
// old management devices, including their widget access and outstanding invites.
// Retain the non-admin devices, Agent grants and running programs.
func retireAdministrators(tx *transaction, now int64) error {
	for _, stmt := range []string{
		"UPDATE tokens SET revoked_at=? WHERE revoked_at IS NULL AND (kind='admin' OR device_id IN (SELECT id FROM devices WHERE is_admin=1))",
		"UPDATE live_activities SET ended_at=?,push_token='' WHERE device_id IN (SELECT id FROM devices WHERE is_admin=1) AND ended_at IS NULL",
		"UPDATE devices SET revoked_at=?, app_push_token='',widget_push_token='',live_activity_start_token='' WHERE is_admin=1 AND revoked_at IS NULL",
		"UPDATE pairing_codes SET used_at=? WHERE used_at IS NULL",
	} {
		if _, err := tx.Exec(stmt, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) PairDevice(code string, d model.Device) (*model.Pairing, error) {
	if s.hosted {
		return nil, ErrPairingCodeInvalid
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	now := model.NowMs()
	admin := strings.HasPrefix(code, SetupCodePrefix)
	result := &model.Pairing{}
	if admin {
		recovery, err := consumeSetup(tx, code, now)
		if err != nil {
			return nil, err
		}
		if recovery {
			if err := retireAdministrators(tx, now); err != nil {
				return nil, err
			}
			result.Recovered = true
		}
		if _, err := tx.Exec("INSERT OR REPLACE INTO settings(key,value) VALUES('management_initialized','1')"); err != nil {
			return nil, err
		}
	} else if err := consumeInvitation(tx, code, now); err != nil {
		return nil, err
	}

	return registerDevice(tx, d, result, admin, now)
}

// RegisterDevice creates an independently revocable app session and separate
// widget credential. Only call after the Apple identity has been verified.
func (s *Store) RegisterDevice(d model.Device) (*model.Pairing, error) {
	if !s.hosted {
		return nil, errors.New("account login requires a hosted workspace")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return registerDevice(tx, d, &model.Pairing{}, true, model.NowMs())
}

func registerDevice(tx *transaction, d model.Device, result *model.Pairing, admin bool, now int64) (*model.Pairing, error) {
	id := NewID("dev")
	if d.Name == "" {
		d.Name = "Device"
	}
	caps, err := json.Marshal(d.Capabilities)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(`INSERT INTO devices(id,name,platform,model,os_version,capabilities,created_at,is_admin) VALUES(?,?,?,?,?,?,?,?)`, id, d.Name, d.Platform, d.Model, d.OSVersion, string(caps), now, boolInt(admin)); err != nil {
		return nil, err
	}
	// The management proof is kept in the main app's private Keychain. It has
	// no authority unless the matching device currently has the admin role.
	issue := func(kind string) (string, error) {
		raw, hash := GenerateToken(kind)
		_, err := tx.Exec("INSERT INTO tokens(id,name,kind,token_hash,device_id,created_at) VALUES(?,?,?,?,?,?)", NewID("tok"), d.Name, kind, hash, id, now)
		return raw, err
	}
	if result.Token, err = issue("device"); err != nil {
		return nil, err
	}
	if result.ManagementToken, err = issue("manager"); err != nil {
		return nil, err
	}
	if result.Device, err = scanDevice(tx.QueryRow("SELECT "+deviceCols+" FROM devices WHERE id=?", id), now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

var ErrLastAdministrator = errors.New("last administrator")
var ErrRePair = errors.New("pair this device again to allow management")

func checkRoleChange(tx *transaction, id string) error {
	var admin, other bool
	err := tx.QueryRow(`SELECT is_admin,EXISTS(SELECT 1 FROM devices WHERE is_admin=1 AND revoked_at IS NULL AND id!=?)
 FROM devices WHERE id=? AND revoked_at IS NULL`, id, id).Scan(&admin, &other)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrDeviceNotFound
	}
	if err != nil {
		return err
	}
	if admin && !other {
		return ErrLastAdministrator
	}
	return nil
}

func (s *Store) SetDeviceAdmin(id string, admin bool) error {
	if s.hosted {
		return errors.New("management requires Apple sign-in")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !admin {
		if err = checkRoleChange(tx, id); err != nil {
			return err
		}
	}
	res, err := tx.Exec(`UPDATE devices SET is_admin=? WHERE id=? AND revoked_at IS NULL AND
 EXISTS(SELECT 1 FROM tokens WHERE device_id=? AND kind='manager' AND revoked_at IS NULL)`, admin, id, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists bool
		if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM devices WHERE id=? AND revoked_at IS NULL)", id).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrDeviceNotFound
		}
		return ErrRePair
	}
	if admin {
		if _, err = tx.Exec("INSERT OR IGNORE INTO settings(key,value) VALUES('management_initialized','1')"); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM setup_codes WHERE recovery=0"); err != nil {
			return err
		}
	} else if err = s.invalidateDeviceRequests(tx, id); err != nil {
		return err
	}
	return tx.Commit()
}
