package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/orbipin/orbipin/server/internal/model"
)

var (
	ErrRequestUnavailable = errors.New("request unavailable")
	ErrRequestConflict    = errors.New("request has changed or the key was reused with different input")
	ErrRequestDevice      = errors.New("no compatible iPhone has registered for this action")
	ErrRequestLimit       = errors.New("request limit reached")
)

const (
	requestRetention    = 24 * time.Hour
	requestExecution    = 5 * time.Minute
	requestPendingLimit = 20
	requestHourLimit    = 30
)

// Capabilities belong to a specific signed-in installation. Neither older
// phones with an APNs token nor credentials shared with widgets qualify.
const requestPhone = `d.platform='ios' AND d.revoked_at IS NULL AND d.is_admin=1
	AND EXISTS (SELECT 1 FROM tokens m WHERE m.device_id=d.id AND m.kind='manager' AND m.revoked_at IS NULL)`

func (s *Store) RegisterRequestDevice(deviceID string, version int, kinds []string) error {
	if version != 1 || len(kinds) > 128 {
		return ErrRequestDevice
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM devices d WHERE d.id=? AND "+requestPhone+")", deviceID).Scan(&active); err != nil {
		return err
	}
	if !active {
		return ErrRequestDevice
	}
	if _, err := tx.Exec("DELETE FROM request_devices WHERE device_id=?", deviceID); err != nil {
		return err
	}
	now := model.NowMs()
	for _, kind := range kinds {
		if _, ok := model.DeviceOperations[kind]; !ok {
			return ErrRequestDevice
		}
		if _, err := tx.Exec(`INSERT INTO request_devices(device_id,protocol,kind,registered_at) VALUES(?,?,?,?) ON CONFLICT DO NOTHING`, deviceID, version, kind, now); err != nil {
			return err
		}
	}
	// Dropping an action from a registered phone must not leave the user
	// waiting for a request the downgraded app cannot present.
	if _, err := tx.Exec(`UPDATE request_work SET due=0 WHERE id IN (
		SELECT r.id FROM apple_requests r WHERE r.device_id=? AND r.status='pending'
		AND NOT EXISTS (SELECT 1 FROM request_devices c WHERE c.device_id=r.device_id AND c.kind=r.kind))`, deviceID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RequestCapabilities() ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT c.kind FROM request_devices c JOIN devices d ON d.id=c.device_id
		WHERE c.protocol=1 AND ` + requestPhone + ` ORDER BY c.kind`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var kind string
		if err := rows.Scan(&kind); err != nil {
			return nil, err
		}
		out = append(out, kind)
	}
	return out, rows.Err()
}

func (s *Store) requestSeal(id, field string, raw []byte) (string, error) {
	if !s.hosted {
		return string(raw), nil
	}
	if s.vault == nil {
		return "", errors.New("request vault is unavailable")
	}
	return s.vault.seal(s.workspaceID, "request/"+id+"/"+field, string(raw)), nil
}

type requestRecord struct {
	model.Request
	device, claim, program, version string
	expires, created                int64
}

const requestSelect = `SELECT r.id, r.input, r.result, r.status, r.claim_hash, r.device_id,
	coalesce(r.program_id,''), r.version_id, q.created_at, r.expires_at,
	coalesce(a.name,p.name,''), coalesce(p.metadata,'{}')
	FROM apple_requests r JOIN request_work q ON q.id=r.id
	LEFT JOIN tokens a ON a.id=r.agent_id AND a.kind='agent' AND a.revoked_at IS NULL
	LEFT JOIN programs p ON p.id=r.program_id AND p.enabled=1
	WHERE (a.id IS NOT NULL OR (p.id IS NOT NULL AND EXISTS (
		SELECT 1 FROM program_versions v WHERE v.id=r.version_id AND v.program_id=p.id))) AND `

func (s *Store) scanRequest(row rowScanner) (*requestRecord, error) {
	r := &requestRecord{}
	var input, result, metadata string
	err := row.Scan(&r.ID, &input, &result, &r.Status, &r.claim, &r.device, &r.program, &r.version, &r.created, &r.expires, &r.Source, &metadata)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRequestUnavailable
	}
	if err != nil {
		return nil, err
	}
	r.SourceType = "agent"
	if r.program != "" {
		r.SourceType = "program"
		var meta model.ProgramMetadata
		if json.Unmarshal([]byte(metadata), &meta) == nil && meta.DisplayName != "" {
			r.Source = meta.DisplayName
		}
	}
	r.CreatedAt = model.FormatMs(r.created)
	r.ExpiresAt = model.FormatMs(r.expires)
	raw, err := s.openSecret("request/"+r.ID+"/input", input)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &r.RequestInput); err != nil {
		return nil, err
	}
	if result != "" {
		raw, err = s.openSecret("request/"+r.ID+"/result", result)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &r.Result); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (s *Store) CreateRequest(agentID string, input model.RequestInput) (*model.Request, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var active bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM tokens WHERE id=? AND kind='agent' AND revoked_at IS NULL)", agentID).Scan(&active); err != nil {
		return nil, err
	}
	if !active {
		return nil, ErrRequestUnavailable
	}
	r, err := s.insertRequest(tx, agentID, model.Job{}, "", input)
	if err != nil {
		return nil, err
	}
	return &r.Request, tx.Commit()
}

func (s *Store) queueProgramRequests(tx *transaction, job model.Job, version string, inputs []model.RequestInput) error {
	if len(inputs) > 1 || job.Kind == "request" {
		return ErrRequestLimit
	}
	var raw string
	if err := tx.QueryRow("SELECT permissions FROM program_versions WHERE id=? AND program_id=?", version, job.ProgramID).Scan(&raw); err != nil {
		return err
	}
	var p model.Permissions
	if json.Unmarshal([]byte(raw), &p) != nil || !p.Requests {
		return errors.New("requests permission required")
	}
	_, err := s.insertRequest(tx, "", job, version, inputs[0])
	return err
}

// The account writer lock serializes quota, idempotency and route selection.
// A later retry never targets a second phone or extends the original deadline.
func (s *Store) insertRequest(tx *transaction, agent string, job model.Job, version string, input model.RequestInput) (*requestRecord, error) {
	if err := input.Normalize(); err != nil {
		return nil, err
	}
	now := model.NowMs()
	if _, err := tx.Exec("DELETE FROM request_work WHERE created_at<=? AND due IS NULL", now-requestRetention.Milliseconds()); err != nil {
		return nil, err
	}
	key := HashToken("agent:" + agent + ":" + input.Key)
	if job.ProgramID != "" {
		key = HashToken("program:" + job.ProgramID + ":" + job.ID + ":" + input.Key)
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	existing, err := s.scanRequest(tx.QueryRow(requestSelect+"r.key_hash=? AND coalesce(r.agent_id,'')=? AND coalesce(r.program_id,'')=?", key, agent, job.ProgramID))
	if err == nil {
		previous, _ := json.Marshal(existing.RequestInput)
		if string(previous) != string(raw) {
			return nil, ErrRequestConflict
		}
		if err := s.expireRequest(tx, existing, now); err != nil {
			return nil, err
		}
		return existing, nil
	}
	if !errors.Is(err, ErrRequestUnavailable) {
		return nil, err
	}
	var pending, hour int
	if err := tx.QueryRow(`SELECT (SELECT count(*) FROM apple_requests WHERE status IN ('pending','executing') AND expires_at>?),
		(SELECT count(*) FROM request_work WHERE created_at>?)`, now, now-time.Hour.Milliseconds()).Scan(&pending, &hour); err != nil {
		return nil, err
	}
	if pending >= requestPendingLimit || hour >= requestHourLimit {
		return nil, ErrRequestLimit
	}
	var device, token string
	err = tx.QueryRow(`SELECT d.id,d.app_push_token FROM request_devices c JOIN devices d ON d.id=c.device_id
		WHERE c.protocol=1 AND c.kind=? AND `+requestPhone+`
		ORDER BY CASE WHEN d.last_seen_at>c.registered_at THEN d.last_seen_at ELSE c.registered_at END DESC,
			c.registered_at DESC, d.created_at DESC, d.id LIMIT 1`, input.Type).Scan(&device, &token)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRequestDevice
	}
	if err != nil {
		return nil, err
	}
	id := uuid.NewString()
	expires := now + int64(input.TTLSeconds)*1000
	due, route := expires, ""
	if token != "" {
		due, route = now, HashToken(strings.ToLower(token))
	}
	sealed, err := s.requestSeal(id, "input", raw)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec("INSERT INTO request_work(id,created_at,due) VALUES(?,?,?)", id, now, due); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(`INSERT INTO apple_requests(id,agent_id,program_id,version_id,device_id,kind,key_hash,route_hash,input,expires_at)
		VALUES(?,nullif(?,''),nullif(?,''),?,?,?,?,?,?,?)`, id, agent, job.ProgramID, version, device, input.Type, key, route, sealed, expires); err != nil {
		return nil, err
	}
	return s.scanRequest(tx.QueryRow(requestSelect+"r.id=?", id))
}
