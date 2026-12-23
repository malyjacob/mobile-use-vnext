package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestEncodeCropPixelReference(t *testing.T) {
	d := device.Display{Width: 137, Height: 89}
	img := image.NewRGBA(image.Rect(0, 0, d.Width, d.Height))
	for y := range d.Height {
		for x := range d.Width {
			img.SetRGBA(x, y, color.RGBA{R: byte(37 * x), G: byte(19 * y), B: byte(x ^ y), A: 255})
		}
	}
	pngSource := func(img image.Image) device.ImageSource {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return device.ImageSource{Data: buf.Bytes(), CapturedAt: time.Unix(100, 0)}
	}
	sources := []device.ImageSource{pngSource(img)}
	for _, offset := range []int{12, 16} {
		for _, format := range []uint32{1, 2} {
			raw := make([]byte, offset+len(img.Pix))
			binary.LittleEndian.PutUint32(raw, uint32(d.Width))
			binary.LittleEndian.PutUint32(raw[4:], uint32(d.Height))
			binary.LittleEndian.PutUint32(raw[8:], format)
			copy(raw[offset:], img.Pix)
			if format == 2 {
				for i := offset + 3; i < len(raw); i += 4 {
					raw[i] = 0
				}
			}
			sources = append(sources, device.ImageSource{Data: raw, CapturedAt: sources[0].CapturedAt})
		}
	}
	for _, r := range []image.Rectangle{img.Bounds(), image.Rect(136, 88, 137, 89), image.Rect(13, 3, 42, 89), image.Rect(75, 37, 137, 54), image.Rect(0, 8, 1, 80)} {
		crop := protocol.Bounds{Left: r.Min.X, Top: r.Min.Y, Right: r.Max.X, Bottom: r.Max.Y}
		ref := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		for y := range r.Dy() {
			for x := range r.Dx() {
				ref.Set(x, y, img.At(x+r.Min.X, y+r.Min.Y))
			}
		}
		for _, limit := range []int{1024, 17} {
			policy := Policy{MaxLongSide: limit}
			reference, expected, err := Encode(pngSource(ref), device.Display{Width: r.Dx(), Height: r.Dy()}, policy)
			if err != nil || reference.Crop != nil {
				t.Fatal(err)
			}
			for i, source := range sources {
				m, data, err := EncodeCrop(source, d, crop, policy)
				if err != nil || m.Crop == nil || *m.Crop != crop || m.Width != reference.Width || m.Height != reference.Height || !bytes.Equal(expected, data) {
					t.Fatalf("crop %v source %d edge %d: %v", crop, i, limit, err)
				}
			}
		}
	}
	b := protocol.Bounds{Right: 1, Bottom: 1}
	for _, bad := range []protocol.Bounds{{Left: -1, Right: 2, Bottom: 2}, {Bottom: 1}, {Right: 138, Bottom: 2}, {Right: 1, Bottom: 90}, {Left: 2, Right: 1, Bottom: 1}} {
		if _, _, err := EncodeCrop(sources[0], d, bad, Policy{}); !errors.Is(err, ErrGeometry) {
			t.Error(bad, err)
		}
	}
	if _, _, err := EncodeCrop(sources[0], device.Display{Width: 1, Height: 1}, b, Policy{}); !errors.Is(err, ErrGeometry) {
		t.Error(err)
	}
	if _, _, err := EncodeCrop(sources[1], d, b, Policy{MaxBytes: 1}); !errors.Is(err, ErrTooLarge) {
		t.Error(err)
	}
	truncated := sources[1]
	truncated.Data = truncated.Data[:len(truncated.Data)-1]
	if _, _, err := EncodeCrop(truncated, d, b, Policy{}); !errors.Is(err, ErrInvalidSource) {
		t.Error(err)
	}
}
