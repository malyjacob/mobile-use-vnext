package engine

import (
	"context"
	"errors"
	"fmt"
	"image"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type watchTestDevice struct {
	Device
	calls int
	read  func(context.Context, int) (device.ImageSource, error)
}

func (d *watchTestDevice) CaptureImage(ctx context.Context, _ uint64) (device.ImageSource, error) {
	d.calls++
	if d.read != nil {
		return d.read(ctx, d.calls)
	}
	return device.ImageSource{CapturedAt: time.Now()}, nil
}

type watchTestEncoder struct {
	*imaging.Encoder
	decodeErr error
	encode    func() error
}

func (enc *watchTestEncoder) DecodeCell(_ []byte, _ imaging.Geometry, grid imaging.Grid) (*image.RGBA, error) {
	if enc.decodeErr != nil {
		return nil, enc.decodeErr
	}
	return image.NewRGBA(image.Rect(0, 0, grid.CellWidth, grid.CellHeight)), nil
}

func (enc *watchTestEncoder) EncodeContactSheet(cells []*image.RGBA, source imaging.Geometry) (imaging.Encoded, imaging.Grid, error) {
	if enc.encode != nil {
		if err := enc.encode(); err != nil {
			return imaging.Encoded{}, imaging.Grid{}, err
		}
	}
	return enc.Encoder.EncodeContactSheet(cells, source)
}

func newWatchHarness(t *testing.T) (*harness, *watchTestDevice, *watchTestEncoder, string) {
	t.Helper()
	h := newHarnessWithClock(t, false)
	dev := &watchTestDevice{Device: h.device}
	enc := &watchTestEncoder{Encoder: imaging.NewEncoder(imaging.Policy{MaxLongSide: 256})}
	h.engine.dev = dev
	h.engine.watchEncoder = enc
	return h, dev, enc, h.startSession().Observation.ID
}

func watchCall(t *testing.T, h *harness, ctx context.Context, p, ref string, fps float64, frames int) *protocol.Result {
	t.Helper()
	result, apiErr := h.engine.Watch(ctx, "agent", p, &protocol.WatchRequest{
		Reference: ref, FPS: fps, HasFPS: fps != 0, Frames: frames, HasFrames: frames != 0,
	})
	if apiErr != nil {
		t.Fatalf("watch access error: %v", apiErr)
	}
	return result
}

func TestWatchSamplesAndReplaysWithoutChangingObservation(t *testing.T) {
	for _, tc := range []struct {
		fps    float64
		frames int
		count  int
		stepMS int64
	}{
		{2, 2, 2, 500}, {0, 0, 6, 1000}, {0.5, 12, 12, 2000},
	} {
		t.Run(fmt.Sprint(tc.count), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, dev, _, ref := newWatchHarness(t)
				e := h.engine
				// A short ordinary lease makes the read's renewal observable.
				e.session.ExpiresAt = time.Now().Add(time.Second)
				expiry := e.session.ExpiresAt
				current, revision := e.current, e.session.Revision
				trees, probes := h.device.captureCount(), h.device.probeCount()
				result := watchCall(t, h, t.Context(), "", ref, tc.fps, tc.frames)
				summary := result.Watch
				if result.Error != nil || result.Observation != nil || result.Image == nil || !result.Image.ReadOnly ||
					result.Image.Screen.Width != e.session.Display.Width || result.Image.Base64 == "" ||
					summary == nil || summary.FPS != 1000/float64(tc.stepMS) || summary.RequestedFrames != tc.count ||
					summary.CapturedFrames != tc.count || summary.DroppedFrames != 0 || dev.calls != tc.count {
					t.Fatalf("watch result = %+v, summary = %+v, calls = %d", result, summary, dev.calls)
				}
				wantOffsets := make([]int64, tc.count)
				for i := range wantOffsets {
					wantOffsets[i] = int64(i) * tc.stepMS
				}
				if !slices.Equal(summary.FrameOffsetsMS, wantOffsets) || summary.ElapsedMS != wantOffsets[tc.count-1] ||
					result.Image.CapturedAt != time.Now().UTC().Format(time.RFC3339) {
					t.Fatalf("capture times = %+v, last = %s", summary, result.Image.CapturedAt)
				}
				if e.current != current || e.session.Revision != revision ||
					e.observations[ref].Status != ObservationReady || h.device.captureCount() != trees || h.device.probeCount()-probes != 2 {
					t.Fatal("watch changed the observation or used extra device probes")
				}
				if !e.session.ExpiresAt.After(expiry) {
					t.Fatalf("watch did not fill the activity window: %v -> %v", expiry, e.session.ExpiresAt)
				}
				if last := e.session.LastWork; last == nil || last.Kind != WorkWatch || last.Status != "succeeded" {
					t.Fatalf("last work = %+v", last)
				}
				summary.FrameOffsetsMS[0] = -1
				for _, replay := range []func() *protocol.Result{
					func() *protocol.Result {
						return watchCall(t, h, t.Context(), result.OperationID, ref, tc.fps, tc.frames)
					},
					func() *protocol.Result {
						status, err := e.Status("agent", result.OperationID)
						if err != nil {
							t.Fatal(err)
						}
						return status
					},
				} {
					got := replay()
					if got.Image != nil || got.Observation != nil || got.Recovery != nil || got.Phase != "finished" ||
						got.OperationState != OperationFinished || got.Watch == nil || !slices.Equal(got.Watch.FrameOffsetsMS, wantOffsets) {
						t.Fatalf("replay = %+v, watch = %+v", got, got.Watch)
					}
					got.Watch.FrameOffsetsMS[0] = -2
				}
				if dev.calls != tc.count {
					t.Fatal("replaying watch captured more frames")
				}
			})
		})
	}
}

func TestWatchTracksDroppedBeatsFromLoopStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, dev, _, ref := newWatchHarness(t)
		dev.read = func(_ context.Context, call int) (device.ImageSource, error) {
			if call == 1 {
				time.Sleep(1100 * time.Millisecond)
				return device.ImageSource{}, errors.New("read failed")
			}
			return device.ImageSource{CapturedAt: time.Now()}, nil
		}
		result := watchCall(t, h, t.Context(), "", ref, 2, 4)
		if dev.calls != 3 || result.Watch == nil || result.Image == nil ||
			result.Watch.DroppedFrames != 2 || !slices.Equal(result.Watch.FrameOffsetsMS, []int64{1100, 1500}) {
			t.Fatalf("calls=%d result=%+v summary=%+v", dev.calls, result, result.Watch)
		}
	})
}

func TestWatchAbortsOrRejectsIncompleteCapture(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wantCode  string
		wantCalls int
		configure func(*harness, *watchTestDevice, *watchTestEncoder)
	}{
		{"too few frames", protocol.CodeImageCapture, 3, func(_ *harness, d *watchTestDevice, _ *watchTestEncoder) {
			d.read = func(_ context.Context, call int) (device.ImageSource, error) {
				if call == 1 {
					return device.ImageSource{CapturedAt: time.Now()}, nil
				}
				return device.ImageSource{}, errors.New("fast failure")
			}
		}},
		{"frame context deadline", protocol.CodeImageCapture, 1, func(_ *harness, d *watchTestDevice, _ *watchTestEncoder) {
			d.read = func(ctx context.Context, _ int) (device.ImageSource, error) {
				<-ctx.Done()
				return device.ImageSource{}, ctx.Err()
			}
		}},
		{"bridge timeout", protocol.CodeImageCapture, 1, func(_ *harness, d *watchTestDevice, _ *watchTestEncoder) {
			d.read = func(context.Context, int) (device.ImageSource, error) {
				return device.ImageSource{}, fmt.Errorf("bridge: %w", context.DeadlineExceeded)
			}
		}},
		{"wrong geometry", protocol.CodeStaleScreen, 1, func(_ *harness, _ *watchTestDevice, enc *watchTestEncoder) {
			enc.decodeErr = imaging.ErrGeometry
		}},
		{"changed surface", protocol.CodeDisplayUnavailable, 3, func(h *harness, _ *watchTestDevice, _ *watchTestEncoder) {
			setProbeSteps(h, 7, 8)
		}},
		{"oversized sheet", protocol.CodeImageTooLarge, 3, func(_ *harness, _ *watchTestDevice, enc *watchTestEncoder) {
			enc.encode = func() error { return imaging.ErrTooLarge }
		}},
		{"encoding failure", protocol.CodeImageEncode, 3, func(_ *harness, _ *watchTestDevice, enc *watchTestEncoder) {
			enc.encode = func() error { return errors.New("encoding failed") }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, dev, enc, ref := newWatchHarness(t)
				tc.configure(h, dev, enc)
				result := watchCall(t, h, t.Context(), "", ref, 2, 3)
				if dev.calls != tc.wantCalls || result.Error == nil || result.Error.Code != tc.wantCode || result.Image != nil || result.Watch != nil {
					t.Fatalf("calls=%d result=%+v error=%+v", dev.calls, result, result.Error)
				}
			})
		})
	}
}

func TestWatchCommitRejectsChangedDisplayOrOldTailFrame(t *testing.T) {
	for _, tc := range []struct {
		name string
		code string
		edit func(*Engine)
	}{
		{"generation", protocol.CodeStaleScreen, func(e *Engine) { e.session.Display.Generation += "-changed" }},
		{"rotation", protocol.CodeStaleScreen, func(e *Engine) { e.session.Display.Rotation = 2 }},
		{"stale", protocol.CodeImageStale, func(e *Engine) { time.Sleep(e.cfg.CaptureMaxAge + time.Millisecond) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, _, enc, ref := newWatchHarness(t)
				h.engine.cfg.WatchWorkReserve = 20 * time.Second
				enc.encode = func() error { tc.edit(h.engine); return nil }
				result := watchCall(t, h, t.Context(), "", ref, 2, 2)
				if result.Error == nil || result.Error.Code != tc.code || result.Watch != nil || result.Image != nil {
					t.Fatalf("result = %+v, error = %+v", result, result.Error)
				}
			})
		})
	}
}

func TestWatchInterruptsBeatsAndNeverDeliversPartialImage(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Run(fmt.Sprintf("stop=%t", stop), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h, dev, _, ref := newWatchHarness(t)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				done := make(chan *protocol.Result, 1)
				go func() { done <- watchCall(t, h, ctx, "Pwatch", ref, 0.5, 12) }()
				synctest.Wait()
				if dev.calls != 1 || h.engine.work == nil || h.engine.work.Phase != "watch.capture" ||
					h.engine.work.Activity.Count == nil || *h.engine.work.Activity.Count != 12 {
					t.Fatal("watch was not waiting for its second beat with its work projection")
				}
				queuedCtx, drop := context.WithCancel(t.Context())
				queued := make(chan *protocol.Result, 1)
				go func() { queued <- watchCall(t, h, queuedCtx, "Pbusy", ref, 2, 2) }()
				synctest.Wait()
				if len(h.engine.readFIFO.wait) != 1 {
					t.Fatal("watch did not queue")
				}
				drop()
				if v := <-queued; v.Phase != "cancelled" {
					t.Fatalf("queued watch: %+v", v)
				}
				started := time.Now()
				phase := "cancelled"
				if stop {
					if _, err := h.engine.End("agent", "Pend", ref); err != nil {
						t.Fatal(err)
					}
					phase = "revoked"
				}
				cancel()
				result := <-done
				if result.Image != nil || result.Watch != nil || result.Phase != phase || dev.calls != 1 || time.Since(started) >= time.Second {
					t.Fatalf("interrupted watch = %+v, calls=%d", result, dev.calls)
				}
				if stop && (result.Error == nil || result.Error.Code != protocol.CodeStopped) {
					t.Fatalf("STOP error = %+v", result.Error)
				}
			})
		})
	}
}

func TestWatchWorkDeadlineWinsOverFrameFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, dev, _, ref := newWatchHarness(t)
		h.engine.cfg.WatchWorkReserve = time.Millisecond
		dev.read = func(ctx context.Context, _ int) (device.ImageSource, error) {
			<-ctx.Done()
			return device.ImageSource{}, ctx.Err()
		}
		started := time.Now()
		result := watchCall(t, h, t.Context(), "", ref, 2, 2)
		if result.Error == nil || result.Error.Code != protocol.CodeImageCapture || result.Phase != "work_deadline" ||
			result.Image != nil || result.Watch != nil || time.Since(started) != 501*time.Millisecond {
			t.Fatalf("deadline result=%+v elapsed=%v", result, time.Since(started))
		}
	})
}
