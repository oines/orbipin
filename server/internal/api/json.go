package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/billing"
)

func (srv *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func (srv *Server) writeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, billing.ErrWidgetLimit):
		if srv.svc != nil && srv.svc.Store != nil {
			srv.svc.Store.ObserveRequest("limit_hit")
		}
		err = apperr.New(http.StatusConflict, billing.WidgetLimitCode, billing.ErrWidgetLimit.Error())
	case errors.Is(err, billing.ErrEntitlementUnavailable):
		err = apperr.New(http.StatusServiceUnavailable, "entitlement_unavailable", billing.ErrEntitlementUnavailable.Error())
	}
	var ae *apperr.Error
	if errors.As(err, &ae) {
		srv.writeJSON(w, ae.Status, map[string]any{"error": map[string]string{"code": ae.Code, "message": ae.Message}})
		return
	}
	// WithLogging reports the status and request ID without leaking error details.
	srv.writeJSON(w, 500, map[string]any{"error": map[string]string{"code": "internal_error", "message": "internal error"}})
}

func decodeJSON(r *http.Request, dst any) error {
	return readJSON(r, dst, false)
}

func decodeOptionalJSON(r *http.Request, dst any) error {
	return readJSON(r, dst, true)
}

func readJSON(r *http.Request, dst any, optional bool) error {
	defer r.Body.Close()
	const maxBody = 1 << 20
	data, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		return apperr.BadRequest("invalid_json", "could not read body")
	}
	if len(data) > maxBody {
		return apperr.BadRequest("payload_too_large", "request exceeds 1 MB")
	}
	data = bytes.TrimSpace(data)
	if len(data) == 0 && optional {
		return nil
	}
	if len(data) == 0 || data[0] != '{' {
		return apperr.BadRequest("invalid_json", "expected a JSON object")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(dst); err != nil {
		return apperr.BadRequest("invalid_json", "invalid JSON body: %v", err)
	}
	if dec.Decode(new(any)) != io.EOF {
		return apperr.BadRequest("invalid_json", "expected one JSON value")
	}
	return nil
}

func (srv *Server) baseURL(r *http.Request) string {
	if srv.svc.PublicURL != "" {
		return srv.svc.PublicURL
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
