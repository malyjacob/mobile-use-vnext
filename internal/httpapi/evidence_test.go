package httpapi

import (
	"github.com/malyjacob/mobile-use-vnext/internal/engine"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEvidenceStrictAdmission(t *testing.T) {
	for _, body := range []string{
		`{"kind":"status","kind":"status"}`, `{"Kind":"status"}`, `{"kind":null}`,
		`{"kind":"status"}{}`, `{"kind":"status","reference":"O1"}`,
		`{"kind":"capture","reference":"O1"}`, `{"kind":"capture","reference":"O1","expected_generation":null}`,
		`{"kind":"capture","reference":"O1","expected_generation":"1"}`,
		`{"kind":"capture","reference":"O1","expected_generation":1.5}`,
		`{"kind":"discard","reference":"P1"}`, `{"kind":"discard","reference":"O1","expected_generation":1}`,
		`{"kind":"capture","reference":"O1","expected_generation":-1}`, `null`, `[]`,
	} {
		if _, err := decodeEvidence([]byte(body), false); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
	for _, body := range []string{`{"kind":"status"}`, `{"kind":"capture","reference":"O1","expected_generation":1}`, `{"kind":"discard","reference":"P1","expected_generation":1}`, `{"kind":"discard","reference":"O1"}`} {
		if _, err := decodeEvidence([]byte(body), false); err != nil {
			t.Fatalf("rejected %s", body)
		}
	}
	if _, err := decodeEvidence([]byte(`{"reference":"O1"}`), true); err != nil {
		t.Fatal(err)
	}
	if _, err := decodeEvidence([]byte(`{"reference":"P1"}`), true); err == nil {
		t.Fatal("P export accepted")
	}
}

func TestEvidenceRouteGateAndIdentity(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		cfg := engine.DefaultConfig("instance-test", "agent")
		cfg.MaintenanceEvidence = enabled
		eng := engine.New(cfg, nil, &deliveryDevice{}, deliveryStore{}, nil, nil)
		srv := New(Config{AgentName: "agent", AgentToken: appTestToken, ServiceInstanceID: "instance-test"}, eng, nil)
		for _, check := range []struct {
			auth, version, instance string
			want                    int
		}{
			{"", "1", "instance-test", 401},
			{appTestToken, "2", "instance-test", 409},
			{appTestToken, "1", "old-instance", 409},
			{appTestToken, "1", "instance-test", 200},
		} {
			req := httptest.NewRequest("POST", "/maintenance/evidence", strings.NewReader(`{"kind":"status"}`))
			req.Header.Set("Authorization", "Bearer "+check.auth)
			req.Header.Set(ContractHeader, protocol.ContractVersion)
			req.Header.Set(EvidenceVersionHeader, check.version)
			req.Header.Set(EvidenceInstanceHeader, check.instance)
			w := httptest.NewRecorder()
			srv.Handler().ServeHTTP(w, req)
			want := check.want
			if !enabled {
				want = 404
			}
			if w.Code != want {
				t.Fatalf("enabled=%v status=%d want=%d", enabled, w.Code, want)
			}
		}
	}
}
