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

type requestSender struct {
	fakePush
	t         *testing.T
	requestID string
	attempts  int
}

func (p *requestSender) Send(_ context.Context, token string, payload []byte, opts apns.SendOptions) error {
	if token != "device-token" || opts.NotificationID != p.requestID || opts.Topic != "app.test" || opts.Priority != "10" || opts.PushType != "alert" {
		p.t.Fatal("invalid APNs request route")
	}
	var decoded struct {
		OrbiPin struct{ OnTap map[string]string }
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return err
	}
	if len(decoded.OrbiPin.OnTap) != 1 || decoded.OrbiPin.OnTap["requestId"] != p.requestID || strings.Contains(string(payload), "PRIVATE") {
		p.t.Fatal("unexpected APNs payload")
	}
	p.attempts++
	if p.attempts == 1 {
		return errors.New("PRIVATE temporary failure")
	}
	return nil
}

func TestDeviceRequestAPNsRetryAndPrivacy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _, d := deliveryFixture(t, "app")
		if err := s.Store.SetDeviceAdmin(d, true); err != nil {
			t.Fatal(err)
		}
		if err := s.Store.RegisterRequestDevice(d, 1, []string{"calendar.list"}); err != nil {
			t.Fatal(err)
		}
		_, a, err := s.Store.CreateToken("PRIVATE", "agent", nil)
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.Store.CreateRequest(a.ID, model.RequestInput{Type: "calendar.list", Reason: "PRIVATE reason", Key: "PRIVATE key"})
		if err != nil {
			t.Fatal(err)
		}
		push := &requestSender{t: t, requestID: r.ID}
		s.delivery.push = push
		s.DrainDelivery(t.Context())
		time.Sleep(time.Second)
		s.DrainDelivery(t.Context())
		time.Sleep(time.Minute)
		s.DrainDelivery(t.Context())
		if push.attempts != 2 {
			t.Fatal("invalid retries", push.attempts)
		}
		got, err := s.Store.GetRequest(a.ID, r.ID)
		if err != nil || got.Status != "pending" {
			t.Fatal("APNs receipt changed request", err)
		}
		events, err := s.Store.ListEvents(model.EventFilter{})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			if strings.Contains(e.Message+string(e.Data), "PRIVATE") || strings.Contains(e.Message+string(e.Data), r.ID) {
				t.Fatal("event leaked private request")
			}
		}
	})
}
