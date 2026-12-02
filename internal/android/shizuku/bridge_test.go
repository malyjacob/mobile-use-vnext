//go:build linux

package shizuku

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func newTestListener(t *testing.T) (*Listener, string) {
	t.Helper()
	directory := t.TempDir()
	path := filepath.Join(directory, "bridge.sock")
	listener, err := Listen(path, testToken)
	if err != nil {
		t.Fatalf("Listen: %v (%v)", err, errors.Unwrap(err))
	}
	t.Cleanup(func() { _ = listener.Close() })

	directoryInfo, err := os.Stat(directory)
	if err != nil {
		t.Fatalf("stat bridge directory: %v", err)
	}
	if permission := directoryInfo.Mode().Perm(); permission != 0o700 {
		t.Fatalf("bridge directory permission = %o, want 700", permission)
	}
	socketInfo, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("stat bridge socket: %v", err)
	}
	if socketInfo.Mode()&os.ModeSocket == 0 {
		t.Fatalf("bridge path mode = %v, want a socket", socketInfo.Mode())
	}
	if permission := socketInfo.Mode().Perm(); permission != 0o600 {
		t.Fatalf("bridge socket permission = %o, want 600", permission)
	}
	return listener, path
}

func dialControl(t *testing.T, path, token string) (net.Conn, *bufio.Reader, device.TransportGeneration) {
	t.Helper()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("dial control: %v", err)
	}
	if _, err := fmt.Fprintf(conn, "MU04C %s\n", token); err != nil {
		_ = conn.Close()
		t.Fatalf("write control handshake: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	reader := bufio.NewReader(conn)
	line, err := reader.ReadString('\n')
	if err != nil {
		_ = conn.Close()
		t.Fatalf("read control answer: %v", err)
	}
	_ = conn.SetReadDeadline(time.Time{})
	parts := strings.Split(strings.TrimSuffix(line, "\n"), " ")
	if len(parts) != 3 || parts[0] != "ready" || parts[2] != token {
		_ = conn.Close()
		t.Fatalf("unexpected control answer %q", line)
	}
	generation, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil || generation == 0 {
		_ = conn.Close()
		t.Fatalf("invalid control generation %q", parts[1])
	}
	return conn, reader, device.TransportGeneration(generation)
}

func acceptChannel(t *testing.T, listener *Listener) *Channel {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	channel, err := listener.Accept(ctx)
	if err != nil {
		t.Fatalf("Accept: %v", err)
	}
	return channel
}

type interactiveApp struct {
	path       string
	token      string
	control    net.Conn
	reader     *bufio.Reader
	generation device.TransportGeneration
}

func newInteractiveApp(t *testing.T, path string) *interactiveApp {
	t.Helper()
	control, reader, generation := dialControl(t, path, testToken)
	return &interactiveApp{
		path:       path,
		token:      testToken,
		control:    control,
		reader:     reader,
		generation: generation,
	}
}

func (a *interactiveApp) invitation() (uint64, error) {
	line, err := a.reader.ReadString('\n')
	if err != nil {
		return 0, err
	}
	parts := strings.Split(strings.TrimSuffix(line, "\n"), " ")
	if len(parts) != 2 || parts[0] != "call" {
		return 0, fmt.Errorf("unexpected invitation %q", line)
	}
	requestID, err := strconv.ParseUint(parts[1], 10, 64)
	if err != nil || requestID == 0 {
		return 0, fmt.Errorf("invalid invitation %q", line)
	}
	return requestID, nil
}

func (a *interactiveApp) data(requestID uint64) (net.Conn, error) {
	conn, err := net.Dial("unix", a.path)
	if err != nil {
		return nil, err
	}
	if _, err := fmt.Fprintf(conn, "MU04D %s %d %d\n", a.token, uint64(a.generation), requestID); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

func readRequest(conn net.Conn) (wireRequest, []byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return wireRequest{}, nil, err
	}
	length := binary.BigEndian.Uint32(header[:])
	if length == 0 || length > maxRequestJSON {
		return wireRequest{}, nil, fmt.Errorf("invalid request frame length %d", length)
	}
	body := make([]byte, int(length))
	if _, err := io.ReadFull(conn, body); err != nil {
		return wireRequest{}, nil, err
	}
	var request wireRequest
	if err := json.Unmarshal(body, &request); err != nil {
		return wireRequest{}, nil, err
	}
	var payload []byte
	if hasUploadPayload(request.Kind) {
		payload = make([]byte, request.Size)
		if _, err := io.ReadFull(conn, payload); err != nil {
			return wireRequest{}, nil, err
		}
	}
	return request, payload, nil
}

func writeReply(conn net.Conn, reply wireReply, stdout, stderr []byte) error {
	if reply.StdoutSize != len(stdout) || reply.StderrSize != len(stderr) {
		return fmt.Errorf("reply sizes do not match payloads")
	}
	body, err := json.Marshal(reply)
	if err != nil {
		return err
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(body)))
	if err := writeAll(conn, header[:]); err != nil {
		return err
	}
	if err := writeAll(conn, body); err != nil {
		return err
	}
	if err := writeAll(conn, stdout); err != nil {
		return err
	}
	if err := writeAll(conn, stderr); err != nil {
		return err
	}
	var terminator [4]byte
	return writeAll(conn, terminator[:])
}

func TestListenRejectsInvalidTokenAndUnknownPath(t *testing.T) {
	directory := t.TempDir()
	for _, token := range []string{
		"",
		"0",
		strings.Repeat("A", 64),
		strings.Repeat("g", 64),
		testToken[:63],
	} {
		if _, err := Listen(filepath.Join(directory, "invalid.sock"), token); err == nil {
			t.Fatalf("Listen accepted invalid token %q", token)
		}
	}

	path := filepath.Join(directory, "occupied.sock")
	if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
		t.Fatalf("write occupied path: %v", err)
	}
	if _, err := Listen(path, testToken); err == nil {
		t.Fatal("Listen accepted a path that is not a socket")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read occupied path: %v", err)
	}
	if string(content) != "keep" {
		t.Fatalf("Listen changed an unknown non-socket file: %q", content)
	}
}

func TestControlAuthenticationFailure(t *testing.T) {
	listener, path := newTestListener(t)
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	if _, err := fmt.Fprintf(conn, "MU04C %s\n", strings.Repeat("f", 64)); err != nil {
		t.Fatalf("write handshake: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatalf("unauthenticated control received %d bytes", n)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if channel, err := listener.Accept(ctx); err == nil {
		channel.Close()
		t.Fatal("Accept returned an unauthenticated control channel")
	}
}

func TestCallRoundTripAndInvitationSingleUse(t *testing.T) {
	listener, path := newTestListener(t)
	app := newInteractiveApp(t, path)
	defer app.control.Close()
	channel := acceptChannel(t, listener)
	defer channel.Close()

	appErr := make(chan error, 1)
	go func() {
		requestID, err := app.invitation()
		if err != nil {
			appErr <- err
			return
		}
		conn, err := app.data(requestID)
		if err != nil {
			appErr <- err
			return
		}
		defer conn.Close()
		request, payload, err := readRequest(conn)
		if err != nil {
			appErr <- err
			return
		}
		if request.Kind != KindCommand || request.TimeoutMS != 1000 || request.Command != "id" || len(payload) != 0 {
			appErr <- fmt.Errorf("unexpected request: %+v", request)
			return
		}
		exitCode := 0
		appErr <- writeReply(conn, wireReply{
			Status:     StatusOK,
			ExitCode:   &exitCode,
			StdoutSize: len("hello"),
			UID:        intPtr(2000),
			Generation: uint64(app.generation),
			RequestID:  requestID,
		}, []byte("hello"), nil)
	}()

	ctx := device.WithTransportGeneration(context.Background(), app.generation)
	reply, attempted, err := channel.Call(ctx, Request{Kind: KindCommand, TimeoutMS: 1000, Command: "id"}, nil)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if !attempted {
		t.Fatal("Call reported that the request was never attempted")
	}
	if reply.Status != StatusOK || string(reply.Stdout) != "hello" || len(reply.Stderr) != 0 {
		t.Fatalf("unexpected reply: %+v", reply)
	}
	if !reply.HasUID || reply.UID != 2000 || reply.ExitCode == nil || *reply.ExitCode != 0 {
		t.Fatalf("unexpected reply facts: %+v", reply)
	}
	if err := <-appErr; err != nil {
		t.Fatalf("fake app: %v", err)
	}

	duplicate, err := app.data(1)
	if err != nil {
		t.Fatalf("dial duplicate data connection: %v", err)
	}
	defer duplicate.Close()
	_ = duplicate.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, err := duplicate.Read(make([]byte, 1)); err == nil {
		t.Fatalf("duplicate invitation received %d bytes", n)
	}
}

func intPtr(value int) *int {
	return &value
}

func TestPushPayloadFraming(t *testing.T) {
	listener, path := newTestListener(t)
	app := newInteractiveApp(t, path)
	defer app.control.Close()
	channel := acceptChannel(t, listener)
	defer channel.Close()

	appErr := make(chan error, 1)
	go func() {
		requestID, err := app.invitation()
		if err != nil {
			appErr <- err
			return
		}
		conn, err := app.data(requestID)
		if err != nil {
			appErr <- err
			return
		}
		defer conn.Close()
		request, payload, err := readRequest(conn)
		if err != nil {
			appErr <- err
			return
		}
		if request.Kind != KindPushU2 || request.Size != 4 || string(payload) != "data" || request.Bearer != "bearer" {
			appErr <- fmt.Errorf("unexpected upload request: %+v payload=%q", request, payload)
			return
		}
		appErr <- writeReply(conn, wireReply{
			Status:     StatusOK,
			StdoutSize: 0,
			UID:        intPtr(2000),
			Generation: uint64(app.generation),
			RequestID:  requestID,
		}, nil, nil)
	}()

	ctx := device.WithTransportGeneration(context.Background(), app.generation)
	_, attempted, err := channel.Call(ctx, Request{
		Kind: KindPushU2, TimeoutMS: 1000, Size: 4, Bearer: "bearer",
	}, strings.NewReader("data"))
	if err != nil || !attempted {
		t.Fatalf("Call = %v attempted=%v", err, attempted)
	}
	if err := <-appErr; err != nil {
		t.Fatalf("fake app: %v", err)
	}
}

func TestReplyTruncationIsRejected(t *testing.T) {
	listener, path := newTestListener(t)
	app := newInteractiveApp(t, path)
	defer app.control.Close()
	channel := acceptChannel(t, listener)
	defer channel.Close()

	appErr := make(chan error, 1)
	go func() {
		requestID, err := app.invitation()
		if err != nil {
			appErr <- err
			return
		}
		conn, err := app.data(requestID)
		if err != nil {
			appErr <- err
			return
		}
		defer conn.Close()
		if _, _, err := readRequest(conn); err != nil {
			appErr <- err
			return
		}
		body, err := json.Marshal(wireReply{
			Status:     StatusOK,
			StdoutSize: 10,
			Generation: uint64(app.generation),
			RequestID:  requestID,
		})
		if err != nil {
			appErr <- err
			return
		}
		var header [4]byte
		binary.BigEndian.PutUint32(header[:], uint32(len(body)))
		if err := writeAll(conn, header[:]); err != nil {
			appErr <- err
			return
		}
		if err := writeAll(conn, body); err != nil {
			appErr <- err
			return
		}
		appErr <- writeAll(conn, []byte("abc"))
	}()

	ctx := device.WithTransportGeneration(context.Background(), app.generation)
	if _, attempted, err := channel.Call(ctx, Request{Kind: KindCommand, TimeoutMS: 1000}, nil); err == nil {
		t.Fatal("Call accepted a truncated reply")
	} else if !attempted || CodeOf(err) != CodeTruncated {
		t.Fatalf("Call error = %v code=%q attempted=%v", err, CodeOf(err), attempted)
	}
	if err := <-appErr; err != nil {
		t.Fatalf("fake app: %v", err)
	}
}

func TestCallDisconnectBoundaries(t *testing.T) {
	t.Run("before data connection", func(t *testing.T) {
		listener, path := newTestListener(t)
		app := newInteractiveApp(t, path)
		channel := acceptChannel(t, listener)
		defer channel.Close()

		appErr := make(chan error, 1)
		go func() {
			if _, err := app.invitation(); err != nil {
				appErr <- err
				return
			}
			appErr <- app.control.Close()
		}()

		ctx := device.WithTransportGeneration(context.Background(), app.generation)
		_, attempted, err := channel.Call(ctx, Request{Kind: KindVerify, TimeoutMS: 1000}, nil)
		if err == nil {
			t.Fatal("Call succeeded after the control connection ended")
		}
		if attempted {
			t.Fatal("Call reported a dispatch attempt before a data connection existed")
		}
		if err := <-appErr; err != nil {
			t.Fatalf("fake app: %v", err)
		}
	})

	t.Run("after request frame", func(t *testing.T) {
		listener, path := newTestListener(t)
		app := newInteractiveApp(t, path)
		defer app.control.Close()
		channel := acceptChannel(t, listener)
		defer channel.Close()

		appErr := make(chan error, 1)
		go func() {
			requestID, err := app.invitation()
			if err != nil {
				appErr <- err
				return
			}
			conn, err := app.data(requestID)
			if err != nil {
				appErr <- err
				return
			}
			defer conn.Close()
			if _, _, err := readRequest(conn); err != nil {
				appErr <- err
				return
			}
			appErr <- conn.Close()
		}()

		ctx := device.WithTransportGeneration(context.Background(), app.generation)
		_, attempted, err := channel.Call(ctx, Request{Kind: KindCommand, TimeoutMS: 1000}, nil)
		if err == nil {
			t.Fatal("Call succeeded without a complete reply")
		}
		if !attempted {
			t.Fatal("Call did not report a request-frame write attempt after a disconnect")
		}
		if err := <-appErr; err != nil {
			t.Fatalf("fake app: %v", err)
		}
	})
}

func TestGuardLinearizesClose(t *testing.T) {
	listener, path := newTestListener(t)
	control, _, _ := dialControl(t, path, testToken)
	defer control.Close()
	channel := acceptChannel(t, listener)

	entered := make(chan struct{})
	release := make(chan struct{})
	guarded := make(chan bool, 1)
	go func() {
		guarded <- channel.Guard(func() {
			close(entered)
			<-release
		})
	}()
	<-entered

	closed := make(chan struct{})
	go func() {
		channel.Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("Close returned while a Guard callback was running")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if !<-guarded {
		t.Fatal("Guard returned false while the channel was open")
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return after the Guard callback")
	}
	if channel.Guard(func() {}) {
		t.Fatal("Guard ran after Close")
	}
}

func TestGenerationMonotonicAndStaleContextRejected(t *testing.T) {
	listener, path := newTestListener(t)
	first, _, firstGeneration := dialControl(t, path, testToken)
	firstChannel := acceptChannel(t, listener)
	firstChannel.Close()
	_ = first.Close()

	second, _, secondGeneration := dialControl(t, path, testToken)
	defer second.Close()
	secondChannel := acceptChannel(t, listener)
	defer secondChannel.Close()

	if secondGeneration <= firstGeneration {
		t.Fatalf("generation did not increase: first=%d second=%d", firstGeneration, secondGeneration)
	}

	oldData, err := net.Dial("unix", path)
	if err != nil {
		t.Fatalf("dial old data connection: %v", err)
	}
	defer oldData.Close()
	if _, err := fmt.Fprintf(oldData, "MU04D %s %d %d\n", testToken, uint64(firstGeneration), 1); err != nil {
		t.Fatalf("write old data handshake: %v", err)
	}
	_ = oldData.SetReadDeadline(time.Now().Add(2 * time.Second))
	if n, err := oldData.Read(make([]byte, 1)); err == nil {
		t.Fatalf("old generation data connection received %d bytes", n)
	}

	if _, attempted, err := secondChannel.Call(context.Background(), Request{Kind: KindVerify, TimeoutMS: 1000}, nil); err == nil || attempted || CodeOf(err) != CodeStaleGeneration {
		t.Fatalf("missing generation Call error = %v code=%q attempted=%v", err, CodeOf(err), attempted)
	}
	staleContext := device.WithTransportGeneration(context.Background(), firstGeneration)
	if _, attempted, err := secondChannel.Call(staleContext, Request{Kind: KindVerify, TimeoutMS: 1000}, nil); err == nil || attempted || CodeOf(err) != CodeStaleGeneration {
		t.Fatalf("stale generation Call error = %v code=%q attempted=%v", err, CodeOf(err), attempted)
	}
}
