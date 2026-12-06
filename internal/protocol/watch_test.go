package protocol

import (
	"encoding/json/v2"
	"math"
	"reflect"
	"strings"
	"testing"
)

// TestDecodeWatchAdmission is the strict watch request matrix. The optional fps
// and frames members keep their presence, an omitted member applies its default
// only through EffectiveFPS/EffectiveFrames, and every explicit null, wrong
// type, out-of-set rate or out-of-range count is refused as invalid_request.
func TestDecodeWatchAdmission(t *testing.T) {
	cases := []struct {
		name          string
		body          string
		ok            bool
		wantRef       string
		wantFPS       float64
		wantHasFPS    bool
		wantFrames    int
		wantHasFrames bool
	}{
		{name: "defaults", body: `{"reference":"O1"}`, ok: true, wantRef: "O1"},
		{name: "slow rate only", body: `{"reference":"O1","fps":0.5}`, ok: true,
			wantRef: "O1", wantFPS: 0.5, wantHasFPS: true},
		{name: "normal rate only", body: `{"reference":"O1","fps":1}`, ok: true,
			wantRef: "O1", wantFPS: 1, wantHasFPS: true},
		{name: "fast rate only", body: `{"reference":"O1","fps":2}`, ok: true,
			wantRef: "O1", wantFPS: 2, wantHasFPS: true},
		{name: "integral float rate", body: `{"reference":"O1","fps":2.0}`, ok: true,
			wantRef: "O1", wantFPS: 2, wantHasFPS: true},
		{name: "numeric membership by value", body: `{"reference":"O1","fps":1e0}`, ok: true,
			wantRef: "O1", wantFPS: 1, wantHasFPS: true},
		{name: "minimum frames", body: `{"reference":"P2","frames":2}`, ok: true,
			wantRef: "P2", wantFrames: 2, wantHasFrames: true},
		{name: "default frames", body: `{"reference":"P2","frames":6}`, ok: true,
			wantRef: "P2", wantFrames: 6, wantHasFrames: true},
		{name: "maximum frames", body: `{"reference":"P2","frames":12}`, ok: true,
			wantRef: "P2", wantFrames: 12, wantHasFrames: true},
		{name: "both members", body: `{"reference":"P2","fps":0.5,"frames":12}`, ok: true,
			wantRef: "P2", wantFPS: 0.5, wantHasFPS: true, wantFrames: 12, wantHasFrames: true},
		{name: "both members fast", body: `{"reference":"O1","fps":2,"frames":8}`, ok: true,
			wantRef: "O1", wantFPS: 2, wantHasFPS: true, wantFrames: 8, wantHasFrames: true},
		{name: "reference at length limit",
			body: `{"reference":"O` + strings.Repeat("1", MaxReferenceLen-1) + `"}`, ok: true,
			wantRef: "O" + strings.Repeat("1", MaxReferenceLen-1)},

		{name: "empty object", body: `{}`},
		{name: "empty body", body: ``},
		{name: "non-object body", body: `[]`},
		{name: "null body", body: `null`},
		{name: "null reference", body: `{"reference":null}`},
		{name: "empty reference", body: `{"reference":""}`},
		{name: "reference not O or P", body: `{"reference":"X1"}`},
		{name: "lower case reference", body: `{"reference":"o1"}`},
		{name: "numeric reference", body: `{"reference":1}`},
		{name: "reference over length limit",
			body: `{"reference":"O` + strings.Repeat("1", MaxReferenceLen) + `"}`},
		{name: "null fps", body: `{"reference":"O1","fps":null}`},
		{name: "string fps", body: `{"reference":"O1","fps":"1"}`},
		{name: "boolean fps", body: `{"reference":"O1","fps":true}`},
		{name: "array fps", body: `{"reference":"O1","fps":[1]}`},
		{name: "object fps", body: `{"reference":"O1","fps":{"value":1}}`},
		{name: "zero fps", body: `{"reference":"O1","fps":0}`},
		{name: "quarter fps", body: `{"reference":"O1","fps":0.25}`},
		{name: "interpolated fps", body: `{"reference":"O1","fps":1.5}`},
		{name: "between set and fast", body: `{"reference":"O1","fps":2.5}`},
		{name: "fast over set", body: `{"reference":"O1","fps":3}`},
		{name: "negative fps", body: `{"reference":"O1","fps":-0.5}`},
		{name: "unrepresentable fps", body: `{"reference":"O1","fps":1e400}`},
		{name: "null frames", body: `{"reference":"O1","frames":null}`},
		{name: "string frames", body: `{"reference":"O1","frames":"6"}`},
		{name: "boolean frames", body: `{"reference":"O1","frames":true}`},
		{name: "fractional frames", body: `{"reference":"O1","frames":2.5}`},
		{name: "integral float frames", body: `{"reference":"O1","frames":6.0}`},
		{name: "exponent frames", body: `{"reference":"O1","frames":6e0}`},
		{name: "frames below range", body: `{"reference":"O1","frames":1}`},
		{name: "frames above range", body: `{"reference":"O1","frames":13}`},
		{name: "zero frames", body: `{"reference":"O1","frames":0}`},
		{name: "negative frames", body: `{"reference":"O1","frames":-1}`},
		{name: "unknown member", body: `{"reference":"O1","interval":500}`},
		{name: "duplicate reference", body: `{"reference":"O1","reference":"O2"}`},
		{name: "duplicate fps", body: `{"reference":"O1","fps":1,"fps":2}`},
		{name: "case variant", body: `{"Reference":"O1"}`},
		{name: "trailing value", body: `{"reference":"O1"}{"reference":"O1"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, apiErr := DecodeWatch([]byte(tc.body))
			if !tc.ok {
				if apiErr == nil {
					t.Fatalf("expected rejection for %q", tc.body)
				}
				if apiErr.Code != CodeInvalidRequest || apiErr.HTTPStatus != 422 {
					t.Fatalf("rejection = %s/%d, want invalid_request/422",
						apiErr.Code, apiErr.HTTPStatus)
				}
				if req != nil {
					t.Fatalf("rejection returned a request: %+v", req)
				}
				return
			}
			if apiErr != nil {
				t.Fatalf("expected admission for %q: %v", tc.body, apiErr)
			}
			if req.Reference != tc.wantRef ||
				req.HasFPS != tc.wantHasFPS || req.HasFrames != tc.wantHasFrames {
				t.Fatalf("request = %+v, want ref=%q fps=(%v,%v) frames=(%v,%v)",
					req, tc.wantRef, tc.wantFPS, tc.wantHasFPS, tc.wantFrames, tc.wantHasFrames)
			}
			if tc.wantHasFPS && req.FPS != tc.wantFPS {
				t.Fatalf("fps = %v, want %v", req.FPS, tc.wantFPS)
			}
			if tc.wantHasFrames && req.Frames != tc.wantFrames {
				t.Fatalf("frames = %d, want %d", req.Frames, tc.wantFrames)
			}
			// An omitted member keeps its absence: zero is never stored as a
			// supplied value, and only Effective* applies the fixed default.
			if !tc.wantHasFPS && req.FPS != 0 {
				t.Fatalf("omitted fps stored %v", req.FPS)
			}
			if !tc.wantHasFrames && req.Frames != 0 {
				t.Fatalf("omitted frames stored %d", req.Frames)
			}
			wantFPS := float64(DefaultWatchFPS)
			if tc.wantHasFPS {
				wantFPS = tc.wantFPS
			}
			gotFPS, effectiveErr := req.EffectiveFPS()
			if effectiveErr != nil || gotFPS != wantFPS {
				t.Fatalf("effective fps = %v, %v; want %v", gotFPS, effectiveErr, wantFPS)
			}
			wantFrames := DefaultWatchFrames
			if tc.wantHasFrames {
				wantFrames = tc.wantFrames
			}
			gotFrames, effectiveErr := req.EffectiveFrames()
			if effectiveErr != nil || gotFrames != wantFrames {
				t.Fatalf("effective frames = %d, %v; want %d",
					gotFrames, effectiveErr, wantFrames)
			}
		})
	}
}

// TestWatchRequestPresenceAndEncoding proves the canonical encoder writes only
// the supplied members, keeps a supplied default on the wire, and refuses an
// out-of-set value that the strict decoder would reject.
func TestWatchRequestPresenceAndEncoding(t *testing.T) {
	requests := []WatchRequest{
		{Reference: "O1"},
		{Reference: "O1", FPS: WatchFPSHalf, HasFPS: true},
		{Reference: "O1", FPS: WatchFPSNormal, HasFPS: true},
		{Reference: "O1", FPS: WatchFPSFast, HasFPS: true},
		{Reference: "O1", Frames: MinWatchFrames, HasFrames: true},
		{Reference: "O1", Frames: DefaultWatchFrames, HasFrames: true},
		{Reference: "O1", Frames: MaxWatchFrames, HasFrames: true},
		{Reference: "O1", FPS: WatchFPSFast, HasFPS: true, Frames: MaxWatchFrames, HasFrames: true},
		// No presence: neither value is a supplied parameter, so the invalid
		// values are never consulted.
		{Reference: "O1", FPS: 3, Frames: 13},
	}
	for _, req := range requests {
		body, err := req.Encode()
		if err != nil {
			t.Fatalf("Encode(%+v): %v", req, err)
		}
		if !req.HasFPS && strings.Contains(string(body), `"fps"`) {
			t.Fatalf("omitted fps was encoded: %s", body)
		}
		if !req.HasFrames && strings.Contains(string(body), `"frames"`) {
			t.Fatalf("omitted frames was encoded: %s", body)
		}
		decoded, apiErr := DecodeWatch(body)
		if apiErr != nil {
			t.Fatalf("DecodeWatch(%s): %v", body, apiErr)
		}
		if decoded.Reference != req.Reference ||
			decoded.HasFPS != req.HasFPS || decoded.HasFrames != req.HasFrames {
			t.Fatalf("presence lost: request=%+v decoded=%+v", req, decoded)
		}
		if req.HasFPS && decoded.FPS != req.FPS {
			t.Fatalf("fps lost: request=%+v decoded=%+v", req, decoded)
		}
		if req.HasFrames && decoded.Frames != req.Frames {
			t.Fatalf("frames lost: request=%+v decoded=%+v", req, decoded)
		}
		wantFPS, apiErr := req.EffectiveFPS()
		if apiErr != nil {
			t.Fatal(apiErr)
		}
		gotFPS, apiErr := decoded.EffectiveFPS()
		if apiErr != nil || gotFPS != wantFPS {
			t.Fatalf("effective fps lost: got %v want %v err=%v", gotFPS, wantFPS, apiErr)
		}
		wantFrames, apiErr := req.EffectiveFrames()
		if apiErr != nil {
			t.Fatal(apiErr)
		}
		gotFrames, apiErr := decoded.EffectiveFrames()
		if apiErr != nil || gotFrames != wantFrames {
			t.Fatalf("effective frames lost: got %d want %d err=%v", gotFrames, wantFrames, apiErr)
		}
	}

	body, err := (&WatchRequest{Reference: "O1"}).Encode()
	if err != nil || string(body) != `{"reference":"O1"}` {
		t.Fatalf("default watch body = %s, err=%v", body, err)
	}
	body, err = (&WatchRequest{
		Reference: "O1", FPS: WatchFPSFast, HasFPS: true, Frames: 8, HasFrames: true,
	}).Encode()
	if err != nil || string(body) != `{"reference":"O1","fps":2,"frames":8}` {
		t.Fatalf("explicit watch body = %s, err=%v", body, err)
	}
}

// TestWatchRequestEncoderRejectsInvalidValues is the encoder-side reverse
// control: a caller cannot canonicalize a rate or count the strict decoder
// refuses, and a missing reference is never encoded.
func TestWatchRequestEncoderRejectsInvalidValues(t *testing.T) {
	cases := []WatchRequest{
		{},
		{Reference: "O1", FPS: math.NaN(), HasFPS: true},
		{Reference: "O1", FPS: math.Inf(1), HasFPS: true},
		{Reference: "O1", FPS: math.Inf(-1), HasFPS: true},
		{Reference: "O1", FPS: 0, HasFPS: true},
		{Reference: "O1", FPS: 0.25, HasFPS: true},
		{Reference: "O1", FPS: 1.5, HasFPS: true},
		{Reference: "O1", FPS: 3, HasFPS: true},
		{Reference: "O1", FPS: -1, HasFPS: true},
		{Reference: "O1", Frames: 0, HasFrames: true},
		{Reference: "O1", Frames: 1, HasFrames: true},
		{Reference: "O1", Frames: 13, HasFrames: true},
		{Reference: "O1", Frames: -1, HasFrames: true},
	}
	for _, req := range cases {
		if body, err := req.Encode(); err == nil {
			t.Fatalf("encoder admitted invalid request %+v: %s", req, body)
		} else if body != nil {
			t.Fatalf("encoder returned a body on error: %s", body)
		}
	}
}

// validWatchResult builds one publishable six-frame watch summary at 2 fps.
func validWatchResult() *WatchResult {
	return &WatchResult{
		FPS:             WatchFPSFast,
		RequestedFrames: 6,
		CapturedFrames:  6,
		DroppedFrames:   0,
		Cols:            3,
		Rows:            2,
		ElapsedMS:       2720,
		FrameOffsetsMS:  []int64{0, 500, 1001, 1502, 2003, 2501},
	}
}

// watchResultJSON builds one watch object from raw member literals so a single
// case can vary exactly one fact, including an explicit null or wrong type.
func watchResultJSON(fps, requested, captured, dropped, cols, rows, elapsed, offsets string) string {
	return `{"fps":` + fps +
		`,"requested_frames":` + requested +
		`,"captured_frames":` + captured +
		`,"dropped_frames":` + dropped +
		`,"cols":` + cols +
		`,"rows":` + rows +
		`,"elapsed_ms":` + elapsed +
		`,"frame_offsets_ms":` + offsets + `}`
}

// TestWatchResultWireOrderAndRoundTrip pins the fixed member order and the
// exact wire names of the sampling facts, then proves the whole result survives
// a marshal/decode round trip beside the delivered image.
func TestWatchResultWireOrderAndRoundTrip(t *testing.T) {
	want := `{"fps":2,"requested_frames":6,"captured_frames":6,"dropped_frames":0,` +
		`"cols":3,"rows":2,"elapsed_ms":2720,"frame_offsets_ms":[0,500,1001,1502,2003,2501]}`
	got := string(marshal(t, validWatchResult()))
	if got != want {
		t.Fatalf("watch wire = %s, want %s", got, want)
	}
	decoded := roundTripDecode(t, validWatchResult())
	if !reflect.DeepEqual(decoded, validWatchResult()) {
		t.Fatalf("watch did not round trip: %+v", decoded)
	}
	if decoded.FrameOffsetsMS == nil {
		t.Fatal("decoded offsets must never be nil")
	}

	// A fractional rate keeps its exact wire spelling.
	slow := validWatchResult()
	slow.FPS = WatchFPSHalf
	slow.ElapsedMS = 0
	slow.FrameOffsetsMS = []int64{0, 2000, 4000, 6002, 8001, 10001}
	if body := string(marshal(t, slow)); !strings.Contains(body, `"fps":0.5`) {
		t.Fatalf("fractional fps wire = %s", body)
	}
	roundTripDecode(t, slow)

	// Every admissible grid covers the captured frames without a fully empty
	// trailing row or column; the aspect ratio decides which one is chosen, so
	// the decoder admits both orientations.
	for _, grid := range []struct {
		name                 string
		captured, cols, rows int
	}{
		{"two portrait", 2, 2, 1},
		{"two landscape", 2, 1, 2},
		{"four square", 4, 2, 2},
		{"six portrait", 6, 3, 2},
		{"six landscape", 6, 2, 3},
		{"eight", 8, 4, 2},
		{"nine", 9, 3, 3},
		{"twelve", 12, 4, 3},
	} {
		t.Run(grid.name, func(t *testing.T) {
			summary := &WatchResult{
				FPS: WatchFPSFast, RequestedFrames: grid.captured,
				CapturedFrames: grid.captured, DroppedFrames: 0,
				Cols: grid.cols, Rows: grid.rows, ElapsedMS: 100,
				FrameOffsetsMS: make([]int64, grid.captured),
			}
			for index := range summary.FrameOffsetsMS {
				summary.FrameOffsetsMS[index] = int64(index) * 500
			}
			roundTripDecode(t, summary)
		})
	}

	original := &Result{
		OperationID: "P7",
		Image: &ImageMeta{
			CapturedAt: "2026-12-06T00:00:00Z",
			Width:      2048,
			Height:     1024,
			MediaType:  "image/jpeg",
			ReadOnly:   true,
			Screen:     &Screen{Width: 1264, Height: 2780, Rotation: 0},
			Base64:     "AA==",
		},
		Watch: validWatchResult(),
	}
	roundTripDecode(t, original)
	body := string(marshal(t, original))
	if !strings.Contains(body, `"watch":{`) {
		t.Fatalf("result did not carry watch: %s", body)
	}
}

// TestWatchResultRejectsInvalidFacts is the reverse control for the shared
// validity rule: encoding refuses every impossible combination the decoder must
// also refuse.
func TestWatchResultRejectsInvalidFacts(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*WatchResult)
	}{
		{"nan rate", func(w *WatchResult) { w.FPS = math.NaN() }},
		{"infinite rate", func(w *WatchResult) { w.FPS = math.Inf(1) }},
		{"interpolated rate", func(w *WatchResult) { w.FPS = 1.5 }},
		{"rate above set", func(w *WatchResult) { w.FPS = 3 }},
		{"requested below range", func(w *WatchResult) { w.RequestedFrames = 1 }},
		{"requested above range", func(w *WatchResult) { w.RequestedFrames = 13 }},
		{"captured below two", func(w *WatchResult) {
			w.RequestedFrames, w.CapturedFrames = 6, 1
			w.Cols, w.Rows, w.FrameOffsetsMS = 1, 1, []int64{0}
		}},
		{"captured above requested", func(w *WatchResult) { w.RequestedFrames = 2 }},
		{"negative dropped", func(w *WatchResult) { w.DroppedFrames = -1 }},
		{"counts above plan", func(w *WatchResult) {
			w.CapturedFrames, w.DroppedFrames, w.Cols, w.Rows = 4, 3, 2, 2
			w.FrameOffsetsMS = []int64{0, 500, 1000, 1500}
		}},
		{"zero columns", func(w *WatchResult) { w.Cols = 0 }},
		{"zero rows", func(w *WatchResult) { w.Rows = 0 }},
		{"grid too small", func(w *WatchResult) { w.Cols, w.Rows = 2, 2 }},
		{"empty trailing row", func(w *WatchResult) {
			w.CapturedFrames, w.Cols, w.Rows = 4, 2, 3
			w.FrameOffsetsMS = []int64{0, 500, 1000, 1500}
		}},
		{"empty trailing column", func(w *WatchResult) {
			w.CapturedFrames, w.Cols, w.Rows = 4, 3, 2
			w.FrameOffsetsMS = []int64{0, 500, 1000, 1500}
		}},
		{"negative elapsed", func(w *WatchResult) { w.ElapsedMS = -1 }},
		{"short offsets", func(w *WatchResult) { w.FrameOffsetsMS = w.FrameOffsetsMS[:5] }},
		{"long offsets", func(w *WatchResult) { w.FrameOffsetsMS = append(w.FrameOffsetsMS, 3000) }},
		{"nil offsets", func(w *WatchResult) { w.FrameOffsetsMS = nil }},
		{"negative offset", func(w *WatchResult) { w.FrameOffsetsMS[0] = -1 }},
		{"decreasing offsets", func(w *WatchResult) { w.FrameOffsetsMS[2] = 400 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := validWatchResult()
			tc.mutate(summary)
			if data, err := JSON(summary); err == nil {
				t.Fatalf("encoder admitted invalid watch facts: %s", data)
			}
		})
	}
}

// TestDecodeWatchResultStrictness proves the response decoder rejects a missing
// member, an explicit null, a wrong type, an impossible fact, and a
// null/mis-sized offset entry, while an unknown future member stays readable.
func TestDecodeWatchResultStrictness(t *testing.T) {
	valid := watchResultJSON("2", "6", "6", "0", "3", "2", "2720",
		"[0,500,1001,1502,2003,2501]")
	var decoded WatchResult
	if err := json.Unmarshal([]byte(valid), &decoded); err != nil {
		t.Fatalf("decode valid watch: %v", err)
	}
	if !reflect.DeepEqual(&decoded, validWatchResult()) {
		t.Fatalf("decoded watch = %+v", decoded)
	}

	// Unknown members are ignored for forward compatibility, exactly like the
	// other response objects.
	var forwarded WatchResult
	if err := json.Unmarshal([]byte(strings.TrimSuffix(valid, "}")+`,"future":true}`), &forwarded); err != nil {
		t.Fatalf("unknown watch member must stay readable: %v", err)
	}

	rejects := []struct {
		name string
		body string
		want string
	}{
		{"empty object", `{}`, "watch.fps"},
		{"array", `[]`, "watch"},
		{"null", `null`, "watch"},
		{"string", `"x"`, "watch"},
		{"missing fps", `{"requested_frames":6,"captured_frames":6,"dropped_frames":0,"cols":3,"rows":2,"elapsed_ms":1,"frame_offsets_ms":[0,500,1000,1500,2000,2500]}`, "watch.fps"},
		{"missing frames plan", `{"fps":2,"captured_frames":6,"dropped_frames":0,"cols":3,"rows":2,"elapsed_ms":1,"frame_offsets_ms":[0,500,1000,1500,2000,2500]}`, "watch.requested_frames"},
		{"missing captured", `{"fps":2,"requested_frames":6,"dropped_frames":0,"cols":3,"rows":2,"elapsed_ms":1,"frame_offsets_ms":[]}`, "watch.captured_frames"},
		{"missing dropped", `{"fps":2,"requested_frames":6,"captured_frames":6,"cols":3,"rows":2,"elapsed_ms":1,"frame_offsets_ms":[0,500,1000,1500,2000,2500]}`, "watch.dropped_frames"},
		{"missing cols", `{"fps":2,"requested_frames":6,"captured_frames":6,"dropped_frames":0,"rows":2,"elapsed_ms":1,"frame_offsets_ms":[0,500,1000,1500,2000,2500]}`, "watch.cols"},
		{"missing rows", `{"fps":2,"requested_frames":6,"captured_frames":6,"dropped_frames":0,"cols":3,"elapsed_ms":1,"frame_offsets_ms":[0,500,1000,1500,2000,2500]}`, "watch.rows"},
		{"missing elapsed", `{"fps":2,"requested_frames":6,"captured_frames":6,"dropped_frames":0,"cols":3,"rows":2,"frame_offsets_ms":[0,500,1000,1500,2000,2500]}`, "watch.elapsed_ms"},
		{"missing offsets", `{"fps":2,"requested_frames":6,"captured_frames":6,"dropped_frames":0,"cols":3,"rows":2,"elapsed_ms":1}`, "watch.frame_offsets_ms"},
		{"null fps", watchResultJSON("null", "6", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"string fps", watchResultJSON(`"2"`, "6", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"boolean fps", watchResultJSON("true", "6", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"interpolated fps", watchResultJSON("1.5", "6", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"not in fps set", watchResultJSON("0", "6", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"null requested", watchResultJSON("2", "null", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"requested below range", watchResultJSON("2", "1", "1", "0", "1", "2", "1", "[0]"), ""},
		{"requested above range", watchResultJSON("2", "13", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"fractional requested", watchResultJSON("2", "6.5", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"null captured", watchResultJSON("2", "6", "null", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"captured below two", watchResultJSON("2", "6", "1", "0", "1", "1", "1", "[0]"), ""},
		{"captured above requested", watchResultJSON("2", "2", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"null dropped", watchResultJSON("2", "6", "6", "null", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"negative dropped", watchResultJSON("2", "6", "6", "-1", "3", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"counts above plan", watchResultJSON("2", "6", "4", "3", "2", "2", "1", "[0,500,1000,1500]"), ""},
		{"null cols", watchResultJSON("2", "6", "6", "0", "null", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"zero cols", watchResultJSON("2", "6", "6", "0", "0", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"zero rows", watchResultJSON("2", "6", "6", "0", "3", "0", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"grid too small", watchResultJSON("2", "6", "6", "0", "2", "2", "1", "[0,500,1000,1500,2000,2500]"), ""},
		{"empty trailing row", watchResultJSON("2", "6", "4", "0", "2", "3", "1", "[0,500,1000,1500]"), ""},
		{"empty trailing column", watchResultJSON("2", "6", "4", "0", "3", "2", "1", "[0,500,1000,1500]"), ""},
		{"null elapsed", watchResultJSON("2", "6", "6", "0", "3", "2", "null", "[0,500,1000,1500,2000,2500]"), ""},
		{"fractional elapsed", watchResultJSON("2", "6", "6", "0", "3", "2", "1.5", "[0,500,1000,1500,2000,2500]"), ""},
		{"negative elapsed", watchResultJSON("2", "6", "6", "0", "3", "2", "-1", "[0,500,1000,1500,2000,2500]"), ""},
		{"null offsets", watchResultJSON("2", "6", "6", "0", "3", "2", "1", "null"), ""},
		{"empty offsets", watchResultJSON("2", "6", "6", "0", "3", "2", "1", "[]"), ""},
		{"short offsets", watchResultJSON("2", "6", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000]"), ""},
		{"long offsets", watchResultJSON("2", "6", "6", "0", "3", "2", "1", "[0,500,1000,1500,2000,2500,3000]"), ""},
		{"null offset entry", watchResultJSON("2", "6", "6", "0", "3", "2", "1", "[0,null,1000,1500,2000,2500]"), ""},
		{"string offset entry", watchResultJSON("2", "6", "6", "0", "3", "2", "1", `[0,"500",1000,1500,2000,2500]`), ""},
		{"negative offset", watchResultJSON("2", "6", "6", "0", "3", "2", "1", "[-1,500,1000,1500,2000,2500]"), ""},
		{"decreasing offsets", watchResultJSON("2", "6", "6", "0", "3", "2", "1", "[0,500,400,1500,2000,2500]"), ""},
	}
	for _, tc := range rejects {
		t.Run(tc.name, func(t *testing.T) {
			var summary WatchResult
			err := json.Unmarshal([]byte(tc.body), &summary)
			if err == nil {
				t.Fatalf("decoder admitted invalid watch facts: %s", tc.body)
			}
			if tc.want != "" && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %q, want it to name %q", err, tc.want)
			}
		})
	}
}

// TestResultWatchSectionOrder pins the position of the watch section between
// wait and notification, and proves an explicit null watch stays nil.
func TestResultWatchSectionOrder(t *testing.T) {
	result := &Result{
		OperationID:  "P7",
		Shell:        &ShellView{Termination: "not_started"},
		Wait:         &WaitResult{Trigger: WaitTriggerTimeout, ElapsedMS: 1},
		Watch:        validWatchResult(),
		Notification: &NotificationView{State: "unavailable"},
	}
	got := string(marshal(t, result))
	order := []string{`"shell"`, `"wait"`, `"watch"`, `"notification"`}
	last := -1
	for _, key := range order {
		index := strings.Index(got, key)
		if index < 0 {
			t.Fatalf("missing %s in %s", key, got)
		}
		if index < last {
			t.Fatalf("%s out of order in %s", key, got)
		}
		last = index
	}

	var nulled Result
	if err := json.Unmarshal([]byte(`{"operation_id":"P7","watch":null}`), &nulled); err != nil {
		t.Fatalf("explicit null watch must stay readable: %v", err)
	}
	if nulled.Watch != nil {
		t.Fatalf("explicit null watch did not stay nil: %+v", nulled.Watch)
	}
}
