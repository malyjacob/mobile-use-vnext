package engine

import (
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// ---------------------------------------------------------------- fixtures

func gestureDisplay() device.Display {
	return device.Display{ID: 1, Width: 1080, Height: 2400}
}

// gestureVerticalSpecs is a fixed viewport with four clickable rows. shift
// moves only the rows; the viewport and the toolbar stay fixed.
func gestureVerticalSpecs(shift int) []rawNodeSpec {
	return []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 0, Right: 1080, Bottom: 200},
			Class: "android.widget.TextView", Text: "Toolbar"},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 200, Right: 1080, Bottom: 2200},
			Class: "android.widget.ScrollView", ResourceID: "list", Scrollable: true},
		{Parent: 2, Bounds: gestureRow(300, shift), Class: "android.widget.LinearLayout",
			Text: "Alpha", Clickable: true},
		{Parent: 2, Bounds: gestureRow(500, shift), Class: "android.widget.LinearLayout",
			Text: "Bravo", Clickable: true},
		{Parent: 2, Bounds: gestureRow(700, shift), Class: "android.widget.LinearLayout",
			Text: "Charlie", Clickable: true},
		{Parent: 2, Bounds: gestureRow(900, shift), Class: "android.widget.LinearLayout",
			Text: "Delta", Clickable: true},
	}
}

func gestureRow(top, shift int) device.Rect {
	return device.Rect{Left: 0, Top: top + shift, Right: 1080, Bottom: top + 150 + shift}
}

func gestureHorizontalSpecs(shift int) []rawNodeSpec {
	return []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 0, Right: 1080, Bottom: 300},
			Class: "android.widget.TextView", Text: "Header"},
		{Parent: 0, Bounds: device.Rect{Left: 0, Top: 400, Right: 1080, Bottom: 1000},
			Class: "android.widget.HorizontalScrollView", ResourceID: "carousel",
			Scrollable: true},
		{Parent: 2, Bounds: gestureColumn(100, shift), Class: "android.widget.TextView",
			Text: "One", Clickable: true},
		{Parent: 2, Bounds: gestureColumn(350, shift), Class: "android.widget.TextView",
			Text: "Two", Clickable: true},
		{Parent: 2, Bounds: gestureColumn(600, shift), Class: "android.widget.TextView",
			Text: "Three", Clickable: true},
	}
}

func gestureColumn(left, shift int) device.Rect {
	return device.Rect{Left: left + shift, Top: 500, Right: left + 200 + shift, Bottom: 900}
}

func gestureCapture(t *testing.T, specs []rawNodeSpec) device.Capture {
	t.Helper()
	cap := buildCapture(gestureDisplay(), specs)
	cap.Foreground = device.Foreground{State: device.ForegroundPresent,
		Package: "com.example", TaskID: intPtr(42)}
	return cap
}

func gestureSample(t *testing.T, projector Projector, cap device.Capture,
	start time.Time) *sampleFrame {
	t.Helper()
	cap.CapturedAt = start
	projection, err := projector.Preview(&cap)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	digest, err := sampleDigestOf(&cap, projection.Tree)
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	return &sampleFrame{
		capture: cap, projection: projection, digest: digest,
		took: 120 * time.Millisecond, readTook: 50 * time.Millisecond,
	}
}

func gestureScrollClue(t *testing.T, projector Projector, dispatch device.Capture,
	direction, amount string, start, end scrollPoint) *gestureSettleClue {
	t.Helper()
	dispatch.CapturedAt = time.Unix(1000, 0)
	projection, err := projector.Preview(&dispatch)
	if err != nil {
		t.Fatalf("dispatch preview: %v", err)
	}
	if !dispatch.Nodes[2].Scrollable {
		t.Fatal("fixture container is not scrollable")
	}
	frame := &scrollFrame{
		capture: &dispatch, projection: projection,
		container: &dispatch.Nodes[2], containerIndex: 2,
		direction: direction, amount: amount, start: start, end: end,
		orthogonalCoord: func() int {
			vertical, _ := scrollDirectionVertical(direction)
			if vertical {
				return start.X
			}
			return start.Y
		}(),
		selector: "ref", mode: scrollModeDirect,
	}
	clue := newScrollGestureSettleClue(&workState{OperationID: "Ptest"}, frame)
	if clue == nil {
		t.Fatal("scroll clue was not built")
	}
	return clue
}

func gesturePolicy() SettlePolicy {
	return SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4,
		MinDwell: 175 * time.Millisecond, MaxBudget: 2500 * time.Millisecond}
}

func gestureFrames(t *testing.T, projector Projector,
	captures [3]device.Capture) []*sampleFrame {
	t.Helper()
	base := time.Unix(2000, 0)
	return []*sampleFrame{
		gestureSample(t, projector, captures[0], base),
		gestureSample(t, projector, captures[1], base.Add(250*time.Millisecond)),
		gestureSample(t, projector, captures[2], base.Add(500*time.Millisecond)),
	}
}

func gestureScrollEnv(t *testing.T) (*gestureSettleClue, []*sampleFrame) {
	t.Helper()
	projector := &testProjector{builder: observation.NewBuilder()}
	dispatch := gestureCapture(t, gestureVerticalSpecs(0))
	clue := gestureScrollClue(t, projector, dispatch, protocol.ScrollDirectionDown,
		protocol.ScrollAmountPage,
		scrollPoint{X: 540, Y: 1800}, scrollPoint{X: 540, Y: 800})
	frames := gestureFrames(t, projector, [3]device.Capture{
		gestureCapture(t, gestureVerticalSpecs(0)),
		gestureCapture(t, gestureVerticalSpecs(-80)),
		gestureCapture(t, gestureVerticalSpecs(-100)),
	})
	return clue, frames
}

// ---------------------------------------------------------------- positives

func TestGestureThreeFrameScrollDecelerationProvesStable(t *testing.T) {
	clue, frames := gestureScrollEnv(t)
	engine := &Engine{}
	if !engine.gestureSettleProves(clue, frames, gesturePolicy()) {
		t.Fatal("a rigid, decelerating single-axis scroll should prove the relaxation")
	}
}

func TestGestureThreeFrameHorizontalScrollDecelerationProvesStable(t *testing.T) {
	projector := &testProjector{builder: observation.NewBuilder()}
	dispatch := gestureCapture(t, gestureHorizontalSpecs(0))
	clue := gestureScrollClue(t, projector, dispatch, protocol.ScrollDirectionRight,
		protocol.ScrollAmountPage,
		scrollPoint{X: 900, Y: 700}, scrollPoint{X: 200, Y: 700})
	frames := gestureFrames(t, projector, [3]device.Capture{
		gestureCapture(t, gestureHorizontalSpecs(0)),
		gestureCapture(t, gestureHorizontalSpecs(-80)),
		gestureCapture(t, gestureHorizontalSpecs(-100)),
	})
	engine := &Engine{}
	if !engine.gestureSettleProves(clue, frames, gesturePolicy()) {
		t.Fatal("a rigid, decelerating horizontal scroll should prove the relaxation")
	}
}

func TestGestureThreeFrameSwipeDecelerationProvesStable(t *testing.T) {
	projector := &testProjector{builder: observation.NewBuilder()}
	dispatch := gestureCapture(t, gestureVerticalSpecs(0))
	work := &workState{Projector: projector}
	engine := &Engine{}
	point := &pointCheck{state: pointSet, x: 540, y: 575}
	clue := engine.newSwipeGestureSettleClue(work, &dispatch, &protocol.Operation{
		Type: "swipe",
		From: &protocol.Point{X: 540, Y: 575},
		To:   &protocol.Point{X: 540, Y: 275},
	}, point)
	if clue == nil {
		t.Fatal("swipe clue was not built")
	}
	frames := gestureFrames(t, projector, [3]device.Capture{
		gestureCapture(t, gestureVerticalSpecs(0)),
		gestureCapture(t, gestureVerticalSpecs(-40)),
		gestureCapture(t, gestureVerticalSpecs(-50)),
	})
	if !engine.gestureSettleProves(clue, frames, gesturePolicy()) {
		t.Fatal("a small rigid decelerating swipe drift should prove the relaxation")
	}
}

// ---------------------------------------------------------------- negatives

func TestGestureThreeFrameRejectsInsufficientEvidence(t *testing.T) {
	baseClue, _ := gestureScrollEnv(t)
	engine := &Engine{}
	cases := []struct {
		name   string
		clue   *gestureSettleClue
		frames func() []*sampleFrame
	}{
		{"accelerating", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, gestureVerticalSpecs(0)),
				gestureCapture(t, gestureVerticalSpecs(-20)),
				gestureCapture(t, gestureVerticalSpecs(-60)),
			})
		}},
		{"row enters", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			extra := gestureVerticalSpecs(-100)
			extra = append(extra, rawNodeSpec{Parent: 2,
				Bounds: gestureRow(1100, -100), Class: "android.widget.LinearLayout",
				Text: "Echo", Clickable: true})
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, gestureVerticalSpecs(0)),
				gestureCapture(t, gestureVerticalSpecs(-80)),
				gestureCapture(t, extra),
			})
		}},
		{"row exits", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			short := gestureVerticalSpecs(-100)
			short = short[:len(short)-1]
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, gestureVerticalSpecs(0)),
				gestureCapture(t, gestureVerticalSpecs(-80)),
				gestureCapture(t, short),
			})
		}},
		{"reordered rows", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			reordered := gestureVerticalSpecs(-100)
			reordered[3].Text, reordered[4].Text = reordered[4].Text, reordered[3].Text
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, gestureVerticalSpecs(0)),
				gestureCapture(t, gestureVerticalSpecs(-80)),
				gestureCapture(t, reordered),
			})
		}},
		{"duplicate significant siblings", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			duplicate := gestureVerticalSpecs(-100)
			duplicate[4].Text = duplicate[3].Text
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, gestureVerticalSpecs(0)),
				gestureCapture(t, gestureVerticalSpecs(-80)),
				gestureCapture(t, duplicate),
			})
		}},
		{"focus changed", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			focused := gestureVerticalSpecs(-100)
			focused[4].Focused = true
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, gestureVerticalSpecs(0)),
				gestureCapture(t, gestureVerticalSpecs(-80)),
				gestureCapture(t, focused),
			})
		}},
		{"cross axis drift", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			drifted := gestureVerticalSpecs(-100)
			for index := 3; index < len(drifted); index++ {
				drifted[index].Bounds.Left += 3
				drifted[index].Bounds.Right += 3
				rawRect := drifted[index].Bounds
				drifted[index].Raw = &rawRect
			}
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, gestureVerticalSpecs(0)),
				gestureCapture(t, gestureVerticalSpecs(-80)),
				gestureCapture(t, drifted),
			})
		}},
		{"size changed", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			sized := gestureVerticalSpecs(-100)
			sized[4].Bounds.Bottom += 10
			sized[4].Raw = &sized[4].Bounds
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, gestureVerticalSpecs(0)),
				gestureCapture(t, gestureVerticalSpecs(-80)),
				gestureCapture(t, sized),
			})
		}},
		{"insufficient anchors", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			two := gestureVerticalSpecs(0)
			two = two[:5]
			twoB := gestureVerticalSpecs(-80)
			twoB = twoB[:5]
			twoC := gestureVerticalSpecs(-100)
			twoC = twoC[:5]
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, two), gestureCapture(t, twoB), gestureCapture(t, twoC),
			})
		}},
		{"margin too small", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			page := func(shift int) []rawNodeSpec {
				specs := gestureVerticalSpecs(shift)
				for index := 3; index < len(specs); index++ {
					specs[index].Bounds.Top = 300 + (index-3)*40 + shift
					specs[index].Bounds.Bottom = specs[index].Bounds.Top + 20
					rawRect := specs[index].Bounds
					specs[index].Raw = &rawRect
				}
				return specs
			}
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, page(0)), gestureCapture(t, page(-80)),
				gestureCapture(t, page(-100)),
			})
		}},
		{"display context changed", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			changed := gestureCapture(t, gestureVerticalSpecs(-100))
			changed.Foreground.Package = "com.other"
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, gestureVerticalSpecs(0)),
				gestureCapture(t, gestureVerticalSpecs(-80)),
				changed,
			})
		}},
		{"dwell not met", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			base := time.Unix(2000, 0)
			return []*sampleFrame{
				gestureSample(t, projector, gestureCapture(t, gestureVerticalSpecs(0)), base),
				gestureSample(t, projector, gestureCapture(t, gestureVerticalSpecs(-80)),
					base.Add(250*time.Millisecond)),
				gestureSample(t, projector, gestureCapture(t, gestureVerticalSpecs(-100)),
					base.Add(350*time.Millisecond)),
			}
		}},
		{"path swept after C", baseClue, func() []*sampleFrame {
			projector := &testProjector{builder: observation.NewBuilder()}
			page := func(shift int) []rawNodeSpec {
				specs := gestureVerticalSpecs(shift)
				return append(specs, rawNodeSpec{Parent: 2,
					Bounds: device.Rect{Left: 0, Top: 1860 + shift, Right: 1080, Bottom: 1960 + shift},
					Class:  "android.widget.HorizontalScrollView", Scrollable: true})
			}
			return gestureFrames(t, projector, [3]device.Capture{
				gestureCapture(t, page(0)), gestureCapture(t, page(-40)),
				gestureCapture(t, page(-50)),
			})
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			frames := testCase.frames()
			if engine.gestureSettleProves(testCase.clue, frames, gesturePolicy()) {
				t.Fatalf("%s was wrongly accepted", testCase.name)
			}
		})
	}
}

func TestGestureThreeFrameSwipeRejectsNewHitOnFixedOrigin(t *testing.T) {
	projector := &testProjector{builder: observation.NewBuilder()}
	dispatch := gestureCapture(t, gestureVerticalSpecs(0))
	work := &workState{Projector: projector}
	engine := &Engine{}
	clue := engine.newSwipeGestureSettleClue(work, &dispatch, &protocol.Operation{
		Type: "swipe",
		From: &protocol.Point{X: 540, Y: 575},
		To:   &protocol.Point{X: 540, Y: 275},
	}, &pointCheck{state: pointUnique, x: 540, y: 575})
	if clue == nil {
		t.Fatal("swipe clue was not built")
	}
	sweeping := func(shift int) []rawNodeSpec {
		specs := gestureVerticalSpecs(shift)
		return append(specs, rawNodeSpec{Parent: 2,
			Bounds: device.Rect{Left: 0, Top: 640 + shift, Right: 1080, Bottom: 740 + shift},
			Class:  "android.widget.LinearLayout", Text: "Sweeper", Clickable: true})
	}
	frames := gestureFrames(t, projector, [3]device.Capture{
		gestureCapture(t, sweeping(0)),
		gestureCapture(t, sweeping(-40)),
		gestureCapture(t, sweeping(-50)),
	})
	if engine.gestureSettleProves(clue, frames, gesturePolicy()) {
		t.Fatal("a moving object entering the fixed swipe origin was wrongly accepted")
	}
}

func TestGestureThreeFrameSwipeRejectsChangedHitSet(t *testing.T) {
	projector := &testProjector{builder: observation.NewBuilder()}
	dispatch := gestureCapture(t, gestureVerticalSpecs(0))
	work := &workState{Projector: projector}
	engine := &Engine{}
	clue := engine.newSwipeGestureSettleClue(work, &dispatch, &protocol.Operation{
		Type: "swipe",
		From: &protocol.Point{X: 540, Y: 640},
		To:   &protocol.Point{X: 540, Y: 340},
	}, &pointCheck{state: pointUnique, x: 540, y: 640})
	if clue == nil {
		t.Fatal("swipe clue was not built")
	}
	// Bravo's bottom passes the fixed origin inside the three-frame window.
	frames := gestureFrames(t, projector, [3]device.Capture{
		gestureCapture(t, gestureVerticalSpecs(0)),
		gestureCapture(t, gestureVerticalSpecs(-30)),
		gestureCapture(t, gestureVerticalSpecs(-60)),
	})
	if engine.gestureSettleProves(clue, frames, gesturePolicy()) {
		t.Fatal("a changed origin hit set was wrongly accepted")
	}
}

// ---------------------------------------------------------------- integration

func TestGestureSettleStopsAtThirdFrameWithClue(t *testing.T) {
	h := settleHarness(t)
	h.startSession()
	work, session := h.settleWork(t, "Pgesturesettle3")
	projector := &testProjector{builder: observation.NewBuilder()}
	dispatch := gestureCapture(t, gestureVerticalSpecs(0))
	work.GestureSettle = gestureScrollClue(t, projector, dispatch,
		protocol.ScrollDirectionDown, protocol.ScrollAmountPage,
		scrollPoint{X: 540, Y: 1800}, scrollPoint{X: 540, Y: 800})
	h.device.scriptCaptures(
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(0))),
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(-80))),
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(-100))),
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(-140))),
	)
	policy := SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4,
		MinDwell: 175 * time.Millisecond, MaxBudget: 2500 * time.Millisecond}
	run, apiErr := h.engine.settleCapture(work.Ctx, work, session, "act", policy)
	if apiErr != nil {
		t.Fatalf("settle failed: %v", apiErr)
	}
	if run == nil || !run.stable || run.samples != 3 ||
		run.stopReason != protocol.QualityStopStable {
		t.Fatalf("run = %+v, want stable at the third frame", run)
	}
	if !containsGestureText(&run.frame.capture, "Delta") {
		t.Fatal("the published frame is not the newest valid C frame")
	}
}

func TestGestureSettleWithoutClueKeepsStrictComparison(t *testing.T) {
	h := settleHarness(t)
	h.startSession()
	work, session := h.settleWork(t, "Pgesturesettlestrict")
	h.device.scriptCaptures(
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(0))),
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(-80))),
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(-100))),
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(-140))),
	)
	policy := SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4,
		MinDwell: 175 * time.Millisecond, MaxBudget: 2500 * time.Millisecond}
	run, apiErr := h.engine.settleCapture(work.Ctx, work, session, "act", policy)
	if apiErr != nil {
		t.Fatalf("settle failed: %v", apiErr)
	}
	if run.stable || run.samples != 4 || run.stopReason != protocol.QualityStopMaxSamples {
		t.Fatalf("run = %+v, want the strict max_samples exit", run)
	}
}

func TestGestureSettleRefreshInvalidatesThirdFrameProof(t *testing.T) {
	h := settleHarness(t)
	h.startSession()
	work, session := h.settleWork(t, "Pgesturerefresh")
	projector := &testProjector{builder: observation.NewBuilder()}
	dispatch := gestureCapture(t, gestureVerticalSpecs(0))
	work.GestureSettle = gestureScrollClue(t, projector, dispatch,
		protocol.ScrollDirectionDown, protocol.ScrollAmountPage,
		scrollPoint{X: 540, Y: 1800}, scrollPoint{X: 540, Y: 800})
	occluded := gestureVerticalSpecs(-100)
	occluded = append(occluded, rawNodeSpec{Parent: 0,
		Bounds: device.Rect{Left: 0, Top: 1200, Right: 1080, Bottom: 1400},
		Class:  "android.widget.FrameLayout", Text: "Occluder", Clickable: true})
	h.device.scriptCaptures(
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(0))),
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(-80))),
		slowCapture(5*time.Millisecond, scrollPageStep(gestureVerticalSpecs(-100))),
		slowCapture(5*time.Millisecond, scrollPageStep(occluded)),
	)
	policy := SettlePolicy{Enabled: true, MinSamples: 2, MaxSamples: 4,
		MinDwell: 175 * time.Millisecond, MaxBudget: 2500 * time.Millisecond}
	run, apiErr := h.engine.settleCapture(work.Ctx, work, session, "act", policy)
	if apiErr != nil {
		t.Fatalf("settle failed: %v", apiErr)
	}
	if !run.stable || run.samples != 3 {
		t.Fatalf("run = %+v, want the third-frame proof before the refresh", run)
	}
	tree, apiErr := h.engine.captureSettledTree(work.Ctx, work, session, "act",
		policy, run, true)
	if apiErr != nil {
		t.Fatalf("refresh failed: %v", apiErr)
	}
	if tree == nil || !containsGestureText(&tree.capture, "Occluder") {
		t.Fatal("the refresh frame was not the published tree")
	}
	quality := qualityOf(policy, run)
	if quality.State != protocol.QualityUnstable || quality.Samples != 4 ||
		quality.StopReason != protocol.QualityStopMaxSamples {
		t.Fatalf("quality = %+v, want unstable/4/max_samples", quality)
	}
}

func containsGestureText(capture *device.Capture, want string) bool {
	for index := range capture.Nodes {
		if capture.Nodes[index].Text == want {
			return true
		}
	}
	return false
}
