package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Time formatting helpers ---------------------------------------------------

func NowMs() int64 { return time.Now().UnixMilli() }

func FormatMs(ms int64) string {
	return time.UnixMilli(ms).UTC().Format(time.RFC3339Nano)
}

func FormatMsPtr(ms *int64) *string {
	if ms == nil {
		return nil
	}
	s := FormatMs(*ms)
	return &s
}

func ParseTime(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty time")
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t, err = time.Parse(time.RFC3339, s)
		if err != nil {
			return 0, err
		}
	}
	return t.UnixMilli(), nil
}

// Permissions ---------------------------------------------------------------

type Permissions struct {
	HTTP          []string `json:"http"`
	State         bool     `json:"state"`
	Surfaces      bool     `json:"surfaces"`
	Notifications bool     `json:"notifications"`
	Requests      bool     `json:"requests,omitempty"`
	Secrets       []string `json:"secrets"`
}

// Notification describes an alert staged by a program for this invocation.
type Notification struct {
	Key   string           `json:"key"`
	Title string           `json:"title"`
	Body  string           `json:"body"`
	OnTap *NotificationTap `json:"onTap,omitempty"`
}

// NotificationTap represents exactly one destination. Action parameters
// stay on the server. The device receives only an opaque delivery reference.
type NotificationTap struct {
	URL      string            `json:"url,omitempty"`
	ActionID string            `json:"actionId,omitempty"`
	Params   map[string]string `json:"params,omitempty"`
}

func (n Notification) TapURL() string {
	if n.OnTap == nil {
		return ""
	}
	return n.OnTap.URL
}

func DefaultPermissions() Permissions {
	return Permissions{HTTP: []string{}, State: true, Surfaces: true, Secrets: []string{}}
}

func (p *Permissions) UnmarshalJSON(b []byte) error {
	type alias struct {
		HTTP          []string `json:"http"`
		State         *bool    `json:"state"`
		Surfaces      *bool    `json:"surfaces"`
		Notifications bool     `json:"notifications"`
		Requests      bool     `json:"requests,omitempty"`
		Secrets       []string `json:"secrets"`
	}
	var a alias
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	p.HTTP = normalizeHosts(a.HTTP)
	p.Secrets = normalizeTrimmed(a.Secrets, false)
	p.State = true
	p.Surfaces = true
	p.Notifications = a.Notifications
	p.Requests = a.Requests
	if a.State != nil {
		p.State = *a.State
	}
	if a.Surfaces != nil {
		p.Surfaces = *a.Surfaces
	}
	return nil
}

func normalizeHosts(in []string) []string {
	return normalizeTrimmed(in, true)
}

// normalizeTrimmed dedupes list values. Hosts are lowercased; secrets keep case.
func normalizeTrimmed(in []string, lower bool) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if lower {
			v = strings.ToLower(v)
		}
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func (p Permissions) Normalize() Permissions {
	p.HTTP = normalizeHosts(p.HTTP)
	p.Secrets = normalizeTrimmed(p.Secrets, false)
	return p
}

// Programs ------------------------------------------------------------------

type Trigger struct {
	ID             string         `json:"id"`
	Kind           string         `json:"kind"`
	Config         map[string]any `json:"config"`
	Enabled        bool           `json:"enabled"`
	NextRunAt      *string        `json:"nextRunAt"`
	WebhookURL     string         `json:"webhookUrl,omitempty"`
	WebhookKey     string         `json:"-"`
	ProgramID      string         `json:"-"`
	NextRunAtMs    *int64         `json:"-"`
	ProgramEnabled bool           `json:"-"`
}

type ProgramSummary struct {
	ProgramMetadata
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	Enabled       bool        `json:"enabled"`
	LatestVersion int         `json:"latestVersion"`
	Permissions   Permissions `json:"permissions"`
	Triggers      []Trigger   `json:"triggers"`
	CreatedAt     string      `json:"createdAt"`
	UpdatedAt     string      `json:"updatedAt"`
}

type ProgramDetail struct {
	ProgramSummary
	Source string `json:"source"`
}

type ProgramInput struct {
	DisplayName       *string            `json:"displayName,omitempty"`
	Symbol            *string            `json:"symbol,omitempty"`
	Behaviors         *[]string          `json:"behaviors,omitempty"`
	Actions           *map[string]string `json:"actions,omitempty"`
	ExpectedUpdatedAt *string            `json:"expectedUpdatedAt"`
	Name              *string            `json:"name"`
	Source            *string            `json:"source"`
	Permissions       *Permissions       `json:"permissions"`
	Triggers          *[]TriggerInput    `json:"triggers"`
	Enabled           *bool              `json:"enabled"`
}

type TriggerInput struct {
	Kind   string         `json:"kind"`
	Config map[string]any `json:"config"`
}

// Surfaces ------------------------------------------------------------------

// CardMetadata describes the common owner and display policy of multiple native surfaces.
type CardMetadata struct {
	CardID          string       `json:"cardId"`
	CardKey         string       `json:"cardKey,omitempty"`
	CardTitle       string       `json:"cardTitle,omitempty"`
	CardSymbol      string       `json:"cardSymbol,omitempty"`
	Paused          bool         `json:"paused"`
	ProgramDisabled bool         `json:"programDisabled,omitempty"`
	Removed         bool         `json:"-"`
	Locations       []string     `json:"locations"`
	ProgramName     string       `json:"programName,omitempty"`
	Rule            string       `json:"rule,omitempty"`
	Permissions     *Permissions `json:"permissions,omitempty"`
}

type CardPatch struct {
	Paused    *bool     `json:"paused"`
	Locations *[]string `json:"locations"`
}

// Script surfaces carry a read-only v2 snapshot alongside the source and
// public input. Device-local state is never part of the wire representation.
type Surface struct {
	Script       string          `json:"script,omitempty"`
	Data         json.RawMessage `json:"data,omitempty"`
	LegacyWidget bool            `json:"-"`
	CardMetadata
	Cycle         int             `json:"cycle"`
	ID            string          `json:"id"`
	ProgramID     *string         `json:"programId"`
	Key           *string         `json:"key"`
	Title         string          `json:"title"`
	Presentations []string        `json:"presentations"`
	View          json.RawMessage `json:"view"`
	Status        string          `json:"status"`
	Version       int             `json:"version"`
	ExpiresAt     string          `json:"expiresAt"`
	CreatedAt     string          `json:"createdAt"`
	UpdatedAt     string          `json:"updatedAt"`
	EndedAt       string          `json:"endedAt"`
}

type SurfaceInput struct {
	Script          *string         `json:"script,omitempty"`
	Data            json.RawMessage `json:"data,omitempty"`
	ExpectedVersion *int            `json:"expectedVersion,omitempty"`
	CardKey         *string         `json:"cardKey"`
	CardTitle       *string         `json:"cardTitle"`
	CardSymbol      *string         `json:"cardSymbol"`
	Key             *string         `json:"key"`
	Title           *string         `json:"title"`
	Presentations   []string        `json:"presentations"`
	View            json.RawMessage `json:"view,omitempty"`
	ExpiresAt       *string         `json:"expiresAt"`
}

// Keep the original v2 editor tolerant of extra display metadata. A script
// definition has a closed set of fields, so submitting a permission, local
// state or automation binding can never appear to succeed.
func (in *SurfaceInput) UnmarshalJSON(raw []byte) error {
	var fields struct {
		Script, Data, LocalWidget, AutomationID, WidgetData json.RawMessage
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if fields.LocalWidget != nil || fields.AutomationID != nil || fields.WidgetData != nil {
		return fmt.Errorf("unsupported surface field")
	}
	type input SurfaceInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	if fields.Script != nil || fields.Data != nil {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode((*input)(in)); err != nil {
		return err
	}
	if fields.Script != nil && in.Script == nil {
		return fmt.Errorf("script must be a string")
	}
	return nil
}

// Events --------------------------------------------------------------------

type Event struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Level     string          `json:"level"`
	ProgramID *string         `json:"programId"`
	SurfaceID *string         `json:"surfaceId"`
	DeviceID  *string         `json:"deviceId"`
	Message   string          `json:"message"`
	Data      json.RawMessage `json:"data"`
	CreatedAt string          `json:"createdAt"`
}

type EventFilter struct {
	Limit     int
	BeforeID  string
	Type      string
	ProgramID string
	SurfaceID string
}

// Devices -------------------------------------------------------------------

type DeviceCapabilities struct {
	Widgets        bool `json:"widgets"`
	LiveActivities bool `json:"liveActivities"`
	DynamicIsland  bool `json:"dynamicIsland"`
	LockScreen     bool `json:"lockScreen"`
	MenuBar        bool `json:"menuBar"`
}

type DevicePush struct {
	App               bool    `json:"app"`
	Widget            bool    `json:"widget"`
	LiveActivityStart bool    `json:"liveActivityStart"`
	UpdatedAt         *string `json:"updatedAt"`
}

// Pairing credentials are returned only by POST /pair, never in a device list or event.
type Pairing struct {
	Device          *Device `json:"device"`
	Token           string  `json:"token"`
	ManagementToken string  `json:"managementToken"`
	Recovered       bool    `json:"-"`
}

type Device struct {
	IsAdmin      bool               `json:"isAdmin"`
	CanManage    bool               `json:"canManage"`
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Platform     string             `json:"platform"`
	Model        string             `json:"model"`
	OSVersion    string             `json:"osVersion"`
	Capabilities DeviceCapabilities `json:"capabilities"`
	Online       bool               `json:"online"`
	LastSeenAt   *string            `json:"lastSeenAt"`
	CreatedAt    string             `json:"createdAt"`
	RevokedAt    *string            `json:"revokedAt"`
	Push         DevicePush         `json:"push"`
}

type TokenMeta struct {
	LastUsedAt *string `json:"lastUsedAt"`
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`
	DeviceID   *string `json:"deviceId,omitempty"`
	CreatedAt  string  `json:"createdAt"`
	RevokedAt  *string `json:"revokedAt"`
}

type SecretMeta struct {
	Name      string `json:"name"`
	UpdatedAt string `json:"updatedAt"`
}

type LiveActivityRecord struct {
	Cycle      int
	ID         string
	DeviceID   string
	SurfaceID  string
	ActivityID string
	PushToken  string
	Ended      bool
}

type Job struct {
	ID              string
	ActionVersionID string
	ProgramID       string
	TriggerID       *string
	Kind            string
	Payload         json.RawMessage
	IdempotencyKey  string
	RunAtMs         int64
	ExpiresAtMs     *int64
	Status          string
	Attempts        int
	MaxAttempts     int
	LeaseUntilMs    *int64
	LastError       string
}
