package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func snapChanged() *protocol.APIError {
	return protocol.NewError(409, protocol.CodeTargetChanged, "截图目标已变化且未返回新 O；请先 observe 刷新并重新定位，勿沿用旧 ref 或用普通截图代替定位")
}

func snapHierarchy() *protocol.APIError {
	return protocol.NewError(503, protocol.CodeHierarchyFailed, "无法读取或核对截图节点树")
}

// Strip presentation state from ancestor comparisons too. A state change is
// neither proof of a new item nor independent evidence of the old one.
func snapAncestorKey(k structureKey) structureKey {
	return structureKey{Package: k.Package, Class: k.Class, Text: k.Text, Description: k.Description, Resource: k.Resource, Editable: k.Editable, Password: k.Password}
}
func snapStructuralAncestor(k ancestorStructureKey) ancestorStructureKey {
	return ancestorStructureKey{Package: k.Package, Class: k.Class, Resource: k.Resource, Editable: k.Editable, Password: k.Password}
}

func snapCandidate(a, b *device.RawNode, screen device.Rect, tier int) bool {
	if !a.Visible || !b.Visible || a.Package != b.Package || a.ClassName != b.ClassName || a.Editable != b.Editable ||
		a.HasPassword != b.HasPassword || a.Password != b.Password || a.ResourceSet && b.ResourceSet && a.ResourceID != b.ResourceID {
		return false
	}
	x, y := a.Bounds.Intersect(screen), b.Bounds.Intersect(screen)
	if tier == 1 && x != y || !coverageAtLeastPercent(x, y, 95) {
		return false
	}
	if a.Password || !knownUnprotected(a, b) {
		return true
	}
	return snapFieldCompatible(a.TextSet, a.Text, b.TextSet, b.Text) && snapFieldCompatible(a.DescSet, a.Description, b.DescSet, b.Description)
}

func snapForeground(old, live device.Foreground) *protocol.APIError {
	unknown := protocol.NewError(409, protocol.CodeForegroundUnknown, "无法确认截图目标的前台归属")
	if old.State != device.ForegroundPresent || old.Package == "" || live.State == device.ForegroundUnknown || live.State == "" || live.State == device.ForegroundPresent && live.Package == "" {
		return unknown
	}
	if foregroundMatches(old, live) != nil {
		return protocol.NewError(409, protocol.CodeForegroundChanged, "截图目标的前台或任务已变化且未返回新 O；请先 observe 辨认当前窗口与弹窗，勿跨任务沿用旧目标")
	}
	if old.TaskID != nil && live.TaskID == nil {
		return unknown
	}
	return nil
}

func snapWindowFacts(c *device.Capture) bool {
	if c.WindowListMalformed || c.WindowListOverflow || len(c.Windows) > gestureMaxWindowFacts {
		return false
	}
	seen := map[int]bool{}
	for _, w := range c.Windows {
		if w.ID < 0 || seen[w.ID] {
			return false
		}
		seen[w.ID] = true
	}
	return true
}

func snapWindow(old, live *device.Capture, a, b *device.RawNode) *protocol.APIError {
	if a.EvidenceInvalid || b.EvidenceInvalid || old.WindowListKnown && !live.WindowListKnown {
		return snapHierarchy()
	}
	if a.HasWindowID && (!b.HasWindowID || a.WindowID != b.WindowID) {
		return snapChanged()
	}
	if !scrollWindowAssociated(old, a) || !scrollWindowAssociated(live, b) {
		return snapHierarchy()
	}
	if old.WindowListKnown {
		var before, after device.WindowFact
		for _, w := range old.Windows {
			if w.ID == a.WindowID {
				before = w
			}
		}
		for _, w := range live.Windows {
			if w.ID == b.WindowID {
				after = w
			}
		}
		if before.Type != after.Type || before.Package != "" && before.Package != after.Package {
			return snapChanged()
		}
	}
	return nil
}

// verifySnapNode takes a single tree in the same work slot as the source
// frame. No act samples, retries, observation publication or ref advancement.
func (e *Engine) verifySnapNode(work *workState, op *operationState, obs *observationState, ref string, want *device.RawNode, crop protocol.Bounds) (time.Time, *protocol.APIError) {
	var zero time.Time
	old := obs.Projection.Capture
	if e.workRevoked(work) {
		return zero, readStopped()
	}
	started := time.Now()
	live, err := e.dev.Capture(work.Ctx, work.Display)
	if e.workRevoked(work) {
		return zero, readStopped()
	}
	if err != nil {
		return zero, snapHierarchy()
	}
	if live.CapturedAt.IsZero() {
		live.CapturedAt = started
	}
	if live.DisplayEvidence.Conflict || !sameImageDisplay(live.Display, work.Display) {
		e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
			if live.DisplayEvidence.Conflict || live.Display.ID != work.Display.ID || live.Display.Generation != work.Display.Generation {
				r.SnapFailureReason = snapReasonDisplayConflict
			} else {
				r.SnapFailureReason = snapReasonGeometryChanged
			}
		})
		return zero, staleImageDisplay()
	}
	if err := snapForeground(obs.Foreground, live.Foreground); err != nil {
		return zero, err
	}
	if want == nil {
		return zero, snapChanged()
	}
	if obs.Compact == nil || !snapWindowFacts(old) || !snapWindowFacts(&live) || work.Projector == nil {
		return zero, snapHierarchy()
	}
	if err := prepareCaptureTap(work.Ctx, &live); err != nil {
		return zero, snapHierarchy()
	}
	opts := defaultActMatchOptions().withoutTranslation()
	opts.snap = true
	match, state := e.probeActNodeWith(work.Ctx, func() bool { return e.workRevoked(work) }, old, &live, want, opts)
	switch state {
	case actProbeNone, actProbeAmbiguous:
		return zero, snapChanged()
	case actProbeUnique:
	default:
		return zero, snapHierarchy()
	}
	if err := snapWindow(old, &live, want, match.raw); err != nil {
		return zero, err
	}
	if work.Ctx.Err() != nil {
		return zero, readStopped()
	}
	projection, err := work.Projector.Preview(&live)
	if e.workRevoked(work) {
		return zero, readStopped()
	}
	if err != nil || projection == nil || projection.Tree == nil || projection.Tree.Root == nil || projection.Source == nil {
		return zero, snapHierarchy()
	}
	idx := indexOf(&live, match.raw)
	node := publicNodeByRawIndex(projection, idx)
	if node == nil || node.Context || node.Bounds == nil || node.Role == protocol.RoleRoot {
		return zero, snapChanged()
	}
	compact := observation.ProjectCompactTreeWithDecorations(projection.Tree, projection.DecorationSource)
	if compact == nil || compact.Validate() != nil {
		return zero, snapHierarchy()
	}
	if work.Ctx.Err() != nil {
		return zero, readStopped()
	}
	newCrop, newFold := observation.PreviewCrop(projection.Tree, compact, node)
	if !coverageAtLeastPercent(snapRect(crop), snapRect(newCrop), 95) {
		return zero, snapChanged()
	}
	folded := newFold || observation.Folded(obs.Projection.Tree, obs.Compact, ref)
	if err := verifySnapContent(work.Ctx, old, &live, obs.Projection.Source[ref], idx, folded); err != nil {
		return zero, err
	}
	if e.workRevoked(work) {
		return zero, readStopped()
	}
	return live.CapturedAt, nil
}
