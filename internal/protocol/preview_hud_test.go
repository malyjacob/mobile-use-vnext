package protocol

import (
	"strings"
	"testing"
)

func validTestPreviewHudEvent() PreviewHudEvent {
	dur := 300
	return PreviewHudEvent{
		ID:                1,
		Seq:               2,
		OperationID:       "P4821_1",
		DisplayGeneration: "11111111-1111-4111-8111-111111111111",
		ScreenWidth:       1080,
		ScreenHeight:      2400,
		Rotation:          0,
		Kind:              PreviewHudKindTap,
		Stage:             PreviewHudStageActive,
		DurationMS:        &dur,
		Point:             &Point{X: 540, Y: 1200},
		TargetRect:        &Bounds{Left: 100, Top: 1100, Right: 980, Bottom: 1300},
	}
}

func TestAppSyncResponsePreviewHudEmptyAndLimit(t *testing.T) {
	base := AppSyncResponse{
		ContractVersion:   ContractVersion,
		ServiceInstanceID: "d0e00000-0000-4000-8000-000000000000",
		Control:           ControlView{Revision: 1, Availability: Availability{State: "ready"}},
	}
	data, err := JSON(&base)
	if err != nil {
		t.Fatalf("encode nil preview_hud: %v", err)
	}
	encoded := string(data)
	for _, want := range []string{`"commands":[]`, `"messages":[]`, `"preview_hud":[]`} {
		if !strings.Contains(encoded, want) {
			t.Fatalf("expected %s in %s", want, encoded)
		}
	}
	if strings.Contains(encoded, `"preview_hud":null`) {
		t.Fatalf("preview_hud must never encode as null: %s", encoded)
	}

	// Exact max limit (8) succeeds.
	base.PreviewHUD = make([]PreviewHudEvent, MaxPreviewHudEvents)
	for i := range base.PreviewHUD {
		ev := validTestPreviewHudEvent()
		ev.ID = int64(i + 1)
		ev.Seq = int64(i + 1)
		base.PreviewHUD[i] = ev
	}
	if _, err := JSON(&base); err != nil {
		t.Fatalf("encode 8 preview_hud events failed: %v", err)
	}

	// Exceeding max limit (9) fails.
	extra := validTestPreviewHudEvent()
	extra.ID, extra.Seq = 9, 9
	base.PreviewHUD = append(base.PreviewHUD, extra)
	if _, err := JSON(&base); err == nil {
		t.Fatal("expected error when preview_hud exceeds MaxPreviewHudEvents")
	}

	// Invalid item fails whole response encoding.
	bad := validTestPreviewHudEvent()
	bad.Point = &Point{X: 1080, Y: 0}
	base.PreviewHUD = []PreviewHudEvent{bad}
	if _, err := JSON(&base); err == nil {
		t.Fatal("expected error when preview_hud contains invalid item")
	}
}

func TestPreviewHudValidKindsAndStages(t *testing.T) {
	kinds := []PreviewHudEvent{
		{Kind: PreviewHudKindTap, Point: &Point{X: 10, Y: 20}},
		{Kind: PreviewHudKindLongPress, Point: &Point{X: 10, Y: 20}, DurationMS: new(700)},
		{Kind: PreviewHudKindDoubleTap, Point: &Point{X: 10, Y: 20}},
		{Kind: PreviewHudKindSwipe, From: &Point{X: 10, Y: 20}, To: &Point{X: 100, Y: 200}, DurationMS: new(300)},
		{Kind: PreviewHudKindScroll, TargetRect: &Bounds{Left: 0, Top: 0, Right: 1080, Bottom: 2400}, From: &Point{X: 540, Y: 1800}, To: &Point{X: 540, Y: 600}, DurationMS: new(400)},
		{Kind: PreviewHudKindPinch, Point: &Point{X: 540, Y: 1200}, From: &Point{X: 400, Y: 1200}, To: &Point{X: 200, Y: 1200}, From2: &Point{X: 680, Y: 1200}, To2: &Point{X: 880, Y: 1200}, DurationMS: new(450)},
		{Kind: PreviewHudKindText, TargetRect: &Bounds{Left: 100, Top: 300, Right: 900, Bottom: 400}},
		{Kind: PreviewHudKindKey, Key: "CTRL+SHIFT+A"},
	}
	stages := []string{
		PreviewHudStageAim, PreviewHudStageActive, PreviewHudStageSucceeded,
		PreviewHudStageFailed, PreviewHudStageUncertain, PreviewHudStagePartial,
	}
	for _, sample := range kinds {
		for _, stage := range stages {
			ev := sample
			ev.ID = 1
			ev.Seq = 1
			ev.OperationID = "P4821_7"
			ev.DisplayGeneration = "11111111-1111-4111-8111-111111111111"
			ev.ScreenWidth = 1080
			ev.ScreenHeight = 2400
			ev.Rotation = 1
			ev.Stage = stage
			data, err := JSON(ev)
			if err != nil {
				t.Fatalf("encode kind=%s stage=%s failed: %v", ev.Kind, stage, err)
			}
			if strings.Contains(string(data), "null") {
				t.Fatalf("unexpected null in encoded preview_hud event: %s", data)
			}
		}
	}
}

func TestPreviewHudKeyClosedGrammar(t *testing.T) {
	accepted := []string{
		"CHAR", "DIGIT", "BACK", "ENTER", "HOME", "APP_SWITCH", "FORWARD_DEL",
		"DPAD_LEFT", "SHIFT+ENTER", "CTRL+A", "CTRL+1", "CTRL+SHIFT+A", "META+A",
		"CTRL+ALT+SHIFT+META+FORWARD_DEL",
	}
	for _, key := range accepted {
		if !ValidPreviewHudKey(key) {
			t.Errorf("expected key %q to be accepted", key)
		}
	}
	rejected := []string{
		"", "A", "Z", "0", "9", "SHIFT+A", "SHIFT+9", "SHIFT+Z",
		"CTRL+HOME", "META+APP_SWITCH", "ALT+HOME", "SHIFT+APP_SWITCH",
		"ALT+CTRL+A", "SHIFT+CTRL+A", "META+SHIFT+A", "CTRL+CTRL+A",
		"CTRL+CHAR", "CTRL+DIGIT", "PASSWORD", "POWER", "VOLUME_UP",
		"ctrl+a", "CTRL+A+", "+BACK", "CTRL++A", "CTRL+UNKNOWN",
		strings.Repeat("A", MaxPreviewHudKeyLen+1),
	}
	for _, key := range rejected {
		if ValidPreviewHudKey(key) {
			t.Errorf("expected key %q to be rejected", key)
		}
	}
}

func TestPreviewHudRejectsInvalidEvents(t *testing.T) {
	durLow := MinPreviewHudDurationMS - 1
	durHigh := MaxPreviewHudDurationMS + 1
	durOK := 300
	cases := []struct {
		name   string
		mutate func(*PreviewHudEvent)
	}{
		{"id_zero", func(e *PreviewHudEvent) { e.ID = 0 }},
		{"seq_zero", func(e *PreviewHudEvent) { e.Seq = 0 }},
		{"op_empty", func(e *PreviewHudEvent) { e.OperationID = "" }},
		{"op_blank", func(e *PreviewHudEvent) { e.OperationID = "   " }},
		{"op_too_long", func(e *PreviewHudEvent) { e.OperationID = strings.Repeat("P", 65) }},
		{"uuid_bad", func(e *PreviewHudEvent) { e.DisplayGeneration = "not-a-uuid" }},
		{"uuid_upper", func(e *PreviewHudEvent) { e.DisplayGeneration = "11111111-1111-4111-8111-11111111111A" }},
		{"screen_w_zero", func(e *PreviewHudEvent) { e.ScreenWidth = 0 }},
		{"screen_h_too_big", func(e *PreviewHudEvent) { e.ScreenHeight = MaxPreviewHudScreenDim + 1 }},
		{"rotation_neg", func(e *PreviewHudEvent) { e.Rotation = -1 }},
		{"rotation_4", func(e *PreviewHudEvent) { e.Rotation = 4 }},
		{"kind_unknown", func(e *PreviewHudEvent) { e.Kind = "drag" }},
		{"stage_unknown", func(e *PreviewHudEvent) { e.Stage = "pending" }},
		{"duration_low", func(e *PreviewHudEvent) { e.DurationMS = &durLow }},
		{"duration_high", func(e *PreviewHudEvent) { e.DurationMS = &durHigh }},
		{"point_neg_x", func(e *PreviewHudEvent) { e.Point = &Point{X: -1, Y: 0} }},
		{"point_eq_w", func(e *PreviewHudEvent) { e.Point = &Point{X: 1080, Y: 0} }},
		{"point_eq_h", func(e *PreviewHudEvent) { e.Point = &Point{X: 0, Y: 2400} }},
		{"rect_empty_w", func(e *PreviewHudEvent) { e.TargetRect = &Bounds{Left: 10, Top: 10, Right: 10, Bottom: 20} }},
		{"rect_reversed_h", func(e *PreviewHudEvent) { e.TargetRect = &Bounds{Left: 10, Top: 30, Right: 20, Bottom: 20} }},
		{"rect_oob_r", func(e *PreviewHudEvent) { e.TargetRect = &Bounds{Left: 10, Top: 10, Right: 1081, Bottom: 20} }},
		{"rect_neg_t", func(e *PreviewHudEvent) { e.TargetRect = &Bounds{Left: 10, Top: -1, Right: 20, Bottom: 20} }},
		{"from_without_to", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindSwipe
			e.From = &Point{X: 10, Y: 10}
		}},
		{"to_without_from", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindScroll
			e.To = &Point{X: 10, Y: 10}
		}},
		{"from_to_on_tap", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindTap
			e.From = &Point{X: 10, Y: 10}
			e.To = &Point{X: 20, Y: 20}
		}},
		{"from_oob", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindSwipe
			e.From = &Point{X: 1080, Y: 10}
			e.To = &Point{X: 20, Y: 20}
		}},
		{"from2_on_swipe", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindSwipe
			e.From = &Point{X: 10, Y: 10}
			e.To = &Point{X: 20, Y: 20}
			e.From2 = &Point{X: 30, Y: 30}
			e.To2 = &Point{X: 40, Y: 40}
		}},
		{"from2_without_from_on_pinch", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindPinch
			e.From2 = &Point{X: 30, Y: 30}
			e.To2 = &Point{X: 40, Y: 40}
		}},
		{"from2_without_to2_on_pinch", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindPinch
			e.From = &Point{X: 10, Y: 10}
			e.To = &Point{X: 20, Y: 20}
			e.From2 = &Point{X: 30, Y: 30}
		}},
		{"non_key_no_geometry", func(e *PreviewHudEvent) {
			e.Point = nil
			e.TargetRect = nil
		}},
		{"non_key_with_key", func(e *PreviewHudEvent) {
			e.Key = "BACK"
		}},
		{"key_missing_label", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindKey
			e.DurationMS = nil
			e.Point = nil
			e.TargetRect = nil
		}},
		{"key_with_plaintext_char", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindKey
			e.Key = "A"
			e.DurationMS = nil
			e.Point = nil
			e.TargetRect = nil
		}},
		{"key_with_point", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindKey
			e.Key = "BACK"
			e.DurationMS = nil
			e.TargetRect = nil
		}},
		{"key_with_rect", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindKey
			e.Key = "BACK"
			e.DurationMS = nil
			e.Point = nil
		}},
		{"key_with_duration", func(e *PreviewHudEvent) {
			e.Kind = PreviewHudKindKey
			e.Key = "BACK"
			e.DurationMS = &durOK
			e.Point = nil
			e.TargetRect = nil
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := validTestPreviewHudEvent()
			tc.mutate(&ev)
			if ValidPreviewHudEvent(ev) {
				t.Fatalf("expected invalid event for %s", tc.name)
			}
			if _, err := JSON(ev); err == nil {
				t.Fatalf("expected marshal error for %s", tc.name)
			}
		})
	}
}

func TestClonePreviewHudEventIsolatesPointers(t *testing.T) {
	ev := validTestPreviewHudEvent()
	ev.From = &Point{X: 1, Y: 2}
	ev.To = &Point{X: 3, Y: 4}
	ev.From2 = &Point{X: 5, Y: 6}
	ev.To2 = &Point{X: 7, Y: 8}
	cloned := ClonePreviewHudEvent(ev)
	*cloned.DurationMS = 999
	cloned.Point.X = 999
	cloned.From.X = 999
	cloned.To.X = 999
	cloned.From2.X = 999
	cloned.To2.X = 999
	cloned.TargetRect.Right = 999
	if *ev.DurationMS == 999 || ev.Point.X == 999 || ev.From.X == 999 ||
		ev.To.X == 999 || ev.From2.X == 999 || ev.To2.X == 999 || ev.TargetRect.Right == 999 {
		t.Fatal("mutating cloned preview_hud event mutated original")
	}
}
