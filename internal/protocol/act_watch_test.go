package protocol

import (
	"encoding/json/v2"
	"math"
	"testing"
)

// TestDecodeActWatchAdmission is the strict act watch member matrix. The
// optional object reuses the watch defaults and closed sets; explicit null,
// unknown members, wrong types, out-of-set values and the image=true
// combination are refused before any operation admission.
func TestDecodeActWatchAdmission(t *testing.T) {
	okCases := []struct {
		name          string
		body          string
		wantRef       string
		wantFPS       float64
		wantHasFPS    bool
		wantFrames    int
		wantHasFrames bool
	}{
		{name: "omitted", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"}}`,
			wantRef: "O1"},
		{name: "empty object", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{}}`,
			wantRef: "O1"},
		{name: "fps only", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":2}}`,
			wantRef: "O1", wantFPS: 2, wantHasFPS: true},
		{name: "frames only", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"frames":12}}`,
			wantRef: "O1", wantFrames: 12, wantHasFrames: true},
		{name: "both members", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":0.5,"frames":2}}`,
			wantRef: "O1", wantFPS: 0.5, wantHasFPS: true, wantFrames: 2, wantHasFrames: true},
		{name: "explicit image false", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"image":false,"watch":{"fps":1}}`,
			wantRef: "O1", wantFPS: 1, wantHasFPS: true},
	}
	for _, tc := range okCases {
		t.Run(tc.name, func(t *testing.T) {
			req, apiErr := DecodeAct([]byte(tc.body))
			if apiErr != nil {
				t.Fatalf("expected admission: %v", apiErr)
			}
			if req.Reference != tc.wantRef || req.Image {
				t.Fatalf("request = %+v", req)
			}
			if (req.Watch != nil) != (tc.name != "omitted") {
				t.Fatalf("watch presence = %+v", req.Watch)
			}
			if req.Watch == nil {
				return
			}
			if req.Watch.HasFPS != tc.wantHasFPS || req.Watch.HasFrames != tc.wantHasFrames {
				t.Fatalf("watch presence = %+v", req.Watch)
			}
			if tc.wantHasFPS && req.Watch.FPS != tc.wantFPS {
				t.Fatalf("fps = %v", req.Watch.FPS)
			}
			if tc.wantHasFrames && req.Watch.Frames != tc.wantFrames {
				t.Fatalf("frames = %d", req.Watch.Frames)
			}
		})
	}

	badBodies := []struct {
		name string
		body string
	}{
		{name: "null watch", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":null}`},
		{name: "watch with image", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"image":true,"watch":{"fps":1}}`},
		{name: "watch not object", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":1}`},
		{name: "watch array", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":[]}`},
		{name: "unknown member", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":1,"interval":500}}`},
		{name: "duplicate fps", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":1,"fps":2}}`},
		{name: "null fps", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":null}}`},
		{name: "string fps", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":"1"}}`},
		{name: "interpolated fps", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":1.5}}`},
		{name: "unrepresentable fps", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"fps":1e400}}`},
		{name: "null frames", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"frames":null}}`},
		{name: "fractional frames", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"frames":2.5}}`},
		{name: "frames below range", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"frames":1}}`},
		{name: "frames above range", body: `{"reference":"O1","operation":{"type":"key","key":"BACK"},"watch":{"frames":13}}`},
		{name: "watch on unknown operation", body: `{"reference":"O1","operation":{"type":"hover"},"watch":{"fps":1}}`},
	}
	for _, tc := range badBodies {
		t.Run(tc.name, func(t *testing.T) {
			req, apiErr := DecodeAct([]byte(tc.body))
			if apiErr == nil || req != nil {
				t.Fatalf("expected rejection, got %+v / %v", req, apiErr)
			}
			if apiErr.Code != CodeInvalidRequest || apiErr.HTTPStatus != 422 {
				t.Fatalf("rejection = %s/%d", apiErr.Code, apiErr.HTTPStatus)
			}
		})
	}
}

// TestActWatchRequestEncoding proves the canonical encoder writes only present
// members and refuses an out-of-set plan or the image combination.
func TestActWatchRequestEncoding(t *testing.T) {
	base := func(watch *ActWatchOptions) ActRequest {
		return ActRequest{
			Reference: "O1",
			Operation: Operation{Type: "key", Key: "BACK"},
			Watch:     watch,
		}
	}
	req := base(nil)
	body, err := req.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"reference":"O1","operation":{"type":"key","key":"BACK"},"image":false}` {
		t.Fatalf("omitted watch body = %s", body)
	}
	req = base(&ActWatchOptions{FPS: 2, HasFPS: true, Frames: 4, HasFrames: true})
	body, err = req.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"reference":"O1","operation":{"type":"key","key":"BACK"},"image":false,"watch":{"fps":2,"frames":4}}` {
		t.Fatalf("present watch body = %s", body)
	}
	req = base(&ActWatchOptions{})
	body, err = req.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != `{"reference":"O1","operation":{"type":"key","key":"BACK"},"image":false,"watch":{}}` {
		t.Fatalf("empty watch body = %s", body)
	}
	bad := base(&ActWatchOptions{FPS: 1.5, HasFPS: true})
	if _, err := bad.Encode(); err == nil {
		t.Fatal("encoder admitted an interpolated fps")
	}
	withImage := base(&ActWatchOptions{FPS: 1, HasFPS: true})
	withImage.Image = true
	if _, err := withImage.Encode(); err == nil {
		t.Fatal("encoder admitted watch with image=true")
	}
}

// TestActWatchResultWireShape proves the bounded result object's closed
// status/member combinations, its fixed member order and its strict decoder.
func TestActWatchResultWireShape(t *testing.T) {
	start := int64(120)
	toTree := int64(1850)
	summary := &WatchResult{
		FPS: 1, RequestedFrames: 6, CapturedFrames: 6, DroppedFrames: 0,
		Cols: 3, Rows: 2, ElapsedMS: 5400,
		FrameOffsetsMS: []int64{0, 1000, 2000, 3000, 4000, 5000},
	}
	cases := []struct {
		name  string
		watch *ActWatchResult
		want  string
	}{
		{
			name: "complete",
			watch: &ActWatchResult{
				Status: ActWatchComplete, Summary: summary,
				CaptureStartAfterActionMS: &start, CaptureToObservationMS: &toTree,
			},
			want: `{"status":"complete","capture_start_after_action_ms":120,"capture_to_observation_ms":1850,` +
				`"summary":{"fps":1,"requested_frames":6,"captured_frames":6,"dropped_frames":0,"cols":3,"rows":2,` +
				`"elapsed_ms":5400,"frame_offsets_ms":[0,1000,2000,3000,4000,5000]}}`,
		},
		{
			name: "failed",
			watch: &ActWatchResult{
				Status: ActWatchFailed, CaptureStartAfterActionMS: &start,
				Error: &Error{Code: CodeImageCapture, Message: "连续观察未取得足够画面"},
			},
			want: `{"status":"failed","capture_start_after_action_ms":120,` +
				`"error":{"code":"image_capture_failed","message":"连续观察未取得足够画面"}}`,
		},
		{
			name:  "not started",
			watch: &ActWatchResult{Status: ActWatchNotStarted},
			want:  `{"status":"not_started"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(tc.watch)
			if err != nil {
				t.Fatal(err)
			}
			if string(body) != tc.want {
				t.Fatalf("wire = %s, want %s", body, tc.want)
			}
			var decoded ActWatchResult
			if err := json.Unmarshal([]byte(tc.want), &decoded); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if decoded.Status != tc.watch.Status || (decoded.Summary == nil) != (tc.watch.Summary == nil) ||
				(decoded.Error == nil) != (tc.watch.Error == nil) {
				t.Fatalf("decoded = %+v", decoded)
			}
		})
	}

	invalid := []*ActWatchResult{
		{Status: ActWatchComplete},
		{Status: ActWatchComplete, Summary: summary, Error: &Error{Code: CodeImageCapture, Message: "x"}},
		{Status: ActWatchFailed},
		{Status: ActWatchFailed, Summary: summary},
		{Status: ActWatchNotStarted, CaptureStartAfterActionMS: &start},
		{Status: "", Summary: summary},
	}
	for index, watch := range invalid {
		if _, err := json.Marshal(watch); err == nil {
			t.Fatalf("invalid act_watch %d marshaled", index)
		}
	}
	negative := int64(-1)
	if _, err := json.Marshal(&ActWatchResult{Status: ActWatchFailed,
		CaptureStartAfterActionMS: &negative,
		Error:                     &Error{Code: CodeImageCapture, Message: "x"}}); err == nil {
		t.Fatal("negative timing marshaled")
	}
	if math.IsNaN(0) { // keep math imported for the shared numeric guard style
		t.Fatal("unreachable")
	}
}

// TestActWatchResultDecodeRejectsUnknownCombinations proves the strict result
// decoder refuses a null member and an invalid status combination. Unknown
// members stay forward-compatible like every other response object.
func TestActWatchResultDecodeRejectsUnknownCombinations(t *testing.T) {
	bad := []string{
		`{"status":"complete"}`,
		`{"status":"failed"}`,
		`{"status":"not_started","capture_start_after_action_ms":1}`,
		`{"status":null}`,
	}
	for _, body := range bad {
		var decoded ActWatchResult
		if err := json.Unmarshal([]byte(body), &decoded); err == nil {
			t.Fatalf("decoded invalid act_watch %s", body)
		}
	}
}
