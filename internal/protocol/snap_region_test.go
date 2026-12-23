package protocol

import (
	"encoding/json/v2"
	"testing"
)

func TestSnapSelectors(t *testing.T) {
	for _, body := range []string{
		`{"reference":"O1"}`, `{"reference":"P2"}`,
		`{"reference":"O1","node":"n20"}`, `{"reference":"O1","node":"n1","strict":false}`, `{"reference":"O1","node":"n1","strict":true}`,
		`{"reference":"O1","region":[-1,0,0,1]}`, `{"reference":"O1","region":[2,0,1,1]}`,
		`{"reference":"P1","region":"middle"}`, `{"reference":"O1","region":"top"}`, `{"reference":"O1","region":"bottom"}`,
	} {
		req, err := DecodeSnap([]byte(body))
		if err != nil {
			t.Errorf("decode %s: %v", body, err)
			continue
		}
		out, e := req.Encode()
		if e != nil || string(out) != body {
			t.Errorf("roundtrip %s: %s %v", body, out, e)
		}
	}
	for _, extra := range []string{
		`"node":null`, `"node":""`, `"node":"n0"`, `"node":"n01"`, `"node":"N1"`, `"node":"n1","region":"top"`,
		`"node":"n1","strict":null`, `"node":"n1","strict":0`, `"strict":false`, `"strict":true`, `"node":"n2","node":"n1"`, `"Node":"n1"`,
		`"region":null`, `"region":""`, `"region":"Top"`, `"region":"n1"`, `"region":{}`, `"region":[0,0,1]`, `"region":[0,0,1,1,1]`,
		`"region":[null,0,1,1]`, `"region":["0",0,1,1]`, `"region":[0.0,0,1,1]`, `"region":[0,0,1e0,1]`, `"region":[0,0,9223372036854775808,1]`,
		`"region":"top","strict":false`, `"region":"top"} {` + `"x":1`,
	} {
		if _, e := DecodeSnap([]byte(`{"reference":"O1",` + extra + `}`)); e == nil || e.Code != CodeInvalidRequest {
			t.Errorf("accepted %s", extra)
		}
	}
	for _, body := range []string{`{"reference":"P1","node":"n2"}`, `{"reference":"P1","region":[0,0,1,1]}`} {
		if _, e := DecodeSnap([]byte(body)); e == nil {
			t.Error(body)
		}
	}
}
func TestSnapCropWire(t *testing.T) {
	for _, crop := range []string{"null", "[]", "[0,0,0,3]", "[null,0,1,1]", "[0,0,5,4]", "[-1,0,1,1]", "[0,0,1.0,2]", "[0,0,1,1e0]"} {
		var r Result
		if json.Unmarshal([]byte(`{"image":{"read_only":true,"screen":{"width":4,"height":4,"rotation":0},"crop":`+crop+`}}`), &r) == nil {
			t.Error(crop)
		}
	}
}

func TestSnapPresetBounds(t *testing.T) {
	for h := 1; h <= 4097; h++ {
		for _, w := range []int{1, 93, 2400} {
			for name, want := range map[string]Bounds{"top": {0, 0, w, (4*h + 9) / 10}, "middle": {0, 3 * h / 10, w, (7*h + 9) / 10}, "bottom": {0, 6 * h / 10, w, h}} {
				b := SnapRegion{Preset: name}.BoundsFor(w, h)
				if b != want || !b.InScreen(w, h) {
					t.Fatal(name, w, h, b, want)
				}
			}
		}
	}
}
