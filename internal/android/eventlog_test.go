package android

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

func findEvent(events []map[string]any, name string) (map[string]any, bool) {
	for _, ev := range events {
		if ev["event"] == name {
			return ev, true
		}
	}
	return nil, false
}

func assertTrace(t *testing.T, ev map[string]any, tc eventlog.TraceContext) {
	t.Helper()
	if got := ev["request_id"]; got != tc.RequestID {
		t.Errorf("event %v request_id = %v, want %q", ev["event"], got, tc.RequestID)
	}
	if got := ev["operation_id"]; got != tc.OperationID {
		t.Errorf("event %v operation_id = %v, want %q", ev["event"], got, tc.OperationID)
	}
	if got := ev["origin"]; got != tc.Origin {
		t.Errorf("event %v origin = %v, want %q", ev["event"], got, tc.Origin)
	}
}

func makeRawFrame(w, h int) []byte {
	buf := make([]byte, 12+w*h*4)
	binary.LittleEndian.PutUint32(buf[0:4], uint32(w))
	binary.LittleEndian.PutUint32(buf[4:8], uint32(h))
	binary.LittleEndian.PutUint32(buf[8:12], 1) // RGBA_8888
	return buf
}

func makePNGHeader(w, h int) []byte {
	buf := make([]byte, 24)
	copy(buf[0:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	binary.BigEndian.PutUint32(buf[8:12], 13)
	copy(buf[12:16], "IHDR")
	binary.BigEndian.PutUint32(buf[16:20], uint32(w))
	binary.BigEndian.PutUint32(buf[20:24], uint32(h))
	return buf
}

func TestAndroidCaptureDoneTraceAndSourceBytes(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		wantSource := "hierarchy"
		if fallback {
			wantSource = "legacy_rpc"
		}
		t.Run(wantSource, func(t *testing.T) {
			logger, file := newCaptureLog(t)
			d, ctx := newStubDeviceWithContext(t, "capture")
			d.log = logger
			tc := eventlog.TraceContext{
				RequestID:   "R0123456789ab",
				OperationID: "P10_2",
				Origin:      "P10_1",
			}
			ctx = eventlog.WithContext(ctx, tc)

			xml := []byte(captureXML)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if fallback && r.URL.Path == "/hierarchy" {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				if fallback {
					_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":`+quoteJSON(string(xml))+`}`)
					return
				}
				_, _ = w.Write(xml)
			}))
			defer server.Close()
			d.testBase = server.URL

			if _, err := d.Capture(ctx, device.Display{ID: 0, Width: 1080, Height: 2400}); err != nil {
				t.Fatalf("Capture failed: %v", err)
			}
			events := readCaptureEvents(t, logger, file)
			if logger.RejectedKeys() != 0 {
				t.Fatalf("RejectedKeys() = %d, want 0", logger.RejectedKeys())
			}
			ev, ok := findEvent(events, "android.capture.done")
			if !ok {
				t.Fatalf("missing android.capture.done in %+v", events)
			}
			assertTrace(t, ev, tc)
			if ev["source"] != wantSource {
				t.Errorf("source = %v, want %q", ev["source"], wantSource)
			}
			if int(ev["bytes"].(float64)) != len(xml) {
				t.Errorf("bytes = %v, want %d", ev["bytes"], len(xml))
			}
		})
	}
}

func TestAndroidProbeDisplayEvent(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		logger, file := newCaptureLog(t)
		d, ctx := newStubDeviceWithContext(t, "probe_primary")
		d.log = logger
		tc := eventlog.TraceContext{RequestID: "R111111111111", OperationID: "P1_2", Origin: "P1_1"}
		ctx = eventlog.WithContext(ctx, tc)

		state, err := d.ProbeDisplay(ctx, device.DisplayTarget{ID: 0})
		if err != nil {
			t.Fatalf("ProbeDisplay failed: %v", err)
		}
		events := readCaptureEvents(t, logger, file)
		if logger.RejectedKeys() != 0 {
			t.Fatalf("RejectedKeys() = %d, want 0", logger.RejectedKeys())
		}
		ev, ok := findEvent(events, "android.probe_display")
		if !ok {
			t.Fatalf("missing android.probe_display in %+v", events)
		}
		assertTrace(t, ev, tc)
		if ev["level"] != "DEBUG" {
			t.Errorf("level = %v, want DEBUG", ev["level"])
		}
		wantState := "absent"
		if state.Exists {
			wantState = "present"
		}
		if ev["state"] != wantState {
			t.Errorf("state = %v, want %q", ev["state"], wantState)
		}
		if _, ok := ev["ms"]; !ok {
			t.Errorf("missing ms field")
		}
	})

	t.Run("error", func(t *testing.T) {
		logger, file := newCaptureLog(t)
		d, ctx := newStubDeviceWithContext(t, "probe_primary")
		d.log = logger
		tc := eventlog.TraceContext{RequestID: "R222222222222", OperationID: "P2_2", Origin: "P2_1"}
		ctx = eventlog.WithContext(ctx, tc)

		if _, err := d.ProbeDisplay(ctx, device.DisplayTarget{ID: -1}); err == nil {
			t.Fatal("expected error for invalid display target")
		}
		events := readCaptureEvents(t, logger, file)
		if logger.RejectedKeys() != 0 {
			t.Fatalf("RejectedKeys() = %d, want 0", logger.RejectedKeys())
		}
		ev, ok := findEvent(events, "android.probe_display")
		if !ok {
			t.Fatalf("missing android.probe_display in %+v", events)
		}
		assertTrace(t, ev, tc)
		if ev["level"] != "WARN" {
			t.Errorf("level = %v, want WARN", ev["level"])
		}
		if ev["code"] != CodeInvalidArgs {
			t.Errorf("code = %v, want %q", ev["code"], CodeInvalidArgs)
		}
	})
}

func TestAndroidScreenshotEvent(t *testing.T) {
	t.Run("success_raw_and_png", func(t *testing.T) {
		cases := []struct {
			name string
			data []byte
			w, h int
		}{
			{"raw", makeRawFrame(4, 3), 4, 3},
			{"png", makePNGHeader(1080, 2400), 1080, 2400},
		}
		for _, tcCase := range cases {
			t.Run(tcCase.name, func(t *testing.T) {
				logger, file := newCaptureLog(t)
				d, err := NewShizuku(Config{Timeout: 2 * time.Second}, logger)
				if err != nil {
					t.Fatal(err)
				}
				_, ctx := bindTestGeneration(t, d, 1, func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
					return shizuku.Reply{Status: shizukuStatusOK, Stdout: tcCase.data}, true, nil
				})
				tc := eventlog.TraceContext{RequestID: "R333333333333", OperationID: "P3_2", Origin: "P3_1"}
				ctx = eventlog.WithContext(ctx, tc)

				if _, err := d.CaptureImage(ctx, 123); err != nil {
					t.Fatalf("CaptureImage failed: %v", err)
				}
				events := readCaptureEvents(t, logger, file)
				if logger.RejectedKeys() != 0 {
					t.Fatalf("RejectedKeys() = %d, want 0", logger.RejectedKeys())
				}
				ev, ok := findEvent(events, "android.screenshot")
				if !ok {
					t.Fatalf("missing android.screenshot in %+v", events)
				}
				assertTrace(t, ev, tc)
				if ev["level"] != "DEBUG" {
					t.Errorf("level = %v, want DEBUG", ev["level"])
				}
				if int(ev["bytes"].(float64)) != len(tcCase.data) {
					t.Errorf("bytes = %v, want %d", ev["bytes"], len(tcCase.data))
				}
				if int(ev["width"].(float64)) != tcCase.w || int(ev["height"].(float64)) != tcCase.h {
					t.Errorf("dims = %vx%v, want %dx%d", ev["width"], ev["height"], tcCase.w, tcCase.h)
				}
				if _, bad := findEvent(events, "android.shizuku.call_failed"); bad {
					t.Errorf("android.shizuku.call_failed must not be logged on success")
				}
			})
		}
	})

	t.Run("error", func(t *testing.T) {
		logger, file := newCaptureLog(t)
		d, err := NewShizuku(Config{Timeout: 2 * time.Second}, logger)
		if err != nil {
			t.Fatal(err)
		}
		_, ctx := bindTestGeneration(t, d, 1, func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
			return shizuku.Reply{Status: shizukuStatusRejected}, true, nil
		})
		tc := eventlog.TraceContext{RequestID: "R444444444444", OperationID: "P4_2", Origin: "P4_1"}
		ctx = eventlog.WithContext(ctx, tc)

		if _, err := d.CaptureImage(ctx, 123); err == nil {
			t.Fatal("expected CaptureImage error on rejected reply")
		}
		events := readCaptureEvents(t, logger, file)
		if logger.RejectedKeys() != 0 {
			t.Fatalf("RejectedKeys() = %d, want 0", logger.RejectedKeys())
		}
		ev, ok := findEvent(events, "android.screenshot")
		if !ok {
			t.Fatalf("missing android.screenshot in %+v", events)
		}
		assertTrace(t, ev, tc)
		if ev["level"] != "WARN" {
			t.Errorf("level = %v, want WARN", ev["level"])
		}
		if ev["code"] == "" || ev["code"] == nil {
			t.Errorf("expected non-empty code")
		}
		cf, ok := findEvent(events, "android.shizuku.call_failed")
		if !ok {
			t.Fatalf("missing android.shizuku.call_failed on rejected reply")
		}
		assertTrace(t, cf, tc)
		if cf["level"] != "WARN" || cf["code"] != string(shizukuStatusRejected) {
			t.Errorf("unexpected call_failed event: %+v", cf)
		}
	})
}

func TestAndroidLaunchAppEvent(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		logger, file := newCaptureLog(t)
		d, ctx := newStubDeviceWithContext(t, "launch_ok")
		d.log = logger
		tc := eventlog.TraceContext{RequestID: "R555555555555", OperationID: "P5_2", Origin: "P5_1"}
		ctx = eventlog.WithContext(ctx, tc)

		if _, err := d.LaunchApp(ctx, 0, "com.example.app/.MainActivity"); err != nil {
			t.Fatalf("LaunchApp failed: %v", err)
		}
		events := readCaptureEvents(t, logger, file)
		if logger.RejectedKeys() != 0 {
			t.Fatalf("RejectedKeys() = %d, want 0", logger.RejectedKeys())
		}
		ev, ok := findEvent(events, "android.launch_app")
		if !ok {
			t.Fatalf("missing android.launch_app in %+v", events)
		}
		assertTrace(t, ev, tc)
		if ev["level"] != "INFO" {
			t.Errorf("level = %v, want INFO", ev["level"])
		}
		if ev["state"] == "" || ev["state"] == nil {
			t.Errorf("expected state field")
		}
	})

	t.Run("error", func(t *testing.T) {
		logger, file := newCaptureLog(t)
		d, ctx := newStubDeviceWithContext(t, "launch_ok")
		d.log = logger
		tc := eventlog.TraceContext{RequestID: "R666666666666", OperationID: "P6_2", Origin: "P6_1"}
		ctx = eventlog.WithContext(ctx, tc)

		if _, err := d.LaunchApp(ctx, 0, "bad component"); err == nil {
			t.Fatal("expected invalid component error")
		}
		events := readCaptureEvents(t, logger, file)
		if logger.RejectedKeys() != 0 {
			t.Fatalf("RejectedKeys() = %d, want 0", logger.RejectedKeys())
		}
		ev, ok := findEvent(events, "android.launch_app")
		if !ok {
			t.Fatalf("missing android.launch_app in %+v", events)
		}
		assertTrace(t, ev, tc)
		if ev["level"] != "WARN" || ev["code"] != CodeInvalidArgs {
			t.Errorf("unexpected launch_app error event: %+v", ev)
		}
	})
}

func TestAndroidShizukuCallFailedEvent(t *testing.T) {
	t.Run("transport_error", func(t *testing.T) {
		logger, file := newCaptureLog(t)
		d, err := NewShizuku(Config{Timeout: 2 * time.Second}, logger)
		if err != nil {
			t.Fatal(err)
		}
		_, ctx := bindTestGeneration(t, d, 1, func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
			return shizuku.Reply{}, true, errors.New("boom")
		})
		tc := eventlog.TraceContext{RequestID: "R777777777777", OperationID: "P7_2", Origin: "P7_1"}
		ctx = eventlog.WithContext(ctx, tc)

		session, err := d.shizukuSessionFor(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := d.callShizuku(ctx, session, shizuku.Request{Kind: shizukuKindCommand, Command: "echo secret"}, bytes.NewReader(nil)); err == nil {
			t.Fatal("expected error from bridge")
		}
		events := readCaptureEvents(t, logger, file)
		if logger.RejectedKeys() != 0 {
			t.Fatalf("RejectedKeys() = %d, want 0", logger.RejectedKeys())
		}
		ev, ok := findEvent(events, "android.shizuku.call_failed")
		if !ok {
			t.Fatalf("missing android.shizuku.call_failed in %+v", events)
		}
		assertTrace(t, ev, tc)
		if ev["level"] != "WARN" {
			t.Errorf("level = %v, want WARN", ev["level"])
		}
		if ev["kind"] != string(shizukuKindCommand) {
			t.Errorf("kind = %v, want %q", ev["kind"], shizukuKindCommand)
		}
		if ev["generation"] != "1" {
			t.Errorf("generation = %v, want \"1\"", ev["generation"])
		}
		if ev["code"] != CodeTransport {
			t.Errorf("code = %v, want %q", ev["code"], CodeTransport)
		}
		raw, _ := io.ReadAll(bytes.NewReader(nil))
		_ = raw
	})

	t.Run("ok_does_not_log", func(t *testing.T) {
		logger, file := newCaptureLog(t)
		d, err := NewShizuku(Config{Timeout: 2 * time.Second}, logger)
		if err != nil {
			t.Fatal(err)
		}
		_, ctx := bindTestGeneration(t, d, 1, func(context.Context, shizuku.Request, io.Reader) (shizuku.Reply, bool, error) {
			return shizuku.Reply{Status: shizukuStatusOK}, true, nil
		})
		session, err := d.shizukuSessionFor(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := d.callShizuku(ctx, session, shizuku.Request{Kind: shizukuKindCommand}, nil); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		events := readCaptureEvents(t, logger, file)
		if _, bad := findEvent(events, "android.shizuku.call_failed"); bad {
			t.Fatalf("android.shizuku.call_failed must not be logged on StatusOK")
		}
	})
}
