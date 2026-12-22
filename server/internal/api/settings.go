package api

import (
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/view"
)

func (srv *Server) handleUsage(w http.ResponseWriter, _ *http.Request, _ *authInfo) {
	usage, err := srv.svc.Store.WidgetUsage()
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.writeJSON(w, http.StatusOK, map[string]any{"widgets": usage})
}

func (srv *Server) handleSettings(w http.ResponseWriter, r *http.Request, a *authInfo) {
	svc := srv.svc
	srv.writeJSON(w, 200, map[string]any{
		"workspaceId": srv.workspaceID,
		"version":     apiVersion,
		"serverTime":  model.FormatMs(model.NowMs()),
		"publicUrl":   srv.baseURL(r),
		"apns": map[string]any{
			"configured":  svc.APNs.Configured(),
			"environment": svc.APNs.Environment(),
			"topic":       svc.APNs.Topic(),
		},
		"limits": map[string]any{
			"programTimeoutMs":     svc.Runtime.TimeoutMs,
			"memoryLimitBytes":     svc.Runtime.MemoryLimit,
			"liveActivityMaxBytes": view.MaxLiveActivityBytes,
			"maxViewBytes":         view.MaxViewBytes,
		},
	})
}

func (srv *Server) handleListTokens(w http.ResponseWriter, r *http.Request, a *authInfo) {
	tokens, err := srv.svc.Store.ListTokens()
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.writeJSON(w, 200, map[string]any{"tokens": tokens})
}

func (srv *Server) handleCreateToken(w http.ResponseWriter, r *http.Request, a *authInfo) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		srv.writeErr(w, err)
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" || len([]rune(name)) > 64 {
		srv.writeErr(w, apperr.BadRequest("invalid_name", "name must be 1..64 characters"))
		return
	}
	raw, meta, err := srv.svc.Store.CreateToken(name, "agent", nil)
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	prompt := "Read and install this private OrbiPin Skill. Use it when I ask about widgets, automations or device requests. Default to View v2 for new widgets.\nKeep this URL private and don’t share it elsewhere."
	if wantsChinese(r) {
		prompt = "请读取并安装这份私有 OrbiPin Skill，以后按我的要求管理小组件、自动化和设备请求。新建小组件默认使用 View v2。\n请妥善保管这个 URL，不要发到别的地方。"
	}
	srv.writeJSON(w, 201, map[string]any{
		"prompt": prompt + "\n" + srv.baseURL(r) + "/s/" + raw + "/SKILL.md",
		"id":     meta.ID, "name": meta.Name, "kind": meta.Kind, "token": raw, "createdAt": meta.CreatedAt,
	})
}

func (srv *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request, a *authInfo) {
	if err := srv.svc.Store.RevokeToken(r.PathValue("id")); errors.Is(err, sql.ErrNoRows) {
		srv.writeErr(w, apperr.NotFound("token_not_found", "token not found"))
		return
	} else if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.revokeSockets("token", r.PathValue("id"))
	srv.svc.RequestsChanged()
	w.WriteHeader(204)
}

var secretNameRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

func (srv *Server) handleListSecrets(w http.ResponseWriter, r *http.Request, a *authInfo) {
	secrets, err := srv.svc.Store.ListSecrets()
	if err != nil {
		srv.writeErr(w, err)
		return
	}
	srv.writeJSON(w, 200, map[string]any{"secrets": secrets})
}

func (srv *Server) handlePutSecret(w http.ResponseWriter, r *http.Request, a *authInfo) {
	name := r.PathValue("name")
	if !secretNameRe.MatchString(name) {
		srv.writeErr(w, apperr.BadRequest("invalid_name", "secret name must match [A-Za-z0-9_]{1,64}"))
		return
	}
	var body struct {
		Value string `json:"value"`
	}
	if err := decodeJSON(r, &body); err != nil {
		srv.writeErr(w, err)
		return
	}
	if len(body.Value) > 8192 {
		srv.writeErr(w, apperr.BadRequest("invalid_value", "secret value is too long"))
		return
	}
	if err := srv.svc.Store.SetSecret(name, body.Value); err != nil {
		srv.writeErr(w, err)
		return
	}
	w.WriteHeader(204)
}

func (srv *Server) handleDeleteSecret(w http.ResponseWriter, r *http.Request, a *authInfo) {
	if err := srv.svc.Store.DeleteSecret(r.PathValue("name")); err != nil {
		srv.writeErr(w, err)
		return
	}
	w.WriteHeader(204)
}
