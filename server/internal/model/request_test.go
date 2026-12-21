package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRequestSchema(t *testing.T) {
	tests := []struct {
		kind, body string
		ok         bool
	}{
		{"calendar.event.create", `{"title":"Review","start":"2027-01-01T10:00:00Z","end":"2027-01-01T12:00:00Z","alerts":[{"offsetMinutes":-30},{"at":"2027-01-01T08:30:00Z"}],"recurrence":{"frequency":"weekly","weekdays":[2,3],"count":8}}`, true},
		{"calendar.event.create", `{"title":"Review","start":"tomorrow","end":"soon"}`, false},
		{"calendar.event.update", `{"id":"event","recurrence":null,"scope":"future","alerts":[]}`, true},
		{"calendar.events.query", `{"from":"2027-01-02T00:00:00Z","to":"2027-01-01T00:00:00Z"}`, false},
		{"reminder.create", `{"title":"Get milk","alerts":[{"proximity":"enter","latitude":20,"longitude":120,"radius":150}]}`, true},
		{"reminder.create", `{"title":"Get milk","alerts":[{"offsetMinutes":-15,"at":"2027-01-01T00:00:00Z"}]}`, false},
		{"reminder.complete", `{"id":"task","completed":false}`, true},
		{"alarm.create", `{"title":"Wake","time":"07:30","weekdays":[1,2],"snoozeMinutes":0}`, true},
		{"alarm.create", `{"title":"Wake","time":"07:30","weekdays":[2,2]}`, false},
		{"alarm.create", `{"title":"Wake","time":"07:30","at":"2027-01-01T07:30:00Z"}`, false},
		{"alarm.create", `{"title":"Wake","time":"25:01"}`, false},
		{"timer.start", `{"durationSeconds":0}`, false},
		{"timer.start", `{"durationSeconds":600}`, true},
		{"location.get", `{}`, true},
		{"location.get", `{"background":true}`, false},
		{"unknown", `{}`, false},
	}
	for _, tt := range tests {
		var p map[string]any
		if err := json.Unmarshal([]byte(tt.body), &p); err != nil {
			t.Fatal(err)
		}
		r, err := ParseRequest(map[string]any{"key": "k", "reason": "purpose", "type": tt.kind, "params": p})
		if (err == nil) != tt.ok || err == nil && r.TTLSeconds == 0 {
			t.Errorf("parse %s %s: %v", tt.kind, tt.body, err)
		}
	}
}
func TestRequestEnvelope(t *testing.T) {
	r := map[string]any{"key": "batch", "type": "reminder.create", "reason": "review", "items": []map[string]any{{"title": "one"}, {"title": "two"}}}
	if _, err := ParseRequest(r); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]any{"params": map[string]any{}, "key": "", "items": []any{}, "type": "location.get", "ttlSeconds": 86401, "source": "spoofed", "reason": strings.Repeat("x", 241)} {
		old, has := r[k]
		r[k] = v
		if _, err := ParseRequest(r); err == nil {
			t.Errorf("accepted invalid field %s", k)
		}
		if has {
			r[k] = old
		} else {
			delete(r, k)
		}
	}
}
