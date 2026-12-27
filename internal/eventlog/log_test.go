package eventlog

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func TestSubmitDispatchAndContinuityKeysAreWhitelisted(t *testing.T) {
	var out bytes.Buffer
	logger := New(&out, "svc")
	logger.Event(Info, "engine.text.finished",
		Str("focus_dispatch", "dispatched"),
		Str("write_dispatch", "dispatched"),
		Str("submit_dispatch", "not_attempted"),
		Str("outcome", "partial"),
		Str("stage", "submit"),
		Str("reason", "submit_target_unconfirmed"),
		Int("count", 0),
		Int("tier", 4),
		Str("baseline_pool", "historical"),
	)
	logger.Event(Info, "engine.text.finished", Str("enter_dispatch", "dispatched"))
	logger.Close()

	events, err := ParseLines(out.String())
	if err != nil {
		t.Fatalf("ParseLines failed: %v\n%s", err, out.String())
	}
	if len(events) != 2 {
		t.Fatalf("event count = %d, want 2", len(events))
	}
	ev := events[0]
	for k, want := range map[string]any{
		"schema_version":  float64(SchemaVersion),
		"level":           "INFO",
		"component":       ComponentService,
		"instance_id":     "svc",
		"seq":             float64(1),
		"event":           "engine.text.finished",
		"submit_dispatch": "not_attempted",
		"focus_dispatch":  "dispatched",
		"write_dispatch":  "dispatched",
		"outcome":         "partial",
		"stage":           "submit",
		"reason":          "submit_target_unconfirmed",
		"count":           float64(0),
		"tier":            float64(4),
		"baseline_pool":   "historical",
	} {
		if got := ev[k]; got != want {
			t.Fatalf("events[0][%q] = %#v, want %#v", k, got, want)
		}
	}
	if _, err := time.Parse(time.RFC3339Nano, ev["time"].(string)); err != nil {
		t.Fatalf("invalid RFC3339Nano time %v: %v", ev["time"], err)
	}
	if got := events[1]["seq"]; got != float64(2) {
		t.Fatalf("events[1].seq = %#v, want 2", got)
	}
	if _, ok := events[1]["enter_dispatch"]; ok {
		t.Fatalf("retired enter_dispatch survived whitelist: %#v", events[1])
	}
	if logger.RejectedKeys() != 1 {
		t.Fatalf("RejectedKeys() = %d, want 1", logger.RejectedKeys())
	}
}

func TestHeaderOrderAndOmitEmptyInstanceID(t *testing.T) {
	var out bytes.Buffer
	logger := NewWithOptions(Options{
		Out:       &out,
		Component: ComponentMCP,
	})
	logger.Event(Debug, "mcp.start", Str("mode", "http"), Int("count", 14), Uint64("stop_seq", 9))
	logger.Close()

	line := strings.TrimSuffix(out.String(), "\n")
	if strings.Contains(line, `"instance_id"`) {
		t.Fatalf("empty instance_id must be omitted: %s", line)
	}
	// Verify fixed reserved header order.
	markers := []string{
		`{"schema_version":1,`,
		`"time":"`,
		`","level":"DEBUG","component":"mcp","seq":1,"event":"mcp.start"`,
		`"mode":"http"`,
		`"count":14`,
		`"stop_seq":9`,
	}
	pos := 0
	for _, m := range markers {
		idx := strings.Index(line[pos:], m)
		if idx < 0 {
			t.Fatalf("line missing ordered marker %q after offset %d:\n%s", m, pos, line)
		}
		pos += idx + len(m)
	}
}

func TestReservedKeysCannotBeOverwritten(t *testing.T) {
	var out bytes.Buffer
	logger := New(&out, "real-inst")
	logger.Event(Info, "real.event",
		Int("schema_version", 999),
		Str("time", "bad-time"),
		Str("level", "ERROR"),
		Str("component", "fake"),
		Str("instance_id", "fake-inst"),
		Uint64("seq", 999),
		Str("event", "fake.event"),
		Int("count", 1),
	)
	logger.Close()

	events, err := ParseLines(out.String())
	if err != nil {
		t.Fatalf("ParseLines failed: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	ev := events[0]
	if ev["schema_version"] != float64(1) ||
		ev["level"] != "INFO" ||
		ev["component"] != ComponentService ||
		ev["instance_id"] != "real-inst" ||
		ev["seq"] != float64(1) ||
		ev["event"] != "real.event" ||
		ev["count"] != float64(1) {
		t.Fatalf("reserved header overwritten: %#v", ev)
	}
	if ev["time"] == "bad-time" {
		t.Fatalf("time header overwritten: %#v", ev)
	}
	if got := logger.RejectedKeys(); got != 7 {
		t.Fatalf("RejectedKeys() = %d, want 7", got)
	}
}

func TestTraceContextAndPrecedenceAndDeduplication(t *testing.T) {
	var out bytes.Buffer
	logger := New(&out, "svc")

	ctx := WithContext(context.Background(), TraceContext{
		RequestID:   "R0123456789ab",
		OperationID: "P1_2",
		Origin:      "P1_1",
	})
	// Merging preserves unset fields.
	ctx2 := WithContext(ctx, TraceContext{OperationID: "P1_3"})
	tc := FromContext(ctx2)
	if tc.RequestID != "R0123456789ab" || tc.OperationID != "P1_3" || tc.Origin != "P1_1" {
		t.Fatalf("unexpected merged TraceContext: %+v", tc)
	}

	logger.EventCtx(ctx2, Info, "op.finished",
		Str("operation_id", "P1_override"),
		Int("count", 1),
		Int("count", 7),
	)
	logger.Close()

	events, err := ParseLines(out.String())
	if err != nil {
		t.Fatalf("ParseLines failed: %v", err)
	}
	ev := events[0]
	if ev["request_id"] != "R0123456789ab" ||
		ev["operation_id"] != "P1_override" ||
		ev["origin"] != "P1_1" ||
		ev["count"] != float64(7) {
		t.Fatalf("unexpected event fields: %#v", ev)
	}
	raw := out.String()
	if strings.Count(raw, `"count":`) != 1 || strings.Count(raw, `"operation_id":`) != 1 {
		t.Fatalf("duplicate keys emitted in JSONL line: %s", raw)
	}
}

func TestRequestIDHelpers(t *testing.T) {
	for _, valid := range []string{"R0123456789ab", "abc_DEF-123", strings.Repeat("a", 64)} {
		if !IsValidRequestID(valid) {
			t.Fatalf("expected valid request_id: %q", valid)
		}
	}
	for _, invalid := range []string{"", strings.Repeat("a", 65), "bad id", "bad/id", "中文"} {
		if IsValidRequestID(invalid) {
			t.Fatalf("expected invalid request_id: %q", invalid)
		}
	}
	id := NewRequestID()
	if !strings.HasPrefix(id, "R") || len(id) != 13 || !IsValidRequestID(id) {
		t.Fatalf("unexpected NewRequestID() = %q", id)
	}
}

func TestActAutoRecoveryStrategyIsWhitelisted(t *testing.T) {
	var out bytes.Buffer
	logger := New(&out, "")
	logger.Event(Debug, "act.auto_recovery", Str("strategy", "text_rebind"), Int("attempt", 2))
	logger.Close()

	events, err := ParseLines(out.String())
	if err != nil {
		t.Fatalf("ParseLines failed: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	if events[0]["event"] != "act.auto_recovery" ||
		events[0]["strategy"] != "text_rebind" ||
		events[0]["attempt"] != float64(2) {
		t.Fatalf("unexpected recovery event: %#v", events[0])
	}
}

func TestWhitelistDropsUncontrolledAndZombieKeys(t *testing.T) {
	forbidden := []string{
		// Sensitive content keys.
		"changed_ref", "ref", "scope_ref", "ancestor_ref", "blocking_refs", "original_ref", "recovered_ref",
		"text", "value", "readback", "command", "output", "tree", "delta",
		"message", "detail", "error_text", "candidates", "user", "token",
		// 12 retired zombie keys.
		"agent", "base", "can_start", "cleanup", "closure", "connected",
		"delivery", "queued", "revision", "role", "service_instance", "session",
	}
	var out bytes.Buffer
	logger := New(&out, "")
	fields := make([]Field, 0, len(forbidden))
	for _, key := range forbidden {
		fields = append(fields, Str(key, "secret-value"))
	}
	logger.Event(Info, "act.target_changed", fields...)
	logger.Close()

	events, err := ParseLines(out.String())
	if err != nil {
		t.Fatalf("ParseLines failed: %v", err)
	}
	ev := events[0]
	for _, key := range forbidden {
		if _, exists := ev[key]; exists {
			t.Fatalf("forbidden/zombie key %q reached the log: %#v", key, ev)
		}
	}
	if strings.Contains(out.String(), "secret-value") {
		t.Fatalf("free-text value reached the log:\n%s", out.String())
	}
	if logger.RejectedKeys() != int64(len(forbidden)) {
		t.Fatalf("RejectedKeys() = %d, want %d", logger.RejectedKeys(), len(forbidden))
	}
}

func TestFieldFormattingUTF8TruncationAndNonFiniteFPS(t *testing.T) {
	var out bytes.Buffer
	logger := New(&out, "")

	// 43 * 3 bytes = 129 bytes; must truncate cleanly to 42 runes (126 bytes).
	cjk := strings.Repeat("中", 43)
	// 1 + 43 * 3 = 130 bytes; must truncate cleanly to 1 + 42*3 = 127 bytes.
	mixed := "a" + cjk
	// 32 * 4 = 128 bytes fits; 33 * 4 = 132 bytes truncates to 128 bytes.
	emoji := strings.Repeat("😀", 33)

	logger.Event(Warn, "engine.capture",
		Bool("proven", true),
		Int("coverage", 42),
		Uint64("stop_seq", math.MaxUint64),
		Duration("ms", 1500*time.Millisecond),
		Str("phase", "a\nb\r\"c"),
		Str("reason", cjk),
		Str("code", mixed),
		Str("outcome", emoji),
		Field{Key: "state", Value: 1.5},
	)
	logger.Event(Info, "obs.fps", FramesPerSecond(math.NaN()))
	logger.Event(Info, "obs.fps", FramesPerSecond(math.Inf(1)))
	logger.Event(Info, "obs.fps", FramesPerSecond(math.Inf(-1)))
	logger.Event(Info, "obs.fps", FramesPerSecond(12.5))
	logger.Close()

	rawLines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(rawLines) != 5 {
		t.Fatalf("line count = %d, want 5:\n%s", len(rawLines), out.String())
	}
	for _, rl := range rawLines {
		if strings.ContainsAny(rl, "\r\n") {
			t.Fatalf("raw newline inside JSONL line: %q", rl)
		}
		if !utf8.ValidString(rl) {
			t.Fatalf("invalid UTF-8 in JSONL line: %q", rl)
		}
	}

	events, err := ParseLines(out.String())
	if err != nil {
		t.Fatalf("ParseLines failed: %v", err)
	}
	ev := events[0]
	if ev["proven"] != true || ev["coverage"] != float64(42) || ev["ms"] != float64(1500) || ev["state"] != "?" {
		t.Fatalf("unexpected formatted fields: %#v", ev)
	}
	if ev["phase"] != "a\nb\r\"c" {
		t.Fatalf("escaped string round-trip mismatch: %q", ev["phase"])
	}
	if got := ev["reason"].(string); !utf8.ValidString(got) || len(got) != 126 {
		t.Fatalf("CJK truncation len=%d valid=%v", len(got), utf8.ValidString(got))
	}
	if got := ev["code"].(string); !utf8.ValidString(got) || len(got) != 127 {
		t.Fatalf("mixed truncation len=%d valid=%v", len(got), utf8.ValidString(got))
	}
	if got := ev["outcome"].(string); !utf8.ValidString(got) || len(got) != 128 {
		t.Fatalf("emoji truncation len=%d valid=%v", len(got), utf8.ValidString(got))
	}
	if !strings.Contains(rawLines[0], `"stop_seq":18446744073709551615`) {
		t.Fatalf("uint64 precision lost in raw line: %s", rawLines[0])
	}

	if events[1]["fps"] != "?" || events[2]["fps"] != "?" || events[3]["fps"] != "?" {
		t.Fatalf("non-finite fps not encoded as '?': %#v %#v %#v", events[1]["fps"], events[2]["fps"], events[3]["fps"])
	}
	if events[4]["fps"] != float64(12.5) {
		t.Fatalf("finite fps = %#v, want 12.5", events[4]["fps"])
	}
}

func TestEventNameSanitization(t *testing.T) {
	var out bytes.Buffer
	logger := New(&out, "")
	logger.Event(Info, "engine.text finished=oops\nnext", Int("count", 1))
	logger.Close()

	events, err := ParseLines(out.String())
	if err != nil {
		t.Fatalf("ParseLines failed: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	if events[0]["event"] != "engine.text_finished_oops_next" {
		t.Fatalf("event name was not sanitized: %#v", events[0]["event"])
	}
	if events[0]["count"] != float64(1) {
		t.Fatalf("unexpected count: %#v", events[0]["count"])
	}
}

func TestBoundedQueueDropsAndEmitsDroppedEvents(t *testing.T) {
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	sink := &gatedWriter{gate: gate, entered: entered}
	logger := NewWithOptions(Options{
		Out:                sink,
		Component:          ComponentService,
		DropReportInterval: 10 * time.Millisecond,
	})

	// Trigger writer to block inside sink.Write.
	logger.Event(Info, "engine.first", Int("count", 0))
	<-entered

	for i := 1; i <= 4096; i++ {
		logger.Event(Info, "engine.capture", Int("count", i))
	}
	lost := logger.Lost()
	if lost == 0 {
		t.Fatal("a blocked writer did not drop any event; the queue is unbounded")
	}

	close(gate)
	logger.Close()

	events, err := ParseLines(sink.String())
	if err != nil {
		t.Fatalf("ParseLines failed: %v", err)
	}
	var prevSeq uint64
	var sawDropped bool
	var sumDelta int64
	var lastCumulative int64
	for _, ev := range events {
		seq := uint64(ev["seq"].(float64))
		if seq <= prevSeq {
			t.Fatalf("seq not strictly monotonic: %d after %d", seq, prevSeq)
		}
		prevSeq = seq
		if ev["event"] == "eventlog.dropped" {
			sawDropped = true
			if ev["level"] != "WARN" {
				t.Fatalf("eventlog.dropped level = %v, want WARN", ev["level"])
			}
			lastCumulative = int64(ev["dropped"].(float64))
			sumDelta += int64(ev["count"].(float64))
		}
	}
	if !sawDropped {
		t.Fatal("expected at least one eventlog.dropped event")
	}
	if lastCumulative != lost || sumDelta != lost {
		t.Fatalf("dropped accounting mismatch: lost=%d lastCumulative=%d sumDelta=%d", lost, lastCumulative, sumDelta)
	}
}

func TestConcurrentEventCtxAndCloseNeverPanics(t *testing.T) {
	for iter := 0; iter < 50; iter++ {
		var sinkClosed atomic.Int32
		var buf syncBuffer
		logger := NewWithOptions(Options{
			Out: &buf,
			CloseSink: func() error {
				sinkClosed.Add(1)
				return nil
			},
			Component:  ComponentService,
			InstanceID: "race-test",
		})
		ctx := WithContext(context.Background(), TraceContext{RequestID: "R000000000001", OperationID: "P1_1"})
		var wg sync.WaitGroup
		for g := 0; g < 8; g++ {
			wg.Add(1)
			go func(id int) {
				defer wg.Done()
				for i := 0; i < 200; i++ {
					logger.EventCtx(ctx, Info, "engine.concurrent", Int("count", id*1000+i))
				}
			}(g)
		}
		time.Sleep(time.Millisecond)
		logger.Close()
		wg.Wait()
		if sinkClosed.Load() != 1 {
			t.Fatalf("iter %d: CloseSink called %d times, want 1", iter, sinkClosed.Load())
		}
	}
}

func TestCloseReturnsWithin200msOnBlockedSink(t *testing.T) {
	gate := make(chan struct{})
	entered := make(chan struct{}, 1)
	var sinkClosed atomic.Bool
	sink := &gatedWriter{gate: gate, entered: entered}
	logger := NewWithOptions(Options{
		Out: sink,
		CloseSink: func() error {
			sinkClosed.Store(true)
			return nil
		},
	})
	logger.Event(Info, "engine.block")
	<-entered

	start := time.Now()
	logger.Close()
	elapsed := time.Since(start)
	if elapsed < 150*time.Millisecond || elapsed > 600*time.Millisecond {
		t.Fatalf("Close() elapsed = %v, want bounded ~200ms", elapsed)
	}
	if sinkClosed.Load() {
		t.Fatal("Close() must not close sink while writer goroutine is blocked")
	}
	close(gate)
}

func TestWriteErrorsCountedForRawWriter(t *testing.T) {
	logger := New(errWriter{}, "svc")
	logger.Event(Info, "engine.write_fail")
	logger.Close()
	if logger.WriteErrors() != 1 {
		t.Fatalf("WriteErrors() = %d, want 1", logger.WriteErrors())
	}
}

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

type gatedWriter struct {
	gate    chan struct{}
	entered chan struct{}
	once    sync.Once
	mu      sync.Mutex
	buf     bytes.Buffer
}

func (w *gatedWriter) Write(p []byte) (int, error) {
	w.once.Do(func() {
		if w.entered != nil {
			w.entered <- struct{}{}
		}
	})
	<-w.gate
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

func (w *gatedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func TestNilLoggerIsSafe(t *testing.T) {
	var logger *Logger
	logger.Event(Error, "engine.stop", Str("reason", "client_end"))
	logger.EventCtx(context.Background(), Error, "engine.stop", Str("reason", "client_end"))
	logger.Close()
	if got := logger.Lost(); got != 0 {
		t.Fatalf("nil logger lost = %d", got)
	}
	if got := logger.RejectedKeys(); got != 0 {
		t.Fatalf("nil logger rejected = %d", got)
	}
	if got := logger.WriteErrors(); got != 0 {
		t.Fatalf("nil logger writeErrors = %d", got)
	}
}

func TestParseLineRejectsMalformedInputs(t *testing.T) {
	for _, bad := range []string{
		"",
		"   ",
		"null",
		`[]`,
		`{"a":1}{"b":2}`,
		"{\"a\":1}\n{\"b\":2}",
	} {
		if _, err := ParseLine([]byte(bad)); err == nil {
			t.Fatalf("ParseLine(%q) unexpectedly succeeded", bad)
		}
	}
}

func TestWaitTriggerEnumOnly(t *testing.T) {
	var out bytes.Buffer
	l := New(&out, "svc")
	for _, trigger := range []string{"exists", "unique", "absent", "stable", "elapsed", "timeout", "untrusted-body"} {
		l.Event(Info, "wait.done", Str("trigger", trigger))
	}
	l.Close()
	if strings.Contains(out.String(), "untrusted-body") || strings.Count(out.String(), `"trigger":`) != 6 {
		t.Fatal("closed trigger vocabulary lost")
	}
}

func TestSparseSettleKeysAreWhitelisted(t *testing.T) {
	var out bytes.Buffer
	l := New(&out, "svc")
	l.Event(Debug, "observation.settle",
		Str("operation_id", "P1"),
		Str("phase", "open_app"),
		Int("samples", 5),
		Bool("stable", true),
		Str("stop_reason", "stable"),
		Int("sparse_samples", 3),
		Bool("sparse_resolved", true),
	)
	l.Close()

	events, err := ParseLines(out.String())
	if err != nil {
		t.Fatalf("ParseLines failed: %v\n%s", err, out.String())
	}
	if len(events) != 1 {
		t.Fatalf("event count = %d, want 1", len(events))
	}
	if events[0]["sparse_samples"] != float64(3) || events[0]["sparse_resolved"] != true {
		t.Fatalf("unexpected sparse settle fields: %#v", events[0])
	}
	if l.RejectedKeys() != 0 {
		t.Fatalf("RejectedKeys() = %d, want 0", l.RejectedKeys())
	}
}
