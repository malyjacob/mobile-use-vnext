package shizuku

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

func intPtr(value int) *int {
	return &value
}

func pipeWriteRequest(t *testing.T, req Request, payload []byte, generation device.TransportGeneration, requestID uint64) (wireRequest, []byte) {
	t.Helper()
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	if err := validateRequest(req, reader); err != nil {
		t.Fatalf("validateRequest(%s): %v", req.Kind, err)
	}
	if payload != nil {
		reader = bytes.NewReader(payload)
	}

	writerConn, readerConn := net.Pipe()
	defer readerConn.Close()
	deadline := time.Now().Add(2 * time.Second)
	_ = writerConn.SetDeadline(deadline)
	_ = readerConn.SetDeadline(deadline)

	written := make(chan error, 1)
	go func() {
		defer writerConn.Close()
		attempted, err := writeRequest(writerConn, req, reader, generation, requestID)
		if err == nil && !attempted {
			written <- io.ErrUnexpectedEOF
			return
		}
		written <- err
	}()

	frame, err := io.ReadAll(readerConn)
	if err != nil {
		t.Fatalf("ReadAll(%s): %v", req.Kind, err)
	}
	if err := <-written; err != nil {
		t.Fatalf("writeRequest(%s): %v", req.Kind, err)
	}
	if len(frame) < 4 {
		t.Fatalf("frame too short for %s: %d", req.Kind, len(frame))
	}
	jsonLen := int(binary.BigEndian.Uint32(frame[:4]))
	if jsonLen == 0 || 4+jsonLen > len(frame) {
		t.Fatalf("invalid json frame length %d (total %d)", jsonLen, len(frame))
	}
	var decoded wireRequest
	if err := json.Unmarshal(frame[4:4+jsonLen], &decoded); err != nil {
		t.Fatalf("unmarshal wireRequest(%s): %v", req.Kind, err)
	}
	return decoded, frame[4+jsonLen:]
}

func TestBridgeProposal06TimeoutsAndValidation(t *testing.T) {
	runID := "11111111-1111-4111-8111-111111111111"

	t.Run("timeout limits preserve prepare_display at 15s and raise commands to 30s", func(t *testing.T) {
		validPrepare := Request{
			Kind:          KindPrepareDisplay,
			TimeoutMS:     15_000,
			AppInstance:   runID,
			CreateCommand: "22222222-2222-4222-8222-222222222222",
		}
		if err := validateRequest(validPrepare, nil); err != nil {
			t.Fatalf("prepare_display 15_000 rejected: %v", err)
		}
		overPrepare := validPrepare
		overPrepare.TimeoutMS = 15_001
		if err := validateRequest(overPrepare, nil); CodeOf(err) != CodeInvalidArgument {
			t.Fatalf("prepare_display 15_001 = %v, want %s", err, CodeInvalidArgument)
		}

		for _, tc := range []struct {
			req     Request
			payload io.Reader
			limit   int
		}{
			{req: Request{Kind: KindCommand, Command: "id"}, limit: 30_000},
			{req: Request{Kind: KindScreenshot, SFID: "42"}, limit: 30_000},
			{req: Request{Kind: KindCheckForceStop, Command: "0"}, limit: 30_000},
			{req: Request{Kind: KindShellPrepare, Command: runID, Size: 4}, payload: strings.NewReader("echo"), limit: 30_000},
			{req: Request{Kind: KindShellStart, Command: runID + " 30"}, limit: 30_000},
			{req: Request{Kind: KindShellInspect, Command: runID}, limit: 30_000},
			{req: Request{Kind: KindShellReadOutput, Command: runID}, limit: 30_000},
			{req: Request{Kind: KindShellTerminate, Command: runID + " TERM 123"}, limit: 30_000},
			{req: Request{Kind: KindShellRemove, Command: runID}, limit: 30_000},
			{req: Request{Kind: KindPushArtifact, Command: "applist_dex", Size: 4}, payload: strings.NewReader("dex!"), limit: 60_000},
		} {
			okReq := tc.req
			okReq.TimeoutMS = tc.limit
			if err := validateRequest(okReq, tc.payload); err != nil {
				t.Fatalf("%s at %d ms rejected: %v", okReq.Kind, tc.limit, err)
			}
			badReq := tc.req
			badReq.TimeoutMS = tc.limit + 1
			var badPayload io.Reader
			if tc.payload != nil {
				badPayload = strings.NewReader("1234")
			}
			if err := validateRequest(badReq, badPayload); CodeOf(err) != CodeInvalidArgument {
				t.Fatalf("%s at %d ms = %v, want %s", badReq.Kind, tc.limit+1, err, CodeInvalidArgument)
			}
		}
	})

	t.Run("inline command kinds reject empty, NUL, newlines, size, and payload", func(t *testing.T) {
		for _, kind := range []string{
			KindCheckForceStop,
			KindShellStart,
			KindShellInspect,
			KindShellReadOutput,
			KindShellTerminate,
			KindShellRemove,
		} {
			for name, mut := range map[string]struct {
				req     Request
				payload io.Reader
			}{
				"empty command":   {req: Request{Kind: kind, TimeoutMS: 1000}},
				"nul command":     {req: Request{Kind: kind, TimeoutMS: 1000, Command: "a\x00b"}},
				"newline command": {req: Request{Kind: kind, TimeoutMS: 1000, Command: "a\nb"}},
				"cr command":      {req: Request{Kind: kind, TimeoutMS: 1000, Command: "a\rb"}},
				"nonzero size":    {req: Request{Kind: kind, TimeoutMS: 1000, Command: runID, Size: 1}},
				"nonnil payload":  {req: Request{Kind: kind, TimeoutMS: 1000, Command: runID}, payload: strings.NewReader("x")},
			} {
				if err := validateRequest(mut.req, mut.payload); CodeOf(err) != CodeInvalidArgument {
					t.Fatalf("%s %s = %v, want %s", kind, name, err, CodeInvalidArgument)
				}
			}
		}
	})

	t.Run("push_artifact and shell_prepare bounds", func(t *testing.T) {
		for name, fn := range map[string]func() error{
			"push_artifact bad target": func() error {
				return validateRequest(Request{Kind: KindPushArtifact, Command: "other", Size: 4}, strings.NewReader("data"))
			},
			"push_artifact zero size": func() error {
				return validateRequest(Request{Kind: KindPushArtifact, Command: "applist_dex", Size: 0}, strings.NewReader("data"))
			},
			"push_artifact over maxUpload": func() error {
				return validateRequest(Request{Kind: KindPushArtifact, Command: "shell_runner", Size: maxUpload + 1}, strings.NewReader("data"))
			},
			"push_artifact missing payload": func() error {
				return validateRequest(Request{Kind: KindPushArtifact, Command: "shell_runner", Size: 4}, nil)
			},
			"shell_prepare invalid uuid": func() error {
				return validateRequest(Request{Kind: KindShellPrepare, Command: "not-a-uuid", Size: 4}, strings.NewReader("echo"))
			},
			"shell_prepare zero size": func() error {
				return validateRequest(Request{Kind: KindShellPrepare, Command: runID, Size: 0}, strings.NewReader("echo"))
			},
			"shell_prepare over 64KiB": func() error {
				return validateRequest(Request{Kind: KindShellPrepare, Command: runID, Size: maxShellCommandUpload + 1}, strings.NewReader("echo"))
			},
			"shell_prepare missing payload": func() error {
				return validateRequest(Request{Kind: KindShellPrepare, Command: runID, Size: 4}, nil)
			},
		} {
			if err := fn(); CodeOf(err) != CodeInvalidArgument {
				t.Fatalf("%s = %v, want %s", name, err, CodeInvalidArgument)
			}
		}
	})
}

func TestBridgeProposal06PipeFraming(t *testing.T) {
	runID := "11111111-1111-4111-8111-111111111111"

	t.Run("KindCheckForceStop", func(t *testing.T) {
		wire, extra := pipeWriteRequest(t, Request{
			Kind:      KindCheckForceStop,
			TimeoutMS: 30_000,
			Command:   "0",
		}, nil, 4, 9)
		if wire.Kind != KindCheckForceStop || wire.Command != "0" || wire.TimeoutMS != 30_000 ||
			wire.Generation != 4 || wire.RequestID != 9 || len(extra) != 0 {
			t.Fatalf("unexpected wire request: %+v extra=%d", wire, len(extra))
		}
	})

	t.Run("KindPushArtifact applist_dex and shell_runner", func(t *testing.T) {
		for _, target := range []string{"applist_dex", "shell_runner"} {
			payload := []byte("artifact-bytes-" + target)
			wire, extra := pipeWriteRequest(t, Request{
				Kind:      KindPushArtifact,
				TimeoutMS: 60_000,
				Command:   target,
				Size:      len(payload),
			}, payload, 5, 11)
			if wire.Kind != KindPushArtifact || wire.Command != target || wire.Size != len(payload) ||
				wire.TimeoutMS != 60_000 || !bytes.Equal(extra, payload) {
				t.Fatalf("unexpected %s frame: %+v extra=%q", target, wire, extra)
			}
		}
	})

	t.Run("KindShellPrepare payload upload at 64KiB bound", func(t *testing.T) {
		payload := bytes.Repeat([]byte("A"), maxShellCommandUpload)
		wire, extra := pipeWriteRequest(t, Request{
			Kind:      KindShellPrepare,
			TimeoutMS: 30_000,
			Command:   runID,
			Size:      len(payload),
		}, payload, 6, 12)
		if wire.Kind != KindShellPrepare || wire.Command != runID || wire.Size != maxShellCommandUpload ||
			wire.TimeoutMS != 30_000 || !bytes.Equal(extra, payload) {
			t.Fatalf("unexpected shell_prepare frame: %+v extraLen=%d", wire, len(extra))
		}
	})

	t.Run("KindShellReadOutput request and bounded 69632B reply over net.Pipe", func(t *testing.T) {
		wire, extra := pipeWriteRequest(t, Request{
			Kind:      KindShellReadOutput,
			TimeoutMS: 30_000,
			Command:   runID,
		}, nil, 7, 13)
		if wire.Kind != KindShellReadOutput || wire.Command != runID || wire.TimeoutMS != 30_000 || len(extra) != 0 {
			t.Fatalf("unexpected shell_read_output frame: %+v extra=%d", wire, len(extra))
		}

		clientConn, serverConn := net.Pipe()
		defer clientConn.Close()
		deadline := time.Now().Add(2 * time.Second)
		_ = clientConn.SetDeadline(deadline)
		_ = serverConn.SetDeadline(deadline)

		stdout := bytes.Repeat([]byte("x"), 69632)
		writeErr := make(chan error, 1)
		go func() {
			defer serverConn.Close()
			exitZero := 0
			body, err := json.Marshal(wireReply{
				Status:     StatusOK,
				ExitCode:   &exitZero,
				StdoutSize: len(stdout),
				UID:        intPtr(2000),
				Generation: 7,
				RequestID:  13,
			})
			if err != nil {
				writeErr <- err
				return
			}
			var hdr [4]byte
			binary.BigEndian.PutUint32(hdr[:], uint32(len(body)))
			if err := writeAll(serverConn, hdr[:]); err != nil {
				writeErr <- err
				return
			}
			if err := writeAll(serverConn, body); err != nil {
				writeErr <- err
				return
			}
			if err := writeAll(serverConn, stdout); err != nil {
				writeErr <- err
				return
			}
			var terminator [4]byte
			writeErr <- writeAll(serverConn, terminator[:])
		}()

		reply, err := readReply(clientConn, KindShellReadOutput, 7, 13)
		if err != nil {
			t.Fatalf("readReply: %v", err)
		}
		if err := <-writeErr; err != nil {
			t.Fatalf("server write: %v", err)
		}
		if reply.Status != StatusOK || reply.ExitCode == nil || *reply.ExitCode != 0 || !bytes.Equal(reply.Stdout, stdout) {
			t.Fatalf("unexpected readReply: status=%s exit=%v stdoutLen=%d", reply.Status, reply.ExitCode, len(reply.Stdout))
		}
	})
}

func TestShellSnapshotEffectiveLiveness(t *testing.T) {
	for _, tc := range []struct {
		name string
		snap device.ShellSnapshot
		want device.ShellLiveness
	}{
		{name: "explicit unknown", snap: device.ShellSnapshot{Alive: true, Liveness: device.ShellLivenessUnknown}, want: device.ShellLivenessUnknown},
		{name: "explicit alive", snap: device.ShellSnapshot{Liveness: device.ShellLivenessAlive}, want: device.ShellLivenessAlive},
		{name: "explicit gone", snap: device.ShellSnapshot{Alive: true, Liveness: device.ShellLivenessGone}, want: device.ShellLivenessGone},
		{name: "legacy alive fallback", snap: device.ShellSnapshot{Alive: true}, want: device.ShellLivenessAlive},
		{name: "legacy gone fallback", snap: device.ShellSnapshot{Alive: false}, want: device.ShellLivenessGone},
	} {
		if got := tc.snap.EffectiveLiveness(); got != tc.want {
			t.Fatalf("%s: EffectiveLiveness() = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestReadReplyUIDPresence proves the bridge distinguishes an absent identity,
// the legitimate root zero, an untrusted positive value and every malformed
// declaration (explicit null, negative).
func TestReadReplyUIDPresence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  string
		uid     string
		wantUID int
		wantHas bool
		wantErr bool
	}{
		{name: "root zero", status: StatusOK, uid: "0", wantUID: 0, wantHas: true},
		{name: "shell", status: StatusOK, uid: "2000", wantUID: 2000, wantHas: true},
		{name: "untrusted positive", status: StatusOK, uid: "2001", wantUID: 2001, wantHas: true},
		{name: "omitted on rejection", status: StatusRejected, wantHas: false},
		{name: "explicit null", status: StatusOK, uid: "null", wantErr: true},
		{name: "negative", status: StatusOK, uid: "-1", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			defer clientConn.Close()
			deadline := time.Now().Add(2 * time.Second)
			_ = clientConn.SetDeadline(deadline)
			_ = serverConn.SetDeadline(deadline)

			writeErr := make(chan error, 1)
			go func() {
				defer serverConn.Close()
				members := map[string]json.RawMessage{
					"status":      json.RawMessage(`"` + tc.status + `"`),
					"stdout_size": json.RawMessage(`0`),
					"stderr_size": json.RawMessage(`0`),
					"port":        json.RawMessage(`0`),
					"generation":  json.RawMessage(`3`),
					"request_id":  json.RawMessage(`9`),
				}
				if tc.uid != "" {
					members["uid"] = json.RawMessage(tc.uid)
				}
				body, err := json.Marshal(members)
				if err != nil {
					writeErr <- err
					return
				}
				var hdr [4]byte
				binary.BigEndian.PutUint32(hdr[:], uint32(len(body)))
				if err := writeAll(serverConn, hdr[:]); err != nil {
					writeErr <- err
					return
				}
				if err := writeAll(serverConn, body); err != nil {
					writeErr <- err
					return
				}
				var terminator [4]byte
				writeErr <- writeAll(serverConn, terminator[:])
			}()

			reply, err := readReply(clientConn, KindCommand, 3, 9)
			if tc.wantErr {
				// readReply refuses the frame before draining the payload; close
				// the peer so the scripted writer can finish instead of blocking
				// on the synchronous pipe.
				_ = clientConn.Close()
				<-writeErr
				if err == nil || CodeOf(err) != CodeProtocol {
					t.Fatalf("err=%v want protocol error", err)
				}
				return
			}
			if err := <-writeErr; err != nil {
				t.Fatalf("server write: %v", err)
			}
			if err != nil {
				t.Fatalf("readReply: %v", err)
			}
			if reply.HasUID != tc.wantHas || (tc.wantHas && reply.UID != tc.wantUID) {
				t.Fatalf("reply uid=%d has=%v want %d/%v", reply.UID, reply.HasUID,
					tc.wantUID, tc.wantHas)
			}
		})
	}
}

func TestReadReplyScreenshotTimeout(t *testing.T) {
	for _, tc := range []struct {
		name      string
		kind      string
		stdout    []byte
		exit      *int
		wantError bool
	}{
		{name: "empty screenshot timeout", kind: KindScreenshot},
		{name: "empty visual timeout", kind: KindVisualSample},
		{name: "partial visual timeout", kind: KindVisualSample, stdout: []byte{1}, wantError: true},
		{name: "other command", kind: KindCommand, wantError: true},
		{name: "partial screenshot", kind: KindScreenshot, stdout: []byte{1}, wantError: true},
		{name: "exit on timeout", kind: KindScreenshot, exit: intPtr(1), wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clientConn, serverConn := net.Pipe()
			defer clientConn.Close()
			defer serverConn.Close()
			_ = clientConn.SetDeadline(time.Now().Add(2 * time.Second))
			body, err := json.Marshal(wireReply{
				Status: StatusTimeout, ExitCode: tc.exit, Generation: 3, RequestID: 9,
				StdoutSize: len(tc.stdout),
			})
			if err != nil {
				t.Fatal(err)
			}
			frame := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
			frame = append(frame, body...)
			frame = append(frame, tc.stdout...)
			frame = binary.BigEndian.AppendUint32(frame, 0)
			written := make(chan error, 1)
			go func() { written <- writeAll(serverConn, frame) }()
			reply, err := readReply(clientConn, tc.kind, 3, 9)
			if tc.wantError {
				_ = clientConn.Close()
				<-written
				if CodeOf(err) != CodeProtocol {
					t.Fatalf("readReply error = %v, want protocol error", err)
				}
				return
			}
			if err != nil || reply.Status != StatusTimeout || len(reply.Stdout) != 0 || len(reply.Stderr) != 0 {
				t.Fatalf("readReply = %+v, %v", reply, err)
			}
			if err := <-written; err != nil {
				t.Fatalf("writeReply: %v", err)
			}
		})
	}
}
