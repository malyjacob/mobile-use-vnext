package protocol

import (
	"strings"
	"testing"
)

const previewDisplayJSON = `"selected_mode":"virtual","display":{"display_id":7,"width":1080,"height":2400,"rotation":0,"density_dpi":420,"generation":"11111111-1111-4111-8111-111111111111"}`

func TestDecodeAppSyncPreviewContent(t *testing.T) {
	const visible = `"preview_visible_since_ms":810000`
	const frame = `"preview_frame_ms":809999`
	for _, fields := range []string{previewDisplayJSON, previewDisplayJSON + "," + visible, previewDisplayJSON + "," + visible + "," + frame} {
		req, err := DecodeAppSync([]byte("{" + fields + "}"))
		if err != nil {
			t.Fatalf("valid preview rejected: %v", err)
		}
		if strings.Contains(fields, visible) != (req.PreviewVisibleSinceMS == 810000) ||
			strings.Contains(fields, frame) != (req.PreviewFrameMS == 809999) {
			t.Fatal("lost optional preview boot times")
		}
	}
	for _, fields := range []string{visible, previewDisplayJSON + "," + frame, previewDisplayJSON + "," + visible + "," + visible,
		strings.Replace(previewDisplayJSON, "virtual", "primary", 1) + "," + visible,
		strings.Replace(previewDisplayJSON, "id\":7", "id\":0", 1) + "," + visible,
		previewDisplayJSON + "," + visible + ",\"Preview_frame_ms\":12",
		previewDisplayJSON + "," + visible + "} {"} {
		if _, err := DecodeAppSync([]byte("{" + fields + "}")); err == nil {
			t.Errorf("invalid preview accepted: %s", fields)
		}
	}
	for _, value := range []string{"0", "-1", "null", "true", "1.1", "1.0", "1e3", "9223372036854775808", `"1"`, "{}", "[]"} {
		for _, fields := range []string{`"preview_visible_since_ms":` + value, visible + `,"preview_frame_ms":` + value} {
			if _, err := DecodeAppSync([]byte("{" + previewDisplayJSON + "," + fields + "}")); err == nil {
				t.Errorf("invalid time accepted: %s", fields)
			}
		}
	}
}

func TestAppSyncPreviewContentWire(t *testing.T) {
	r := AppSyncResponse{}
	b, err := JSON(r)
	if err != nil || strings.Contains(string(b), "preview_content") || !strings.Contains(string(b), `"preview_hud":[]`) {
		t.Fatalf("missing projection: %s %v", b, err)
	}
	const uuid = "11111111-1111-4111-8111-111111111111"
	p := PreviewContent{DisplayID: 7, DisplayGeneration: uuid, Seq: 1, State: "unknown"}
	r.PreviewContent = &p
	if b, err = JSON(r); err != nil || !strings.Contains(string(b), `"preview_content":{"display_id":7,"display_generation":"`+uuid+`","seq":1,"state":"unknown","sampled_at_ms":0,"empty_at_ms":0}`) {
		t.Fatalf("initial projection: %s %v", b, err)
	}
	for _, state := range []string{"unknown", "present", "empty"} {
		p.Seq++
		p.State, p.SampledAtMS, p.EmptyAtMS = state, 15, 16
		if _, err := JSON(r); err != nil {
			t.Errorf("valid %s: %v", state, err)
		}
	}
	for _, breakContent := range []func(*PreviewContent){
		func(v *PreviewContent) { v.DisplayID = 0 }, func(v *PreviewContent) { v.DisplayGeneration = "bad" },
		func(v *PreviewContent) { v.State = "none" }, func(v *PreviewContent) { v.Seq = 0 },
		func(v *PreviewContent) { v.SampledAtMS = 0 }, func(v *PreviewContent) { v.EmptyAtMS = 14 },
		func(v *PreviewContent) { v.State = "present"; v.SampledAtMS = 0 },
		func(v *PreviewContent) { v.State = "unknown"; v.EmptyAtMS = -1 },
		func(v *PreviewContent) { v.State = "unknown"; v.SampledAtMS = -1 },
	} {
		bad := p
		breakContent(&bad)
		r.PreviewContent = &bad
		if _, err := JSON(r); err == nil {
			t.Errorf("emitted invalid projection: %+v", bad)
		}
	}
}
