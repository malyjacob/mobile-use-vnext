package protocol

import "testing"

func TestDiagnoseDetailRequest(t *testing.T) {
	for _, body := range []string{`{}`, `{"detail":false}`, `{"detail":true}`, `{"reference":"P3439_285","detail":true}`, `{"reference":"O8467_353","detail":true}`} {
		r, e := DecodeDiagnose([]byte(body))
		if e != nil {
			t.Errorf("reject %s", body)
			continue
		}
		b, err := r.Encode()
		if body == `{"detail":false}` {
			body = "{}"
		}
		if err != nil || string(b) != body {
			t.Errorf("got %s want %s", b, body)
		}
	}
	for _, body := range []string{`{"detail":null}`, `{"detail":1}`, `{"detail":"true"}`, `{"Detail":true}`, `{"detail":true,"detail":false}`, `{"detail":true}{}`, `{"reference":"X"}`, `{"extra":false}`} {
		if _, e := DecodeDiagnose([]byte(body)); e == nil {
			t.Errorf("accepted %s", body)
		}
	}
}
