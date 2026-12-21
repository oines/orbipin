package core

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/model"
)

type alertSender struct {
	fakePush
	t    *testing.T
	opts []apns.SendOptions
	fail bool
}

func (p *alertSender) Send(_ context.Context, token string, payload []byte, opts apns.SendOptions) error {
	if token != "device-token" || opts.Topic != "app.test" || opts.PushType != "alert" || opts.Priority != "10" || opts.NotificationID == "" {
		p.t.Fatal("incorrect app push destination or APNs headers")
	}
	if string(payload) != `{"aps":{"alert":{"title":"Check in","body":"Message content"},"sound":"default"}}` {
		p.t.Fatal("invalid alert payload")
	}
	p.opts = append(p.opts, opts)
	if p.fail {
		return errors.New("private diagnostic: device-token, Message content")
	}
	return nil
}

func TestNotificationDeliveryAfterCommit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, _ := deliveryFixture(t, "app")
		push := &alertSender{t: t, fail: true}
		s.delivery.push = push
		run := func(name, source string) string {
			perm := model.DefaultPermissions()
			perm.Notifications = true
			program, err := s.CreateProgram(model.ProgramInput{Name: &name, Source: &source, Permissions: &perm})
			if err != nil {
				t.Fatal(err)
			}
			id, err := s.ManualRun(program.ID, nil)
			if err != nil {
				t.Fatal(err)
			}
			if count, err := s.ExecuteDueJobs(t.Context(), 1); err != nil || count != 1 {
				t.Fatalf("job %d: %v", count, err)
			}
			return id
		}
		const script = `export function run(){orbipin.notify({key:"check-1",title:"Check in",body:"Message content"});`
		id := run("notify-error", script+` throw Error("stop"); }`)
		s.DrainDelivery(t.Context())
		if len(push.opts) != 0 {
			t.Fatal("failed execution sent an alert")
		}
		failed, err := s.Store.GetJob(id)
		if err != nil || failed.Status == "done" {
			t.Fatal("expected a script error")
		}
		id = run("notify-ok", script+` }`)
		if len(push.opts) != 0 {
			t.Fatal("synchronous APNs delivery")
		}
		s.DrainDelivery(t.Context())
		push.fail = false
		time.Sleep(time.Second)
		s.DrainDelivery(t.Context())
		time.Sleep(time.Minute)
		s.DrainDelivery(t.Context())
		if len(push.opts) != 2 || push.opts[0].NotificationID != push.opts[1].NotificationID {
			t.Fatal("retry lost identity or redelivered an accepted alert")
		}
		job, err := s.Store.GetJob(id)
		if err != nil || job.Status != "done" || job.Attempts != 1 {
			t.Fatal("notification retried program")
		}
		events, err := s.Store.ListEvents(model.EventFilter{Type: "delivery"})
		if err != nil || len(events) != 2 {
			t.Fatalf("unexpected receipts %d: %v", len(events), err)
		}
		for _, e := range events {
			var data map[string]any
			if json.Unmarshal(e.Data, &data) != nil || data["jobId"] != id || data["kind"] != "notification" || data["apnsId"] != push.opts[0].NotificationID {
				t.Fatal("receipt does not identify delivery")
			}
			for _, value := range []string{"check-1", "Check in", "Message content", "device-token", "private diagnostic"} {
				if strings.Contains(e.Message+string(e.Data), value) {
					t.Fatal("delivery receipt exposed private contents")
				}
			}
		}
	})
}

type tapSender struct {
	fakePush
	url   string
	calls int
}

func (p *tapSender) Send(_ context.Context, _ string, payload []byte, _ apns.SendOptions) error {
	p.calls++
	var doc struct {
		OrbiPin struct{ OnTap model.NotificationTap }
	}
	if err := json.Unmarshal(payload, &doc); err != nil {
		return err
	}
	p.url = doc.OrbiPin.OnTap.URL
	return errors.New("transient error: " + p.url)
}

func TestNotifyTapFromScriptToAPNs(t *testing.T) {
	s, _, _ := deliveryFixture(t, "app")
	push := &tapSender{}
	s.delivery.push = push
	name := "tap-alert"
	source := `export function run(){orbipin.notify({key:"stable",title:"Ready",body:"Details",onTap:{url:"weixin://detail/private?source=1&n=2"}});}`
	permissions := model.Permissions{Notifications: true}
	p, err := s.CreateProgram(model.ProgramInput{Name: &name, Source: &source, Permissions: &permissions})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ManualRun(p.ID, nil); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ExecuteDueJobs(t.Context(), 1); err != nil || n != 1 {
		t.Fatalf("execute %d: %v", n, err)
	}
	s.DrainDelivery(t.Context())
	if push.calls != 1 || push.url != "weixin://detail/private?source=1&n=2" {
		t.Fatal("tap destination changed or disappeared")
	}
	events, err := s.Store.ListEvents(model.EventFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if strings.Contains(e.Message+string(e.Data), "weixin://") {
			t.Fatal("tap target exposed by a delivery event")
		}
	}
}

type actionSender struct {
	fakePush
	t  *testing.T
	id string
}

func (p *actionSender) Send(_ context.Context, _ string, payload []byte, opts apns.SendOptions) error {
	var doc struct {
		OrbiPin struct{ OnTap map[string]string }
	}
	if json.Unmarshal(payload, &doc) != nil || len(doc.OrbiPin.OnTap) != 1 || doc.OrbiPin.OnTap["notificationId"] != opts.NotificationID || opts.NotificationID == "" || strings.Contains(string(payload), "private") {
		p.t.Fatal("expected an opaque notification reference only")
	}
	p.id = opts.NotificationID
	return nil
}

func TestNotificationActionOnlyOnConfirmedTap(t *testing.T) {
	s, _, device := deliveryFixture(t, "app")
	sender := &actionSender{t: t}
	s.delivery.push = sender
	name := "actions"
	source := `export function run(){orbipin.notify({key:"tap",title:"Title",body:"Confirm",onTap:{actionId:"private-action",params:{what:"private"}}})}`
	permissions := model.Permissions{Notifications: true}
	triggers := []model.TriggerInput{{Kind: "action", Config: map[string]any{"actionId": "private-action"}}}
	p, err := s.CreateProgram(model.ProgramInput{Name: &name, Source: &source, Permissions: &permissions, Triggers: &triggers})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ManualRun(p.ID, nil); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ExecuteDueJobs(t.Context(), 1); err != nil || n != 1 {
		t.Fatal("initial run", err)
	}
	s.DrainDelivery(t.Context())
	if sender.id == "" {
		t.Fatal("missing APNs action")
	}
	if n, err := s.ExecuteDueJobs(t.Context(), 1); err != nil || n != 0 {
		t.Fatal("delivery triggered the action")
	}
	events, err := s.Store.ListEvents(model.EventFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		data := e.Message + string(e.Data)
		if strings.Contains(data, "private") || strings.Contains(data, sender.id) {
			t.Fatal("private action or reference in log")
		}
	}
	if err := s.Store.SubmitNotificationAction(device, sender.id); err != nil {
		t.Fatal(err)
	}
}
