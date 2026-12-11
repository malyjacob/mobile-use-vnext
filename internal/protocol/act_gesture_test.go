package protocol

import (
	"reflect"
	"strings"
	"testing"
)

// TestDecodeActDoubleTapSchema is the strict schema matrix for the coordinate
// double tap: exactly one non-negative integer target and no other member. The
// presence checks come before value parsing, so a default-looking bubble=false
// is rejected too.
func TestDecodeActDoubleTapSchema(t *testing.T) {
	valid := []struct {
		name      string
		operation string
		want      *Target
	}{
		{"zero coordinates", `{"type":"double_tap","target":{"x":0,"y":0}}`, &Target{X: 0, Y: 0}},
		{"regular coordinates", `{"type":"double_tap","target":{"x":540,"y":1200}}`, &Target{X: 540, Y: 1200}},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			req, apiErr := actOperation(t, tc.operation)
			if apiErr != nil {
				t.Fatalf("admission rejected: %+v", apiErr)
			}
			op := req.Operation
			if op.Type != "double_tap" || !reflect.DeepEqual(op.Target, tc.want) {
				t.Fatalf("operation = %#v, want target %#v", op, tc.want)
			}
			if op.Direction != "" || op.Amount != "" || op.Container != nil ||
				op.From != nil || op.To != nil || op.Key != "" || op.Text != "" ||
				op.DurationMS != 0 || op.HasBubble || op.HasAutoSubmit || op.HasSubmitRef ||
				op.HasModifiers || op.Modifiers != nil {
				t.Fatalf("double_tap carried a foreign member: %#v", op)
			}
		})
	}

	rejected := []struct {
		name      string
		operation string
	}{
		{"missing target", `{"type":"double_tap"}`},
		{"null target", `{"type":"double_tap","target":null}`},
		{"ref target", `{"type":"double_tap","target":{"ref":"n1"}}`},
		{"ref and coordinates", `{"type":"double_tap","target":{"ref":"n1","x":1,"y":2}}`},
		{"null ref with coordinates", `{"type":"double_tap","target":{"ref":null,"x":1,"y":2}}`},
		{"empty target", `{"type":"double_tap","target":{}}`},
		{"missing y", `{"type":"double_tap","target":{"x":1}}`},
		{"missing x", `{"type":"double_tap","target":{"y":1}}`},
		{"null x", `{"type":"double_tap","target":{"x":null,"y":1}}`},
		{"null y", `{"type":"double_tap","target":{"x":1,"y":null}}`},
		{"negative x", `{"type":"double_tap","target":{"x":-1,"y":2}}`},
		{"negative y", `{"type":"double_tap","target":{"x":1,"y":-2}}`},
		{"fractional x", `{"type":"double_tap","target":{"x":1.5,"y":2}}`},
		{"fractional y", `{"type":"double_tap","target":{"x":1,"y":2.5}}`},
		{"string x", `{"type":"double_tap","target":{"x":"1","y":2}}`},
		{"boolean x", `{"type":"double_tap","target":{"x":true,"y":2}}`},
		{"unknown target member", `{"type":"double_tap","target":{"x":1,"y":2,"z":3}}`},
		{"duplicate target", `{"type":"double_tap","target":{"x":1,"y":2},"target":{"x":3,"y":4}}`},
		{"duplicate target x", `{"type":"double_tap","target":{"x":1,"x":2,"y":3}}`},
		{"duplicate type", `{"type":"double_tap","type":"double_tap","target":{"x":1,"y":2}}`},
		{"type case variant", `{"type":"DOUBLE_TAP","target":{"x":1,"y":2}}`},
		{"from", `{"type":"double_tap","target":{"x":1,"y":2},"from":{"x":1,"y":2}}`},
		{"to", `{"type":"double_tap","target":{"x":1,"y":2},"to":{"x":3,"y":4}}`},
		{"key", `{"type":"double_tap","target":{"x":1,"y":2},"key":"BACK"}`},
		{"modifiers", `{"type":"double_tap","target":{"x":1,"y":2},"modifiers":["CTRL"]}`},
		{"text", `{"type":"double_tap","target":{"x":1,"y":2},"text":"x"}`},
		{"container", `{"type":"double_tap","target":{"x":1,"y":2},"container":{"ref":"n1"}}`},
		{"direction", `{"type":"double_tap","target":{"x":1,"y":2},"direction":"expand"}`},
		{"amount small", `{"type":"double_tap","target":{"x":1,"y":2},"amount":"small"}`},
		{"amount normal", `{"type":"double_tap","target":{"x":1,"y":2},"amount":"normal"}`},
		{"amount scroll page", `{"type":"double_tap","target":{"x":1,"y":2},"amount":"page"}`},
		{"duration", `{"type":"double_tap","target":{"x":1,"y":2},"duration_ms":300}`},
		{"bubble true", `{"type":"double_tap","target":{"x":1,"y":2},"bubble":true}`},
		{"bubble false", `{"type":"double_tap","target":{"x":1,"y":2},"bubble":false}`},
		{"bubble null", `{"type":"double_tap","target":{"x":1,"y":2},"bubble":null}`},
		{"auto_submit false", `{"type":"double_tap","target":{"x":1,"y":2},"auto_submit":false}`},
		{"submit_ref", `{"type":"double_tap","target":{"x":1,"y":2},"submit_ref":"enter_key"}`},
		{"unknown member", `{"type":"double_tap","target":{"x":1,"y":2},"count":2}`},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			req, apiErr := actOperation(t, tc.operation)
			if apiErr == nil || req != nil {
				t.Fatalf("%s admitted: %+v", tc.operation, req)
			}
			if apiErr.Code != CodeInvalidRequest {
				t.Fatalf("error code = %s, want %s", apiErr.Code, CodeInvalidRequest)
			}
		})
	}
}

// TestDecodeActPinchSchema is the strict schema matrix for pinch: one coordinate
// target, a required expand/contract direction and an optional small/normal
// amount that defaults to normal.
func TestDecodeActPinchSchema(t *testing.T) {
	valid := []struct {
		name          string
		operation     string
		wantDirection string
		wantAmount    string
	}{
		{"expand default amount", `{"type":"pinch","target":{"x":0,"y":0},"direction":"expand"}`, GestureDirectionExpand, PinchAmountNormal},
		{"expand explicit normal", `{"type":"pinch","target":{"x":540,"y":1200},"direction":"expand","amount":"normal"}`, GestureDirectionExpand, PinchAmountNormal},
		{"expand small", `{"type":"pinch","target":{"x":540,"y":1200},"direction":"expand","amount":"small"}`, GestureDirectionExpand, PinchAmountSmall},
		{"contract default amount", `{"type":"pinch","target":{"x":1,"y":2},"direction":"contract"}`, GestureDirectionContract, PinchAmountNormal},
		{"contract small", `{"type":"pinch","target":{"x":1,"y":2},"direction":"contract","amount":"small"}`, GestureDirectionContract, PinchAmountSmall},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			req, apiErr := actOperation(t, tc.operation)
			if apiErr != nil {
				t.Fatalf("admission rejected: %+v", apiErr)
			}
			op := req.Operation
			if op.Type != "pinch" {
				t.Fatalf("type = %q", op.Type)
			}
			if op.Target == nil || op.Target.UseRef {
				t.Fatalf("target = %#v, want coordinates", op.Target)
			}
			if op.Direction != tc.wantDirection || op.Amount != tc.wantAmount {
				t.Fatalf("direction/amount = %q/%q, want %q/%q",
					op.Direction, op.Amount, tc.wantDirection, tc.wantAmount)
			}
			if op.Container != nil || op.From != nil || op.To != nil || op.Key != "" ||
				op.Text != "" || op.DurationMS != 0 || op.HasBubble ||
				op.HasAutoSubmit || op.HasSubmitRef || op.HasModifiers || op.Modifiers != nil {
				t.Fatalf("pinch carried a foreign member: %#v", op)
			}
		})
	}

	rejected := []struct {
		name      string
		operation string
	}{
		{"missing target", `{"type":"pinch","direction":"expand"}`},
		{"null target", `{"type":"pinch","target":null,"direction":"expand"}`},
		{"ref target", `{"type":"pinch","target":{"ref":"n1"},"direction":"expand"}`},
		{"ref and coordinates", `{"type":"pinch","target":{"ref":"n1","x":1,"y":2},"direction":"expand"}`},
		{"negative x", `{"type":"pinch","target":{"x":-1,"y":2},"direction":"expand"}`},
		{"fractional y", `{"type":"pinch","target":{"x":1,"y":2.5},"direction":"expand"}`},
		{"string x", `{"type":"pinch","target":{"x":"1","y":2},"direction":"expand"}`},
		{"missing y", `{"type":"pinch","target":{"x":1},"direction":"expand"}`},
		{"missing direction", `{"type":"pinch","target":{"x":1,"y":2}}`},
		{"null direction", `{"type":"pinch","target":{"x":1,"y":2},"direction":null}`},
		{"empty direction", `{"type":"pinch","target":{"x":1,"y":2},"direction":""}`},
		{"numeric direction", `{"type":"pinch","target":{"x":1,"y":2},"direction":1}`},
		{"upper case direction", `{"type":"pinch","target":{"x":1,"y":2},"direction":"EXPAND"}`},
		{"scroll direction down", `{"type":"pinch","target":{"x":1,"y":2},"direction":"down"}`},
		{"scroll direction left", `{"type":"pinch","target":{"x":1,"y":2},"direction":"left"}`},
		{"unknown direction", `{"type":"pinch","target":{"x":1,"y":2},"direction":"zoom"}`},
		{"null amount", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","amount":null}`},
		{"empty amount", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","amount":""}`},
		{"numeric amount", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","amount":1}`},
		{"upper case amount", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","amount":"SMALL"}`},
		{"scroll amount page", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","amount":"page"}`},
		{"scroll amount step", `{"type":"pinch","target":{"x":1,"y":2},"direction":"contract","amount":"step"}`},
		{"scroll amount half", `{"type":"pinch","target":{"x":1,"y":2},"direction":"contract","amount":"half"}`},
		{"scroll amount full", `{"type":"pinch","target":{"x":1,"y":2},"direction":"contract","amount":"full"}`},
		{"duplicate direction", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","direction":"contract"}`},
		{"duplicate amount", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","amount":"small","amount":"normal"}`},
		{"duplicate target", `{"type":"pinch","target":{"x":1,"y":2},"target":{"x":3,"y":4},"direction":"expand"}`},
		{"duplicate type", `{"type":"pinch","type":"pinch","target":{"x":1,"y":2},"direction":"expand"}`},
		{"type case variant", `{"type":"PINCH","target":{"x":1,"y":2},"direction":"expand"}`},
		{"from", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","from":{"x":1,"y":2}}`},
		{"to", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","to":{"x":3,"y":4}}`},
		{"key", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","key":"BACK"}`},
		{"modifiers", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","modifiers":["ALT"]}`},
		{"text", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","text":"x"}`},
		{"container", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","container":{"ref":"n1"}}`},
		{"duration", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","duration_ms":300}`},
		{"bubble true", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","bubble":true}`},
		{"bubble false", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","bubble":false}`},
		{"auto_submit false", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","auto_submit":false}`},
		{"submit_ref", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","submit_ref":"enter_key"}`},
		{"unknown member", `{"type":"pinch","target":{"x":1,"y":2},"direction":"expand","count":2}`},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			req, apiErr := actOperation(t, tc.operation)
			if apiErr == nil || req != nil {
				t.Fatalf("%s admitted: %+v", tc.operation, req)
			}
			if apiErr.Code != CodeInvalidRequest {
				t.Fatalf("error code = %s, want %s", apiErr.Code, CodeInvalidRequest)
			}
		})
	}
}

// TestDecodeActScrollGestureCrossBranch proves the shared direction and amount
// fields stay branch-closed on both sides: scroll rejects the two pinch values
// and pinch rejects the four scroll values.
func TestDecodeActScrollGestureCrossBranch(t *testing.T) {
	rejected := []string{
		`{"type":"scroll","container":{"ref":"n1"},"direction":"expand"}`,
		`{"type":"scroll","container":{"ref":"n1"},"direction":"contract"}`,
		`{"type":"scroll","container":{"ref":"n1"},"direction":"down","amount":"small"}`,
		`{"type":"scroll","container":{"ref":"n1"},"direction":"down","amount":"normal"}`,
		`{"type":"pinch","target":{"x":1,"y":2},"direction":"up"}`,
		`{"type":"pinch","target":{"x":1,"y":2},"direction":"right"}`,
	}
	for _, operation := range rejected {
		if _, apiErr := actOperation(t, operation); apiErr == nil {
			t.Fatalf("cross-branch operation admitted: %s", operation)
		}
	}
}

// TestActGestureEncodeRoundTrip proves the canonical gesture bodies: explicit
// zero coordinates, only the admitted members, and the stable pinch amount
// form where an omitted amount is written as normal.
func TestActGestureEncodeRoundTrip(t *testing.T) {
	doubleTap, err := (&ActRequest{Reference: "O1", Operation: Operation{
		Type: "double_tap", Target: &Target{X: 0, Y: 0},
	}}).Encode()
	if err != nil {
		t.Fatalf("encode double_tap: %v", err)
	}
	for _, want := range []string{`"type":"double_tap"`, `"target":{"x":0,"y":0}`} {
		if !strings.Contains(string(doubleTap), want) {
			t.Fatalf("body missing %s: %s", want, doubleTap)
		}
	}
	for _, retired := range []string{"direction", "amount", "bubble", "duration_ms", "container"} {
		if strings.Contains(string(doubleTap), retired) {
			t.Fatalf("double_tap wrote %q: %s", retired, doubleTap)
		}
	}
	decoded, apiErr := DecodeAct(doubleTap)
	if apiErr != nil {
		t.Fatalf("DecodeAct(%s): %v", doubleTap, apiErr)
	}
	if !reflect.DeepEqual(decoded.Operation.Target, &Target{X: 0, Y: 0}) {
		t.Fatalf("double_tap target round trip = %#v", decoded.Operation.Target)
	}

	omitted, err := (&ActRequest{Reference: "O1", Operation: Operation{
		Type: "pinch", Target: &Target{X: 540, Y: 1200}, Direction: GestureDirectionExpand,
	}}).Encode()
	if err != nil {
		t.Fatalf("encode pinch omitted amount: %v", err)
	}
	explicitNormal, err := (&ActRequest{Reference: "O1", Operation: Operation{
		Type: "pinch", Target: &Target{X: 540, Y: 1200},
		Direction: GestureDirectionExpand, Amount: PinchAmountNormal,
	}}).Encode()
	if err != nil {
		t.Fatalf("encode pinch normal amount: %v", err)
	}
	if string(omitted) != string(explicitNormal) {
		t.Fatalf("omitted and explicit normal differ:\n%s\n%s", omitted, explicitNormal)
	}
	for _, want := range []string{
		`"type":"pinch"`, `"target":{"x":540,"y":1200}`,
		`"direction":"expand"`, `"amount":"normal"`,
	} {
		if !strings.Contains(string(omitted), want) {
			t.Fatalf("pinch body missing %s: %s", want, omitted)
		}
	}

	small, err := (&ActRequest{Reference: "O1", Operation: Operation{
		Type: "pinch", Target: &Target{X: 5, Y: 6},
		Direction: GestureDirectionContract, Amount: PinchAmountSmall,
	}}).Encode()
	if err != nil {
		t.Fatalf("encode pinch small: %v", err)
	}
	if !strings.Contains(string(small), `"amount":"small"`) {
		t.Fatalf("pinch small amount missing: %s", small)
	}

	// A decoded HTTP body with the omitted amount re-encodes to the one stable
	// canonical form.
	wire, apiErr := DecodeAct([]byte(
		`{"reference":"O1","operation":{"type":"pinch","target":{"x":1,"y":2},"direction":"expand"},"image":true}`))
	if apiErr != nil {
		t.Fatalf("DecodeAct omitted amount: %v", apiErr)
	}
	reencoded, err := wire.Encode()
	if err != nil {
		t.Fatalf("re-encode omitted amount: %v", err)
	}
	if !strings.Contains(string(reencoded), `"amount":"normal"`) {
		t.Fatalf("re-encoded pinch omitted amount: %s", reencoded)
	}
}

// TestActGestureEncoderRejectsInvalidShapes is the encoder-side reverse control:
// a direct caller cannot canonicalize a gesture shape the decoder rejects.
func TestActGestureEncoderRejectsInvalidShapes(t *testing.T) {
	point := &Target{X: 1, Y: 2}
	operations := []Operation{
		{Type: "double_tap"},
		{Type: "double_tap", Target: &Target{UseRef: true, Ref: "n1"}},
		{Type: "double_tap", Target: &Target{X: -1, Y: 2}},
		{Type: "double_tap", Target: point, Direction: GestureDirectionExpand},
		{Type: "double_tap", Target: point, Amount: PinchAmountNormal},
		{Type: "double_tap", Target: point, From: &Point{}},
		{Type: "double_tap", Target: point, To: &Point{}},
		{Type: "double_tap", Target: point, Key: "BACK"},
		{Type: "double_tap", Target: point, Modifiers: []string{KeyModifierCtrl}, HasModifiers: true},
		{Type: "double_tap", Target: point, Text: "x"},
		{Type: "double_tap", Target: point, Container: &Target{UseRef: true, Ref: "n1"}},
		{Type: "double_tap", Target: point, DurationMS: 300},
		{Type: "double_tap", Target: point, Bubble: false, HasBubble: true},
		{Type: "double_tap", Target: point, AutoSubmit: false, HasAutoSubmit: true},
		{Type: "double_tap", Target: point, SubmitRef: "enter_key", HasSubmitRef: true},
		{Type: "pinch", Direction: GestureDirectionExpand},
		{Type: "pinch", Target: &Target{UseRef: true, Ref: "n1"}, Direction: GestureDirectionExpand},
		{Type: "pinch", Target: point},
		{Type: "pinch", Target: point, Direction: "down"},
		{Type: "pinch", Target: point, Direction: "EXPAND"},
		{Type: "pinch", Target: point, Direction: GestureDirectionExpand, Amount: ScrollAmountPage},
		{Type: "pinch", Target: point, Direction: GestureDirectionExpand, Amount: "SMALL"},
		{Type: "pinch", Target: &Target{X: -1, Y: 2}, Direction: GestureDirectionExpand},
		{Type: "pinch", Target: point, Direction: GestureDirectionExpand, From: &Point{}},
		{Type: "pinch", Target: point, Direction: GestureDirectionExpand, Key: "BACK"},
		{Type: "pinch", Target: point, Direction: GestureDirectionExpand, Text: "x"},
		{Type: "pinch", Target: point, Direction: GestureDirectionExpand,
			Container: &Target{UseRef: true, Ref: "n1"}},
		{Type: "pinch", Target: point, Direction: GestureDirectionExpand, DurationMS: 300},
		{Type: "pinch", Target: point, Direction: GestureDirectionExpand, Bubble: true, HasBubble: true},
		{Type: "pinch", Target: point, Direction: GestureDirectionExpand,
			AutoSubmit: true, HasAutoSubmit: true},
		{Type: "pinch", Target: point, Direction: GestureDirectionExpand,
			SubmitRef: "enter_key", HasSubmitRef: true},
	}
	for index, operation := range operations {
		if _, err := (&ActRequest{Reference: "O1", Operation: operation}).Encode(); err == nil {
			t.Fatalf("case %d encoded an invalid gesture: %#v", index, operation)
		}
	}
}

// TestActGestureEffectiveDefaults proves ValidateEffectiveDefaults upholds the
// gesture branches for direct engine/client construction, including the pinch
// amount normalization to normal.
func TestActGestureEffectiveDefaults(t *testing.T) {
	doubleTap := &Operation{Type: "double_tap", Target: &Target{X: 0, Y: 0}}
	if apiErr := doubleTap.ValidateEffectiveDefaults(); apiErr != nil {
		t.Fatalf("zero-coordinate double_tap rejected: %+v", apiErr)
	}
	for _, operation := range []*Operation{
		{Type: "double_tap"},
		{Type: "double_tap", Target: &Target{UseRef: true, Ref: "n1"}},
		{Type: "double_tap", Target: &Target{X: -1, Y: 0}},
		{Type: "double_tap", Target: &Target{X: 1, Y: 2}, Direction: GestureDirectionExpand},
		{Type: "double_tap", Target: &Target{X: 1, Y: 2}, Amount: PinchAmountSmall},
		{Type: "double_tap", Target: &Target{X: 1, Y: 2}, Bubble: false, HasBubble: true},
	} {
		if apiErr := operation.ValidateEffectiveDefaults(); apiErr == nil {
			t.Fatalf("invalid double_tap admitted: %#v", operation)
		}
	}

	pinch := &Operation{
		Type: "pinch", Target: &Target{X: 1, Y: 2}, Direction: GestureDirectionExpand,
	}
	if apiErr := pinch.ValidateEffectiveDefaults(); apiErr != nil {
		t.Fatalf("omitted pinch amount rejected: %+v", apiErr)
	}
	if pinch.Amount != PinchAmountNormal {
		t.Fatalf("omitted pinch amount = %q, want %q", pinch.Amount, PinchAmountNormal)
	}
	pinch = &Operation{
		Type: "pinch", Target: &Target{X: 1, Y: 2},
		Direction: GestureDirectionContract, Amount: PinchAmountSmall,
	}
	if apiErr := pinch.ValidateEffectiveDefaults(); apiErr != nil || pinch.Amount != PinchAmountSmall {
		t.Fatalf("pinch small = %#v %+v", pinch, apiErr)
	}
	for _, operation := range []*Operation{
		{Type: "pinch"},
		{Type: "pinch", Target: &Target{UseRef: true, Ref: "n1"}, Direction: GestureDirectionExpand},
		{Type: "pinch", Target: &Target{X: 1, Y: 2}},
		{Type: "pinch", Target: &Target{X: 1, Y: 2}, Direction: ScrollDirectionDown},
		{Type: "pinch", Target: &Target{X: 1, Y: 2}, Direction: GestureDirectionExpand, Amount: ScrollAmountStep},
		{Type: "pinch", Target: &Target{X: 1, Y: 2}, Direction: GestureDirectionExpand, Amount: "normal "},
		{Type: "pinch", Target: &Target{X: 1, Y: 2}, Direction: GestureDirectionExpand,
			Container: &Target{UseRef: true, Ref: "n1"}},
	} {
		if apiErr := operation.ValidateEffectiveDefaults(); apiErr == nil {
			t.Fatalf("invalid pinch admitted: %#v", operation)
		}
	}
}
