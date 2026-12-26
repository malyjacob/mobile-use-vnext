package mcp

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const actWatchSummaryJSON = `{"fps":1,"requested_frames":6,"captured_frames":6,"dropped_frames":0,` +
	`"cols":3,"rows":2,"elapsed_ms":5400,"frame_offsets_ms":[0,1000,2000,3000,4000,5000]}`

const actWatchImageJSON = `{"captured_at":"2026-12-10T00:00:05Z","width":1024,"height":2048,` +
	`"media_type":"image/jpeg","read_only":true,` +
	`"screen":{"width":1080,"height":2400,"rotation":0,"display_id":115},"base64":"QUJD"}`

// TestActWatchForwardsPlanAndProjectsBothHalves proves the MCP adapter forwards
// the watch member and projects one storyboard image plus the bounded fact in
// all three result modes, with isError following the action outcome.
func TestActWatchForwardsPlanAndProjectsBothHalves(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("act", func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusServiceUnavailable, fmt.Sprintf(
			`{"operation_id":%q,"outcome":"executed",`+
				`"act_watch":{"status":"complete","capture_start_after_action_ms":120,`+
				`"capture_to_observation_ms":1850,"summary":%s},`+
				`"image":%s,`+
				`"observation":{"status":"failed","missing":["tree"],`+
				`"error":{"code":"hierarchy_unavailable","message":"层级不可用"}},`+
				`"recovery":{"entry":"observe","reference":"P","input_state":"retired",`+
				`"cause":"post_observation_failed"}}`,
			testOperationHeader(request), actWatchSummaryJSON, actWatchImageJSON))
	})
	adapter := &adapter{client: newTestDeviceClient(t, fake)}
	execution := adapter.run(context.Background(), testDefinitionByName(t, "act"),
		[]byte(`{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":1,"frames":6}}`))
	if execution.result == nil || execution.result.ActWatch == nil || execution.image == nil {
		t.Fatalf("execution = %+v", execution)
	}
	requests := fake.requestsFor("act")
	if len(requests) != 1 || !strings.Contains(requests[0].Body, `"watch":{"fps":1,"frames":6}`) {
		t.Fatalf("forwarded bodies = %+v", requests)
	}
	for _, mode := range []ResultMode{ResultModeText, ResultModeStructured, ResultModeBoth} {
		out := projectExecution(execution, "act", mode)
		if out.IsError {
			t.Fatalf("mode %s reported an error", mode.String())
		}
		images := testImageContents(out)
		if len(images) != 1 || images[0].MIMEType != "image/jpeg" || string(images[0].Data) != "ABC" {
			t.Fatalf("mode %s images = %+v", mode.String(), images)
		}
		switch mode {
		case ResultModeStructured:
			if out.StructuredContent == nil {
				t.Fatal("structured mode has no structured content")
			}
			for _, content := range out.Content {
				if _, isText := content.(*sdk.TextContent); isText {
					t.Fatalf("structured mode published text content: %+v", out.Content)
				}
			}
			structured := testStructuredJSON(t, out)
			requireTestContains(t, structured, `"act_watch"`)
			requireTestContains(t, structured, `"status":"complete"`)
		default:
			text := testTextContent(t, out)
			requireTestContains(t, text, "result v4 ok")
			requireTestContains(t, text, "act_watch status=complete")
			requireTestContains(t, text, "frames=6/6")
			requireTestContains(t, text, "\nobs status=failed")
			if mode == ResultModeBoth {
				structured := testStructuredJSON(t, out)
				requireTestContains(t, structured, `"act_watch"`)
			}
		}
	}
}

// TestActWatchFailureKeepsTheActionSucceeded proves a failed burst never
// flips IsError for an executed action and the bounded error is visible.
func TestActWatchFailureKeepsTheActionSucceeded(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("act", func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusOK, fmt.Sprintf(
			`{"operation_id":%q,"outcome":"executed",`+
				`"act_watch":{"status":"failed",`+
				`"error":{"code":"image_capture_failed","message":"连续观察未取得足够画面"}},`+
				`"observation":{"status":"complete","id":"O2"}}`,
			testOperationHeader(request)))
	})
	session := connectTestInMemory(t, newTestMCPServer(t, fake))
	result := callTestTool(t, session, "act", map[string]any{
		"reference": "O1",
		"operation": map[string]any{"type": "key", "key": "BACK"},
		"watch":     map[string]any{},
	})
	if result.IsError {
		t.Fatalf("executed act with a failed burst reported an error: %s", testTextContent(t, result))
	}
	if images := testImageContents(result); len(images) != 0 {
		t.Fatalf("failed burst delivered images: %+v", images)
	}
	text := testTextContent(t, result)
	requireTestContains(t, text, "act_watch status=failed")
	requireTestContains(t, text, "act_watch.error image_capture_failed")
}

// TestActCancellationClearsStoryboardAndEnds proves a cancelled act keeps the
// bounded end/session facts but never delivers the uncommitted storyboard or
// act_watch metadata from a known response.
func TestActCancellationClearsStoryboardAndEnds(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("end", func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusOK, `{"operation_id":"P7","request_closed":true,`+
			`"session":{"origin":"P7","state":"ended","mode":"virtual","reason":"client_cancelled"}}`)
	})
	adapter := &adapter{client: newTestDeviceClient(t, fake)}
	call := &preparedCall{act: true}
	known := callOutcome{response: &client.Response{
		Result: &protocol.Result{
			OperationID: "P7",
			Outcome:     "executed",
			ActWatch: &protocol.ActWatchResult{
				Status: protocol.ActWatchComplete,
				Summary: &protocol.WatchResult{
					FPS: 1, RequestedFrames: 6, CapturedFrames: 6, DroppedFrames: 0,
					Cols: 3, Rows: 2, ElapsedMS: 5400,
					FrameOffsetsMS: []int64{0, 1000, 2000, 3000, 4000, 5000},
				},
			},
			Image: &protocol.ImageMeta{
				CapturedAt: "2026-12-10T00:00:05Z", Width: 1024, Height: 2048,
				MediaType: "image/jpeg", ReadOnly: true,
			},
		},
		Image: &client.Image{Data: []byte{1, 2, 3}, MediaType: "image/jpeg"},
	}}
	execution := adapter.cancelled(call, "P7", nil, known, true)
	if fake.requestCount("end") != 1 {
		t.Fatalf("cancelled act ends = %d", fake.requestCount("end"))
	}
	if execution.image != nil || execution.result.Image != nil ||
		execution.result.ActWatch != nil {
		t.Fatalf("cancelled act kept burst material: %+v / %+v", execution.image, execution.result.ActWatch)
	}
	if execution.result.Error == nil || execution.result.Error.Code != "call_cancelled" {
		t.Fatalf("cancellation error = %+v", execution.result.Error)
	}
	out := projectExecution(execution, "act", ResultModeBoth)
	if len(testImageContents(out)) != 0 {
		t.Fatal("cancelled act published an ImageContent")
	}
	if !out.IsError {
		t.Fatal("cancelled act must be an error")
	}
}

// TestActWatchSchemaIsClosed pins the new watch member of the act schema.
func TestActWatchSchemaIsClosed(t *testing.T) {
	definition := testDefinitionByName(t, "act")
	if !strings.Contains(string(definition.schema), `"watch"`) ||
		!strings.Contains(definition.description, "watch={fps,frames}") ||
		!strings.Contains(definition.description, "motion from action confirmation") ||
		!strings.Contains(definition.description, "image=true") {
		t.Fatalf("act schema/description omit the burst contract")
	}
	if _, err := prepareCall(nil, definition, []byte(`{"reference":"O1",`+
		`"operation":{"type":"key","key":"BACK"},"watch":{"fps":1,"frames":6}}`)); err != nil {
		t.Fatalf("prepareCall: %v", err)
	}
	_ = context.Background()
}
