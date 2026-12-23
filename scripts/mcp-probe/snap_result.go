package main

import "encoding/json/v2"

func validCrop(b [4]int, w, h int) bool {
	return b[0] >= 0 && b[1] >= 0 && b[0] < b[2] && b[1] < b[3] && b[2] <= w && b[3] <= h
}

func readCrop(value any) ([4]int, bool) {
	var b [4]int
	raw, err := json.Marshal(value)
	var fields [4]*int
	if err != nil || json.Unmarshal(raw, &fields) != nil {
		return b, false
	}
	for i, n := range fields {
		if n == nil {
			return b, false
		}
		b[i] = *n
	}
	return b, true
}

func checkCropPaths(obj map[string]any) *checkError {
	if _, ok := lookupPath(obj, []string{"observation", "image", "crop"}); ok {
		return failf("observation_crop_forbidden")
	}
	img, _ := obj["image"].(map[string]any)
	value, has := img["crop"]
	if !has {
		return nil
	}
	for _, name := range []string{"error", "watch", "act_watch", "observation", "outcome", "operation_state"} {
		if _, ok := obj[name]; ok {
			return failf("image_crop_forbidden")
		}
	}
	if _, ok := img["error"]; ok {
		return failf("image_crop_forbidden")
	}
	b, ok := readCrop(value)
	screen, _ := img["screen"].(map[string]any)
	w, wok := exactIntegerValue(screen["width"])
	h, hok := exactIntegerValue(screen["height"])
	if !ok || !wok || !hok || !validCrop(b, int(w), int(h)) {
		return failf("image_crop_invalid")
	}
	return nil
}

// This independent oracle uses the displayed height, including system bars.
func snapBand(name string, w, h int) [4]int {
	switch name {
	case "top":
		return [4]int{0, 0, w, (4*h + 9) / 10}
	case "middle":
		return [4]int{0, 3 * h / 10, w, (7*h + 9) / 10}
	case "bottom":
		return [4]int{0, 6 * h / 10, w, h}
	}
	return [4]int{}
}

func checkSnapDelivery(out *callResult, arguments any) *checkError {
	v := out.view
	if out.result.IsError {
		if v.Image != nil || len(out.images) != 0 {
			return failf("snap_error_has_image")
		}
		return nil
	}
	if v.Image == nil || v.Image.Error != nil || v.Error != nil || v.Observation != nil || v.Outcome != "" || v.OperationState != "" || !validReference(v.OperationID, 'P') {
		return failf("snap_success_shape_unexpected")
	}
	args, _ := arguments.(map[string]any)
	_, node := args["node"]
	region, hasRegion := args["region"]
	crop := v.Image.Crop
	if (node || hasRegion) != (crop != nil) {
		return failf("image_crop_presence")
	}
	if hasRegion {
		s := v.Image.Screen
		if s == nil {
			return failf("image_metadata_screen_invalid")
		}
		if name, ok := region.(string); ok {
			if *crop != snapBand(name, s.Width, s.Height) {
				return failf("image_preset_mismatch")
			}
		} else if b, ok := readCrop(region); !ok || b != *crop {
			return failf("image_region_mismatch")
		}
	}
	raw, failure := snapImageBytes(out, v.Image)
	if failure != nil {
		return failure
	}
	return checkNoImageCarrier(out, raw)
}
