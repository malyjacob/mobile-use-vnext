package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/store"
)

const installHeartbeat = `{"contract_version":"` + protocol.ContractVersion + `","app_instance_id":"` + deliveryAppID +
	`","selected_mode":"primary","mode_generation":"gen","mode_ready":true,"stop_ready":true,` +
	`"notifications_enabled":true,"background_running":true,"primary_display":{"display_id":0,` +
	`"width":400,"height":800,"density_dpi":300,"generation":"gen"}`

func TestControlInstallAdmission(t *testing.T) {
	s := newAppTestServer()
	s.engine = newControlSyncTestEngine(t)
	defer s.engine.Shutdown(t.Context())
	body := installHeartbeat + `,"install":{"service_instance_id":"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa","seq":1,"action":"prepare"}}`
	for _, tc := range []struct {
		token, body string
		status      int
	}{
		{s.cfg.AgentToken, body, 401},
		{s.cfg.ControlToken, installHeartbeat + `,"install":null}`, 422},
		{s.cfg.ControlToken, strings.Replace(body, `"seq":1`, `"seq":1,"seq":2`, 1), 422},
		{s.cfg.ControlToken, strings.Replace(body, `"seq":1`, `"Seq":1`, 1), 422},
		{s.cfg.ControlToken, strings.Replace(body, `"contract_version":"`+protocol.ContractVersion+`"`, `"contract_version":"old"`, 1), 409},
		{s.cfg.ControlToken, body, 200},
	} {
		req := httptest.NewRequest(http.MethodPost, "/v1/control/sync", strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != tc.status || (w.Code == 200 && !strings.Contains(w.Body.String(), `"install":{"seq":1,"state":"refused"}`)) {
			t.Fatalf("control sync = %d, want %d with expected acknowledgement", w.Code, tc.status)
		}
	}
}

// installRaceDevice pauses Start immediately after it installs the starting
// session, before the first device read. No sleeps determine the winner.
type installRaceDevice struct {
	*snapHTTPDevice
	starting chan struct{}
	resume   chan struct{}
	once     sync.Once
}

func (d *installRaceDevice) ExecutionIdentity(ctx context.Context) (device.BootIdentity, error) {
	d.once.Do(func() {
		close(d.starting)
		select {
		case <-d.resume:
		case <-ctx.Done():
		}
	})
	return d.snapHTTPDevice.ExecutionIdentity(ctx)
}

type installHTTPReply struct {
	status int
	body   string
	err    error
}

// TestControlInstallStartRace exercises both authenticated routes over a real
// loopback listener, with an isolated ledger and only the phone replaced.
func TestControlInstallStartRace(t *testing.T) {
	for _, winner := range []string{"install", "start"} {
		t.Run(winner, func(t *testing.T) {
			cfg := newAppTestServer().cfg
			cfg.ServiceInstanceID = engine.NewUUID()
			entered, resume := make(chan struct{}), make(chan struct{})
			dev := &installRaceDevice{snapHTTPDevice: &snapHTTPDevice{deliveryDevice: &deliveryDevice{}}, starting: make(chan struct{}), resume: resume}
			ledger, err := store.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			eng := engine.New(engine.DefaultConfig(cfg.ServiceInstanceID, cfg.AgentName), nil, dev, ledger, snapHTTPProjector{b: observation.NewBuilder()}, nil)
			defer eng.Shutdown(t.Context())
			if err := eng.StartRecovery(t.Context()); err != nil {
				t.Fatal(err)
			}
			eng.SetDeviceGenerationReady(1, nil)
			routes := New(cfg, eng, nil).Handler()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Test-Pause-Reply") == "" {
					routes.ServeHTTP(w, r)
					return
				}
				// Hold the first prepare response after the engine decision.
				rec := httptest.NewRecorder()
				routes.ServeHTTP(rec, r)
				close(entered)
				select {
				case <-resume:
					w.WriteHeader(rec.Code)
					_, _ = w.Write(rec.Body.Bytes())
				case <-r.Context().Done():
				}
			}))
			defer server.Close()
			proceed := sync.OnceFunc(func() { close(resume) })
			defer proceed()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			post := func(path, body string, pause bool) <-chan installHTTPReply {
				ch := make(chan installHTTPReply, 1)
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+path, strings.NewReader(body))
				if err != nil {
					t.Fatal(err)
				}
				token := cfg.AgentToken
				if path == "/v1/control/sync" {
					token = cfg.ControlToken
				}
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set(ContractHeader, protocol.ContractVersion)
				if pause {
					req.Header.Set("X-Test-Pause-Reply", "yes")
				}
				go func() {
					res, err := server.Client().Do(req)
					if err != nil {
						ch <- installHTTPReply{err: err}
						return
					}
					defer res.Body.Close()
					raw, err := io.ReadAll(res.Body)
					ch <- installHTTPReply{status: res.StatusCode, body: string(raw), err: err}
				}()
				return ch
			}
			check := func(ch <-chan installHTTPReply, status int, want string) {
				t.Helper()
				r := <-ch
				if r.err != nil || r.status != status || !strings.Contains(r.body, want) {
					t.Fatalf("want %d with %s, got %d (transport error %v)", status, want, r.status, r.err)
				}
			}
			wait := func(signal <-chan struct{}) {
				t.Helper()
				select {
				case <-signal:
				case <-ctx.Done():
					t.Fatal("race did not reach barrier")
				}
			}
			const syncPath = "/v1/control/sync"
			check(post(syncPath, installHeartbeat+"}", false), 200, `"service_instance_id":"`+cfg.ServiceInstanceID+`"`)
			prepare := installHeartbeat + `,"install":{"service_instance_id":"` + cfg.ServiceInstanceID + `","seq":1,"action":"prepare"}}`
			if winner == "install" {
				beat := post(syncPath, prepare, true)
				wait(entered)
				check(post("/api/status", "{}", false), 200, `"can_start":false`)
				check(post("/api/start", "{}", false), 409, `"code":"device_busy"`)
				select {
				case <-dev.starting:
					t.Fatal("started during held reservation")
				default:
				}
				proceed()
				check(beat, 200, `"install":{"seq":1,"state":"held"}`)
				check(post(syncPath, strings.Replace(prepare, "prepare", "release", 1), false), 200, `"state":"released"`)
				check(post("/api/status", "{}", false), 200, `"can_start":true`)
				check(post("/api/start", "{}", false), 200, `"state":"active"`)
			} else {
				start := post("/api/start", "{}", false)
				wait(dev.starting)
				check(post(syncPath, prepare, false), 200, `"install":{"seq":1,"state":"refused"}`)
				proceed()
				check(start, 200, `"state":"active"`)
				// A fresh attempt while the Agent is idle must leave that session live.
				check(post(syncPath, strings.Replace(prepare, `"seq":1`, `"seq":2`, 1), false), 200, `"state":"refused"`)
				// A delayed prepare from another App cannot take over this session.
				check(post(syncPath, strings.Replace(prepare, deliveryAppID, engine.NewUUID(), 1), false), 200, `"state":"refused"`)
				check(post("/api/status", "{}", false), 200, `"state":"active"`)
			}
		})
	}
}
