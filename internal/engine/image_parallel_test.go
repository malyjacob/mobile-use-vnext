package engine

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// parallelGateEncoder proves the encode overlaps the tree read: it waits for
// the tree read to start and fails when the two stayed serial.
type parallelGateEncoder struct {
	treeStarted chan struct{}
	entered     chan struct{}
	release     chan struct{}
	enterOnce   sync.Once
	timedOut    atomic.Bool
	waiting     atomic.Bool
}

func newParallelGateEncoder() *parallelGateEncoder {
	return &parallelGateEncoder{
		treeStarted: make(chan struct{}), entered: make(chan struct{}),
		release: make(chan struct{}),
	}
}

func (p *parallelGateEncoder) Encode(source device.ImageSource, display device.Display,
	maxLongSide, quality, maxBytes int) (*protocol.ImageMeta, []byte, error) {
	p.waiting.Store(true)
	p.enterOnce.Do(func() { close(p.entered) })
	select {
	case <-p.treeStarted:
		p.waiting.Store(false)
		return &protocol.ImageMeta{
			CapturedAt: source.CapturedAt.UTC().Format(time.RFC3339),
			Width:      461, Height: 1024, MediaType: "image/jpeg",
		}, []byte("jpeg-bytes"), nil
	case <-p.release:
		return nil, nil, errors.New("released")
	case <-time.After(3 * time.Second):
		// A serial implementation never starts the tree read while the encode
		// blocks here.
		p.timedOut.Store(true)
		return nil, nil, errors.New("serial encode")
	}
}

func TestObserveImageEncodeOverlapsTreeRead(t *testing.T) {
	encoder := newParallelGateEncoder()
	h := imageHarness(t, encoder)
	start := h.startSession()
	setFakeImageSource(h, time.Now())

	var once sync.Once
	h.device.captureSteps = []captureStep{
		func(f *fakeDevice, display device.Display) (device.Capture, error) {
			// The tree read starts only after the encode is demonstrably
			// blocked on this very capture. A serial implementation never
			// reaches here while the encode is running.
			select {
			case <-encoder.entered:
			case <-time.After(2 * time.Second):
				t.Error("the encode never entered")
			}
			if !encoder.waiting.Load() {
				t.Error("the tree read started without the encode waiting")
			}
			once.Do(func() { close(encoder.treeStarted) })
			return f.captureLocked(display)
		},
	}
	observation := observeImage(h, start.Observation.ID)
	if encoder.timedOut.Load() {
		t.Fatal("the encode waited for the tree read; the two were serial")
	}
	if observation.Status != "complete" || observation.Image == nil ||
		observation.Image.Base64 == "" {
		t.Fatalf("observation=%+v", observation)
	}
}

// stopGateEncoder blocks one encode until released and records its entry.
type stopGateEncoder struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *stopGateEncoder) Encode(source device.ImageSource, display device.Display,
	maxLongSide, quality, maxBytes int) (*protocol.ImageMeta, []byte, error) {
	s.once.Do(func() { close(s.entered) })
	<-s.release
	return &protocol.ImageMeta{
		CapturedAt: source.CapturedAt.UTC().Format(time.RFC3339),
		Width:      461, Height: 1024, MediaType: "image/jpeg",
	}, []byte("jpeg-bytes"), nil
}

func TestObserveImageStopDuringAggregationReturnsStopped(t *testing.T) {
	encoder := &stopGateEncoder{entered: make(chan struct{}), release: make(chan struct{})}
	h := imageHarness(t, encoder)
	start := h.startSession()
	setFakeImageSource(h, time.Now())

	treeDone := make(chan struct{})
	var once sync.Once
	h.device.captureSteps = []captureStep{
		func(f *fakeDevice, display device.Display) (device.Capture, error) {
			once.Do(func() { close(treeDone) })
			return f.captureLocked(display)
		},
	}
	type outcome struct {
		result *protocol.Result
		err    *protocol.APIError
	}
	done := make(chan outcome, 1)
	go func() {
		result, apiErr := h.engine.Observe(context.Background(), "agent", "",
			&protocol.ObserveRequest{Reference: start.Observation.ID, Image: true})
		done <- outcome{result, apiErr}
	}()
	select {
	case <-encoder.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the encode never started")
	}
	select {
	case <-treeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("the tree read never started")
	}
	begin := time.Now()
	if _, apiErr := h.engine.Stop(context.Background(), &protocol.ControlStopRequest{
		AppInstanceID: h.appInstance, StopSeq: 1, Reason: "user_stop",
	}); apiErr != nil {
		t.Fatalf("Stop: %+v", apiErr)
	}
	select {
	case got := <-done:
		if elapsed := time.Since(begin); elapsed > 1500*time.Millisecond {
			t.Fatalf("a stopped acquisition waited %v for the encode", elapsed)
		}
		if got.result == nil || got.result.Observation == nil ||
			got.result.Observation.Error == nil ||
			got.result.Observation.Error.Code != protocol.CodeStopped {
			t.Fatalf("stopped acquisition result=%+v", got.result)
		}
		if got.result.Observation.Image != nil {
			t.Fatalf("a stopped acquisition published image material: %+v", got.result.Observation)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("observe did not return after STOP")
	}
	close(encoder.release)
}

func TestObserveImageVerifyFailureDoesNotWaitForEncode(t *testing.T) {
	encoder := &stopGateEncoder{entered: make(chan struct{}), release: make(chan struct{})}
	defer close(encoder.release)
	h := imageHarness(t, encoder)
	start := h.startSession()
	setFakeImageSource(h, time.Now())
	h.device.probeSteps = []uint64{7, 99}

	done := make(chan *protocol.Result, 1)
	go func() {
		result, apiErr := h.engine.Observe(context.Background(), "agent", "",
			&protocol.ObserveRequest{Reference: start.Observation.ID, Image: true})
		if apiErr != nil {
			t.Errorf("observe rejected: %+v", apiErr)
		}
		done <- result
	}()
	select {
	case <-encoder.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("the encode never started")
	}
	select {
	case result := <-done:
		if result == nil || result.Observation == nil ||
			result.Observation.Error == nil ||
			result.Observation.Error.Code != protocol.CodeDisplayUnavailable {
			t.Fatalf("observation=%+v", result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a failed target verification waited for the encode")
	}
}

func TestObserveImageTreeFailureStillReturnsReadOnlyImage(t *testing.T) {
	h, encoder := imageTestHarness(t)
	start := h.startSession()
	setFakeImageSource(h, time.Now())
	h.device.captureErrs = true

	result, apiErr := h.engine.Observe(context.Background(), "agent", "",
		&protocol.ObserveRequest{Reference: start.Observation.ID, Image: true})
	if apiErr != nil {
		t.Fatalf("observe rejected: %+v", apiErr)
	}
	if encoder.callCount() != 1 {
		t.Fatalf("encode calls=%d", encoder.callCount())
	}
	if result.Observation == nil || result.Observation.Status != "partial" ||
		result.Observation.Image == nil || !result.Observation.Image.ReadOnly ||
		result.Observation.Image.Base64 == "" {
		t.Fatalf("observation=%+v", result.Observation)
	}
}

func TestObserveImageReadFailureSkipsSecondProbe(t *testing.T) {
	h, _ := imageTestHarness(t)
	start := h.startSession()
	h.device.imageErr = errors.New("no image")
	before := h.device.probeCount()
	result, apiErr := h.engine.Observe(context.Background(), "agent", "",
		&protocol.ObserveRequest{Reference: start.Observation.ID, Image: true})
	if apiErr != nil {
		t.Fatalf("observe rejected: %+v", apiErr)
	}
	if after := h.device.probeCount(); after-before != 1 {
		t.Fatalf("probes=%d, want only the acquisition probe", after-before)
	}
	if result.Observation == nil || result.Observation.Status != "partial" ||
		result.Observation.Image == nil || result.Observation.Image.Error == nil ||
		result.Observation.Image.Error.Code != protocol.CodeImageCapture {
		t.Fatalf("observation=%+v", result.Observation)
	}
}

// TestObserveImageStopAfterVerificationIsStopped proves a STOP that lands
// during the image surface verification wins over the canceled probe result:
// the acquisition must not report display_unavailable.
func TestObserveImageStopAfterVerificationIsStopped(t *testing.T) {
	encoder := &stopGateEncoder{entered: make(chan struct{}), release: make(chan struct{})}
	h := imageHarness(t, encoder)
	start := h.startSession()
	setFakeImageSource(h, time.Now())
	// The verification probe returns a mismatching surface; without the
	// revoked-first ordering the acquisition would report display_unavailable
	// instead of stopped.
	h.device.probeSteps = []uint64{7, 99}
	var probes int32
	h.device.probeHook = func() {
		// Probe 1 is the acquisition probe; probe 2 is the image verification.
		if atomic.AddInt32(&probes, 1) == 2 {
			if _, apiErr := h.engine.Stop(context.Background(), &protocol.ControlStopRequest{
				AppInstanceID: h.appInstance, StopSeq: 1, Reason: "user_stop",
			}); apiErr != nil {
				t.Errorf("Stop: %+v", apiErr)
			}
		}
	}
	result, apiErr := h.engine.Observe(context.Background(), "agent", "",
		&protocol.ObserveRequest{Reference: start.Observation.ID, Image: true})
	if apiErr != nil {
		t.Fatalf("observe rejected: %+v", apiErr)
	}
	if result == nil || result.Observation == nil || result.Observation.Error == nil ||
		result.Observation.Error.Code != protocol.CodeStopped {
		t.Fatalf("observation=%+v", result)
	}
	close(encoder.release)
}

// TestObserveImageCanceledTreeWithoutEncoderIsStopped covers the nil encode
// channel path: a canceled tree read must still be reported as stopped even
// though no background encode exists to aggregate.
func TestObserveImageCanceledTreeWithoutEncoderIsStopped(t *testing.T) {
	h, _ := imageTestHarness(t)
	start := h.startSession()
	h.device.imageErr = errors.New("no image")
	h.device.captureSteps = []captureStep{
		func(f *fakeDevice, display device.Display) (device.Capture, error) {
			f.mu.Unlock()
			_, _ = h.engine.Stop(context.Background(), &protocol.ControlStopRequest{
				AppInstanceID: h.appInstance, StopSeq: 1, Reason: "user_stop",
			})
			f.mu.Lock()
			return device.Capture{}, errors.New("capture failed")
		},
	}
	result, apiErr := h.engine.Observe(context.Background(), "agent", "",
		&protocol.ObserveRequest{Reference: start.Observation.ID, Image: true})
	if apiErr != nil {
		t.Fatalf("observe rejected: %+v", apiErr)
	}
	if result == nil || result.Observation == nil || result.Observation.Error == nil ||
		result.Observation.Error.Code != protocol.CodeStopped {
		t.Fatalf("observation=%+v", result)
	}
}
