package engine

import (
	"testing"
	"testing/synctest"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func useDeclared(n *device.RawNode) {
	n.HasClickable, n.Clickable = true, false
	n.TapEvidence.HasA11yClick, n.TapEvidence.A11yClick = true, true
}

func TestActTapProofRebind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarnessWithLogger(t, false, nil)
		page := func(rebound bool) captureStep {
			return proposalCaptureStep(func(d device.Display) device.Capture {
				f := rebindIntegrationCard(d, rebound)
				if rebound {
					useDeclared(&f.Nodes[1])
				}
				return f
			})
		}
		h.device.scriptCaptures(page(false))
		start := h.startSession()
		card := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "购买")
		h.device.scriptCaptures(page(true), page(false))
		before := h.device.captureCount()
		result := h.actWith(t, "PproofRebind", h.tapRefRequest(t, start.Observation.ID, card.Ref))
		requireActRejectionDetails(t, result, "tap", card.Ref, targetChangedReasonCapabilityChanged)
		requireRecoveryAttempts(t, result, protocol.AutoRecoveryContainerRebind)
		proposalRequireNoDispatch(t, h)
		if h.device.captureCount() != before+1 {
			t.Fatal("retried a unique mismatched proof")
		}
	})
}

func proofStrip(d device.Display, proof device.TapProof) device.Capture {
	p := transparentNode(1, 0, 1, d.ID, d.Bounds())
	f := revalCapture(d, revalRoot(d.ID, 1), p)
	f.WindowListKnown = true
	f.Windows = []device.WindowFact{{ID: 7, Package: "com.example", Bounds: d.Bounds(), Touchable: d.Bounds(), SingleRect: true, RegionVerified: true}}
	for k := range 3 {
		x := 80 + k*160
		cell := transparentNode(0, 0, 0, d.ID, device.Rect{Left: x, Top: 600, Right: x + 160, Bottom: 740})
		cell.ResourceID = []string{"outer", "second", "third"}[k]
		cell.TapEvidence.SourceOrdinal = k
		cell.TapEvidence.Hints = 1
		if k > 0 || proof == device.TapNative {
			cell.Clickable = true
		}
		if k == 0 && proof == device.TapDeclared {
			useDeclared(&cell)
		}
		if k == 0 && proof == device.TapNone {
			cell.TapEvidence.Hints = 0
		}
		if k == 1 && (proof == device.TapUnit || proof == device.TapNone) {
			cell.TapEvidence.Hints = 8
		}
		u := len(f.Nodes)
		actRebindTestAppend(&f, 1, cell)
		image := transparentNode(0, 0, 0, d.ID, device.Rect{Left: x + 40, Top: 600, Right: x + 120, Bottom: 680})
		image.ClassName = "android.widget.ImageView"
		actRebindTestAppend(&f, u, image)
		label := transparentNode(0, 0, 0, d.ID, device.Rect{Left: x + 30, Top: 690, Right: x + 130, Bottom: 740})
		label.Text = []string{"alpha", "beta", "gamma"}[k]
		label.ClassName = "android.widget.TextView"
		label.TapEvidence.Hints = 1
		actRebindTestAppend(&f, u, label)
	}
	for j := 1; j < len(f.Nodes); j++ {
		n := &f.Nodes[j]
		n.ScreenBounds, n.HasScreenBounds = n.Bounds, true
		n.WindowID, n.HasWindowID = 7, true
		h := &n.TapEvidence
		h.HasVisible, h.HasEditable, h.HasHints, h.HasA11yClick, h.HasFocusable = true, true, true, true, true
	}
	return f
}

func proofPage(proof device.TapProof, mutate func(*device.Capture)) captureStep {
	return proposalCaptureStep(func(d device.Display) device.Capture {
		f := proofStrip(d, proof)
		if mutate != nil {
			mutate(&f)
		}
		return f
	})
}

func TestActTapProofBindings(t *testing.T) {
	for _, p := range []device.TapProof{device.TapNative, device.TapDeclared, device.TapGroup, device.TapUnit} {
		for _, child := range []bool{false, true} {
			t.Run(string(p), func(t *testing.T) {
				h := newTapScopeHarness(t)
				h.device.scriptCaptures(proofPage(p, nil))
				start := h.startSession()
				obs := observationStateByID(t, h.engine, start.Observation.ID)
				if !obs.Projection.Capture.TapPrepared() || obs.Projection.Capture.Nodes[2].TapProof() != p {
					t.Fatalf("unprepared %v", obs.Projection.Capture.TapProofs)
				}
				ref := projectionPublicRefForRaw(obs.Projection, 2)
				if child {
					ref = projectionPublicRefForRaw(obs.Projection, 4)
					no := false
					request := bubbleRequest(start.Observation.ID, ref, &no)
					first := h.actWith(t, "PdisabledBubble", request)
					details := proposalRequireStaticReason(t, first, protocol.CodeNodeUnsupported, "target_missing_action")
					candidates := details["candidates"].([]map[string]any)
					if len(candidates) == 0 || candidates[0]["ref"] != projectionPublicRefForRaw(obs.Projection, 2) {
						t.Fatalf("wrong candidates %v", candidates)
					}
					grade := map[device.TapProof]any{device.TapDeclared: "declared", device.TapGroup: "inferred", device.TapUnit: "inferred"}[p]
					if candidates[0]["tap_confidence"] != grade {
						t.Fatalf("grade %v", candidates)
					}
					candidates[0]["tap_confidence"] = "mutated"
					status, err := h.engine.Status("agent", "PdisabledBubble")
					if err != nil || status.Error.Details["candidates"].([]map[string]any)[0]["tap_confidence"] != grade {
						t.Fatal("history was mutated")
					}
					duplicate := h.actWith(t, "PdisabledBubble", request)
					if duplicate.Error.Details["candidates"].([]map[string]any)[0]["tap_confidence"] != grade {
						t.Fatal("duplicate did not preserve grade")
					}
					requireReadyObservation(t, h, start.Observation.ID)
					proposalRequireNoDispatch(t, h)
				}
				h.device.scriptCaptures(proofPage(p, func(f *device.Capture) {
					if p == device.TapNative {
						f.Nodes[2].TapEvidence.A11yClick = true
					}
					if p == device.TapGroup {
						f.Nodes[2].TapEvidence.Hints = 0
						useDeclared(&f.Nodes[5])
						f.Nodes[5].ResourceID = "replacement"
					}
				}))
				r := h.actWith(t, "PproofTap", bubbleRequest(start.Observation.ID, ref, nil))
				proposalRequireExecuted(t, r)
				area := obs.Projection.Capture.Nodes[2].Bounds
				if child {
					area = obs.Projection.Capture.Nodes[4].Bounds
				}
				tapBubbleProposalRequireTapWithin(t, h, area)
			})
		}
	}
}

func TestActTapProofChanges(t *testing.T) {
	for _, tc := range []struct {
		old, next   device.TapProof
		activeChild bool
	}{
		{device.TapDeclared, device.TapGroup, false}, {device.TapGroup, device.TapUnit, false},
		{device.TapUnit, device.TapNone, false}, {device.TapUnit, device.TapDeclared, false},
		{device.TapNative, device.TapDeclared, false}, {device.TapDeclared, device.TapNative, false},
		{device.TapDeclared, device.TapDeclared, true},
	} {
		t.Run(string(tc.old)+"_to_"+string(tc.next), func(t *testing.T) {
			h := newTapScopeHarness(t)
			h.device.scriptCaptures(proofPage(tc.old, nil))
			start := h.startSession()
			obs := observationStateByID(t, h.engine, start.Observation.ID)
			idx := 2
			if tc.activeChild {
				idx = 4
			}
			ref := projectionPublicRefForRaw(obs.Projection, idx)
			h.device.scriptCaptures(proofPage(tc.next, func(f *device.Capture) {
				if tc.activeChild {
					useDeclared(&f.Nodes[4])
				}
			}), proofPage(tc.old, nil))
			before := h.device.captureCount()
			r := h.actWith(t, "PproofChange", bubbleRequest(start.Observation.ID, ref, nil))
			requireActRejectionDetails(t, r, "tap", ref, targetChangedReasonCapabilityChanged)
			requireRecoveryAttempts(t, r)
			proposalRequireNoDispatch(t, h)
			if h.device.captureCount() != before+1 || observationStatus(h, start.Observation.ID) != ObservationRetired || r.Observation == nil {
				t.Fatalf("bad retirement or retry: %+v", r)
			}
			if next := observationStateByID(t, h.engine, r.Observation.ID); next.Projection.Capture.Nodes[2].TapProof() != tc.next {
				t.Fatal("published stale proof")
			}
		})
	}
}

func TestActTapProofSubmit(t *testing.T) {
	for _, recoverSecond := range []bool{false, true} {
		bounds := submitTextInputBounds()
		page := func(text string, declared bool) captureStep {
			return func(dev *fakeDevice, d device.Display) (device.Capture, error) {
				f, err := submitTextPageStep(bounds, text, true, true)(dev, d)
				if declared {
					useDeclared(&f.Nodes[2])
				}
				return f, err
			}
		}
		h, dev, oid, ref, root := newSubmitTextHarness(t, page("", true))
		button := proposalFindLabel(t, root, "Search")
		h.device.scriptCaptures(page("", true), page("hello", false), page("hello", recoverSecond), page("hello", recoverSecond))
		dev.getSteps = []textGetStep{{result: exactText("hello")}}
		dev.setSteps = []textSetStep{{result: exactText("hello")}}
		yes := true
		result := h.actWith(t, "PproofSubmit", submitTextActRequest(oid, ref, "hello", &yes, button.Ref))
		taps, writes, _, keys := dev.counts()
		if writes != 1 || keys != 0 {
			t.Fatalf("writes=%d keys=%d", writes, keys)
		}
		if recoverSecond {
			if result.Outcome != OutcomeExecuted || taps != 1 {
				t.Fatalf("recovered %+v taps=%d", result, taps)
			}
		} else {
			if result.Outcome != OutcomePartial || taps != 0 {
				t.Fatalf("exhausted %+v taps=%d", result, taps)
			}
			requireSubmitReason(t, result, protocol.CodeTextSubmitNotExecuted, textReasonSubmitTargetUnconfirmed)
		}
	}
}

// The same physical cell can be addressed through a coextensive tappable
// parent, or through a passive sibling label. Never pick a new owner because
// it has a stronger grade on revalidation.
func TestActTapProofIndirect(t *testing.T) {
	for _, via := range []string{"delegate", "colocated"} {
		page := func(p device.TapProof) captureStep {
			return proofPage(p, func(f *device.Capture) {
				f.Nodes = f.Nodes[:5]
				f.Nodes[1].Children = []int{2}
				parent := &f.Nodes[1]
				r := f.Nodes[2].Bounds
				if via == "delegate" {
					parent.Clickable, parent.Text = true, "parent"
					parent.Bounds, parent.ScreenBounds, parent.RawBounds = r, r, r
				} else {
					label := transparentNode(0, 0, 0, f.Display.ID, r)
					label.ClassName, label.Text = "android.widget.TextView", "sibling"
					label.WindowID, label.HasWindowID = 7, true
					label.TapEvidence.SourceOrdinal = 1
					actRebindTestAppend(f, 1, label)
				}
			})
		}
		for _, proof := range []device.TapProof{device.TapNative, device.TapDeclared, device.TapUnit} {
			for _, change := range []bool{false, true} {
				t.Run(via+"_"+string(proof), func(t *testing.T) {
					h := newTapScopeHarness(t)
					h.device.scriptCaptures(page(proof))
					start := h.startSession()
					obs := observationStateByID(t, h.engine, start.Observation.ID)
					if got := obs.Projection.Capture.Nodes[2].TapProof(); got != proof {
						t.Fatalf("got %q", got)
					}
					idx := 1
					if via == "colocated" {
						idx = 5
					}
					ref := projectionPublicRefForRaw(obs.Projection, idx)
					next := proof
					if change {
						next = device.TapDeclared
						if proof == next {
							next = device.TapUnit
						}
					}
					h.device.scriptCaptures(page(next), page(proof))
					r := h.actWith(t, "Pindirect", bubbleRequest(start.Observation.ID, ref, nil))
					if change {
						requireActRejectionDetails(t, r, "tap", ref, targetChangedReasonCapabilityChanged)
						proposalRequireNoDispatch(t, h)
						return
					}
					proposalRequireExecuted(t, r)
					tapBubbleProposalRequireTapWithin(t, h, obs.Projection.Capture.Nodes[2].Bounds)
				})
			}
		}
	}
}

func TestActTapProofRebindAmbiguity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarnessWithLogger(t, false, nil)
		h.device.scriptCaptures(proposalCaptureStep(func(d device.Display) device.Capture {
			return rebindIntegrationCard(d, false)
		}))
		start := h.startSession()
		card := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "购买")
		h.device.scriptCaptures(proposalCaptureStep(func(d device.Display) device.Capture {
			f := rebindIntegrationCard(d, true)
			r := f.Nodes[1].Bounds
			r.Top, r.Bottom = 850, 1050
			other := revalButton(0, 0, 0, d.ID, r, "购买", "", "other")
			useDeclared(&other)
			actRebindTestAppend(&f, 0, other)
			return f
		}))
		result := h.actWith(t, "PproofAmbiguous", h.tapRefRequest(t, start.Observation.ID, card.Ref))
		requireActRejectionDetails(t, result, "tap", card.Ref, targetChangedReasonTargetAmbiguous)
		requireRecoveryAttempts(t, result, protocol.AutoRecoveryContainerRebind, protocol.AutoRecoveryTransientRetry)
		proposalRequireNoDispatch(t, h)
	})
}
