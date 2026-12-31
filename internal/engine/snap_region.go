package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

type snapSelection struct {
	request  *protocol.SnapRequest
	original *observationState // immutable fields copied only after taking the slot
}

func validSnapGeometry(p device.DisplayState) bool {
	return p.HasGeometry && p.Width > 0 && p.Height > 0 && p.Rotation >= 0 && p.Rotation <= 3
}

func snapBounds(r device.Rect) protocol.Bounds {
	return protocol.Bounds{Left: r.Left, Top: r.Top, Right: r.Right, Bottom: r.Bottom}
}

func snapRect(b protocol.Bounds) device.Rect {
	return device.Rect{Left: b.Left, Top: b.Top, Right: b.Right, Bottom: b.Bottom}
}

func (e *Engine) resolveSnapCrop(work *workState, op *operationState, s *snapSelection) (*protocol.Bounds, time.Time, *protocol.APIError) {
	d, obs := work.Display, s.original
	var zero time.Time
	if work.Ctx.Err() != nil {
		return nil, zero, readStopped()
	}
	if obs != nil && (obs.DisplayID != d.ID || obs.DisplayGeneration != d.Generation || !sameScreenGeometry(obs.Screen, d)) {
		e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
			if obs.DisplayID != d.ID || obs.DisplayGeneration != d.Generation {
				r.SnapFailureReason = snapReasonDisplayConflict
			} else {
				r.SnapFailureReason = snapReasonGeometryChanged
			}
		})
		return nil, zero, staleImageDisplay()
	}
	if r := s.request.Region; r != nil {
		b := r.BoundsFor(d.Width, d.Height)
		if !b.InScreen(d.Width, d.Height) {
			return nil, zero, protocol.NewError(422, protocol.CodeInvalidCoordinates, "截图选区超出屏幕或面积为空")
		}
		return &b, zero, nil
	}
	if obs == nil || obs.Projection == nil || obs.Projection.Tree == nil || obs.Projection.Tree.Root == nil || obs.Projection.Capture == nil {
		return nil, zero, protocol.NewError(409, protocol.CodeContentUnavailable, "原观察节点树不可用；重新 observe 只能获取当前新屏，无法复原历史页面")
	}
	ref, projection := *s.request.Node, obs.Projection
	root := projection.Tree.Root
	var b protocol.Bounds
	var raw *device.RawNode
	if ref == root.Ref {
		if root.Bounds != nil {
			b = snapBounds(snapRect(*root.Bounds).Intersect(d.Bounds()))
		}
	} else if projection.DecorationSource[ref] != nil {
		if n, ok := findPublicNodeBounded(root, ref); ok && n != nil && n.Bounds != nil {
			b = snapBounds(snapRect(*n.Bounds).Intersect(d.Bounds()))
		}
	} else if idx, ok := projection.Source[ref]; ok {
		if idx < 0 || idx >= len(projection.Capture.Nodes) {
			return nil, zero, protocol.NewError(409, protocol.CodeContentUnavailable, "原观察节点映射不可用；重新 observe 只能获取当前新屏，无法复原历史页面")
		}
		raw = &projection.Capture.Nodes[idx]
		b = snapBounds(raw.Bounds.Intersect(d.Bounds()))
	} else if _, contextOnly := projection.ContextSource[ref]; !contextOnly {
		return nil, zero, protocol.NewError(409, protocol.CodeNodeNotFound, "原观察中没有该节点")
	}
	if !b.InScreen(d.Width, d.Height) {
		e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
			r.SnapFailureReason = snapReasonMissingBounds
		})
		return nil, zero, protocol.NewError(422, protocol.CodeInvalidTarget, "原节点没有有效屏内矩形")
	}
	if projection.DecorationSource[ref] != nil {
		if s.request.Strict != nil && *s.request.Strict {
			e.recordOpRecoveryFacts(op, func(r *opRecoveryRecord) {
				r.SnapFailureReason = snapReasonDecoratedStrict
			})
			return nil, zero, protocol.NewError(422, protocol.CodeInvalidTarget, "摘要节点没有可严格核对的单一来源")
		}
		return &b, zero, nil
	}
	if expanded, ok := projection.Crops[ref]; ok {
		b = expanded
	}
	if s.request.Strict == nil || !*s.request.Strict {
		return &b, zero, nil
	}
	at, err := e.verifySnapNode(work, op, obs, ref, raw, b)
	if err != nil {
		return nil, zero, err
	}
	return &b, at, nil
}
