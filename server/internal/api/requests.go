package api

import (
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

func (h *Hosted) requestRoutes(agentOnly []string) {
	m := h.mux
	m.HandleFunc("GET /api/v1/capabilities", h.auth(agentOnly, (*Server).capabilities))
	m.HandleFunc("GET /api/v1/capabilities/{group}", h.auth(agentOnly, (*Server).capabilities))
	m.HandleFunc("POST /api/v1/requests", h.auth(agentOnly, h.agentRequest))
	m.HandleFunc("GET /api/v1/requests/{id}", h.auth(agentOnly, h.agentRequest))
	m.HandleFunc("POST /api/v1/requests/{id}/cancel", h.auth(agentOnly, h.agentRequest))
	for _, route := range []string{"POST /api/v1/device/requests/register", "GET /api/v1/device/requests", "GET /api/v1/device/requests/{id}", "POST /api/v1/device/requests/{id}/claim", "POST /api/v1/device/requests/{id}/result"} {
		m.HandleFunc(route, h.auth(adminOnly, h.deviceRequest))
	}
}

func (s *Server) requestError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrRequestUnavailable):
		err = apperr.NotFound("request_not_found", "request not available")
	case errors.Is(err, store.ErrRequestConflict):
		err = apperr.Conflict("request_conflict", "request changed, already claimed, or idempotency key reused with different data")
	case errors.Is(err, store.ErrRequestLimit):
		err = apperr.New(429, "request_limit", "too many outstanding or recent requests")
	case errors.Is(err, store.ErrRequestReference):
		err = apperr.Conflict("request_reference_unavailable", "Use fresh IDs returned together by the same Agent or program on one eligible device")
	case errors.Is(err, store.ErrRequestDevice):
		err = apperr.Conflict("no_compatible_device", "Open the updated iPhone or iPad app to register supported operations; check GET /capabilities")
	}
	s.writeErr(w, err)
}

func (s *Server) capabilities(w http.ResponseWriter, r *http.Request, a *authInfo) {
	kinds, err := s.svc.Store.RequestCapabilities()
	if err != nil {
		s.writeErr(w, err)
		return
	}
	group := r.PathValue("group")
	ops := map[string]any{}
	hasRemote := false
	for name, spec := range model.SystemCapabilities {
		if group != "" && group != spec.Group {
			continue
		}
		hasRemote = hasRemote || spec.Remote
		available := spec.Remote && slices.Contains(kinds, name)
		if group == "" {
			ops[name] = map[string]any{"available": available, "reference": "/capabilities/" + spec.Group,
				"local": spec.Local, "remote": spec.Remote, "foreground": spec.Foreground,
				"permission": spec.Permission, "minIOS": spec.MinIOS, "unavailable": spec.Unavailable}
			continue
		}
		ops[name] = struct {
			model.DeviceOperation
			Available bool `json:"available"`
		}{spec, available}
	}
	if len(ops) == 0 {
		s.writeErr(w, apperr.NotFound("capability_not_found", "unknown group"))
		return
	}
	out := map[string]any{"version": 1, "operations": ops}
	if group != "" && !hasRemote {
		out["usage"] = "Local only. Use supported operations in response to a user interaction. Check requirements per operation. Remote requests are unavailable."
	} else if group != "" {
		out["request"] = "POST /requests with a unique key, type, reason and params. For batchable operations use items (1..100 parameter objects) instead of params. Timestamps must include an offset. Results are in result.data."
		out["example"] = requestExamples[group]
	}
	if group == "calendar" || group == "reminders" {
		out["alert"] = "Each object must select one: {offsetMinutes: -15}, {at: RFC3339}, or {latitude, longitude, radius: meters, proximity: enter|leave, title?}. The target calendar may limit alerts."
		out["rule"] = "frequency: daily|weekly|monthly|yearly, interval?:1..9999, weekdays?:1..7 (Sun..Sat, except daily), monthDays?:±1..31 for monthly, months?:1..12, weeksOfYear?:±1..53, daysOfYear?:±1..366 for yearly. All selectors are integer arrays. Optional setPositions: array of ±1..366. End by count or until (RFC3339)."
		if group == "calendar" {
			out["fields"] = "id (always), title, start, end, allDay (defaults); calendarId, calendarName, timeZone, notes, url, location, latitude, longitude, availability, alerts, recurrence, attendees, organizer, status, lastModified"
		} else {
			out["fields"] = "id (always), title, due, completed (defaults); listId, listName, notes, url, priority, start, allDay, timeZone, location, alerts, recurrence, completionDate, lastModified"
		}
	}
	s.writeJSON(w, 200, out)
}

var requestExamples = map[string]model.RequestInput{
	"calendar":  {Key: "agenda-1", Type: "calendar.events.query", Reason: "Review today's schedule", Params: map[string]any{"from": "2027-01-01T00:00:00+08:00", "to": "2027-01-02T00:00:00+08:00", "fields": []string{"title", "start", "end"}}, TTLSeconds: 900},
	"reminders": {Key: "report-1", Type: "reminder.create", Reason: "Prepare report", Params: map[string]any{"title": "Review report", "due": "2027-01-01T10:00:00+08:00", "alerts": []any{map[string]int{"offsetMinutes": -15}}}, TTLSeconds: 900},
	"alarms":    {Key: "wake-1", Type: "alarm.create", Reason: "Wake up", Params: map[string]any{"title": "Wake up", "time": "07:30", "weekdays": []int{2, 3, 4, 5, 6}}, TTLSeconds: 900},
	"timers":    {Key: "focus-1", Type: "timer.start", Reason: "Focus", Params: map[string]any{"durationSeconds": 1500}, TTLSeconds: 120},
	"location":  {Key: "nearby-1", Type: "location.get", Reason: "Find nearby cafés", TTLSeconds: 120},
}

func (h *Hosted) agentRequest(s *Server, w http.ResponseWriter, r *http.Request, a *authInfo) {
	st := s.svc.Store
	id := r.PathValue("id")
	create := id == ""
	var req *model.Request
	var err error
	if create {
		var raw map[string]any
		if err = decodeJSON(r, &raw); err != nil {
			s.writeErr(w, err)
			return
		}
		input, parseErr := model.ParseRequest(raw)
		if parseErr != nil {
			s.writeErr(w, apperr.BadRequest("invalid_request", "%v", parseErr))
			return
		}
		req, err = st.CreateRequest(a.TokenID, input)
		if err == nil {
			h.notifyDeliver(a.WorkspaceID)
			s.svc.RequestsChanged()
		}
	} else if r.Method == http.MethodPost {
		req, err = st.CancelRequest(a.TokenID, id)
		if err == nil {
			s.svc.RequestsChanged()
		}
	} else {
		req, err = st.GetRequest(a.TokenID, id)
	}
	if err != nil {
		s.requestError(w, err)
		return
	}
	out := struct {
		*model.Request
		Next        map[string]string `json:"next,omitempty"`
		Instruction string            `json:"instruction,omitempty"`
	}{Request: req}
	if req.Status == "pending" || req.Status == "executing" {
		out.Next = map[string]string{"method": "GET", "path": "/requests/" + req.ID}
		out.Instruction = "The task is still in progress. Keep this turn active until the request reaches a terminal state, then continue with its result without waiting for another user message. Use the same request ID."
		if create {
			s.writeJSON(w, 202, out)
			return
		}
	}
	s.writeJSON(w, 200, out)
}

func (h *Hosted) deviceRequest(s *Server, w http.ResponseWriter, r *http.Request, a *authInfo) {
	if a.DeviceID == nil {
		s.writeErr(w, apperr.Forbidden("device_required", "main app only"))
		return
	}
	device, id, st := *a.DeviceID, r.PathValue("id"), s.svc.Store
	var req *model.Request
	var err error
	switch r.Pattern {
	case "POST /api/v1/device/requests/register":
		var body struct {
			Version int      `json:"version"`
			Kinds   []string `json:"kinds"`
			Quick   []string `json:"quick,omitempty"`
		}
		if err = decodeJSON(r, &body); err == nil {
			err = st.RegisterRequestDevice(device, body.Version, body.Kinds, body.Quick...)
		}
		if err == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	case "GET /api/v1/device/requests":
		var list []model.Request
		list, err = st.ListDeviceRequests(device)
		if err == nil {
			s.writeJSON(w, 200, map[string]any{"requests": list})
			return
		}
	case "GET /api/v1/device/requests/{id}":
		req, err = st.GetDeviceRequest(device, id)
	default:
		var body struct {
			ClaimID string `json:"claimId"`
			model.RequestResult
		}
		if err = decodeJSON(r, &body); err != nil {
			break
		}
		if body.ClaimID != "" && uuid.Validate(body.ClaimID) != nil {
			s.writeErr(w, apperr.BadRequest("invalid_claim", "expected a UUID"))
			return
		}
		if r.Pattern == "POST /api/v1/device/requests/{id}/claim" {
			req, err = st.ClaimRequest(device, id, body.ClaimID)
		} else {
			req, err = st.FinishRequest(device, id, body.ClaimID, body.RequestResult)
		}
		if err == nil {
			s.svc.RequestsChanged()
		}
	}
	if err != nil {
		s.requestError(w, err)
		return
	}
	s.writeJSON(w, 200, req)
}
