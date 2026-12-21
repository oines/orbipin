package model

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/orbipin/orbipin/server/internal/apns"
)

// ParseNotification accepts only the public JS fields. Never reflect supplied
// names or values into an error, which could be persisted in program history.
func ParseNotification(input map[string]any) (Notification, error) {
	for key := range input {
		switch key {
		case "key", "title", "body", "onTap":
		default:
			return Notification{}, errors.New("notify accepts only key, title, body and onTap")
		}
	}
	var n Notification
	n.Key, _ = input["key"].(string)
	n.Title, _ = input["title"].(string)
	n.Body, _ = input["body"].(string)
	if tap, present := input["onTap"]; present {
		fields, ok := tap.(map[string]any)
		if !ok {
			return Notification{}, errors.New("notify.onTap requires an object")
		}
		if raw, opens := fields["url"]; opens {
			target, valid := raw.(string)
			if len(fields) != 1 || !valid || target == "" {
				return Notification{}, errors.New("notify.onTap.url must be the only target")
			}
			n.OnTap = &NotificationTap{URL: target}
		} else {
			id, _ := fields["actionId"].(string)
			n.OnTap = &NotificationTap{ActionID: id}
			if values, found := fields["params"]; found {
				args, valid := values.(map[string]any)
				if !valid || len(fields) != 2 || len(args) > 16 {
					return Notification{}, errors.New("notify.onTap requires actionId and optional string params")
				}
				n.OnTap.Params = make(map[string]string, len(args))
				for key, value := range args {
					text, ok := value.(string)
					if !ok {
						return Notification{}, errors.New("notify.onTap.params must contain strings")
					}
					n.OnTap.Params[key] = text
				}
			} else if len(fields) != 1 {
				return Notification{}, errors.New("notify.onTap requires one target")
			}
		}
	}
	if err := n.Validate(); err != nil {
		return Notification{}, err
	}
	return n, nil
}

func (n Notification) Validate() error {
	for _, field := range []struct {
		name, value string
		max         int
	}{
		{"key", n.Key, 120}, {"title", n.Title, 60}, {"body", n.Body, 200},
	} {
		v := field.value
		if len(v) > field.max*utf8.UTFMax || strings.TrimSpace(v) == "" ||
			!utf8.ValidString(v) || utf8.RuneCountInString(v) > field.max {
			return fmt.Errorf("notify.%s must be a nonblank string of 1..%d characters", field.name, field.max)
		}
		for _, r := range v {
			if unicode.IsControl(r) || unicode.In(r, unicode.Bidi_Control, unicode.Zl, unicode.Zp) {
				return fmt.Errorf("notify.%s cannot contain control characters or line breaks", field.name)
			}
		}
	}
	tap := n.OnTap
	if tap == nil {
		return nil
	}
	if tap.URL != "" {
		if tap.ActionID != "" || tap.Params != nil {
			return errors.New("notify.onTap cannot combine url and actionId")
		}
		_, err := apns.AlertPayloadWithURL(n.Title, n.Body, tap.URL)
		return err
	}
	if tap.ActionID == "" || tap.ActionID != strings.TrimSpace(tap.ActionID) || len(tap.ActionID) > 80 ||
		!utf8.ValidString(tap.ActionID) || strings.ContainsRune(tap.ActionID, 0) || len(tap.Params) > 16 {
		return errors.New("notify.onTap requires an actionId of 1..80 bytes and up to 16 parameters")
	}
	for key, value := range tap.Params {
		if len(key) > 64 || len(value) > 256 || !utf8.ValidString(key) || !utf8.ValidString(value) {
			return errors.New("notify.onTap.params keys and values must fit in 64 and 256 bytes")
		}
	}
	return nil
}
