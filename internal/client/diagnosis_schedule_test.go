package client

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestClientReadSchedule(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/status":
			writeResponse(w, 200, `{"operation_id":"P1","operation_state":"running","phase":"queued"}`)
		case "/api/diagnose":
			writeResponse(w, 200, `{"diagnosis":{"summary":"s","coverage":"original_record","operation_id":"P1","issues":[],"truncated":false,"schedule":[{"operation_id":"P1","tool":"app.find","cache_hit":false,"queue_depth":1,"wait_ms":0,"enqueue_seq":1}]}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := newTestClient(t, server.URL)
	status, err := c.Status(t.Context(), "P1")
	if err != nil || status.Result.Phase != "queued" || status.Result.OperationState != "running" {
		t.Fatalf("queued status: %v %v", status, err)
	}
	d, err := c.Diagnose(t.Context(), &protocol.DiagnoseRequest{Reference: "P1", HasRef: true})
	if err != nil || len(d.Result.Diagnosis.Schedule) != 1 || *d.Result.Diagnosis.Schedule[0].CacheHit {
		t.Fatalf("diagnosis: %v %v", d, err)
	}
	for _, reason := range []string{"queue_full", "queue_timeout"} {
		t.Run(reason, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeResponse(w, 409, `{"operation_id":"P1","error":{"code":"device_busy","message":"busy","details":{"reason":"`+reason+`"}}}`)
			}))
			defer s.Close()
			res, err := newTestClient(t, s.URL).Snap(t.Context(), &protocol.SnapRequest{Reference: "O1"}, WithOperationID("P1"))
			ce := requireClientError(t, err)
			if ce.HTTPStatus != 409 || ce.Code != protocol.CodeDeviceBusy || ce.Transport || ce.Result.Error.Details["reason"] != reason || res.Result.Error.Details["reason"] != reason || res.Result.Outcome != "" {
				t.Fatalf("busy: %+v", ce)
			}
		})
	}
}

func TestClientDiagnosisHistory(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeResponse(w, 200, `{"diagnosis":{"summary":"own","coverage":"own_records","issues":[],"historical_issues":[{"phase":"cleanup","code":"retired_cleanup_dropped"}],"truncated":false}}`)
	}))
	defer s.Close()
	res, err := newTestClient(t, s.URL).Diagnose(t.Context(), &protocol.DiagnoseRequest{})
	if err != nil {
		t.Fatal(err)
	}
	d := res.Result.Diagnosis
	if len(d.Issues) != 0 || len(d.HistoricalIssues) != 1 || d.HistoricalIssues[0].Code != "retired_cleanup_dropped" || d.Truncated {
		t.Fatalf("unexpected diagnosis: %+v", d)
	}
}
