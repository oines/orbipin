package api

import (
	"errors"
	"net/http"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

func (srv *Server) decorateSummary(p *model.ProgramSummary, base string) {
	for i := range p.Triggers {
		if p.Triggers[i].Kind == "webhook" && p.Triggers[i].WebhookKey != "" {
			p.Triggers[i].WebhookURL = base + "/api/v1/hooks/" + p.Triggers[i].WebhookKey
		}
	}
}

func (srv *Server) decorateDetail(p *model.ProgramDetail, base string) {
	srv.decorateSummary(&p.ProgramSummary, base)
}

func (srv *Server) handleListPrograms(w http.ResponseWriter, r *http.Request, a *authInfo) {
	programs, err := srv.svc.Store.ListPrograms()
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	base := srv.baseURL(r)
	for i := range programs {
		srv.decorateSummary(&programs[i], base)
	}
	srv.writeJSON(w, 200, map[string]any{"programs": programs})
}

func (srv *Server) handleCreateProgram(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var in model.ProgramInput
	if err := decodeJSON(r, &in); err != nil {
		srv.writeErr(w, err)
		return
	}
	detail, err := srv.svc.CreateProgramForCaller(in, a.Role == "agent")
	if err != nil {
		if a.Role == "agent" {
			srv.svc.Store.ObserveRequest("agent_create_failed")
		}
		srv.writeErr(w, err)
		return
	}
	srv.decorateDetail(detail, srv.baseURL(r))
	srv.writeJSON(w, 201, detail)
}

func (srv *Server) handleGetProgram(w http.ResponseWriter, r *http.Request, a *authInfo) {
	detail, err := srv.svc.Store.GetProgramDetail(r.PathValue("id"))
	if errors.Is(err, store.ErrProgramNotFound) {
		srv.writeErr(w, apperr.NotFound("program_not_found", "program not found"))
		return
	}
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.decorateDetail(detail, srv.baseURL(r))
	srv.writeJSON(w, 200, detail)
}

func (srv *Server) handleUpdateProgram(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var in model.ProgramInput
	if err := decodeJSON(r, &in); err != nil {
		srv.writeErr(w, err)
		return
	}
	detail, err := srv.svc.UpdateProgram(r.PathValue("id"), in)
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	if a.Role == "admin" {
		srv.svc.Store.ObserveRequest("edit")
	}
	srv.decorateDetail(detail, srv.baseURL(r))
	srv.writeJSON(w, 200, detail)
}

func (srv *Server) handlePatchProgram(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var in model.ProgramInput
	if err := decodeJSON(r, &in); err != nil {
		srv.writeErr(w, err)
		return
	}
	if in.Name == nil && in.Enabled == nil || in.DisplayName != nil || in.Symbol != nil || in.Behaviors != nil || in.Actions != nil {
		srv.writeErr(w, apperr.BadRequest("invalid_patch", "only name and enabled can be patched"))
		return
	}
	patch := model.ProgramInput{Name: in.Name, Enabled: in.Enabled, ExpectedUpdatedAt: in.ExpectedUpdatedAt}
	detail, err := srv.svc.UpdateProgram(r.PathValue("id"), patch)
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	if a.Role == "admin" {
		srv.svc.Store.ObserveRequest("edit")
	}
	srv.decorateDetail(detail, srv.baseURL(r))
	srv.writeJSON(w, 200, detail)
}

func (srv *Server) handleDeleteProgram(w http.ResponseWriter, r *http.Request, a *authInfo) {
	if err := srv.svc.DeleteProgram(r.PathValue("id")); err != nil {
		srv.writeErr(w, err)
		return
	}
	w.WriteHeader(204)
}

func (srv *Server) handleRunProgram(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var body struct {
		Payload map[string]any `json:"payload"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		srv.writeErr(w, err)
		return
	}
	jobID, err := srv.svc.ManualRun(r.PathValue("id"), body.Payload)
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	if a.Role == "admin" {
		srv.svc.Store.ObserveRequest("manual_run")
	}
	recordJobs(w, jobID)
	srv.writeJSON(w, 202, map[string]any{"jobId": jobID})
}
