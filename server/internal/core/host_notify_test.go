package core

import (
	"io"
	"strings"
	"testing"

	"github.com/orbipin/orbipin/server/internal/model"
)

func TestHostNotifications(t *testing.T) {
	h := &programHost{data: credentialData{}}
	fields := map[string]any{"key": "start-1", "title": "Reminder", "body": "Ready"}
	if err := h.Notify(fields); err == nil {
		t.Fatal("notification accepted without permission")
	}
	h.program.Permissions.Notifications = true
	h.program.Permissions.Secrets = []string{"approved"}
	if _, _, err := h.Secret("approved"); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"key", "title", "body"} {
		original := fields[key]
		fields[key] = "unknown unit-fixture-value"
		if err := h.Notify(fields); err == nil || strings.Contains(err.Error(), "unit-fixture-value") {
			t.Fatalf("unprotected field %s", key)
		}
		fields[key] = original
	}
	if err := h.Notify(fields); err != nil {
		t.Fatal(err)
	}
	if err := h.Notify(fields); err == nil || len(h.notifications) != 1 {
		t.Fatal("unexpected second alert")
	}
	late := &programHost{data: credentialData{}, program: h.program}
	fields["body"] = "unit-fixture-value"
	if err := late.Notify(fields); err != nil {
		t.Fatal(err)
	}
	if _, _, err := late.Secret("approved"); err == nil || len(late.notifications) != 0 {
		t.Fatal("alert survived credential acquisition")
	}
}

func TestPreviewNotificationsAreStagedOnlyOnSuccess(t *testing.T) {
	var p Preview
	perm := model.Permissions{Notifications: true}
	run := func(src string) error {
		_, err := p.Run(t.Context(), model.ProgramInput{Source: &src, Permissions: &perm}, model.NowMs(), io.Discard)
		return err
	}
	const first = `export function run() { orbipin.notify({key:"ready-1",title:"Finished",body:"Done"});`
	for _, failed := range []string{
		first + ` throw Error("stop"); }`,
		first + ` orbipin.notify({key:"bad",title:"Bad",body:"Also bad"}); }`,
		`export function run() { orbipin.notify({key:"a",title:"New",body:"One",sound:"extra"}); }`,
		`export function run() { orbipin.notify("not an object"); }`,
		`export function run() { orbipin.notify({key:"a",title:"New",body:"One"}, 2); }`,
	} {
		if err := run(first + ` }`); err != nil || len(p.Notifications) != 1 || p.Notifications[0].Key != "ready-1" {
			t.Fatalf("missing notification: %v", err)
		}
		if err := run(failed); err == nil || len(p.Notifications) != 0 {
			t.Fatalf("unexpected staged notification: %v", err)
		}
	}
}

func TestNotificationTapGuardsCredentials(t *testing.T) {
	h := &programHost{data: credentialData{}}
	h.program.Permissions.Notifications = true
	h.program.Permissions.Secrets = []string{"approved"}
	fields := map[string]any{"key": "key", "title": "Title", "body": "Body", "onTap": map[string]any{"url": "myapp://open?value=unit%2Dfixture-value"}}
	if err := h.Notify(fields); err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.Secret("approved"); err == nil || len(h.notifications) != 0 {
		t.Fatal("credential was resolved after stage but alert survived")
	}
	if err := h.Notify(fields); err == nil || strings.Contains(err.Error(), "fixture") {
		t.Fatal("credential leaked through tap")
	}
}
