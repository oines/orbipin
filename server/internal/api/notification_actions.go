package api

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/store"
)

func (srv *Server) handleNotificationAction(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var body map[string]any
	if err := decodeJSON(r, &body); err != nil {
		srv.writeErr(w, err)
		return
	}
	raw, _ := body["notificationId"].(string)
	id, err := uuid.Parse(raw)
	if len(body) != 1 || len(raw) != 36 || err != nil || id == uuid.Nil {
		srv.writeErr(w, apperr.BadRequest("invalid_notification", "notificationId must be a delivery UUID"))
		return
	}
	err = srv.svc.Store.SubmitNotificationAction(*a.DeviceID, id.String())
	switch {
	case errors.Is(err, store.ErrNotificationUnavailable):
		srv.writeErr(w, apperr.NotFound("notification_unavailable", "notification action unavailable"))
	case errors.Is(err, store.ErrQueueFull):
		srv.writeErr(w, apperr.New(429, "queue_full", "please try again shortly"))
	case err != nil:
		srv.writeErr(w, err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
