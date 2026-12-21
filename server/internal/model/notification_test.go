package model

import (
	"strings"
	"testing"
)

func TestParseNotification(t *testing.T) {
	input := map[string]any{"key": strings.Repeat("甲", 120), "title": strings.Repeat("乙", 60), "body": strings.Repeat("丙", 200)}
	if _, err := ParseNotification(input); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"key", "title", "body"} {
		original := input[key].(string)
		for _, bad := range []any{nil, false, 3, " ", original + "!", "a\nb", "a\tb", "b\u0085", "c\x00", "\u202eflip", "\u2028after"} {
			input[key] = bad
			if _, err := ParseNotification(input); err == nil {
				t.Fatalf("accepted %s=%q", key, bad)
			}
		}
		input[key] = original
	}
	input["private-value"] = true
	if _, err := ParseNotification(input); err == nil || strings.Contains(err.Error(), "private-value") {
		t.Fatal("unknown input accepted or logged")
	}
}

func TestParseNotificationTap(t *testing.T) {
	fields := map[string]any{"key": "1", "title": "查看", "body": "打开详情", "onTap": map[string]any{"url": "myapp://"}}
	if n, err := ParseNotification(fields); err != nil || n.TapURL() != "myapp://" {
		t.Fatal("missing tap", err)
	}
	for _, v := range []any{
		nil, "string", false, 1, map[string]any{},
		map[string]any{"other": "sensitive"},
		map[string]any{"url": "myapp://", "actionId": "sensitive"},
		map[string]any{"url": true},
		map[string]any{"url": "javascript:sensitive"},
		map[string]any{"url": "https://sensitive/%0A"},
		map[string]any{"url": "myapp://sensitive/" + strings.Repeat("x", 4030)},
	} {
		fields["onTap"] = v
		if _, err := ParseNotification(fields); err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("invalid target allowed or exposed: %v", err)
		}
	}
}

func TestNotificationActionShape(t *testing.T) {
	fields := map[string]any{"key": "k", "title": "T", "body": "B", "onTap": map[string]any{"actionId": "run"}}
	if n, err := ParseNotification(fields); err != nil || n.OnTap.ActionID != "run" {
		t.Fatal(err)
	}
	for _, tap := range []map[string]any{
		{"url": "myapp://", "actionId": "run"}, {"url": "", "actionId": "run"}, {"actionId": "run", "params": nil},
		{"actionId": false}, {"actionId": " "}, {"actionId": "run", "params": map[string]any{"id": 42}},
		{"actionId": "run", "params": map[string]any{"id": strings.Repeat("x", 257)}},
		{"actionId": "run", "other": "sensitive"}, {"notificationId": "sensitive"},
	} {
		fields["onTap"] = tap
		if _, err := ParseNotification(fields); err == nil || strings.Contains(err.Error(), "sensitive") {
			t.Fatal("invalid action accepted or leaked")
		}
	}
}
