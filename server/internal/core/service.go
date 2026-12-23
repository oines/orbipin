package core

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"

	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/bus"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/store"
)

// Presence abstracts live WebSocket fan-out and online device presence so
// hosted workspaces can share an auto-evicting hub with zero idle memory.
type Presence interface {
	Publish(msg map[string]any)
	DeviceConnected(deviceID string)
	DeviceDisconnected(deviceID string)
	IsDeviceOnline(deviceID string) bool
}

type Service struct {
	Store          *store.Store
	Bus            *bus.Bus
	APNs           *apns.Client
	Runtime        *runtime.Engine
	PublicURL      string
	Clock          func() int64
	HTTPClient     *http.Client
	OnWakeDelivery func()

	presence Presence
	onlineMu sync.RWMutex
	online   map[string]int
	delivery *dispatcher
}

func New(st *store.Store, b *bus.Bus, apnsClient *apns.Client, rt *runtime.Engine, publicURL string) *Service {
	s := &Service{
		Store:     st,
		Bus:       b,
		APNs:      apnsClient,
		Runtime:   rt,
		PublicURL: strings.TrimRight(publicURL, "/"),
		online:    map[string]int{},
	}
	s.delivery = &dispatcher{db: st, push: apnsClient, online: s.IsDeviceOnline, record: s.recordEvent, signal: make(chan struct{}, 1), requestsChanged: s.RequestsChanged}
	return s
}

// NewScoped creates a lightweight, ephemeral Service backed by a shared Presence hub.
func NewScoped(st *store.Store, presence Presence, apnsClient *apns.Client, rt *runtime.Engine, publicURL string, onWakeDelivery func()) *Service {
	s := &Service{
		Store:          st,
		APNs:           apnsClient,
		Runtime:        rt,
		PublicURL:      strings.TrimRight(publicURL, "/"),
		OnWakeDelivery: onWakeDelivery,
		presence:       presence,
	}
	s.delivery = &dispatcher{db: st, push: apnsClient, online: s.IsDeviceOnline, record: s.recordEvent, requestsChanged: s.RequestsChanged}
	return s
}

func (s *Service) publish(msg map[string]any) {
	if s.presence != nil {
		s.presence.Publish(msg)
		return
	}
	if s.Bus != nil {
		s.Bus.Publish(msg)
	}
}

func (s *Service) now() int64 {
	if s.Clock != nil {
		return s.Clock()
	}
	return model.NowMs()
}

func (s *Service) recordEvent(e model.Event) model.Event {
	if err := s.Store.InsertEvent(&e); err != nil {
		if err != store.ErrEventTargetDeleted {
			log.Printf("record event: %v", err)
		}
		return e
	}
	s.publish(map[string]any{"type": "event", "event": e})
	return e
}

func (s *Service) broadcastSurface(sf *model.Surface, ended bool) {
	typ := "surface.updated"
	if ended {
		typ = "surface.ended"
	}
	s.publish(map[string]any{"type": typ, "surface": sf})
}

func (s *Service) broadcastProgram(id string, version int) {
	s.cardsChanged()
	s.publish(map[string]any{"type": "program.updated", "program": map[string]any{"id": id, "latestVersion": version}})
}

func (s *Service) broadcastDevice(d *model.Device) {
	s.publish(map[string]any{"type": "device.updated", "device": d})
}

// RecordDeviceEvent records an event attributed to a device.
func (s *Service) RecordDeviceEvent(eventType, deviceID string, data map[string]any) {
	id := deviceID
	s.recordEvent(model.Event{
		Type: eventType, Level: "info", DeviceID: &id, Message: eventType, Data: mustJSON(data),
	})
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

// RequestsChanged only signals invalidation. Private request data stays off the shared bus.
func (s *Service) RequestsChanged() { s.publish(map[string]any{"type": "requests.changed"}) }
