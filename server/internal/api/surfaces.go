package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

func (srv *Server) handleListSurfaces(w http.ResponseWriter, r *http.Request, a *authInfo) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	surfaces, err := srv.svc.Store.ListSurfacesFiltered(q.Get("status"), q.Get("cardId"), q.Get("programId"), limit)
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	if err = srv.svc.Store.Enrich(surfaces); err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.writeJSON(w, 200, map[string]any{"surfaces": surfaces})
}

func (srv *Server) handlePublishSurface(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var in model.SurfaceInput
	if err := decodeJSON(r, &in); err != nil {
		srv.writeErr(w, err)
		return
	}
	sf, err := srv.svc.PublishSurfaceContext(r.Context(), nil, in)
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.writeJSON(w, 201, sf)
}

func (srv *Server) handleGetSurface(w http.ResponseWriter, r *http.Request, a *authInfo) {
	sf, err := srv.svc.Store.PresentedSurface(r.PathValue("id"))
	if errors.Is(err, store.ErrSurfaceNotFound) {
		srv.writeErr(w, apperr.NotFound("surface_not_found", "surface not found"))
		return
	}
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.writeJSON(w, 200, sf)
}

func (srv *Server) handleUpdateSurface(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var in model.SurfaceInput
	if err := decodeJSON(r, &in); err != nil {
		srv.writeErr(w, err)
		return
	}
	sf, err := srv.svc.UpdateSurfaceContext(r.Context(), r.PathValue("id"), in)
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.writeJSON(w, 200, sf)
}

func (srv *Server) handleEndSurface(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var body struct {
		View json.RawMessage `json:"view"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		srv.writeErr(w, err)
		return
	}
	sf, err := srv.svc.EndSurface(r.PathValue("id"), body.View)
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.writeJSON(w, 200, sf)
}
