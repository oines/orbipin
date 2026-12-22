package api

import (
	"net/http"

	"github.com/gorilla/websocket"
	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/core"
)

const apiVersion = "1.1.0"

type Server struct {
	tools                         previewTools
	workspaceID                   string
	identities                    identityResolver
	invitationBudget, setupBudget pairBudget
	svc                           *core.Service
	mux                           *http.ServeMux
	upgrader                      websocket.Upgrader
	sockets                       socketRegistry
	hub                           *presenceHub
}

func (srv *Server) addSocket(c *websocket.Conn, a *authInfo) {
	if srv.hub != nil {
		srv.hub.AddSocket(srv.workspaceID, c, a)
		return
	}
	srv.sockets.add(c, a)
}

func (srv *Server) removeSocket(c *websocket.Conn) {
	if srv.hub != nil {
		srv.hub.RemoveSocket(srv.workspaceID, c)
		return
	}
	srv.sockets.remove(c)
}

func (srv *Server) revokeSockets(kind, id string) {
	if srv.hub != nil {
		srv.hub.Revoke(srv.workspaceID, kind, id)
		return
	}
	srv.sockets.revoke(kind, id)
}

func (srv *Server) revalidateSockets() {
	if srv.hub != nil {
		srv.hub.Revalidate(srv.workspaceID, srv.svc.Store)
		return
	}
	srv.sockets.revalidate(srv.svc.Store)
}

func (srv *Server) subscribeBus() (<-chan map[string]any, func()) {
	if srv.hub != nil {
		return srv.hub.Subscribe(srv.workspaceID)
	}
	return srv.svc.Bus.Subscribe()
}

func New(svc *core.Service) (*Server, error) {
	srv := &Server{
		workspaceID: svc.Store.WorkspaceID(),
		identities:  localIdentity{store: svc.Store},
		svc:         svc,
		mux:         http.NewServeMux(),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  4096,
			WriteBufferSize: 4096,
		},
	}
	srv.routes()
	return srv, nil
}

func (srv *Server) Handler() http.Handler { return srv.mux }

var agentOrAdmin = []string{"admin", "agent"}
var adminOnly = []string{"admin"}

func (srv *Server) routes() {
	m := srv.mux
	m.HandleFunc("GET /api/v1/health", srv.handleHealth)
	m.HandleFunc("GET /s/{key}/SKILL.md", srv.handlePrivateSkill)
	m.HandleFunc("/s/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	registerResources(m)
	m.HandleFunc("GET /skill.md", srv.handleSkill)
	m.HandleFunc("GET /SKILL.md", srv.handleSkill)
	m.HandleFunc("GET /api/v1/skill", srv.handleSkillJSON)
	m.HandleFunc("GET /api/v1/skill/private", srv.auth([]string{"agent"}, srv.handleSkillRefresh))
	if srv.svc.Store.Hosted() {
		for _, path := range []string{"GET /api/v1/tools/preview", "GET /api/v1/tools/preview/{platform}"} {
			m.HandleFunc(path, srv.auth([]string{"agent"}, srv.previewTool))
		}
		m.HandleFunc("GET /api/v1/account/usage", srv.auth(adminOnly, srv.handleUsage))
	} else {
		m.HandleFunc("POST /api/v1/pair", srv.handlePair)
	}
	m.HandleFunc("POST /api/v1/hooks/{key}", srv.handleWebhook)
	m.HandleFunc("GET /api/v1/ws", srv.handleWS)

	m.HandleFunc("POST /api/v1/examples/{id}", srv.auth(adminOnly, srv.handleInstallExample))
	m.HandleFunc("GET /api/v1/programs", srv.auth(agentOrAdmin, srv.handleListPrograms))
	m.HandleFunc("POST /api/v1/programs", srv.auth(agentOrAdmin, srv.handleCreateProgram))
	m.HandleFunc("GET /api/v1/programs/{id}", srv.auth(agentOrAdmin, srv.handleGetProgram))
	m.HandleFunc("PUT /api/v1/programs/{id}", srv.auth(agentOrAdmin, srv.handleUpdateProgram))
	m.HandleFunc("PATCH /api/v1/programs/{id}", srv.auth(agentOrAdmin, srv.handlePatchProgram))
	m.HandleFunc("DELETE /api/v1/programs/{id}", srv.auth(agentOrAdmin, srv.handleDeleteProgram))
	m.HandleFunc("POST /api/v1/programs/{id}/run", srv.auth(agentOrAdmin, srv.handleRunProgram))

	m.HandleFunc("GET /api/v1/programs/{id}/grants", srv.auth(adminOnly, srv.handleGrants))
	m.HandleFunc("PUT /api/v1/programs/{id}/grants", srv.auth(adminOnly, srv.handleGrants))
	m.HandleFunc("POST /api/v1/surfaces/{id}/actions", srv.auth(adminOnly, srv.handleAction))
	for _, method := range []string{"PATCH", "DELETE"} {
		m.HandleFunc(method+" /api/v1/cards/{id}", srv.auth([]string{"admin", "device"}, srv.handleCard))
	}

	for _, route := range []string{"GET /api/v1/widgets", "POST /api/v1/widgets", "GET /api/v1/widgets/{id}", "PUT /api/v1/widgets/{id}", "DELETE /api/v1/widgets/{id}"} {
		m.HandleFunc(route, srv.auth(agentOrAdmin, srv.handleWidgets))
	}
	m.HandleFunc("PUT /api/v1/widgets/{id}/data", srv.auth(agentOrAdmin, srv.handleWidgetData))
	m.HandleFunc("GET /api/v1/surfaces", srv.auth(agentOrAdmin, srv.handleListSurfaces))
	m.HandleFunc("POST /api/v1/surfaces", srv.auth(agentOrAdmin, srv.handlePublishSurface))
	m.HandleFunc("GET /api/v1/surfaces/{id}", srv.auth(agentOrAdmin, srv.handleGetSurface))
	m.HandleFunc("PUT /api/v1/surfaces/{id}", srv.auth(agentOrAdmin, srv.handleUpdateSurface))
	m.HandleFunc("POST /api/v1/surfaces/{id}/end", srv.auth(agentOrAdmin, srv.handleEndSurface))

	m.HandleFunc("GET /api/v1/events", srv.auth(agentOrAdmin, srv.handleListEvents))

	if !srv.svc.Store.Hosted() {
		m.HandleFunc("POST /api/v1/pairing-codes", srv.auth(adminOnly, srv.handleCreatePairingCode))
	}
	m.HandleFunc("GET /api/v1/devices", srv.auth(adminOnly, srv.handleListDevices))
	m.HandleFunc("PATCH /api/v1/devices/{id}", srv.auth(adminOnly, srv.handlePatchDevice))
	m.HandleFunc("DELETE /api/v1/devices/{id}", srv.auth(adminOnly, srv.handleDeleteDevice))

	m.HandleFunc("DELETE /api/v1/device/self", srv.auth([]string{"device"}, srv.handleLeave))
	m.HandleFunc("GET /api/v1/device/state", srv.auth([]string{"device"}, srv.handleDeviceState))
	m.HandleFunc("POST /api/v1/device/push-tokens", srv.auth([]string{"device"}, srv.handleDevicePushTokens))
	m.HandleFunc("POST /api/v1/device/notification-actions", srv.auth([]string{"device"}, srv.handleNotificationAction))
	m.HandleFunc("POST /api/v1/device/live-activities", srv.auth([]string{"device"}, srv.handleLiveActivityCreate))
	m.HandleFunc("DELETE /api/v1/device/live-activities/{activityId}", srv.auth([]string{"device"}, srv.handleLiveActivityDelete))
	m.HandleFunc("POST /api/v1/actions", srv.auth([]string{"device"}, srv.handleAction))

	m.HandleFunc("GET /api/v1/settings", srv.auth(adminOnly, srv.handleSettings))
	m.HandleFunc("GET /api/v1/tokens", srv.auth(adminOnly, srv.handleListTokens))
	m.HandleFunc("POST /api/v1/tokens", srv.auth(adminOnly, srv.handleCreateToken))
	m.HandleFunc("DELETE /api/v1/tokens/{id}", srv.auth(adminOnly, srv.handleRevokeToken))
	m.HandleFunc("GET /api/v1/secrets", srv.auth(adminOnly, srv.handleListSecrets))
	m.HandleFunc("PUT /api/v1/secrets/{name}", srv.auth(adminOnly, srv.handlePutSecret))
	m.HandleFunc("DELETE /api/v1/secrets/{name}", srv.auth(adminOnly, srv.handleDeleteSecret))

	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		srv.writeErr(w, apperr.NotFound("not_found", "unknown API endpoint"))
	})
}
