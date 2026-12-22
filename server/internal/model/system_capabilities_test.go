package model

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestSystemCapabilityBundleTracksCatalog(t *testing.T) {
	got, err := os.ReadFile("../../../apple/OrbiPinApp/Resources/SystemCapabilities.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.MarshalIndent(SystemCapabilities, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.TrimSpace(got), want) {
		t.Fatal("iOS catalog is stale, run go generate ./server/internal/model")
	}
}

func TestSignedGroupsRemainLocalAndCanBeDisabledForLegacyClients(t *testing.T) {
	previous := signedSystemGroups
	defer func() { signedSystemGroups = previous }()
	signedSystemGroups = ""
	legacy := systemCapabilities()
	count := 0
	for id, op := range SystemCapabilities {
		old := legacy[id]
		if !op.Local || op.Unavailable != "" {
			t.Fatalf("standard catalog disabled %q", id)
		}
		switch op.Group {
		case "weather", "health", "home":
			count++
			if op.Remote || old.Remote || old.Local || old.Unavailable == "" {
				t.Errorf("unexpected availability of %q", id)
			}
			if op.Group != "weather" && (op.Permission != op.Group || !op.Foreground) {
				t.Errorf("%q needs permission and a foreground action", id)
			}
		default:
			if !old.Local {
				t.Errorf("legacy fallback lost %q", id)
			}
		}
	}
	if count != 12 {
		t.Fatalf("expected 12 entitlement-dependent operations, got %d", count)
	}
}

func TestSystemCapabilitiesKeepLocalActionsOutOfDeviceRequests(t *testing.T) {
	if len(DeviceOperations) != 28 || len(SystemCapabilities) != 78 {
		t.Fatalf("catalog size: %d remote and %d total", len(DeviceOperations), len(SystemCapabilities))
	}
	local := map[string]int{}
	for name, spec := range SystemCapabilities {
		if spec.MinIOS == "" || spec.Group == "" || spec.Notes == "" || (!spec.Local && spec.Unavailable == "") {
			t.Errorf("%s: incomplete availability", name)
		}
		for _, key := range spec.Required {
			if spec.Params[key] == "" {
				t.Errorf("%s: missing type for %s", name, key)
			}
		}
		_, registered := DeviceOperations[name]
		if registered != spec.Remote {
			t.Errorf("%s: request registry mismatch", name)
		}
		if spec.Remote {
			continue
		}
		local[spec.Group]++
		req := RequestInput{Type: name, Key: "catalog", Reason: "Test registration"}
		if err := req.Normalize(); err == nil || err.Error() != "unknown device operation" {
			t.Errorf("%s accepted remote registration: %v", name, err)
		}
	}
	if len(local) != 14 {
		t.Fatalf("expected fourteen new groups: %v", local)
	}
	for _, name := range []string{"clipboard.paste", "camera.capture", "photos.pick", "contacts.pick", "phone.dial", "files.pick", "mail.compose", "device.storage", "shortcuts.run"} {
		if !SystemCapabilities[name].Foreground {
			t.Errorf("%s needs visible app", name)
		}
	}
}
