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
	target.Source, target.WindowID = fixtureSource, 2
	return target
}

func sourceReply() map[string]any {
	return map[string]any{
		"candidateCount": 1, "value": " live ", "issued": false, "accepted": false,
		"source": fixtureSource, "window": 2, "hintMatchesText": false, "focused": true,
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
		if req.Method == "setSourceText" {
			m["issued"], m["accepted"] = true, true
			m["value"], m["hintMatchesText"], m["focused"] = "", true, false
		}
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": m})
	}))
	defer server.Close()
	d := rpcDevice(t, server)
	target := sourceFixture()
	ctx := generationContext()
	check := func(method string, extra ...any) {
		t.Helper()
		req := receiveTextRPC(t, requests).request
		if req.Method != method || len(req.Params) != 10+len(extra) {
			t.Fatal("unexpected source method or arity")
		}
		requireTextArguments(t, req.Params[:8], target, nil)
		if !reflect.DeepEqual(req.Params[8:], append([]any{fixtureSource, float64(2)}, extra...)) {
			t.Fatal("incorrect source argument order")
		}
	}
	const input = " \U0001f642 "
	written, err := d.SetTextOnDisplay(ctx, target, input)
	if err != nil || !written.Accepted || !written.Issued || written.Receipt != device.DispatchTerminated {
		t.Fatalf("set: %v", err)
	}
	if written.Value == nil || *written.Value != "" || !written.HintMatchesText || written.Focused {
		t.Fatalf("set sample = %+v", written)
	}
	check("setSourceText", input)
	read, err := d.GetTextOnDisplay(ctx, target)
	if err != nil || read.Value == nil || *read.Value != " live " || read.Issued || read.Accepted ||
		read.HintMatchesText || !read.Focused {
		t.Fatalf("read: %+v %v", read, err)
	}
	check("getSourceText")
}

func TestSourceTextHintSnapshot(t *testing.T) {
	m := sourceReply()
	m["issued"], m["accepted"], m["value"] = true, true, ""
	const key = "textBeforeWhenShowingHint"
	for _, value := range []string{"private-sentinel ", " ", strings.Repeat("😀", 4096)} {
		m[key] = value
		got, err := decodeTextResult(m, sourceFixture(), setSourceText)
		if err != nil || got.TextBeforeWhenShowingHint == nil || *got.TextBeforeWhenShowingHint != value ||
			got.Value == nil || *got.Value != "" {
			t.Fatal("valid set snapshot was lost or changed")
		}
		raw, err := json.Marshal(got)
		if err != nil || strings.Contains(string(raw), "private-sentinel") || strings.Contains(string(raw), "TextBefore") {
			t.Fatal("private snapshot serialized")
		}
	}
	for _, bad := range []map[string]any{
		{key: nil}, {key: ""}, {key: 1}, {key: false}, {key: string([]byte{0xff})},
		{key: strings.Repeat("a", 4097)}, {key: strings.Repeat("😀", 4097)},
		{"extra": true}, {"hintMatchesText": nil}, {"value": nil, "focused": false},
		{"accepted": false}, {"issued": false}, {"candidateCount": 0}, {"candidateCount": 2},
	} {
		invalid := maps.Clone(m)
		maps.Copy(invalid, bad)
		if _, err := decodeTextResult(invalid, sourceFixture(), setSourceText); !errors.Is(err, device.ErrTextResultInvalid) {
			t.Error("invalid snapshot accepted")
		}
	}
	for field := range sourceReply() {
		invalid := maps.Clone(m)
		delete(invalid, field)
		invalid["other"] = true
		if _, err := decodeTextResult(invalid, sourceFixture(), setSourceText); !errors.Is(err, device.ErrTextResultInvalid) {
			t.Errorf("missing base field %s", field)
		}
	}
	delete(m, key)
	if r, err := decodeTextResult(m, sourceFixture(), setSourceText); err != nil || r.TextBeforeWhenShowingHint != nil {
		t.Fatal("eight-member set reply must stay valid")
	}
	m["TextBeforeWhenShowingHint"] = "x"
	if _, err := decodeTextResult(m, sourceFixture(), setSourceText); !errors.Is(err, device.ErrTextResultInvalid) {
		t.Fatal("case variant accepted")
	}
	read := sourceReply()
	read[key] = "x"
	if _, err := decodeTextResult(read, sourceFixture(), getSourceText); !errors.Is(err, device.ErrTextResultInvalid) {
		t.Fatal("snapshot accepted on get")
	}
	for _, method := range []string{"getTextOnDisplay", "setTextOnDisplay"} {
		legacy := map[string]any{"candidateCount": 1, "value": "x", key: "x"}
		if method == "setTextOnDisplay" {
			legacy["issued"], legacy["accepted"] = true, true
		}
		if _, err := decodeTextResult(legacy, textTargetFixture(), method); !errors.Is(err, device.ErrTextResultInvalid) {
			t.Fatal("snapshot accepted on legacy reply")
		}
	}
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
		{"extra": false}, {"source": fixtureSource + "1"}, {"window": 3},
		{"issued": true}, {"accepted": true}, {"candidateCount": 2}, {"value": false},
		{"hintMatchesText": "true"}, {"focused": 1}, {"candidateCount": 1, "value": nil, "hintMatchesText": true},
		{"candidateCount": 1, "value": nil, "focused": true},
		{"candidateCount": 0, "value": nil, "focused": true},
		{"candidateCount": 2, "value": "x", "hintMatchesText": true},
	} {
		m := maps.Clone(valid)
		maps.Copy(m, bad)
		if _, err := decodeTextResult(m, target, getSourceText); !errors.Is(err, device.ErrTextResultInvalid) {
			t.Errorf("invalid reply accepted: %#v", m)
		}
	}
	for _, changes := range []map[string]any{
		{"candidateCount": 2, "value": nil, "hintMatchesText": false, "focused": false},
		{"candidateCount": 0, "value": nil, "hintMatchesText": false, "focused": false},
		{"candidateCount": 1, "value": nil, "hintMatchesText": false, "focused": false},
	} {
		m := maps.Clone(valid)
		maps.Copy(m, changes)
		if _, err := decodeTextResult(m, target, getSourceText); err != nil {
			t.Error(err)
		}
	}
}

func TestSourceTextRejectsMalformedWire(t *testing.T) {
	for _, fragment := range []string{`"window":2,"window":2`, `"window":2.0`, `"window":2.000000000000000001`, `"Window":2`,
		`"window":2,"textBeforeWhenShowingHint":"x","textBeforeWhenShowingHint":"y"`,
		`"window":2,"textBeforeWhenShowingHint":null`,
		`"window":2,"textBeforeWhenShowingHint":"\ud800"`,
	} {
		m := sourceReply()
		m["issued"], m["accepted"] = true, true
		data, _ := json.Marshal(m)
		payload := strings.Replace(string(data), `"window":2`, fragment, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":`+payload+`}`)
		}))
		d := rpcDevice(t, server)
		result, err := d.SetTextOnDisplay(generationContext(), sourceFixture(), "x")
		server.Close()
		if !errors.Is(err, device.ErrTextResultInvalid) || result.Receipt != device.DispatchUnknown || result.Value != nil {
			t.Errorf("malformed source receipt: %v", err)
		}
	}
}

func TestSourceTextValidationBeforeDispatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid request dispatched")
	}))
	defer server.Close()
	d := rpcDevice(t, server)
	ctx := generationContext()
	for _, method := range []string{"selectSourceText", "closeSourceText"} {
		if _, err := d.rpc(ctx, method, nil, d.timeout); CodeOf(err) != CodeInvalidArgs {
			t.Fatalf("%s RPC permitted", method)
		}
	}
	for _, change := range []func(*device.TextTarget){
		func(x *device.TextTarget) { x.Source = strings.ToUpper(fixtureSource) },
		func(x *device.TextTarget) { x.WindowID = -1 },
	} {
		target := sourceFixture()
		change(&target)
		result, err := d.SetTextOnDisplay(ctx, target, "")
		if CodeOf(err) != CodeInvalidArgs || result.Receipt != device.DispatchNotDispatched {
			t.Fatal("invalid identity not rejected")
		}
	}
}

func TestSourceTextReceiptShapes(t *testing.T) {
	if _, err := decodeTextResult(sourceReply(), textTargetFixture(), "getTextOnDisplay"); !errors.Is(err, device.ErrTextResultInvalid) {
		t.Fatal("source evidence projected onto legacy target")
	}
	m := sourceReply()
	m["candidateCount"], m["value"], m["focused"] = 0, nil, false
	if r, err := decodeTextResult(m, sourceFixture(), setSourceText); err != nil || r.Issued || r.Accepted {
		t.Fatalf("rejected non-unique result: %+v %v", r, err)
	}
	m["issued"] = true
	if _, err := decodeTextResult(m, sourceFixture(), setSourceText); !errors.Is(err, device.ErrTextResultInvalid) {
		t.Fatal("issued without unique candidate")
	}
	m["candidateCount"] = 1
	if r, err := decodeTextResult(m, sourceFixture(), setSourceText); err != nil || !r.Issued || r.Accepted {
		t.Fatalf("rejected negative acknowledgement: %+v %v", r, err)
	}
}
