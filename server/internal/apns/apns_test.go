package apns

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSignJWT(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	token, err := signJWT("TEAM123456", "KEY1234567", key, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("expected 3 parts, got %d", len(parts))
	}
	headerJSON, _ := base64.RawURLEncoding.DecodeString(parts[0])
	var header map[string]string
	_ = json.Unmarshal(headerJSON, &header)
	if header["alg"] != "ES256" || header["kid"] != "KEY1234567" {
		t.Fatalf("unexpected header: %v", header)
	}
	claimsJSON, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims map[string]any
	_ = json.Unmarshal(claimsJSON, &claims)
	if claims["iss"] != "TEAM123456" || claims["iat"].(float64) != 1700000000 {
		t.Fatalf("unexpected claims: %v", claims)
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	if len(sig) != 64 {
		t.Fatalf("ES256 signature must be 64 bytes, got %d", len(sig))
	}
}

func TestNewParsesP8Key(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := dir + "/AuthKey_TEST.p8"
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	client, err := New(Config{KeyPath: path, KeyID: "KEYID", TeamID: "TEAMID", Topic: "com.example.app", Environment: "sandbox"})
	if err != nil {
		t.Fatalf("new client: %v", err)
	}
	if !client.Configured() {
		t.Fatal("client should be configured")
	}
	if client.WidgetTopic() != "com.example.app.push-type.widgets" {
		t.Fatalf("unexpected widget topic: %s", client.WidgetTopic())
	}
	if client.LiveActivityTopic() != "com.example.app.push-type.liveactivity" {
		t.Fatalf("unexpected live activity topic: %s", client.LiveActivityTopic())
	}
	if client.host() != "https://api.sandbox.push.apple.com" {
		t.Fatalf("unexpected host: %s", client.host())
	}
	disabled, _ := New(Config{})
	if disabled.Configured() {
		t.Fatal("empty config should be disabled")
	}
}

func TestLiveActivityPayloads(t *testing.T) {
	state := LiveActivityContentState{
		SurfaceID: "srf_1", Version: 2, Title: "Class", View: json.RawMessage(`{"version":2,"root":{"type":"text","text":"A302"}}`), UpdatedAt: "2026-12-17T00:00:00Z",
	}
	start, err := LiveActivityPayload("start", LiveActivityAttributes{SurfaceID: "srf_1"}, state)
	if err != nil {
		t.Fatal(err)
	}
	var startPayload map[string]map[string]any
	_ = json.Unmarshal(start, &startPayload)
	aps := startPayload["aps"]
	if aps["event"] != "start" || aps["attributes-type"] != "OrbiPinActivityAttributes" || aps["input-push-token"] == nil {
		t.Fatalf("unexpected start payload: %v", aps)
	}
	alert, ok := aps["alert"].(map[string]any)
	if !ok || alert["title"] != "OrbiPin" || alert["body"] != "Class" || len(alert) != 2 {
		t.Fatalf("unexpected start alert: %v", alert)
	}
	for _, title := range []string{"", "  ", "OrbiPin"} {
		empty := state
		empty.Title = title
		payload, err := LiveActivityPayload("start", LiveActivityAttributes{SurfaceID: state.SurfaceID}, empty)
		if err != nil || !strings.Contains(string(payload), `"body":"Live Activity"`) {
			t.Fatalf("missing fallback: %s, %v", payload, err)
		}
	}
	update, _ := LiveActivityPayload("update", LiveActivityAttributes{SurfaceID: "srf_1"}, state)
	var updatePayload map[string]map[string]any
	_ = json.Unmarshal(update, &updatePayload)
	if updatePayload["aps"]["event"] != "update" || updatePayload["aps"]["attributes-type"] != nil {
		t.Fatalf("unexpected update payload: %v", updatePayload)
	}
	end, _ := LiveActivityPayload("end", LiveActivityAttributes{SurfaceID: "srf_1"}, state)
	var endPayload map[string]map[string]any
	_ = json.Unmarshal(end, &endPayload)
	if endPayload["aps"]["event"] != "end" || endPayload["aps"]["content-state"] == nil {
		t.Fatalf("unexpected end payload: %v", endPayload)
	}
}

type failedTransport struct{ observed *string }

func (f failedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	*f.observed = req.Header.Get("apns-id")
	return nil, errors.New("connection lost")
}
func TestAPNsErrorDoesNotExposePushRoute(t *testing.T) {
	var id string
	c := &Client{http: &http.Client{Transport: failedTransport{observed: &id}}}
	const route = "not-public"
	_, _, err := c.post(t.Context(), route, nil, SendOptions{NotificationID: "test-id"}, "")
	if id != "test-id" {
		t.Fatal("missing APNs ID")
	}
	if err == nil || strings.Contains(err.Error(), route) {
		t.Fatal("push token leaked in transport error")
	}
}

type captureAlert struct{ header http.Header }

func (t *captureAlert) RoundTrip(req *http.Request) (*http.Response, error) {
	t.header = req.Header.Clone()
	return nil, errors.New("local fixture only")
}

func TestNotificationPayloadAndHeaders(t *testing.T) {
	payload, err := AlertPayload("提醒", "Ready")
	if err != nil || string(payload) != `{"aps":{"alert":{"title":"提醒","body":"Ready"},"sound":"default"}}` {
		t.Fatalf("unexpected alert: %s, %v", payload, err)
	}
	capture := &captureAlert{}
	client := &Client{http: &http.Client{Transport: capture}}
	_, _, _ = client.post(t.Context(), "fixture", payload, SendOptions{
		Topic: "app.test", NotificationID: "stable-id", PushType: "alert", Priority: "10",
	}, "")
	for header, expected := range map[string]string{
		"apns-topic": "app.test", "apns-id": "stable-id", "apns-collapse-id": "stable-id",
		"apns-push-type": "alert", "apns-priority": "10", "apns-expiration": "0",
	} {
		if capture.header.Get(header) != expected {
			t.Fatalf("missing %s", header)
		}
	}
	if !PermanentRejection(&StatusError{Status: 410}) || PermanentRejection(&StatusError{Status: 429}) || PermanentRejection(&StatusError{Status: 503}) {
		t.Fatal("wrong alert retry policy")
	}
	if !InvalidToken(&StatusError{Status: 410, Reason: "Unregistered"}) ||
		!InvalidToken(&StatusError{Status: 400, Reason: "BadDeviceToken"}) ||
		!InvalidToken(&StatusError{Status: 400, Reason: "DeviceTokenNotForTopic"}) ||
		InvalidToken(&StatusError{Status: 400, Reason: "PayloadTooLarge"}) ||
		InvalidToken(&StatusError{Status: 429}) ||
		InvalidToken(&StatusError{Status: 503}) {
		t.Fatal("wrong invalid token classification")
	}
}

func TestNotificationTapPayload(t *testing.T) {
	const target = "myapp://open/项目?id=1&source=card"
	raw, err := AlertPayloadWithURL("提醒", "Ready", target)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		APS map[string]any `json:"aps"`
		App struct {
			OnTap struct {
				URL string `json:"url"`
			} `json:"onTap"`
		} `json:"orbipin"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil || len(doc.APS) != 2 || doc.App.OnTap.URL != target || doc.APS["sound"] != "default" {
		t.Fatal("missing or misplaced tap target")
	}
	prefix := "https://example.org/"
	base, err := AlertPayloadWithURL("提醒", "Ready", prefix)
	if err != nil {
		t.Fatal(err)
	}
	full := prefix + strings.Repeat("x", 4096-len(base))
	if valid, err := AlertPayloadWithURL("提醒", "Ready", full); err != nil || len(valid) != 4096 {
		t.Fatal("full payload rejected")
	}
	if _, err := AlertPayloadWithURL("提醒", "Ready", full+"x"); err == nil || strings.Contains(err.Error(), prefix) {
		t.Fatal("oversized payload accepted or exposed")
	}
}
