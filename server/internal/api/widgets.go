package api

import (
	"encoding/json"
	"net/http"
	"slices"

	"github.com/orbipin/orbipin/server/internal/core"
	"github.com/orbipin/orbipin/server/internal/model"
)

func (srv *Server) handleWidgets(w http.ResponseWriter, r *http.Request, a *authInfo) {
	id := r.PathValue("id")
	var result any
	var err error
	status := http.StatusOK
	switch r.Method {
	case http.MethodGet:
		if id == "" {
			var items []model.Surface
			items, err = srv.svc.DeviceSurfaces()
			result = map[string]any{"widgets": slices.DeleteFunc(items, func(s model.Surface) bool { return s.LocalWidget == nil })}
		} else {
			result, err = srv.svc.GetWidget(id)
		}
	case http.MethodPost, http.MethodPut:
		var in core.WidgetInput
		if err = decodeJSON(r, &in); err == nil {
			result, err = srv.svc.SaveWidget(id, in)
		}
		if id == "" {
			status = http.StatusCreated
		}
	case http.MethodDelete:
		var sf *model.Surface
		sf, err = srv.svc.GetWidget(id)
		if err == nil {
			err = srv.svc.DeleteCard(sf.CardID)
		}
		result = map[string]bool{"deleted": true}
	}
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.writeJSON(w, status, result)
}

func (srv *Server) handleWidgetData(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var in struct {
		Data json.RawMessage `json:"data"`
	}
	if err := decodeJSON(r, &in); err != nil {
		srv.writeErr(w, err)
		return
	}
	result, err := srv.svc.SetWidgetData(r.PathValue("id"), in.Data)
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.writeJSON(w, http.StatusOK, result)
}
