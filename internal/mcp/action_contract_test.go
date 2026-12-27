package mcp

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// TestActPrepareCallSharesBooleanBranchValidation proves MCP admission uses the
// same strict act decoder as HTTP and direct engine entry: retired names are
// unknown, and branch-inapplicable submit members never reach a client call.
func TestActPrepareCallSharesBooleanBranchValidation(t *testing.T) {
	definition := testDefinitionByName(t, "act")
	cases := []struct {
		name string
		body string
	}{
		{"legacy", `{"reference":"O1","operation":{"type":"tap","target":{"ref":"n6"}}}`},
		{"mixed", `{"reference":"O1","kind":"tap","target":{"ref":"n6"},"operation":{}}`},
		{"tap_foreign_false", `{"reference":"O1","kind":"tap","target":{"ref":"n6"},"auto_submit":false}`},
		{"retired_observation_id", `{"observation_id":"O1","kind":"key","key":"BACK"}`},
		{"coordinates_bubble_true", `{"reference":"O1","kind":"tap","target":{"x":1,"y":2},"bubble":true}`},
		{"coordinates_bubble_false", `{"reference":"O1","kind":"tap","target":{"x":1,"y":2},"bubble":false}`},
		{"key_auto_submit", `{"reference":"O1","kind":"key","key":"BACK","auto_submit":false}`},
		{"key_submit_ref", `{"reference":"O1","kind":"key","key":"BACK","submit_ref":"enter_key"}`},
		{"tap_submit_ref", `{"reference":"O1","kind":"tap","target":{"ref":"n1"},"submit_ref":"enter_key"}`},
		{"text_bubble", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","bubble":false}`},
		{"bubble_null", `{"reference":"O1","kind":"tap","target":{"ref":"n1"},"bubble":null}`},
		{"auto_submit_null", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":null}`},
		{"auto_submit_string", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":"false"}`},
		{"submit_ref_null", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":null}`},
		{"submit_ref_empty", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":""}`},
		{"submit_ref_illegal_word", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"enter"}`},
		{"submit_ref_zero", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"n0"}`},
		{"submit_ref_leading_zero", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"n01"}`},
		{"submit_ref_too_long", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,` +
			`"submit_ref":"n1111111111111111111111111111111111111111111111111111111111111111"}`},
		{"submit_ref_without_auto_submit_enter", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"enter_key"}`},
		{"submit_ref_without_auto_submit_node", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit_ref":"n12"}`},
		{"submit_ref_with_auto_submit_false", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":false,"submit_ref":"n99"}`},
		{"retired_press_enter", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","press_enter":false}`},
		{"old_alias", `{"reference":"O1","kind":"tap","target":{"ref":"n1"},"allow_ancestor_fallback":false}`},
		{"double_tap_amount", `{"reference":"O1","kind":"double_tap","target":{"x":1,"y":2},"amount":"normal"}`},
		{"double_tap_ref", `{"reference":"O1","kind":"double_tap","target":{"ref":"n1"}}`},
		{"pinch_scroll_direction", `{"reference":"O1","kind":"pinch","target":{"x":1,"y":2},"direction":"down"}`},
		{"pinch_scroll_amount", `{"reference":"O1","kind":"pinch","target":{"x":1,"y":2},"direction":"expand","amount":"page"}`},
		{"pinch_ref", `{"reference":"O1","kind":"pinch","target":{"ref":"n1"},"direction":"expand"}`},
		{"scroll_retired_container", `{"reference":"O1","kind":"scroll","container":{"ref":"n1"},"direction":"down"}`},
		{"tap_retired_container", `{"reference":"O1","kind":"tap","container":{"ref":"n1"}}`},
		{"scroll_foreign_bubble", `{"reference":"O1","kind":"scroll","target":{"ref":"n1"},"direction":"down","bubble":false}`},
		{"scroll_foreign_assume_action", `{"reference":"O1","kind":"scroll","target":{"ref":"n1"},"direction":"down","assume_action":true}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, apiErr := prepareCall(nil, definition, []byte(tc.body)); apiErr == nil {
				t.Fatal("expected admission rejection")
			}
		})
	}
	for _, valid := range []struct {
		name string
		body string
	}{
		{"bubble_false", `{"reference":"O1","kind":"tap","target":{"ref":"n1"},"bubble":false}`},
		{"text_defaults_omitted", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x"}`},
		{"text_auto_submit_false", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":false}`},
		{"text_auto_submit_true", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true}`},
		{"text_submit_enter", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"enter_key"}`},
		{"text_submit_node", `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","auto_submit":true,"submit_ref":"n12"}`},
		{"double_tap_zero", `{"reference":"O1","kind":"double_tap","target":{"x":0,"y":0}}`},
		{"pinch_default_amount", `{"reference":"O1","kind":"pinch","target":{"x":540,"y":1200},"direction":"expand"}`},
		{"pinch_small", `{"reference":"O1","kind":"pinch","target":{"x":540,"y":1200},"direction":"contract","amount":"small"}`},
		{"scroll_target_ref", `{"reference":"O1","kind":"scroll","target":{"ref":"n1"},"direction":"down"}`},
		{"scroll_target_coords", `{"reference":"O1","kind":"scroll","target":{"x":540,"y":1200},"direction":"down","amount":"half"}`},
	} {
		t.Run("valid_"+valid.name, func(t *testing.T) {
			if _, apiErr := prepareCall(nil, definition, []byte(valid.body)); apiErr != nil {
				t.Fatalf("valid operation rejected: %+v", apiErr)
			}
		})
	}
}

// TestActPrepareCallForwardsGestures proves the MCP act path shares the strict
// decoder for both gesture branches and forwards the canonical operation body:
// explicit zero coordinates survive, only admitted members are written, and an
// omitted pinch amount is normalized to normal on the wire.
func TestActPrepareCallForwardsGestures(t *testing.T) {
	cases := []struct {
		name      string
		operation string
		want      []string
		unwanted  []string
	}{
		{
			name:      "double_tap zero coordinates",
			operation: `{"kind":"double_tap","target":{"x":0,"y":0}}`,
			want:      []string{`"kind":"double_tap"`, `"target":{"x":0,"y":0}`},
			unwanted:  []string{`"direction"`, `"amount"`, `"bubble"`},
		},
		{
			name:      "pinch default amount",
			operation: `{"kind":"pinch","target":{"x":540,"y":1200},"direction":"expand"}`,
			want:      []string{`"kind":"pinch"`, `"target":{"x":540,"y":1200}`, `"direction":"expand"`, `"amount":"normal"`},
			unwanted:  []string{`"bubble"`, `"container"`},
		},
		{
			name:      "pinch small",
			operation: `{"kind":"pinch","target":{"x":5,"y":6},"direction":"contract","amount":"small"}`,
			want:      []string{`"direction":"contract"`, `"amount":"small"`},
			unwanted:  []string{`"amount":"normal"`},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newTestDeviceService(t)
			fake.setHandler("act", func(writer http.ResponseWriter, request *http.Request, body string) {
				writeTestJSON(writer, http.StatusOK, `{"operation_id":"P1","outcome":"executed"}`)
			})
			body := []byte(`{"reference":"O1",` + tc.operation[1:])
			call, apiErr := prepareCall(newTestDeviceClient(t, fake), testDefinitionByName(t, "act"), body)
			if apiErr != nil {
				t.Fatalf("admission rejected: %+v", apiErr)
			}
			if _, err := call.run(context.Background(), "P1"); err != nil {
				t.Fatalf("forward act: %v", err)
			}
			requests := fake.requestsFor("act")
			if len(requests) != 1 {
				t.Fatalf("act requests = %d, want 1", len(requests))
			}
			encoded := requests[0].Body
			for _, want := range tc.want {
				if !strings.Contains(encoded, want) {
					t.Fatalf("forwarded body missing %s: %s", want, encoded)
				}
			}
			for _, unwanted := range tc.unwanted {
				if strings.Contains(encoded, unwanted) {
					t.Fatalf("forwarded body kept %s: %s", unwanted, encoded)
				}
			}
		})
	}
}
