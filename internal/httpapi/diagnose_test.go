package httpapi

import (
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDiagnoseContract(t *testing.T) {
	s := newPrimaryHTTPServer(t, &snapHTTPDevice{deliveryDevice: &deliveryDevice{}}, compactHTTPDiffer{})
	defer s.engine.Shutdown(t.Context())
	for _, version := range []string{"75", protocol.ContractVersion} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/diagnose", strings.NewReader("{}"))
		r.Header.Set("Authorization", "Bearer "+appTestToken)
		r.Header.Set(ContractHeader, version)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		result := decodeAppResult(t, w)
		if version != protocol.ContractVersion {
			if w.Code != 409 || result.Error == nil || result.Error.Code != "contract_mismatch" {
				t.Fatalf("old contract accepted: %d", w.Code)
			}
			continue
		}
		d := result.Diagnosis
		if w.Code != 200 || d == nil || d.Coverage != "own_records" || d.Issues == nil || d.HistoricalIssues != nil || d.Truncated {
			t.Fatalf("unexpected response %d %+v", w.Code, d)
		}
	}
}
