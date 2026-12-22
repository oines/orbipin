package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRequestNotificationAllowlist(t *testing.T) {
	for _, test := range []struct{ kind, input, want string }{
		{"timer.start", `{"durationSeconds":1500}`, "timer"},
		{"timer.start", `{"title":"Tea","durationSeconds":300}`, "namedTimer"},
		{"alarm.create", `{"title":"Wake","time":"07:30"}`, "alarmTime"},
		{"alarm.create", `{"title":"Wake","at":"2099-12-01T07:30:00Z"}`, "alarmAt"},
		{"reminder.create", `{"title":"Mail"}`, "reminder"},
		{"reminder.create", `{"title":"Mail","due":"2099-01-01T08:00:00Z"}`, "reminderDue"},
		{"calendar.event.create", `{"title":"Plan","start":"2099-01-01T08:00:00Z","end":"2099-01-01T09:00:00Z"}`, "event"},
		{"calendar.event.create", `{"title":"Plan","start":"2099-01-01T08:00:00Z","end":"2099-01-01T09:00:00Z","location":"PRIVATE"}`, ""},
		{"reminder.create", `{"title":"Mail","notes":"PRIVATE"}`, ""},
		{"reminder.create", `{"title":"Mail","priority":1}`, ""},
		{"timer.start", `{"durationSeconds":60,"title":"title\nPRIVATE"}`, ""},
		{"alarm.create", `{"title":"Wake","time":"07:30","weekdays":[1]}`, ""},
		{"alarm.cancel", `{"id":"PRIVATE"}`, ""},
		{"location.get", `{}`, ""},
	} {
		r := Request{Source: "Agent", RequestInput: RequestInput{Type: test.kind, Reason: "PRIVATE"}}
		if err := json.Unmarshal([]byte(test.input), &r.Params); err != nil {
			t.Fatal(err)
		}
		p := r.NotificationPreview()
		if test.want == "" && p != nil || test.want != "" && (p == nil || p.Key != "request.quick."+test.want) {
			t.Fatalf("%s %s: %#v", test.kind, test.input, p)
		}
		if raw, _ := json.Marshal(p); strings.Contains(string(raw), "PRIVATE") {
			t.Fatal("disclosed hidden content")
		}
		r.Items = []map[string]any{r.Params}
		if r.NotificationPreview() != nil {
			t.Fatal("quick approval of batch")
		}
	}
}
