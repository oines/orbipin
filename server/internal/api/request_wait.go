package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

// The default remains an immediate snapshot. A deadline bounds the entire
// wait, even if other devices keep creating or claiming unrelated requests.
func (h *Hosted) readAgentRequest(r *http.Request, st *store.Store, a *authInfo, id string) (*model.Request, error) {
	start := time.Now()
	read := func() (*model.Request, error) { return st.GetRequest(a.TokenID, id) }
	values, present := r.URL.Query()["wait"]
	if !present {
		return read()
	}
	seconds, err := strconv.ParseUint(values[0], 10, 8)
	if len(values) != 1 || err != nil || seconds > 25 {
		return nil, apperr.BadRequest("invalid_wait", "wait must be an integer between 0 and 25 seconds")
	}
	if seconds == 0 {
		return read()
	}
	// Register before reading so a decision arriving during the first SQL
	// query cannot be missed. No transaction or connection spans a wait.
	changed, unsubscribe := h.hub.watchRequests(a.WorkspaceID)
	defer unsubscribe()
	return waitForRequest(r.Context(), start.Add(time.Duration(seconds)*time.Second), changed, read)
}

func waitForRequest(ctx context.Context, deadline time.Time, changed <-chan struct{}, read func() (*model.Request, error)) (*model.Request, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// GetRequest verifies ownership and the live Agent token on every
		// read, including the final read after a timeout or revocation.
		req, err := read()
		if err != nil || (req.Status != "pending" && req.Status != "executing") || !time.Now().Before(deadline) {
			return req, err
		}
		expiry, err := model.ParseTime(req.ExpiresAt)
		if err != nil {
			return nil, err
		}
		timer := time.NewTimer(min(time.Until(deadline), time.Until(time.UnixMilli(expiry))))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case _, ok := <-changed:
			timer.Stop()
			if !ok {
				return nil, store.ErrRequestUnavailable
			}
		case <-timer.C:
		}
	}
}
