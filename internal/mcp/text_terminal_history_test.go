package mcp

import (
	"net/http"
	"testing"
)

func TestTextTerminalQueries(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("status", func(w http.ResponseWriter, _ *http.Request, _ string) {
		writeTestJSON(w, 409, `{"operation_id":"P7000_106","operation_state":"finished","outcome":"partial","phase":"partial","text_input":{"write":"executed","submit":"not_executed"},"warnings":[{"code":"text_readback_mismatch","stage":"verify","reason":"suspected_decorated_prefix","expected_len":3,"actual_len":10}],"error":{"code":"text_submit_not_executed","message":"submit skipped","details":{"stage":"verify","reason":"readback_mismatch"}}}`)
	})
	fake.setHandler("diagnose", func(w http.ResponseWriter, _ *http.Request, _ string) {
		writeTestJSON(w, 200, `{"diagnosis":{"summary":"test","issues":[{"phase":"partial","code":"text_submit_not_executed"}],"operation_info":{"tool":"act","action":"text","state":"finished"},"coverage":"original_record","truncated":false,"operation":"P7000_106","outcome":"partial"}}`)
	})
	session := connectTestInMemory(t, newTestMCPServer(t, fake))
	for _, tool := range []string{"status", "diagnose"} {
		r := callTestTool(t, session, tool, map[string]any{"reference": "P7000_106"})
		calls := fake.requestsFor(tool)
		if len(calls) != 1 || calls[0].Body != `{"reference":"P7000_106"}` {
			t.Fatalf("%s query mismatch", tool)
		}
		text := testTextContent(t, r)
		for _, fragment := range []string{"op=P7000_106", "outcome=partial", "text_submit_not_executed"} {
			requireTestContains(t, text, fragment)
		}
		if tool == "status" {
			for _, fragment := range []string{"text_readback_mismatch", "suspected_decorated_prefix", "readback_mismatch", "submit=not_executed"} {
				requireTestContains(t, text, fragment)
			}
		}
	}
}
