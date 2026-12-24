package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestCompactButtonAndInspectHTTP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, _ := newSnapHTTPServer(t)
		defer s.engine.Shutdown(t.Context())
		request := httptest.NewRequest(http.MethodPost, "/api/start", strings.NewReader("{}"))
		request.Header.Set("Authorization", "Bearer "+appTestToken)
		request.Header.Set(OperationHeader, "Pstart")
		request.Header.Set(ContractHeader, "63")
		old := httptest.NewRecorder()
		s.Handler().ServeHTTP(old, request)
		if r := decodeAppResult(t, old); old.Code != http.StatusConflict || r.Error == nil || r.Error.Code != protocol.CodeContractMismatch {
			t.Fatal("old compact contract was not rejected")
		}

		w := doAppRequest(t, s, http.MethodPost, "/api/start", "{}", true)
		o := decodeAppResult(t, w).Observation
		if w.Code != http.StatusOK || o == nil || o.Tree == nil || o.Tree.Full == nil {
			t.Fatalf("start without a full tree, HTTP %d", w.Code)
		}
		root := o.Tree.Full.Root
		if root.Bounds.Kind != protocol.GeometryKnown || len(root.Children) != 1 {
			t.Fatal("expected a screen rectangle and one control")
		}
		button := root.Children[0]
		if button.Role != protocol.RoleButton || button.Bounds.Kind != protocol.GeometryHidden || strings.Count(w.Body.String(), `"bounds":`) != 1 {
			t.Fatal("compact must omit the button's known rectangle")
		}
		body := fmt.Sprintf(`{"reference":%q,"node":%q}`, o.ID, button.Ref)
		detail := doAppRequest(t, s, http.MethodPost, "/api/inspect", body, true)
		view := decodeAppResult(t, detail).Inspection
		want := protocol.KnownBounds(protocol.Bounds{Left: 20, Top: 30, Right: 110, Bottom: 60})
		if detail.Code != http.StatusOK || view == nil || view.Root == nil || !view.Root.Bounds.Equal(want) {
			t.Fatal("detailed view lost the button rectangle")
		}
	})
}
