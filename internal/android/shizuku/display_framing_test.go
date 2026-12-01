package shizuku

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"
)

func TestBridgePrepareDisplayFraming(t *testing.T) {
	request := Request{
		Kind: KindPrepareDisplay, TimeoutMS: 15_000,
		AppInstance:   "11111111-1111-4111-8111-111111111111",
		CreateCommand: "22222222-2222-4222-8222-222222222222",
	}
	if err := validateRequest(request, nil); err != nil {
		t.Fatalf("validate prepare: %v", err)
	}
	for name, mutate := range map[string]func(*Request){
		"unknown kind":           func(r *Request) { r.Kind = "unknown" },
		"over timeout limit":     func(r *Request) { r.TimeoutMS++ },
		"invalid App instance":   func(r *Request) { r.AppInstance = "invalid" },
		"missing create command": func(r *Request) { r.CreateCommand = "" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := request
			mutate(&bad)
			if err := validateRequest(bad, nil); CodeOf(err) != CodeInvalidArgument {
				t.Fatalf("validation: %v", err)
			}
		})
	}
	for _, req := range []Request{request, {Kind: KindCommand, Command: "id"}, {Kind: KindScreenshot, SFID: "42"}} {
		t.Run(req.Kind, func(t *testing.T) {
			writer, reader := net.Pipe()
			defer reader.Close()
			deadline := time.Now().Add(2 * time.Second)
			_ = writer.SetDeadline(deadline)
			_ = reader.SetDeadline(deadline)
			written := make(chan error, 1)
			go func() {
				defer writer.Close()
				_, err := writeRequest(writer, req, nil, 3, 7)
				written <- err
			}()
			frame, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			if err := <-written; err != nil {
				t.Fatal(err)
			}
			if len(frame) < 4 || int(binary.BigEndian.Uint32(frame[:4])) != len(frame)-4 {
				t.Fatal("invalid request frame length")
			}
			var fields map[string]any
			if err := json.Unmarshal(frame[4:], &fields); err != nil {
				t.Fatal(err)
			}
			if fields["kind"] != req.Kind || fields["timeout_ms"] != float64(req.TimeoutMS) ||
				fields["app_instance"] != req.AppInstance || fields["create_command"] != req.CreateCommand ||
				fields["generation"] != float64(3) || fields["request_id"] != float64(7) {
				t.Fatal("request frame lost one or more wire fields")
			}
		})
	}
}
