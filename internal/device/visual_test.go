package device

import "testing"

// TestDisplayRotationVisualRequestValid proves the renderer track accepts every
// logical rotation in [0, 3] while size and rotation bounds stay enforced.
func TestDisplayRotationVisualRequestValid(t *testing.T) {
	for rotation := 0; rotation <= 3; rotation++ {
		q := VisualRequest{
			Display: Display{ID: 4, Generation: "gen", Width: 2780, Height: 1264, Rotation: rotation},
			Track:   VisualRenderer, Max: 160, Since: 7,
		}
		if !q.Valid() {
			t.Fatalf("renderer rotation %d rejected", rotation)
		}
		for _, track := range []string{VisualAuto, VisualScreencap, VisualGeometry} {
			other := VisualRequest{
				Display: Display{Width: 2780, Height: 1264, Rotation: rotation},
				Track:   track, Max: 160,
			}
			if !other.Valid() {
				t.Fatalf("%s rotation %d rejected", track, rotation)
			}
		}
	}
	for _, tc := range []struct {
		name string
		q    VisualRequest
	}{
		{"rotation below range", VisualRequest{Display: Display{ID: 4, Generation: "gen", Width: 2780, Height: 1264, Rotation: -1}, Track: VisualRenderer, Max: 160}},
		{"rotation above range", VisualRequest{Display: Display{ID: 4, Generation: "gen", Width: 2780, Height: 1264, Rotation: 4}, Track: VisualRenderer, Max: 160}},
		{"zero width", VisualRequest{Display: Display{ID: 4, Generation: "gen", Width: 0, Height: 1264, Rotation: 1}, Track: VisualRenderer, Max: 160}},
		{"zero height", VisualRequest{Display: Display{ID: 4, Generation: "gen", Width: 2780, Height: 0, Rotation: 1}, Track: VisualRenderer, Max: 160}},
		{"oversize width", VisualRequest{Display: Display{ID: 4, Generation: "gen", Width: 16385, Height: 1264, Rotation: 1}, Track: VisualRenderer, Max: 160}},
		{"oversize height", VisualRequest{Display: Display{ID: 4, Generation: "gen", Width: 2780, Height: 16385, Rotation: 1}, Track: VisualRenderer, Max: 160}},
		{"renderer without virtual id", VisualRequest{Display: Display{Generation: "gen", Width: 2780, Height: 1264, Rotation: 1}, Track: VisualRenderer, Max: 160}},
		{"renderer without generation", VisualRequest{Display: Display{ID: 4, Width: 2780, Height: 1264, Rotation: 1}, Track: VisualRenderer, Max: 160}},
		{"max below bound", VisualRequest{Display: Display{ID: 4, Generation: "gen", Width: 2780, Height: 1264, Rotation: 1}, Track: VisualRenderer, Max: 31}},
		{"max above bound", VisualRequest{Display: Display{ID: 4, Generation: "gen", Width: 2780, Height: 1264, Rotation: 1}, Track: VisualRenderer, Max: 257}},
		{"unknown track", VisualRequest{Display: Display{ID: 4, Generation: "gen", Width: 2780, Height: 1264, Rotation: 1}, Track: "other", Max: 160}},
	} {
		if tc.q.Valid() {
			t.Fatalf("%s accepted: %+v", tc.name, tc.q)
		}
	}
}
