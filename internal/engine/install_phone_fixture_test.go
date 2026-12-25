package engine_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/httpapi"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/store"
)

// Run only with an isolated test APK and an adb reverse to this loopback
// listener. All endpoints below use synthetic identities, never phone secrets.
// POST /fixture/restart replaces the service after a simulated process exit.
// POST /fixture/quit returns the test process to its caller.
func TestInstallPhoneFixture(t *testing.T) {
	port := os.Getenv("MOBILE_USE_UPDATE_FIXTURE_PORT")
	if port == "" {
		t.Skip("opt-in controller update fixture")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1024 || p > 65535 {
		t.Fatal("invalid fixture port")
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	f := &installFixture{root: t.TempDir(), quit: make(chan struct{}, 1)}
	if err := f.restart(); err != nil {
		t.Fatal(err)
	}
	defer func() { f.eng.Shutdown(t.Context()) }()
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	t.Logf("UPDATE_FIXTURE_READY port=%d", p)
	select {
	case <-f.quit:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			_ = srv.Close()
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Fatal(err)
		}
	case err := <-done:
		t.Fatal(err)
	}
}

type installFixture struct {
	mu          sync.RWMutex
	root        string
	quit        chan struct{}
	eng         *engine.Engine
	routes      http.Handler
	lastInstall atomic.Pointer[protocol.AppInstallAck]
}

func (f *installFixture) restart() error {
	cfg := httpapi.Config{AgentToken: strings.Repeat("b", 64), ControlToken: strings.Repeat("a", 64),
		AgentName: "update-fixture", ServiceInstanceID: engine.NewUUID(), ReleaseVersion: protocol.ReleaseVersion}
	ledger, err := store.New(filepath.Join(f.root, cfg.ServiceInstanceID))
	if err != nil {
		return err
	}
	next := engine.NewInstallFixtureEngine(cfg.ServiceInstanceID, cfg.AgentName, ledger)
	if err := next.StartRecovery(context.Background()); err != nil {
		return err
	}
	if f.eng != nil {
		f.eng.Shutdown(context.Background())
	}
	next.SetDeviceGenerationReady(1, nil)
	next.StartClock()
	f.eng = next
	f.routes = httpapi.New(cfg, next, nil).Handler()
	f.lastInstall.Store(nil)
	return nil
}

func (f *installFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/fixture/") && r.Header.Get("Authorization") != "Bearer "+strings.Repeat("b", 64) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if r.Method == http.MethodPost && r.URL.Path == "/fixture/restart" {
		f.mu.Lock()
		defer f.mu.Unlock()
		current := f.eng.InstallFixtureStatus()
		if current["session_starting"] == true || current["session_active"] == true {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if err := f.restart(); err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	switch r.URL.Path {
	case "/fixture/status":
		facts := f.eng.InstallFixtureStatus()
		facts["install_state"] = "none"
		if ack := f.lastInstall.Load(); ack != nil {
			facts["install_state"] = ack.State
			facts["install_ack_seq"] = ack.Seq
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.MarshalWrite(w, facts)
	case "/fixture/quit":
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		select {
		case f.quit <- struct{}{}:
		default:
		}
	case "/v1/control/sync":
		// Keep only the last admission reply, not the request or the control tree.
		rec := httptest.NewRecorder()
		f.routes.ServeHTTP(rec, r)
		var result struct {
			Install *protocol.AppInstallAck `json:"install"`
		}
		if rec.Code == http.StatusOK && json.Unmarshal(rec.Body.Bytes(), &result) == nil && result.Install != nil {
			f.lastInstall.Store(result.Install)
		}
		for k, v := range rec.Header() {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.Code)
		_, _ = io.Copy(w, rec.Body)
	case "/health", "/api/start", "/api/status", "/api/end", "/v1/control/stop":
		f.routes.ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}
