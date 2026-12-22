package model

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/orbipin/orbipin/server/internal/apns"
)

func QuickRequestKind(kind string) bool {
	switch kind {
	case "timer.start", "alarm.create", "reminder.create", "calendar.event.create":
		return true
	}
	return false
}

func shortRequestText(v string, limit int) bool {
	return strings.TrimSpace(v) != "" && len([]rune(v)) <= limit && strings.IndexFunc(v, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func (r Request) NotificationPreview() *apns.RequestPreview {
	if !QuickRequestKind(r.Type) || r.Items != nil || !shortRequestText(r.Source, 32) {
		return nil
	}
	p := r.Params
	if DeviceOperations[r.Type].validate(p) != nil {
		return nil
	}
	title, _ := p["title"].(string)
	if (r.Type != "timer.start" || p["title"] != nil) && !shortRequestText(title, 40) {
		return nil
	}
	preview := func(key string, values ...string) *apns.RequestPreview {
		return &apns.RequestPreview{Key: "request.quick." + key, Args: append([]string{r.Source}, values...)}
	}
	// The client verifies the same allowlist after unlocking and fetching
	// the current request. Everything else requires the full review sheet.
	switch r.Type {
	case "timer.start":
		duration := int(p["durationSeconds"].(float64))
		if len(p) == 1 {
			return preview("timer", strconv.Itoa(duration))
		}
		if len(p) == 2 && title != "" {
			return preview("namedTimer", title, strconv.Itoa(duration))
		}
	case "alarm.create":
		if len(p) == 2 {
			if at, ok := p["at"].(string); ok {
				return preview("alarmAt", title, at)
			}
			if t, ok := p["time"].(string); ok {
				return preview("alarmTime", title, t)
			}
		}
	case "reminder.create":
		if len(p) == 1 {
			return preview("reminder", title)
		}
		if due, ok := p["due"].(string); len(p) == 2 && ok {
			return preview("reminderDue", title, due)
		}
	case "calendar.event.create":
		if len(p) == 3 {
			return preview("event", title, p["start"].(string), p["end"].(string))
		}
	}
	return nil
}
