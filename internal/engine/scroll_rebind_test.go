package engine

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func s3ScrollNode(index, parent int, display device.Display, bounds device.Rect, class, text, res string) device.RawNode {
	n := proposalScrollNode(index, parent, 1, display, bounds, class)
	if text != "" {
		n.Text, n.TextSet = text, true
	}
	if res != "" {
		n.ResourceID, n.ResourceSet = res, true
	}
	return n
}

func buildS3RebindRequest(t *testing.T, original, fresh device.Capture, direction, amount string, origRawIdx int,
	mutatePlan func(*scrollPlan, *tapPublicView)) (scrollRebindRequest, *Projection) {
	t.Helper()
	projector := &testProjector{builder: observation.NewBuilder()}
	projection, err := projector.Build(&original)
	if err != nil {
		t.Fatal(err)
	}
	obs := &observationState{Projection: projection, Screen: original.Display, DisplayID: original.Display.ID}
	target := publicNodeByRawIndex(projection, origRawIdx)
	if target == nil {
		t.Fatalf("no public target at raw %d", origRawIdx)
	}
	plan, apiErr := resolveScrollPlan(obs, &protocol.Operation{
		Type: "scroll", Container: &protocol.Target{UseRef: true, Ref: target.Ref},
		Direction: direction, Amount: amount,
	})
	if apiErr != nil || plan == nil {
		t.Fatalf("resolveScrollPlan failed: plan=%+v err=%v", plan, apiErr)
	}
	freshPtr := &fresh
	preview, err := projector.Preview(freshPtr)
	if err != nil || preview == nil || preview.Tree == nil {
		t.Fatalf("preview failed: %v", err)
	}
	captureForView := preview.Capture
	if captureForView == nil {
		captureForView = freshPtr
	}
	freshView, viewErr := buildTapPublicView(preview.Tree, captureForView, preview.Source)
	if viewErr != nil {
		t.Fatal(viewErr)
	}
	if _, ok := ensureTapViewTopology(nil, freshView); !ok {
		t.Fatal("fresh topology invalid")
	}
	if mutatePlan != nil {
		mutatePlan(plan, freshView)
	}
	return scrollRebindRequest{
		OriginalRef: target.Ref, Obs: obs, Scroll: plan,
		Fresh: captureForView, FreshView: freshView, Preview: preview,
	}, projection
}

func TestActScrollRebindS3(t *testing.T) {
	t.Run("canRebindScrollTarget admission gates", func(t *testing.T) {
		plan := &scrollPlan{relaxLevel: relaxLevelL1, container: &device.RawNode{}}
		for _, okReason := range []string{targetChangedReasonTargetMissing, targetChangedReasonLineageChanged} {
			if !canRebindScrollTarget("n1", okReason, plan) {
				t.Fatalf("expected admission for %s", okReason)
			}
		}
		for _, noReason := range []string{
			targetChangedReasonScrollScopeChanged, targetChangedReasonCapabilityChanged,
			targetChangedReasonTrajectoryBlocked, targetChangedReasonPointChanged,
			targetChangedReasonTargetAmbiguous, targetChangedReasonChildChanged,
		} {
			if canRebindScrollTarget("n1", noReason, plan) {
				t.Fatalf("reason %s must not enter scroll_rebind", noReason)
			}
		}
		if canRebindScrollTarget("", targetChangedReasonTargetMissing, plan) {
			t.Fatal("coordinate scroll without container.ref must not enter scroll_rebind")
		}
		l3 := &scrollPlan{relaxLevel: relaxLevelL3, container: &device.RawNode{}}
		if canRebindScrollTarget("n1", targetChangedReasonTargetMissing, l3) {
			t.Fatal("static L3 scroll must not enter scroll_rebind")
		}
	})

	t.Run("unit Stage 2 same viewport with coextensive shell collapse", func(t *testing.T) {
		d := device.Display{ID: 12, Width: 1080, Height: 2400, Density: 420}
		oldBounds := device.Rect{Left: 100, Top: 300, Right: 980, Bottom: 1300}
		original := revalCapture(d, revalRoot(d.ID, 1),
			s3ScrollNode(1, 0, d, oldBounds, "android.widget.ScrollView", "", "old_res"))

		outerBounds := device.Rect{Left: 100, Top: 360, Right: 980, Bottom: 1360}
		outer := s3ScrollNode(1, 0, d, outerBounds, "androidx.swiperefreshlayout.widget.SwipeRefreshLayout", "", "swipe_shell")
		inner := s3ScrollNode(2, 1, d, outerBounds, "androidx.recyclerview.widget.RecyclerView", "", "inner_list")
		inner.Depth = 2
		outer.Children = []int{2}
		fresh := revalCapture(d, revalRoot(d.ID, 1), outer, inner)

		req, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1, nil)
		decision, apiErr := planScrollRebind(req)
		if apiErr != nil || decision.Frame == nil || decision.Frame.containerIndex != 2 ||
			req.FreshView.source[decision.RecoveredRef] != 2 {
			t.Fatalf("Stage 2 must collapse coextensive shells and bind inner RecyclerView: decision=%+v err=%#v",
				decision, apiErr)
		}
	})

	t.Run("unit Stage 1 multiple matches return target_ambiguous", func(t *testing.T) {
		d := device.Display{ID: 12, Width: 1080, Height: 2400, Density: 420}
		oldBounds := device.Rect{Left: 100, Top: 200, Right: 980, Bottom: 800}
		original := revalCapture(d, revalRoot(d.ID, 1),
			s3ScrollNode(1, 0, d, oldBounds, "android.widget.ScrollView", "会话", ""))
		fresh := revalCapture(d, revalRoot(d.ID, 1, 2),
			s3ScrollNode(1, 0, d, device.Rect{Left: 100, Top: 1000, Right: 980, Bottom: 1600}, "android.widget.ScrollView", "会话", ""),
			s3ScrollNode(2, 0, d, device.Rect{Left: 100, Top: 1700, Right: 980, Bottom: 2300}, "android.widget.ScrollView", "会话", ""))
		req, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1, nil)
		decision, apiErr := planScrollRebind(req)
		if decision.Frame != nil || apiErr == nil || apiErr.Code != protocol.CodeTargetChanged ||
			apiErr.Details["reason"] != targetChangedReasonTargetAmbiguous {
			t.Fatalf("two Stage 1 matches must return target_ambiguous: decision=%+v err=%#v", decision, apiErr)
		}
	})

	t.Run("unit pool safety guards", func(t *testing.T) {
		d := device.Display{ID: 12, Width: 1080, Height: 2400, Density: 420}
		oldBounds := device.Rect{Left: 100, Top: 200, Right: 980, Bottom: 800}
		newBounds := device.Rect{Left: 100, Top: 1100, Right: 980, Bottom: 1700}

		t.Run("solid overlay covering sole candidate blocks pool and unoccluded control rebinds", func(t *testing.T) {
			original := revalCapture(d, revalRoot(d.ID, 1),
				s3ScrollNode(1, 0, d, oldBounds, "android.widget.ScrollView", "", "old_res"))
			cand := s3ScrollNode(1, 0, d, newBounds, "android.widget.ScrollView", "", "new_res")
			originalFreshClean := revalCapture(d, revalRoot(d.ID, 1), cand)
			reqClean, _ := buildS3RebindRequest(t, original, originalFreshClean, "down", protocol.ScrollAmountStep, 1, nil)
			cleanDecision, cleanErr := planScrollRebind(reqClean)
			if cleanErr != nil || cleanDecision.Frame == nil {
				t.Fatalf("unoccluded single candidate must rebind: decision=%+v err=%#v", cleanDecision, cleanErr)
			}

			cover := revalButton(2, 0, 1, d.ID, newBounds, "遮挡抽屉", "", "")
			freshOccluded := revalCapture(d, revalRoot(d.ID, 1, 2), cand, cover)
			reqOcc, _ := buildS3RebindRequest(t, original, freshOccluded, "down", protocol.ScrollAmountStep, 1, nil)
			occDecision, _ := planScrollRebind(reqOcc)
			if occDecision.Frame != nil {
				t.Fatalf("overlay-covered candidate must not enter pool: %+v", occDecision.Frame)
			}
		})

		t.Run("delegated admissionMasks inject hard blocks beyond pool occlusion gate", func(t *testing.T) {
			oldBounds := device.Rect{Left: 100, Top: 200, Right: 980, Bottom: 800}
			candBounds := device.Rect{Left: 100, Top: 1100, Right: 980, Bottom: 1700}
			// Partial backdrop scrim covers >50% of candidate width (470/880) on the left
			// but leaves a wide unobstructed right strip so the pool's overlay occlusion
			// gate allows the candidate while admissionMasks still contributes hard rects.
			scrimBounds := device.Rect{Left: 0, Top: 1100, Right: 570, Bottom: 1700}
			cand := s3ScrollNode(1, 0, d, candBounds, "android.widget.ScrollView", "", "new_res")
			scrim := proposalClickableNode(2, 0, 1, d, scrimBounds, "android.view.View", "")
			original := revalCapture(d, revalRoot(d.ID, 1),
				s3ScrollNode(1, 0, d, oldBounds, "android.widget.ScrollView", "", "old_res"))
			fresh := revalCapture(d, revalRoot(d.ID, 1, 2), cand, scrim)
			req, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1, nil)

			overlayObs := &observationState{Projection: req.Preview, Screen: req.Fresh.Display}
			overlayCtx := newScrollOverlayContext(overlayObs, req.FreshView)
			candPub := req.FreshView.byRaw[1]
			if candPub == nil {
				t.Fatal("candidate scroll public node missing")
			}
			masks := overlayCtx.admissionMasks(candPub)
			if len(masks) == 0 {
				t.Fatal("expected non-empty admissionMasks for partial scrim fixture")
			}
			if isScrollCandidateOverlayOccluded(overlayCtx, nil, candPub, "down", protocol.ScrollAmountStep) {
				t.Fatal("fixture scrim must not be rejected by isScrollCandidateOverlayOccluded pool gate")
			}

			fPlain := refFacts(req.FreshView, candPub, true)
			plain := prepareScrollScope(req.Preview, fPlain, "down", protocol.ScrollAmountStep, false)
			delegatedReused := prepareScrollScopeWithOverlay(req.Preview, refFacts(req.FreshView, candPub, true),
				"down", protocol.ScrollAmountStep, true, overlayCtx)
			delegatedFresh := prepareScrollScope(req.Preview, refFacts(req.FreshView, candPub, true),
				"down", protocol.ScrollAmountStep, true)
			if plain == nil || delegatedReused == nil || delegatedFresh == nil {
				t.Fatalf("expected non-nil scopes: plain=%v reused=%v fresh=%v", plain != nil, delegatedReused != nil, delegatedFresh != nil)
			}
			expectedClips := make([]device.Rect, 0, len(masks))
			for _, m := range masks {
				if clip := m.Intersect(fPlain.base); !clip.Empty() {
					expectedClips = append(expectedClips, clip)
				}
			}
			if len(expectedClips) == 0 || len(delegatedReused.hard) != len(plain.hard)+len(expectedClips) {
				t.Fatalf("delegated hard masks must add exact admissionMasks clips: plain=%d delegated=%d expected=%d",
					len(plain.hard), len(delegatedReused.hard), len(expectedClips))
			}
			countHard := func(list []tapBlockedRect, r device.Rect) int {
				n := 0
				for _, h := range list {
					if h.hard && h.rect == r {
						n++
					}
				}
				return n
			}
			for _, clip := range expectedClips {
				if got, base := countHard(delegatedReused.hard, clip), countHard(plain.hard, clip); got != base+1 {
					t.Fatalf("admissionMasks clip %+v must be injected once as hard: plain=%d delegated=%d", clip, base, got)
				}
			}
			if len(delegatedFresh.hard) != len(delegatedReused.hard) {
				t.Fatalf("reused overlay context must match freshly built context hard count: %d vs %d",
					len(delegatedFresh.hard), len(delegatedReused.hard))
			}
		})

		t.Run("cross window candidate rejected", func(t *testing.T) {
			root := revalRoot(d.ID, 1)
			root.WindowID, root.HasWindowID = 7, true
			c0 := s3ScrollNode(1, 0, d, oldBounds, "android.widget.ScrollView", "", "")
			c0.WindowID, c0.HasWindowID = 7, true
			original := revalCapture(d, root, c0)
			original.WindowListKnown = true
			original.Windows = []device.WindowFact{
				{ID: 7, Layer: 1, Bounds: d.Bounds(), Touchable: d.Bounds(), SingleRect: true},
			}

			fRoot := revalRoot(d.ID, 1)
			fRoot.WindowID, fRoot.HasWindowID = 7, true
			fCand := s3ScrollNode(1, 0, d, newBounds, "android.widget.ScrollView", "", "")
			fCand.WindowID, fCand.HasWindowID = 8, true
			fresh := revalCapture(d, fRoot, fCand)
			fresh.WindowListKnown = true
			fresh.Windows = []device.WindowFact{
				{ID: 7, Layer: 1, Bounds: d.Bounds(), Touchable: d.Bounds(), SingleRect: true},
				{ID: 8, Layer: 2, Bounds: d.Bounds(), Touchable: d.Bounds(), SingleRect: true},
			}
			req, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1, nil)
			decision, apiErr := planScrollRebind(req)
			if apiErr != nil || decision.Frame != nil {
				t.Fatalf("cross-window candidate must be rejected: decision=%+v err=%#v", decision, apiErr)
			}
		})

		t.Run("no WindowID multi-root fresh rejected without guessing", func(t *testing.T) {
			original := revalCapture(d, revalRoot(d.ID, 1),
				s3ScrollNode(1, 0, d, oldBounds, "android.widget.ScrollView", "", ""))
			r0 := transparentNode(0, -1, 0, d.ID, d.Bounds())
			r0.Package, r0.ClassName = "", ""
			r0.TextSet, r0.DescSet, r0.ResourceSet = false, false, false
			r0.HasClickable, r0.HasLongClick, r0.HasScrollable = false, false, false
			r0.HasCheckable, r0.HasSelected, r0.HasFocused = false, false, false
			r0.HasPassword = false
			r0.Children = []int{1, 3}
			rootA := proposalNode(1, 0, 1, d, d.Bounds(), "android.widget.FrameLayout", "")
			rootA.Children = []int{2}
			rootB := proposalNode(3, 0, 1, d, device.Rect{Left: 0, Top: 0, Right: 540, Bottom: 2400}, "android.widget.FrameLayout", "")
			rootB.Children = []int{4}
			listA := s3ScrollNode(2, 1, d, device.Rect{Left: 600, Top: 1100, Right: 1040, Bottom: 1700}, "android.widget.ScrollView", "", "")
			listA.Depth = 2
			listB := s3ScrollNode(4, 3, d, newBounds, "android.widget.ScrollView", "", "")
			listB.Depth = 2
			fresh := revalCapture(d, r0, rootA, listA, rootB, listB)
			fresh.Root = 0

			req, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1, nil)
			decision, apiErr := planScrollRebind(req)
			if apiErr != nil || decision.Frame != nil {
				t.Fatalf("multi-root without WindowID must not rebind: decision=%+v err=%#v", decision, apiErr)
			}
		})

		t.Run("L2 enclosingOK conservation blocks new signature and passes covered signatures", func(t *testing.T) {
			original := revalCapture(d, revalRoot(d.ID, 1),
				s3ScrollNode(1, 0, d, oldBounds, "android.widget.ScrollView", "", ""))
			cand := s3ScrollNode(2, 0, d, newBounds, "android.widget.ScrollView", "", "")
			cand.WindowID, cand.HasWindowID = 7, true
			cand.HasDrawingOrder, cand.DrawingOrder = true, 3
			root := revalRoot(d.ID, 2, 1)
			root.WindowID, root.HasWindowID = 7, true
			root.HasDrawingOrder, root.DrawingOrder = true, 0
			encl := revalButton(1, 0, 1, d.ID,
				device.Rect{Left: 40, Top: 1020, Right: 1040, Bottom: 1800}, "包围层", "", "")
			encl.WindowID, encl.HasWindowID = 7, true
			encl.HasDrawingOrder, encl.DrawingOrder = true, 5
			fresh := revalCapture(d, root, encl, cand)

			runWith := func(priorSigs overlapSignatures) scrollRebindDecision {
				req, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1,
					func(p *scrollPlan, v *tapPublicView) {
						p.relaxLevel = relaxLevelL2
						p.enclosingSigs = priorSigs
					})
				decision, _ := planScrollRebind(req)
				return decision
			}
			// Compute fresh enclosing signatures from candidate public node.
			var freshEnclosing overlapSignatures
			{
				reqTmp, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1, nil)
				for _, node := range reqTmp.FreshView.nodes {
					if ri, ok := reqTmp.FreshView.source[node.Ref]; ok && ri == 2 {
						freshEnclosing = refFacts(reqTmp.FreshView, node, true).enclosingSignatures()
					}
				}
			}
			if len(freshEnclosing) == 0 {
				t.Fatal("fixture must produce non-empty fresh enclosing signatures")
			}
			if d := runWith(overlapSignatures{}); d.Frame != nil {
				t.Fatalf("L2 new enclosing signature must fail enclosingOK in pool: %+v", d.Frame)
			}
			// Direct enclosingOK bidirectional check on the candidate scope.
			reqDirect, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1, nil)
			var candPub *protocol.Node
			for _, node := range reqDirect.FreshView.nodes {
				if ri, ok := reqDirect.FreshView.source[node.Ref]; ok && ri == 2 {
					candPub = node
					break
				}
			}
			scope := prepareScrollScope(reqDirect.Preview, refFacts(reqDirect.FreshView, candPub, true), "down", protocol.ScrollAmountStep, true)
			if scope == nil {
				t.Fatal("prepareScrollScope returned nil")
			}
			if scope.enclosingOK(&scrollPlan{relaxLevel: relaxLevelL2, enclosingSigs: overlapSignatures{}}) {
				t.Fatal("enclosingOK must reject uncovered new signature")
			}
			if !scope.enclosingOK(&scrollPlan{relaxLevel: relaxLevelL2, enclosingSigs: freshEnclosing}) {
				t.Fatal("enclosingOK must pass conserved signatures")
			}
			if !scope.enclosingOK(&scrollPlan{relaxLevel: relaxLevelL1, enclosingSigs: overlapSignatures{}}) {
				t.Fatal("enclosingOK is L1-noop")
			}
		})

		t.Run("axis conflict horizontal-only candidate for vertical request rejected", func(t *testing.T) {
			original := revalCapture(d, revalRoot(d.ID, 1),
				s3ScrollNode(1, 0, d, oldBounds, "android.widget.ScrollView", "", ""))
			horiz := s3ScrollNode(1, 0, d, newBounds, "android.widget.HorizontalScrollView", "", "")
			fresh := revalCapture(d, revalRoot(d.ID, 1), horiz)
			req, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1, nil)
			decision, apiErr := planScrollRebind(req)
			if apiErr != nil || decision.Frame != nil {
				t.Fatalf("axis-incompatible candidate must be rejected: decision=%+v err=%#v", decision, apiErr)
			}
		})

		t.Run("not directRef nested flat strip axis guard", func(t *testing.T) {
			original := revalCapture(d, revalRoot(d.ID, 1),
				s3ScrollNode(1, 0, d, oldBounds, "android.widget.ScrollView", "", ""))
			// Outer large vertical-compatible container holding an inner flat horizontal strip with unknown axis.
			outer := s3ScrollNode(1, 0, d, device.Rect{Left: 40, Top: 1000, Right: 1040, Bottom: 2200}, "android.widget.FrameLayout", "", "")
			innerBounds := device.Rect{Left: 80, Top: 1150, Right: 960, Bottom: 1210} // 880x60 flat strip
			inner := s3ScrollNode(2, 1, d, innerBounds, "android.widget.FrameLayout", "", "")
			inner.Depth = 2
			outer.Children = []int{2}
			fresh := revalCapture(d, revalRoot(d.ID, 1), outer, inner)
			req, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1,
				func(p *scrollPlan, v *tapPublicView) {
					p.directRef = false
				})
			// Verify axis compatibility predicate directly on inner public node:
			var innerNode *protocol.Node
			for _, node := range req.FreshView.nodes {
				if ri, ok := req.FreshView.source[node.Ref]; ok && ri == 2 {
					innerNode = node
					break
				}
			}
			if innerNode == nil {
				t.Fatal("inner strip missing from fresh view")
			}
			if scrollContainerAxisCompatible(req.FreshView, innerNode, "down") {
				t.Fatalf("fixture inner strip must fail scrollContainerAxisCompatible")
			}
			decision, _ := planScrollRebind(req)
			if decision.Frame != nil && decision.Frame.containerIndex == 2 {
				t.Fatalf("!directRef flat strip bypassed axis guard: %+v", decision.Frame)
			}
		})

		t.Run("STOP predicate aborts with stopped code and zero frame", func(t *testing.T) {
			original := revalCapture(d, revalRoot(d.ID, 1),
				s3ScrollNode(1, 0, d, oldBounds, "android.widget.ScrollView", "", ""))
			fresh := revalCapture(d, revalRoot(d.ID, 1),
				s3ScrollNode(1, 0, d, newBounds, "android.widget.ScrollView", "", ""))
			req, _ := buildS3RebindRequest(t, original, fresh, "down", protocol.ScrollAmountStep, 1, nil)
			req.Stopped = func() bool { return true }
			decision, apiErr := planScrollRebind(req)
			if apiErr == nil || apiErr.Code != protocol.CodeStopped || decision.Frame != nil {
				t.Fatalf("stopped rebind must return stopped error: decision=%+v err=%#v", decision, apiErr)
			}
		})
	})

	t.Run("Act integration Stage 1 unique ResourceID rebinds with auto_recovery attempts=1 and replay", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			oldBounds := device.Rect{Left: 100, Top: 200, Right: 980, Bottom: 800}
			decoyBounds := device.Rect{Left: 100, Top: 1800, Right: 980, Bottom: 2360}
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				return revalCapture(display, revalRoot(display.ID, 1),
					s3ScrollNode(1, 0, display, oldBounds, "android.widget.ScrollView", "", "main_res"))
			}))
			start := h.startSession()
			container := findRole(currentTree(t, h.engine).Root, protocol.RoleScroll)
			if container == nil {
				t.Fatal("original scroll container missing")
			}
			var freshCap device.Capture
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				wrapBounds := device.Rect{Left: 150, Top: 1000, Right: 950, Bottom: 1700}
				wrap := proposalNode(1, 0, 1, display, wrapBounds, "android.widget.FrameLayout", "")
				c1 := s3ScrollNode(2, 1, display, device.Rect{Left: 180, Top: 1050, Right: 920, Bottom: 1650}, "android.widget.ScrollView", "", "main_res")
				c1.Depth = 2
				c1.RawBounds = c1.Bounds
				wrap.Children = []int{2}
				c2 := s3ScrollNode(3, 0, display, decoyBounds, "android.widget.ScrollView", "", "decoy_res")
				freshCap = revalCapture(display, revalRoot(display.ID, 1, 3), wrap, c1, c2)
				return freshCap
			}))
			request := &protocol.ActRequest{Reference: start.Observation.ID, Operation: staticScrollOperation(container.Ref, "down")}
			request.Operation.Amount = protocol.ScrollAmountStep
			result := h.actWith(t, "PscrollStage1", request)
			issue42RequireExecutedScroll(t, result)
			preview, err := h.engine.projector.Preview(&freshCap)
			if err != nil {
				t.Fatal(err)
			}
			wantRecovered := projectionPublicRefForRaw(preview, 2)
			if result.AutoRecovery == nil || result.AutoRecovery.Strategy != protocol.AutoRecoveryScrollRebind ||
				result.AutoRecovery.Attempts != 1 || result.AutoRecovery.OriginalRef != container.Ref ||
				result.AutoRecovery.RecoveredRef != wantRecovered {
				t.Fatalf("auto_recovery = %+v, want scroll_rebind attempts=1 original=%s recovered=%s",
					result.AutoRecovery, container.Ref, wantRecovered)
			}
			if swipeCount(h) != 1 {
				t.Fatalf("expected exactly 1 dispatched swipe, got %d", swipeCount(h))
			}
			requireRecoveryReplay(t, h, request, result)
		})
	})

	t.Run("Act integration Stage 1 shared non-dynamic text rebinds", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			oldBounds := device.Rect{Left: 100, Top: 200, Right: 980, Bottom: 800}
			decoyBounds := device.Rect{Left: 100, Top: 1800, Right: 980, Bottom: 2360}
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				return revalCapture(display, revalRoot(display.ID, 1),
					s3ScrollNode(1, 0, display, oldBounds, "android.widget.ScrollView", "会话列表", ""))
			}))
			start := h.startSession()
			container := findRole(currentTree(t, h.engine).Root, protocol.RoleScroll)
			var freshCap device.Capture
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				wrapBounds := device.Rect{Left: 150, Top: 1000, Right: 950, Bottom: 1700}
				wrap := proposalNode(1, 0, 1, display, wrapBounds, "android.widget.FrameLayout", "")
				c1 := s3ScrollNode(2, 1, display, device.Rect{Left: 180, Top: 1050, Right: 920, Bottom: 1650}, "android.widget.ScrollView", "会话列表", "")
				c1.Depth = 2
				c1.RawBounds = c1.Bounds
				wrap.Children = []int{2}
				c2 := s3ScrollNode(3, 0, display, decoyBounds, "android.widget.ScrollView", "通知列表", "")
				freshCap = revalCapture(display, revalRoot(display.ID, 1, 3), wrap, c1, c2)
				return freshCap
			}))
			request := &protocol.ActRequest{Reference: start.Observation.ID, Operation: staticScrollOperation(container.Ref, "down")}
			request.Operation.Amount = protocol.ScrollAmountStep
			result := h.actWith(t, "PscrollTextStage1", request)
			issue42RequireExecutedScroll(t, result)
			if result.AutoRecovery == nil || result.AutoRecovery.Strategy != protocol.AutoRecoveryScrollRebind ||
				result.AutoRecovery.Attempts != 1 {
				t.Fatalf("auto_recovery = %+v, want scroll_rebind attempts=1", result.AutoRecovery)
			}
			preview, _ := h.engine.projector.Preview(&freshCap)
			if result.AutoRecovery.RecoveredRef != projectionPublicRefForRaw(preview, 2) {
				t.Fatalf("recovered_ref = %s, want replacement container ref", result.AutoRecovery.RecoveredRef)
			}
		})
	})

	t.Run("Act integration Stage 3 unique small horizontal strip fallback", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			oldBounds := device.Rect{Left: 50, Top: 300, Right: 1030, Bottom: 460}
			smallBounds := device.Rect{Left: 40, Top: 2000, Right: 460, Bottom: 2080}
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				return revalCapture(display, revalRoot(display.ID, 1),
					s3ScrollNode(1, 0, display, oldBounds, "android.widget.HorizontalScrollView", "", "old_strip"))
			}))
			start := h.startSession()
			container := findRole(currentTree(t, h.engine).Root, protocol.RoleScroll)
			if container == nil {
				t.Fatal("original horizontal scroll missing")
			}
			h.device.scriptCaptures(proposalCaptureStep(func(display device.Display) device.Capture {
				return revalCapture(display, revalRoot(display.ID, 1),
					s3ScrollNode(1, 0, display, smallBounds, "android.widget.HorizontalScrollView", "", "far_strip"))
			}))
			request := &protocol.ActRequest{Reference: start.Observation.ID, Operation: protocol.Operation{
				Type: "scroll", Container: &protocol.Target{UseRef: true, Ref: container.Ref},
				Direction: "right", Amount: protocol.ScrollAmountStep,
			}}
			result := h.actWith(t, "PscrollStage3", request)
			issue42RequireExecutedScroll(t, result)
			if result.AutoRecovery == nil || result.AutoRecovery.Strategy != protocol.AutoRecoveryScrollRebind ||
				result.AutoRecovery.Attempts != 1 {
				t.Fatalf("auto_recovery = %+v, want scroll_rebind attempts=1", result.AutoRecovery)
			}
			if swipeCount(h) != 1 {
				t.Fatalf("expected one swipe, got %d", swipeCount(h))
			}
		})
	})

	t.Run("Act integration STOP during scroll rebind preview yields zero dispatch no O no auto_recovery", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			oldBounds := device.Rect{Left: 100, Top: 200, Right: 980, Bottom: 800}
			newBounds := device.Rect{Left: 100, Top: 1050, Right: 980, Bottom: 1650}
			step := func(bounds device.Rect, res string) captureStep {
				return proposalCaptureStep(func(display device.Display) device.Capture {
					return revalCapture(display, revalRoot(display.ID, 1),
						s3ScrollNode(1, 0, display, bounds, "android.widget.ScrollView", "", res))
				})
			}
			h.device.scriptCaptures(step(oldBounds, "main_res"))
			start := h.startSession()
			container := findRole(currentTree(t, h.engine).Root, protocol.RoleScroll)
			h.device.scriptCaptures(step(newBounds, "main_res"))

			projector := h.engine.projector
			h.engine.projector = tapPreviewFuncProjector{Projector: projector, preview: func(capture *device.Capture) (*Projection, error) {
				preview, err := projector.Preview(capture)
				if _, stopErr := h.engine.Stop(context.Background(), &protocol.ControlStopRequest{
					AppInstanceID: h.appInstance, StopSeq: 1, Reason: "user_stop",
				}); stopErr != nil {
					t.Errorf("STOP failed: %v", stopErr)
				}
				return preview, err
			}}
			request := &protocol.ActRequest{Reference: start.Observation.ID, Operation: staticScrollOperation(container.Ref, "down")}
			result := h.actWith(t, "PscrollRebindStop", request)
			requireNotExecuted(t, result, protocol.CodeStopped)
			proposalRequireNoDispatch(t, h)
			if result.AutoRecovery != nil || result.Observation != nil {
				t.Fatalf("stopped scroll rebind leaked recovery or O: %+v", result)
			}
		})
	})
}
