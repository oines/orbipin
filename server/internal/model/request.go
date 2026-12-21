package model

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

type RequestInput struct {
	Key        string           `json:"key"`
	Type       string           `json:"type"`
	Reason     string           `json:"reason"`
	Params     map[string]any   `json:"params,omitempty"`
	Items      []map[string]any `json:"items,omitempty"`
	TTLSeconds int              `json:"ttlSeconds"`
}
type RequestResult struct {
	Status string          `json:"status"`
	Data   json.RawMessage `json:"data,omitempty"`
	Error  string          `json:"error,omitempty"`
}
type Request struct {
	ID string `json:"id"`
	RequestInput
	Source     string         `json:"source"`
	SourceType string         `json:"sourceType"`
	Status     string         `json:"status"`
	CreatedAt  string         `json:"createdAt"`
	ExpiresAt  string         `json:"expiresAt"`
	Result     *RequestResult `json:"result,omitempty"`
}

func ParseRequest(in map[string]any) (RequestInput, error) {
	var r RequestInput
	b, err := json.Marshal(in)
	if err != nil {
		return r, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err = dec.Decode(&r); err != nil {
		return r, errors.New("invalid device request fields")
	}
	err = r.Normalize()
	return r, err
}

func (r *RequestInput) Normalize() error {
	r.Key = strings.TrimSpace(r.Key)
	r.Reason = strings.TrimSpace(r.Reason)
	if r.Key == "" || len(r.Key) > 128 || r.Reason == "" || len([]rune(r.Reason)) > 240 || strings.IndexFunc(r.Key+r.Reason, unicode.IsControl) >= 0 {
		return errors.New("request needs a key (1..128 bytes) and single-line reason (1..240 characters)")
	}
	if r.TTLSeconds == 0 {
		r.TTLSeconds = 900
		if r.Type == "timer.start" {
			r.TTLSeconds = 120
		}
	}
	if r.TTLSeconds < 1 || r.TTLSeconds > 86400 {
		return errors.New("ttlSeconds must be 1..86400")
	}
	spec, ok := DeviceOperations[r.Type]
	if !ok {
		return errors.New("unknown device operation")
	}
	if b, err := json.Marshal(r); err != nil || len(b) > 256<<10 {
		return errors.New("request exceeds 256 KiB")
	}
	if r.Items != nil {
		if !spec.Batch || r.Params != nil || len(r.Items) == 0 || len(r.Items) > 100 {
			return errors.New("use params or 1..100 items for a batchable operation")
		}
		for i, item := range r.Items {
			if err := spec.validate(item); err != nil {
				return fmt.Errorf("items[%d]: %w", i, err)
			}
		}
		return nil
	}
	return spec.validate(r.Params)
}
