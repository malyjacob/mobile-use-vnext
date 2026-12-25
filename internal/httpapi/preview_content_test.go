package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestControlPreviewContent(t *testing.T) {
	srv, logger, _ := newLoggedTestServer(t, "")
	defer logger.Close()
	srv.engine = newControlSyncTestEngine(t)
	const instance = `"app_instance_id":"11111111-1111-4111-8111-111111111111"`
	const body = `{` + instance + `,"selected_mode":"virtual","mode_generation":"22222222-2222-4222-8222-222222222222","display":{"display_id":7,"width":1080,"height":2400,"rotation":0,"density_dpi":420,"generation":"33333333-3333-4333-8333-333333333333"},"contract_version":"` + protocol.ContractVersion + `"`
	check := func(route, data string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/control/"+route, strings.NewReader(data))
		req.Header.Set("Authorization", "Bearer control-secret")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != want || strings.Contains(rec.Body.String(), `"preview_content"`) {
			t.Fatalf("%s without matching virtual session: %d %s", route, rec.Code, rec.Body)
		}
	}
	check("sync", body+`,"preview_frame_ms":13}`, 422)
	check("sync", body+`,"preview_visible_since_ms":null}`, 422)
	check("sync", body+`,"preview_visible_since_ms":12,"preview_frame_ms":13}`, 200)
	check("sync", strings.Replace(body, `"contract_version":"`+protocol.ContractVersion+`"`, `"contract_version":"old"`, 1)+`}`, 409)
	check("stop", `{`+instance+`,"contract_version":"old","stop_seq":1,"reason":"user_stop"}`, 200)
}
