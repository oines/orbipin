package model

import "testing"

func TestDeviceRequestCatalog(t *testing.T) {
	if len(DeviceOperations) != 28 {
		t.Fatalf("device request catalog: %d operations", len(DeviceOperations))
	}
	for name, spec := range DeviceOperations {
		if spec.MinIOS == "" || spec.Group == "" || spec.Notes == "" || !spec.Remote {
			t.Errorf("%s: incomplete operation descriptor", name)
		}
		for _, key := range spec.Required {
			if spec.Params[key] == "" {
				t.Errorf("%s: missing type for %s", name, key)
			}
		}
	}
	for _, name := range []string{"device.info", "health.query", "home.run", "weather.current", "clipboard.copy"} {
		req := RequestInput{Type: name, Key: "test", Reason: "Removed capability"}
		if err := req.Normalize(); err == nil || err.Error() != "unknown device operation" {
			t.Errorf("unexpected request support for %s: %v", name, err)
		}
	}
}
