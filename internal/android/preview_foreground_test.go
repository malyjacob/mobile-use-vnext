package android

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

func TestPreviewForegroundSharedFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/preview-activities.txt")
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int]string{35: "present", 43: "present", 51: "none", 61: "none", 77: "unknown"} {
		if got := parseActivityForeground(string(data), id).State; got != want {
			t.Errorf("display %d got %s, want %s", id, got, want)
		}
	}
}

func TestPreviewCaptureEvidence(t *testing.T) {
	for _, empty := range []bool{true, false} {
		t.Run(fmt.Sprint(empty), func(t *testing.T) {
			d, ctx := newStubDeviceWithContext(t, "capture")
			xml := "<hierarchy>"
			if !empty {
				xml += "<node class=\"android.view.View\" package=\"com.example.test\" display-id=\"35\" visible-to-user=\"true\" bounds=\"[0,0][80,80]\" />"
			}
			var hierarchy atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/hierarchy" || r.URL.Query().Get("display") != "35" {
					t.Error("unexpected extra preview call during capture")
				}
				hierarchy.Add(1)
				_, _ = io.WriteString(w, xml+"</hierarchy>")
			}))
			defer server.Close()
			d.shizuku.setEndpoint(server.URL, "fixture")
			var now int64 = 5000
			d.previewClock = func() int64 { now++; return now }
			got, err := d.Capture(ctx, device.Display{ID: 35, Width: 80, Height: 80})
			if err != nil {
				t.Fatal(err)
			}
			if hierarchy.Load() != 1 || d.exec.(*transcriptExecutor).callCount() != 1 {
				t.Error("changed normal capture read count")
			}
			if got.PreviewSyntheticRoot != empty || got.PreviewStartMS != 5001 || got.PreviewEndMS != 5002 || got.CapturedAt.IsZero() {
				t.Fatalf("synthetic=%v interval=[%d,%d]", got.PreviewSyntheticRoot, got.PreviewStartMS, got.PreviewEndMS)
			}
		})
	}
}

func previewTestDevice(t *testing.T, handler http.HandlerFunc) (*Device, context.Context) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	d := &Device{shizuku: &shizukuSession{generation: 7, base: server.URL, bearer: "fixture"}, previewClock: func() int64 { return 5000 }}
	return d, device.WithTransportGeneration(t.Context(), 7)
}

func TestPreviewForegroundPrivateGET(t *testing.T) {
	for _, tc := range []struct {
		status     int
		body, want string
	}{
		{200, "present", "present"}, {200, "none", "none"}, {200, "unknown", "unknown"},
		{200, "none\n", "unknown"}, {200, "Present", "unknown"}, {200, "present!", "unknown"},
		{200, "none\x00", "unknown"}, {200, "", "unknown"}, {503, "none", "unknown"}, {302, "present", "unknown"},
	} {
		t.Run(fmt.Sprintf("%d/%q", tc.status, tc.body), func(t *testing.T) {
			var count atomic.Int32
			d, ctx := previewTestDevice(t, func(w http.ResponseWriter, r *http.Request) {
				count.Add(1)
				q := r.URL.Query()
				until, err := strconv.Atoi(q.Get("until_ms"))
				if r.Method != "GET" || !r.Close || r.URL.Path != "/preview-foreground" || len(q) != 2 || q.Get("display") != "35" || err != nil || until <= 5000 || until > 5150 ||
					r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("Accept-Encoding") != "" || r.ContentLength != 0 {
					t.Error("invalid private request")
				}
				w.Header().Set("Location", "/redirect")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			state, err := d.PreviewForeground(ctx, 35)
			if state != tc.want || count.Load() != 1 || (tc.want != "unknown" && err != nil) {
				t.Fatalf("state=%s calls=%d err=%v", state, count.Load(), err)
			}
		})
	}
}

func TestPreviewForegroundUnbound(t *testing.T) {
	var count atomic.Int32
	d, ctx := previewTestDevice(t, func(w http.ResponseWriter, r *http.Request) { count.Add(1) })
	check := func(c context.Context, id int) {
		t.Helper()
		if s, _ := d.PreviewForeground(c, id); s != "unknown" || count.Load() != 0 {
			t.Fatalf("state=%q calls=%d", s, count.Load())
		}
	}
	check(t.Context(), 35)
	check(device.WithTransportGeneration(ctx, 8), 35)
	check(ctx, 0)
	check(ctx, -1)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	check(cancelled, 35)
	d.shizuku.bearer = ""
	check(ctx, 35)
	d.shizuku.bearer = "fixture"
	d.shizuku.base += "/elsewhere"
	check(ctx, 35)
	d.shizuku.base = strings.TrimSuffix(d.shizuku.base, "/elsewhere")
	d.previewClock = func() int64 { return 0 }
	check(ctx, 35)
}

func TestPreviewForegroundIncomplete(t *testing.T) {
	for _, mode := range []string{"truncated", "chunked excess", "disconnect", "late", "replaced"} {
		t.Run(mode, func(t *testing.T) {
			var count atomic.Int32
			var bound atomic.Pointer[shizukuSession]
			d, ctx := previewTestDevice(t, func(w http.ResponseWriter, r *http.Request) {
				count.Add(1)
				switch mode {
				case "truncated":
					w.Header().Set("Content-Length", "7")
				case "chunked excess":
					w.(http.Flusher).Flush()
					_, _ = io.WriteString(w, "none")
				case "disconnect":
					panic(http.ErrAbortHandler)
				case "replaced":
					bound.Load().setEndpoint("", "")
				}
				_, _ = io.WriteString(w, "none")
			})
			bound.Store(d.shizuku)
			reads := 0
			d.previewClock = func() int64 {
				reads++
				if mode == "late" && reads > 1 {
					return 5150
				}
				return 5000
			}
			if s, _ := d.PreviewForeground(ctx, 35); s != "unknown" || count.Load() != 1 {
				t.Fatalf("state=%s, calls=%d", s, count.Load())
			}
		})
	}
}

func TestPreviewForegroundExclusionAndRebind(t *testing.T) {
	entered, release := make(chan struct{}, 1), make(chan struct{})
	var calls atomic.Int32
	d, ctx := previewTestDevice(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			entered <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		_, _ = io.WriteString(w, "none")
	})
	input := &transcriptExecutor{verified: true}
	d.exec, d.timeout = input, time.Second
	done := make(chan string, 1)
	go func() { s, _ := d.PreviewForeground(ctx, 35); done <- s }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("probe did not start")
	}
	if s, _ := d.PreviewForeground(ctx, 35); s != "unknown" || calls.Load() != 1 {
		t.Error("contending probe was admitted")
	}
	if receipt, err := d.Tap(ctx, 35, 10, 20); receipt != device.DispatchTerminated || err != nil || input.callCount() != 1 {
		t.Error("probe interfered with ordinary input or ran a command")
	}
	select {
	case <-done:
		t.Fatal("preview completed before ordinary tap")
	default:
	}
	d.shizukuMu.Lock()
	d.shizuku = &shizukuSession{generation: 8}
	d.shizukuMu.Unlock()
	close(release)
	if got := <-done; got != "unknown" {
		t.Fatalf("late result %q", got)
	}
}

func TestPreviewForegroundDeadlineAndCancellation(t *testing.T) {
	disconnected := make(chan struct{}, 1)
	d, ctx := previewTestDevice(t, func(w http.ResponseWriter, r *http.Request) {
		until, _ := strconv.Atoi(r.URL.Query().Get("until_ms"))
		if until <= 5000 || until > 5100 {
			t.Error("caller deadline not propagated")
		}
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		disconnected <- struct{}{}
	})
	ctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if s, _ := d.PreviewForeground(ctx, 35); s != "unknown" {
		t.Fatalf("expired probe returned %q", s)
	}
	select {
	case <-disconnected:
	case <-time.After(time.Second):
		t.Fatal("peer did not see cancellation")
	}
}
