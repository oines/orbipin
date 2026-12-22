package store

import (
	"encoding/json"
	"strings"

	"github.com/orbipin/orbipin/server/internal/model"
)

// EventKit identifiers, local occurrence references and AlarmKit UUIDs are
// meaningful only at their source. Scope correlations to the same principal
// and object family; an Agent must not be able to probe another Agent's IDs.
func requestObject(kind string) string {
	switch {
	case kind == "calendar.list":
		return "calendar"
	case strings.HasPrefix(kind, "calendar."):
		return "event"
	case strings.HasPrefix(kind, "reminders.list"):
		return "list"
	case strings.HasPrefix(kind, "reminder"):
		return "reminder"
	case strings.HasPrefix(kind, "alarm"):
		return "alarm"
	case strings.HasPrefix(kind, "timer"):
		return "timer"
	default:
		return ""
	}
}

func requestRefs(scope, kind string, row map[string]any, refs map[string]bool) {
	add := func(domain string, value any) {
		if id, ok := value.(string); ok && id != "" && len(id) <= 4096 {
			refs[HashToken(scope+"\x00"+domain+"\x00"+id)] = true
		}
	}
	add(requestObject(kind), row["id"])
	add("calendar", row["calendarId"])
	add("list", row["listId"])
	for _, name := range []string{"list", "calendar"} {
		if ids, ok := row[name+"Ids"].([]any); ok {
			for _, id := range ids {
				add(name, id)
			}
		}
	}
}

func (tx *transaction) indexRequestResult(r *requestRecord, result model.RequestResult) error {
	if (result.Status != "completed" && result.Status != "partial") || len(result.Data) == 0 || requestObject(r.Type) == "" {
		return nil
	}
	var data any
	if err := json.Unmarshal(result.Data, &data); err != nil {
		return err
	}
	refs := map[string]bool{}
	scope := r.agent + "/" + r.version
	switch value := data.(type) {
	case map[string]any:
		requestRefs(scope, r.Type, value, refs)
	case []any:
		for _, item := range value {
			fields, _ := item.(map[string]any)
			if r.Items != nil {
				if fields["status"] != "completed" && fields["status"] != "partial" {
					continue
				}
				fields, _ = fields["data"].(map[string]any)
			}
			requestRefs(scope, r.Type, fields, refs)
			if len(refs) > 1000 {
				return ErrRequestLimit
			}
		}
	}
	if len(refs) > 1000 {
		return ErrRequestLimit
	}
	if len(refs) > 0 {
		args := make([]any, 0, 2*len(refs))
		for key := range refs {
			args = append(args, r.ID, key)
		}
		placeholders := strings.TrimSuffix(strings.Repeat("(?,?),", len(refs)), ",")
		if _, err := tx.Exec("INSERT INTO request_references(request_id,ref_hash) VALUES "+placeholders, args...); err != nil {
			return err
		}
	}
	return nil
}

// Mixed devices or ambiguous identifiers require a fresh query. Never
// broadcast object IDs to all the devices, even when the original is offline.
func (tx *transaction) requestOwner(input model.RequestInput, agent, version string, multiple bool) (string, error) {
	refs := map[string]bool{}
	scope := agent + "/" + version
	requestRefs(scope, input.Type, input.Params, refs)
	for _, row := range input.Items {
		requestRefs(scope, input.Type, row, refs)
	}
	if len(refs) == 0 {
		return "", nil
	}
	if len(refs) > 1000 {
		return "", ErrRequestReference
	}
	// Match a whole batch with one lookup, including the single-source
	// constraint across all parent list/calendar and record IDs.
	args := []any{agent, version}
	for key := range refs {
		args = append(args, key)
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(refs)), ",")
	var minID, maxID string
	var matches int
	err := tx.QueryRow(`SELECT coalesce(min(r.device_id),''),coalesce(max(r.device_id),''),count(distinct i.ref_hash)
        FROM request_references i JOIN apple_requests r ON r.id=i.request_id
        WHERE coalesce(r.agent_id,'')=? AND r.version_id=? AND i.ref_hash IN (`+placeholders+`)`, args...).Scan(&minID, &maxID, &matches)
	if err != nil {
		return "", err
	}
	if minID != maxID || (multiple && matches != len(refs)) {
		return "", ErrRequestReference
	}
	return minID, nil
}
