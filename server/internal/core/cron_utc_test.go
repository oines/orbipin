package core

import (
	"testing"
	"time"
)

func TestCronAlwaysSchedulesUTC(t *testing.T) {
	prior := time.Local
	time.Local = time.FixedZone("ServerTime", 8*3600)
	defer func() { time.Local = prior }()
	now := time.Date(2026, 12, 10, 7, 45, 0, 0, time.UTC)
	got, err := nextCronRun(map[string]any{"expr": "0 8 * * *"}, now.UnixMilli())
	if err != nil || got != now.Add(15*time.Minute).UnixMilli() {
		t.Fatalf("next cron time=%s err=%v", time.UnixMilli(got).UTC(), err)
	}
}
