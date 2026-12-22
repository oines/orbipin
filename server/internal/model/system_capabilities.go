package model

import (
	"slices"
	"strings"
)

//go:generate go run ./cmd/systemcatalog

// SystemCapabilities includes operations that a user can invoke locally. Only
// DeviceOperations can be registered, routed or submitted to POST /requests.
var SystemCapabilities = systemCapabilities()

// This matches the iOS app target. Deployments supporting only legacy profiles
// can omit these groups via the Go linker (docs/system-apis.md).
var signedSystemGroups = "weather,health,home"

func systemCapabilities() map[string]DeviceOperation {
	out := make(map[string]DeviceOperation)
	for id, spec := range DeviceOperations {
		out[id] = spec
	}
	add := func(group, name, required, optional, permission string, foreground bool, notes string) {
		if _, exists := out[name]; exists {
			panic("duplicate operation " + name)
		}
		op := DeviceOperation{Group: group, Params: map[string]string{}, Required: strings.Fields(required),
			Local: true, Foreground: foreground, Permission: permission, MinIOS: "17", Notes: notes}
		switch group {
		case "weather", "health", "home":
			if !slices.Contains(strings.Split(signedSystemGroups, ","), group) {
				op.Local = false
				op.Unavailable = "requires " + map[string]string{"weather": "WeatherKit", "health": "HealthKit", "home": "HomeKit"}[group] + " entitlement and corresponding app build"
			}
		}
		switch name {
		case "intelligence.generate":
			op.MinIOS = "26"
		case "intelligence.translate":
			op.MinIOS = "18"
		}
		for _, k := range strings.Fields(required + " " + optional) {
			op.Params[k] = fieldType(k)
			switch k {
			case "base64":
				op.Params[k] = "base64 data"
			case "fromLatitude", "fromLongitude", "toLatitude", "toLongitude", "value":
				op.Params[k] = "number"
			case "days":
				op.Params[k] = "integer 1..10"
			case "hours":
				op.Params[k] = "integer 1..24"
			case "milliliters":
				op.Params[k] = "integer 1..10000"
			case "delaySeconds":
				op.Params[k] = "integer 1..31536000"
			case "hex":
				op.Params[k] = "hexadecimal string"
			case "service", "characteristic":
				op.Params[k] = "Bluetooth UUID"
			case "recipients":
				op.Params[k] = "string[]"
			}
		}
		out[name] = op
	}
	add("device", "device.info", "", "", "", false, "OS version, generic model, language and time zone. No device identifier.")
	add("device", "device.battery", "", "", "", false, "Battery level (0..1 or null), charging state and Low Power Mode.")
	add("device", "device.storage", "", "", "", true, "Displays disk capacity only on this device. Returns displayed status, never capacity.")
	add("device", "device.network", "", "", "", false, "Network path status and interface class, not an Internet reachability test.")
	add("interaction", "clipboard.copy", "text", "", "", true, "Write plain text to the system pasteboard.")
	add("interaction", "clipboard.paste", "", "", "", true, "Read text after the user confirms the system Paste control.")
	add("interaction", "haptics.play", "", "style", "", true, "Feedback style light, medium, heavy, success, warning or error. Hardware dependent.")
	add("maps", "maps.geocode", "address", "", "", false, "Forward geocode an address.")
	add("maps", "maps.reverse", "latitude longitude", "", "", false, "Reverse geocode the provided coordinates.")
	add("maps", "maps.search", "query latitude longitude", "radius limit", "", false, "Search near a point. Radius in meters, default 5000.")
	add("maps", "maps.route", "fromLatitude fromLongitude toLatitude toLongitude", "transport", "", false, "Route distance and expected travel time. transport is walking or driving.")
	add("weather", "weather.current", "latitude longitude", "", "", false, "Current temperature and conditions. Requires WeatherKit attribution.")
	add("weather", "weather.hourly", "latitude longitude", "hours", "", false, "Hourly forecast. Requires WeatherKit attribution.")
	add("weather", "weather.daily", "latitude longitude", "days", "", false, "Daily forecast. Requires WeatherKit attribution.")
	add("health", "health.query", "metric from to", "limit", "health", true, "Samples for steps, distance, energy, heartRate or water.")
	add("health", "health.statistics", "metric from to", "", "health", true, "Total or average over a date interval.")
	add("health", "health.workouts", "from to", "limit", "health", true, "List workouts and duration.")
	add("health", "health.water", "milliliters", "at", "health", true, "Record dietary water.")
	add("files", "photos.pick", "", "", "", true, "Choose one image using the system picker. Returns a local reference.")
	add("files", "camera.capture", "", "", "camera", true, "Capture a photo with the system camera. Returns a local reference.")
	add("files", "files.pick", "", "", "", true, "Choose one file (up to 2 MiB). Returns reference; also base64 when <= 40 KiB.")
	add("files", "files.export", "filename", "reference base64", "", true, "Choose a destination. Pass either a reference or inline base64.")
	add("files", "share.present", "", "text reference", "", true, "System share sheet for either plain text or a local file reference.")
	add("vision", "vision.ocr", "", "reference base64", "", false, "Recognize image text on device. Pass either a reference or inline base64.")
	add("vision", "vision.scan", "", "reference base64", "", false, "Detect barcodes and QR codes. Pass either a reference or inline base64.")
	add("vision", "vision.qr", "text", "", "", false, "Generate a QR code. Returns a PNG reference; also base64 when <= 40 KiB.")
	add("communication", "contacts.pick", "", "", "", true, "System picker for one contact. No contact database access.")
	add("communication", "phone.dial", "number", "", "", true, "Hand off a number to Phone for confirmation.")
	add("communication", "messages.compose", "recipients text", "", "", true, "Present Messages. The user controls sending.")
	add("communication", "mail.compose", "recipients subject text", "", "", true, "Present Mail. The user controls sending.")
	add("music", "music.current", "", "", "music", true, "Current system music player track when available.")
	add("music", "music.search", "query", "limit", "music", true, "Search the authorized local media library.")
	add("music", "music.play", "", "id", "music", true, "Play a library track by persistent ID or resume.")
	add("music", "music.pause", "", "", "music", true, "Pause the system music player.")
	add("music", "music.skip", "", "direction", "music", true, "Skip to next or previous track.")
	add("home", "home.accessories", "", "", "home", true, "List homes, accessories and characteristics.")
	add("home", "home.read", "id", "", "home", true, "Read a characteristic by identifier.")
	add("home", "home.write", "id value", "", "home", true, "Write a numeric characteristic after validation.")
	add("home", "home.scenes", "", "", "home", true, "List scenes.")
	add("home", "home.run", "id", "", "home", true, "Execute a scene by identifier.")
	add("bluetooth", "bluetooth.discover", "service", "", "bluetooth", true, "Short BLE scan restricted to a service UUID.")
	add("bluetooth", "bluetooth.connect", "id", "", "bluetooth", true, "Connect to a previously discovered BLE peripheral.")
	add("bluetooth", "bluetooth.read", "id service characteristic", "", "bluetooth", true, "Read a BLE characteristic as hex.")
	add("bluetooth", "bluetooth.write", "id service characteristic hex", "", "bluetooth", true, "Write with response to a BLE characteristic.")
	add("intelligence", "intelligence.generate", "prompt", "", "", true, "Generate text using the available Apple Intelligence model.")
	add("intelligence", "intelligence.translate", "text source target", "", "", true, "System translation between BCP 47 languages.")
	add("intelligence", "intelligence.transcribe", "", "reference base64 locale", "speech", true, "On-device speech recognition of M4A audio. Pass either a reference or inline base64.")
	add("shortcuts", "shortcuts.run", "name", "text", "", true, "Open Shortcuts to run a named shortcut. No synchronous output.")
	add("notifications", "notifications.schedule", "id title delaySeconds", "body", "notifications", false, "Schedule a local notification with a per-widget identifier.")
	add("notifications", "notifications.cancel", "id", "", "notifications", false, "Cancel a pending local notification by identifier.")
	return out
}
