package mcp

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestRecoveryV4CanonicalShapesAndRoundTrip(t *testing.T) {
	cases := []struct {
		name string
		rec  *protocol.Recovery
		want string
	}{
		{
			name: "retry",
			rec:  protocol.RecoveryRetry(),
			want: "recovery retry",
		},
		{
			name: "revise with message",
			rec:  protocol.RecoveryRevise("Choose a node from the referenced observation."),
			want: `recovery revise "Choose a node from the referenced observation."`,
		},
		{
			name: "check status self",
			rec:  protocol.RecoveryCheckCall(protocol.RecoveryCallStatusSelf(), ""),
			want: `recovery check status({})`,
		},
		{
			name: "check status wait",
			rec:  protocol.RecoveryCheckCall(protocol.RecoveryCallStatusWait(), ""),
			want: `recovery check status({"wait_ms":3000})`,
		},
		{
			name: "check status op wait",
			rec:  protocol.RecoveryCheckCall(protocol.RecoveryCallStatusOpWait("P123"), ""),
			want: `recovery check status({"reference":"P123","wait_ms":5000})`,
		},
		{
			name: "check observe with message",
			rec:  protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P123"), "Check the current screen without repeating the action."),
			want: `recovery check observe({"reference":"P123"}) "Check the current screen without repeating the action."`,
		},
		{
			name: "check snap",
			rec:  protocol.RecoveryCheckCall(protocol.RecoveryCallSnap("O123"), ""),
			want: `recovery check snap({"reference":"O123"})`,
		},
		{
			name: "check app list canonical key order",
			rec:  protocol.RecoveryCheckCall(protocol.RecoveryCallAppList("P123", protocol.AppScopeSession), ""),
			want: `recovery check app({"kind":"list","reference":"P123","scope":"session"})`,
		},
		{
			name: "check app find",
			rec:  protocol.RecoveryCheckCall(protocol.RecoveryCallAppFind(), ""),
			want: `recovery check app({"kind":"find"})`,
		},
		{
			name: "check message only",
			rec:  protocol.RecoveryCheckMessage("Verify the previous effect before attempting it again."),
			want: `recovery check "Verify the previous effect before attempting it again."`,
		},
		{
			name: "user with message",
			rec:  protocol.RecoveryUser("Ask the user to unlock the device."),
			want: `recovery user "Ask the user to unlock the device."`,
		},
		{
			name: "stop bare",
			rec:  protocol.RecoveryStop(""),
			want: `recovery stop`,
		},
		{
			name: "message with escaped quotes and parens and spaces",
			rec:  protocol.RecoveryCheckCall(protocol.RecoveryCallObserve("P42"), `Verify "Save" (step 1) before retrying.`),
			want: `recovery check observe({"reference":"P42"}) "Verify \"Save\" (step 1) before retrying."`,
		},
		{
			name: "message with backslash",
			rec:  protocol.RecoveryCheckMessage(`Check path C:\temp\a before continuing.`),
			want: `recovery check "Check path C:\\temp\\a before continuing."`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := jsonv2.Marshal(&protocol.Result{
				OperationID: "P123",
				Outcome:     "uncertain",
				Recovery:    tc.rec,
			})
			if err != nil {
				t.Fatalf("marshal result: %v", err)
			}
			text := assertResultTextProjection(t, raw, true, "P999")
			requireTestContains(t, text, "\n"+tc.want+"\n")
			requireTestNotContains(t, text, "json v1")
			for _, legacy := range []string{"entry=", "ref=", "input=", "cause="} {
				requireTestNotContains(t, text, legacy)
			}
		})
	}
}

func TestRecoveryV4UnorderedInputRendersCanonicalOrder(t *testing.T) {
	raw := []byte(`{"operation_id":"P123","recovery":{"message":"Check tasks.","call":{"arguments":{"scope":"primary","reference":"P123","kind":"list"},"tool":"app"},"action":"check"}}`)
	text, err := encodeResultText(raw, false, "")
	if err != nil {
		t.Fatalf("encodeResultText: %v", err)
	}
	want := `recovery check app({"kind":"list","reference":"P123","scope":"primary"}) "Check tasks."`
	requireTestContains(t, text, "\n"+want+"\n")
	requireTestNotContains(t, text, "json v1")
}

func TestRecoveryV4RejectsInvalidAndLegacyJSON(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"legacy observe", `{"recovery":{"entry":"observe","reference":"P"}}`},
		{"legacy retry", `{"recovery":{"entry":"retry","reference":"O","input_state":"effective"}}`},
		{"legacy status with cause", `{"recovery":{"entry":"status","reference":"P","cause":"running"}}`},
		{"explicit null", `{"recovery":null}`},
		{"empty object", `{"recovery":{}}`},
		{"unknown field", `{"recovery":{"action":"stop","extra":true}}`},
		{"case variant field", `{"recovery":{"Action":"stop"}}`},
		{"bare check", `{"recovery":{"action":"check"}}`},
		{"retry with message", `{"recovery":{"action":"retry","message":"Retry now."}}`},
		{"user with call", `{"recovery":{"action":"user","call":{"tool":"status","arguments":{}},"message":"Ask user."}}`},
		{"disallowed tool act", `{"recovery":{"action":"check","call":{"tool":"act","arguments":{"reference":"O1"}}}}`},
		{"bare P reference", `{"recovery":{"action":"check","call":{"tool":"observe","arguments":{"reference":"P"}}}}`},
		{"wrong self wait_ms", `{"recovery":{"action":"check","call":{"tool":"status","arguments":{"wait_ms":5000}}}}`},
		{"wrong op wait_ms", `{"recovery":{"action":"check","call":{"tool":"status","arguments":{"reference":"P1","wait_ms":3000}}}}`},
		{"invalid scope", `{"recovery":{"action":"check","call":{"tool":"app","arguments":{"kind":"list","reference":"P1","scope":"all"}}}}`},
		{"non-ASCII message", `{"recovery":{"action":"user","message":"请解锁设备"}}`},
		{"overlong message", `{"recovery":{"action":"check","message":"` + strings.Repeat("a", protocol.MaxRecoveryMessageBytes+1) + `"}}`},
		{"leading space message", `{"recovery":{"action":"check","message":" Leading space."}}`},
		{"null call", `{"recovery":{"action":"check","call":null,"message":"Check."}}`},
		{"null message", `{"recovery":{"action":"stop","message":null}}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text, err := encodeResultText([]byte(tc.raw), true, "P999")
			if err != nil {
				t.Fatalf("encodeResultText unexpected error: %v", err)
			}
			for _, line := range strings.Split(text, "\n") {
				if strings.HasPrefix(line, "recovery ") {
					t.Fatalf("invalid recovery rendered as trusted line %q\n%s", line, text)
				}
			}
			requireTestContains(t, text, `json v1 path="/recovery"`)
		})
	}
}

func TestRenderRecoveryV4DirectRejectsDuplicateAndTrailing(t *testing.T) {
	for _, tc := range []struct {
		name string
		raw  string
	}{
		{"duplicate action", `{"action":"stop","action":"retry"}`},
		{"duplicate argument key", `{"action":"check","call":{"tool":"observe","arguments":{"reference":"P1","reference":"P2"}}}`},
		{"trailing JSON", `{"action":"stop"}{"action":"retry"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &resultV4Writer{}
			if renderRecoveryV4(w, []byte(tc.raw)) {
				t.Fatalf("renderRecoveryV4 accepted %s: %q", tc.name, w.String())
			}
		})
	}
}

func TestRecoveryModeParity(t *testing.T) {
	rec := protocol.RecoveryCheckCall(
		protocol.RecoveryCallStatusOpWait("P7391_2"),
		`Check "P7391_2" before repeating.`,
	)
	result := &protocol.Result{
		OperationID: "P7391_2",
		Outcome:     "uncertain",
		Recovery:    rec,
	}
	execution := &execution{result: result, requestRef: "P7391_1"}
	canonical, err := canonicalResult(execution)
	if err != nil {
		t.Fatal(err)
	}

	textMode := projectExecution(execution, "status", ResultModeText)
	bothMode := projectExecution(execution, "status", ResultModeBoth)
	structuredMode := projectExecution(execution, "status", ResultModeStructured)

	wantLine := `recovery check status({"reference":"P7391_2","wait_ms":5000}) "Check \"P7391_2\" before repeating."`
	textOnly := testTextContent(t, textMode)
	bothText := testTextContent(t, bothMode)
	if textOnly != bothText {
		t.Fatalf("text and both mode texts differ:\ntext:\n%s\nboth:\n%s", textOnly, bothText)
	}
	requireTestContains(t, textOnly, "\n"+wantLine+"\n")
	requireTestNotContains(t, textOnly, "json v1")
	for _, legacy := range []string{"entry=", "ref=", "input=", "cause="} {
		requireTestNotContains(t, textOnly, legacy)
	}

	decoded, _, err := decodeResultText(t, textOnly)
	if err != nil {
		t.Fatalf("decodeResultText: %v\n%s", err, textOnly)
	}
	var canonicalMap map[string]any
	if err := json.Unmarshal(canonical, &canonicalMap); err != nil {
		t.Fatal(err)
	}
	if !sameJSONValue(canonicalMap["recovery"], decoded["recovery"]) {
		t.Fatalf("text recovery != structured recovery:\ntext: %#v\njson: %#v", decoded["recovery"], canonicalMap["recovery"])
	}

	for name, sc := range map[string]any{
		"both":       bothMode.StructuredContent,
		"structured": structuredMode.StructuredContent,
	} {
		encoded, err := json.Marshal(sc)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(encoded, &m); err != nil {
			t.Fatal(err)
		}
		if !sameJSONValue(canonicalMap["recovery"], m["recovery"]) {
			t.Fatalf("%s structured recovery mismatch: %#v vs %#v", name, m["recovery"], canonicalMap["recovery"])
		}
	}

	// Ensure projection never mutates the source Result.
	if result.Recovery.Action != protocol.RecoveryActionCheck ||
		result.Recovery.Call == nil ||
		result.Recovery.Call.Arguments.Reference != "P7391_2" {
		t.Fatalf("projection mutated source recovery: %+v", result.Recovery)
	}
}

func TestDecodeResultV4RecoveryLineRejectsMalformed(t *testing.T) {
	cases := []string{
		"recovery ",
		"recovery retry ",
		"recovery  retry",
		`recovery entry=observe ref=P1`,
		`recovery check status({"wait_ms":3000,"reference":"P1"})`,
		`recovery check status( {"wait_ms":3000})`,
		`recovery check status({"wait_ms":3000} )`,
		`recovery check status({"wait_ms":3000})  "extra space"`,
		`recovery check status({"wait_ms":3000}) "ok" extra`,
		`recovery check`,
		`recovery retry "nope"`,
		`recovery user status({}) "nope"`,
	}
	for _, line := range cases {
		err := decodeResultV4RecoveryLine(line, func(string, any) error { return nil })
		if err == nil {
			t.Errorf("decodeResultV4RecoveryLine accepted malformed line %q", line)
		}
	}
}

// TestPrepareCallRequestRef covers every tool that accepts a request reference.
func TestPrepareCallRequestRef(t *testing.T) {
	cases := []struct {
		tool string
		body string
		want string
	}{
		{"status", `{"reference":"O1_1"}`, "O1_1"},
		{"observe", `{"reference":"O2_1"}`, "O2_1"},
		{"snap", `{"reference":"O3_1"}`, "O3_1"},
		{"wait_for", `{"reference":"O4_1","timeout_s":2}`, "O4_1"},
		{"act", `{"reference":"O5_1","kind":"key","key":"BACK"}`, "O5_1"},
		{"inspect", `{"reference":"O6_1"}`, "O6_1"},
		{"keepalive", `{"reference":"O7_1"}`, "O7_1"},
		{"end", `{"reference":"P8_1"}`, "P8_1"},
		{"app", `{"kind":"list","reference":"O9_1"}`, "O9_1"},
		{"shell", `{"reference":"O10_1","command":"true"}`, "O10_1"},
		{"diagnose", `{"reference":"O11_1"}`, "O11_1"},
	}
	for _, testCase := range cases {
		t.Run(testCase.tool, func(t *testing.T) {
			call, apiErr := prepareCall(nil, testDefinitionByName(t, testCase.tool), []byte(testCase.body))
			if apiErr != nil {
				t.Fatal(apiErr)
			}
			if call.requestRef != testCase.want {
				t.Fatalf("requestRef = %q, want %q", call.requestRef, testCase.want)
			}
		})
	}
	// start and notify have no reference member.
	for _, tool := range []string{"start", "notify"} {
		body := `{}`
		if tool == "notify" {
			body = `{"title":"notice","message":"hello"}`
		}
		call, apiErr := prepareCall(nil, testDefinitionByName(t, tool), []byte(body))
		if apiErr != nil {
			t.Fatal(apiErr)
		}
		if call.requestRef != "" {
			t.Fatalf("%s requestRef = %q, want empty", tool, call.requestRef)
		}
	}
}
