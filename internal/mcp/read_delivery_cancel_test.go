package mcp

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"
)

// The service may be waiting for work or delivery capacity. Returning a local
// cancellation alone would leave the P queued until its deadline.
func TestReadCancellationReachesService(t *testing.T) {
	for _, tc := range []struct{ name, tool, body string }{
		{"find", "app", `{"kind":"find"}`},
		{"list", "app", `{"kind":"list","reference":"O1"}`},
		{"snap", "snap", `{"reference":"O1"}`},
		{"watch", "watch", `{"reference":"O1"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newTestDeviceService(t)
			cancelled := make(chan struct{}, 1)
			fake.setHandler(tc.tool, func(_ http.ResponseWriter, r *http.Request, _ string) {
				select {
				case <-r.Context().Done():
					cancelled <- struct{}{}
				case <-fake.stop:
				}
			})
			a := &adapter{client: newTestDeviceClient(t, fake), logger: slog.New(slog.DiscardHandler)}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			def := testDefinitionByName(t, tc.tool)
			done := make(chan *execution, 1)
			go func() { done <- a.run(ctx, def, []byte(tc.body)) }()
			req := fake.waitFor(t, tc.tool, 1, mcpTestTimeout)[0]
			cancel()
			select {
			case <-cancelled:
			case <-time.After(mcpTestTimeout):
				t.Fatal("downstream HTTP request still active")
			}
			select {
			case result := <-done:
				if !result.cancelled || req.OperationID == "" || result.result.OperationID != req.OperationID || fake.requestCount("end") != 0 {
					t.Fatal("read cancellation lost its P or sent end")
				}
			case <-time.After(mcpTestTimeout):
				t.Fatal("MCP call still active")
			}
		})
	}
}
