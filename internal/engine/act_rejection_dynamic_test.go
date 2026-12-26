package engine

import (
	"testing"
	"testing/synctest"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type rejViewCtx struct {
	obs  *observationState
	view *tapPublicView
}

func buildRejViewCtx(t *testing.T, capture device.Capture) rejViewCtx {
	t.Helper()
	projector := &testProjector{builder: observation.NewBuilder()}
	projection, err := projector.Build(&capture)
	if err != nil {
		t.Fatal(err)
	}
	view, apiErr := buildTapPublicView(projection.Tree, projection.Capture, projection.Source)
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	if _, ok := ensureTapViewTopology(nil, view); !ok {
		t.Fatal("topology validation failed")
	}
	obs := &observationState{Projection: projection, Screen: capture.Display, DisplayID: capture.Display.ID}
	return rejViewCtx{obs: obs, view: view}
}

func (c *rejViewCtx) pubAt(t *testing.T, rawIdx int) *protocol.Node {
	t.Helper()
	node := c.view.byRaw[rawIdx]
	if node == nil {
		node = publicNodeByRawIndex(c.obs.Projection, rawIdx)
	}
	if node == nil {
		t.Fatalf("no public node at raw index %d", rawIdx)
	}
	return node
}

func candidateRefsOf(entries []candidateEntry) map[*protocol.Node]bool {
	out := make(map[*protocol.Node]bool, len(entries))
	for _, e := range entries {
		out[e.node] = true
	}
	return out
}

func TestActRejectionCandidateRelocationAndFiltering(t *testing.T) {
	t.Run("B1 readable distinguishes named button from anonymous container", func(t *testing.T) {
		display := targetProofDisplay()
		anonBounds := device.Rect{Left: 40, Top: 300, Right: 240, Bottom: 420}
		anon := proposalClickableNode(1, 0, 1, display, anonBounds, "android.widget.FrameLayout", "")
		named := revalButton(2, 0, 1, display.ID, anonBounds, "确认", "", "")
		original := revalCapture(display, revalRoot(display.ID, 1, 2), anon, named)
		ctx := buildRejViewCtx(t, original)
		operation := &protocol.Operation{
			Type:   "tap",
			Target: &protocol.Target{UseRef: true, Ref: "n_missing"},
		}
		groups := collectRectRejectionGroups(ctx.obs, ctx.obs, ctx.view, operation, nil, anonBounds, "")
		entries := groups[0]
		if len(entries) < 2 {
			t.Fatalf("want both candidates in group 1, got %+v", entries)
		}
		if entries[0].node != ctx.pubAt(t, 2) || entries[1].node != ctx.pubAt(t, 1) {
			t.Fatalf("named button must outrank anonymous plain container via readable: got %v then %v",
				entries[0].node.Ref, entries[1].node.Ref)
		}
	})

	t.Run("giant and oversized wrapping ancestors excluded before dry runs", func(t *testing.T) {
		display := targetProofDisplay()
		oldBounds := device.Rect{Left: 100, Top: 400, Right: 300, Bottom: 500} // oldArea = 20,000
		origTarget := revalButton(1, 0, 1, display.ID, oldBounds, "赞", "", "")
		origCapture := revalCapture(display, revalRoot(display.ID, 1), origTarget)
		origCtx := buildRejViewCtx(t, origCapture)
		originalRef := origCtx.pubAt(t, 1).Ref

		// Giant (>=50% screen), oversized wrapper (area >=4*oldArea and ancestor of B1), and real buttons.
		giant := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 0, Top: 1200, Right: 1080, Bottom: 2400}, "巨型背景", "", "") // exactly 50% screen area
		wrapper := proposalClickableNode(2, 0, 1, display, device.Rect{Left: 0, Top: 350, Right: 600, Bottom: 560}, "android.widget.Button", "外壳容器")
		b1Bounds := device.Rect{Left: 120, Top: 410, Right: 280, Bottom: 490}
		b1 := revalButton(3, 2, 2, display.ID, b1Bounds, "赞", "", "")
		wrapper.Children = []int{3}
		b2 := revalButton(4, 0, 1, display.ID,
			device.Rect{Left: 700, Top: 300, Right: 950, Bottom: 390}, "无关按钮", "", "")
		freshCapture := revalCapture(display, revalRoot(display.ID, 1, 2, 4), giant, wrapper, b1, b2)
		freshCtx := buildRejViewCtx(t, freshCapture)

		operation := &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: originalRef}}
		groups := collectRectRejectionGroups(origCtx.obs, freshCtx.obs, freshCtx.view, operation, nil, oldBounds, originalRef)
		giantPub, wrapperPub, b1Pub := freshCtx.pubAt(t, 1), freshCtx.pubAt(t, 2), freshCtx.pubAt(t, 3)
		set1 := candidateRefsOf(groups[0])
		if !set1[b1Pub] || set1[giantPub] || set1[wrapperPub] {
			t.Fatalf("group 1 must contain B1 and exclude giant/oversized wrapper: g1=%v g2=%v", set1, candidateRefsOf(groups[1]))
		}
		set2 := candidateRefsOf(groups[1])
		if !set2[giantPub] || !set2[wrapperPub] {
			t.Fatalf("giant and wrapper belong to group 2 fallback: %v", set2)
		}
		b2Pub := freshCtx.pubAt(t, 4)
		cands := buildRectRejectionCandidates(origCtx.obs, freshCtx.obs, freshCtx.view, operation, nil, oldBounds, originalRef)
		if len(cands) == 0 {
			t.Fatalf("group 1 executable candidates must produce candidates: %+v", cands)
		}
		seenB2 := false
		for _, c := range cands {
			if c["ref"] == giantPub.Ref || c["ref"] == wrapperPub.Ref {
				t.Fatalf("giant/oversized container leaked into candidates while group 1 non-empty: %+v", cands)
			}
			if c["ref"] == b2Pub.Ref {
				seenB2 = true
			}
			if c["executable"] != true {
				t.Fatalf("candidate must be executable: %+v", c)
			}
		}
		if !seenB2 {
			t.Fatalf("clean group-1 button B2 must be among returned candidates: %+v", cands)
		}
	})

	t.Run("own text hit outranks wrapper card subtree hit even with zero overlap", func(t *testing.T) {
		display := targetProofDisplay()
		oldBounds := device.Rect{Left: 100, Top: 400, Right: 300, Bottom: 500} // oldArea = 20,000
		origCtx := buildRejViewCtx(t, revalCapture(display, revalRoot(display.ID, 1),
			revalButton(1, 0, 1, display.ID, oldBounds, "购买", "", "")))
		originalRef := origCtx.pubAt(t, 1).Ref

		cardBounds := device.Rect{Left: 50, Top: 350, Right: 300, Bottom: 550} // area 50,000 = 2.5x oldArea (<4x)
		card := revalButton(1, 0, 1, display.ID, cardBounds, "", "", "")
		lbl := actRebindTestLabel("购买", device.Rect{Left: 80, Top: 440, Right: 240, Bottom: 490})
		lbl.Index, lbl.Parent, lbl.Depth = 2, 1, 2
		card.Children = []int{2}
		ownBtn := revalButton(3, 0, 1, display.ID,
			device.Rect{Left: 500, Top: 1300, Right: 700, Bottom: 1400}, "购买", "", "")
		freshCtx := buildRejViewCtx(t, revalCapture(display, revalRoot(display.ID, 1, 3), card, lbl, ownBtn))

		operation := &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: originalRef}}
		groups := collectRectRejectionGroups(origCtx.obs, freshCtx.obs, freshCtx.view, operation, nil, oldBounds, originalRef)
		ownPub, cardPub := freshCtx.pubAt(t, 3), freshCtx.pubAt(t, 1)
		if len(groups[0]) < 2 || groups[0][0].node != ownPub {
			t.Fatalf("own-text exact candidate must rank first despite overlap=0: groups0=%v", candidateRefsOf(groups[0]))
		}
		if groups[0][1].node != cardPub {
			t.Fatalf("subtree-only hit wrapper card should rank second: %v", groups[0][1].node.Ref)
		}
		if groups[0][0].relation != candidateRelationCompeting {
			t.Fatalf("moved own-text button outside region has competing relation: %v", groups[0][0].relation)
		}
	})

	t.Run("foreground window exactness and giant sheet group 2 fallback", func(t *testing.T) {
		display := targetProofDisplay()
		screen := display.Bounds()
		withWindows := func(capture device.Capture, sheetBounds device.Rect) device.Capture {
			capture.WindowListKnown = true
			capture.Windows = []device.WindowFact{
				{ID: 1, Layer: 1, Package: "com.example", Bounds: screen, Touchable: screen, SingleRect: true},
				{ID: 2, Layer: 2, Package: "com.example", Bounds: sheetBounds, Touchable: sheetBounds, SingleRect: true},
			}
			return capture
		}

		t.Run("outside button of covering sheet is not marked foreground and group 1 stops fallback", func(t *testing.T) {
			sheetBounds := device.Rect{Left: 100, Top: 200, Right: 980, Bottom: 1000}
			region := device.Rect{Left: 300, Top: 500, Right: 600, Bottom: 650}
			root := revalRoot(display.ID, 1, 2)
			root.WindowID, root.HasWindowID = 1, true
			sheetBtn := revalButton(1, 0, 1, display.ID, device.Rect{Left: 300, Top: 520, Right: 600, Bottom: 630}, "弹窗按钮", "", "")
			sheetBtn.WindowID, sheetBtn.HasWindowID = 2, true
			bgOut := revalButton(2, 0, 1, display.ID, device.Rect{Left: 50, Top: 1600, Right: 350, Bottom: 1720}, "底层角落按钮", "", "")
			bgOut.WindowID, bgOut.HasWindowID = 1, true
			capture := withWindows(revalCapture(targetProofDisplay(), root, sheetBtn, bgOut), sheetBounds)
			ctx := buildRejViewCtx(t, capture)
			operation := &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n_old"}}
			groups := collectRectRejectionGroups(ctx.obs, ctx.obs, ctx.view, operation, nil, region, "")
			sheetPub, bgPub := ctx.pubAt(t, 1), ctx.pubAt(t, 2)
			set0 := candidateRefsOf(groups[0])
			if !set0[sheetPub] || set0[bgPub] {
				t.Fatalf("group 1 must have only foreground sheet button, got %v", set0)
			}
			if !candidateRefsOf(groups[2])[bgPub] {
				t.Fatalf("background outside button must sit in group 3, groups=%v", groups)
			}
			cands := buildRectRejectionCandidates(ctx.obs, ctx.obs, ctx.view, operation, nil, region, "")
			if len(cands) != 1 || cands[0]["ref"] != sheetPub.Ref {
				t.Fatalf("group 1 non-empty must not fall back to background buttons: %+v", cands)
			}
		})

		t.Run("giant foreground sheet without smaller child falls back in group 2 before background buttons", func(t *testing.T) {
			sheetBounds := device.Rect{Left: 0, Top: 200, Right: 1080, Bottom: 2400} // >=50% screen, not full screen
			region := device.Rect{Left: 400, Top: 800, Right: 700, Bottom: 920}
			root := revalRoot(display.ID, 1, 2)
			root.WindowID, root.HasWindowID = 1, true
			sheet := revalButton(1, 0, 1, display.ID, sheetBounds, "前景大浮层", "", "")
			sheet.WindowID, sheet.HasWindowID = 2, true
			bgOut := revalButton(2, 0, 1, display.ID, device.Rect{Left: 50, Top: 40, Right: 300, Bottom: 160}, "底层按钮", "", "")
			bgOut.WindowID, bgOut.HasWindowID = 1, true
			capture := withWindows(revalCapture(targetProofDisplay(), root, sheet, bgOut), sheetBounds)
			ctx := buildRejViewCtx(t, capture)
			operation := &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n_old"}}
			groups := collectRectRejectionGroups(ctx.obs, ctx.obs, ctx.view, operation, nil, region, "")
			sheetPub, bgPub := ctx.pubAt(t, 1), ctx.pubAt(t, 2)
			if len(groups[0]) != 0 || !candidateRefsOf(groups[1])[sheetPub] {
				t.Fatalf("giant foreground sheet belongs in group 2 with empty group 1: g1=%v g2=%v",
					candidateRefsOf(groups[0]), candidateRefsOf(groups[1]))
			}
			cands := buildRectRejectionCandidates(ctx.obs, ctx.obs, ctx.view, operation, nil, region, "")
			if len(cands) == 0 || cands[0]["ref"] != sheetPub.Ref {
				t.Fatalf("group 2 must return giant foreground sheet before group 3 background buttons: %+v", cands)
			}
			for _, c := range cands {
				if c["ref"] == bgPub.Ref {
					t.Fatalf("background button leaked while group 2 produced an executable sheet: %+v", cands)
				}
			}
		})
	})

	t.Run("group 3 background non-giant fallback runs when foreground groups empty", func(t *testing.T) {
		display := targetProofDisplay()
		screen := display.Bounds()
		region := device.Rect{Left: 300, Top: 400, Right: 600, Bottom: 500} // center (450,450) inside window 2
		sheetBounds := device.Rect{Left: 100, Top: 300, Right: 980, Bottom: 700}
		root := revalRoot(display.ID, 1)
		root.WindowID, root.HasWindowID = 1, true
		bgBtn := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 50, Top: 1600, Right: 350, Bottom: 1720}, "底层按钮", "", "")
		bgBtn.WindowID, bgBtn.HasWindowID = 1, true
		capture := revalCapture(display, root, bgBtn)
		capture.WindowListKnown = true
		capture.Windows = []device.WindowFact{
			{ID: 1, Layer: 1, Package: "com.example", Bounds: screen, Touchable: screen, SingleRect: true},
			{ID: 2, Layer: 2, Package: "com.example", Bounds: sheetBounds, Touchable: sheetBounds, SingleRect: true},
		}
		ctx := buildRejViewCtx(t, capture)
		operation := &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n_old"}}
		groups := collectRectRejectionGroups(ctx.obs, ctx.obs, ctx.view, operation, nil, region, "")
		bgPub := ctx.pubAt(t, 1)
		if len(groups[0]) != 0 || len(groups[1]) != 0 || !candidateRefsOf(groups[2])[bgPub] {
			t.Fatalf("expected only group 3 to hold background button: g1=%d g2=%d g3=%v",
				len(groups[0]), len(groups[1]), candidateRefsOf(groups[2]))
		}
		cands := buildRectRejectionCandidates(ctx.obs, ctx.obs, ctx.view, operation, nil, region, "")
		if len(cands) != 1 || cands[0]["ref"] != bgPub.Ref || cands[0]["executable"] != true {
			t.Fatalf("group 3 fallback must return executable background button: %+v", cands)
		}
	})

	t.Run("group 4 remaining filtered container fallback runs when groups 1-3 empty", func(t *testing.T) {
		display := targetProofDisplay()
		screen := display.Bounds()
		region := device.Rect{Left: 300, Top: 400, Right: 600, Bottom: 500} // center (450,450) inside window 2
		sheetBounds := device.Rect{Left: 100, Top: 300, Right: 980, Bottom: 700}
		root := revalRoot(display.ID, 1)
		root.WindowID, root.HasWindowID = 1, true
		// Background window (layer 1 < regionTopLayer 2) giant clickable container
		// (exactly 50% of 1080x2400 screen) outside window 2 bounds.
		giantBg := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 0, Top: 1200, Right: 1080, Bottom: 2400}, "底层大浮层", "", "")
		giantBg.WindowID, giantBg.HasWindowID = 1, true
		capture := revalCapture(display, root, giantBg)
		capture.WindowListKnown = true
		capture.Windows = []device.WindowFact{
			{ID: 1, Layer: 1, Package: "com.example", Bounds: screen, Touchable: screen, SingleRect: true},
			{ID: 2, Layer: 2, Package: "com.example", Bounds: sheetBounds, Touchable: sheetBounds, SingleRect: true},
		}
		ctx := buildRejViewCtx(t, capture)
		operation := &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n_old"}}
		groups := collectRectRejectionGroups(ctx.obs, ctx.obs, ctx.view, operation, nil, region, "")
		giantPub := ctx.pubAt(t, 1)
		if len(groups[0]) != 0 || len(groups[1]) != 0 || len(groups[2]) != 0 || !candidateRefsOf(groups[3])[giantPub] {
			t.Fatalf("expected only group 4 to hold giant background container: %d/%d/%d/%v",
				len(groups[0]), len(groups[1]), len(groups[2]), candidateRefsOf(groups[3]))
		}
		cands := buildRectRejectionCandidates(ctx.obs, ctx.obs, ctx.view, operation, nil, region, "")
		if len(cands) == 0 || cands[0]["ref"] != giantPub.Ref {
			t.Fatalf("group 4 fallback must return remaining container when groups 1-3 yield nothing executable: %+v", cands)
		}
	})

	t.Run("coordinate overlap positive beats closer non-covering button", func(t *testing.T) {
		display := targetProofDisplay()
		region := device.Rect{Left: 500, Top: 500, Right: 501, Bottom: 501}
		wide := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 100, Top: 100, Right: 900, Bottom: 506}, "宽按钮", "", "")
		near := revalButton(2, 0, 1, display.ID,
			device.Rect{Left: 505, Top: 511, Right: 525, Bottom: 521}, "近小钮", "", "")
		ctx := buildRejViewCtx(t, revalCapture(display, revalRoot(display.ID, 1, 2), wide, near))
		operation := &protocol.Operation{Type: "tap", Target: &protocol.Target{X: 500, Y: 500}}
		groups := collectRectRejectionGroups(ctx.obs, ctx.obs, ctx.view, operation, nil, region, "")
		widePub, nearPub := ctx.pubAt(t, 1), ctx.pubAt(t, 2)
		if len(groups[0]) != 2 || groups[0][0].node != widePub || groups[0][1].node != nearPub {
			t.Fatalf("coordinate request must rank overlap>0 wide button first: %+v", groups[0])
		}
	})

	t.Run("moved semantic target outside region beats unrelated box inside old region", func(t *testing.T) {
		display := targetProofDisplay()
		oldBounds := device.Rect{Left: 100, Top: 300, Right: 400, Bottom: 420}
		origCtx := buildRejViewCtx(t, revalCapture(display, revalRoot(display.ID, 1),
			revalButton(1, 0, 1, display.ID, oldBounds, "高级设置", "", "")))
		originalRef := origCtx.pubAt(t, 1).Ref

		unrelated := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 50, Top: 250, Right: 500, Bottom: 500}, "无关大框", "", "")
		moved := revalButton(2, 0, 1, display.ID,
			device.Rect{Left: 600, Top: 1500, Right: 900, Bottom: 1620}, "高级设置", "", "")
		freshCtx := buildRejViewCtx(t, revalCapture(display, revalRoot(display.ID, 1, 2), unrelated, moved))
		operation := &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: originalRef}}
		region := actDiagnosticRegion(origCtx.obs, freshCtx.obs, operation, originalRef)
		cands := buildRectRejectionCandidates(origCtx.obs, freshCtx.obs, freshCtx.view, operation, nil, region, originalRef)
		movedRef := freshCtx.pubAt(t, 2).Ref
		if len(cands) == 0 || cands[0]["ref"] != movedRef ||
			cands[0]["relation"] != candidateRelationCompeting || cands[0]["executable"] != true {
			t.Fatalf("semantic match moved outside region must rank first: %+v", cands)
		}
	})

	t.Run("vanished target global fallback keeps distance order", func(t *testing.T) {
		display := targetProofDisplay()
		oldBounds := device.Rect{Left: 100, Top: 300, Right: 400, Bottom: 420} // center (250,360), area 36,000
		origCtx := buildRejViewCtx(t, revalCapture(display, revalRoot(display.ID, 1),
			revalButton(1, 0, 1, display.ID, oldBounds, "已消失按钮", "", "")))
		originalRef := origCtx.pubAt(t, 1).Ref

		// All overlap==0, same area (sizeMatch all true), semScore 0, readable true -> distance order.
		near1 := revalButton(1, 0, 1, display.ID, device.Rect{Left: 420, Top: 300, Right: 720, Bottom: 420}, "页面甲", "", "")
		near2 := revalButton(2, 0, 1, display.ID, device.Rect{Left: 620, Top: 300, Right: 920, Bottom: 420}, "页面乙", "", "")
		far := revalButton(3, 0, 1, display.ID, device.Rect{Left: 700, Top: 1500, Right: 1000, Bottom: 1620}, "页面丙", "", "")
		freshCtx := buildRejViewCtx(t, revalCapture(display, revalRoot(display.ID, 1, 2, 3), near1, near2, far))

		operation := &protocol.Operation{Type: "tap", Target: &protocol.Target{UseRef: true, Ref: originalRef}}
		region := actDiagnosticRegion(origCtx.obs, freshCtx.obs, operation, originalRef)
		cands := buildRectRejectionCandidates(origCtx.obs, freshCtx.obs, freshCtx.view, operation, nil, region, originalRef)
		wantRefs := []string{freshCtx.pubAt(t, 1).Ref, freshCtx.pubAt(t, 2).Ref, freshCtx.pubAt(t, 3).Ref}
		if len(cands) != len(wantRefs) {
			t.Fatalf("want 3 candidates, got %+v", cands)
		}
		for i, want := range wantRefs {
			if cands[i]["ref"] != want || cands[i]["relation"] != candidateRelationCompeting || cands[i]["executable"] != true {
				t.Fatalf("candidates[%d] = %+v, want ref %s competing executable", i, cands[i], want)
			}
		}
	})

	t.Run("scroll rejection path unaffected by giant filter and area ascending", func(t *testing.T) {
		display := targetProofDisplay()
		big := proposalScrollNode(1, 0, 1, display, device.Rect{Left: 0, Top: 100, Right: 1080, Bottom: 1400}, "android.widget.ScrollView")
		small := proposalScrollNode(2, 0, 1, display, device.Rect{Left: 0, Top: 480, Right: 1080, Bottom: 1020}, "android.widget.ScrollView")
		ctx := buildRejViewCtx(t, revalCapture(display, revalRoot(display.ID, 1, 2), big, small))
		operation := &protocol.Operation{
			Type: "scroll", Direction: "down", Amount: protocol.ScrollAmountPage,
			Container: &protocol.Target{UseRef: true, Ref: "n_any"},
		}
		region := device.Rect{Left: 0, Top: 500, Right: 1080, Bottom: 1000}
		entries := collectScrollRectRejectionCandidates(ctx.obs, ctx.view, operation, nil, region)
		if len(entries) != 2 || entries[0].node != ctx.pubAt(t, 1) || entries[1].node != ctx.pubAt(t, 2) {
			t.Fatalf("scroll candidates must keep area-descending without isGiant filter: %+v", entries)
		}
	})

	t.Run("status(P) and duplicate P never leak candidates or delivered O", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarnessWithLogger(t, false, nil)
			bounds := device.Rect{Left: 100, Top: 300, Right: 500, Bottom: 450}
			origStep := proposalCaptureStep(func(display device.Display) device.Capture {
				return revalCapture(display, revalRoot(display.ID, 1), revalButton(1, 0, 1, display.ID, bounds, "原按钮", "", ""))
			})
			h.device.scriptCaptures(origStep)
			start := h.startSession()
			target := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "原按钮")
			freshStep := proposalCaptureStep(func(display device.Display) device.Capture {
				b1 := revalButton(1, 0, 1, display.ID, device.Rect{Left: 120, Top: 320, Right: 420, Bottom: 440}, "按钮甲", "", "")
				b2 := revalButton(2, 0, 1, display.ID, device.Rect{Left: 600, Top: 320, Right: 900, Bottom: 440}, "按钮乙", "", "")
				return revalCapture(display, revalRoot(display.ID, 1, 2), b1, b2)
			})
			h.device.scriptCaptures(freshStep)
			request := &protocol.ActRequest{Reference: start.Observation.ID, Operation: protocol.Operation{
				Type: "tap", Target: &protocol.Target{UseRef: true, Ref: target.Ref},
			}}
			result := h.actWith(t, "PcandOnce", request)
			requireNotExecuted(t, result, protocol.CodeTargetChanged)
			if result.Observation == nil || result.Error.Details["candidates"] == nil {
				t.Fatalf("first response must deliver new O and candidates: %+v", result)
			}
			status, apiErr := h.engine.Status("agent", result.OperationID)
			if apiErr != nil {
				t.Fatal(apiErr)
			}
			replay := h.actWith(t, result.OperationID, request)
			for _, later := range []*protocol.Result{status, replay} {
				if later.Observation != nil || later.Error == nil || later.Error.Details["candidates"] != nil ||
					later.Error.Details["blocking_refs"] != nil {
					t.Fatalf("later projection leaked frame evidence: %+v", later)
				}
			}
		})
	})
}
