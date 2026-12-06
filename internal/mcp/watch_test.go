package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func watchSuccessBody(operationID string) string {
	return fmt.Sprintf(`{"operation_id":%q,`+
		`"watch":{"fps":2,"requested_frames":6,"captured_frames":6,"dropped_frames":0,`+
		`"cols":3,"rows":2,"elapsed_ms":2720,"frame_offsets_ms":[0,500,1000,1500,2000,2500]},`+
		`"image":{"captured_at":"2026-11-18T00:00:00Z","width":2048,"height":2048,`+
		`"media_type":"image/jpeg","read_only":true,`+
		`"screen":{"width":1080,"height":2400,"rotation":0},"base64":%q}}`,
		operationID, snapTestImageBase64)
}

func watchFrozenSummaryBody(operationID string) string {
	return fmt.Sprintf(`{"operation_id":%q,"operation_state":"finished","phase":"finished",`+
		`"watch":{"fps":1,"requested_frames":6,"captured_frames":5,"dropped_frames":1,`+
		`"cols":3,"rows":2,"elapsed_ms":5000,"frame_offsets_ms":[0,1000,2000,3000,4000]}}`,
		operationID)
}

func TestWatchProjectsOneContactSheetInEveryMode(t *testing.T) {
	for _, mode := range []ResultMode{ResultModeBoth, ResultModeText, ResultModeStructured} {
		t.Run(mode.String(), func(t *testing.T) {
			fake := newTestDeviceService(t)
			fake.setHandler("watch", func(writer http.ResponseWriter, request *http.Request, body string) {
				writeTestJSON(writer, http.StatusOK, watchSuccessBody(testOperationHeader(request)))
			})
			adapter := &adapter{
				client:            newTestDeviceClient(t, fake),
				logger:            slog.New(slog.DiscardHandler),
				defaultResultMode: mode,
			}
			execution := adapter.run(context.Background(), testDefinitionByName(t, "watch"),
				[]byte(`{"reference":"O1"}`))
			if execution.isError("watch") {
				t.Fatalf("watch projected an error: %+v", execution.result)
			}
			requests := fake.requestsFor("watch")
			if len(requests) != 1 {
				t.Fatalf("watch requests = %d, want 1", len(requests))
			}
			if requests[0].Body != `{"reference":"O1"}` {
				t.Fatalf("watch body = %q", requests[0].Body)
			}
			if requests[0].OperationID == "" || !strings.HasPrefix(requests[0].OperationID, "P") {
				t.Fatal("watch did not send a pre-allocated P")
			}
			if fake.requestCount("end") != 0 {
				t.Fatal("a successful watch issued an end")
			}
			if execution.result.Watch == nil || execution.result.Image == nil {
				t.Fatalf("watch result = %+v", execution.result)
			}
			if execution.image == nil || !bytes.Equal(execution.image.Data, snapTestImageBytes(t)) ||
				execution.image.MediaType != "image/jpeg" {
				t.Fatalf("adapter image = %+v", execution.image)
			}
			out := projectExecution(execution, "watch", mode)
			if out.IsError {
				t.Fatal("watch success was projected as an error")
			}
			images := testImageContents(out)
			if len(images) != 1 {
				t.Fatalf("ImageContent count = %d, want 1", len(images))
			}
			if images[0].MIMEType != "image/jpeg" ||
				!bytes.Equal(images[0].Data, snapTestImageBytes(t)) {
				t.Fatal("ImageContent does not carry the decoded JPEG")
			}
			if mode != ResultModeStructured {
				text := testTextContent(t, out)
				requireTestContains(t, text, "result v4 ok")
				requireTestContains(t, text,
					"watch fps=2 frames=6/6 dropped=0 grid=3x2 elapsed=2720ms offsets=0,500,1000,1500,2000,2500ms")
				requireTestContains(t, text, "image 2048x2048 read_only screen=1080x2400 at=00:00:00")
				requireTestNotContains(t, text, snapTestImageBase64)
			}
			if mode != ResultModeText {
				structured := testStructuredObject(t, out)
				watch, ok := structured["watch"].(map[string]any)
				if !ok {
					t.Fatalf("structured watch missing: %v", structured)
				}
				if watch["fps"] != float64(2) || watch["requested_frames"] != float64(6) ||
					watch["captured_frames"] != float64(6) || watch["dropped_frames"] != float64(0) ||
					watch["cols"] != float64(3) || watch["rows"] != float64(2) ||
					watch["elapsed_ms"] != float64(2720) {
					t.Fatalf("structured watch = %v", watch)
				}
				offsets, ok := watch["frame_offsets_ms"].([]any)
				if !ok || len(offsets) != 6 || offsets[5] != float64(2500) {
					t.Fatalf("structured frame_offsets_ms = %v", watch["frame_offsets_ms"])
				}
				image, ok := structured["image"].(map[string]any)
				if !ok {
					t.Fatalf("structured image missing: %v", structured)
				}
				if image["media_type"] != "image/jpeg" || image["read_only"] != true {
					t.Fatalf("structured image = %v", image)
				}
				if _, leaked := image["base64"]; leaked {
					t.Fatal("structured image retained the base64 carrier")
				}
			}
		})
	}
}

// TestWatchForwardsPresenceMembers pins that an explicitly supplied fps and
// frames are encoded into the request while the pre-allocated P stays the only
// operation carrier.
func TestWatchForwardsPresenceMembers(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("watch", func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusOK, fmt.Sprintf(`{"operation_id":%q,`+
			`"watch":{"fps":2,"requested_frames":8,"captured_frames":8,"dropped_frames":0,`+
			`"cols":4,"rows":2,"elapsed_ms":3500,"frame_offsets_ms":[0,500,1000,1500,2000,2500,3000,3500]},`+
			`"image":{"captured_at":"2026-11-18T00:00:00Z","width":2048,"height":1024,`+
			`"media_type":"image/jpeg","read_only":true,`+
			`"screen":{"width":1080,"height":2400,"rotation":0},"base64":%q}}`,
			testOperationHeader(request), snapTestImageBase64))
	})
	adapter := &adapter{
		client:            newTestDeviceClient(t, fake),
		logger:            slog.New(slog.DiscardHandler),
		defaultResultMode: ResultModeBoth,
	}
	execution := adapter.run(context.Background(), testDefinitionByName(t, "watch"),
		[]byte(`{"reference":"O1","fps":2,"frames":8}`))
	if execution.isError("watch") {
		t.Fatalf("watch projected an error: %+v", execution.result)
	}
	requests := fake.requestsFor("watch")
	if len(requests) != 1 {
		t.Fatalf("watch requests = %d, want 1", len(requests))
	}
	body := requests[0].Body
	if !strings.Contains(body, `"fps":2`) || !strings.Contains(body, `"frames":8`) {
		t.Fatalf("watch body lost explicit members: %q", body)
	}
	text := testTextContent(t, projectExecution(execution, "watch", ResultModeBoth))
	requireTestContains(t, text,
		"watch fps=2 frames=8/8 dropped=0 grid=4x2 elapsed=3500ms offsets=0,500,1000,1500,2000,2500,3000,3500ms")
}

// TestWatchDuplicateSummaryIsNotSuccess pins the MCP success rule: a frozen
// replay carries the watch summary but no image, so it is a controllable
// summary and not a watch success.
func TestWatchDuplicateSummaryIsNotSuccess(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("watch", func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusOK, watchFrozenSummaryBody(testOperationHeader(request)))
	})
	adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
	execution := adapter.run(context.Background(), testDefinitionByName(t, "watch"),
		[]byte(`{"reference":"O1"}`))
	if !execution.isError("watch") {
		t.Fatal("a frozen watch summary without an image counted as success")
	}
	if fake.requestCount("end") != 0 {
		t.Fatal("a duplicate watch summary issued an end")
	}
	out := projectExecution(execution, "watch", ResultModeBoth)
	if len(testImageContents(out)) != 0 {
		t.Fatal("a duplicate summary delivered an image")
	}
	text := testTextContent(t, out)
	requireTestContains(t, text, "watch fps=1 frames=5/6 dropped=1 grid=3x2 elapsed=5000ms offsets=0,1000,2000,3000,4000ms")
	requireTestNotContains(t, text, "image ")
}

func TestWatchCancellationClearsImageAndSummaryAndSkipsEnd(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("watch", fake.blockTestUntilStopped)
	adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resultChannel := make(chan *execution, 1)
	go func() {
		resultChannel <- adapter.run(ctx, testDefinitionByName(t, "watch"),
			[]byte(`{"reference":"O1"}`))
	}()
	watchRequests := fake.waitFor(t, "watch", 1, mcpTestTimeout)
	cancel()
	var execution *execution
	select {
	case execution = <-resultChannel:
	case <-time.After(mcpTestTimeout):
		t.Fatal("cancelled watch did not return")
	}
	if fake.requestCount("end") != 0 {
		t.Fatal("cancelled watch issued an end")
	}
	if len(fake.requestsFor("watch")) != 1 {
		t.Fatal("cancelled watch was dispatched more than once")
	}
	if execution.result.OperationID != watchRequests[0].OperationID {
		t.Fatalf("operation_id = %q, want %q",
			execution.result.OperationID, watchRequests[0].OperationID)
	}
	if execution.result.Error == nil || execution.result.Error.Code != "call_cancelled" {
		t.Fatalf("cancellation error = %#v", execution.result.Error)
	}
	if recovery := execution.result.Recovery; recovery == nil ||
		recovery.Entry != protocol.RecoveryEntryStatus || recovery.Reference != protocol.RecoveryReferenceP {
		t.Fatalf("cancelled watch recovery = %#v, want status/P", recovery)
	}
	if execution.result.Watch != nil || execution.result.Image != nil ||
		execution.result.Observation != nil || execution.image != nil {
		t.Fatal("cancelled watch retained image or summary material")
	}
	out := projectExecution(execution, "watch", ResultModeBoth)
	if len(testImageContents(out)) != 0 {
		t.Fatal("cancelled watch published an ImageContent")
	}
	text := testTextContent(t, out)
	requireTestContains(t, text, "call_cancelled")
	requireTestContains(t, text, "连续观察调用已取消")
	requireTestContains(t, text, "不交付图片")
	requireTestNotContains(t, text, "watch fps=")
	requireTestNotContains(t, text, snapTestImageBase64)
}

// TestWatchCancellationDropsKnownCommitResult covers the race where the service
// already committed and returned the paired summary and image before the
// adapter entered its cancellation branch: both halves must still be discarded.
func TestWatchCancellationDropsKnownCommitResult(t *testing.T) {
	fake := newTestDeviceService(t)
	adapter := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
	call := &preparedCall{watch: true}
	known := callOutcome{response: &client.Response{
		Result: &protocol.Result{
			OperationID: "P7",
			Watch: &protocol.WatchResult{
				FPS: 2, RequestedFrames: 6, CapturedFrames: 6, DroppedFrames: 0,
				Cols: 3, Rows: 2, ElapsedMS: 2720,
				FrameOffsetsMS: []int64{0, 500, 1000, 1500, 2000, 2500},
			},
			Image: &protocol.ImageMeta{
				CapturedAt: "2026-11-18T00:00:00Z", Width: 2048, Height: 2048,
				MediaType: "image/jpeg", ReadOnly: true,
			},
		},
		Image: &client.Image{Data: []byte{1, 2, 3}, MediaType: "image/jpeg"},
	}}
	execution := adapter.cancelled(call, "P7", nil, known, true)
	if fake.requestCount("end") != 0 {
		t.Fatal("cancelled watch issued an end")
	}
	if execution.image != nil || execution.result.Image != nil || execution.result.Watch != nil {
		t.Fatal("cancelled watch kept the committed summary or image")
	}
	if execution.result.Error == nil || execution.result.Error.Code != "call_cancelled" {
		t.Fatalf("cancellation error = %#v", execution.result.Error)
	}
	out := projectExecution(execution, "watch", ResultModeBoth)
	if len(testImageContents(out)) != 0 {
		t.Fatal("cancelled watch published an ImageContent")
	}
	requireTestNotContains(t, testTextContent(t, out), "watch fps=")
}

// TestWatchTextAndDiagnosticProjection pins the two readable projections of a
// frozen summary: result v4 keeps the compact watch line and diagnostic v1
// keeps the non-image numeric facts.
func TestWatchTextAndDiagnosticProjection(t *testing.T) {
	raw := []byte(`{"operation_id":"P9","operation_state":"finished",` +
		`"watch":{"fps":1,"requested_frames":6,"captured_frames":5,"dropped_frames":1,` +
		`"cols":3,"rows":2,"elapsed_ms":5000,"frame_offsets_ms":[0,1000,2000,3000,4000]}}`)
	text, err := encodeResultText(raw, true, "")
	if err != nil {
		t.Fatalf("encodeResultText: %v", err)
	}
	requireTestContains(t, text,
		"\nwatch fps=1 frames=5/6 dropped=1 grid=3x2 elapsed=5000ms offsets=0,1000,2000,3000,4000ms\n")
	requireTestContains(t, text, "end result\n")

	diagnostic, err := encodeResultDiagnostic(raw)
	if err != nil {
		t.Fatalf("encodeResultDiagnostic: %v", err)
	}
	for _, line := range []string{
		"watch.fps=1",
		"watch.requested_frames=6",
		"watch.captured_frames=5",
		"watch.dropped_frames=1",
		"watch.cols=3",
		"watch.rows=2",
		"watch.elapsed_ms=5000",
		"watch.frame_offsets_ms=[0,1000,2000,3000,4000]",
	} {
		requireTestContains(t, diagnostic, line+"\n")
	}
}

// TestWatchTextRejectsInvalidSummary is the reverse control for the closed
// watch line: a grid that cannot cover the captured frames and a plan whose
// captured/dropped counts do not add up to the requested beats both fall back
// to json v1 instead of publishing a misleading compact summary.
func TestWatchTextRejectsInvalidSummary(t *testing.T) {
	for _, testCase := range []struct {
		name string
		raw  string
	}{
		{
			name: "grid_does_not_cover_frames",
			raw: `{"operation_id":"P9",` +
				`"watch":{"fps":1,"requested_frames":6,"captured_frames":5,"dropped_frames":1,` +
				`"cols":2,"rows":2,"elapsed_ms":5000,"frame_offsets_ms":[0,1000,2000,3000,4000]}}`,
		},
		{
			name: "plan_count_mismatch",
			raw: `{"operation_id":"P9",` +
				`"watch":{"fps":1,"requested_frames":6,"captured_frames":5,"dropped_frames":0,` +
				`"cols":3,"rows":2,"elapsed_ms":5000,"frame_offsets_ms":[0,1000,2000,3000,4000]}}`,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			text, err := encodeResultText([]byte(testCase.raw), false, "")
			if err != nil {
				t.Fatalf("encodeResultText: %v", err)
			}
			requireTestNotContains(t, text, "watch fps=")
			requireTestContains(t, text, `json v1 path="/watch" value={"fps":1`)
		})
	}
}

// TestWatchStructuredSchemaIsClosed pins the three admitted members and the
// read-only, non-end definition.
func TestWatchStructuredSchemaIsClosed(t *testing.T) {
	definition := testDefinitionByName(t, "watch")
	var schema struct {
		Type                 string                     `json:"type"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
		Required             []string                   `json:"required"`
		Properties           map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(definition.schema, &schema); err != nil {
		t.Fatalf("watch schema: %v", err)
	}
	if schema.Type != "object" || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Fatalf("watch schema shape = %+v", schema)
	}
	if len(schema.Required) != 1 || schema.Required[0] != "reference" {
		t.Fatalf("watch required = %v", schema.Required)
	}
	if len(schema.Properties) != 3 || schema.Properties["reference"] == nil ||
		schema.Properties["fps"] == nil || schema.Properties["frames"] == nil {
		t.Fatalf("watch properties = %v", schema.Properties)
	}
	var fps struct {
		Type    string    `json:"type"`
		Enum    []float64 `json:"enum"`
		Default *float64  `json:"default"`
	}
	if err := json.Unmarshal(schema.Properties["fps"], &fps); err != nil {
		t.Fatalf("watch fps schema: %v", err)
	}
	if fps.Type != "number" || len(fps.Enum) != 3 ||
		fps.Enum[0] != 0.5 || fps.Enum[1] != 1 || fps.Enum[2] != 2 ||
		fps.Default == nil || *fps.Default != 1 {
		t.Fatalf("watch fps schema = %+v", fps)
	}
	var frames struct {
		Type    string `json:"type"`
		Minimum *int   `json:"minimum"`
		Maximum *int   `json:"maximum"`
		Default *int   `json:"default"`
	}
	if err := json.Unmarshal(schema.Properties["frames"], &frames); err != nil {
		t.Fatalf("watch frames schema: %v", err)
	}
	if frames.Type != "integer" || frames.Minimum == nil || *frames.Minimum != 2 ||
		frames.Maximum == nil || *frames.Maximum != 12 ||
		frames.Default == nil || *frames.Default != 6 {
		t.Fatalf("watch frames schema = %+v", frames)
	}
	if !definition.watch || definition.snap || definition.readOnly {
		t.Fatalf("watch definition = watch=%v snap=%v readOnly=%v",
			definition.watch, definition.snap, definition.readOnly)
	}
	if !definition.readOnlyHint() {
		t.Fatal("watch does not publish the read-only hint")
	}
}
