package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"

	"github.com/orbipin/orbipin/server/internal/model"
)

func NewID(prefix string) string {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + "_" + hex.EncodeToString(b)
}

func tokenPrefix(kind string) string {
	switch kind {
	case "admin":
		return "op_adm_"
	case "manager":
		return "op_mgr_"
	case "device":
		return "op_dev_"
	default:
		return "op_agt_"
	}
}

func GenerateToken(kind string) (raw string, hash string) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	raw = tokenPrefix(kind) + base64.RawURLEncoding.EncodeToString(b)
	return raw, HashToken(raw)
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (s *Store) GetSetting(key string) (string, bool, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

// Auth ----------------------------------------------------------------------

type AuthToken struct {
	ID        string
	Kind      string
	DeviceID  *string
	RevokedAt *int64
}

func (s *Store) EnsureAdminToken(explicit string) (string, bool, error) {
	_, ok, err := s.GetSetting("admin_token_hash")
	if err != nil {
		return "", false, err
	}
	if ok {
		return "", false, nil
	}
	raw := explicit
	if raw == "" {
		raw, _ = GenerateToken("admin")
	}
	now := model.NowMs()
	tx, err := s.db.Begin()
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT OR REPLACE INTO settings(key, value) VALUES('admin_token_hash', ?)`, HashToken(raw)); err != nil {
		return "", false, err
	}
	id := NewID("tok")
	if _, err := tx.Exec(`INSERT INTO tokens(id, name, kind, token_hash, created_at) VALUES(?, ?, ?, ?, ?)`,
		id, "bootstrap-admin", "admin", HashToken(raw), now); err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return raw, true, nil
}

func (s *Store) FindToken(hash string) (*AuthToken, error) {
	var t AuthToken
	var deviceID sql.NullString
	var revoked sql.NullInt64
	err := s.db.QueryRow(`SELECT id, kind, device_id, revoked_at FROM tokens WHERE token_hash = ?`, hash).Scan(&t.ID, &t.Kind, &deviceID, &revoked)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if deviceID.Valid {
		t.DeviceID = &deviceID.String
	}
	if revoked.Valid {
		t.RevokedAt = &revoked.Int64
	}
	return &t, nil
}

func (s *Store) CreateToken(name, kind string, deviceID *string) (string, model.TokenMeta, error) {
	raw, hash := GenerateToken(kind)
	now := model.NowMs()
	id := NewID("tok")
	if name == "" {
		name = kind
	}
	if _, err := s.db.Exec(`INSERT INTO tokens(id, name, kind, token_hash, device_id, created_at) VALUES(?, ?, ?, ?, ?, ?)`,
		id, name, kind, hash, deviceID, now); err != nil {
		return "", model.TokenMeta{}, err
	}
	return raw, model.TokenMeta{ID: id, Name: name, Kind: kind, DeviceID: deviceID, CreatedAt: model.FormatMs(now)}, nil
}

func (s *Store) ListTokens() ([]model.TokenMeta, error) {
	rows, err := s.db.Query(`SELECT id, name, kind, device_id, created_at, revoked_at, last_used_at FROM tokens WHERE kind = 'agent' ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.TokenMeta{}
	for rows.Next() {
		var t model.TokenMeta
		var deviceID sql.NullString
		var created int64
		var revoked, last sql.NullInt64
		if err := rows.Scan(&t.ID, &t.Name, &t.Kind, &deviceID, &created, &revoked, &last); err != nil {
			return nil, err
		}
		if deviceID.Valid {
			t.DeviceID = &deviceID.String
		}
		t.CreatedAt = model.FormatMs(created)
		t.LastUsedAt = model.FormatMsPtr(nullInt(last))
		if revoked.Valid {
			v := model.FormatMs(revoked.Int64)
			t.RevokedAt = &v
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) RevokeToken(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE tokens SET revoked_at = ? WHERE id = ? AND kind = 'agent' AND revoked_at IS NULL`, model.NowMs(), id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	if _, err = tx.Exec("DELETE FROM apple_requests WHERE agent_id=?", id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) TouchAgent(id string) error {
	now := model.NowMs()
	_, err := s.db.Exec("UPDATE tokens SET last_used_at=? WHERE id=? AND kind='agent' AND (last_used_at IS NULL OR last_used_at < ?)", now, id, now-15000)
	return err
}

// ActiveTokenIDs lets the socket registry discard stale authenticated sessions
// after a role change or local recovery without retaining bearer credentials.
func (s *Store) ActiveTokenIDs() (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT t.id FROM tokens t LEFT JOIN devices d ON d.id=t.device_id
 WHERE t.revoked_at IS NULL AND (t.device_id IS NULL OR (d.id IS NOT NULL AND d.revoked_at IS NULL))
 AND (t.kind!='manager' OR d.is_admin=1)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	active := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		active[id] = true
	}
	return active, rows.Err()
}
