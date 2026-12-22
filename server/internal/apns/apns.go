package apns

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/orbipin/orbipin/server/internal/tapurl"
)

const maxPayloadBytes = 4096

// Config configures token-based APNs authentication.
type Config struct {
	KeyPath     string
	KeyID       string
	TeamID      string
	Topic       string
	Environment string // "sandbox" or "production"
}

type Client struct {
	cfg      Config
	http     *http.Client
	key      *ecdsa.PrivateKey
	mu       sync.Mutex
	jwt      string
	jwtTime  time.Time
	disabled bool
}

func New(cfg Config) (*Client, error) {
	if cfg.Environment == "" {
		cfg.Environment = "sandbox"
	}
	c := &Client{
		cfg: cfg,
		http: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{
				ForceAttemptHTTP2: true,
				TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
			},
		},
	}
	if cfg.KeyPath == "" || cfg.KeyID == "" || cfg.TeamID == "" || cfg.Topic == "" {
		c.disabled = true
		return c, nil
	}
	data, err := os.ReadFile(cfg.KeyPath)
	if err != nil {
		return nil, fmt.Errorf("read APNs key: %w", err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("APNs key is not valid PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse APNs key: %w", err)
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("APNs key must be a P-256 EC private key")
	}
	c.key = key
	return c, nil
}

func (c *Client) Configured() bool    { return c != nil && !c.disabled }
func (c *Client) Topic() string       { return c.cfg.Topic }
func (c *Client) Environment() string { return c.cfg.Environment }

func (c *Client) host() string {
	if strings.EqualFold(c.cfg.Environment, "production") {
		return "https://api.push.apple.com"
	}
	return "https://api.sandbox.push.apple.com"
}

func (c *Client) bearerToken(force bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// APNs requires refreshing no more than once every 20 min and no less than once every 60 min.
	if !force && c.jwt != "" && time.Since(c.jwtTime) < 45*time.Minute {
		return c.jwt, nil
	}
	token, err := signJWT(c.cfg.TeamID, c.cfg.KeyID, c.key, time.Now())
	if err != nil {
		return "", err
	}
	c.jwt = token
	c.jwtTime = time.Now()
	return token, nil
}

func signJWT(teamID, keyID string, key *ecdsa.PrivateKey, now time.Time) (string, error) {
	header := map[string]string{"alg": "ES256", "kid": keyID}
	claims := map[string]any{"iss": teamID, "iat": now.Unix()}
	hb, _ := json.Marshal(header)
	cb, _ := json.Marshal(claims)
	signingInput := base64.RawURLEncoding.EncodeToString(hb) + "." + base64.RawURLEncoding.EncodeToString(cb)
	sum := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	rb := r.Bytes()
	sb := s.Bytes()
	copy(sig[32-len(rb):32], rb)
	copy(sig[64-len(sb):64], sb)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

// SendOptions controls APNs headers.
type SendOptions struct {
	NotificationID string
	PushType       string
	Topic          string
	Priority       string
}

// Send posts one notification to APNs. It returns the APNs response status.
func (c *Client) Send(ctx context.Context, deviceToken string, payload []byte, opts SendOptions) error {
	if !c.Configured() {
		return errors.New("APNs is not configured")
	}
	if len(payload) > maxPayloadBytes {
		return fmt.Errorf("APNs payload is %d bytes, exceeds 4096 byte limit", len(payload))
	}
	token, err := c.bearerToken(false)
	if err != nil {
		return err
	}
	status, reason, err := c.post(ctx, deviceToken, payload, opts, token)
	if err != nil {
		return err
	}
	if status == http.StatusForbidden && reason == "ExpiredProviderToken" {
		token, err = c.bearerToken(true)
		if err != nil {
			return err
		}
		status, reason, err = c.post(ctx, deviceToken, payload, opts, token)
		if err != nil {
			return err
		}
	}
	if status != http.StatusOK {
		if reason == "" {
			reason = http.StatusText(status)
		}
		return &StatusError{Status: status, Reason: reason}
	}
	return nil
}

// StatusError represents an HTTP rejection returned by APNs.
type StatusError struct {
	Status int
	Reason string
}

func (r *StatusError) Error() string {
	return fmt.Sprintf("APNs rejected request: %d %s", r.Status, r.Reason)
}

// PermanentRejection excludes temporary rate limits and provider failures.
func PermanentRejection(err error) bool {
	var r *StatusError
	return errors.As(err, &r) && r.Status != http.StatusTooManyRequests && r.Status < 500
}

// InvalidToken reports whether APNs rejected the push token itself.
func InvalidToken(err error) bool {
	var r *StatusError
	if !errors.As(err, &r) {
		return false
	}
	if r.Status == http.StatusGone {
		return true
	}
	return r.Status == http.StatusBadRequest && (r.Reason == "BadDeviceToken" || r.Reason == "DeviceTokenNotForTopic")
}

func (c *Client) post(ctx context.Context, deviceToken string, payload []byte, opts SendOptions, bearer string) (int, string, error) {
	url := c.host() + "/3/device/" + deviceToken
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return 0, "", errors.New("invalid APNs request")
	}
	req.Header.Set("authorization", "bearer "+bearer)
	if opts.NotificationID != "" {
		req.Header.Set("apns-id", opts.NotificationID)
	}
	if opts.PushType == "alert" {
		// A queued alert must not be stored for a later account on this phone.
		req.Header.Set("apns-expiration", "0")
		if opts.NotificationID != "" {
			req.Header.Set("apns-collapse-id", opts.NotificationID)
		}
	}
	req.Header.Set("apns-topic", opts.Topic)
	req.Header.Set("apns-push-type", opts.PushType)
	if opts.Priority != "" {
		req.Header.Set("apns-priority", opts.Priority)
	}
	req.Header.Set("content-type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		// Transport errors may contain the full URL, including the push token.
		if ctx.Err() != nil {
			return 0, "", ctx.Err()
		}
		return 0, "", errors.New("APNs transport failed")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var parsed struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(body, &parsed)
	if len(parsed.Reason) > 80 || strings.Contains(parsed.Reason, deviceToken) {
		parsed.Reason = ""
	}
	return resp.StatusCode, parsed.Reason, nil
}

// WidgetPayload returns the WidgetKit push payload.
func WidgetPayload() []byte {
	return []byte(`{"aps":{"content-changed":true}}`)
}

// WidgetTopic returns the APNs topic for WidgetKit pushes.
func (c *Client) WidgetTopic() string { return c.cfg.Topic + ".push-type.widgets" }

// LiveActivityTopic returns the APNs topic for Live Activity pushes.
func (c *Client) LiveActivityTopic() string { return c.cfg.Topic + ".push-type.liveactivity" }

// LiveActivityContentState mirrors the Swift ContentState.
type LiveActivityContentState struct {
	SurfaceID string          `json:"surfaceId"`
	Version   int             `json:"version"`
	Title     string          `json:"title"`
	View      json.RawMessage `json:"view"`
	UpdatedAt string          `json:"updatedAt"`
}

type LiveActivityAttributes struct {
	SurfaceID string `json:"surfaceId"`
}

// AlertPayload retains the original body-only wire representation.
func AlertPayload(title, body string) ([]byte, error) {
	return AlertPayloadWithURL(title, body, "")
}

// AlertPayloadWithURL sets only OrbiPin's tap action outside the APS dictionary.
// The server never follows this URL or passes it to an HTTP client.
func AlertPayloadWithURL(title, body, raw string) ([]byte, error) {
	if raw == "" {
		return alertPayload(title, body, nil)
	}
	if !tapurl.Valid(raw) {
		return nil, errors.New("notify.onTap.url must be a valid absolute URL")
	}
	return alertPayload(title, body, map[string]string{"url": raw})
}

// AlertPayloadWithAction exposes the server-issued UUID and nothing supplied
// in actionId or params. The UUID is scoped to this one push installation.
func AlertPayloadWithAction(title, body string, id uuid.UUID) ([]byte, error) {
	if id == uuid.Nil {
		return nil, errors.New("missing delivery reference")
	}
	return alertPayload(title, body, map[string]string{"notificationId": id.String()})
}

// RequestPayload never puts an agent's content, a calendar title, or an
// execution capability on the lock screen.
func RequestPayload(id uuid.UUID) ([]byte, error) {
	if id == uuid.Nil {
		return nil, errors.New("missing request reference")
	}
	return alertPayload("OrbiPin", "有新的请求，轻点查看并处理。", map[string]string{"requestId": id.String()})
}

// RequestPreview is limited to the information shown on a quick approval.
// Never fall back to passing through user-authored request parameters.
type RequestPreview struct {
	Key  string
	Args []string
}

// Interactive requests disclose no text unless that installation opted in
// for this operation. The only tap target remains a server-issued reference.
func InteractiveRequestPayload(id uuid.UUID, preview *RequestPreview) ([]byte, error) {
	if id == uuid.Nil {
		return nil, errors.New("missing request reference")
	}
	alert := map[string]any{"title": "OrbiPin", "loc-key": "request.review"}
	category := "orbipin.request.review"
	if preview != nil {
		alert["loc-key"] = preview.Key
		alert["loc-args"] = preview.Args
		category = "orbipin.request.quick"
	}
	raw, err := json.Marshal(map[string]any{
		"aps":     map[string]any{"alert": alert, "sound": "default", "category": category},
		"orbipin": map[string]any{"onTap": map[string]string{"requestId": id.String()}},
	})
	if len(raw) > maxPayloadBytes && preview != nil {
		return InteractiveRequestPayload(id, nil)
	}
	return raw, err
}

func alertPayload(title, body string, tap map[string]string) ([]byte, error) {
	payload := map[string]any{"aps": map[string]any{
		"alert": alertText{Title: title, Body: body},
		"sound": "default",
	}}
	if tap != nil {
		payload["orbipin"] = map[string]any{"onTap": tap}
	}
	encoded, err := json.Marshal(payload)
	if len(encoded) > maxPayloadBytes {
		return nil, errors.New("notify exceeds the 4096-byte APNs payload limit")
	}
	return encoded, err
}

type alertText struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// LiveActivityPayload builds a start/update/end APNs payload for ActivityKit.
func LiveActivityPayload(event string, attrs LiveActivityAttributes, state LiveActivityContentState) ([]byte, error) {
	aps := map[string]any{
		"timestamp":     time.Now().Unix(),
		"event":         event,
		"content-state": state,
	}
	if event == "end" {
		// Match the native immediate dismissal policy, especially after a pause.
		aps["dismissal-date"] = time.Now().Unix() - 1
	}
	if event == "start" {
		aps["attributes-type"] = "OrbiPinActivityAttributes"
		aps["attributes"] = attrs
		aps["input-push-token"] = 1
		body := strings.TrimSpace(state.Title)
		if body == "" || strings.EqualFold(body, "OrbiPin") {
			body = "Live Activity"
		}
		aps["alert"] = alertText{Title: "OrbiPin", Body: body}
	}
	return json.Marshal(map[string]any{"aps": aps})
}
