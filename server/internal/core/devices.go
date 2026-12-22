package core

import (
	"errors"
	"strings"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

func (s *Service) DeviceConnected(deviceID string) {
	if s.presence != nil {
		s.presence.DeviceConnected(deviceID)
	} else {
		s.onlineMu.Lock()
		s.online[deviceID]++
		s.onlineMu.Unlock()
	}
	_, _ = s.refreshDevice(deviceID)
}

func (s *Service) DeviceDisconnected(deviceID string) {
	if s.presence != nil {
		s.presence.DeviceDisconnected(deviceID)
	} else {
		s.onlineMu.Lock()
		if s.online[deviceID] <= 1 {
			delete(s.online, deviceID)
		} else {
			s.online[deviceID]--
		}
		s.onlineMu.Unlock()
	}
	_, _ = s.refreshDevice(deviceID)
}

func (s *Service) IsDeviceOnline(deviceID string) bool {
	if s.presence != nil {
		return s.presence.IsDeviceOnline(deviceID)
	}
	s.onlineMu.RLock()
	defer s.onlineMu.RUnlock()
	return s.online[deviceID] > 0
}

func (s *Service) ListDevices() ([]model.Device, error) {
	devices, err := s.Store.ListDevices()
	if err != nil {
		return nil, err
	}
	for i := range devices {
		devices[i].Online = devices[i].RevokedAt == nil && s.IsDeviceOnline(devices[i].ID)
	}
	return devices, nil
}

// Pairing ----------------------------------------------------------------------

type PairRequest struct {
	Code         string                   `json:"code"`
	Name         string                   `json:"name"`
	Platform     string                   `json:"platform"`
	Model        string                   `json:"model"`
	OSVersion    string                   `json:"osVersion"`
	Capabilities model.DeviceCapabilities `json:"capabilities"`
}

func (s *Service) Pair(req PairRequest) (*model.Pairing, error) {
	req.Code = strings.TrimSpace(req.Code)
	if req.Code == "" {
		return nil, apperr.BadRequest("invalid_code", "pairing code is required")
	}
	if len([]rune(req.Name)) > 64 {
		return nil, apperr.BadRequest("invalid_name", "device name is too long")
	}
	switch req.Platform {
	case "ios", "ipados", "macos":
	default:
		return nil, apperr.BadRequest("invalid_platform", "platform must be ios, ipados or macos")
	}
	pair, err := s.Store.PairDevice(req.Code, model.Device{Name: strings.TrimSpace(req.Name), Platform: req.Platform, Model: req.Model, OSVersion: req.OSVersion, Capabilities: req.Capabilities})
	if errors.Is(err, store.ErrPairingCodeInvalid) {
		return nil, apperr.BadRequest("invalid_code", "pairing code is invalid or expired")
	}
	if err != nil {
		return nil, err
	}
	device := pair.Device
	id := device.ID
	s.recordEvent(model.Event{
		Type: "device.paired", Level: "info", DeviceID: &id, Message: device.Name,
		Data: mustJSON(map[string]any{"platform": device.Platform}),
	})
	s.broadcastDevice(device)
	return pair, nil
}

func (s *Service) RenameDevice(id, name string) (*model.Device, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 64 {
		return nil, apperr.BadRequest("invalid_name", "name must be 1..64 characters")
	}
	if err := s.Store.RenameDevice(id, name); errors.Is(err, store.ErrDeviceNotFound) {
		return nil, apperr.NotFound("device_not_found", "device not found")
	} else if err != nil {
		return nil, err
	}
	return s.refreshDevice(id)
}

func deviceAccessError(err error) error {
	switch {
	case errors.Is(err, store.ErrDeviceNotFound):
		return apperr.NotFound("device_not_found", "device not found")
	case errors.Is(err, store.ErrLastAdministrator):
		return apperr.Conflict("last_admin", "authorize another device before removing the last administrator")
	case errors.Is(err, store.ErrRePair):
		return apperr.Conflict("pair_again", "pair the device again to grant management access")
	default:
		return err
	}
}

func (s *Service) SetDeviceAdmin(id string, admin bool) (*model.Device, error) {
	if err := s.Store.SetDeviceAdmin(id, admin); err != nil {
		return nil, deviceAccessError(err)
	}
	if !admin {
		s.RequestsChanged()
	}
	return s.refreshDevice(id)
}

func (s *Service) RevokeDevice(id string) error {
	if err := s.Store.RevokeDevice(id); err != nil {
		return deviceAccessError(err)
	}
	s.RequestsChanged()
	_, err := s.refreshDevice(id)
	return err
}

func (s *Service) refreshDevice(id string) (*model.Device, error) {
	d, err := s.Store.GetDevice(id)
	if err != nil {
		return nil, err
	}
	d.Online = d.RevokedAt == nil && s.IsDeviceOnline(id)
	s.broadcastDevice(d)
	return d, nil
}

func (s *Service) RegisterPushToken(id, kind, token string) error {
	if kind != "app" && kind != "widget" && kind != "live_activity_start" {
		return apperr.BadRequest("invalid_kind", "kind must be app, widget or live_activity_start")
	}
	if len(token) == 0 || len(token) > 512 {
		return apperr.BadRequest("invalid_token", "token is required")
	}
	if err := s.Store.UpdateDevicePushToken(id, kind, token); err != nil {
		return err
	}
	s.RecordDeviceEvent("device.token_updated", id, map[string]any{"kind": kind})
	s.RequestsChanged()
	_, err := s.refreshDevice(id)
	return err
}
