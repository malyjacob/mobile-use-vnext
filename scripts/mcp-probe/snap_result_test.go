package main

import (
	"bytes"
	"image"
	"image/jpeg"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSnapCropBothAndTamper(t *testing.T) {
	const line = "image 20x40 read_only screen=20x100@115 rot=1 crop=[0,30,20,70] at=09:08:13"
	text := "result v4 ok op=P7391_15\n" + line + "\n" + probeNoteLine("crop_map") + "\nend result"
	obj := map[string]any{"operation_id": "P7391_15", "image": map[string]any{"captured_at": "2026-12-24T09:08:13+08:00", "width": 20, "height": 40, "media_type": "image/jpeg", "read_only": true, "screen": map[string]any{"width": 20, "height": 100, "display_id": 115, "rotation": 1}, "crop": [4]int{0, 30, 20, 70}}}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 20, 40)), nil); err != nil {
		t.Fatal(err)
	}
	content := &sdk.ImageContent{MIMEType: imageJPEG, Data: buf.Bytes()}
	result := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: text}, content}, StructuredContent: obj}
	out, err := project(result, resultModeBoth)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args map[string]any
		ok   bool
	}{
		{map[string]any{"region": "middle"}, true}, {map[string]any{"node": "n2"}, true}, {map[string]any{"region": [4]int{0, 30, 20, 70}}, true}, {map[string]any{"region": "top"}, false}, {map[string]any{"region": [4]int{0, 31, 20, 71}}, false}, {map[string]any{}, false},
	} {
		if failure := checkSnapDelivery(out, tc.args); (failure == nil) != tc.ok {
			t.Fatal(tc, failure)
		}
	}
	for _, bad := range []string{"crop=[0,30,20,70] rot=1", "rot=1 crop=[0, 30,20,70]", "rot=1 crop=[0,30,20,70.0]", "rot=1 crop=[0,30,20,null]", "rot=1 crop=[0,30,21,70]", "rot=1 crop=[0,70,20,70]", "rot=1 crop=[0,30,20,70] crop=[0,30,20,70]"} {
		if _, err := decodeResultText(strings.Replace(text, "rot=1 crop=[0,30,20,70]", bad, 1)); err == nil {
			t.Error(bad)
		}
	}
	obj["image"].(map[string]any)["crop"] = [4]int{0, 31, 20, 71}
	if _, failure := project(result, resultModeBoth); failure == nil {
		t.Fatal("projection mismatch accepted")
	}
	obj["image"].(map[string]any)["crop"] = nil
	if _, failure := project(result, resultModeStructured); failure == nil {
		t.Fatal("null crop accepted")
	}
	content.Data = content.Data[:len(content.Data)-10]
	if failure := checkSnapDelivery(out, map[string]any{"node": "n2"}); failure == nil {
		t.Fatal("corrupt jpeg accepted")
	}
}
