package protocol

import (
	"strings"
	"testing"
)

func TestControlSyncInstallWire(t *testing.T) {
	response := &AppSyncResponse{}
	data, err := JSON(response)
	if err != nil || strings.Contains(string(data), `"install"`) {
		t.Fatalf("empty beat: %s %v", data, err)
	}
	const prefix = `{"install":{"service_instance_id":"12345678-1234-4234-8234-12345678abcd","seq":9223372036854775807,"action":"prepare"}}`
	request, apiErr := DecodeAppSync([]byte(prefix))
	if apiErr != nil || request.Install == nil || request.Install.Seq != 9223372036854775807 ||
		request.Install.Action != "prepare" || request.Install.ServiceInstanceID != "12345678-1234-4234-8234-12345678abcd" {
		t.Fatalf("decoded request: %+v %v", request, apiErr)
	}
	for _, state := range []string{"held", "released", "refused"} {
		response.Install = &AppInstallAck{Seq: request.Install.Seq, State: state}
		data, err := JSON(response)
		if err != nil || !strings.Contains(string(data), `"install":{"seq":9223372036854775807,"state":"`+state+`"}`) {
			t.Fatalf("%s acknowledgement: %s %v", state, data, err)
		}
	}
	for _, ack := range []*AppInstallAck{{Seq: 0, State: "refused"}, {Seq: 1, State: "unknown"}} {
		response.Install = ack
		if _, err := JSON(response); err == nil {
			t.Fatalf("invalid acknowledgement: %+v", ack)
		}
	}
}

func TestDecodeAppSyncInstall(t *testing.T) {
	const id = "12345678-1234-4234-8234-12345678abcd"
	const valid = `{"install":{"service_instance_id":"` + id + `","seq":1,"action":"prepare"}}`
	for _, body := range []string{
		`{}`, valid, strings.Replace(valid, "prepare", "release", 1),
		strings.Replace(valid, `"seq":1`, `"seq":9223372036854775807`, 1),
	} {
		if _, err := DecodeAppSync([]byte(body)); err != nil {
			t.Fatalf("valid install rejected: %s: %v", body, err)
		}
	}
	invalid := []string{
		`{"install":null}`, `{"install":false}`, `{"install":[]}`, `{"install":{}}`,
		`{"install":{},` + valid[1:], valid + ` {}`,
		strings.Replace(valid, "install", "Install", 1),
		strings.Replace(valid, id, strings.ToUpper(id), 1),
		strings.Replace(valid, id, "wrong", 1),
		strings.Replace(valid, "action", "Action", 1),
		strings.Replace(valid, "prepare", "cancel", 1),
		strings.Replace(valid, `"seq":1`, `"seq":1,"seq":2`, 1),
		strings.Replace(valid, `"seq":1`, `"seq":1,"extra":true`, 1),
		strings.Replace(valid, `"service_instance_id":"`+id+`",`, "", 1),
		strings.Replace(valid, `"seq":1,`, "", 1),
		strings.Replace(valid, `,"action":"prepare"`, "", 1),
		strings.Replace(valid, `"`+id+`"`, "null", 1),
		strings.Replace(valid, `"prepare"`, "null", 1),
	}
	for _, value := range []string{"null", "0", "-1", "1.0", "1e0", "9223372036854775808", "true", `"1"`} {
		invalid = append(invalid, strings.Replace(valid, `"seq":1`, `"seq":`+value, 1))
	}
	for _, body := range invalid {
		if _, err := DecodeAppSync([]byte(body)); err == nil || err.HTTPStatus != 422 || err.Code != CodeInvalidRequest {
			t.Errorf("want 422 invalid_request for %s, got %v", body, err)
		}
	}
}
