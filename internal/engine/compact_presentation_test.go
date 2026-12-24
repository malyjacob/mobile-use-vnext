package engine

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Raw capture, including a uniquely named enclosing item for strict snap.
// The cover, parent target and corner target have no labels or resources.
func presentationPage() []rawNodeSpec {
	return []rawNodeSpec{
		{Parent: -1, Bounds: screenRect(), Class: "android.widget.FrameLayout"},
		{Parent: 0, Bounds: device.Rect{Left: 60, Top: 120, Right: 940, Bottom: 920}, Class: "android.widget.LinearLayout", Desc: "Albums", Clickable: true},
		{Parent: 1, Bounds: device.Rect{Left: 120, Top: 240, Right: 520, Bottom: 840}, Class: "android.widget.FrameLayout", Clickable: true},
		{Parent: 2, Bounds: device.Rect{Left: 120, Top: 240, Right: 520, Bottom: 640}, Class: "android.widget.ImageView"},
		{Parent: 2, Bounds: device.Rect{Left: 130, Top: 250, Right: 260, Bottom: 300}, Class: "android.widget.TextView", Text: "28"},
		{Parent: 2, Bounds: device.Rect{Left: 432, Top: 552, Right: 512, Bottom: 632}, Class: "android.view.View", Clickable: true},
		{Parent: 2, Bounds: device.Rect{Left: 120, Top: 650, Right: 520, Bottom: 750}, Class: "android.widget.TextView", Text: "City Walk"},
		{Parent: 0, Bounds: device.Rect{Left: 30, Top: 1020, Right: 500, Bottom: 1140}, Class: "android.widget.Button", Text: "Refresh", Clickable: true},
	}
}

func presentationStep(specs []rawNodeSpec) captureStep {
	return func(_ *fakeDevice, d device.Display) (device.Capture, error) {
		frame := buildCapture(d, specs)
		for i := range frame.Nodes {
			n := &frame.Nodes[i]
			n.HasChecked, n.HasFocused, n.HasSelected, n.HasPassword = true, true, true, true
			n.HasCheckable, n.HasClickable, n.HasLongClick, n.HasScrollable = true, true, true, true
			if n.Parent >= 0 {
				n.Depth = frame.Nodes[n.Parent].Depth + 1
			}
		}
		return frame, nil
	}
}

func presentationStart(t *testing.T, h *harness) (*protocol.Observation, *protocol.ReadNode) {
	t.Helper()
	h.engine.cfg.Settle = SettlePolicies{}
	h.device.scriptCaptures(presentationStep(presentationPage()))
	first := h.startSession().Observation
	requireFullTree(t, first, 1)
	card := readNodeByLabel(first.Tree.Full.Root, "City Walk")
	if card == nil || card.Role != protocol.RoleButton || !slices.Equal(card.Label, []string{"28", "City Walk"}) ||
		len(card.Children) != 1 || card.Children[0].Role != protocol.RoleView || len(card.Children[0].Label) != 0 {
		t.Fatal("fixture did not promote card and retain the unlabeled child")
	}
	for _, target := range []*protocol.ReadNode{card, card.Children[0]} {
		if !slices.Equal(target.Actions, []protocol.Action{protocol.ActionTap}) ||
			target.TapConfidence.For(target.Actions) != protocol.TapNative || target.Bounds != protocol.HiddenBounds() {
			t.Fatalf("unexpected compact target %s", target.Ref)
		}
	}
	return first, card
}

func TestCompactPresentationTapAndInspect(t *testing.T) {
	h := newTapScopeHarness(t)
	first, card := presentationStart(t, h)
	child := card.Children[0]
	parentTap := h.actWith(t, "Pparent", h.tapRefRequest(t, first.ID, card.Ref))
	proposalRequireExecuted(t, parentTap)
	if parentTap.Observation == nil {
		t.Fatal("no fresh observation after card tap")
	}
	current := observationStateByID(t, h.engine, parentTap.Observation.ID)
	liveCard := readNodeByLabel(current.Compact.Root, "City Walk")
	if liveCard == nil || len(liveCard.Children) != 1 || liveCard.Children[0].Ref != child.Ref {
		t.Fatal("lost child after tapping its parent")
	}
	childTap := h.actWith(t, "Pcorner", h.tapRefRequest(t, current.ID, liveCard.Children[0].Ref))
	proposalRequireExecuted(t, childTap)
	page := presentationPage()
	points := h.device.taps
	if len(points) != 2 || !page[2].Bounds.Contains(points[0][0], points[0][1]) ||
		page[5].Bounds.Contains(points[0][0], points[0][1]) || !page[5].Bounds.Contains(points[1][0], points[1][1]) {
		t.Fatalf("wrong card or corner dispatch: %v", points)
	}
	// Reading the retired O still exposes the original unpromoted source.
	before := h.device.captureCount()
	result, err := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: first.ID, Ref: card.Ref})
	if err != nil || result.Inspection == nil || result.Inspection.ObservationID != first.ID {
		t.Fatalf("inspect original card: %v", err)
	}
	full := result.Inspection.Blocks[0].Root
	if full == nil || full.Role != protocol.RoleView || len(full.Label) != 0 || len(full.Children) != 4 ||
		full.Children[0].Role != protocol.RoleImage || full.Children[2].Ref != child.Ref ||
		!slices.Equal(full.Children[1].Label, []string{"28"}) || !slices.Equal(full.Children[3].Label, []string{"City Walk"}) {
		t.Fatal("inspect returned projected content instead of original card")
	}
	for i, n := range full.Children {
		if n.Bounds != protocol.KnownBounds(protocol.Bounds(page[i+3].Bounds)) {
			t.Fatalf("lost geometry on %s", n.Ref)
		}
	}
	if before != h.device.captureCount() {
		t.Fatal("inspect recaptured the device")
	}
}

func TestCompactPresentationTapRevalidation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		index int
	}{
		{"card", 2}, {"corner", 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTapScopeHarness(t)
			first, target := presentationStart(t, h)
			if tc.index == 5 {
				target = target.Children[0]
			}
			changed := presentationPage()
			changed[tc.index].Clickable = false
			h.device.scriptCaptures(presentationStep(changed))
			result := h.actWith(t, "Pchanged", h.tapRefRequest(t, first.ID, target.Ref))
			requireNotExecuted(t, result, protocol.CodeTargetChanged)
			if len(h.device.taps) != 0 {
				t.Fatal("lost tap was transferred to another target")
			}
		})
	}
}

func TestCompactPresentationStrictSnap(t *testing.T) {
	encoder := &snapCropEncoder{}
	encoder.data = []byte("fixture")
	h := snapHarness(t, false, encoder)
	first, card := presentationStart(t, h)
	h.device.mu.Lock()
	h.device.probeHasGeometry = true
	h.device.probeWidth, h.device.probeHeight = 1080, 2400
	h.device.mu.Unlock()
	page := presentationPage()
	request := &protocol.SnapRequest{Reference: first.ID, Node: &card.Ref, Strict: new(true)}
	crop := protocol.Bounds(page[2].Bounds)
	setFakeImageSource(h, time.Now())
	snapCheckResult(t, h, request, &crop, "")
	child := card.Children[0]
	childCrop := protocol.Bounds(page[5].Bounds)
	snapCheckResult(t, h, &protocol.SnapRequest{Reference: first.ID, Node: &child.Ref, Strict: new(true)}, &childCrop, "")
	// The disappearing control turns the card into a folded leaf. Even with
	// the same rectangle, strict verification now checks the absorbed title.
	page[5].Hidden = true
	h.device.scriptCaptures(presentationStep(page))
	snapCheckResult(t, h, request, &crop, "")
	page[6].Text = "Another item"
	h.device.scriptCaptures(presentationStep(page))
	snapCheckResult(t, h, request, nil, protocol.CodeTargetChanged)
	if encoder.callCount() != 3 || fakeImageCalls(h.device) != 3 || h.currentObservationID() != first.ID {
		t.Fatal("strict recheck read pixels on rejection or published an observation")
	}
}

func TestCompactPresentationRoleFlipBaseline(t *testing.T) {
	h := newTapScopeHarness(t)
	first, card := presentationStart(t, h)
	page := presentationPage()
	page[5].Bounds.Left = 419 // one pixel outside the lower-right quarter
	h.device.scriptCaptures(presentationStep(page))
	next := baselineObserve(t, h, "Pexpanded", first.ID)
	requireFullTree(t, next, 2)
	expanded := readNodeByRef(next.Tree.Full.Root, card.Ref)
	if expanded == nil || expanded.Role != protocol.RoleView || len(expanded.Children) != 3 {
		t.Fatal("expected same-ref role change and full fallback")
	}
	if _, err := observation.ReadDiff(first.ID, first.Tree.Full, next.Tree.Full); err == nil {
		t.Fatal("same-ref role change was represented as a delta")
	}
	h.device.scriptCaptures(presentationStep(presentationPage()))
	back := baselineObserve(t, h, "Ppromoted", next.ID)
	if !requireBaselineDelta(t, back, 3, first.ID).IsEmpty() {
		t.Fatal("return must reselect the original promoted baseline")
	}
}

func presentationCard(t *testing.T, root *protocol.ReadNode) *protocol.ReadNode {
	t.Helper()
	owner := readNodeByLabel(root, "Albums")
	if owner == nil || len(owner.Children) != 1 {
		t.Fatal("missing card or changed enclosing item")
	}
	return owner.Children[0]
}

func TestCompactPresentationResourceWaitAndDetail(t *testing.T) {
	h := settleHarness(t)
	h.engine.cfg.Wait = fastWaitPolicy()
	page := presentationPage()
	page[2].ResourceID = "com.example:id/first_album"
	h.device.scriptCaptures(presentationStep(page))
	first := h.startSession().Observation
	requireFullTree(t, first, 1)
	original := presentationCard(t, first.Tree.Full.Root)
	if original.Resource != nil || original.Role != protocol.RoleView || len(original.Children) != 3 {
		t.Fatal("a named card should omit its resource only after the promotion decision")
	}

	renamed := slices.Clone(page)
	renamed[2].ResourceID = "com.example:id/second_album"
	h.device.scriptCaptures(presentationStep(page), presentationStep(renamed))
	refresh := readNodeByLabel(first.Tree.Full.Root, "Refresh")
	result := h.actWith(t, "Prename", h.tapRefRequest(t, first.ID, refresh.Ref))
	proposalRequireExecuted(t, result)
	requireChanges(t, result.Observation, protocol.TreeChangeDetailOnly, "")

	// A hidden resource cannot trigger a match. It stays available by ref.
	h.engine.cfg.Wait.MaxSamples = 1
	before := h.device.captureCount()
	wait, err := h.engine.WaitFor(t.Context(), "agent", "PwaitResource", &protocol.WaitForRequest{
		Reference: result.Observation.ID, Target: &protocol.QueryTarget{Text: renamed[2].ResourceID},
		Full: true, TimeoutSeconds: 1,
	})
	if err != nil || wait.Error != nil || wait.Wait == nil || wait.Wait.Trigger != protocol.WaitTriggerTimeout || wait.Wait.Condition != "unmet" ||
		h.device.captureCount() != before+1 {
		t.Fatalf("hidden resource matched: %v %+v", err, wait)
	}
	requireFullTree(t, wait.Observation, 3)
	for _, tc := range []struct {
		obs *protocol.Observation
		id  string
	}{{first, page[2].ResourceID}, {wait.Observation, renamed[2].ResourceID}} {
		card := presentationCard(t, tc.obs.Tree.Full.Root)
		checked, err := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: tc.obs.ID, Target: &protocol.QueryTarget{Text: tc.id}})
		if err != nil || checked.Inspection == nil || checked.Inspection.Total != 0 {
			t.Fatalf("inspect hidden name: %v", err)
		}
		checked, err = h.engine.Inspect("agent", &protocol.InspectRequest{Reference: tc.obs.ID, Ref: card.Ref})
		if err != nil {
			t.Fatal(err)
		}
		detail := checked.Inspection.Blocks[0].Root
		if detail == nil || card.Resource != nil || card.Ref != detail.Ref || detail.Resource == nil || *detail.Resource != tc.id {
			t.Fatal("detailed name or target lost across observations")
		}
	}
}

func TestCompactPresentationVisualEligibility(t *testing.T) {
	for _, tc := range []struct {
		name, before, after, wantVisual string
	}{
		{"promoted badge", "", "", ""},
		{"name reappears", "City Walk", "03:42", ""},
		{"name retained", "03:42", "03:43", protocol.VisualChangeUnchanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := settleHarness(t)
			page := presentationPage()
			if tc.before != "" {
				page[2].ResourceID = "com.example:id/album"
				page[6].Text = tc.before
			}
			h.device.scriptCaptures(presentationStep(page))
			first := h.startSession().Observation
			next := slices.Clone(page)
			if tc.after != "" {
				next[6].Text = tc.after
			} else {
				next[4].Text = "29"
			}
			h.device.scriptCaptures(presentationStep(page), presentationStep(next))
			var tracks []string
			h.engine.visualSampler = sampleFunc(func(_ context.Context, req device.VisualRequest) (device.VisualSample, error) {
				tracks = append(tracks, req.Track)
				return syntheticVisual(req), nil
			})
			refresh := readNodeByLabel(first.Tree.Full.Root, "Refresh")
			result := h.actWith(t, "Prefresh", h.tapRefRequest(t, first.ID, refresh.Ref))
			proposalRequireExecuted(t, result)
			requireChanges(t, result.Observation, "", tc.wantVisual)
			want := []string{"auto"}
			if tc.wantVisual != "" {
				want = append(want, "renderer")
			}
			if !slices.Equal(tracks, want) {
				t.Fatalf("visual samples %v, want %v", tracks, want)
			}
			current := observationStateByID(t, h.engine, result.Observation.ID)
			card := presentationCard(t, current.Compact.Root)
			if tc.after != "" {
				if card.Resource == nil || *card.Resource != "album" {
					t.Fatal("numeric-only caption lost the short name")
				}
			} else if card.Role != protocol.RoleButton || !slices.Equal(card.Label, []string{"29", "City Walk"}) {
				t.Fatal("updated badge did not reach the button label")
			}
		})
	}
}
