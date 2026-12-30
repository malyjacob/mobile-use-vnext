package engine

import (
	"context"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const testPlaceholderRes = "com.xingin.xhs:id/0_resource_name_obfuscated"

func TestPlaceholderResourceTextAnchorsAndPhysicalTarget(t *testing.T) {
	display := targetProofDisplay()

	t.Run("stableTextAnchor skips placeholder and falls back to description", func(t *testing.T) {
		onlyPlaceholder := revalEditText(1, 0, 1, display.ID,
			device.Rect{Left: 40, Top: 100, Right: 800, Bottom: 180}, "", "", testPlaceholderRes, false)
		if kind, _, ok := stableTextAnchor(&onlyPlaceholder); ok {
			t.Fatalf("stableTextAnchor accepted placeholder resource: kind=%q", kind)
		}
		withDesc := onlyPlaceholder
		withDesc.DescSet, withDesc.Description = true, "搜索框"
		kind, anchor, ok := stableTextAnchor(&withDesc)
		if !ok || kind != "description" || anchor.value != "搜索框" {
			t.Fatalf("stableTextAnchor = (%q, %+v, %t), want description fallback", kind, anchor, ok)
		}
	})

	t.Run("bindFocusedTextAtPoint never strong-matches distant editor by placeholder", func(t *testing.T) {
		want := revalEditText(1, 0, 1, display.ID,
			device.Rect{Left: 40, Top: 100, Right: 800, Bottom: 180}, "", "", testPlaceholderRes, false)
		distant := revalEditText(1, 0, 1, display.ID,
			device.Rect{Left: 40, Top: 900, Right: 800, Bottom: 980}, "", "", testPlaceholderRes, false)
		distant.HasFocused, distant.Focused = true, true
		cap := revalCapture(display, revalRoot(display.ID, 1), distant)
		if got, ok := bindFocusedTextAtPoint(&cap, &want, 200, 140); ok || got != nil {
			t.Fatalf("bindFocusedTextAtPoint matched distant editor via placeholder: %+v", got)
		}
	})

	t.Run("nearestParentResourceAnchor skips obfuscated parent and finds real ancestor", func(t *testing.T) {
		grand := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 0, Top: 0, Right: 1000, Bottom: 400}, "", "", "com.xingin.xhs:id/search_container")
		grand.ClassName = "android.widget.LinearLayout"
		grand.Clickable = false
		grand.Children = []int{2}
		parent := revalButton(2, 1, 2, display.ID,
			device.Rect{Left: 10, Top: 10, Right: 990, Bottom: 390}, "", "", testPlaceholderRes)
		parent.ClassName = "android.widget.FrameLayout"
		parent.Clickable = false
		parent.Children = []int{3}
		input := revalEditText(3, 2, 3, display.ID,
			device.Rect{Left: 40, Top: 100, Right: 800, Bottom: 180}, "", "", testPlaceholderRes, false)
		cap := revalCapture(display, revalRoot(display.ID, 1), grand, parent, input)
		got := nearestParentResourceAnchor(&cap, 3)
		if got == nil || got.Index != 1 {
			t.Fatalf("nearestParentResourceAnchor = %+v, want grand index 1", got)
		}
		cap.Nodes[1].ResourceID = "com.xingin.xhs:id/obfuscated_wrapper"
		if got := nearestParentResourceAnchor(&cap, 3); got != nil {
			t.Fatalf("nearestParentResourceAnchor accepted obfuscated ancestor: %+v", got)
		}
	})

	t.Run("textTargetOf preserves raw ResourceID for physical RPC", func(t *testing.T) {
		raw := revalEditText(1, 0, 1, display.ID,
			device.Rect{Left: 40, Top: 100, Right: 800, Bottom: 180}, "", "", testPlaceholderRes, false)
		target := textTargetOf(&raw, display)
		if target.ResourceID != testPlaceholderRes {
			t.Fatalf("textTargetOf stripped raw ResourceID: got %q want %q", target.ResourceID, testPlaceholderRes)
		}
	})
}

func TestPlaceholderResourceRevalidationAndSnapStrict(t *testing.T) {
	display := targetProofDisplay()

	t.Run("tier4UniqueResource and sameNonEmptyResourceCoverage reject placeholders", func(t *testing.T) {
		a := revalButton(1, 0, 1, display.ID, device.Rect{Left: 40, Top: 100, Right: 240, Bottom: 220}, "", "", testPlaceholderRes)
		b := revalButton(1, 0, 1, display.ID, device.Rect{Left: 40, Top: 100, Right: 240, Bottom: 220}, "", "", testPlaceholderRes)
		oldCap := revalCapture(display, revalRoot(display.ID, 1), a)
		freshCap := revalCapture(display, revalRoot(display.ID, 1), b)
		budget := &matchBudget{ctx: context.Background(), lineageLimit: maxActLineageSteps, lineageDepth: maxActLineageDepth, evidenceLimit: maxTier4EvidenceSteps}
		oldCounts, ok := countResourceAnchors(&oldCap, budget)
		if !ok {
			t.Fatal("old count failed")
		}
		freshCounts, ok := countResourceAnchors(&freshCap, budget)
		if !ok {
			t.Fatal("fresh count failed")
		}
		if tier4UniqueResource(&oldCap.Nodes[1], &freshCap.Nodes[1], &resourceCounts{original: oldCounts, fresh: freshCounts}) {
			t.Fatal("tier4UniqueResource accepted placeholder resource")
		}
		if sameNonEmptyResourceCoverage(&oldCap.Nodes[1], &freshCap.Nodes[1], 80) {
			t.Fatal("sameNonEmptyResourceCoverage accepted placeholder resource")
		}
	})

	t.Run("independentTargetContent rejects lone placeholder resource", func(t *testing.T) {
		a := revalButton(1, 0, 1, display.ID, device.Rect{Left: 40, Top: 100, Right: 240, Bottom: 220}, "", "", testPlaceholderRes)
		b := revalButton(1, 0, 1, display.ID, device.Rect{Left: 40, Top: 100, Right: 240, Bottom: 220}, "", "", testPlaceholderRes)
		oldCap := revalCapture(display, revalRoot(display.ID, 1), a)
		freshCap := revalCapture(display, revalRoot(display.ID, 1), b)
		matcher := &tierMatcher{original: &oldCap, fresh: &freshCap}
		if ok, _ := matcher.independentTargetContent(1, 1, 1, 1); ok {
			t.Fatal("independentTargetContent accepted lone placeholder resource")
		}
	})

	t.Run("verifySnapContent rejects unlabeled node whose only anchor is placeholder", func(t *testing.T) {
		a := revalButton(1, 0, 1, display.ID, device.Rect{Left: 40, Top: 100, Right: 240, Bottom: 220}, "", "", testPlaceholderRes)
		b := revalButton(1, 0, 1, display.ID, device.Rect{Left: 40, Top: 100, Right: 240, Bottom: 220}, "", "", testPlaceholderRes)
		oldCap := revalCapture(display, revalRoot(display.ID, 1), a)
		liveCap := revalCapture(display, revalRoot(display.ID, 1), b)
		if err := verifySnapContent(context.Background(), &oldCap, &liveCap, 1, 1, false); err == nil {
			t.Fatal("verifySnapContent accepted unlabeled node via lone placeholder resource")
		}
	})

	t.Run("gestureNodeKey ignores placeholder for content significance", func(t *testing.T) {
		raw := device.RawNode{
			Package: "com.xingin.xhs", ClassName: "android.view.View",
			ResourceSet: true, ResourceID: testPlaceholderRes,
		}
		if gestureNodeKeyOf(&raw).gestureContent() {
			t.Fatal("gestureContent treated placeholder resource as significant content")
		}
	})
}

func TestPlaceholderResourceRebindAndDiagnostics(t *testing.T) {
	display := targetProofDisplay()

	t.Run("container_rebind 2a rejects lone placeholder resource icon", func(t *testing.T) {
		oldBtn := revalButton(1, 0, 1, display.ID, device.Rect{Left: 60, Top: 500, Right: 200, Bottom: 640}, "", "", testPlaceholderRes)
		freshBtn := revalButton(1, 0, 1, display.ID, device.Rect{Left: 70, Top: 700, Right: 210, Bottom: 840}, "", "", testPlaceholderRes)
		original := revalCapture(display, revalRoot(display.ID, 1), oldBtn)
		fresh := revalCapture(display, revalRoot(display.ID, 1), freshBtn)
		decision, apiErr := planActRebind(actRebindTestRequest(t, "tap", &original, 1, &fresh))
		if apiErr != nil || decision.Frame != nil || decision.Attempted {
			t.Fatalf("lone placeholder resource must not attempt or bind via 2a: decision=%+v err=%v", decision, apiErr)
		}
	})

	t.Run("container_rebind 2b rejects placeholder combo disambiguation", func(t *testing.T) {
		makeFrame := func(top int) device.Capture {
			target := revalButton(1, 0, 1, display.ID,
				device.Rect{Left: 50, Top: top, Right: 450, Bottom: top + 120}, "详情", "", testPlaceholderRes)
			sameText := revalButton(2, 0, 1, display.ID,
				device.Rect{Left: 50, Top: 900, Right: 450, Bottom: 1020}, "详情", "", "pkg:id/other")
			return revalCapture(display, revalRoot(display.ID, 1, 2), target, sameText)
		}
		original, fresh := makeFrame(300), makeFrame(520)
		decision, _ := planActRebind(actRebindTestRequest(t, "tap", &original, 1, &fresh))
		if decision.Frame != nil {
			t.Fatalf("placeholder resource must not disambiguate 2b: decision=%+v", decision)
		}
	})

	t.Run("T1 pure icon button rejects placeholder resource", func(t *testing.T) {
		titles := [3]string{"帖子甲", "帖子乙", "帖子丙"}
		topsOld := [3]int{100, 360, 620}
		topsNew := [3]int{180, 440, 700}
		for _, id := range []string{testPlaceholderRes, "obfuscated_icon"} {
			oldF := newTemplateCardFixture(topsOld, titles, "", id)
			freshF := newTemplateCardFixture(topsNew, titles, "", id)
			decision, apiErr := planActRebind(actRebindTestRequest(t, "tap", &oldF.capture, oldF.buttons[2], &freshF.capture))
			if apiErr != nil || decision.Frame != nil {
				t.Fatalf("T1 pure icon must reject placeholder %q: decision=%+v err=%v", id, decision, apiErr)
			}
		}
	})

	t.Run("text_rebind parent anchor skips obfuscated parent", func(t *testing.T) {
		makeFrame := func(top int) device.Capture {
			parent := revalButton(1, 0, 1, display.ID,
				device.Rect{Left: 40, Top: top, Right: 900, Bottom: top + 160}, "", "", testPlaceholderRes)
			parent.ClassName = "android.widget.FrameLayout"
			parent.Clickable = false
			parent.Children = []int{2}
			input := revalEditText(2, 1, 2, display.ID,
				device.Rect{Left: 60, Top: top + 20, Right: 880, Bottom: top + 120}, "", "", "", false)
			return revalCapture(display, revalRoot(display.ID, 1), parent, input)
		}
		original, fresh := makeFrame(500), makeFrame(200)
		decision, _ := planActRebind(actRebindTestRequest(t, "text", &original, 2, &fresh))
		if decision.Frame != nil {
			t.Fatalf("text_rebind must not anchor via obfuscated parent: decision=%+v", decision)
		}
	})

	t.Run("scroll_rebind Stage 1 ignores lone placeholder resource", func(t *testing.T) {
		makeOriginal := func() device.Capture {
			s1 := s3ScrollNode(1, 0, display, device.Rect{Left: 0, Top: 100, Right: 1080, Bottom: 900}, "android.widget.ScrollView", "", testPlaceholderRes)
			return revalCapture(display, revalRoot(display.ID, 1), s1)
		}
		makeFresh := func() device.Capture {
			// Two non-overlapping vertical scroll views shifted outside Stage 2 overlap;
			// only s2 carries the placeholder ID so Stage 1 would wrongly pick s2 if it trusted placeholders.
			s1 := s3ScrollNode(1, 0, display, device.Rect{Left: 0, Top: 1000, Right: 500, Bottom: 1800}, "android.widget.ScrollView", "", "")
			s2 := s3ScrollNode(2, 0, display, device.Rect{Left: 540, Top: 1000, Right: 1080, Bottom: 1800}, "android.widget.ScrollView", "", testPlaceholderRes)
			return revalCapture(display, revalRoot(display.ID, 1, 2), s1, s2)
		}
		req, _ := buildS3RebindRequest(t, makeOriginal(), makeFresh(), protocol.ScrollDirectionDown, protocol.ScrollAmountHalf, 1, nil)
		decision, apiErr := planScrollRebind(req)
		if apiErr != nil || decision.Frame != nil {
			t.Fatalf("scroll_rebind Stage 1 matched via placeholder resource: decision=%+v err=%v", decision, apiErr)
		}
	})

	t.Run("rejection candidate ranking does not score placeholder sameRes", func(t *testing.T) {
		origBtn := revalButton(1, 0, 1, display.ID, device.Rect{Left: 40, Top: 100, Right: 240, Bottom: 200}, "", "", testPlaceholderRes)
		candBtn := revalButton(1, 0, 1, display.ID, device.Rect{Left: 40, Top: 100, Right: 240, Bottom: 200}, "", "", testPlaceholderRes)
		origCap := revalCapture(display, revalRoot(display.ID, 1), origBtn)
		freshCap := revalCapture(display, revalRoot(display.ID, 1), candBtn)
		projector := &testProjector{builder: observation.NewBuilder()}
		origProj, err := projector.Build(&origCap)
		if err != nil {
			t.Fatal(err)
		}
		freshProj, err := projector.Build(&freshCap)
		if err != nil {
			t.Fatal(err)
		}
		origPub := publicNodeByRawIndex(origProj, 1)
		candPub := publicNodeByRawIndex(freshProj, 1)
		profile := buildActRejectionOriginalProfile(&observationState{Projection: origProj}, origPub.Ref, origBtn.Bounds)
		score := rectCandidateSemanticScore(candPub, &freshCap.Nodes[1], 1, &freshCap, profile, false, nil)
		if score != 0 {
			t.Fatalf("rejection semantic score = %d, want 0 for placeholder resource", score)
		}
	})
}
