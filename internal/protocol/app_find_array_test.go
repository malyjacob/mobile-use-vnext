package protocol

import (
	"strings"
	"testing"
)

func TestAppFindQueryBodyLimit(t *testing.T) {
	// Seven full terms and one shorter term leave room for JSON framing.
	const limit = 8 * 1024
	head := `{"kind":"find","query":[` + strings.Repeat(`"`+strings.Repeat("😀", 256)+`",`, 7) + `"`
	tail := `"]}`
	remaining := limit - len(head) - len(tail)
	body := head + strings.Repeat("😀", remaining/4) + strings.Repeat("x", remaining%4) + tail
	req, err := DecodeApp([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	if encoded, err := req.Encode(); err != nil || string(encoded) != body {
		t.Fatalf("8 KiB round trip: %d bytes, %v", len(encoded), err)
	}
	if _, err := DecodeApp([]byte(body + " ")); err == nil || err.Code != CodeInvalidRequest {
		t.Fatal("accepted 8 KiB plus one byte")
	}
	req.QueryTerms[7] += "x"
	if _, err := req.Encode(); err == nil {
		t.Fatal("encoded oversized request")
	}
}

func TestAppFindQueryWire(t *testing.T) {
	const prefix = `{"kind":"find","query":`
	long := strings.Repeat("😀", 256)
	for _, body := range []string{
		`{"kind":"find"}`, prefix + `""}`, prefix + `" "}`, prefix + `[" 微信 ","微信","微信"]}`,
		prefix + `["` + long + `"]}`, prefix + `[` + strings.Repeat(`"x",`, 15) + `"x"]}`,
	} {
		req, err := DecodeApp([]byte(body))
		if err != nil {
			t.Errorf("valid query rejected: %v", err)
			continue
		}
		if got, err := req.Encode(); err != nil || string(got) != body {
			t.Errorf("round trip = %s, %v, want %s", got, err, body)
		}
	}
	for _, query := range []string{
		`[]`, `[""]`, `["x","\t\u3000"]`, `null`, `["x",null]`, `["x",1]`, `[false]`,
		`[["x"]]`, `[{}]`, `["x"],"query":"y"`, `["` + long + `x"]`,
		`[` + strings.Repeat(`"x",`, 16) + `"x"]`, `[` + strings.Repeat(`"`+long+`",`, 8) + `"x"]`,
	} {
		if req, err := DecodeApp([]byte(prefix + query + "}")); req != nil || err == nil || err.HTTPStatus != 422 || err.Code != CodeInvalidRequest {
			t.Errorf("invalid query accepted or wrong error: %v", err)
		}
	}
	for _, kind := range AppKinds {
		if kind == AppKindFind {
			continue
		}
		body := `{"kind":"` + kind + `","reference":"O1","target":{"app":"com.example"},"query":["x"]}`
		if _, err := DecodeApp([]byte(body)); err == nil || err.Code != CodeInvalidRequest {
			t.Errorf("%s accepted array", kind)
		}
	}
}
