package model

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Both the public reference and input validation use this catalog. A client
// advertises only those operations it can actually present on this OS.
type DeviceOperation struct {
	Group       string            `json:"group"`
	Params      map[string]string `json:"params"`
	Required    []string          `json:"required,omitempty"`
	Batch       bool              `json:"batch"`
	Notes       string            `json:"notes,omitempty"`
	Remote      bool              `json:"remote"`
	Local       bool              `json:"local"`
	Foreground  bool              `json:"foreground"`
	Permission  string            `json:"permission,omitempty"`
	MinIOS      string            `json:"minIOS"`
	Unavailable string            `json:"unavailable,omitempty"`
}

var DeviceOperations = deviceOperations()

func deviceOperations() map[string]DeviceOperation {
	out := map[string]DeviceOperation{}
	add := func(name, required, optional string, batch bool, notes string) {
		group, _, _ := strings.Cut(name, ".")
		switch group {
		case "reminder", "alarm", "timer":
			group += "s"
		}
		op := DeviceOperation{Group: group, Params: map[string]string{}, Batch: batch, Notes: notes,
			Local: true, Remote: true, Permission: group, MinIOS: "17"}
		if group == "alarms" || group == "timers" {
			op.Permission, op.MinIOS = "alarms", "26"
		}
		if group == "location" {
			op.Foreground = true
		}
		for _, key := range strings.Fields(required + " " + optional) {
			op.Params[key] = fieldType(key)
		}
		op.Required = strings.Fields(required)
		out[name] = op
	}
	const common = "title notes location url timeZone alerts recurrence allDay start"
	const event = common + " calendarId end latitude longitude availability"
	const todo = common + " listId due priority"
	const fields = "from to query fields limit"
	add("calendar.list", "", "", false, "Read calendar IDs, names and write access.")
	add("calendar.events.query", "from to", "calendarIds query fields limit", false, "Window [from,to), up to four years. Returns matching occurrences with opaque IDs; request only needed fields.")
	add("calendar.availability", "from to", "calendarIds minMinutes", false, "Free intervals in [from,to). Excludes cancelled/free events from busy time.")
	add("calendar.event.create", "title start end", event, true, "Defaults to the user's calendar. Use exclusive end for all-day events.")
	add("calendar.event.update", "id", event+" scope", true, "Patch only supplied fields. Replace alerts with an array, [] clears. Null clears recurrence.")
	add("calendar.event.delete", "id", "scope", true, "Default this occurrence only.")
	add("reminders.lists", "", "", false, "Read reminder lists and their IDs.")
	add("reminders.list.create", "title", "", true, "Use the default reminders account.")
	add("reminders.list.update", "id title", "", true, "Rename a reminder list.")
	add("reminders.list.delete", "id", "", false, "Deletes the list and its reminders.")
	add("reminders.query", "", fields+" listIds completed", false, "Optional [from,to) filters by due date. Set completed explicitly to filter.")
	add("reminder.create", "title", todo, true, "A repeating reminder requires due. Add alerts for delivery.")
	add("reminder.update", "id", todo, true, "Only supplied fields change. Use [] to clear alerts and null to clear recurrence.")
	add("reminder.complete", "id", "completed", true, "Defaults to true; pass false to reopen.")
	add("reminder.delete", "id", "", true, "Remove a reminder.")
	add("alarms.list", "", "", false, "Only alarms scheduled by OrbiPin on this device.")
	add("alarm.create", "title", "at time weekdays snoozeMinutes", true, "Use at for one instant OR time for local HH:mm, optionally with repeating weekdays.")
	add("alarm.update", "id", "title at time weekdays snoozeMinutes", true, "Reschedule an OrbiPin alarm.")
	add("alarm.cancel", "id", "", true, "Cancel the schedule.")
	add("alarm.stop", "id", "", true, "Stop this ringing occurrence.")
	add("alarm.snooze", "id", "", true, "Snooze an alerting alarm with configured snooze.")
	add("timers.list", "", "", false, "Only OrbiPin timers on this device.")
	add("timer.start", "durationSeconds", "title", true, "Starts on approval; expires after 120 seconds by default.")
	for _, operation := range []string{"pause", "resume", "cancel", "stop"} {
		add("timer."+operation, "id", "", true, "Requires a compatible current timer state. Stop dismisses an alert.")
	}
	add("location.get", "", "", false, "One precise fix. Returns latitude, longitude, horizontalAccuracy (meters), timestamp. Remote sharing requires map review and may also include placemark (address components) and mapSnapshot (mimeType, width, height, base64). No tracking.")
	return out
}

func fieldType(k string) string {
	switch k {
	case "from", "to", "start", "end", "due", "at", "until":
		return "RFC3339"
	case "time":
		return "HH:mm"
	case "timeZone":
		return "IANA time zone"
	case "url":
		return "HTTP(S) URL"
	case "priority":
		return "integer 0..9"
	case "limit":
		return "integer 1..100 (default 50)"
	case "minMinutes":
		return "integer 1..525600"
	case "durationSeconds":
		return "integer 1..31536000"
	case "snoozeMinutes":
		return "integer 0..1440"
	case "radius":
		return "positive number in meters"
	case "interval":
		return "integer 1..9999"
	case "count":
		return "integer 1..1000000"
	case "offsetMinutes":
		return "nonpositive integer"
	case "weekdays":
		return "integers 1..7 (Sunday=1)"
	case "monthDays", "months", "weeksOfYear", "daysOfYear", "setPositions":
		return "integer[]"
	case "fields", "calendarIds", "listIds":
		return "string[]"
	case "allDay", "completed":
		return "boolean"
	case "latitude", "longitude":
		return "number"
	case "scope":
		return "this|future"
	case "availability":
		return "busy|free|tentative|unavailable"
	case "frequency":
		return "daily|weekly|monthly|yearly"
	case "proximity":
		return "enter|leave"
	case "alerts":
		return "alert[]"
	case "recurrence":
		return "rule or null"
	}
	return "string"
}

func (op DeviceOperation) validate(p map[string]any) error {
	for _, k := range op.Required {
		if p[k] == nil {
			return fmt.Errorf("%s is required", k)
		}
	}
	for k, v := range p {
		spec, ok := op.Params[k]
		if !ok {
			return errors.New("unknown parameter; check the capability reference")
		}
		if op.Group == "reminders" && p["id"] != nil && (k == "start" || k == "due") && v == nil {
			continue
		}
		if k == "title" && (op.Group == "alarms" || op.Group == "timers") {
			if value, ok := v.(string); ok && len(value) > 512 {
				return errors.New("alarm and timer titles must fit in 512 bytes")
			}
		}
		if !validField(k, spec, v) {
			return fmt.Errorf("invalid %s: expected %s", k, spec)
		}
	}
	for _, pair := range [][2]string{{"from", "to"}, {"start", "end"}} {
		if p[pair[0]] != nil && p[pair[1]] != nil {
			a, _ := ParseTime(p[pair[0]].(string))
			b, _ := ParseTime(p[pair[1]].(string))
			if pair[0] == "from" && op.Group == "calendar" && b-a > 4*365*86400000 {
				return errors.New("query window exceeds 1460 days")
			}
			if a >= b {
				return fmt.Errorf("%s must precede %s", pair[0], pair[1])
			}
		}
	}
	if (p["latitude"] == nil) != (p["longitude"] == nil) {
		return errors.New("provide latitude and longitude together")
	}
	if op.Group == "alarms" && op.Params["time"] != "" {
		if p["at"] != nil && (p["time"] != nil || p["weekdays"] != nil) || p["id"] == nil && p["at"] == nil && p["time"] == nil {
			return errors.New("use at or local time with optional weekdays")
		}
	}
	return nil
}

func validField(key, spec string, v any) bool {
	s, isStr := v.(string)
	n, isNum := v.(float64)
	isInt := isNum && n == math.Trunc(n)
	list, isList := v.([]any)
	switch key {
	case "title", "id", "calendarId", "listId":
		return isStr && strings.TrimSpace(s) != "" && len(s) <= 4096
	case "notes", "location":
		return v == nil || isStr
	case "url":
		if v == nil || isStr && s == "" {
			return true
		}
		u, err := url.Parse(s)
		return err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https")
	case "timeZone":
		return v == nil || isStr && s != ""
	case "priority":
		return isInt && n >= 0 && n <= 9
	case "minMinutes":
		return isInt && n >= 1 && n <= 525600
	case "limit":
		return isInt && n >= 1 && n <= 100
	case "offsetMinutes":
		return isInt && n >= -5256000 && n <= 0
	case "longitude":
		return isNum && math.Abs(n) <= 180
	case "latitude":
		return isNum && math.Abs(n) <= 90
	case "time":
		_, err := time.Parse("15:04", s)
		return len(s) == 5 && err == nil
	case "alerts":
		if !isList {
			return false
		}
		for _, item := range list {
			a, ok := item.(map[string]any)
			if !ok {
				return false
			}
			required, optional := "latitude longitude radius proximity", "title"
			if a["at"] != nil {
				required, optional = "at", ""
			} else if a["offsetMinutes"] != nil {
				required, optional = "offsetMinutes", ""
			}
			if !validNested(a, required, optional) {
				return false
			}
		}
		return true
	case "recurrence":
		if v == nil {
			return true
		}
		obj, ok := v.(map[string]any)
		return ok && (obj["until"] == nil || obj["count"] == nil) && validNested(obj, "frequency", "interval weekdays monthDays months weeksOfYear daysOfYear setPositions count until")
	case "weekdays", "monthDays", "months", "weeksOfYear", "daysOfYear", "setPositions":
		bound := map[string]float64{"weekdays": 7, "monthDays": 31, "months": 12, "weeksOfYear": 53, "daysOfYear": 366, "setPositions": 366}[key]
		seen := make(map[float64]bool)
		for _, item := range list {
			val, ok := item.(float64)
			if seen[val] {
				return false
			}
			seen[val] = true
			if !ok || val != math.Trunc(val) || val == 0 || math.Abs(val) > bound || val < 0 && (key == "weekdays" || key == "months") {
				return false
			}
		}
		return isList
	}
	switch spec {
	case "RFC3339":
		_, err := ParseTime(s)
		return err == nil
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "integer 1..31536000":
		return isInt && n > 0 && n <= 31536000
	case "integer 0..1440":
		return isInt && n >= 0 && n <= 1440
	case "positive number in meters":
		return isNum && n > 0 && n <= math.MaxInt32
	case "integer 1..9999":
		return isInt && n > 0 && n <= 9999
	case "integer 1..1000000":
		return isInt && n > 0 && n <= 1000000
	case "string[]":
		for _, item := range list {
			str, ok := item.(string)
			if !ok || str == "" {
				return false
			}
		}
		return isList
	}
	if strings.Contains(spec, "|") {
		return slices.Contains(strings.Split(spec, "|"), s)
	}
	return isStr
}

func validNested(obj map[string]any, required, optional string) bool {
	op := DeviceOperation{Required: strings.Fields(required), Params: map[string]string{}}
	for _, k := range strings.Fields(required + " " + optional) {
		op.Params[k] = fieldType(k)
	}
	return op.validate(obj) == nil
}
