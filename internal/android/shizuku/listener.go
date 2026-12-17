package shizuku

import (
	"bufio"
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

// Wire prefixes are frozen by the Shizuku 04 proposal.
const (
	controlPrefix = "MU04C "
	dataPrefix    = "MU04D "
	readyPrefix   = "ready "
	callPrefix    = "call "
)

const (
	handshakeTimeout = 5 * time.Second
	defaultRoundTime = 8 * time.Second
)

var (
	errNilListener    = fixedError(CodeInvalidArgument, "the bridge listener is not initialized", nil)
	errNilChannel     = fixedError(CodeInvalidArgument, "the bridge channel is not initialized", nil)
	errNilContext     = fixedError(CodeInvalidArgument, "the operation context is not initialized", nil)
	errListenerClosed = fixedError(CodeClosed, "the bridge listener is closed", nil)
	errChannelClosed  = fixedError(CodeClosed, "the bridge channel is closed", nil)
)

// Listener owns one private AF_UNIX socket. The socket carries authenticated
// control connections and single-use data connections for pending invitations.
type Listener struct {
	listener net.Listener
	path     string
	token    string

	controlMu sync.Mutex

	mu      sync.Mutex
	closed  bool
	current *Channel
	nextGen uint64
	pending map[callKey]*callRound

	acceptCh  chan *Channel
	done      chan struct{}
	closeOnce sync.Once
	closeErr  error
}

// callKey identifies one invitation. Generations never repeat within one
// Listener, so the pair is unique.
type callKey struct {
	generation device.TransportGeneration
	requestID  uint64
}

// callRound is one pending invitation waiting for its authenticated data
// connection.
type callRound struct {
	channel   *Channel
	requestID uint64
	connCh    chan net.Conn
	done      chan struct{}
}

// Listen creates the private bridge socket at path. The path must be absolute;
// its parent directory is restricted to 0700 and the socket to 0600. token must
// be exactly 64 lowercase hexadecimal characters. An existing path is removed
// only when it is a socket; any other file type is left untouched and rejected.
func Listen(path, token string) (*Listener, error) {
	if !validToken(token) {
		return nil, invalidTokenError()
	}
	if path == "" {
		return nil, invalidPathError()
	}
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return nil, invalidPathError()
	}
	listener, err := listenPlatform(clean)
	if err != nil {
		return nil, err
	}
	bridge := &Listener{
		listener: listener,
		path:     clean,
		token:    token,
		pending:  make(map[callKey]*callRound),
		acceptCh: make(chan *Channel, 4),
		done:     make(chan struct{}),
	}
	go bridge.acceptLoop()
	return bridge, nil
}

// Accept waits for the next authenticated control connection. Only one control
// connection is current at a time: an authenticated replacement first closes
// the previous generation. The returned channel's generation increases
// monotonically for the lifetime of the Listener.
func (l *Listener) Accept(ctx context.Context) (*Channel, error) {
	if l == nil {
		return nil, errNilListener
	}
	if ctx == nil {
		return nil, errNilContext
	}
	select {
	case <-l.done:
		return nil, errListenerClosed
	default:
	}
	select {
	case channel := <-l.acceptCh:
		if channel == nil {
			return nil, errListenerClosed
		}
		return channel, nil
	case <-ctx.Done():
		return nil, contextFailure(ctx)
	case <-l.done:
		return nil, errListenerClosed
	}
}

// Close stops accepting connections, closes the current channel and removes
// the bridge socket when it is still a socket. It is idempotent.
func (l *Listener) Close() error {
	if l == nil {
		return nil
	}
	l.closeOnce.Do(func() {
		l.closeErr = l.shutdown(nil)
	})
	return l.closeErr
}

// shutdown closes the listener once. cause is the controlled error that made
// the accept loop stop, or nil for an explicit Close.
func (l *Listener) shutdown(cause error) error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	current := l.current
	l.current = nil
	l.pending = make(map[callKey]*callRound)
	close(l.done)
	l.mu.Unlock()

	var closeErr error
	if err := l.listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		closeErr = fixedError(CodeUnavailable, "the bridge listener could not be closed", err)
	}
	if current != nil {
		current.Close()
	}
	if err := removeBridgeSocket(l.path); err != nil && closeErr == nil {
		closeErr = fixedError(CodeUnavailable, "the bridge socket could not be removed", err)
	}
	if cause != nil {
		return cause
	}
	return closeErr
}

func (l *Listener) isClosed() bool {
	if l == nil {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

// acceptLoop accepts every connection. The first line decides whether it is a
// control connection or a data connection for one pending invitation.
func (l *Listener) acceptLoop() {
	for {
		conn, err := l.listener.Accept()
		if err != nil {
			_ = l.shutdown(fixedError(CodeUnavailable, "the bridge listener stopped accepting", err))
			return
		}
		go l.handleConn(conn)
	}
}

func (l *Listener) handleConn(conn net.Conn) {
	if l.isClosed() {
		_ = conn.Close()
		return
	}
	// SO_PEERCRED is checked before any wire byte is read. A connection from a
	// different UID is closed without an answer.
	if err := checkPeer(conn); err != nil {
		_ = conn.Close()
		return
	}
	_ = conn.SetReadDeadline(time.Now().Add(handshakeTimeout))
	reader := bufio.NewReaderSize(conn, maxHandshake+1)
	line, err := readWireLine(reader)
	if err != nil {
		_ = conn.Close()
		return
	}
	// The handshake is exactly one line; no bytes may follow it before Go
	// answers with the request frame.
	if reader.Buffered() != 0 {
		_ = conn.Close()
		return
	}
	_ = conn.SetReadDeadline(time.Time{})

	switch {
	case strings.HasPrefix(line, controlPrefix):
		l.handleControl(conn, line[len(controlPrefix):])
	case strings.HasPrefix(line, dataPrefix):
		l.handleData(conn, line[len(dataPrefix):])
	default:
		_ = conn.Close()
	}
}

// handleControl authenticates a control line and publishes a new generation.
// An authenticated replacement closes the previous channel before it receives
// the new generation, so a new generation never shares the socket with an old
// one.
func (l *Listener) handleControl(conn net.Conn, token string) {
	if !tokenMatches(token, l.token) {
		_ = conn.Close()
		return
	}

	l.controlMu.Lock()
	defer l.controlMu.Unlock()

	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		_ = conn.Close()
		return
	}
	previous := l.current
	l.current = nil
	l.mu.Unlock()
	if previous != nil {
		previous.Close()
	}

	l.mu.Lock()
	if l.closed || l.nextGen == math.MaxUint64 {
		l.mu.Unlock()
		_ = conn.Close()
		return
	}
	l.nextGen++
	generation := device.TransportGeneration(l.nextGen)
	channel := newChannel(l, generation, conn)
	l.current = channel
	l.mu.Unlock()

	if err := writeReady(conn, generation, l.token); err != nil {
		channel.Close()
		return
	}
	go channel.monitor()
	select {
	case l.acceptCh <- channel:
	case <-l.done:
		channel.Close()
	default:
		// A control that no Accept call picked up must not accumulate.
		channel.Close()
	}
}

// handleData authenticates one single-use data connection against the current
// generation and exactly one outstanding invitation. The invitation is removed
// before the connection is handed to the caller, so replay cannot consume it
// twice.
func (l *Listener) handleData(conn net.Conn, rest string) {
	parts := strings.Split(rest, " ")
	if len(parts) != 3 {
		_ = conn.Close()
		return
	}
	if !tokenMatches(parts[0], l.token) {
		_ = conn.Close()
		return
	}
	generation, ok := parsePositiveDecimal(parts[1])
	if !ok {
		_ = conn.Close()
		return
	}
	requestID, ok := parsePositiveDecimal(parts[2])
	if !ok {
		_ = conn.Close()
		return
	}

	l.mu.Lock()
	current := l.current
	if l.closed || current == nil || uint64(current.generation) != generation {
		l.mu.Unlock()
		_ = conn.Close()
		return
	}
	key := callKey{generation: device.TransportGeneration(generation), requestID: requestID}
	round := l.pending[key]
	if round == nil || round.channel != current {
		l.mu.Unlock()
		_ = conn.Close()
		return
	}
	delete(l.pending, key)
	l.mu.Unlock()

	select {
	case round.connCh <- conn:
	case <-round.done:
		_ = conn.Close()
	}
}

func (l *Listener) registerRound(round *callRound) bool {
	if l == nil || round == nil || round.channel == nil {
		return false
	}
	key := callKey{generation: round.channel.generation, requestID: round.requestID}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.current != round.channel {
		return false
	}
	if _, exists := l.pending[key]; exists {
		return false
	}
	l.pending[key] = round
	return true
}

func (l *Listener) unregisterRound(round *callRound) {
	if l == nil || round == nil || round.channel == nil {
		return
	}
	key := callKey{generation: round.channel.generation, requestID: round.requestID}
	l.mu.Lock()
	if l.pending[key] == round {
		delete(l.pending, key)
	}
	l.mu.Unlock()
}

// channelClosed drops the channel and all of its outstanding invitations. The
// generation counter is never reused.
func (l *Listener) channelClosed(channel *Channel) {
	if l == nil || channel == nil {
		return
	}
	l.mu.Lock()
	if l.current == channel {
		l.current = nil
	}
	for key, round := range l.pending {
		if round.channel == channel {
			delete(l.pending, key)
		}
	}
	l.mu.Unlock()
}

// Channel is one authenticated control connection with one transport
// generation. Calls are serialized through a single lane; Close is linearized
// with Guard.
type Channel struct {
	listener   *Listener
	generation device.TransportGeneration
	conn       net.Conn

	lane chan struct{}
	done chan struct{}

	closeOnce sync.Once
	mu        sync.Mutex
	open      bool
	nextReq   uint64
	dataConn  net.Conn
}

func newChannel(listener *Listener, generation device.TransportGeneration, conn net.Conn) *Channel {
	return &Channel{
		listener:   listener,
		generation: generation,
		conn:       conn,
		lane:       make(chan struct{}, 1),
		done:       make(chan struct{}),
		open:       true,
	}
}

// Generation returns the immutable transport generation of this channel.
func (c *Channel) Generation() device.TransportGeneration {
	if c == nil {
		return 0
	}
	return c.generation
}

// Done is closed when the channel is closed, whether by the caller or by the
// App control connection ending.
func (c *Channel) Done() <-chan struct{} {
	if c == nil {
		closed := make(chan struct{})
		close(closed)
		return closed
	}
	return c.done
}

// Close marks the generation closed and cancels all of its in-flight calls. It
// is idempotent and never waits for a data connection.
func (c *Channel) Close() {
	if c == nil {
		return
	}
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.open = false
		dataConn := c.dataConn
		close(c.done)
		c.mu.Unlock()
		if dataConn != nil {
			_ = dataConn.Close()
		}
		_ = c.conn.Close()
		if c.listener != nil {
			c.listener.channelClosed(c)
		}
	})
}

// Guard runs fn synchronously while the channel is open and linearizes the
// callback with Close. It returns false without running fn once the channel is
// closed. fn must be short and must not call Close or Guard on the same
// channel.
func (c *Channel) Guard(fn func()) bool {
	if c == nil || fn == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.open {
		return false
	}
	fn()
	return true
}

func (c *Channel) isOpen() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.open
}

func (c *Channel) nextRequestID() (uint64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.open {
		return 0, errChannelClosed
	}
	if c.nextReq == math.MaxUint64 {
		return 0, fixedError(CodeUnavailable, "the bridge request identifier space is exhausted", nil)
	}
	c.nextReq++
	return c.nextReq, nil
}

// monitor closes the channel as soon as the App side of the control socket
// ends or sends any byte. The wire has no App-to-Go control messages.
func (c *Channel) monitor() {
	buffer := make([]byte, 64)
	for {
		n, err := c.conn.Read(buffer)
		if n > 0 || err != nil {
			c.Close()
			return
		}
	}
}

// Call performs exactly one bounded request round. The context must carry this
// channel's transport generation; a missing or different generation is rejected
// before any invitation is sent. The boolean reports whether writing the first
// byte of the request frame was attempted; every earlier failure is false and
// every later outcome is conservatively true.
func (c *Channel) Call(ctx context.Context, req Request, payload io.Reader) (Reply, bool, error) {
	if c == nil {
		return Reply{}, false, errNilChannel
	}
	if ctx == nil {
		return Reply{}, false, errNilContext
	}
	if err := validateRequest(req, payload); err != nil {
		return Reply{}, false, err
	}
	if err := contextFailure(ctx); err != nil {
		return Reply{}, false, err
	}
	if device.TransportGenerationOf(ctx) != c.generation {
		return Reply{}, false, fixedError(CodeStaleGeneration,
			"the request is not bound to this transport generation", nil)
	}

	roundCtx, cancel := context.WithTimeout(ctx, roundBudget(req.TimeoutMS))
	defer cancel()

	select {
	case c.lane <- struct{}{}:
		defer func() { <-c.lane }()
	case <-roundCtx.Done():
		return Reply{}, false, contextFailure(roundCtx)
	case <-c.done:
		return Reply{}, false, errChannelClosed
	}

	if err := contextFailure(roundCtx); err != nil {
		return Reply{}, false, err
	}
	if !c.isOpen() {
		return Reply{}, false, errChannelClosed
	}

	requestID, err := c.nextRequestID()
	if err != nil {
		return Reply{}, false, err
	}
	round := &callRound{
		channel:   c,
		requestID: requestID,
		connCh:    make(chan net.Conn),
		done:      make(chan struct{}),
	}
	if !c.listener.registerRound(round) {
		return Reply{}, false, errChannelClosed
	}
	consumed := false
	defer func() {
		if !consumed {
			c.listener.unregisterRound(round)
			close(round.done)
		}
	}()

	if err := c.writeInvitation(roundCtx, requestID); err != nil {
		return Reply{}, false, err
	}

	var conn net.Conn
	select {
	case conn = <-round.connCh:
	case <-roundCtx.Done():
		return Reply{}, false, contextFailure(roundCtx)
	case <-c.done:
		return Reply{}, false, errChannelClosed
	}
	if conn == nil {
		return Reply{}, false, errChannelClosed
	}
	consumed = true
	defer func() { _ = conn.Close() }()

	deadline, _ := roundCtx.Deadline()
	_ = conn.SetDeadline(deadline)
	stopContext := context.AfterFunc(roundCtx, func() { _ = conn.Close() })
	defer stopContext()

	if !c.Guard(func() { c.dataConn = conn }) {
		return Reply{}, false, errChannelClosed
	}
	defer func() {
		c.mu.Lock()
		c.dataConn = nil
		c.mu.Unlock()
	}()
	if err := contextFailure(roundCtx); err != nil {
		return Reply{}, false, err
	}
	if !c.isOpen() {
		return Reply{}, false, errChannelClosed
	}

	attempted, writeErr := writeRequest(conn, req, payload, c.generation, requestID)
	if writeErr != nil {
		if contextErr := contextFailure(roundCtx); contextErr != nil {
			return Reply{}, attempted, contextErr
		}
		return Reply{}, attempted, writeErr
	}
	reply, readErr := readReply(conn, req.Kind, c.generation, requestID)
	if readErr != nil {
		if contextErr := contextFailure(roundCtx); contextErr != nil {
			return Reply{}, true, contextErr
		}
		return Reply{}, true, readErr
	}
	return reply, true, nil
}

func validateRequest(req Request, payload io.Reader) error {
	if !validKind(req.Kind) {
		return fixedError(CodeInvalidArgument, "the bridge request kind is not supported", nil)
	}
	if req.TimeoutMS < 0 || req.TimeoutMS > timeoutLimit(req.Kind) {
		return fixedError(CodeInvalidArgument, "the bridge request timeout is out of range", nil)
	}
	if req.VisualUntil != 0 && (req.Kind != KindCommand || req.VisualUntil < 0 || req.TimeoutMS < 1 || req.TimeoutMS > 2000 ||
		!displayUUID.MatchString(req.AppInstance) || (req.CreateCommand != "" && !displayUUID.MatchString(req.CreateCommand)) ||
		req.SFID != "" || req.Bearer != "" || (req.Command != "dumpsys display" && req.Command != "dumpsys SurfaceFlinger --display-id")) {
		return fixedError(CodeInvalidArgument, "invalid visual display probe", nil)
	}
	if req.Kind == KindVisualSample && !validVisualRequest(req) {
		return fixedError(CodeInvalidArgument, "the visual request is invalid", nil)
	}
	if req.Kind == KindPrepareDisplay && (!displayUUID.MatchString(req.AppInstance) || !displayUUID.MatchString(req.CreateCommand)) {
		return fixedError(CodeInvalidArgument, "the display preparation identities must be UUIDs", nil)
	}
	if req.Size < 0 {
		return fixedError(CodeInvalidArgument, "the bridge request size is negative", nil)
	}
	switch req.Kind {
	case KindPushU2:
		if req.Size == 0 || req.Size > maxUpload {
			return fixedError(CodeInvalidArgument, "the bridge upload size is out of range", nil)
		}
		if payload == nil {
			return fixedError(CodeInvalidArgument, "the bridge upload payload is missing", nil)
		}
	case KindPushArtifact:
		if req.Command != "applist_dex" && req.Command != "shell_runner" {
			return fixedError(CodeInvalidArgument, "the bridge artifact target is not supported", nil)
		}
		if req.Size == 0 || req.Size > maxUpload {
			return fixedError(CodeInvalidArgument, "the bridge upload size is out of range", nil)
		}
		if payload == nil {
			return fixedError(CodeInvalidArgument, "the bridge upload payload is missing", nil)
		}
	case KindShellPrepare:
		if !displayUUID.MatchString(req.Command) {
			return fixedError(CodeInvalidArgument, "the shell run identity must be a UUID", nil)
		}
		if req.Size == 0 || req.Size > maxShellCommandUpload {
			return fixedError(CodeInvalidArgument, "the bridge upload size is out of range", nil)
		}
		if payload == nil {
			return fixedError(CodeInvalidArgument, "the bridge upload payload is missing", nil)
		}
	default:
		if req.Size != 0 {
			return fixedError(CodeInvalidArgument, "the bridge request size is only valid for an upload", nil)
		}
		if payload != nil {
			return fixedError(CodeInvalidArgument, "the bridge request payload is only valid for an upload", nil)
		}
		if requiresInlineCommand(req.Kind) && !validInlineCommand(req.Command) {
			return fixedError(CodeInvalidArgument, "the bridge request command is invalid", nil)
		}
	}
	return nil
}

func requiresInlineCommand(kind string) bool {
	switch kind {
	case KindCheckForceStop, KindShellStart, KindShellInspect,
		KindShellReadOutput, KindShellTerminate, KindShellRemove, KindGesture:
		return true
	}
	return false
}

func validInlineCommand(command string) bool {
	return command != "" && !strings.ContainsAny(command, "\x00\r\n")
}

func hasUploadPayload(kind string) bool {
	switch kind {
	case KindPushU2, KindPushArtifact, KindShellPrepare:
		return true
	}
	return false
}

func timeoutLimit(kind string) int {
	switch kind {
	case KindVisualSample:
		return 2000
	case KindPushU2, KindPushArtifact:
		return maxPushMS
	case KindStartU2:
		return maxStartMS
	case KindPrepareDisplay:
		return maxPrepareDisplayMS
	case KindGesture:
		return maxGestureMS
	default:
		return maxCommandMS
	}
}

func roundBudget(timeoutMS int) time.Duration {
	if timeoutMS <= 0 {
		return defaultRoundTime
	}
	return time.Duration(timeoutMS) * time.Millisecond
}

func (c *Channel) writeInvitation(ctx context.Context, requestID uint64) error {
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetWriteDeadline(deadline)
	}
	_, err := io.WriteString(c.conn, callPrefix+strconv.FormatUint(requestID, 10)+"\n")
	_ = c.conn.SetWriteDeadline(time.Time{})
	if err != nil {
		if c.isOpen() {
			return fixedError(CodeUnavailable, "the bridge invitation could not be sent", err)
		}
		return errChannelClosed
	}
	return nil
}

// writeRequest writes the length-prefixed request JSON and, for upload kinds
// (push_u2, push_artifact, shell_prepare), exactly Size raw payload bytes. The
// boolean turns true when the first write of the frame is attempted, because a
// partial write may already be visible to the App.
func writeRequest(conn net.Conn, req Request, payload io.Reader, generation device.TransportGeneration, requestID uint64) (bool, error) {
	body, err := json.Marshal(wireRequest{
		VisualUntil:   req.VisualUntil,
		Kind:          req.Kind,
		TimeoutMS:     req.TimeoutMS,
		Command:       req.Command,
		SFID:          req.SFID,
		Size:          req.Size,
		Bearer:        req.Bearer,
		AppInstance:   req.AppInstance,
		CreateCommand: req.CreateCommand,
		Generation:    uint64(generation),
		RequestID:     requestID,
	})
	if err != nil {
		return false, fixedError(CodeInvalidArgument, "the bridge request could not be encoded", nil)
	}
	if len(body) == 0 || len(body) > maxRequestJSON {
		return false, oversizeError()
	}
	var header [4]byte
	binary.BigEndian.PutUint32(header[:], uint32(len(body)))
	if err := writeAll(conn, header[:]); err != nil {
		return true, fixedError(CodeUnavailable, "the bridge request could not be sent", err)
	}
	if err := writeAll(conn, body); err != nil {
		return true, fixedError(CodeUnavailable, "the bridge request could not be sent", err)
	}
	if hasUploadPayload(req.Kind) {
		copied, copyErr := io.CopyN(conn, payload, int64(req.Size))
		if copyErr != nil || copied != int64(req.Size) {
			return true, fixedError(CodeUnavailable, "the bridge request payload could not be sent", copyErr)
		}
	}
	return true, nil
}

func writeAll(writer io.Writer, payload []byte) error {
	for len(payload) > 0 {
		written, err := writer.Write(payload)
		if written > 0 {
			payload = payload[written:]
		}
		if err != nil {
			return err
		}
		if written == 0 {
			return io.ErrUnexpectedEOF
		}
	}
	return nil
}

// readReply reads one complete reply frame. The declared stdout and stderr
// lengths must be fully present and the four-byte zero terminator must follow;
// anything else is a truncated or malformed stream.
func readReply(conn net.Conn, kind string, generation device.TransportGeneration, requestID uint64) (Reply, error) {
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return Reply{}, truncationError()
	}
	length := binary.BigEndian.Uint32(header[:])
	if length == 0 || length > maxReplyJSON {
		return Reply{}, formatError()
	}
	body := make([]byte, int(length))
	if _, err := io.ReadFull(conn, body); err != nil {
		return Reply{}, truncationError()
	}

	var wire wireReply
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return Reply{}, formatError()
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		return Reply{}, formatError()
	}
	// The App must omit the member when it has no identity to report. An
	// explicit null is not a declared nullable shape and is refused before the
	// pointer decoding can turn it into the same state as an absent member.
	var members map[string]json.RawMessage
	if err := json.Unmarshal(body, &members); err != nil {
		return Reply{}, formatError()
	}
	if raw, present := members["uid"]; present && bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return Reply{}, formatError()
	}
	if !validStatus(wire.Status) {
		return Reply{}, formatError()
	}
	if wire.Status == StatusTimeout && ((kind != KindScreenshot && kind != KindVisualSample) || wire.StdoutSize != 0 || wire.StderrSize != 0 ||
		wire.ExitCode != nil || wire.ExitZero != nil || wire.ExitSeven != nil || wire.Port != 0) {
		return Reply{}, formatError()
	}
	if wire.Generation != uint64(generation) || wire.RequestID != requestID {
		return Reply{}, formatError()
	}
	if wire.StdoutSize < 0 || wire.StderrSize < 0 || wire.Port < 0 || wire.Port > 65535 {
		return Reply{}, formatError()
	}
	var uid int
	hasUID := wire.UID != nil
	if hasUID {
		if *wire.UID < 0 {
			return Reply{}, formatError()
		}
		uid = *wire.UID
	}
	stdoutCap := maxStdout
	if kind == KindVisualSample {
		stdoutCap = 256 << 10
		if wire.StderrSize != 0 || (wire.Status != StatusOK && wire.StdoutSize != 0) {
			return Reply{}, formatError()
		}
	}
	if kind == KindScreenshot {
		stdoutCap = maxScreenshot
	}
	if wire.StdoutSize > stdoutCap || wire.StderrSize > maxStderr {
		return Reply{}, oversizeError()
	}

	stdout := make([]byte, wire.StdoutSize)
	if _, err := io.ReadFull(conn, stdout); err != nil {
		return Reply{}, truncationError()
	}
	stderr := make([]byte, wire.StderrSize)
	if _, err := io.ReadFull(conn, stderr); err != nil {
		return Reply{}, truncationError()
	}
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return Reply{}, truncationError()
	}
	if binary.BigEndian.Uint32(header[:]) != 0 {
		return Reply{}, formatError()
	}
	return Reply{
		Status:    wire.Status,
		ExitCode:  wire.ExitCode,
		Stdout:    stdout,
		Stderr:    stderr,
		UID:       uid,
		HasUID:    hasUID,
		ExitZero:  wire.ExitZero,
		ExitSeven: wire.ExitSeven,
		Port:      wire.Port,
	}, nil
}

func contextFailure(ctx context.Context) error {
	if ctx == nil {
		return errNilContext
	}
	err := ctx.Err()
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fixedError(CodeTimeout, "the bridge round exceeded its deadline", err)
	}
	return fixedError(CodeCancelled, "the bridge round was cancelled", err)
}

func readWireLine(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return "", err
	}
	if len(line) > maxHandshake {
		return "", errors.New("bridge handshake line is too long")
	}
	return string(line[:len(line)-1]), nil
}

func parsePositiveDecimal(value string) (uint64, bool) {
	if value == "" || value[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < '0' || value[i] > '9' {
			return 0, false
		}
	}
	parsed, err := strconv.ParseUint(value, 10, 64)
	if err != nil || parsed == 0 {
		return 0, false
	}
	return parsed, true
}

func tokenMatches(got, want string) bool {
	if len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func writeReady(conn net.Conn, generation device.TransportGeneration, token string) error {
	if err := conn.SetWriteDeadline(time.Now().Add(handshakeTimeout)); err == nil {
		defer func() { _ = conn.SetWriteDeadline(time.Time{}) }()
	}
	_, err := io.WriteString(conn, fmt.Sprintf("%s%d %s\n", readyPrefix, uint64(generation), token))
	return err
}
