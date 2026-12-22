package protocol

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
)

// Preview HUD policy constants shared with the paired control App.
const (
	MaxPreviewHudEvents         = 8
	MaxPreviewHudOperationIDLen = 64
	MaxPreviewHudScreenDim      = 16384
	MinPreviewHudDurationMS     = 50
	MaxPreviewHudDurationMS     = 2000
	MaxPreviewHudKeyLen         = 32
)

// Closed set of preview HUD action kinds.
const (
	PreviewHudKindTap       = "tap"
	PreviewHudKindLongPress = "long_press"
	PreviewHudKindDoubleTap = "double_tap"
	PreviewHudKindSwipe     = "swipe"
	PreviewHudKindScroll    = "scroll"
	PreviewHudKindPinch     = "pinch"
	PreviewHudKindText      = "text"
	PreviewHudKindKey       = "key"
)

// Closed set of preview HUD lifecycle stages.
const (
	PreviewHudStageAim       = "aim"
	PreviewHudStageActive    = "active"
	PreviewHudStageSucceeded = "succeeded"
	PreviewHudStageFailed    = "failed"
	PreviewHudStageUncertain = "uncertain"
	PreviewHudStagePartial   = "partial"
)

// PreviewHudEvent is one bounded, virtual-display-only preview canvas overlay
// event delivered on top-level AppSyncResponse.preview_hud. It carries no node
// text, input content, raw command text or plaintext character keys, and never
// enters ControlView, eventlog or the recovery ledger.
type PreviewHudEvent struct {
	ID                int64
	Seq               int64
	OperationID       string
	DisplayGeneration string
	ScreenWidth       int
	ScreenHeight      int
	Rotation          int
	Kind              string
	Stage             string
	DurationMS        *int
	Point             *Point
	From              *Point
	To                *Point
	From2             *Point
	To2               *Point
	TargetRect        *Bounds
	Key               string
}

// ValidPreviewHudKind reports whether kind belongs to the closed 8-value set.
func ValidPreviewHudKind(kind string) bool {
	switch kind {
	case PreviewHudKindTap, PreviewHudKindLongPress, PreviewHudKindDoubleTap,
		PreviewHudKindSwipe, PreviewHudKindScroll, PreviewHudKindPinch,
		PreviewHudKindText, PreviewHudKindKey:
		return true
	default:
		return false
	}
}

// ValidPreviewHudStage reports whether stage belongs to the closed 6-value set.
func ValidPreviewHudStage(stage string) bool {
	switch stage {
	case PreviewHudStageAim, PreviewHudStageActive, PreviewHudStageSucceeded,
		PreviewHudStageFailed, PreviewHudStageUncertain, PreviewHudStagePartial:
		return true
	default:
		return false
	}
}

func validPreviewHudUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				return false
			}
		}
	}
	return true
}

func keyModifierIndex(name string) int {
	for i, candidate := range KeyModifierOrder {
		if name == candidate {
			return i
		}
	}
	return -1
}

// ValidPreviewHudKey enforces the closed redacted key summary grammar produced
// by controlKeySummary against protocol.Keys and KeyModifierOrder:
//   - No modifiers: "CHAR", "DIGIT", or a non-alphanumeric Keys member.
//   - With modifiers: strictly ordered unique CTRL/ALT/SHIFT/META prefix joined
//     with "+" plus one Keys main key; HOME/APP_SWITCH cannot carry modifiers,
//     and lone SHIFT cannot pair with a letter or digit (folded to CHAR/DIGIT).
func ValidPreviewHudKey(key string) bool {
	if len(key) < 1 || len(key) > MaxPreviewHudKeyLen {
		return false
	}
	parts := strings.Split(key, "+")
	for _, part := range parts {
		if part == "" {
			return false
		}
	}
	if len(parts) == 1 {
		single := parts[0]
		if single == "CHAR" || single == "DIGIT" {
			return true
		}
		return Keys[single] && !IsAlphanumericKey(single)
	}
	mods := parts[:len(parts)-1]
	mainKey := parts[len(parts)-1]
	if len(mods) > len(KeyModifierOrder) {
		return false
	}
	lastOrder := -1
	for _, mod := range mods {
		order := keyModifierIndex(mod)
		if order <= lastOrder {
			return false
		}
		lastOrder = order
	}
	if !Keys[mainKey] {
		return false
	}
	if mainKey == "HOME" || mainKey == "APP_SWITCH" {
		return false
	}
	if len(mods) == 1 && mods[0] == KeyModifierShift && IsAlphanumericKey(mainKey) {
		return false
	}
	return true
}

func previewHudPointInBounds(p *Point, width, height int) bool {
	return p != nil && p.X >= 0 && p.X < width && p.Y >= 0 && p.Y < height
}

func previewHudRectInBounds(r *Bounds, width, height int) bool {
	return r != nil && r.Left >= 0 && r.Top >= 0 &&
		r.Left < r.Right && r.Top < r.Bottom &&
		r.Right <= width && r.Bottom <= height
}

// ValidPreviewHudEvent checks every structural, range, pair and exclusivity rule
// of one preview_hud wire event.
func ValidPreviewHudEvent(ev PreviewHudEvent) bool {
	if ev.ID < 1 || ev.Seq < 1 {
		return false
	}
	if len(ev.OperationID) < 1 || len(ev.OperationID) > MaxPreviewHudOperationIDLen ||
		strings.TrimSpace(ev.OperationID) == "" {
		return false
	}
	if !validPreviewHudUUID(ev.DisplayGeneration) {
		return false
	}
	if ev.ScreenWidth < 1 || ev.ScreenWidth > MaxPreviewHudScreenDim ||
		ev.ScreenHeight < 1 || ev.ScreenHeight > MaxPreviewHudScreenDim {
		return false
	}
	if ev.Rotation < 0 || ev.Rotation > 3 {
		return false
	}
	if !ValidPreviewHudKind(ev.Kind) || !ValidPreviewHudStage(ev.Stage) {
		return false
	}
	if ev.Kind == PreviewHudKindKey {
		if !ValidPreviewHudKey(ev.Key) {
			return false
		}
		return ev.DurationMS == nil && ev.Point == nil &&
			ev.From == nil && ev.To == nil &&
			ev.From2 == nil && ev.To2 == nil &&
			ev.TargetRect == nil
	}
	if ev.Key != "" {
		return false
	}
	if ev.DurationMS != nil && (*ev.DurationMS < MinPreviewHudDurationMS || *ev.DurationMS > MaxPreviewHudDurationMS) {
		return false
	}
	if ev.Point != nil && !previewHudPointInBounds(ev.Point, ev.ScreenWidth, ev.ScreenHeight) {
		return false
	}
	if ev.TargetRect != nil && !previewHudRectInBounds(ev.TargetRect, ev.ScreenWidth, ev.ScreenHeight) {
		return false
	}
	hasFrom := ev.From != nil
	hasTo := ev.To != nil
	if hasFrom != hasTo {
		return false
	}
	if hasFrom {
		if ev.Kind != PreviewHudKindSwipe && ev.Kind != PreviewHudKindScroll && ev.Kind != PreviewHudKindPinch {
			return false
		}
		if !previewHudPointInBounds(ev.From, ev.ScreenWidth, ev.ScreenHeight) ||
			!previewHudPointInBounds(ev.To, ev.ScreenWidth, ev.ScreenHeight) {
			return false
		}
	}
	hasFrom2 := ev.From2 != nil
	hasTo2 := ev.To2 != nil
	if hasFrom2 != hasTo2 {
		return false
	}
	if hasFrom2 {
		if ev.Kind != PreviewHudKindPinch || !hasFrom {
			return false
		}
		if !previewHudPointInBounds(ev.From2, ev.ScreenWidth, ev.ScreenHeight) ||
			!previewHudPointInBounds(ev.To2, ev.ScreenWidth, ev.ScreenHeight) {
			return false
		}
	}
	return ev.Point != nil || ev.TargetRect != nil || hasFrom
}

// ClonePreviewHudEvent returns an independent copy with no shared pointers.
func ClonePreviewHudEvent(ev PreviewHudEvent) PreviewHudEvent {
	out := ev
	if ev.DurationMS != nil {
		v := *ev.DurationMS
		out.DurationMS = &v
	}
	if ev.Point != nil {
		v := *ev.Point
		out.Point = &v
	}
	if ev.From != nil {
		v := *ev.From
		out.From = &v
	}
	if ev.To != nil {
		v := *ev.To
		out.To = &v
	}
	if ev.From2 != nil {
		v := *ev.From2
		out.From2 = &v
	}
	if ev.To2 != nil {
		v := *ev.To2
		out.To2 = &v
	}
	if ev.TargetRect != nil {
		v := *ev.TargetRect
		out.TargetRect = &v
	}
	return out
}

func writePreviewHudPointMember(enc *jsontext.Encoder, name string, p *Point) error {
	if p == nil {
		return nil
	}
	if err := writeName(enc, name); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	if err := writeInt(enc, p.X); err != nil {
		return err
	}
	if err := writeInt(enc, p.Y); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.EndArray)
}

// MarshalJSONTo writes one validated preview HUD event in fixed member order.
// Invalid events are refused instead of being published.
func (ev PreviewHudEvent) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !ValidPreviewHudEvent(ev) {
		return errors.New("invalid preview_hud event")
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "id"); err != nil {
		return err
	}
	if err := writeInt64(enc, ev.ID); err != nil {
		return err
	}
	if err := writeName(enc, "seq"); err != nil {
		return err
	}
	if err := writeInt64(enc, ev.Seq); err != nil {
		return err
	}
	for _, member := range []struct{ name, value string }{
		{"operation_id", ev.OperationID},
		{"display_generation", ev.DisplayGeneration},
	} {
		if err := writeStringMember(enc, member.name, member.value); err != nil {
			return err
		}
	}
	for _, member := range []struct {
		name  string
		value int
	}{
		{"screen_width", ev.ScreenWidth},
		{"screen_height", ev.ScreenHeight},
		{"rotation", ev.Rotation},
	} {
		if err := writeName(enc, member.name); err != nil {
			return err
		}
		if err := writeInt(enc, member.value); err != nil {
			return err
		}
	}
	if err := writeStringMember(enc, "kind", ev.Kind); err != nil {
		return err
	}
	if err := writeStringMember(enc, "stage", ev.Stage); err != nil {
		return err
	}
	if err := writeOptionalInt(enc, "duration_ms", ev.DurationMS); err != nil {
		return err
	}
	if err := writePreviewHudPointMember(enc, "point", ev.Point); err != nil {
		return err
	}
	if err := writePreviewHudPointMember(enc, "from", ev.From); err != nil {
		return err
	}
	if err := writePreviewHudPointMember(enc, "to", ev.To); err != nil {
		return err
	}
	if err := writePreviewHudPointMember(enc, "from2", ev.From2); err != nil {
		return err
	}
	if err := writePreviewHudPointMember(enc, "to2", ev.To2); err != nil {
		return err
	}
	if ev.TargetRect != nil {
		if err := writeName(enc, "target_rect"); err != nil {
			return err
		}
		if err := ev.TargetRect.MarshalJSONTo(enc); err != nil {
			return err
		}
	}
	if ev.Key != "" {
		if err := writeStringMember(enc, "key", ev.Key); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}
