package imaging

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

func TestVisualChangeThresholds(t *testing.T) {
	// N=10000, thresholds are exactly 40 and 1000 full votes.
	for _, tc := range []struct {
		d, n int
		want string
	}{
		{10, 10000, "unchanged"}, {11, 10000, "minor"}, {13, 10000, "major"}, {6, 10000, "unchanged"},
		{31, 40, "unchanged"}, {32, 39, "unchanged"}, {32, 40, "minor"}, {32, 41, "minor"},
		{32, 999, "minor"}, {32, 1000, "major"}, {32, 1001, "major"}, {220, 6, "unchanged"}, {0, 10000, "unchanged"},
	} {
		a := device.VisualSample{Track: device.VisualScreencap, Width: 100, Height: 100, RGB: bytes.Repeat([]byte{20}, 30000)}
		b := a
		b.RGB = bytes.Clone(a.RGB)
		for i := 0; i < tc.n; i++ {
			b.RGB[i*3+1] += byte(tc.d)
		}
		if got, _ := VisualChange(a, b); got != tc.want {
			t.Errorf("d=%d n=%d: %s want %s", tc.d, tc.n, got, tc.want)
		}
	}
}

func TestVisualEvidence(t *testing.T) {
	a := device.VisualSample{Track: device.VisualRenderer, Frame: 1, Width: 20, Height: 10, RGB: bytes.Repeat([]byte{2}, 600)}
	a.RGB[0] = 255
	b := a
	b.SameFrame = true
	b.RGB = nil
	if got, black := VisualChange(a, b); got != "unknown" || !black {
		t.Fatal("same black frame")
	}
	if got, black := VisualChange(a, a); got != "unknown" || !black {
		t.Fatal("double black")
	}
	a.RGB[3] = 3
	if got, _ := VisualChange(a, b); got != "unchanged" {
		t.Fatal("same valid frame")
	}
	b.SameFrame = false
	b.RGB = bytes.Repeat([]byte{255}, 600)
	if got, _ := VisualChange(a, b); got != "major" {
		t.Fatal("single black")
	}
	for _, alter := range []func(*device.VisualSample){
		func(s *device.VisualSample) { s.Track = device.VisualScreencap }, func(s *device.VisualSample) { s.Display.Rotation = 2 },
		func(s *device.VisualSample) { s.Display.Generation = "other" }, func(s *device.VisualSample) { s.Width++ },
		func(s *device.VisualSample) { s.Display.SFID++ }, func(s *device.VisualSample) { s.RGB = s.RGB[:1] },
	} {
		c := b
		alter(&c)
		if got, _ := VisualChange(a, c); got != "unknown" {
			t.Fatal("mismatched samples")
		}
	}
}

func TestDecodeVisual(t *testing.T) {
	q := device.VisualRequest{Display: device.Display{ID: 4, Generation: "gen", Width: 1080, Height: 2400}, Track: "renderer", Max: 160, Since: 7}
	b := make([]byte, 28)
	copy(b, "MUVS")
	b[4] = 1
	b[5] = 1
	b[6] = 1
	b[8] = 7
	le := binary.LittleEndian
	le.PutUint32(b[16:], 1080)
	le.PutUint32(b[20:], 2400)
	b[24] = 72
	b[26] = 160
	if _, err := DecodeVisual(q, b); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 4, 5, 6, 7, 8, 16, 20, 24, 26} {
		bad := bytes.Clone(b)
		bad[i]++
		if _, err := DecodeVisual(q, bad); err == nil {
			t.Errorf("accepted bad byte %d", i)
		}
	}
	q.Track = "auto"
	q.Since = 0
	if _, err := DecodeVisual(q, b); err == nil {
		t.Fatal("same on auto")
	}
	b[6] = 0
	b = append(b, make([]byte, 72*160*3)...)
	if _, err := DecodeVisual(q, b); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{b[:27], b[:len(b)-1], append(b, 1)} {
		if _, err := DecodeVisual(q, bad); err == nil {
			t.Fatal("bad size")
		}
	}
	for rotation := 1; rotation <= 3; rotation++ {
		q.Display.Rotation = rotation
		if _, err := DecodeVisual(q, b); err != nil {
			t.Fatalf("rotated decode %d: %v", rotation, err)
		}
	}
	for _, rotation := range []int{-1, 4} {
		q.Display.Rotation = rotation
		if _, err := DecodeVisual(q, b); err == nil {
			t.Fatalf("out-of-range rotation %d accepted", rotation)
		}
	}
	q.Display.Rotation = 0
	b[5] = 2
	b[8] = 0
	if _, err := DecodeVisual(q, b); err != nil {
		t.Fatal(err)
	}
	q.Track = "renderer"
	q.Display.Rotation = 0
	if _, err := DecodeVisual(q, b); err == nil {
		t.Fatal("wrong track")
	}
}

func TestVisualThinLine(t *testing.T) {
	const w, h = 1080, 2400
	q := device.VisualRequest{Display: device.Display{Width: w, Height: h}, Track: device.VisualScreencap, Max: 160}
	data := bytes.Repeat([]byte{255}, 16+w*h*4)
	le := binary.LittleEndian
	le.PutUint32(data, w)
	le.PutUint32(data[4:], h)
	le.PutUint32(data[8:], 2)
	sample := func(y int) device.VisualSample {
		for j := y; j < y+2; j++ {
			clear(data[16+(j*w+135)*4 : 16+(j*w+945)*4])
		}
		s, err := VisualFromSource(q, device.ImageSource{Data: data})
		if err != nil {
			t.Fatal(err)
		}
		for i := 16 + y*w*4; i < 16+(y+2)*w*4; i++ {
			data[i] = 255
		}
		return s
	}
	for i := 0; i < 15; i++ {
		a, control, b := sample(630+i), sample(630+i), sample(675+i)
		if got, _ := VisualChange(a, control); got != "unchanged" {
			t.Errorf("static %d %s", i, got)
		}
		if got, _ := VisualChange(a, b); got != "minor" && got != "major" {
			t.Errorf("moved %d %s", i, got)
		}
	}
}

// Same ramp, formats and digest as VisualThumbnailSamplerTest.testStream.
func TestVisualSourceSharedVector(t *testing.T) {
	q := device.VisualRequest{Display: device.Display{Width: 67, Height: 35}, Track: device.VisualScreencap, Max: 32}
	for _, format := range []uint32{1, 2} {
		raw := make([]byte, 16+67*35*4)
		le := binary.LittleEndian
		le.PutUint32(raw, 67)
		le.PutUint32(raw[4:], 35)
		le.PutUint32(raw[8:], format)
		le.PutUint32(raw[12:], 42)
		for i := 16; i < len(raw); i++ {
			raw[i] = byte(i - 16)
		}
		sample, err := VisualFromSource(q, device.ImageSource{Data: raw})
		if err != nil || sample.Width != 32 || sample.Height != 17 || fmt.Sprintf("%x", sha256.Sum256(sample.RGB)) != "d06017417fb278733d60516500bd70900d60021e4dc06b418ef24ccb40f88a84" {
			t.Fatalf("source format %d: box average did not match", format)
		}
		for _, bad := range [][]byte{raw[:len(raw)-4], raw[:len(raw)-1], append(raw, 1)} {
			if _, err := VisualFromSource(q, device.ImageSource{Data: bad}); err == nil {
				t.Fatal("accepted malformed source length")
			}
		}
	}
}

func TestDecodeVisualNoFrame(t *testing.T) {
	q := device.VisualRequest{Display: device.Display{ID: 4, Generation: "gen", Width: 1080, Height: 2400}, Track: device.VisualAuto, Max: 160}
	// Same header as VisualSampleTest. A renderer with no first frame has
	// flags=2, sequence=0 and no payload.
	b := []byte{'M', 'U', 'V', 'S', 1, 1, 2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 56, 4, 0, 0, 96, 9, 0, 0, 72, 0, 160, 0}
	if marker, err := DecodeVisual(q, b); err != nil || !marker.NoFrame {
		t.Fatalf("fresh virtual display: %v", err)
	}
	for rotation := 0; rotation <= 3; rotation++ {
		rotated := q
		rotated.Display.Rotation = rotation
		if marker, err := DecodeVisual(rotated, b); err != nil || !marker.NoFrame {
			t.Fatalf("fresh virtual display rotation %d: %v", rotation, err)
		}
	}
	for _, i := range []int{5, 6, 7, 8, 16, 20, 24, 26} {
		bad := bytes.Clone(b)
		bad[i]++
		if _, err := DecodeVisual(q, bad); err == nil {
			t.Errorf("accepted bad byte %d", i)
		}
	}
	for _, bad := range [][]byte{b[:27], append(bytes.Clone(b), 1), append(bytes.Clone(b), make([]byte, 72*160*3)...)} {
		if _, err := DecodeVisual(q, bad); err == nil {
			t.Error("invalid marker length")
		}
	}
	for i := 0; i < 6; i++ {
		bad := q
		switch i {
		case 0:
			bad.Display.ID = 0
		case 1:
			bad.Display.Rotation = 4
		case 2:
			bad.Display.Generation = ""
		case 3:
			bad.Track = device.VisualRenderer
		case 4:
			bad.Track = device.VisualScreencap
		case 5:
			bad.Track = device.VisualGeometry
		}
		if _, err := DecodeVisual(bad, b); err == nil {
			t.Errorf("accepted marker on request %d", i)
		}
	}
}

// TestDisplayRotationRendererVisual proves the renderer track and its NoFrame
// marker follow every logical rotation in [0, 3] while mismatched sizes and
// out-of-range rotations are still rejected.
func TestDisplayRotationRendererVisual(t *testing.T) {
	const width, height = 2400, 1080
	for rotation := 0; rotation <= 3; rotation++ {
		q := device.VisualRequest{
			Display: device.Display{ID: 4, Generation: "gen", Width: width, Height: height, Rotation: rotation},
			Track:   device.VisualRenderer, Max: 160, Since: 7,
		}
		if !q.Valid() {
			t.Fatalf("renderer request rotation %d rejected", rotation)
		}
		w, h := outputSize(width, height, q.Max)
		s := device.VisualSample{
			Display: q.Display, Track: device.VisualRenderer, Frame: 7,
			Width: w, Height: h, RGB: make([]byte, 3*w*h),
		}
		if !ValidVisual(q, s) {
			t.Fatalf("renderer sample rotation %d rejected", rotation)
		}
		wrong := s
		wrong.Width++
		if ValidVisual(q, wrong) {
			t.Fatalf("size mismatch accepted at rotation %d", rotation)
		}
		wrong = s
		wrong.Display.Width = height
		if ValidVisual(q, wrong) {
			t.Fatalf("swapped display size accepted at rotation %d", rotation)
		}
		automatic := q
		automatic.Track = device.VisualAuto
		automatic.Since = 0
		noFrame := device.VisualSample{
			Display: q.Display, Track: device.VisualRenderer, NoFrame: true,
			Width: w, Height: h,
		}
		if !ValidVisual(automatic, noFrame) {
			t.Fatalf("renderer NoFrame rotation %d rejected", rotation)
		}
		wrongFrame := noFrame
		wrongFrame.Display.Rotation = rotation ^ 2
		if ValidVisual(automatic, wrongFrame) {
			t.Fatalf("sampled rotation mismatch accepted at rotation %d", rotation)
		}
		wrongFrame = noFrame
		wrongFrame.Width++
		if ValidVisual(automatic, wrongFrame) {
			t.Fatalf("NoFrame size mismatch accepted at rotation %d", rotation)
		}
	}
	base := device.VisualRequest{
		Display: device.Display{ID: 4, Generation: "gen", Width: width, Height: height, Rotation: 0},
		Track:   device.VisualRenderer, Max: 160, Since: 7,
	}
	for _, rotation := range []int{-1, 4} {
		bad := base
		bad.Display.Rotation = rotation
		if bad.Valid() {
			t.Fatalf("renderer rotation %d accepted", rotation)
		}
	}
	for _, track := range []string{device.VisualAuto, device.VisualScreencap, device.VisualGeometry} {
		for _, rotation := range []int{-1, 4, 1} {
			bad := base
			bad.Track = track
			bad.Display.Rotation = rotation
			bad.Since = 0
			if rotation == 1 && !bad.Valid() {
				t.Fatalf("%s rotation %d rejected", track, rotation)
			}
			if rotation != 1 && bad.Valid() {
				t.Fatalf("%s rotation %d accepted", track, rotation)
			}
		}
	}
}
