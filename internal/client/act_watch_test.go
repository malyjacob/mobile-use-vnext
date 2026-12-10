package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const actWatchSummaryJSON = `{"fps":1,"requested_frames":6,"captured_frames":6,"dropped_frames":0,` +
	`"cols":3,"rows":2,"elapsed_ms":5400,"frame_offsets_ms":[0,1000,2000,3000,4000,5000]}`

const actWatchImageJSON = `{"captured_at":"2026-12-10T00:00:05Z","width":1024,"height":2048,` +
	`"media_type":"image/jpeg","read_only":true,` +
	`"screen":{"width":1080,"height":2400,"rotation":0,"display_id":115},"base64":"QUJD"}`

func actRequestWithWatch() *protocol.ActRequest {
	return &protocol.ActRequest{
		Reference: "O1",
		Operation: protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n6"}},
		Watch:     &protocol.ActWatchOptions{FPS: 1, HasFPS: true, Frames: 6, HasFrames: true},
	}
}

// TestActStoryboardDecodesWithFailedTree proves the client keeps both halves of
// a 503 act delivery: the structured action/observation facts and the decoded
// read-only storyboard.
func TestActStoryboardDecodesWithFailedTree(t *testing.T) {
	body := `{"operation_id":"P1","outcome":"executed",` +
		`"act_watch":{"status":"complete","capture_start_after_action_ms":120,` +
		`"capture_to_observation_ms":1850,"summary":` + actWatchSummaryJSON + `},` +
		`"image":` + actWatchImageJSON + `,` +
		`"observation":{"status":"failed","missing":["tree"],` +
		`"error":{"code":"hierarchy_unavailable","message":"未能取得节点树"}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusServiceUnavailable, body)
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	response, err := client.Act(context.Background(), actRequestWithWatch())
	if err != nil {
		t.Fatalf("Act() error: %v", err)
	}
	if response.HTTPStatus != http.StatusServiceUnavailable ||
		response.Result == nil || response.Result.Error != nil ||
		response.Result.Observation == nil || response.Result.Observation.Status != "failed" ||
		response.Result.ActWatch == nil || response.Result.ActWatch.Status != protocol.ActWatchComplete {
		t.Fatalf("response = %+v result = %+v", response, response.Result)
	}
	if response.Image == nil || response.Image.MediaType != "image/jpeg" ||
		string(response.Image.Data) != "ABC" || !response.Image.ReadOnly ||
		response.Image.Screen == nil || response.Image.Screen.DisplayID == nil ||
		*response.Image.Screen.DisplayID != 115 {
		t.Fatalf("image = %+v", response.Image)
	}
	if response.Result.Image == nil || response.Result.Image.Base64 != "" {
		t.Fatalf("structured image carrier = %+v", response.Result.Image)
	}
}

// TestActStoryboardReplayWithoutImage proves a duplicate P summary is accepted
// without an image.
func TestActStoryboardReplayWithoutImage(t *testing.T) {
	body := `{"operation_id":"P1","outcome":"executed",` +
		`"act_watch":{"status":"complete","summary":` + actWatchSummaryJSON + `},` +
		`"observation":{"status":"complete","id":"O2"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK, body)
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	response, err := client.Act(context.Background(), actRequestWithWatch())
	if err != nil {
		t.Fatalf("Act() error: %v", err)
	}
	if response.Image != nil || response.Result.ActWatch == nil ||
		response.Result.ActWatch.Summary == nil ||
		len(response.Result.ActWatch.Summary.FrameOffsetsMS) != 6 {
		t.Fatalf("response = %+v act_watch = %+v", response, response.Result.ActWatch)
	}
}

// TestActStoryboardRejectsMismatchedShapes proves the client refuses a
// storyboard image without an executed outcome and complete act_watch, and
// refuses an image that coexists with a top-level error.
func TestActStoryboardRejectsMismatchedShapes(t *testing.T) {
	cases := []string{
		`{"operation_id":"P1","outcome":"executed","image":` + actWatchImageJSON + `}`,
		`{"operation_id":"P1","outcome":"executed","act_watch":{"status":"failed",` +
			`"error":{"code":"image_capture_failed","message":"x"}},"image":` + actWatchImageJSON + `}`,
		`{"operation_id":"P1","outcome":"executed","act_watch":{"status":"complete","summary":` +
			actWatchSummaryJSON + `},"image":` + actWatchImageJSON + `,` +
			`"error":{"code":"internal_error","message":"服务内部错误"}}`,
	}
	for _, body := range cases {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			writeResponse(w, http.StatusOK, body)
		}))
		client := newTestClient(t, server.URL)
		if response, err := client.Act(context.Background(), actRequestWithWatch()); err == nil {
			t.Fatalf("accepted mismatched shape: %+v", response)
		}
		server.Close()
	}
}
