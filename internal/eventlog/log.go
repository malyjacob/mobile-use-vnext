// Package eventlog provides the bounded, whitelisted JSONL event sink.
// Business boundaries record facts once; the sink never carries user content,
// trees, commands, credentials or raw exception text.
package eventlog

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

const (
	// SchemaVersion is the fixed schema_version header value for JSONL lines.
	SchemaVersion = 1

	// ComponentService identifies device-service log records.
	ComponentService = "service"
	// ComponentMCP identifies device-mcp log records.
	ComponentMCP = "mcp"

	// DefaultQueueSize is the bounded in-memory event channel capacity.
	DefaultQueueSize = 1024
	// DefaultDropReportInterval throttles periodic eventlog.dropped warnings.
	DefaultDropReportInterval = 10 * time.Second
	// DefaultCloseTimeout bounds how long Close waits for writer drain.
	DefaultCloseTimeout = 200 * time.Millisecond
	// MaxStringBytes bounds every logged string value on a UTF-8 codepoint boundary.
	MaxStringBytes = 128
)

// Level is the event severity.
type Level int

const (
	Debug Level = iota
	Info
	Warn
	Error
)

func (l Level) String() string {
	switch l {
	case Debug:
		return "DEBUG"
	case Warn:
		return "WARN"
	case Error:
		return "ERROR"
	}
	return "INFO"
}

// Field is one whitelisted attribute.
type Field struct {
	Key   string
	Value any
}

// Str returns a string attribute.
func Str(key, value string) Field { return Field{Key: key, Value: value} }

// Int returns an integer attribute.
func Int(key string, value int) Field { return Field{Key: key, Value: value} }

// Int64 returns a 64-bit integer attribute.
func Int64(key string, value int64) Field { return Field{Key: key, Value: value} }

// Uint64 returns an unsigned 64-bit integer attribute.
func Uint64(key string, value uint64) Field { return Field{Key: key, Value: value} }

type frameRate float64

// FramesPerSecond returns the bounded screenshot sampling rate attribute.
func FramesPerSecond(value float64) Field {
	return Field{Key: "fps", Value: frameRate(value)}
}

// Bool returns a boolean attribute.
func Bool(key string, value bool) Field { return Field{Key: key, Value: value} }

// Duration returns a millisecond attribute; the key must be whitelisted.
func Duration(key string, value time.Duration) Field {
	return Field{Key: key, Value: value.Milliseconds()}
}

// TraceContext carries correlation identifiers through context.Context without
// coupling cancellation semantics.
type TraceContext struct {
	RequestID   string
	OperationID string
	Origin      string
}

type traceContextKey struct{}

// WithContext attaches non-empty fields of tc onto ctx, preserving any existing
// non-empty fields in ctx that are empty in tc.
func WithContext(ctx context.Context, tc TraceContext) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	merged := FromContext(ctx)
	if tc.RequestID != "" {
		merged.RequestID = tc.RequestID
	}
	if tc.OperationID != "" {
		merged.OperationID = tc.OperationID
	}
	if tc.Origin != "" {
		merged.Origin = tc.Origin
	}
	return context.WithValue(ctx, traceContextKey{}, merged)
}

// FromContext extracts the TraceContext attached to ctx, or the zero value.
func FromContext(ctx context.Context) TraceContext {
	if ctx == nil {
		return TraceContext{}
	}
	tc, _ := ctx.Value(traceContextKey{}).(TraceContext)
	return tc
}

// IsValidRequestID reports whether s matches ^[A-Za-z0-9_-]{1,64}$.
func IsValidRequestID(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// NewRequestID generates a new correlation ID matching "R" + 12 lowercase hex chars.
func NewRequestID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		var buf [13]byte
		buf[0] = 'R'
		v := uint64(time.Now().UnixNano())
		const hexDigits = "0123456789abcdef"
		for i := 12; i >= 1; i-- {
			buf[i] = hexDigits[v&0x0f]
			v >>= 4
		}
		return string(buf[:])
	}
	return "R" + hex.EncodeToString(b[:])
}

// reservedKeys cannot be written or overridden by business fields.
var reservedKeys = map[string]struct{}{
	"schema_version": {},
	"time":           {},
	"level":          {},
	"component":      {},
	"instance_id":    {},
	"seq":            {},
	"event":          {},
}

// allowedKeys is the single field whitelist. Adding a key requires deciding
// whether it can carry user content; identifiers, enums, booleans, counts and
// durations are safe, free text is not.
var allowedKeys = map[string]struct{}{
	// Core correlation, lifecycle, HTTP/MCP, queue and control facts.
	"active": {}, "action": {}, "app_instance": {}, "app_kind": {},
	"attempt": {}, "available": {}, "blocking_operation_id": {}, "bytes": {},
	"cache_hit": {}, "claimed": {}, "client_cancelled": {}, "code": {},
	"command_id": {}, "complete": {}, "count": {}, "display_generation": {},
	"display_id": {}, "dropped": {}, "end_sent": {}, "field": {},
	"generation": {}, "http_status": {}, "interactive": {}, "is_error": {},
	"kind": {}, "limit": {}, "locked": {}, "mode": {},
	"ms": {}, "observation_id": {}, "operation_id": {}, "origin": {},
	"outcome": {}, "phase": {}, "protocol_version": {}, "queue_depth": {},
	"reason": {}, "relax_level": {}, "request_id": {}, "result_mode": {},
	"reused": {}, "rotation": {}, "route": {}, "source": {},
	"state": {}, "stop_ready": {}, "stop_seq": {}, "task_id": {},
	"version": {}, "wait_ms": {}, "warning_count": {}, "work_revoked": {},
	// Managed shell execution facts. They are enums, booleans and counters;
	// commands, output text and paths are never whitelisted.
	"root": {}, "termination": {}, "exit_code": {}, "truncated": {},
	// Settle facts. They are a frame count and a completion flag, never tree
	// content. stop_reason is a closed enum and quality is a closed enum used
	// by the controlled-scroll revalidation fact.
	"samples": {}, "stable": {}, "stop_reason": {}, "quality": {},
	"sparse_samples": {}, "sparse_resolved": {},
	// Controlled-scroll plan/revalidation facts. Direction, amount, container
	// role and axis are closed enums; edges and proof flags are booleans;
	// anchors and coverage are counters. No ref, coordinate, label or tree is
	// ever whitelisted.
	"direction": {}, "amount": {}, "container_role": {}, "start_edge": {},
	"end_edge": {}, "container_proven": {}, "start_scope_proven": {},
	"end_scope_proven": {}, "anchors": {}, "coverage": {}, "dominant_axis": {},
	"execution": {}, "tasks": {}, "recents": {}, "display": {},
	// Coordinate point proof facts. The resolution state and completion flag
	// describe one pure-CPU decision; points, refs and labels are never
	// whitelisted.
	"proven": {},
	// Tree encoding facts. The format is the closed enum full/delta, never tree
	// content or a ref.
	"format": {},
	// Condition-wait facts. The trigger is a closed enum, never target or state text.
	"trigger": {},
	// Continuous image capture records only sample counts and image dimensions.
	"tool": {}, "fps": {}, "requested_frames": {}, "captured_frames": {},
	"dropped_frames": {}, "elapsed_ms": {}, "width": {}, "height": {},
	// Act post-action burst timing. Both are monotonic millisecond offsets; the
	// storyboard bytes, refs, tree content and error text are never logged.
	"capture_start_after_action_ms": {}, "capture_to_observation_ms": {},
	// Text primitive facts. issued/accepted are framework booleans of the
	// pinned set RPC; the three dispatch fields are closed enums. No input,
	// readback value, length or hash is ever whitelisted.
	"issued": {}, "accepted": {}, "stage": {},
	"focus_dispatch": {}, "write_dispatch": {}, "submit_dispatch": {},
	// Target revalidation and continuity facts. tier is the bounded integer
	// match level (1-5) and baseline_pool is the closed enum
	// primary/historical/full; a ref, a changed_ref, a text or a tree is never
	// whitelisted here.
	"tier": {}, "baseline_pool": {}, "strategy": {},
}

// Options configures a Logger created by NewWithOptions.
type Options struct {
	Out                io.Writer
	CloseSink          func() error
	Component          string
	InstanceID         string
	DropReportInterval time.Duration
}

type writeErrorCounter interface {
	WriteErrors() int64
}

type pendingEvent struct {
	ts            time.Time
	level         Level
	name          string
	encodedFields []byte
}

// Logger is a bounded, drop-counting JSONL event sink.
type Logger struct {
	componentJSON      []byte
	instanceIDJSON     []byte
	out                io.Writer
	outErrCounter      writeErrorCounter
	closeSink          func() error
	dropReportInterval time.Duration
	closeTimeout       time.Duration

	sendMu sync.Mutex
	closed bool
	ch     chan pendingEvent

	closedFast   atomic.Bool
	lost         atomic.Int64
	rejectedKeys atomic.Int64
	writeErrors  atomic.Int64

	done      chan struct{}
	closeOnce sync.Once
}

// New starts a logger writing service JSONL events to out. The queue is bounded;
// a slow sink drops events instead of blocking a STOP or device path.
func New(out io.Writer, serviceInstance string) *Logger {
	return NewWithOptions(Options{
		Out:        out,
		Component:  ComponentService,
		InstanceID: serviceInstance,
	})
}

// NewWithOptions starts a logger with explicit component, instance ID, sink
// closer and drop-report interval.
func NewWithOptions(opts Options) *Logger {
	component := sanitize(opts.Component)
	if component == "" {
		component = ComponentService
	}
	componentJSON := appendQuotedTruncated(nil, component)

	var instanceIDJSON []byte
	if opts.InstanceID != "" {
		instanceIDJSON = append(instanceIDJSON, `,"instance_id":`...)
		instanceIDJSON = appendQuotedTruncated(instanceIDJSON, opts.InstanceID)
	}

	interval := opts.DropReportInterval
	if interval <= 0 {
		interval = DefaultDropReportInterval
	}

	errCounter, _ := opts.Out.(writeErrorCounter)

	l := &Logger{
		componentJSON:      componentJSON,
		instanceIDJSON:     instanceIDJSON,
		out:                opts.Out,
		outErrCounter:      errCounter,
		closeSink:          opts.CloseSink,
		dropReportInterval: interval,
		closeTimeout:       DefaultCloseTimeout,
		ch:                 make(chan pendingEvent, DefaultQueueSize),
		done:               make(chan struct{}),
	}
	go l.run()
	return l
}

func (l *Logger) run() {
	// LIFO order: closeSink executes first, then done is closed.
	defer close(l.done)
	defer func() {
		if l.closeSink != nil {
			_ = l.closeSink()
		}
	}()

	var writeSeq uint64
	var lastReportedLost int64
	var lastReportAt time.Time
	var lineBuf []byte

	emitDropped := func(now time.Time) {
		cur := l.lost.Load()
		if cur <= lastReportedLost {
			return
		}
		delta := cur - lastReportedLost
		writeSeq++
		lineBuf = l.encodeHead(lineBuf[:0], now, Warn, "eventlog.dropped", writeSeq)
		lineBuf = append(lineBuf, `,"dropped":`...)
		lineBuf = strconv.AppendInt(lineBuf, cur, 10)
		lineBuf = append(lineBuf, `,"count":`...)
		lineBuf = strconv.AppendInt(lineBuf, delta, 10)
		lineBuf = append(lineBuf, '}', '\n')
		l.writeLine(lineBuf)
		lastReportedLost = cur
		lastReportAt = now
	}

	for rec := range l.ch {
		if l.lost.Load() > lastReportedLost {
			now := time.Now().UTC()
			if lastReportAt.IsZero() || now.Sub(lastReportAt) >= l.dropReportInterval {
				emitDropped(now)
			}
		}
		writeSeq++
		lineBuf = l.encodeHead(lineBuf[:0], rec.ts, rec.level, rec.name, writeSeq)
		lineBuf = append(lineBuf, rec.encodedFields...)
		lineBuf = append(lineBuf, '}', '\n')
		l.writeLine(lineBuf)
	}
	emitDropped(time.Now().UTC())
}

func (l *Logger) writeLine(line []byte) {
	if l.out == nil {
		return
	}
	if _, err := l.out.Write(line); err != nil {
		// If the sink tracks its own WriteErrors (e.g. RotatingFile), avoid
		// double-counting; otherwise count the returned write error here.
		if l.outErrCounter == nil {
			l.writeErrors.Add(1)
		}
	}
}

func (l *Logger) encodeHead(dst []byte, ts time.Time, level Level, name string, seq uint64) []byte {
	dst = append(dst, `{"schema_version":`...)
	dst = strconv.AppendInt(dst, SchemaVersion, 10)
	dst = append(dst, `,"time":"`...)
	dst = ts.UTC().AppendFormat(dst, time.RFC3339Nano)
	dst = append(dst, `","level":"`...)
	dst = append(dst, level.String()...)
	dst = append(dst, `","component":`...)
	dst = append(dst, l.componentJSON...)
	dst = append(dst, l.instanceIDJSON...)
	dst = append(dst, `,"seq":`...)
	dst = strconv.AppendUint(dst, seq, 10)
	dst = append(dst, `,"event":`...)
	dst, _ = jsontext.AppendQuote(dst, name)
	return dst
}

// Event records one event without a context. It never blocks on the sink.
func (l *Logger) Event(level Level, name string, fields ...Field) {
	l.EventCtx(nil, level, name, fields...)
}

// EventCtx records one event, merging TraceContext fields from ctx when not
// overridden by explicit fields. It never blocks on the sink and never panics
// if called concurrently with Close.
func (l *Logger) EventCtx(ctx context.Context, level Level, name string, fields ...Field) {
	if l == nil || l.closedFast.Load() {
		return
	}
	ts := time.Now().UTC()
	safeName := sanitize(name)
	encoded := l.encodeFields(FromContext(ctx), fields)

	rec := pendingEvent{
		ts:            ts,
		level:         level,
		name:          safeName,
		encodedFields: encoded,
	}

	l.sendMu.Lock()
	if l.closed {
		l.sendMu.Unlock()
		return
	}
	select {
	case l.ch <- rec:
	default:
		l.lost.Add(1)
	}
	l.sendMu.Unlock()
}

func (l *Logger) encodeFields(tc TraceContext, fields []Field) []byte {
	var stack [16]Field
	resolved := stack[:0]
	if tc.RequestID != "" {
		resolved = append(resolved, Field{Key: "request_id", Value: tc.RequestID})
	}
	if tc.OperationID != "" {
		resolved = append(resolved, Field{Key: "operation_id", Value: tc.OperationID})
	}
	if tc.Origin != "" {
		resolved = append(resolved, Field{Key: "origin", Value: tc.Origin})
	}

	var rejected int64
	for _, field := range fields {
		if _, reserved := reservedKeys[field.Key]; reserved {
			rejected++
			continue
		}
		if _, ok := allowedKeys[field.Key]; !ok {
			rejected++
			continue
		}
		if field.Key == "trigger" {
			switch field.Value {
			case "exists", "absent", "unique", "stable", "elapsed", "timeout":
			default:
				rejected++
				continue
			}
		}
		found := false
		for i := range resolved {
			if resolved[i].Key == field.Key {
				resolved[i].Value = field.Value
				found = true
				break
			}
		}
		if !found {
			resolved = append(resolved, field)
		}
	}
	if rejected > 0 {
		l.rejectedKeys.Add(rejected)
	}
	if len(resolved) == 0 {
		return nil
	}

	out := make([]byte, 0, len(resolved)*24)
	for _, field := range resolved {
		out = append(out, ',')
		out, _ = jsontext.AppendQuote(out, field.Key)
		out = append(out, ':')
		out = appendValue(out, field.Value)
	}
	return out
}

// Close stops accepting new events and waits up to 200ms for the writer
// goroutine to drain and close the sink. On timeout it returns immediately
// without touching the sink.
func (l *Logger) Close() {
	if l == nil {
		return
	}
	l.closeOnce.Do(func() {
		l.closedFast.Store(true)
		l.sendMu.Lock()
		l.closed = true
		close(l.ch)
		l.sendMu.Unlock()

		timeout := l.closeTimeout
		if timeout <= 0 {
			timeout = DefaultCloseTimeout
		}
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		select {
		case <-l.done:
		case <-timer.C:
		}
	})
}

// Lost returns the number of dropped events due to a full queue.
func (l *Logger) Lost() int64 {
	if l == nil {
		return 0
	}
	return l.lost.Load()
}

// RejectedKeys returns the total number of rejected (non-whitelisted or
// reserved) business field entries encountered by this logger.
func (l *Logger) RejectedKeys() int64 {
	if l == nil {
		return 0
	}
	return l.rejectedKeys.Load()
}

// WriteErrors returns the number of sink write failures recorded.
func (l *Logger) WriteErrors() int64 {
	if l == nil {
		return 0
	}
	errs := l.writeErrors.Load()
	if l.outErrCounter != nil {
		errs += l.outErrCounter.WriteErrors()
	}
	return errs
}

func appendValue(dst []byte, v any) []byte {
	switch value := v.(type) {
	case string:
		return appendQuotedTruncated(dst, value)
	case bool:
		if value {
			return append(dst, "true"...)
		}
		return append(dst, "false"...)
	case int:
		return strconv.AppendInt(dst, int64(value), 10)
	case int64:
		return strconv.AppendInt(dst, value, 10)
	case uint64:
		return strconv.AppendUint(dst, value, 10)
	case frameRate:
		f := float64(value)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return append(dst, `"?"`...)
		}
		return strconv.AppendFloat(dst, f, 'g', -1, 64)
	case time.Duration:
		return strconv.AppendInt(dst, value.Milliseconds(), 10)
	default:
		return append(dst, `"?"`...)
	}
}

func appendQuotedTruncated(dst []byte, value string) []byte {
	truncated := truncateUTF8Bytes(value, MaxStringBytes)
	out, _ := jsontext.AppendQuote(dst, truncated)
	return out
}

func truncateUTF8Bytes(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 0 {
		return ""
	}
	cut := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		cut = i
	}
	_, size := utf8.DecodeRuneInString(s[cut:])
	if cut+size <= maxBytes {
		return s[:cut+size]
	}
	return s[:cut]
}

func sanitize(name string) string {
	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// ParseLine decodes one single-line JSONL event object using encoding/json/v2.
func ParseLine(line []byte) (map[string]any, error) {
	trimmed := bytes.TrimRight(line, "\r\n")
	if len(bytes.TrimSpace(trimmed)) == 0 {
		return nil, errors.New("eventlog: empty line")
	}
	if bytes.IndexAny(trimmed, "\r\n") >= 0 {
		return nil, errors.New("eventlog: line contains embedded newline")
	}
	var out map[string]any
	if err := jsonv2.Unmarshal(trimmed, &out); err != nil {
		return nil, err
	}
	if out == nil {
		return nil, errors.New("eventlog: line is not a JSON object")
	}
	return out, nil
}

// ParseLines decodes all non-empty JSONL lines in text.
func ParseLines(text string) ([]map[string]any, error) {
	rawLines := strings.Split(text, "\n")
	out := make([]map[string]any, 0, len(rawLines))
	for _, raw := range rawLines {
		raw = strings.TrimSuffix(raw, "\r")
		if raw == "" {
			continue
		}
		ev, err := ParseLine([]byte(raw))
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, nil
}
