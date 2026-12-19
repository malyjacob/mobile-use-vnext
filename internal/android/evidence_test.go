package android

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

func TestEvidenceCaptureExactParserInputAndFallback(t *testing.T) {
	for _, fallback := range []bool{false, true} {
		t.Run(map[bool]string{false: "hierarchy", true: "legacy_rpc"}[fallback], func(t *testing.T) {
			d, ctx := newStubDeviceWithContext(t, "capture")
			calls := 0
			xml := []byte(captureXML)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/hierarchy" {
					if r.URL.Query().Get("compressed") != "0" || r.URL.Query().Get("max_depth") != "50" {
						t.Errorf("unexpected GET policy")
					}
				} else if fallback {
					body, _ := io.ReadAll(r.Body)
					if !bytes.Contains(body, []byte(`"params":[false,50]`)) {
						t.Errorf("unexpected RPC policy")
					}
				}
				if fallback && r.URL.Path == "/hierarchy" {
					w.WriteHeader(404)
					return
				}
				calls++
				if fallback {
					io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":`+quoteJSON(string(xml))+`}`)
				} else {
					w.Write(xml)
				}
			}))
			defer server.Close()
			d.testBase = server.URL
			cap, sidecar, err := d.CaptureWithEvidence(ctx, device.Display{ID: 0, Width: 1080, Height: 2400})
			if err != nil || calls != 1 || !bytes.Equal(sidecar.XML, xml) || sidecar.Source != map[bool]string{false: "hierarchy", true: "legacy_rpc"}[fallback] || sidecar.Compressed || sidecar.MaxDepth != 50 {
				t.Fatalf("same-frame evidence mismatch: %v", err)
			}
			if len(cap.Nodes) == 0 {
				t.Fatal("missing parsed nodes")
			}
			ordinary, err := d.Capture(ctx, cap.Display)
			if err != nil || !reflect.DeepEqual(cap.Nodes, ordinary.Nodes) {
				t.Fatal("diagnostic capture changed parser semantics")
			}
		})
	}
}

func TestEvidenceCaptureXMLBoundary(t *testing.T) {
	for _, extra := range []int{0, 1} {
		t.Run(map[int]string{0: "exact", 1: "over"}[extra], func(t *testing.T) {
			d, ctx := newStubDeviceWithContext(t, "capture")
			prefix, suffix := []byte("<hierarchy><!--"), []byte("--></hierarchy>")
			xml := append(prefix, bytes.Repeat([]byte("x"), device.EvidenceXMLLimit+extra-len(prefix)-len(suffix))...)
			xml = append(xml, suffix...)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(xml) }))
			defer server.Close()
			d.testBase = server.URL
			cap, sidecar, err := d.CaptureWithEvidence(ctx, device.Display{ID: 0, Width: 1080, Height: 2400})
			if err != nil || len(cap.Nodes) == 0 {
				t.Fatalf("ordinary acquisition failed: %v", err)
			}
			if extra == 0 {
				if !bytes.Equal(xml, sidecar.XML) || sidecar.XMLOverLimit {
					t.Fatal("exact XML budget rejected")
				}
			} else if sidecar.XML != nil || !sidecar.XMLOverLimit {
				t.Fatal("oversize XML retained")
			}
		})
	}
}
