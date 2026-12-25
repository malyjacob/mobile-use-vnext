package engine

import (
	"bytes"
	"context"
	"encoding/binary"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type sampleFunc func(context.Context, device.VisualRequest) (device.VisualSample, error)

func (f sampleFunc) SampleVisual(c context.Context, q device.VisualRequest) (device.VisualSample, error) {
	return f(c, q)
}

func syntheticVisual(q device.VisualRequest) device.VisualSample {
	if q.Track == "geometry" {
		return device.VisualSample{}
	}
	s := device.VisualSample{Display: q.Display, Track: "renderer", Frame: 5, Width: 72, Height: 160}
	if q.Track == "renderer" {
		s.SameFrame = true
		return s
	}
	s.RGB = bytes.Repeat([]byte{40}, 72*160*3)
	return s
}

func TestActVisualBeforeProof(t *testing.T) {
	for _, tc := range []struct{ mode, grade string }{
		{"tap", "unchanged"}, {"key", "unchanged"}, {"bad rotation", "unknown"},
		{"pre timeout", "unknown"}, {"post timeout", "unknown"}, {"cross track", "unknown"},
		{"black", "unknown"}, {"invalid skip", "unknown"}, {"major", "major"}, {"point moved", ""},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := settleHarness(t)
				ref := h.startSession().Observation.ID
				req := tapButtonRequest(t, h, ref)
				req.Image = false
				if tc.mode == "key" {
					req.Operation = protocol.Operation{Type: "key", Key: "BACK"}
				}
				h.device.readTrace()
				var calls []string
				h.device.foregroundHook = func() {
					if len(calls) == 0 {
						t.Error("key proof preceded pre-sample")
					}
				}
				h.engine.visualSampler = sampleFunc(func(ctx context.Context, q device.VisualRequest) (device.VisualSample, error) {
					calls = append(calls, q.Track)
					s := syntheticVisual(q)
					if q.Max != 160 || q.Display.SFID != 7 {
						t.Errorf("unexpected request %+v", q)
					}
					if len(calls) == 1 {
						if trace := h.device.readTrace(); len(trace) != 0 || len(h.device.taps) != 0 {
							t.Fatalf("stale revalidation before pre read: %v", trace)
						}
						switch tc.mode {
						case "pre timeout":
							<-ctx.Done()
						case "point moved":
							h.device.scriptCaptures(markerCapture("Changed"))
						case "invalid skip":
							s.NoFrame = true // Cannot include a sequence or pixels.
						case "black":
							clear(s.RGB)
						}
					} else {
						if q.Since != 5 {
							t.Error("lost frame number")
						}
						switch tc.mode {
						case "post timeout":
							<-ctx.Done()
						case "bad rotation":
							s.Display.Rotation = 2
						case "cross track":
							s.Track = "screencap"
						case "major":
							s.SameFrame = false
							s.Frame++
							s.RGB = bytes.Repeat([]byte{255}, 72*160*3)
						}
					}
					return s, nil
				})
				r := h.actWith(t, "Pvisual", req)
				if tc.mode == "point moved" {
					requireNotExecuted(t, r, protocol.CodeTargetChanged)
					if len(h.device.taps) != 0 || len(calls) != 1 {
						t.Fatal("resampled or tapped stale target")
					}
					requireChanges(t, r.Observation, "", "")
					return
				}
				proposalRequireExecuted(t, r)
				requireChanges(t, r.Observation, "unchanged", tc.grade)
				expected := []string{"auto", "renderer"}
				if tc.mode == "pre timeout" || tc.mode == "invalid skip" {
					expected = expected[:1]
				}
				if !slices.Equal(calls, expected) {
					t.Fatalf("samples %v", calls)
				}
			})
		})
	}
}

func TestActVisualStop(t *testing.T) {
	for _, post := range []bool{false, true} {
		h := settleHarness(t)
		ref := h.startSession().Observation.ID
		req := tapButtonRequest(t, h, ref)
		req.Image = false
		h.engine.visualSampler = sampleFunc(func(ctx context.Context, q device.VisualRequest) (device.VisualSample, error) {
			if (q.Track == "renderer") == post {
				stopNow(t, h)
				select {
				case <-ctx.Done():
				case <-time.After(time.Second):
					t.Fatal("sample not cancelled")
				}
			}
			return syntheticVisual(q), nil
		})
		r := h.actWith(t, "PvisualStop", req)
		if r.Observation != nil || (post && (len(h.device.taps) != 1 || r.Outcome != OutcomeExecuted)) || (!post && len(h.device.taps) != 0) {
			t.Fatalf("stop post=%t outcome=%s taps=%d published=%t", post, r.Outcome, len(h.device.taps), r.Observation != nil)
		}
	}
}

func TestActWaitVisualScreencap(t *testing.T) { checkVisualScreencap(t, true) }
func TestActVisualScreencap(t *testing.T)     { checkVisualScreencap(t, false) }
func checkVisualScreencap(t *testing.T, wait bool) {
	for _, tc := range []struct {
		name   string
		want   string
		tracks []string
	}{
		{"independent", "major", []string{"auto", "screencap"}},
		{"reuse", "major", []string{"auto", "geometry", "geometry"}},
		{"image failed", "unknown", []string{"auto", "geometry"}},
		{"rotation changed", "unknown", []string{"auto", "geometry", "geometry"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _ := imageTestHarness(t)
			h.engine.cfg.Settle = SettlePolicies{}
			ref := h.startSession().Observation.ID
			req := tapButtonRequest(t, h, ref)
			req.Image = tc.name != "independent"
			if wait {
				req.WaitFor = &protocol.ActWaitOptions{Target: &protocol.QueryTarget{Text: "OK"}}
			}
			if tc.name != "image failed" && req.Image {
				data := bytes.Repeat([]byte{200}, 16+1080*2400*4)
				le := binary.LittleEndian
				le.PutUint32(data, 1080)
				le.PutUint32(data[4:], 2400)
				le.PutUint32(data[8:], 1)
				h.device.imageSource = &device.ImageSource{Data: data, CapturedAt: time.Now()}
			}
			var tracks []string
			h.engine.visualSampler = sampleFunc(func(ctx context.Context, q device.VisualRequest) (device.VisualSample, error) {
				tracks = append(tracks, q.Track)
				if q.Track == "geometry" {
					if len(tracks) == 3 && tc.name == "rotation changed" {
						return device.VisualSample{}, context.DeadlineExceeded
					}
					return device.VisualSample{}, nil
				}
				s := syntheticVisual(q)
				s.Track = "screencap"
				s.Frame = 0
				if q.Track == "screencap" {
					clear(s.RGB)
				}
				return s, nil
			})
			r := h.actWith(t, "Pscreencap", req)
			proposalRequireExecuted(t, r)
			requireChanges(t, r.Observation, "unchanged", tc.want)
			if !slices.Equal(tracks, tc.tracks) {
				t.Fatalf("tracks %v", tracks)
			}
			if tc.name == "rotation changed" && (r.Observation.Image == nil || r.Observation.Image.Error != nil) {
				t.Fatal("visual failure changed image")
			}
		})
	}
}

func TestVisualDeadline(t *testing.T) {
	now := time.Now()
	if visualDeadline(now, now.Add(5*time.Second), time.Time{}).Sub(now) != 2*time.Second ||
		visualDeadline(now, now.Add(300*time.Millisecond), time.Time{}).Sub(now) != 50*time.Millisecond ||
		visualDeadline(now, now.Add(time.Second), now.Add(250*time.Millisecond)) != now {
		t.Fatal("lost work/tree commit reserve")
	}
}

func TestActVisualGestureOverride(t *testing.T) {
	for _, kind := range []string{"pinch", "double_tap"} {
		h := settleHarness(t)
		original := gesturePageStep(gesturePage{})
		h.device.scriptCaptures(original)
		before := h.startSession()
		h.armGestureTasks()
		after := func(f *fakeDevice, d device.Display) (device.Capture, error) {
			cap, err := original(f, d)
			cap.Nodes[2].Text = "New content"
			cap.Nodes[2].TextSet = true
			return cap, err
		}
		h.device.scriptCaptures(original, after)
		h.engine.visualSampler = sampleFunc(func(_ context.Context, q device.VisualRequest) (device.VisualSample, error) {
			return syntheticVisual(q), nil
		})
		op := protocol.Operation{Type: kind, Target: &protocol.Target{X: 540, Y: 1200}}
		if kind == "pinch" {
			op.Direction = "expand"
		}
		result := h.actP(t, "", before.Observation.ID, op)
		proposalRequireExecuted(t, result)
		requireChanges(t, result.Observation, "", "unchanged")
	}
}

func TestActVisualActualBaseline(t *testing.T) {
	for _, expire := range []bool{false, true} {
		h := settleHarness(t)
		makePage := func(label string) captureStep {
			rows := visualTextPage()
			rows[1].Text = label
			rows[1].Bounds = device.Rect{Left: 40, Top: 80, Right: 400, Bottom: 120}
			return baselinePageStep(append(rows, rawNodeSpec{Parent: 0, Bounds: device.Rect{Left: 40, Top: 1800, Right: 400, Bottom: 1900}, Class: "android.widget.Button", Text: "Close", Clickable: true}))
		}
		a, b := makePage("01:12"), makePage("01:13")
		h.device.scriptCaptures(a)
		first := h.startSession().Observation
		h.device.scriptCaptures(b)
		prev := baselineObserve(t, h, "PclockBefore", first.ID)
		requireBaselineDelta(t, prev, 2, first.ID)
		h.device.scriptCaptures(b, a)
		var samples int
		h.engine.visualSampler = sampleFunc(func(_ context.Context, q device.VisualRequest) (device.VisualSample, error) {
			samples++
			if expire && q.Track == "renderer" {
				h.engine.mu.Lock()
				for _, entry := range h.engine.baselines {
					entry.CapturedAt = time.Now().Add(-maxBaselineAge - time.Second)
				}
				h.engine.mu.Unlock()
			}
			return syntheticVisual(q), nil
		})
		req := tapButtonRequest(t, h, prev.ID)
		req.Image = false
		result := h.actWith(t, "PclockAct", req)
		proposalRequireExecuted(t, result)
		if samples != 2 {
			t.Fatalf("expected speculative sample, got %d", samples)
		}
		if expire {
			requireFullTree(t, result.Observation, 3)
			requireChanges(t, result.Observation, "", "unchanged")
		} else {
			requireChanges(t, result.Observation, "matched_base", "")
		}
	}
}

func TestActVisualNoFrame(t *testing.T) {
	for _, image := range []bool{false, true} {
		h, _ := imageTestHarness(t)
		h.engine.cfg.Settle = SettlePolicies{}
		ref := h.startSession().Observation.ID
		var calls []string
		h.engine.visualSampler = sampleFunc(func(_ context.Context, q device.VisualRequest) (device.VisualSample, error) {
			calls = append(calls, q.Track)
			if len(calls) == 1 {
				return device.VisualSample{Display: q.Display, Track: device.VisualRenderer, NoFrame: true, Width: 72, Height: 160}, nil
			}
			return syntheticVisual(q), nil
		})
		op := protocol.Operation{Type: "key", Key: "BACK"}
		setFakeImageSource(h, time.Now())
		result := h.actWith(t, "PnoFrame", &protocol.ActRequest{Reference: ref, Operation: op, Image: image})
		proposalRequireExecuted(t, result)
		requireChanges(t, result.Observation, "unchanged", "")
		if !slices.Equal(calls, []string{"auto"}) {
			t.Fatalf("extra sampling on fresh display: %v", calls)
		}
		if image && (result.Observation.Image == nil || result.Observation.Image.Error != nil || fakeImageCalls(h.device) != 1) {
			t.Fatal("lost or duplicated requested image")
		}
		if !image && fakeImageCalls(h.device) != 0 {
			t.Fatal("unrequested image")
		}
		next := h.actWith(t, "PnextFrame", &protocol.ActRequest{Reference: result.Observation.ID, Operation: op})
		proposalRequireExecuted(t, next)
		requireChanges(t, next.Observation, "unchanged", "unchanged")
		if !slices.Equal(calls, []string{"auto", "auto", "renderer"}) {
			t.Fatalf("sticky skip: %v", calls)
		}
	}
}
