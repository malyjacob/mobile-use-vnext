package protocol

import (
	"strings"
	"testing"
)

// TestActKeyWhitelist proves the closed key set and that every admitted name
// decodes and re-encodes unchanged. The count is part of the public contract.
func TestActKeyWhitelist(t *testing.T) {
	if len(Keys) != 59 {
		t.Fatalf("key whitelist size = %d, want 59", len(Keys))
	}
	for key := range Keys {
		body := jsonBody(t, key, "")
		req, apiErr := DecodeAct(body)
		if apiErr != nil {
			t.Fatalf("DecodeAct(%s): %v", key, apiErr)
		}
		if req.Operation.Key != key || req.Operation.HasModifiers || req.Operation.Modifiers != nil {
			t.Fatalf("%s decoded to %+v", key, req.Operation)
		}
		encoded, err := req.Encode()
		if err != nil {
			t.Fatalf("%s encode: %v", key, err)
		}
		round, apiErr := DecodeAct(encoded)
		if apiErr != nil || round.Operation.Key != key {
			t.Fatalf("%s round trip: %v %+v", key, apiErr, round)
		}
	}
}

// TestActKeyModifiersCanonicalOrder proves caller order never leaks: decode
// sorts into CTRL/ALT/SHIFT/META and the encoder writes the same sequence.
func TestActKeyModifiersCanonicalOrder(t *testing.T) {
	body := []byte(`{"reference":"O1","kind":"key","key":"A",` +
		`"modifiers":["META","SHIFT","CTRL","ALT"]}`)
	req, apiErr := DecodeAct(body)
	if apiErr != nil {
		t.Fatalf("DecodeAct: %v", apiErr)
	}
	want := []string{"CTRL", "ALT", "SHIFT", "META"}
	if !req.Operation.HasModifiers || !sameStrings(req.Operation.Modifiers, want) {
		t.Fatalf("modifiers = %v present=%v, want %v", req.Operation.Modifiers,
			req.Operation.HasModifiers, want)
	}
	encoded, err := req.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(encoded), `"modifiers":["CTRL","ALT","SHIFT","META"]`) {
		t.Fatalf("encoded modifiers not canonical: %s", encoded)
	}
}

// TestActKeyModifiersRejected pins every strict decode rule: null, empty,
// over-long, duplicate, non-string, unknown, alien branch and forbidden
// HOME/APP_SWITCH combinations.
func TestActKeyModifiersRejected(t *testing.T) {
	cases := []struct {
		name string
		body string
		code string
	}{
		{"null modifiers", `{"kind":"key","key":"A","modifiers":null}`, CodeInvalidRequest},
		{"empty modifiers", `{"kind":"key","key":"A","modifiers":[]}`, CodeInvalidRequest},
		{"over long", `{"kind":"key","key":"A","modifiers":["CTRL","ALT","SHIFT","META","CTRL"]}`, CodeInvalidRequest},
		{"non string", `{"kind":"key","key":"A","modifiers":[1]}`, CodeInvalidRequest},
		{"null element", `{"kind":"key","key":"A","modifiers":[null]}`, CodeInvalidRequest},
		{"object", `{"kind":"key","key":"A","modifiers":{"CTRL":true}}`, CodeInvalidRequest},
		{"duplicate", `{"kind":"key","key":"A","modifiers":["CTRL","CTRL"]}`, CodeInvalidRequest},
		{"duplicate before unknown", `{"kind":"key","key":"A","modifiers":["CTRL","BAD","CTRL"]}`, CodeInvalidRequest},
		{"lowercase", `{"kind":"key","key":"A","modifiers":["ctrl"]}`, CodeInvalidKey},
		{"left alias", `{"kind":"key","key":"A","modifiers":["CTRL_LEFT"]}`, CodeInvalidKey},
		{"home shift", `{"kind":"key","key":"HOME","modifiers":["SHIFT"]}`, CodeInvalidKey},
		{"app switch ctrl", `{"kind":"key","key":"APP_SWITCH","modifiers":["CTRL"]}`, CodeInvalidKey},
		{"tap modifiers", `{"kind":"tap","target":{"ref":"n1"},"modifiers":["SHIFT"]}`, CodeInvalidRequest},
		{"text modifiers", `{"kind":"text","target":{"ref":"n1"},"text":"x","modifiers":["CTRL"]}`, CodeInvalidRequest},
		{"swipe modifiers", `{"kind":"swipe","from":{"x":1,"y":2},"to":{"x":3,"y":4},"modifiers":["ALT"]}`, CodeInvalidRequest},
		{"scroll modifiers", `{"kind":"scroll","target":{"ref":"n1"},"direction":"down","modifiers":["META"]}`, CodeInvalidRequest},
		{"keycode prefix", `{"kind":"key","key":"KEYCODE_BACK"}`, CodeInvalidKey},
		{"unknown key", `{"kind":"key","key":"VOLUME_UP"}`, CodeInvalidKey},
		{"missing key", `{"kind":"key"}`, CodeInvalidRequest},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			body := []byte(`{"reference":"O1",` + testCase.body[1:])
			_, apiErr := DecodeAct(body)
			if apiErr == nil {
				t.Fatalf("DecodeAct admitted %s", testCase.body)
			}
			if apiErr.Code != testCase.code {
				t.Fatalf("code = %s, want %s", apiErr.Code, testCase.code)
			}
		})
	}
}

// TestOperationKeyDirectValidation proves Go callers cannot bypass the HTTP
// decode rules: membership, empty non-nil slice, duplicates and branch and
// HOME/APP_SWITCH constraints all fail here too.
func TestOperationKeyDirectValidation(t *testing.T) {
	admitted := []Operation{
		{Type: "key", Key: "A"},
		{Type: "key", Key: "A", Modifiers: []string{"SHIFT", "CTRL"}, HasModifiers: true},
		{Type: "key", Key: "DPAD_LEFT", Modifiers: []string{"CTRL", "SHIFT"}},
	}
	for _, operation := range admitted {
		op := operation
		if apiErr := op.ValidateEffectiveDefaults(); apiErr != nil {
			t.Fatalf("direct validation rejected %+v: %+v", operation, apiErr)
		}
	}
	rejected := []struct {
		operation Operation
		code      string
	}{
		{Operation{Type: "key", Key: "A", Modifiers: []string{}, HasModifiers: true}, CodeInvalidRequest},
		{Operation{Type: "key", Key: "A", Modifiers: []string{}}, CodeInvalidRequest},
		{Operation{Type: "key", Key: "A", Modifiers: []string{"CTRL", "CTRL"}, HasModifiers: true}, CodeInvalidRequest},
		{Operation{Type: "key", Key: "A", Modifiers: []string{"CTRL", "BAD", "CTRL"}, HasModifiers: true}, CodeInvalidRequest},
		{Operation{Type: "key", Key: "A", Modifiers: []string{"CTRL", "ALT", "SHIFT", "META", "CTRL"}, HasModifiers: true}, CodeInvalidRequest},
		{Operation{Type: "key", Key: "A", Modifiers: []string{"ctrl"}, HasModifiers: true}, CodeInvalidKey},
		{Operation{Type: "key", Key: "HOME", Modifiers: []string{"SHIFT"}, HasModifiers: true}, CodeInvalidKey},
		{Operation{Type: "key", Key: "KEYCODE_A"}, CodeInvalidKey},
		{Operation{Type: "key", Key: ""}, CodeInvalidKey},
		{Operation{Type: "key", Key: "A", Text: "x"}, CodeInvalidRequest},
		{Operation{Type: "key", Key: "A", Target: &Target{UseRef: true, Ref: "n1"}}, CodeInvalidRequest},
		{Operation{Type: "key", Key: "A", DurationMS: 300}, CodeInvalidRequest},
		{Operation{Type: "tap", Target: &Target{UseRef: true, Ref: "n1"}, Modifiers: []string{"CTRL"}}, CodeInvalidRequest},
		{Operation{Type: "key", Key: "BACK", HasSubmit: true, Submit: SubmitEnterKey}, CodeInvalidRequest},
		{Operation{Type: "key", Key: "BACK", Submit: SubmitEnterKey}, CodeInvalidRequest},
	}
	for _, testCase := range rejected {
		op := testCase.operation
		apiErr := op.ValidateEffectiveDefaults()
		if apiErr == nil {
			t.Fatalf("direct validation admitted %+v", testCase.operation)
		}
		if apiErr.Code != testCase.code {
			t.Fatalf("%+v code = %s, want %s", testCase.operation, apiErr.Code, testCase.code)
		}
	}
}

// TestActEncoderKeyModifiers is the encoder-side reverse control: a caller
// cannot canonicalize a key shape the strict decoder would reject.
func TestActEncoderKeyModifiers(t *testing.T) {
	body, err := (&ActRequest{Reference: "O1", Operation: Operation{
		Type: "key", Key: "A", Modifiers: []string{"SHIFT", "CTRL"}, HasModifiers: true,
	}}).Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if !strings.Contains(string(body), `"key":"A","modifiers":["CTRL","SHIFT"]`) {
		t.Fatalf("encoded key shape = %s", body)
	}
	cases := []Operation{
		{Type: "key", Key: "A", Modifiers: []string{}, HasModifiers: true},
		{Type: "key", Key: "A", Modifiers: []string{"CTRL", "CTRL"}, HasModifiers: true},
		{Type: "key", Key: "A", Modifiers: []string{"ctrl"}, HasModifiers: true},
		{Type: "key", Key: "HOME", Modifiers: []string{"SHIFT"}, HasModifiers: true},
		{Type: "key", Key: "KEYCODE_A"},
		{Type: "tap", Target: &Target{UseRef: true, Ref: "n1"}, Modifiers: []string{"CTRL"}},
		{Type: "swipe", From: &Point{X: 1, Y: 2}, To: &Point{X: 3, Y: 4}, Key: "A"},
	}
	for _, operation := range cases {
		if encoded, err := (&ActRequest{Reference: "O1", Operation: operation}).Encode(); err == nil {
			t.Fatalf("encoder admitted %+v: %s", operation, encoded)
		}
	}
}

func jsonBody(t *testing.T, key, modifiers string) []byte {
	t.Helper()
	body := `{"reference":"O1","kind":"key","key":"` + key + `"`
	if modifiers != "" {
		body += `,"modifiers":` + modifiers
	}
	return []byte(body + `}`)
}

func sameStrings(actual, expected []string) bool {
	if len(actual) != len(expected) {
		return false
	}
	for i := range actual {
		if actual[i] != expected[i] {
			return false
		}
	}
	return true
}
