package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/apperr"
	"github.com/orbipin/orbipin/server/internal/core"
	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/store"
	"github.com/orbipin/orbipin/skills"
)

// Hosted is the only HTTP entry point in production. It keeps a single shared
// ServeMux and constructs ephemeral per-request workspace views so idle
// accounts occupy zero memory.
type Hosted struct {
	*Server     // public, stateless handlers and shared config
	db          *store.Postgres
	apple       AppleVerifier
	revoke      AppleRevoker
	challenges  challenges
	hub         *presenceHub
	touches     *touchFlusher
	limits      *writeLimits
	runs        *workspaceRuns
	wakeSched   chan string
	wakeDeliver chan string
	lastScan    atomic.Int64
}

func NewHosted(db *store.Postgres, apple AppleVerifier, revoke AppleRevoker, push *apns.Client, rt *runtime.Engine, base string) *Hosted {
	h := &Hosted{
		Server: &Server{
			svc: &core.Service{PublicURL: base, APNs: push, Runtime: rt},
			mux: http.NewServeMux(),
			upgrader: websocket.Upgrader{
				ReadBufferSize:  4096,
				WriteBufferSize: 4096,
			},
		},
		db:          db,
		apple:       apple,
		revoke:      revoke,
		hub:         newPresenceHub(),
		touches:     newTouchFlusher(db),
		limits:      newWriteLimits(),
		runs:        newWorkspaceRuns(),
		wakeSched:   make(chan string, 256),
		wakeDeliver: make(chan string, 256),
	}
	h.routes()
	return h
}

func (h *Hosted) routes() {
	m := h.mux
	m.HandleFunc("GET /privacy", publicPage("privacy", "隐私政策", "Privacy Policy"))
	m.HandleFunc("GET /support", publicPage("support", "使用帮助", "Support"))
	m.HandleFunc("GET /api/v1/health", h.handleHealth)
	registerResources(m)
	m.HandleFunc("GET /skill.md", h.handleSkill)
	m.HandleFunc("GET /SKILL.md", h.handleSkill)
	m.HandleFunc("GET /api/v1/skill", h.handleSkillJSON)
	m.HandleFunc("POST /api/v1/auth/apple/challenge", h.challenge)
	m.HandleFunc("POST /api/v1/auth/apple", h.signIn)
	m.HandleFunc("GET /s/{key}/SKILL.md", h.handleHostedPrivateSkill)
	m.HandleFunc("/s/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	m.HandleFunc("POST /api/v1/hooks/{key}", h.handleHostedWebhook)
	m.HandleFunc("GET /api/v1/ws", h.handleHostedWS)

	notFound := func(w http.ResponseWriter, _ *http.Request) {
		h.writeErr(w, apperr.NotFound("not_found", "unknown API endpoint"))
	}
	m.HandleFunc("/api/v1/pair", notFound)
	m.HandleFunc("/api/v1/pairing-codes", notFound)

	agentOnly := []string{"agent"}
	h.requestRoutes(agentOnly)
	deviceOnly := []string{"device"}
	adminOrDevice := []string{"admin", "device"}

	m.HandleFunc("GET /api/v1/skill/private", h.auth(agentOnly, (*Server).handleSkillRefresh))
	m.HandleFunc("GET /api/v1/tools/preview", h.auth(agentOnly, (*Server).previewTool))
	m.HandleFunc("GET /api/v1/tools/preview/{platform}", h.auth(agentOnly, (*Server).previewTool))
	m.HandleFunc("GET /api/v1/account/usage", h.auth(adminOnly, (*Server).handleUsage))
	m.HandleFunc("DELETE /api/v1/account", h.auth(adminOnly, h.deleteAccount))

	m.HandleFunc("POST /api/v1/examples/{id}", h.auth(adminOnly, (*Server).handleInstallExample))
	m.HandleFunc("GET /api/v1/programs", h.auth(agentOrAdmin, (*Server).handleListPrograms))
	m.HandleFunc("POST /api/v1/programs", h.auth(agentOrAdmin, (*Server).handleCreateProgram))
	m.HandleFunc("GET /api/v1/programs/{id}", h.auth(agentOrAdmin, (*Server).handleGetProgram))
	m.HandleFunc("PUT /api/v1/programs/{id}", h.auth(agentOrAdmin, (*Server).handleUpdateProgram))
	m.HandleFunc("PATCH /api/v1/programs/{id}", h.auth(agentOrAdmin, (*Server).handlePatchProgram))
	m.HandleFunc("DELETE /api/v1/programs/{id}", h.auth(agentOrAdmin, (*Server).handleDeleteProgram))
	m.HandleFunc("POST /api/v1/programs/{id}/run", h.auth(agentOrAdmin, (*Server).handleRunProgram))

	m.HandleFunc("GET /api/v1/programs/{id}/grants", h.auth(adminOnly, (*Server).handleGrants))
	m.HandleFunc("PUT /api/v1/programs/{id}/grants", h.auth(adminOnly, (*Server).handleGrants))
	m.HandleFunc("POST /api/v1/surfaces/{id}/actions", h.auth(adminOnly, (*Server).handleAction))
	m.HandleFunc("PATCH /api/v1/cards/{id}", h.auth(adminOrDevice, (*Server).handleCard))
	m.HandleFunc("DELETE /api/v1/cards/{id}", h.auth(adminOrDevice, (*Server).handleCard))

	for _, route := range []string{"GET /api/v1/widgets", "POST /api/v1/widgets", "GET /api/v1/widgets/{id}", "PUT /api/v1/widgets/{id}", "DELETE /api/v1/widgets/{id}"} {
		m.HandleFunc(route, h.auth(agentOrAdmin, (*Server).handleWidgets))
	}
	m.HandleFunc("PUT /api/v1/widgets/{id}/data", h.auth(agentOrAdmin, (*Server).handleWidgetData))
	m.HandleFunc("GET /api/v1/surfaces", h.auth(agentOrAdmin, (*Server).handleListSurfaces))
	m.HandleFunc("POST /api/v1/surfaces", h.auth(agentOrAdmin, (*Server).handlePublishSurface))
	m.HandleFunc("GET /api/v1/surfaces/{id}", h.auth(agentOrAdmin, (*Server).handleGetSurface))
	m.HandleFunc("PUT /api/v1/surfaces/{id}", h.auth(agentOrAdmin, (*Server).handleUpdateSurface))
	m.HandleFunc("POST /api/v1/surfaces/{id}/end", h.auth(agentOrAdmin, (*Server).handleEndSurface))

	m.HandleFunc("GET /api/v1/events", h.auth(agentOrAdmin, (*Server).handleListEvents))

	m.HandleFunc("GET /api/v1/devices", h.auth(adminOnly, (*Server).handleListDevices))
	m.HandleFunc("PATCH /api/v1/devices/{id}", h.auth(adminOnly, (*Server).handlePatchDevice))
	m.HandleFunc("DELETE /api/v1/devices/{id}", h.auth(adminOnly, (*Server).handleDeleteDevice))

	m.HandleFunc("DELETE /api/v1/device/self", h.auth(deviceOnly, (*Server).handleLeave))
	m.HandleFunc("GET /api/v1/device/state", h.auth(deviceOnly, (*Server).handleDeviceState))
	m.HandleFunc("POST /api/v1/device/push-tokens", h.auth(deviceOnly, (*Server).handleDevicePushTokens))
	m.HandleFunc("POST /api/v1/device/notification-actions", h.auth(deviceOnly, (*Server).handleNotificationAction))
	m.HandleFunc("POST /api/v1/device/live-activities", h.auth(deviceOnly, (*Server).handleLiveActivityCreate))
	m.HandleFunc("DELETE /api/v1/device/live-activities/{activityId}", h.auth(deviceOnly, (*Server).handleLiveActivityDelete))
	m.HandleFunc("POST /api/v1/actions", h.auth(deviceOnly, (*Server).handleAction))

	m.HandleFunc("GET /api/v1/settings", h.auth(adminOnly, (*Server).handleSettings))
	m.HandleFunc("GET /api/v1/tokens", h.auth(adminOnly, (*Server).handleListTokens))
	m.HandleFunc("POST /api/v1/tokens", h.auth(adminOnly, (*Server).handleCreateToken))
	m.HandleFunc("DELETE /api/v1/tokens/{id}", h.auth(adminOnly, (*Server).handleRevokeToken))
	m.HandleFunc("GET /api/v1/secrets", h.auth(adminOnly, (*Server).handleListSecrets))
	m.HandleFunc("PUT /api/v1/secrets/{name}", h.auth(adminOnly, (*Server).handlePutSecret))
	m.HandleFunc("DELETE /api/v1/secrets/{name}", h.auth(adminOnly, (*Server).handleDeleteSecret))

	m.HandleFunc("/api/v1/", func(w http.ResponseWriter, r *http.Request) {
		if _, err := h.authenticate(r.Context(), bearerFromHeader(r)); errors.Is(err, sql.ErrNoRows) {
			h.writeErr(w, apperr.New(401, "unauthorized", "missing or invalid token"))
			return
		} else if err != nil {
			h.writeErr(w, err)
			return
		}
		h.writeErr(w, apperr.NotFound("not_found", "unknown API endpoint"))
	})
}

func (h *Hosted) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// Do not redirect a URL containing a credential to a normalized path.
	if r.URL.RawPath != "" && strings.Contains(strings.ToLower(r.URL.RawPath), "%2f") || strings.Contains(r.URL.Path, "//") || strings.Contains(r.URL.Path, "/../") || strings.Contains(r.URL.Path, "/./") {
		http.NotFound(w, r)
		return
	}
	h.mux.ServeHTTP(w, r)
}

func (h *Hosted) ephemeral(id string) *Server {
	st := h.db.Scoped(id)
	svc := core.NewScoped(st, h.hub.For(id), h.svc.APNs, h.svc.Runtime, h.svc.PublicURL, func() { h.notifyDeliver(id) })
	return &Server{
		tools:       h.tools,
		workspaceID: id,
		svc:         svc,
		upgrader:    h.upgrader,
		hub:         h.hub,
	}
}

func (h *Hosted) authenticate(ctx context.Context, raw string) (*authInfo, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 32 || len(raw) > 256 {
		return nil, sql.ErrNoRows
	}
	ta, err := h.db.AuthenticateToken(ctx, store.HashToken(raw))
	if err != nil {
		return nil, err
	}
	a := &authInfo{
		WorkspaceID: ta.WorkspaceID,
		TokenID:     ta.TokenID,
		SubjectID:   ta.TokenID,
		Role:        ta.Kind,
		DeviceID:    ta.DeviceID,
	}
	switch ta.Kind {
	case "agent":
		h.touches.Record(ta.WorkspaceID, "agent", ta.TokenID, model.NowMs())
	case "device", "manager":
		a.SubjectID = *ta.DeviceID
		if ta.Kind == "manager" {
			a.Role = "admin"
		}
		h.touches.Record(ta.WorkspaceID, "device", *ta.DeviceID, model.NowMs())
	}
	return a, nil
}

func (h *Hosted) auth(allow []string, fn func(*Server, http.ResponseWriter, *http.Request, *authInfo)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a, err := h.authenticate(r.Context(), bearerFromHeader(r))
		if errors.Is(err, sql.ErrNoRows) {
			h.writeErr(w, apperr.New(401, "unauthorized", "missing or invalid token"))
			return
		}
		if err != nil {
			h.writeErr(w, err)
			return
		}
		if !slices.Contains(allow, a.Role) {
			h.writeErr(w, apperr.New(403, "forbidden", "token kind is not allowed for this endpoint"))
			return
		}
		isWrite := r.Method != http.MethodGet && r.Method != http.MethodHead
		if isWrite && !h.limits.allow(a.WorkspaceID, time.Now(), 120) {
			h.writeErr(w, apperr.New(429, "rate_limited", "too many changes, try again shortly"))
			return
		}
		srv := h.ephemeral(a.WorkspaceID)
		if isWrite && r.URL.Path != "/api/v1/account" {
			defer h.notifySched(a.WorkspaceID)
		}
		fn(srv, w, r, a)
	}
}

func (h *Hosted) handleHostedPrivateSkill(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	key := r.PathValue("key")
	if key == "" || key != strings.TrimSpace(key) {
		http.NotFound(w, r)
		return
	}
	a, err := h.authenticate(r.Context(), key)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && a.Role != "agent") {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.writeErr(w, err)
		return
	}
	writeSkill(w, skills.RenderPrivate(h.baseURL(r), key))
}

func (h *Hosted) handleHostedWebhook(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if len(key) == 0 || len(key) > 256 {
		http.NotFound(w, r)
		return
	}
	ws, err := h.db.HookWorkspace(r.Context(), key)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.writeErr(w, err)
		return
	}
	if !h.limits.allow(ws, time.Now(), 120) {
		h.writeErr(w, apperr.New(429, "rate_limited", "too many changes, try again shortly"))
		return
	}
	srv := h.ephemeral(ws)
	defer h.notifySched(ws)
	srv.handleWebhook(w, r)
}

func (h *Hosted) handleHostedWS(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(bearerFromHeader(r))
	a, err := h.authenticate(r.Context(), raw)
	if errors.Is(err, sql.ErrNoRows) {
		h.writeErr(w, apperr.New(401, "unauthorized", "missing or invalid token"))
		return
	}
	if err != nil {
		h.writeErr(w, err)
		return
	}
	srv := h.ephemeral(a.WorkspaceID)
	hash := store.HashToken(raw)
	srv.serveWS(w, r, a, func() bool {
		cur, err := h.db.AuthenticateToken(r.Context(), hash)
		return err == nil && cur != nil
	})
}

type window struct {
	mu    sync.Mutex
	end   time.Time
	count int
}

func (b *window) allow(now time.Time, maxCount int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !now.Before(b.end) {
		b.end = now.Add(time.Minute)
		b.count = 0
	}
	if b.count >= maxCount {
		return false
	}
	b.count++
	return true
}

// writeLimits tracks per-workspace write rate windows with periodic expiry
// cleanup so idle tenants do not retain memory on constrained hosts.
type writeLimits struct {
	mu      sync.Mutex
	buckets map[string]*window
}

func newWriteLimits() *writeLimits {
	return &writeLimits{buckets: make(map[string]*window)}
}

func (l *writeLimits) allow(ws string, now time.Time, maxCount int) bool {
	l.mu.Lock()
	w := l.buckets[ws]
	if w == nil {
		w = &window{}
		l.buckets[ws] = w
	}
	l.mu.Unlock()
	return w.allow(now, maxCount)
}

func (l *writeLimits) delete(ws string) {
	l.mu.Lock()
	delete(l.buckets, ws)
	l.mu.Unlock()
}

func (l *writeLimits) sweep(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for ws, w := range l.buckets {
		w.mu.Lock()
		expired := !now.Before(w.end)
		w.mu.Unlock()
		if expired {
			delete(l.buckets, ws)
		}
	}
}

func (l *writeLimits) runSweep(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			l.sweep(now)
		}
	}
}
