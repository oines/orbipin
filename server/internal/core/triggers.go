package core

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/cron"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

func normalizeTriggers(inputs []model.TriggerInput, now int64) ([]store.TriggerSpec, error) {
	specs := make([]store.TriggerSpec, 0, len(inputs))
	for i, t := range inputs {
		spec := store.TriggerSpec{Kind: t.Kind, Config: map[string]any{}, Enabled: true}
		switch t.Kind {
		case "interval":
			seconds, ok := intervalSeconds(t.Config)
			if !ok {
				return nil, apperr.BadRequest("invalid_trigger", "triggers[%d]: interval.everySeconds must be an integer between 1 and 2592000", i)
			}
			spec.Config["everySeconds"] = seconds
			next := now + seconds*1000
			spec.NextRunAtMs = &next
		case "cron":
			expr, _ := t.Config["expr"].(string)
			spec.Config["expr"] = strings.Join(strings.Fields(expr), " ")
			next, err := nextCronRun(spec.Config, now)
			if err != nil {
				return nil, apperr.BadRequest("invalid_trigger", "triggers[%d]: %v", i, err)
			}
			spec.NextRunAtMs = &next
		case "webhook":
			// The store assigns a URL when it creates a new hook.
		case "action":
			actionID, _ := t.Config["actionId"].(string)
			actionID = strings.TrimSpace(actionID)
			if actionID == "" || len(actionID) > 80 {
				return nil, apperr.BadRequest("invalid_trigger", "triggers[%d]: action.actionId is required", i)
			}
			spec.Config["actionId"] = actionID
		default:
			return nil, apperr.BadRequest("invalid_trigger", "triggers[%d]: unsupported kind %q", i, t.Kind)
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func intervalSeconds(config map[string]any) (int64, bool) {
	seconds, ok := numericValue(config["everySeconds"])
	if !ok || seconds < 1 || seconds > 30*24*3600 || math.Trunc(seconds) != seconds {
		return 0, false
	}
	return int64(seconds), true
}

func numericValue(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

func nextRunForTrigger(t model.Trigger, nowMs int64) (int64, error) {
	switch t.Kind {
	case "interval":
		secs, ok := intervalSeconds(t.Config)
		if !ok {
			return 0, errors.New("invalid interval")
		}
		everyMs := secs * 1000
		base := nowMs
		if t.NextRunAtMs != nil && *t.NextRunAtMs > 0 {
			base = *t.NextRunAtMs
		}
		next := base + everyMs
		if next <= nowMs {
			// Skip missed slots and only schedule the next future slot.
			skipped := (nowMs-next)/everyMs + 1
			next += skipped * everyMs
		}
		return next, nil
	case "cron":
		return nextCronRun(t.Config, nowMs)
	default:
		return 0, errors.New("not a schedule trigger")
	}
}

func nextCronRun(config map[string]any, nowMs int64) (int64, error) {
	expr, _ := config["expr"].(string)
	schedule, err := cron.Parse(expr)
	if err != nil {
		return 0, err
	}
	next := schedule.Next(time.UnixMilli(nowMs).UTC())
	if next.IsZero() || next.UnixMilli() <= nowMs {
		return 0, errors.New("cron expression never fires")
	}
	return next.UnixMilli(), nil
}

func cronTooFrequent(config map[string]any, minSeconds int64) bool {
	expr, _ := config["expr"].(string)
	schedule, err := cron.Parse(expr)
	if err != nil {
		return false
	}
	return schedule.TooFrequent(int((minSeconds + 59) / 60))
}
