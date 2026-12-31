package engine

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type snapCropEncoder struct {
	fakeImageEncoder
	hook func()
}

func (f *snapCropEncoder) EncodeCrop(source device.ImageSource, display device.Display, crop protocol.Bounds, side, q, limit int) (*protocol.ImageMeta, []byte, error) {
	if f.hook != nil {
		f.hook()
	}
	meta, data, err := f.Encode(source, display, side, q, limit)
	if meta != nil {
		meta.Width, meta.Height = imaging.SnapSize(crop.Width(), crop.Height())
	}
	return meta, data, err
}

func snapFixture(mutate func(*device.Capture)) captureStep {
	return func(f *fakeDevice, d device.Display) (device.Capture, error) {
		c, _ := f.captureLocked(d)
		c.Nodes = c.Nodes[:2]
		c.Nodes[0].Children = []int{1}
		card := &c.Nodes[1]
		card.ClassName = "android.view.View"
		card.ResourceSet, card.ResourceID = true, "app:id/card"
		card.Text = ""
		card.Bounds = device.Rect{Left: 100, Top: 100, Right: 500, Bottom: 300}
		card.RawBounds = card.Bounds
		card.Children = []int{2, 3, 4}
		for i, label := range []string{"iPhone 15 Pro", "256GB", "¥3999"} {
			r := device.Rect{Left: 90, Top: 115 + 50*i, Right: 250, Bottom: 150 + 50*i}
			c.Nodes = append(c.Nodes, device.RawNode{Index: i + 2, Parent: 1, Depth: 2, DisplayID: d.ID, Visible: true, RawBounds: r, Bounds: r, ClassName: "android.widget.TextView", Package: "com.example", TextSet: true, Text: label, HasEnabled: true, Enabled: true, HasChecked: true, HasSelected: true, HasFocused: true, HasClickable: true, HasCheckable: true, HasLongClick: true, HasScrollable: true, HasPassword: true})
		}
		if mutate != nil {
			mutate(&c)
		}
		return c, nil
	}
}

func snapTestSetup(t *testing.T) (*harness, *snapCropEncoder, *protocol.Result, string) {
	t.Helper()
	enc := &snapCropEncoder{}
	enc.data = []byte("fixture")
	h := snapHarness(t, false, enc)
	h.device.scriptCaptures(snapFixture(nil))
	start := h.startSession()
	h.device.mu.Lock()
	h.device.probeHasGeometry = true
	h.device.probeWidth, h.device.probeHeight = 1080, 2400
	h.device.mu.Unlock()
	setFakeImageSource(h, time.Now())
	obs := h.engine.observations[start.Observation.ID]
	node := publicNodeByRawIndex(obs.Projection, 1)
	if node == nil || !observation.Folded(obs.Projection.Tree, obs.Compact, node.Ref) {
		t.Fatal("fixture did not fold")
	}
	return h, enc, start, node.Ref
}

func snapCheckResult(t *testing.T, h *harness, r *protocol.SnapRequest, want *protocol.Bounds, code string) *protocol.Result {
	t.Helper()
	out, err := h.engine.Snap(t.Context(), "agent", "", r)
	if err != nil || out == nil || out.Outcome != "" || out.Observation != nil {
		t.Fatalf("shape %v %v", out, err)
	}
	if code != "" {
		if out.Error == nil || out.Error.Code != code || out.Image != nil {
			t.Fatalf("error %v image=%v want %s", out.Error, out.Image != nil, code)
		}
		h.engine.mu.Lock()
		origin := ""
		if h.engine.session != nil {
			origin = h.engine.session.Origin
		}
		h.engine.mu.Unlock()
		switch code {
		case protocol.CodeInvalidCoordinates:
			requireRecoveryAction(t, out, protocol.RecoveryActionRevise, msgSnapInvalidCoords)
		case protocol.CodeNodeNotFound:
			requireRecoveryAction(t, out, protocol.RecoveryActionRevise, msgSnapNodeNotFound)
		case protocol.CodeInvalidTarget:
			if r.Strict != nil && *r.Strict {
				requireRecoveryAction(t, out, protocol.RecoveryActionRevise, msgSnapInvalidTargetDecorated)
			} else {
				requireRecoveryAction(t, out, protocol.RecoveryActionRevise, msgSnapInvalidTargetBounds)
			}
		case protocol.CodeTargetChanged:
			requireRecoveryCall(t, out, protocol.RecoveryCallObserve(origin), msgSnapTargetChanged)
		case protocol.CodeForegroundChanged, protocol.CodeForegroundUnknown:
			requireRecoveryCall(t, out, protocol.RecoveryCallObserve(origin), msgSnapForegroundChanged)
		case protocol.CodeHierarchyFailed:
			requireRecoveryAction(t, out, protocol.RecoveryActionCheck, msgSnapStrictHierarchy)
		case protocol.CodeContentUnavailable:
			requireRecoveryCall(t, out, protocol.RecoveryCallObserve(origin), msgSnapContentUnavailable)
		case protocol.CodeDisplayUnavailable:
			requireRecoveryCall(t, out, protocol.RecoveryCallStatusSelf(), "")
		case protocol.CodeImageStale, protocol.CodeImageCapture, protocol.CodeImageEncode:
			requireNoRecovery(t, out)
		case protocol.CodeStaleScreen:
			// Display conflict -> S; geometry changed -> O(s) + msgSnapGeometryChanged.
			if out.Recovery == nil || out.Recovery.Action != protocol.RecoveryActionCheck || out.Recovery.Call == nil ||
				(out.Recovery.Call.Tool != "status" && out.Recovery.Call.Tool != "observe") {
				t.Fatalf("stale_screen recovery = %+v, want S or O(s)", out.Recovery)
			}
		}
	} else {
		requireNoRecovery(t, out)
		if out.Error != nil || out.Image == nil || out.Image.Base64 == "" || out.Image.Crop == nil || *out.Image.Crop != *want {
			t.Fatalf("snap err=%v image=%v want=%v", out.Error, out.Image, want)
		}
	}
	return out
}

func TestSnapLocalModesAndReplay(t *testing.T) {
	h, enc, start, ref := snapTestSetup(t)
	o := start.Observation.ID
	before := h.device.captureCount()
	expected := protocol.Bounds{Left: 90, Top: 100, Right: 500, Bottom: 300}
	r := &protocol.SnapRequest{Reference: o, Node: &ref}
	out := snapCheckResult(t, h, r, &expected, "")
	replay, err := h.engine.Snap(t.Context(), "agent", out.OperationID, r)
	if err != nil || replay.Image != nil || enc.callCount() != 1 {
		t.Fatal("replayed image")
	}
	if _, err := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: o, Ref: ref}); err != nil {
		t.Fatal(err)
	}
	snapCheckResult(t, h, r, &expected, "")
	original := h.engine.observations[o]
	hidden := publicNodeByRawIndex(original.Projection, 2)
	snapCheckResult(t, h, &protocol.SnapRequest{Reference: o, Node: &hidden.Ref}, hidden.Bounds, "")
	for _, b := range []protocol.Bounds{{Right: 1080, Bottom: 2400}, {Left: 1079, Top: 2399, Right: 1080, Bottom: 2400}} {
		snapCheckResult(t, h, &protocol.SnapRequest{Reference: o, Region: &protocol.SnapRegion{Rect: &b}}, &b, "")
	}
	snapCheckResult(t, h, &protocol.SnapRequest{Reference: out.OperationID, Region: &protocol.SnapRegion{Preset: "middle"}}, &protocol.Bounds{Top: 720, Right: 1080, Bottom: 1680}, "")
	for _, bad := range []protocol.Bounds{{Right: 1081, Bottom: 1}, {Left: -1, Right: 1, Bottom: 1}, {Left: 1, Right: 1, Bottom: 1}, {Top: 2, Right: 1, Bottom: 1}} {
		snapCheckResult(t, h, &protocol.SnapRequest{Reference: o, Region: &protocol.SnapRegion{Rect: &bad}}, nil, protocol.CodeInvalidCoordinates)
	}
	snapCheckResult(t, h, &protocol.SnapRequest{Reference: o, Node: new("n999")}, nil, protocol.CodeNodeNotFound)
	if h.device.captureCount() != before || fakeImageCalls(h.device) != 6 || enc.callCount() != 6 || h.engine.current != original || original.Status != ObservationReady {
		t.Fatal("unexpected device or O mutation")
	}
	h.device.mu.Lock()
	h.device.probeRotation = 2
	h.device.mu.Unlock()
	staleNode := snapCheckResult(t, h, r, nil, protocol.CodeStaleScreen)
	requireControlledMessage(t, staleNode.Error.Message, "目标屏幕代次已变化"+slimSuffixStaleScreen,
		"iPhone", "n1")
	staleRegion := snapCheckResult(t, h, &protocol.SnapRequest{Reference: o, Region: &protocol.SnapRegion{Preset: "top"}}, nil, protocol.CodeStaleScreen)
	requireControlledMessage(t, staleRegion.Error.Message, "目标屏幕代次已变化"+slimSuffixStaleScreen,
		"iPhone", "n1")
	h.device.mu.Lock()
	h.device.probeWidth, h.device.probeHeight, h.device.probeRotation = 2400, 1080, 1
	h.device.mu.Unlock()
	snapCheckResult(t, h, &protocol.SnapRequest{Reference: start.OperationID, Region: &protocol.SnapRegion{Preset: "top"}}, &protocol.Bounds{Right: 2400, Bottom: 432}, "")
	h.device.mu.Lock()
	h.device.probeHasGeometry = false
	h.device.mu.Unlock()
	snapCheckResult(t, h, r, nil, protocol.CodeDisplayUnavailable)
	if enc.callCount() != 7 {
		t.Fatal("invalid selection read a frame")
	}
}

func TestSnapStrictSingleCapture(t *testing.T) {
	h, enc, start, ref := snapTestSetup(t)
	r := &protocol.SnapRequest{Reference: start.Observation.ID, Node: &ref, Strict: new(true)}
	expected := protocol.Bounds{Left: 90, Top: 100, Right: 500, Bottom: 300}
	shift := func(dx int) func(*device.Capture) {
		return func(c *device.Capture) {
			for i := 1; i < len(c.Nodes); i++ {
				n := &c.Nodes[i]
				n.Bounds.Left += dx
				n.Bounds.Right += dx
				n.RawBounds = n.Bounds
			}
		}
	}
	changed := protocol.CodeTargetChanged
	at := time.Now()
	for _, test := range []struct {
		name   string
		mutate func(*device.Capture)
		code   string
		stale  bool
	}{
		{"same", nil, "", false},
		{"limit", shift(20), "", false}, {"outside", shift(21), changed, false},
		{"only_base", func(c *device.Capture) {
			for i := 2; i <= 4; i++ {
				c.Nodes[i].Bounds.Left = 60
			}
		}, changed, false},
		{"only_crop", func(c *device.Capture) { c.Nodes[1].Bounds.Left += 21; c.Nodes[1].Bounds.Right += 21 }, changed, false},
		{"one_way", func(c *device.Capture) { c.Nodes[1].Bounds.Right += 22 }, changed, false},
		{"price", func(c *device.Capture) { c.Nodes[4].Text = "¥3899.50" }, "", false},
		{"state", func(c *device.Capture) {
			c.Nodes[1].Enabled = false
			c.Nodes[1].Selected = true
			c.Nodes[1].Checked = true
		}, "", false},
		{"model", func(c *device.Capture) { c.Nodes[2].Text = "iPhone 16 Pro" }, changed, false},
		{"spec", func(c *device.Capture) { c.Nodes[3].Text = "512GB" }, changed, false},
		{"same_resource_changed", func(c *device.Capture) { c.Nodes[2].Text = "另一件商品" }, changed, false},
		{"visibility", func(c *device.Capture) { c.Nodes[1].Visible = false }, changed, false},
		{"conflict", func(c *device.Capture) { c.DisplayEvidence.Conflict = true }, protocol.CodeStaleScreen, false},
		{"package", func(c *device.Capture) { c.Foreground.Package = "changed" }, protocol.CodeForegroundChanged, false},
		{"task", func(c *device.Capture) { c.Foreground.TaskID = new(23) }, protocol.CodeForegroundChanged, false},
		{"no_task", func(c *device.Capture) { c.Foreground.TaskID = nil }, protocol.CodeForegroundUnknown, false},
		{"malformed", func(c *device.Capture) { c.WindowListMalformed = true }, protocol.CodeHierarchyFailed, false},
		{"truncated", func(c *device.Capture) { c.Nodes[1].Truncated = true }, changed, false},
		{"ambiguity", func(c *device.Capture) {
			extra := c.Nodes[1]
			extra.Index = 5
			extra.Children = nil
			c.Nodes = append(c.Nodes, extra)
			c.Nodes[0].Children = append(c.Nodes[0].Children, 5)
		}, changed, false},
		{"3s", func(c *device.Capture) { c.CapturedAt = at.Add(-3 * time.Second) }, "", false},
		{"3s1ns", func(c *device.Capture) { c.CapturedAt = at.Add(-3*time.Second - time.Nanosecond) }, protocol.CodeImageStale, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			h.device.scriptCaptures(snapFixture(test.mutate))
			setFakeImageSource(h, at)
			n, imgs, encs := h.device.captureCount(), fakeImageCalls(h.device), enc.callCount()
			out := snapCheckResult(t, h, r, &expected, test.code)
			switch test.code {
			case changed:
				requireControlledMessage(t, out.Error.Message, slimMsgSnapTargetChanged,
					"iPhone", "¥3999", "com.example")
			case protocol.CodeForegroundChanged:
				requireControlledMessage(t, out.Error.Message, slimMsgSnapForegroundChanged,
					"com.example", "changed")
			case protocol.CodeForegroundUnknown:
				requireControlledMessage(t, out.Error.Message, "无法确认截图目标的前台归属",
					"com.example")
			case protocol.CodeStaleScreen:
				requireControlledMessage(t, out.Error.Message,
					"目标屏幕代次已变化"+slimSuffixStaleScreen, "iPhone", "com.example")
			}
			if test.code == "" || test.stale {
				imgs++
			}
			if test.code == "" {
				encs++
			}
			if h.device.captureCount() != n+1 || fakeImageCalls(h.device) != imgs || enc.callCount() != encs || h.engine.current.ID != r.Reference || h.engine.current.Status != ObservationReady {
				t.Fatal("counts or observation changed")
			}
		})
	}
	h.device.scriptCaptures(failingCapture())
	snapCheckResult(t, h, r, nil, protocol.CodeHierarchyFailed)
}

func TestSnapStrictNumericFields(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		ok   bool
	}{
		{"¥4.9", "¥5.99", true}, {"￥01", "￥0.50", true}, {"0秒前", "11秒前", true}, {"1分钟前", "2分钟前", true}, {"9小时前", "8小时前", true}, {"下载中 35%", "下载中 42%", true}, {"上传中1%", "上传中100%", true}, {"进度100%", "进度0%", true},
		{"¥4", "￥4", false}, {"¥4", "¥4.000", false}, {"50%", "35%", false}, {"¥4", "¥４", false}, {"1秒前", "1分钟前", false}, {"1天前", "2天前", false}, {"进度 1%", "进度1%", false}, {"进度1%", "进度101%", false}, {"¥1 ", "¥2 ", false}, {"12345", "67890", false}, {"订单123", "订单456", false}, {"100元充值", "50元充值", false}, {"v1.2", "v1.3", false}, {"iPhone 15 Pro", "iPhone 16 Pro", false},
	} {
		if snapFieldCompatible(true, tc.a, true, tc.b) != tc.ok {
			t.Error(tc)
		}
	}
	d := device.Display{ID: 12, Width: 1080, Height: 2400}
	for _, test := range []struct {
		name   string
		mutate func(*device.Capture, *device.Capture)
		ok     bool
	}{
		{"unique", func(a, b *device.Capture) {}, true},
		{"no_business", func(a, b *device.Capture) { a.Nodes[2].Text = "价格"; b.Nodes[2].Text = "价格" }, false},
		{"duplicate_item", func(a, b *device.Capture) {
			for _, c := range []*device.Capture{a, b} {
				x := c.Nodes[2]
				x.Parent = 0
				x.Index = 5
				c.Nodes = append(c.Nodes, x)
				c.Nodes[0].Children = append(c.Nodes[0].Children, 5)
			}
		}, false},
		{"swapped", func(a, b *device.Capture) {
			a.Nodes[3].Text = "¥4899"
			b.Nodes[3].Text = "¥3999"
			b.Nodes[4].Text = "¥4899"
		}, false},
		{"split", func(a, b *device.Capture) {
			a.Nodes[3].Text = "¥"
			b.Nodes[3].Text = "¥"
			a.Nodes[4].Text = "3999"
			b.Nodes[4].Text = "3899"
		}, false},
		{"new_field", func(a, b *device.Capture) { b.Nodes[4].DescSet = true }, false},
		{"over_limit", func(a, b *device.Capture) {
			for _, c := range []*device.Capture{a, b} {
				for k := 5; k <= 66; k++ {
					x := c.Nodes[3]
					x.Index = k
					x.Text = fmt.Sprint(k)
					c.Nodes = append(c.Nodes, x)
					c.Nodes[1].Children = append(c.Nodes[1].Children, k)
				}
			}
		}, false},
	} {
		a, _ := snapFixture(nil)(&fakeDevice{}, d)
		b, _ := snapFixture(nil)(&fakeDevice{}, d)
		b.Nodes[4].Text = "¥3900"
		test.mutate(&a, &b)
		err := verifySnapContent(t.Context(), &a, &b, 1, 1, true)
		if (err == nil) != test.ok || err != nil && err.Code != protocol.CodeTargetChanged {
			t.Errorf("%s %v", test.name, err)
		}
	}
}

func TestSnapLocalQueuedEvictionAndCancellation(t *testing.T) {
	h, enc, start, ref := snapTestSetup(t)
	e := h.engine
	r := &protocol.SnapRequest{Reference: start.Observation.ID, Node: &ref}
	work := &workState{OperationID: "Phold", Kind: WorkAct}
	e.mu.Lock()
	e.work = work
	e.mu.Unlock()
	done := make(chan *protocol.Result, 1)
	go func() { v, _ := e.Snap(t.Context(), "agent", "Pqueued", r); done <- v }()
	waitReadQueued(t, e, "Pqueued")
	e.mu.Lock()
	delete(e.observations, r.Reference)
	e.mu.Unlock()
	e.releaseWork(work)
	out := <-done
	if out == nil || out.Error == nil || out.Error.Code != protocol.CodeObservationGone || out.Image != nil || enc.callCount() != 0 {
		t.Fatal("stale reference on dequeue", out)
	}
	e.mu.Lock()
	e.observations[r.Reference] = e.current
	e.mu.Unlock()
	ctx, cancel := context.WithCancel(t.Context())
	enc.hook = cancel
	out, _ = e.Snap(ctx, "agent", "Pcancel", r)
	if out == nil || out.Image != nil || out.Error != nil {
		t.Fatal("cancelled image", out)
	}
	if phase, _, _, finished, _ := snapOperation(h, "Pcancel"); !finished || phase != "cancelled" {
		t.Fatal(phase)
	}
	enc.hook = func() { _, _ = e.End("agent", "", r.Reference) }
	snapCheckResult(t, h, r, nil, protocol.CodeStopped)
}

func TestSnapHistoricalSelectionAndBudget(t *testing.T) {
	h, _, start, ref := snapTestSetup(t)
	e := h.engine
	old := e.observations[start.Observation.ID]
	p := old.Projection
	cost, err := observation.SnapshotCost(p.Capture, p.Tree)
	if err != nil || cost != old.Cost || len(p.Crops) != 1 {
		t.Fatal("missing expanded snapshot accounting", cost, old.Cost, err)
	}
	e.cfg.MaxSnapshotCostBytes = cost - 1
	copyOf := *p
	if _, _, _, err := e.publicCandidate(*p.Capture, &copyOf); err == nil {
		t.Fatal("crop overflow accepted")
	}
	e.cfg.MaxSnapshotCostBytes = cost
	if _, _, n, err := e.publicCandidate(*p.Capture, &copyOf); err != nil || n != cost {
		t.Fatal(n, err)
	}
	e.cfg.MaxSnapshotCostBytes = 4 << 20
	h.device.scriptCaptures(snapFixture(func(c *device.Capture) {
		for i := 2; i <= 4; i++ {
			c.Nodes[i].Bounds.Left = 80
			c.Nodes[i].RawBounds = c.Nodes[i].Bounds
		}
	}))
	res, apiErr := e.Observe(t.Context(), "agent", "", &protocol.ObserveRequest{Reference: old.ID})
	if apiErr != nil || res.Observation == nil || res.Observation.ID == "" {
		t.Fatal(apiErr, res.Error)
	}
	fresh := e.observations[res.Observation.ID]
	if fresh == old || old.Status != ObservationRetired || !observation.EqualCompactContent(old.Compact, fresh.Compact) {
		t.Fatal("missing detail-only change")
	}
	oldBox := protocol.Bounds{Left: 90, Top: 100, Right: 500, Bottom: 300}
	newBox := oldBox
	newBox.Left = 80
	snapCheckResult(t, h, &protocol.SnapRequest{Reference: old.ID, Node: &ref}, &oldBox, "")
	newRef := publicNodeByRawIndex(fresh.Projection, 1).Ref
	snapCheckResult(t, h, &protocol.SnapRequest{Reference: fresh.ID, Node: &newRef}, &newBox, "")
	if e.current != fresh || old.Status != ObservationRetired {
		t.Fatal("retired observation changed")
	}
}

func TestSnapStrictFieldAndWindowEvidence(t *testing.T) {
	h, enc, start, ref := snapTestSetup(t)
	obs := h.engine.observations[start.Observation.ID]
	raw := obs.Projection.Capture
	field := publicNodeByRawIndex(obs.Projection, 4)
	req := &protocol.SnapRequest{Reference: obs.ID, Node: &field.Ref, Strict: new(true)}
	h.device.scriptCaptures(snapFixture(func(c *device.Capture) { c.Nodes[4].Text = "¥25" }))
	snapCheckResult(t, h, req, field.Bounds, "")
	h.device.scriptCaptures(snapFixture(func(c *device.Capture) { c.Nodes[2].Text = "iPhone 16 Pro"; c.Nodes[4].Text = "¥25" }))
	snapCheckResult(t, h, req, nil, protocol.CodeTargetChanged)
	req.Node = &ref
	h.device.scriptCaptures(snapFixture(nil))
	raw.WindowListKnown = true
	raw.Windows = []device.WindowFact{{ID: 1, Package: "com.example"}}
	raw.Nodes[1].HasWindowID, raw.Nodes[1].WindowID = true, 1
	snapCheckResult(t, h, req, nil, protocol.CodeHierarchyFailed)
	h.device.scriptCaptures(snapFixture(func(c *device.Capture) {
		c.WindowListKnown = true
		c.Windows = []device.WindowFact{{ID: 2, Package: "com.example"}}
		c.Nodes[1].HasWindowID, c.Nodes[1].WindowID = true, 2
	}))
	snapCheckResult(t, h, req, nil, protocol.CodeTargetChanged)
	if fakeImageCalls(h.device) != 1 || enc.callCount() != 1 {
		t.Fatal("failed validation acquired image")
	}
}

func TestSnapStrictMatcherBoundaries(t *testing.T) {
	d := device.Display{Width: 1080, Height: 2400}
	old, _ := snapFixture(nil)(&fakeDevice{}, d)
	live, _ := snapFixture(nil)(&fakeDevice{}, d)
	a, b := &old.Nodes[2], &live.Nodes[2]
	a.Bounds.Left = -12
	b.Bounds.Left = -22
	a.Enabled = false
	b.Enabled = true
	b.Clickable = true
	opts := defaultActMatchOptions().withoutTranslation()
	opts.snap = true
	if m, state := matchActTargetWithOptions(t.Context(), nil, &old, &live, a, opts); state != actProbeUnique || m.tier != 1 {
		t.Fatal("clipped geometry", state, m.tier)
	}
	if _, state := matchActTargetWithOptions(t.Context(), nil, &old, &live, a, opts.withLimits(actMatchLimits{candidateLimit: 1})); state != actProbeBudgetExhausted {
		t.Fatal(state)
	}
	dup := *a
	dup.Index = len(old.Nodes)
	old.Nodes[1].Children = append(old.Nodes[1].Children, dup.Index)
	old.Nodes = append(old.Nodes, dup)
	if _, state := matchActTargetWithOptions(t.Context(), nil, &old, &live, &old.Nodes[2], opts); state != actProbeAmbiguous {
		t.Fatal("reverse ambiguity", state)
	}
}

func TestSnapLocalFailurePaths(t *testing.T) {
	h, enc, start, ref := snapTestSetup(t)
	obs := h.engine.observations[start.Observation.ID]
	req := &protocol.SnapRequest{Reference: obs.ID, Node: &ref}
	projection := obs.Projection
	obs.Projection = nil
	missingTree := snapCheckResult(t, h, req, nil, protocol.CodeContentUnavailable)
	requireControlledMessage(t, missingTree.Error.Message,
		"原观察节点树不可用"+slimSuffixContentUnavailable, "iPhone", "com.example")
	obs.Projection = projection
	previousIndex := projection.Source[ref]
	projection.Source[ref] = len(projection.Capture.Nodes) + 5
	missingMapping := snapCheckResult(t, h, req, nil, protocol.CodeContentUnavailable)
	requireControlledMessage(t, missingMapping.Error.Message,
		"原观察节点映射不可用"+slimSuffixContentUnavailable, "iPhone", "com.example")
	projection.Source[ref] = previousIndex
	projection.ContextSource["n997"] = 2
	snapCheckResult(t, h, &protocol.SnapRequest{Reference: obs.ID, Node: new("n997")}, nil, protocol.CodeInvalidTarget)
	rootChanged := snapCheckResult(t, h, &protocol.SnapRequest{Reference: obs.ID, Node: &projection.Tree.Root.Ref, Strict: new(true)}, nil, protocol.CodeTargetChanged)
	requireControlledMessage(t, rootChanged.Error.Message, slimMsgSnapTargetChanged,
		"iPhone", "com.example")
	h.engine.imaging = &enc.fakeImageEncoder
	snapCheckResult(t, h, req, nil, protocol.CodeImageEncode)
	if enc.callCount() != 0 {
		t.Fatal("silently fell back to full screen")
	}
	h.engine.imaging = enc
	setProbeSteps(h, 7, 8)
	snapCheckResult(t, h, req, nil, protocol.CodeDisplayUnavailable)
	setProbeSteps(h, 7)
	missing := func() { h.device.mu.Lock(); h.device.probeHasGeometry = false; h.device.mu.Unlock() }
	setImageHook(h, missing)
	snapCheckResult(t, h, req, nil, protocol.CodeDisplayUnavailable)
	setImageHook(h, nil)
	h.device.mu.Lock()
	h.device.probeHasGeometry = true
	h.device.mu.Unlock()
	enc.hook = missing
	snapCheckResult(t, h, req, nil, protocol.CodeDisplayUnavailable)
}

func TestSnapLocalCommitAuthority(t *testing.T) {
	for _, cause := range []string{"transport", "revoked", "transport_cancel", "display", "deadline", "deadline_cancel", "expired", "terminal"} {
		t.Run(cause, func(t *testing.T) {
			h, enc, start, ref := snapTestSetup(t)
			e := h.engine
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			phase, code := "revoked", protocol.CodeStopped
			enc.hook = func() {
				e.mu.Lock()
				defer e.mu.Unlock()
				switch cause {
				case "transport", "transport_cancel":
					e.deviceGeneration++
					if cause == "transport_cancel" {
						cancel()
					}
				case "revoked":
					e.work.Revoked = true
				case "display":
					e.session.Display.Generation = "44444444-4444-4444-8444-444444444444"
					phase, code = "failed", protocol.CodeStaleScreen
				case "expired":
					e.session.ExpiresAt = time.Now().Add(-time.Second)
				case "deadline", "deadline_cancel":
					e.work.Deadline = time.Now().Add(-time.Millisecond)
					phase, code = "work_deadline", protocol.CodeImageCapture
					if cause == "deadline_cancel" {
						cancel()
						phase, code = "cancelled", ""
					}
				case "terminal":
					e.finishOperationLocked(e.operations[e.work.OperationID], "", "cancelled", nil)
					phase, code = "cancelled", ""
				}
			}
			req := &protocol.SnapRequest{Reference: start.Observation.ID, Node: &ref}
			out, err := e.Snap(ctx, "agent", "Pcommit", req)
			if err != nil || out == nil || out.Image != nil || (code == "") != (out.Error == nil) || code != "" && out.Error.Code != code {
				t.Fatalf("commit authority lost, image=%v, want %s", out != nil && out.Image != nil, code)
			}
			if got, _, _, finished, _ := snapOperation(h, "Pcommit"); !finished || got != phase || e.IsBusy() {
				t.Fatalf("phase %s, want %s", got, phase)
			}
			if r, _ := e.Snap(t.Context(), "agent", "Pcommit", req); r == nil || r.Image != nil || enc.callCount() != 1 {
				t.Fatal("late replay")
			}
		})
	}
}

func TestSnapStrictInterruptedStages(t *testing.T) {
	for _, stage := range []string{"capture", "preview", "frame"} {
		for _, stop := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stop=%t", stage, stop), func(t *testing.T) {
				h, enc, start, ref := snapTestSetup(t)
				e := h.engine
				req := &protocol.SnapRequest{Reference: start.Observation.ID, Node: &ref, Strict: new(true)}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				entered, resume := make(chan struct{}), make(chan struct{})
				wait := func() { close(entered); <-resume }
				switch stage {
				case "capture":
					h.device.scriptCaptures(snapFixture(func(c *device.Capture) { wait(); c.WindowListMalformed = true }))
				case "preview":
					p := e.projector
					e.projector = tapPreviewFuncProjector{Projector: p, preview: func(*device.Capture) (*Projection, error) {
						wait()
						return nil, fmt.Errorf("fixture projection stopped")
					}}
				case "frame":
					setImageHook(h, wait)
				}
				done := make(chan *protocol.Result, 1)
				before := h.device.captureCount()
				go func() { r, _ := e.Snap(ctx, "agent", "Pstrictstage", req); done <- r }()
				select {
				case <-entered:
				case <-time.After(4 * time.Second):
					close(resume)
					t.Fatal("stage not reached")
				}
				phase := "cancelled"
				if stop {
					_, _ = e.End("agent", "", req.Reference)
					phase = "revoked"
				}
				cancel()
				close(resume)
				r := <-done
				if r == nil || r.Image != nil || stop && (r.Error == nil || r.Error.Code != protocol.CodeStopped) || !stop && r.Error != nil {
					t.Fatal("wrong interruption result", r)
				}
				frames := 0
				if stage == "frame" {
					frames = 1
				}
				if actual, _, _, finished, _ := snapOperation(h, "Pstrictstage"); !finished || actual != phase || enc.callCount() != 0 || fakeImageCalls(h.device) != frames || h.device.captureCount() != before+1 || e.IsBusy() {
					t.Fatal("stage continued after interruption", actual, phase)
				}
				if !stop && (e.current.ID != req.Reference || e.current.Status != ObservationReady) {
					t.Fatal("read consumed observation")
				}
			})
		}
	}
}

func TestSnapReturningContainerGetsFreshDetail(t *testing.T) {
	h, _, start, oldRef := snapTestSetup(t)
	first := start.Observation
	h.device.scriptCaptures(baselinePageStep(baselineRows("other", 8)))
	different := baselineObserve(t, h, "Paway", first.ID)
	requireFullTree(t, different, 2)
	h.device.scriptCaptures(snapFixture(func(c *device.Capture) {
		for i := 2; i <= 4; i++ {
			c.Nodes[i].Bounds.Left = 80
			c.Nodes[i].RawBounds = c.Nodes[i].Bounds
		}
	}))
	returned := baselineObserve(t, h, "Pback", different.ID)
	requireFullTree(t, returned, 3)
	latest := h.engine.observations[returned.ID]
	newRef := publicNodeByRawIndex(latest.Projection, 1).Ref
	if newRef == oldRef {
		t.Fatal("missing non-leaf recovered by history")
	}
	for _, tc := range []struct {
		id, ref string
		left    int
	}{{first.ID, oldRef, 90}, {returned.ID, newRef, 80}} {
		crop := h.engine.observations[tc.id].Projection.Crops[tc.ref]
		if crop.Left != tc.left {
			t.Fatal("wrong snapshot geometry")
		}
		snapCheckResult(t, h, &protocol.SnapRequest{Reference: tc.id, Node: &tc.ref}, &crop, "")
	}
}

func TestSnapHistoricalBaselineUsesNewDetail(t *testing.T) {
	h, _, start, ref := snapTestSetup(t)
	e := h.engine
	first := start.Observation
	// Retain the card anchor across the intervening full. Only the
	// contents change, so the older compact tree can win with an empty delta.
	h.device.scriptCaptures(snapFixture(func(c *device.Capture) { c.Nodes[2].Text = "different product" }))
	different := baselineObserveRequest(t, h, "Pother", &protocol.ObserveRequest{Reference: first.ID, Full: true})
	requireFullTree(t, different, 2)
	h.device.scriptCaptures(snapFixture(func(c *device.Capture) {
		for i := 2; i <= 4; i++ {
			c.Nodes[i].Bounds.Left = 80
			c.Nodes[i].RawBounds = c.Nodes[i].Bounds
		}
	}))
	returned := baselineObserve(t, h, "Pback", different.ID)
	delta := requireBaselineDelta(t, returned, 3, first.ID)
	if !delta.IsEmpty() {
		t.Fatal("expected a compact-equivalent page")
	}
	orig, latest := e.observations[first.ID], e.observations[returned.ID]
	if orig == nil || latest == nil || latest.Projection.Crops[ref].Left != 80 || orig.Projection.Crops[ref].Left != 90 {
		t.Fatal("shared selection across snapshots")
	}
	for _, o := range []*observationState{orig, latest} {
		b := o.Projection.Crops[ref]
		snapCheckResult(t, h, &protocol.SnapRequest{Reference: o.ID, Node: &ref}, &b, "")
	}
	e.mu.Lock()
	total := latest.Cost
	for _, o := range e.observations {
		total += o.Cost
	}
	e.cfg.MaxRetainedSnapshotCostBytes = total
	pool := []*baselineState{{ObservationID: first.ID}, {ObservationID: different.ID}}
	victims, fits := e.planRetentionLocked(latest.Cost, pool)
	e.cfg.MaxRetainedSnapshotCostBytes--
	_, fitsSmaller := e.planRetentionLocked(latest.Cost, pool)
	v2, fitsEvicted := e.planRetentionLocked(latest.Cost, pool[:1])
	e.mu.Unlock()
	if !fits || len(victims) != 0 || fitsSmaller || !fitsEvicted || len(v2) != 1 || v2[0].ID != different.ID {
		t.Fatal("retained cost or protected baseline")
	}
}

func TestSnapPlainReadNeedsNoDescendants(t *testing.T) {
	h, _, start, ref := snapTestSetup(t)
	e := h.engine
	snapshot := *e.observations[start.Observation.ID]
	proj := *snapshot.Projection
	tree := *proj.Tree
	root := *tree.Root
	root.Children = nil
	tree.Root = &root
	proj.Tree = &tree
	snapshot.Projection = &proj
	snapshot.Compact = nil
	b, treeTime, err := e.resolveSnapCrop(&workState{Ctx: t.Context(), Display: snapshot.Screen}, nil, &snapSelection{
		request: &protocol.SnapRequest{Reference: snapshot.ID, Node: &ref}, original: &snapshot,
	})
	if err != nil || !treeTime.IsZero() || b == nil || *b != proj.Crops[ref] {
		t.Fatal("plain read traversed the tree", err)
	}
}
