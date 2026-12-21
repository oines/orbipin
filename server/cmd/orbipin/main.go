// Command orbipin serves the hosted product. The development-only SQLite
// command is a separate binary and is never part of a deployment.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/orbipin/orbipin/server/internal/api"
	"github.com/orbipin/orbipin/server/internal/apns"
	"github.com/orbipin/orbipin/server/internal/appleid"
	"github.com/orbipin/orbipin/server/internal/billing"
	"github.com/orbipin/orbipin/server/internal/runtime"
	"github.com/orbipin/orbipin/server/internal/store"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func env(k, fallback string) string {
	if s := strings.TrimSpace(os.Getenv(k)); s != "" {
		return s
	}
	return fallback
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	vaultKey, err := os.ReadFile(env("ORBIPIN_VAULT_KEY_FILE", filepath.Join(os.Getenv("CREDENTIALS_DIRECTORY"), "vault.key")))
	if err != nil {
		return fmt.Errorf("read vault key: %w", err)
	}
	vault, err := store.NewVault(vaultKey)
	clear(vaultKey)
	if err != nil {
		return err
	}
	db, err := store.OpenPostgres(ctx, env("ORBIPIN_DATABASE_URL", "postgres://orbipin@/orbipin?host=/var/run/postgresql&sslmode=disable"))
	if err != nil {
		return err
	}
	defer db.Close()
	db.UseVault(vault)
	// No paid entitlement provider is installed. Only the server selects the policy.
	policy, err := billing.NewWidgetPolicy(os.Getenv("ORBIPIN_FREE_WIDGET_LIMIT"), os.Getenv("ORBIPIN_PAID_WIDGET_LIMIT"), nil)
	if err != nil {
		return err
	}
	db.UseWidgetPolicy(policy)

	rt := runtime.NewIsolated(env("ORBIPIN_SOCKET", "/run/orbipin-sandbox/runner.sock"))
	ready, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for rt.Ready(ready) != nil {
		select {
		case <-ready.Done():
			return errors.New("script sandbox unavailable")
		case <-time.After(250 * time.Millisecond):
		}
	}

	base := env("ORBIPIN_PUBLIC_URL", "https://orbipin.oines.dev")
	if !strings.HasPrefix(base, "https://") {
		return errors.New("public URL must use HTTPS")
	}
	ios := env("ORBIPIN_IOS_ID", "com.orbipin.app")
	mac := env("ORBIPIN_MAC_ID", "com.orbipin.mac")
	team := os.Getenv("ORBIPIN_APPLE_TEAM_ID")
	apple := appleid.New(ios, mac)
	var revoke api.AppleRevoker
	if path := os.Getenv("ORBIPIN_SIGNIN_KEY_FILE"); path != "" {
		revoke, err = apple.NewRevoker(team, os.Getenv("ORBIPIN_SIGNIN_KEY_ID"), path)
		if err != nil {
			return err
		}
	}
	cfg := apns.Config{Topic: ios, TeamID: team, KeyPath: os.Getenv("ORBIPIN_APNS_KEY_FILE"), KeyID: os.Getenv("ORBIPIN_APNS_KEY_ID"), Environment: env("ORBIPIN_APNS_ENV", "production")}
	push, err := apns.New(cfg)
	if err != nil {
		return err
	}
	if cfg.Environment != "production" && cfg.Environment != "sandbox" || (cfg.KeyPath != "" || cfg.KeyID != "") && !push.Configured() {
		return errors.New("invalid APNs configuration")
	}

	h := api.NewHosted(db, apple, revoke, push, rt, strings.TrimRight(base, "/"))
	// Resolve relative to this binary so an atomic switch always serves matching tools.
	dir := "/opt/orbipin/preview"
	if binary, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(binary), "preview")
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			dir = candidate
		}
	}
	if err := h.ConfigurePreviewTools(env("ORBIPIN_PREVIEW_TOOLS", dir)); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", env("ORBIPIN_ADDR", "127.0.0.1:8787"))
	if err != nil {
		return err
	}
	defer listener.Close()
	if addr, ok := listener.Addr().(*net.TCPAddr); !ok || !addr.IP.IsLoopback() {
		return errors.New("bind the API to loopback behind the HTTPS proxy")
	}
	probe := readiness{address: listener.Addr().String(), queue: db.QueueBacklogged, sandbox: rt.Ready, lastScan: h.LastScan}
	server := &http.Server{Handler: api.WithLogging(probe.wrap(h)), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 75 * time.Second, MaxHeaderBytes: 32 << 10, BaseContext: func(net.Listener) context.Context { return ctx }}
	log.Printf("hosted API ready on %s, APNs=%t, Apple revocation=%t", listener.Addr(), push.Configured(), revoke != nil)
	// Keep the final minute open until requests and scheduler jobs drain.
	metricsCtx, stopMetrics := context.WithCancel(context.Background())
	var metrics, workers sync.WaitGroup
	metrics.Go(func() { db.RunOpsMetrics(metricsCtx) })
	workers.Go(func() { h.Run(ctx) })
	workers.Go(func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := db.Prune(ctx, now.Add(-3*24*time.Hour).UnixMilli()); err != nil && ctx.Err() == nil {
					log.Print("history cleanup failed")
				}
			}
		}
	})
	result := make(chan error, 1)
	go func() { result <- server.Serve(listener) }()
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err = server.Shutdown(shutdown)
	case err = <-result:
		stop()
	}
	workers.Wait()
	stopMetrics()
	metrics.Wait()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
