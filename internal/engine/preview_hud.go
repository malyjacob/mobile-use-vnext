package engine

import (
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const (
	previewHudLongPressDurationMS = 700
	previewHudPinchDurationMS     = 450
)

// hudSessionLiveLocked checks whether the engine currently holds an active,
// unexpired virtual-display session with a valid display geometry and UUID
// generation. Caller holds e.mu. Always reads e.session directly (never a copy).
func (e *Engine) hudSessionLiveLocked(now time.Time) bool {
	if e.session == nil || e.session.State != SessionActive || e.session.Mode != "virtual" {
		return false
	}
	if !e.liveSessionBeforeDeadlineLocked(e.session, now) {
		return false
	}
	d := e.session.Display
	return ValidateUUID(d.Generation) &&
		d.Width >= 1 && d.Width <= protocol.MaxPreviewHudScreenDim &&
		d.Height >= 1 && d.Height <= protocol.MaxPreviewHudScreenDim &&
		d.Rotation >= 0 && d.Rotation <= 3
}

// previewHudSnapshotLocked returns an independent snapshot of current preview
// HUD events matching the live virtual session geometry, or an empty slice.
// Caller holds e.mu.
func (e *Engine) previewHudSnapshotLocked(now time.Time) []protocol.PreviewHudEvent {
	if !e.hudSessionLiveLocked(now) || len(e.session.hudEvents) == 0 {
		return []protocol.PreviewHudEvent{}
	}
	d := e.session.Display
	out := make([]protocol.PreviewHudEvent, 0, len(e.session.hudEvents))
	for _, ev := range e.session.hudEvents {
		if ev.DisplayGeneration != d.Generation ||
			ev.ScreenWidth != d.Width || ev.ScreenHeight != d.Height ||
			ev.Rotation != d.Rotation {
			continue
		}
		out = append(out, protocol.ClonePreviewHudEvent(ev))
	}
	return out
}

func (e *Engine) appendHudLocked(item protocol.PreviewHudEvent) int64 {
	check := item
	check.ID = 1
	check.Seq = 1
	if !protocol.ValidPreviewHudEvent(check) {
		return 0
	}
	e.nextHudID++
	e.nextHudSeq++
	item.ID = e.nextHudID
	item.Seq = e.nextHudSeq
	if len(e.session.hudEvents) >= protocol.MaxPreviewHudEvents {
		copy(e.session.hudEvents, e.session.hudEvents[1:])
		e.session.hudEvents[len(e.session.hudEvents)-1] = item
	} else {
		e.session.hudEvents = append(e.session.hudEvents, item)
	}
	return item.ID
}

func (e *Engine) mutateHudLocked(id int64, fn func(device.Display, *protocol.PreviewHudEvent)) {
	if id <= 0 || e.session == nil {
		return
	}
	d := e.session.Display
	for i := range e.session.hudEvents {
		if e.session.hudEvents[i].ID != id {
			continue
		}
		candidate := protocol.ClonePreviewHudEvent(e.session.hudEvents[i])
		fn(d, &candidate)
		candidate.Seq = e.nextHudSeq + 1
		if !protocol.ValidPreviewHudEvent(candidate) {
			return
		}
		e.nextHudSeq = candidate.Seq
		e.session.hudEvents[i] = candidate
		return
	}
}

func (e *Engine) emitWorkHud(work *workState, build func(device.Display) (protocol.PreviewHudEvent, bool)) int64 {
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.workAuthorizedLocked(work, now) || !e.hudSessionLiveLocked(now) {
		return 0
	}
	item, ok := build(e.session.Display)
	if !ok {
		return 0
	}
	return e.appendHudLocked(item)
}

func (e *Engine) emitWorkHudIgnoringDeadline(work *workState, build func(device.Display) (protocol.PreviewHudEvent, bool)) int64 {
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.workAuthorizedIgnoringDeadlineLocked(work, now) || !e.hudSessionLiveLocked(now) {
		return 0
	}
	item, ok := build(e.session.Display)
	if !ok {
		return 0
	}
	return e.appendHudLocked(item)
}

func (e *Engine) updateWorkHud(work *workState, id int64, fn func(device.Display, *protocol.PreviewHudEvent)) {
	if id <= 0 {
		return
	}
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.workAuthorizedLocked(work, now) || !e.hudSessionLiveLocked(now) {
		return
	}
	e.mutateHudLocked(id, fn)
}

func (e *Engine) finishWorkHud(work *workState, id int64, stage string) {
	if id <= 0 {
		return
	}
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	authorized := e.workAuthorizedLocked(work, now)
	if stage != protocol.PreviewHudStageSucceeded {
		authorized = e.workAuthorizedIgnoringDeadlineLocked(work, now)
	}
	if !authorized || !e.hudSessionLiveLocked(now) {
		return
	}
	e.mutateHudLocked(id, func(_ device.Display, ev *protocol.PreviewHudEvent) {
		ev.Stage = stage
	})
}

func previewHudStageForOutcome(outcome string) string {
	switch outcome {
	case OutcomeExecuted:
		return protocol.PreviewHudStageSucceeded
	case OutcomeNotExecuted:
		return protocol.PreviewHudStageFailed
	case OutcomePartial:
		return protocol.PreviewHudStagePartial
	default:
		return protocol.PreviewHudStageUncertain
	}
}

func newPreviewHudBase(d device.Display, opID, kind, stage string) protocol.PreviewHudEvent {
	return protocol.PreviewHudEvent{
		OperationID:       opID,
		DisplayGeneration: d.Generation,
		ScreenWidth:       d.Width,
		ScreenHeight:      d.Height,
		Rotation:          d.Rotation,
		Kind:              kind,
		Stage:             stage,
	}
}

func hudPointIfInDisplay(x, y int, d device.Display) *protocol.Point {
	if x < 0 || x >= d.Width || y < 0 || y >= d.Height {
		return nil
	}
	return &protocol.Point{X: x, Y: y}
}

func clipPreviewHudRect(r device.Rect, d device.Display) *protocol.Bounds {
	return clipPreviewHudRectCoords(r.Left, r.Top, r.Right, r.Bottom, d)
}

func clipPreviewHudRectCoords(left, top, right, bottom int, d device.Display) *protocol.Bounds {
	if d.Width <= 0 || d.Height <= 0 {
		return nil
	}
	l := max(0, left)
	t := max(0, top)
	r := min(d.Width, right)
	b := min(d.Height, bottom)
	if l >= r || t >= b {
		return nil
	}
	return &protocol.Bounds{Left: l, Top: t, Right: r, Bottom: b}
}

func previewHudDurationPtr(ms int) *int {
	if ms < protocol.MinPreviewHudDurationMS || ms > protocol.MaxPreviewHudDurationMS {
		return nil
	}
	v := ms
	return &v
}

func buildKeyHudEvent(d device.Display, opID, key string, modifiers []string, stage string) (protocol.PreviewHudEvent, bool) {
	summary := controlKeySummary(key, modifiers)
	if !protocol.ValidPreviewHudKey(summary) {
		return protocol.PreviewHudEvent{}, false
	}
	ev := newPreviewHudBase(d, opID, protocol.PreviewHudKindKey, stage)
	ev.Key = summary
	return ev, true
}

func hasPreviewHudGeometry(ev protocol.PreviewHudEvent) bool {
	return ev.Point != nil || ev.TargetRect != nil || (ev.From != nil && ev.To != nil)
}

func buildAimHudEvent(d device.Display, opID string, op *protocol.Operation,
	point *pointCheck, scroll *scrollPlan, tap *tapPlan, gesture *gesturePlan) (protocol.PreviewHudEvent, bool) {
	if op == nil || op.Type == protocol.PreviewHudKindKey || !protocol.ValidPreviewHudKind(op.Type) {
		return protocol.PreviewHudEvent{}, false
	}
	ev := newPreviewHudBase(d, opID, op.Type, protocol.PreviewHudStageAim)
	switch op.Type {
	case protocol.PreviewHudKindTap, protocol.PreviewHudKindLongPress, protocol.PreviewHudKindText:
		if tap != nil {
			if tap.targetRaw != nil {
				ev.TargetRect = clipPreviewHudRect(tap.targetRaw.Bounds, d)
			}
			ev.Point = hudPointIfInDisplay(tap.x, tap.y, d)
		} else if op.Target != nil && !op.Target.UseRef {
			ev.Point = hudPointIfInDisplay(op.Target.X, op.Target.Y, d)
		} else if point != nil {
			ev.Point = hudPointIfInDisplay(point.x, point.y, d)
		}
	case protocol.PreviewHudKindDoubleTap:
		if gesture != nil {
			ev.Point = hudPointIfInDisplay(gesture.x, gesture.y, d)
		} else if op.Target != nil && !op.Target.UseRef {
			ev.Point = hudPointIfInDisplay(op.Target.X, op.Target.Y, d)
		}
	case protocol.PreviewHudKindPinch:
		if gesture != nil {
			ev.Point = hudPointIfInDisplay(gesture.x, gesture.y, d)
			applyPinchTrajectories(d, &ev, gesture)
		} else if op.Target != nil && !op.Target.UseRef {
			ev.Point = hudPointIfInDisplay(op.Target.X, op.Target.Y, d)
		}
	case protocol.PreviewHudKindSwipe:
		if op.From != nil && op.To != nil {
			from := hudPointIfInDisplay(op.From.X, op.From.Y, d)
			to := hudPointIfInDisplay(op.To.X, op.To.Y, d)
			if from != nil && to != nil {
				ev.From, ev.To = from, to
			}
		}
	case protocol.PreviewHudKindScroll:
		if scroll != nil {
			if scroll.container != nil {
				ev.TargetRect = clipPreviewHudRect(scroll.container.Bounds, d)
			}
			from := hudPointIfInDisplay(scroll.start.X, scroll.start.Y, d)
			to := hudPointIfInDisplay(scroll.end.X, scroll.end.Y, d)
			if from != nil && to != nil {
				ev.From, ev.To = from, to
			}
		}
	}
	return ev, hasPreviewHudGeometry(ev)
}

func applyPinchTrajectories(d device.Display, ev *protocol.PreviewHudEvent, plan *gesturePlan) {
	if plan == nil {
		return
	}
	s1 := hudPointIfInDisplay(plan.start1.X, plan.start1.Y, d)
	e1 := hudPointIfInDisplay(plan.end1.X, plan.end1.Y, d)
	if s1 != nil && e1 != nil {
		ev.From, ev.To = s1, e1
		s2 := hudPointIfInDisplay(plan.start2.X, plan.start2.Y, d)
		e2 := hudPointIfInDisplay(plan.end2.X, plan.end2.Y, d)
		if s2 != nil && e2 != nil {
			ev.From2, ev.To2 = s2, e2
		} else {
			ev.From2, ev.To2 = nil, nil
		}
	}
}

func applyFreshGestureHud(d device.Display, ev *protocol.PreviewHudEvent, frame *gestureFrame) {
	ev.Stage = protocol.PreviewHudStageActive
	if frame == nil || frame.plan == nil {
		return
	}
	ev.Point = hudPointIfInDisplay(frame.plan.x, frame.plan.y, d)
	if ev.Kind == protocol.PreviewHudKindPinch {
		applyPinchTrajectories(d, ev, frame.plan)
		ev.DurationMS = previewHudDurationPtr(previewHudPinchDurationMS)
	}
}

func applyFreshScrollHud(d device.Display, ev *protocol.PreviewHudEvent, frame *scrollFrame) {
	ev.Stage = protocol.PreviewHudStageActive
	if frame == nil {
		return
	}
	if frame.container != nil {
		if rect := clipPreviewHudRect(frame.container.Bounds, d); rect != nil {
			ev.TargetRect = rect
		}
	}
	from := hudPointIfInDisplay(frame.start.X, frame.start.Y, d)
	to := hudPointIfInDisplay(frame.end.X, frame.end.Y, d)
	if from != nil && to != nil {
		ev.From, ev.To = from, to
	}
	ev.DurationMS = previewHudDurationPtr(scrollDurationForAmount(frame.amount))
}

func applyFreshActHud(d device.Display, ev *protocol.PreviewHudEvent, op *protocol.Operation, frame *tapFrame) {
	ev.Stage = protocol.PreviewHudStageActive
	if op == nil {
		return
	}
	switch op.Type {
	case protocol.PreviewHudKindTap, protocol.PreviewHudKindLongPress:
		if op.Type == protocol.PreviewHudKindLongPress {
			ev.DurationMS = previewHudDurationPtr(previewHudLongPressDurationMS)
		}
		if frame != nil {
			if frame.raw != nil {
				if rect := clipPreviewHudRect(frame.raw.Bounds, d); rect != nil {
					ev.TargetRect = rect
				}
			}
			if pt := hudPointIfInDisplay(frame.x, frame.y, d); pt != nil {
				ev.Point = pt
			}
		} else if op.Target != nil && !op.Target.UseRef {
			if pt := hudPointIfInDisplay(op.Target.X, op.Target.Y, d); pt != nil {
				ev.Point = pt
			}
		}
	case protocol.PreviewHudKindSwipe:
		duration := op.DurationMS
		if duration == 0 {
			duration = protocol.DefaultSwipeDurationMS
		}
		ev.DurationMS = previewHudDurationPtr(duration)
		if op.From != nil && op.To != nil {
			from := hudPointIfInDisplay(op.From.X, op.From.Y, d)
			to := hudPointIfInDisplay(op.To.X, op.To.Y, d)
			if from != nil && to != nil {
				ev.From, ev.To = from, to
			}
		}
	}
}

func applyTextFocusHud(d device.Display, ev *protocol.PreviewHudEvent, frame *tapFrame, tapX, tapY int) {
	ev.Stage = protocol.PreviewHudStageActive
	if frame != nil && frame.raw != nil {
		if rect := clipPreviewHudRect(frame.raw.Bounds, d); rect != nil {
			ev.TargetRect = rect
		}
	}
	if pt := hudPointIfInDisplay(tapX, tapY, d); pt != nil {
		ev.Point = pt
	}
}

func applyTextWriteHud(d device.Display, ev *protocol.PreviewHudEvent, boundRaw *device.RawNode) {
	ev.Stage = protocol.PreviewHudStageActive
	if boundRaw != nil {
		if rect := clipPreviewHudRect(boundRaw.Bounds, d); rect != nil {
			ev.TargetRect = rect
			ev.Point = nil
		}
	}
}

func buildSubmitTapAimHudEvent(d device.Display, opID string, plan *tapPlan) (protocol.PreviewHudEvent, bool) {
	if plan == nil {
		return protocol.PreviewHudEvent{}, false
	}
	ev := newPreviewHudBase(d, opID, protocol.PreviewHudKindTap, protocol.PreviewHudStageAim)
	if plan.targetRaw != nil {
		ev.TargetRect = clipPreviewHudRect(plan.targetRaw.Bounds, d)
	}
	ev.Point = hudPointIfInDisplay(plan.x, plan.y, d)
	return ev, hasPreviewHudGeometry(ev)
}

func applyFreshSubmitTapHud(d device.Display, ev *protocol.PreviewHudEvent, frame *tapFrame) {
	ev.Stage = protocol.PreviewHudStageActive
	if frame == nil {
		return
	}
	if frame.raw != nil {
		if rect := clipPreviewHudRect(frame.raw.Bounds, d); rect != nil {
			ev.TargetRect = rect
		}
	}
	if pt := hudPointIfInDisplay(frame.x, frame.y, d); pt != nil {
		ev.Point = pt
	}
}

func lookupPublicNodeBounds(local *observationState, ref string) *protocol.Bounds {
	if ref == "" || local == nil || local.Projection == nil ||
		local.Projection.Tree == nil || local.Projection.Tree.Root == nil {
		return nil
	}
	node, ok := findPublicNodeBounded(local.Projection.Tree.Root, ref)
	if !ok || node == nil || node.Bounds == nil {
		return nil
	}
	b := *node.Bounds
	return &b
}

// emitStaticFailedHud projects a static act rejection onto the preview HUD when
// no work position is held and the rejection carries legal in-screen geometry.
// Pure tree lookup runs before acquiring e.mu so the state lock stays short.
func (e *Engine) emitStaticFailedHud(obs *observationState, local *observationState, opID string,
	op *protocol.Operation, point *pointCheck, scroll *scrollPlan, tap *tapPlan,
	gesture *gesturePlan, submitFailed bool, staticErr *protocol.APIError) {
	if staticErr == nil || staticErr.Code == protocol.CodeStopped ||
		obs == nil || local == nil || op == nil || op.Type == protocol.PreviewHudKindKey ||
		!protocol.ValidPreviewHudKind(op.Type) {
		return
	}
	// Resolve any public node bounds outside e.mu using the immutable copy.
	var fallbackBounds *protocol.Bounds
	if submitFailed {
		fallbackBounds = lookupPublicNodeBounds(local, op.EffectiveSubmitRef())
	} else {
		switch op.Type {
		case protocol.PreviewHudKindTap, protocol.PreviewHudKindLongPress, protocol.PreviewHudKindText:
			if tap == nil && op.Target != nil && op.Target.UseRef {
				fallbackBounds = lookupPublicNodeBounds(local, op.Target.Ref)
			}
		case protocol.PreviewHudKindScroll:
			if scroll == nil && op.Container != nil && op.Container.UseRef {
				fallbackBounds = lookupPublicNodeBounds(local, op.Container.Ref)
			}
		}
	}

	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.work != nil || !e.hudSessionLiveLocked(now) {
		return
	}
	if e.current != obs || obs.Status != ObservationReady ||
		obs.SessionEpoch != e.session.Epoch ||
		obs.DisplayID != e.session.Display.ID ||
		obs.DisplayGeneration != e.session.Display.Generation ||
		!sameScreenGeometry(obs.Screen, e.session.Display) {
		return
	}
	d := e.session.Display
	ev := newPreviewHudBase(d, opID, op.Type, protocol.PreviewHudStageFailed)
	if submitFailed {
		// planTextSubmitRef rejection must attribute target_rect to submit_ref,
		// never to the input box's tapPlan or coordinate target.
		if fallbackBounds != nil {
			ev.TargetRect = clipPreviewHudRectCoords(
				fallbackBounds.Left, fallbackBounds.Top, fallbackBounds.Right, fallbackBounds.Bottom, d)
		}
	} else {
		switch op.Type {
		case protocol.PreviewHudKindTap, protocol.PreviewHudKindLongPress, protocol.PreviewHudKindText:
			if tap != nil {
				if tap.targetRaw != nil {
					ev.TargetRect = clipPreviewHudRect(tap.targetRaw.Bounds, d)
				}
				if tap.strategy != "" && tap.strategy != tapModeRejected {
					ev.Point = hudPointIfInDisplay(tap.x, tap.y, d)
				}
			} else if op.Target != nil && op.Target.UseRef {
				if fallbackBounds != nil {
					ev.TargetRect = clipPreviewHudRectCoords(
						fallbackBounds.Left, fallbackBounds.Top, fallbackBounds.Right, fallbackBounds.Bottom, d)
				}
			} else if op.Target != nil {
				ev.Point = hudPointIfInDisplay(op.Target.X, op.Target.Y, d)
			} else if point != nil {
				ev.Point = hudPointIfInDisplay(point.x, point.y, d)
			}
		case protocol.PreviewHudKindDoubleTap:
			if gesture != nil {
				ev.Point = hudPointIfInDisplay(gesture.x, gesture.y, d)
			} else if op.Target != nil && !op.Target.UseRef {
				ev.Point = hudPointIfInDisplay(op.Target.X, op.Target.Y, d)
			}
		case protocol.PreviewHudKindPinch:
			if gesture != nil {
				ev.Point = hudPointIfInDisplay(gesture.x, gesture.y, d)
				applyPinchTrajectories(d, &ev, gesture)
			} else if op.Target != nil && !op.Target.UseRef {
				ev.Point = hudPointIfInDisplay(op.Target.X, op.Target.Y, d)
			}
		case protocol.PreviewHudKindSwipe:
			if op.From != nil && op.To != nil {
				from := hudPointIfInDisplay(op.From.X, op.From.Y, d)
				to := hudPointIfInDisplay(op.To.X, op.To.Y, d)
				if from != nil && to != nil {
					ev.From, ev.To = from, to
				}
			}
		case protocol.PreviewHudKindScroll:
			if scroll != nil {
				if scroll.container != nil {
					ev.TargetRect = clipPreviewHudRect(scroll.container.Bounds, d)
				}
				from := hudPointIfInDisplay(scroll.start.X, scroll.start.Y, d)
				to := hudPointIfInDisplay(scroll.end.X, scroll.end.Y, d)
				if from != nil && to != nil {
					ev.From, ev.To = from, to
				}
			} else if op.Container != nil && op.Container.UseRef {
				if fallbackBounds != nil {
					ev.TargetRect = clipPreviewHudRectCoords(
						fallbackBounds.Left, fallbackBounds.Top, fallbackBounds.Right, fallbackBounds.Bottom, d)
				}
			} else if op.Container != nil {
				ev.Point = hudPointIfInDisplay(op.Container.X, op.Container.Y, d)
			}
		}
	}
	if !hasPreviewHudGeometry(ev) {
		return
	}
	e.appendHudLocked(ev)
}
