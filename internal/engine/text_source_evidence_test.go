package engine

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestTextSubmitRefClearedBeforeTap(t *testing.T) {
	b := submitTextInputBounds()
	before := submitTextPageStep(b, "", true, true)
	h, d, o, r, root := newSubmitTextHarness(t, before)
	h.device.scriptCaptures(before, before, before)
	d.setSteps = []textSetStep{{result: exactText("hello")}}
	d.getSteps = []textGetStep{{result: exactText("")}}
	yes := true
	result := h.actWith(t, "Pcleared", submitTextActRequest(o, r, "hello", &yes, proposalFindLabel(t, root, "Search").Ref))
	tap, set, _, key := d.counts()
	if result.Outcome != OutcomePartial || tap != 0 || key != 0 || set != 1 {
		t.Fatalf("outcome=%s tap=%d key=%d set=%d", result.Outcome, tap, key, set)
	}
	requireSubmitTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputNotExecuted)
}

const sourceRequest = " 😀 "

func sampleSource(value, event string, seq, k int) device.TextResult {
	r := exactText(value)
	r.Evidence = &device.TextEvidence{Start: k, End: k, Position: k, Seq: seq, Event: event, Stable: true, Selectable: true, Listening: true}
	return r
}

type selectionFixture struct {
	*textEvDevice
	positions []int
	mode      string
	cancel    func()
	closed    bool
}

func (d *selectionFixture) CloseSourceText(_ context.Context, target device.TextTarget) error {
	d.closed = len(target.Watch) == 32
	return nil
}
func (d *selectionFixture) SelectSourceText(_ context.Context, target device.TextTarget, pos int, move bool) (device.TextResult, error) {
	d.positions = append(d.positions, pos)
	if move && d.cancel != nil {
		d.cancel()
	}
	r := sampleSource("label, 😀", "exact", 2, pos)
	if d.mode == "silent" {
		r.Evidence.Event = "none"
	}
	return r, nil
}

func TestTextSourceWriteEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, outcome    string
		auto             bool
		selections, keys int
	}{
		{"fast", OutcomeExecuted, true, 0, 1}, {"passive", OutcomeExecuted, true, 0, 1}, {"probe", OutcomeExecuted, true, 2, 1},
		{"silent", OutcomeUncertain, false, 2, 0}, {"stale", OutcomePartial, true, 2, 0},
		{"conflict", OutcomeUncertain, false, 0, 0}, {"range", OutcomeUncertain, false, 0, 0},
		{"drift", OutcomePartial, true, 0, 0}, {"lost", OutcomeUncertain, false, 0, 0},
		{"restore", OutcomeUncertain, false, 2, 0}, {"submitRestore", OutcomeUncertain, true, 2, 0},
		{"stop", OutcomeUncertain, true, 1, 0}, {"mixed", OutcomeUncertain, true, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := sourceBindingPage(bindingSourceA, true, false, false)
			h, dev, o, ref := newTextRefNoTapHarness(t, page)
			d := &selectionFixture{textEvDevice: dev, mode: tc.name}
			h.engine.dev = d
			h.device.scriptCaptures(page, page)
			base := sampleSource("label, 😀", "changed", 1, 4)
			at := sampleSource("label, 😀", "exact", 2, 0)
			end := sampleSource("label, 😀", "exact", 3, 4)
			read := func(r device.TextResult) { dev.getSteps = append(dev.getSteps, textGetStep{result: r}) }
			switch tc.name {
			case "fast", "drift":
				base = sampleSource(sourceRequest, "none", 0, 4)
				if tc.name == "drift" {
					read(sampleSource("", "empty", 1, 0))
				} else {
					read(base)
				}
			case "passive", "submitRestore":
				base.Evidence.Event = "exact"
			case "silent":
				at.Evidence.Event = "none"
				end.Evidence.Event = "none"
			case "conflict":
				base.Evidence.Conflict = true
			case "range":
				base.Evidence.Start = 1
			case "lost":
				base.Evidence.Listening = false
				base.Evidence.Event = "lost"
			case "mixed":
				at.Evidence.Event = "mismatch"
				at.Evidence.Conflict = true
			case "stop":
				d.cancel = func() { h.engine.mu.Lock(); defer h.engine.mu.Unlock(); h.engine.work.Cancel() }
			}
			dev.setSteps = []textSetStep{{result: base}}
			for range 3 {
				read(base)
			}
			if tc.name == "submitRestore" {
				read(sampleSource("label, 😀", "changed", 2, 4))
			}
			if tc.selections > 0 {
				read(at)
				if tc.name == "restore" || tc.name == "submitRestore" {
					read(at)
				} else {
					read(end)
				}
				if tc.name == "stale" {
					read(sampleSource("label, 😀", "changed", 4, 4))
				}
			}
			result := h.actWith(t, "PsourceEvidence", textFlowRequest(o, ref, sourceRequest, &tc.auto))
			if result.Outcome != tc.outcome || len(d.positions) != tc.selections || tc.name != "stop" && !d.closed {
				t.Fatalf("got %s error=%+v selection=%v closed=%t", result.Outcome, result.Error, d.positions, d.closed)
			}
			if len(d.positions) == 2 && (d.positions[0] != 0 || d.positions[1] != 4) {
				t.Fatalf("wrong UTF-16 selection %v", d.positions)
			}
			requireTextRefNoTapDispatch(t, dev, 0, 1, tc.keys)
			if tc.name == "fast" {
				if _, _, gets, _ := dev.counts(); gets != 1 {
					t.Fatalf("fast reads=%d", gets)
				}
			}
			if tc.name == "restore" || tc.name == "submitRestore" || tc.name == "stop" {
				if result.TextInput == nil || result.TextInput.SelectionRestore != protocol.TextInputUncertain {
					t.Fatalf("lost restoration fact: %+v", result.TextInput)
				}
				if tc.name == "submitRestore" {
					requireSubmitTextInput(t, result, protocol.TextInputExecuted, protocol.TextInputNotExecuted)
				}
			} else if !tc.auto && result.TextInput != nil {
				t.Fatal("unexpected selection warning")
			}
		})
	}
}

func TestTextRejectedSetRequiresIndependentRead(t *testing.T) {
	b := submitTextInputBounds()
	h, dev, o, ref := newTextEvidenceHarness(t, b)
	h.device.scriptCaptures(textFlowBuild(0, b, "", true))
	dev.setSteps = []textSetStep{{result: exactTextNoAccept("hello")}}
	dev.getSteps = []textGetStep{{result: exactText("hello")}}
	no := false
	result := h.actWith(t, "PnoAccept", textFlowRequest(o, ref, "hello", &no))
	if _, _, reads, _ := dev.counts(); reads != 1 || result.Outcome != OutcomeExecuted {
		t.Fatalf("reads=%d outcome=%s", reads, result.Outcome)
	}
}

type clockSourceDevice struct {
	Device
	read func(context.Context) device.TextResult
}

func (d clockSourceDevice) GetTextOnDisplay(ctx context.Context, _ device.TextTarget) (device.TextResult, error) {
	return d.read(ctx), ctx.Err()
}

func TestTextSourceClock(t *testing.T) {
	for _, name := range []string{"fast", "recover", "timeout", "unstable", "passive", "late600", "late1250", "noBudget"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				w := &workState{Ctx: context.Background()}
				e := &Engine{work: w, deviceReady: true, session: &sessionState{ExpiresAt: start.Add(time.Minute)}}
				initial := sampleSource("masked", "exact", 1, 4)
				exact := sampleSource(sourceRequest, "none", 0, 4)
				reads := 0
				e.dev = clockSourceDevice{read: func(ctx context.Context) device.TextResult {
					reads++
					switch name {
					case "timeout":
						<-ctx.Done()
					case "recover":
						return sampleSource(sourceRequest, "exact", 2, 4)
					case "unstable":
						if reads == 3 {
							return sampleSource("other", "changed", 2, 4)
						}
					}
					return initial
				}}
				want := 270 * time.Millisecond
				mode := ""
				attempts := 0
				switch name {
				case "late600", "late1250", "fast":
					initial = exact
					want = 0
				case "timeout":
					want = time.Second
				case "noBudget":
					ctx, cancel := context.WithTimeout(w.Ctx, 200*time.Millisecond)
					defer cancel()
					w.Ctx = ctx
					want = 200 * time.Millisecond
				}
				err := e.verifySource(w, &operationState{}, nil, &sourceProof{}, sourceRequest, initial, start, &mode, &attempts)
				fail := name == "timeout" || name == "unstable" || name == "noBudget"
				if (err != nil) != fail || time.Since(start) != want || attempts != reads {
					t.Fatalf("mode=%s reads=%d elapsed=%v error=%v", mode, reads, time.Since(start), err)
				}
				if name == "late600" || name == "late1250" {
					delay := 600 * time.Millisecond
					if name == "late1250" {
						delay = 1250 * time.Millisecond
					}
					time.Sleep(delay)
					initial = sampleSource("", "empty", 1, 0)
					if e.checkSourceSubmit(w, &operationState{}, nil, &sourceProof{accepted: true, last: exact}, sourceRequest, false) == nil {
						t.Fatal("late clear passed submit gate")
					}
				}
			})
		})
	}
}
