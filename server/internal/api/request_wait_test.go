package api

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/orbipin/orbipin/server/internal/model"
	"github.com/orbipin/orbipin/server/internal/store"
)

func TestRequestWaitUsesOriginalDeadlineAndFreshSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		updates := make(chan struct{}, 1)
		start := time.Now()
		go func() {
			for range 4 {
				time.Sleep(5 * time.Second)
				updates <- struct{}{}
			}
		}()
		reads := 0
		got, err := waitForRequest(t.Context(), start.Add(25*time.Second), updates, func() (*model.Request, error) {
			reads++
			status := "pending"
			if reads > 1 {
				status = "executing"
			}
			return &model.Request{Status: status, ExpiresAt: model.FormatMs(start.Add(time.Minute).UnixMilli())}, nil
		})
		if err != nil || got.Status != "executing" || time.Since(start) != 25*time.Second || reads != 6 {
			t.Fatalf("snapshot=%v err=%v delay=%v reads=%d", got, err, time.Since(start), reads)
		}
	})
}

func TestRequestWaitExpiryAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		got, err := waitForRequest(t.Context(), start.Add(25*time.Second), nil, func() (*model.Request, error) {
			if time.Since(start) >= 2*time.Second {
				return &model.Request{Status: "expired"}, nil
			}
			return &model.Request{Status: "pending", ExpiresAt: model.FormatMs(start.Add(2 * time.Second).UnixMilli())}, nil
		})
		if err != nil || got.Status != "expired" || time.Since(start) != 2*time.Second {
			t.Fatal(got, err, time.Since(start))
		}
		ctx, cancel := context.WithCancel(t.Context())
		go func() { time.Sleep(time.Second); cancel() }()
		_, err = waitForRequest(ctx, start.Add(25*time.Second), nil, func() (*model.Request, error) {
			return &model.Request{Status: "pending", ExpiresAt: model.FormatMs(start.Add(time.Hour).UnixMilli())}, nil
		})
		if !errors.Is(err, context.Canceled) || time.Since(start) != 3*time.Second {
			t.Fatal(err, time.Since(start))
		}
	})
}

func TestRequestWatchersAreIndependentOfWebSockets(t *testing.T) {
	hub := newPresenceHub()
	ch, stop := hub.watchRequests("one")
	hub.DeviceConnected("one", "phone")
	hub.DeviceDisconnected("one", "phone")
	hub.Publish("two", map[string]any{"type": "requests.changed"})
	hub.Publish("one", map[string]any{"type": "cards.changed"})
	if len(ch) != 0 {
		t.Fatal("unrelated update")
	}
	for range 100 {
		hub.Publish("one", map[string]any{"type": "requests.changed"})
	}
	if len(ch) != 1 {
		t.Fatal("missed or unbounded wakeups")
	}
	<-ch
	hub.CloseWorkspace("one")
	if _, ok := <-ch; ok {
		t.Fatal("deleted account retained watchers")
	}
	_, newStop := hub.watchRequests("one")
	stop()
	if hub.RoomCount() != 1 {
		t.Fatal("late unsubscribe affected new room")
	}
	newStop()
	if hub.RoomCount() != 0 {
		t.Fatal("idle workspace retained")
	}
}

func TestHostedRequestLongPoll(t *testing.T) {
	dsn := os.Getenv("ORBIPIN_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("requires temporary Postgres")
	}
	db, err := store.OpenPostgres(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	vault, err := store.NewVault(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	db.UseVault(vault)
	sub := store.NewID("longpoll")
	st, err := db.AppleWorkspace(t.Context(), sub)
	if err != nil {
		t.Fatal(err)
	}
	defer db.DeleteAccount(t.Context(), st.WorkspaceID(), sub)
	session, err := st.RegisterDevice(model.Device{Platform: "ios"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.RegisterRequestDevice(session.Device.ID, 2, []string{"timer.start"}); err != nil {
		t.Fatal(err)
	}
	agent, meta, err := st.CreateToken("Author", "agent", nil)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHosted(db, nil, nil, nil, nil, "")
	create := func(key string) string {
		t.Helper()
		r, err := st.CreateRequest(meta.ID, model.RequestInput{Key: key, Type: "timer.start", Reason: "Test", Params: map[string]any{"durationSeconds": float64(60)}})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	call := func(ctx context.Context, method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, "/api/v1/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		return out
	}
	poll := func(id string) <-chan *httptest.ResponseRecorder {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		t.Cleanup(cancel)
		ch := make(chan *httptest.ResponseRecorder, 1)
		go func() { ch <- call(ctx, "GET", "requests/"+id+"?wait=25", agent, "") }()
		for h.hub.RoomCount() == 0 {
			select {
			case <-ctx.Done():
				t.Fatal("listener not registered")
			case result := <-ch:
				t.Fatalf("returned too soon: %d %s", result.Code, result.Body)
			case <-time.After(time.Millisecond):
			}
		}
		return ch
	}
	id := create("tea")
	for _, query := range []string{"-1", "26", "a", "1.2", "", "1&wait=2"} {
		if out := call(t.Context(), "GET", "requests/"+id+"?wait="+query, agent, ""); out.Code != 400 {
			t.Fatal(query, out.Code)
		}
	}
	if out := call(t.Context(), "GET", "requests/"+id+"?wait=0", agent, ""); out.Code != 200 || !strings.Contains(out.Body.String(), `"status":"pending"`) {
		t.Fatal(out.Code, out.Body)
	}
	first := poll(id)
	rejected := call(t.Context(), "POST", "device/requests/"+id+"/result", session.ManagementToken, `{"status":"rejected"}`)
	if rejected.Code != 200 {
		t.Fatal(rejected.Code, rejected.Body)
	}
	if out := <-first; out.Code != 200 || !strings.Contains(out.Body.String(), `"status":"rejected"`) {
		t.Fatal("did not wake after result", out.Code, out.Body)
	}
	second := poll(create("coffee"))
	if out := call(t.Context(), "DELETE", "tokens/"+meta.ID, session.ManagementToken, ""); out.Code != 204 {
		t.Fatal(out.Code, out.Body)
	}
	if out := <-second; out.Code != 404 || strings.Contains(out.Body.String(), "coffee") {
		t.Fatal("revoked Agent obtained result", out.Code, out.Body)
	}
	if h.hub.RoomCount() != 0 {
		t.Fatal("idle workspace retained")
	}
}
