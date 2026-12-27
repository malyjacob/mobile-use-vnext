package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestSnapStrictRoute(t *testing.T) {
	for _, body := range []string{
		`{"reference":"P1","region":[0,0,1,1]}`, `{"reference":"O1","region":[0,null,1,1]}`,
		`{"reference":"P1","node":"n1"}`, `{"reference":"O1","strict":false}`, `{"reference":"O1","node":"n1","region":"bottom"}`,
		`{"reference":"O1","region":"top","region":"top"}`, `{"reference":"O1","region":"top"}{}`, `{"reference":"O1","Region":"top"}`,
		`{"reference":"O1","region":"top"}` + strings.Repeat(" ", 8192),
	} {
		w := doAppRequest(t, newAppTestServer(), http.MethodPost, "/api/snap", body, true)
		r := decodeAppResult(t, w)
		if w.Code != 422 || r.OperationID != "" || r.Image != nil || r.Error == nil || r.Error.Code != protocol.CodeInvalidRequest {
			t.Fatalf("invalid snap admitted: %d", w.Code)
		}
	}
}

type snapHTTPDevice struct {
	*deliveryDevice
	images int
}

func (d *snapHTTPDevice) ProbeDisplay(context.Context, device.DisplayTarget) (device.DisplayState, error) {
	return device.DisplayState{Exists: true, SFID: 7, HasGeometry: true, Width: 400, Height: 800}, nil
}
func (d *snapHTTPDevice) ExecutionIdentity(context.Context) (device.BootIdentity, error) {
	return device.BootIdentity{DeviceID: "fixture", BootID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"}, nil
}
func (d *snapHTTPDevice) Capture(_ context.Context, display device.Display) (device.Capture, error) {
	return device.Capture{Display: display, CapturedAt: time.Now(), Foreground: device.Foreground{State: device.ForegroundPresent, Package: "test"},
		Nodes: []device.RawNode{{Parent: -1, Visible: true, Children: []int{1}, Bounds: display.Bounds()}, {Index: 1, Parent: 0, Visible: true, Package: "test", ClassName: "android.widget.Button", HasClickable: true, Clickable: true, TextSet: true, Text: "fixture", Bounds: device.Rect{Left: 20, Top: 30, Right: 110, Bottom: 60}}}}, nil
}
func (d *snapHTTPDevice) CaptureImage(context.Context, uint64) (device.ImageSource, error) {
	d.images++
	// The second accepted source read holds its position past the FIFO timer.
	if d.images == 2 {
		<-d.first
	}
	return device.ImageSource{Data: []byte{1}, CapturedAt: time.Now()}, nil
}
func (d *snapHTTPDevice) StopU2(context.Context) error { return nil }

type snapHTTPProjector struct {
	engine.Projector
	b *observation.Builder
}

func (p snapHTTPProjector) Reset() { p.b.Reset() }
func (p snapHTTPProjector) Candidate(ctx context.Context, c *device.Capture, history []*engine.Projection) (*engine.Projection, func(), error) {
	var snapshots []*observation.Snapshot
	for _, prev := range history {
		snapshots = append(snapshots, &observation.Snapshot{Tree: prev.Tree, Capture: prev.Capture, Source: prev.Source, ContextSource: prev.ContextSource})
	}
	s, commit, err := p.b.CandidateWithHistory(ctx, c, snapshots)
	if err != nil {
		return nil, nil, err
	}
	return &engine.Projection{Tree: s.Tree, Capture: s.Capture, Source: s.Source, ContextSource: s.ContextSource}, commit, nil
}
func (p snapHTTPProjector) Preview(c *device.Capture) (*engine.Projection, error) {
	s, _, err := p.Candidate(context.Background(), c, nil)
	return s, err
}

type snapHTTPEncoder struct{ engine.ImageEncoder }

func (snapHTTPEncoder) EncodeCrop(_ device.ImageSource, _ device.Display, b protocol.Bounds, _, _, _ int) (*protocol.ImageMeta, []byte, error) {
	return &protocol.ImageMeta{Width: b.Width(), Height: b.Height(), MediaType: "image/jpeg"}, []byte("fixture"), nil
}

func newSnapHTTPServer(t *testing.T) (*Server, *snapHTTPDevice) {
	t.Helper()
	d := &snapHTTPDevice{deliveryDevice: &deliveryDevice{first: make(chan struct{})}}
	return newPrimaryHTTPServer(t, d, nil), d
}

func newPrimaryHTTPServer(t *testing.T, d engine.Device, differ engine.Differ) *Server {
	t.Helper()
	s := newAppTestServer()
	cfg := engine.DefaultConfig(s.cfg.ServiceInstanceID, s.cfg.AgentName)
	cfg.SnapTimeout = 60 * time.Second
	s.engine = engine.New(cfg, nil, d, deliveryStore{}, snapHTTPProjector{b: observation.NewBuilder()}, differ, engine.WithImageEncoder(snapHTTPEncoder{}))
	s.engine.SetDeviceGenerationReady(1, nil)
	const gen = "22222222-2222-4222-8222-222222222222"
	if _, err := s.engine.SyncApp(t.Context(), &protocol.AppSyncRequest{ContractVersion: protocol.ContractVersion, AppInstanceID: deliveryAppID, SelectedMode: "primary", ModeGeneration: gen, ModeReady: true, StopReady: true, NotificationsEnabled: true, BackgroundRunning: true, PowerInteractive: new(true), KeyguardLocked: new(false), PrimaryDisplay: &protocol.AppDisplay{Width: 400, Height: 800, Density: 300, Generation: gen}}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSnapHTTPQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, d := newSnapHTTPServer(t)
		defer s.engine.Shutdown(t.Context())
		start, e := s.engine.Start(t.Context(), s.cfg.AgentName, "Pstart")
		if e != nil || start.Observation == nil || start.Observation.Tree == nil {
			t.Fatal(e, start.Error, start.Observation)
		}
		ref := start.Observation.ID
		body := fmt.Sprintf(`{"reference":%q,"node":%q,"strict":true}`, ref, start.Observation.Tree.Full.Root.Children[0].Ref)
		w := doAppRequest(t, s, http.MethodPost, "/api/snap", body, true)
		out := decodeAppResult(t, w)
		if w.Code != 200 || out.Image == nil || out.Image.Crop == nil || out.Image.Crop.Left != 20 || d.images != 1 {
			t.Fatal(w.Code, out.Error)
		}
		a, _ := s.delivery.acquire(deliveryReserveTree)
		b, _ := s.delivery.acquire(deliveryReserveTree)
		refused := doAppRequest(t, s, http.MethodPost, "/api/snap", body, true)
		if refused.Code != 503 || decodeAppResult(t, refused).Error.Code != protocol.CodeDeliveryUnavailable {
			t.Fatal("reservation")
		}
		a()
		b()
		hold := make(chan struct{})
		go func() { defer close(hold); doAppRequest(t, s, http.MethodPost, "/api/snap", body, true) }()
		synctest.Wait()
		var writers [7]*httptest.ResponseRecorder
		for i := range writers {
			writers[i] = httptest.NewRecorder()
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/snap", strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+appTestToken)
			req.Header.Set(ContractHeader, protocol.ContractVersion)
			req.Header.Set(OperationHeader, fmt.Sprintf("Pqueue%d", i))
			go s.Handler().ServeHTTP(writers[i], req)
			synctest.Wait()
		}
		requireDelivery(t, s, 1, deliveryReserveImage)
		assertBusy := func(w *httptest.ResponseRecorder, reason string) {
			r := decodeAppResult(t, w)
			if w.Code != 409 || r.Error == nil || r.Error.Code != protocol.CodeDeviceBusy || r.Error.Details["reason"] != reason || r.Image != nil {
				t.Fatal(w.Code, r.Error, reason)
			}
		}
		assertBusy(writers[6], "queue_full")
		time.Sleep(45 * time.Second)
		synctest.Wait()
		close(d.first)
		<-hold
		for _, w := range writers[:6] {
			assertBusy(w, "queue_timeout")
		}
		if d.images != 2 {
			t.Fatal("queued reads reached device")
		}
		requireDelivery(t, s, 0, 0)
	})
}
