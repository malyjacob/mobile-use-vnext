package android

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

const fixtureSource = "abcdef01-2345-6789-abcd-0123456789ab:12"
const fixtureWatch = "0123456789abcdef0123456789abcdef"

func TestSourceTextRejectsMalformedXML(t *testing.T) {
	for _, source := range []string{
		"", strings.ToUpper(fixtureSource), fixtureSource[:37] + "0", fixtureSource[:37] + "01",
		fixtureSource + "x", fixtureSource + `" text-source="` + fixtureSource,
		fixtureSource + `" password="true`, fixtureSource + `" window-id="3`,
	} {
		xml := `<node display-id="1" window-id="2" editable="true" bounds="[0,0][1,1]" text-source="` + source + `"/>`
		if _, _, err := parseHierarchy([]byte(xml), 1, 10, 10); CodeOf(err) != CodeHierarchy {
			t.Error("invalid source accepted")
		}
	}
}

func sourceFixture() device.TextTarget {
	target := textTargetFixture()
	target.Source, target.WindowID, target.Watch = fixtureSource, 2, fixtureWatch
	return target
}

func sourceReply() map[string]any {
	return map[string]any{
		"candidateCount": 1, "value": " live ", "issued": false, "accepted": false,
		"source": fixtureSource, "window": 2, "watch": fixtureWatch,
		"start": 3, "end": 3, "seq": 4, "event": "exact", "position": 3, "age": 12,
		"selectable": true, "composing": false, "listening": true, "stable": true, "conflict": false,
	}
}

func TestSourceTextWire(t *testing.T) {
	xml := `<node display-id="1" window-id="2" editable="true" bounds="[0,0][1,1]" text-source="` + fixtureSource + `"/>`
	nodes, _, err := parseHierarchy([]byte(xml), 1, 10, 10)
	if err != nil || len(nodes) != 1 || nodes[0].TextSource != fixtureSource || nodes[0].WindowID != 2 {
		t.Fatal("source not preserved")
	}
	requests := make(chan capturedTextRPC, 6)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		requests <- capturedTextRPC{request: req}
		m := sourceReply()
		var result any = m
		switch req.Method {
		case "closeSourceText":
			result = true
		case "setSourceText", "selectSourceText":
			m["issued"], m["accepted"] = true, true
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
	}))
	defer server.Close()
	d := rpcDevice(t, server)
	target := sourceFixture()
	ctx := generationContext()
	check := func(method string, extra ...any) {
		t.Helper()
		req := receiveTextRPC(t, requests).request
		if req.Method != method || len(req.Params) != 11+len(extra) {
			t.Fatal("unexpected source method or arity")
		}
		requireTextArguments(t, req.Params[:8], target, nil)
		if !reflect.DeepEqual(req.Params[8:], append([]any{fixtureSource, float64(2), fixtureWatch}, extra...)) {
			t.Fatal("incorrect source argument order")
		}
	}
	const input = " \U0001f642 "
	written, err := d.SetTextOnDisplay(ctx, target, input)
	if err != nil || !written.Accepted || !written.Issued || written.Receipt != device.DispatchTerminated {
		t.Fatalf("set: %v", err)
	}
	check("setSourceText", input)
	read, err := d.GetTextOnDisplay(ctx, target)
	want := device.TextEvidence{Start: 3, End: 3, Seq: 4, Event: "exact", Position: 3, Age: 12, Selectable: true, Stable: true, Listening: true}
	if err != nil || read.Evidence == nil || *read.Evidence != want || read.Value == nil || *read.Value != " live " || read.Issued || read.Accepted {
		t.Fatalf("read: %v", err)
	}
	check("getSourceText")
	for _, position := range []int{0, 3} {
		moved, err := d.SelectSourceText(ctx, target, position, position == 0)
		if err != nil || moved.Receipt != device.DispatchTerminated || !moved.Accepted || moved.Evidence == nil {
			t.Fatalf("selection: %v", err)
		}
		check("selectSourceText", float64(position), position == 0)
	}
	if err := d.CloseSourceText(ctx, target); err != nil {
		t.Fatal(err)
	}
	check("closeSourceText")
}

func TestSourceTextEvidence(t *testing.T) {
	target := sourceFixture()
	valid := sourceReply()
	for key := range valid {
		m := maps.Clone(valid)
		delete(m, key)
		if _, err := decodeTextResult(m, target, getSourceText); !errors.Is(err, device.ErrTextResultInvalid) {
			t.Errorf("missing %s accepted", key)
		}
	}
	for _, bad := range []map[string]any{
		{"extra": false}, {"source": fixtureSource + "1"}, {"window": 3}, {"watch": "other"},
		{"issued": true}, {"accepted": true}, {"candidateCount": 0}, {"value": false},
		{"start": -1}, {"end": -2}, {"stable": nil}, {"selectable": 0}, {"listening": false}, {"conflict": "true"},
		{"age": -1}, {"seq": 0}, {"seq": 65}, {"seq": 66}, {"position": -2}, {"event": "unknown"}, {"event": "none"}, {"event": "changed"}, {"event": "lost"},
	} {
		m := maps.Clone(valid)
		maps.Copy(m, bad)
		if _, err := decodeTextResult(m, target, getSourceText); !errors.Is(err, device.ErrTextResultInvalid) {
			t.Error("invalid reply accepted")
		}
	}
	for _, changes := range []map[string]any{
		{"event": "none", "position": -1, "age": -1},
		{"event": "lost", "position": -1, "seq": 65, "listening": false},
		{"event": "changed", "position": -1, "stable": false},
		{"event": "empty", "position": -1}, {"event": "mismatch", "conflict": true},
		{"candidateCount": 2, "value": nil, "start": -1, "end": -1, "seq": 0, "event": "none", "age": -1, "position": -1, "listening": false},
	} {
		m := maps.Clone(valid)
		maps.Copy(m, changes)
		if _, err := decodeTextResult(m, target, getSourceText); err != nil {
			t.Error(err)
		}
	}
}

func TestSourceTextRejectsMalformedWire(t *testing.T) {
	for _, fragment := range []string{`"seq":1,"seq":4`, `"seq":4.0`, `"seq":4.000000000000000001`, `"Seq":4`} {
		m := sourceReply()
		m["issued"] = true
		data, _ := json.Marshal(m)
		payload := strings.Replace(string(data), `"seq":4`, fragment, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":`+payload+`}`)
		}))
		d := rpcDevice(t, server)
		result, err := d.SelectSourceText(generationContext(), sourceFixture(), 0, true)
		server.Close()
		if !errors.Is(err, device.ErrTextResultInvalid) || result.Receipt != device.DispatchUnknown || result.Evidence != nil {
			t.Errorf("malformed selection receipt: %v", err)
		}
	}
}

func TestSourceTextValidationBeforeDispatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequest
		json.NewDecoder(r.Body).Decode(&req)
		if req.Method != "closeSourceText" {
			t.Error("invalid request dispatched")
		}
		io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":false}`)
	}))
	defer server.Close()
	d := rpcDevice(t, server)
	ctx := generationContext()
	if _, err := d.rpc(ctx, "SelectSourceText", nil, d.timeout); CodeOf(err) != CodeInvalidArgs {
		t.Fatal("unknown RPC method permitted")
	}
	for _, change := range []func(*device.TextTarget){
		func(x *device.TextTarget) { x.Source = "" }, func(x *device.TextTarget) { x.Watch = "" },
		func(x *device.TextTarget) { x.WindowID = -1 }, func(x *device.TextTarget) { x.Watch = strings.ToUpper(x.Watch) },
	} {
		target := sourceFixture()
		change(&target)
		result, err := d.SetTextOnDisplay(ctx, target, "")
		if CodeOf(err) != CodeInvalidArgs || result.Receipt != device.DispatchNotDispatched {
			t.Fatal("invalid identity not rejected")
		}
	}
	result, err := d.SelectSourceText(ctx, sourceFixture(), -1, true)
	if CodeOf(err) != CodeInvalidArgs || result.Receipt != device.DispatchNotDispatched {
		t.Fatal("invalid selection not rejected")
	}
	if err := d.CloseSourceText(ctx, sourceFixture()); !errors.Is(err, device.ErrTextResultInvalid) {
		t.Error("false close accepted")
	}
}

func TestSourceTextReceiptShapes(t *testing.T) {
	if _, err := decodeTextResult(sourceReply(), textTargetFixture(), "getTextOnDisplay"); !errors.Is(err, device.ErrTextResultInvalid) {
		t.Fatal("source evidence projected onto legacy target")
	}
	for _, method := range []string{setSourceText, selectSourceText} {
		m := sourceReply()
		m["candidateCount"], m["value"] = 0, nil
		m["event"], m["position"], m["age"], m["seq"], m["listening"] = "none", -1, -1, 0, false
		m["start"], m["end"], m["selectable"] = -1, -1, false
		if r, err := decodeTextResult(m, sourceFixture(), method); err != nil || r.Issued || r.Accepted || r.Evidence == nil {
			t.Fatalf("%s rejected non-unique result", method)
		}
		m["issued"] = true
		if _, err := decodeTextResult(m, sourceFixture(), method); !errors.Is(err, device.ErrTextResultInvalid) {
			t.Fatal("issued without unique candidate")
		}
		m["candidateCount"] = 1
		if r, err := decodeTextResult(m, sourceFixture(), method); err != nil || !r.Issued || r.Accepted {
			t.Fatalf("%s rejected negative acknowledgement", method)
		}
	}
}
