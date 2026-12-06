package imaging_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
)

const (
	rawFormatRGBA = 1
	rawFormatRGBX = 2
)

func TestValidateSource(t *testing.T) {
	validRawRGBA12 := rawFrame(t, 4, 3, rawFormatRGBA, 12, solidPixels(4, 3, color.RGBA{1, 2, 3, 4}))
	validRawRGBA16 := rawFrame(t, 4, 3, rawFormatRGBA, 16, solidPixels(4, 3, color.RGBA{1, 2, 3, 4}))
	validRawRGBX16 := rawFrame(t, 4, 3, rawFormatRGBX, 16, solidPixels(4, 3, color.RGBA{1, 2, 3, 9}))

	tests := []struct {
		name string
		data []byte
		want error
	}{
		{name: "png source", data: pngBytes(t, 8, 8)},
		{name: "bare png signature only", data: []byte("\x89PNG\r\n\x1a\n")},
		{name: "png header with oversized pixels is not decoded", data: pngHeader(5000, 4000)},
		{name: "raw rgba 12 byte header", data: validRawRGBA12},
		{name: "raw rgba 16 byte header", data: validRawRGBA16},
		{name: "raw rgbx 16 byte header", data: validRawRGBX16},
		{name: "empty", data: nil, want: imaging.ErrInvalidSource},
		{name: "short non png", data: []byte("not-a-frame"), want: imaging.ErrInvalidSource},
		{name: "raw unknown format", data: rawFrame(t, 4, 3, 5, 12, solidPixels(4, 3, color.RGBA{})), want: imaging.ErrInvalidSource},
		{name: "raw zero width", data: rawFrame(t, 0, 3, rawFormatRGBA, 12, nil), want: imaging.ErrInvalidSource},
		{name: "raw zero height", data: rawFrame(t, 4, 0, rawFormatRGBA, 12, nil), want: imaging.ErrInvalidSource},
		{name: "raw truncated payload", data: validRawRGBA12[:len(validRawRGBA12)-1], want: imaging.ErrInvalidSource},
		{name: "raw extra payload", data: append(append([]byte(nil), validRawRGBA12...), 0), want: imaging.ErrInvalidSource},
		{name: "raw header claims oversized pixels", data: func() []byte {
			buf := make([]byte, 12)
			binary.LittleEndian.PutUint32(buf[0:4], 4096)
			binary.LittleEndian.PutUint32(buf[4:8], 4096)
			binary.LittleEndian.PutUint32(buf[8:12], rawFormatRGBA)
			return buf
		}(), want: imaging.ErrTooLarge},
		{name: "raw width at int32 max does not overflow", data: func() []byte {
			buf := make([]byte, 12)
			binary.LittleEndian.PutUint32(buf[0:4], 0x7fffffff)
			binary.LittleEndian.PutUint32(buf[4:8], 1)
			binary.LittleEndian.PutUint32(buf[8:12], rawFormatRGBA)
			return buf
		}(), want: imaging.ErrTooLarge},
		{name: "raw maximum unsigned dimensions do not overflow", data: func() []byte {
			buf := make([]byte, 12)
			binary.LittleEndian.PutUint32(buf[0:4], 0xffffffff)
			binary.LittleEndian.PutUint32(buf[4:8], 0xffffffff)
			binary.LittleEndian.PutUint32(buf[8:12], rawFormatRGBA)
			return buf
		}(), want: imaging.ErrTooLarge},
		{name: "source bytes above limit", data: make([]byte, imaging.MaxSourceBytes+1), want: imaging.ErrTooLarge},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := imaging.ValidateSource(tc.data)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("ValidateSource = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("ValidateSource = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestEncodeRawMatchesPNG(t *testing.T) {
	const width, height = 64, 48
	img := gradientRGBA(width, height)
	pngData := pngFromImage(t, img)
	display := device.Display{Width: width, Height: height}
	policy := imaging.Policy{Quality: 90}

	pngOut, pngW, pngH := encodeSource(t, pngData, display, policy)
	if pngW != width || pngH != height {
		t.Fatalf("png output = %dx%d, want %dx%d", pngW, pngH, width, height)
	}

	rgbxPixels := append([]byte(nil), img.Pix...)
	for i := 3; i < len(rgbxPixels); i += 4 {
		rgbxPixels[i] = 0 // RGBX padding must never be trusted as alpha
	}

	cases := []struct {
		name string
		data []byte
	}{
		{name: "raw rgba 12 byte header", data: rawFrame(t, width, height, rawFormatRGBA, 12, img.Pix)},
		{name: "raw rgba 16 byte header", data: rawFrame(t, width, height, rawFormatRGBA, 16, img.Pix)},
		{name: "raw rgbx forces opaque alpha", data: rawFrame(t, width, height, rawFormatRGBX, 16, rgbxPixels)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, gotW, gotH := encodeSource(t, tc.data, display, policy)
			if gotW != pngW || gotH != pngH {
				t.Fatalf("output size = %dx%d, want %dx%d", gotW, gotH, pngW, pngH)
			}
			if !bytes.Equal(out, pngOut) {
				t.Fatalf("raw and png encodes differ (%d vs %d bytes)", len(out), len(pngOut))
			}
		})
	}
}

// TestEncodePreservesPNGAlpha pins that PNG alpha is decoded through the
// generic conversion: translucent PNG pixels are premultiplied exactly like a
// raw RGBA frame carrying the same premultiplied bytes, and alpha is not
// silently forced opaque.
func TestEncodePreservesPNGAlpha(t *testing.T) {
	const width, height = 16, 12
	nrgba := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			offset := nrgba.PixOffset(x, y)
			nrgba.Pix[offset+0] = 200
			nrgba.Pix[offset+1] = 100
			nrgba.Pix[offset+2] = 50
			nrgba.Pix[offset+3] = 128
		}
	}
	expected := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(expected, expected.Bounds(), nrgba, image.Point{}, draw.Src)
	if expected.Pix[3] != 128 {
		t.Fatalf("premultiplied alpha = %d, want 128", expected.Pix[3])
	}
	if expected.Pix[0] >= 200 {
		t.Fatalf("premultiplied red = %d, want < 200", expected.Pix[0])
	}

	display := device.Display{Width: width, Height: height}
	policy := imaging.Policy{Quality: 90}
	pngOut, _, _ := encodeSource(t, pngFromImage(t, nrgba), display, policy)
	rawOut, _, _ := encodeSource(t, rawFrame(t, width, height, rawFormatRGBA, 16, expected.Pix), display, policy)
	if !bytes.Equal(pngOut, rawOut) {
		t.Fatal("translucent PNG did not preserve premultiplied alpha semantics")
	}
}

func TestEncodeRejectsUnknownRawFormat(t *testing.T) {
	data := rawFrame(t, 4, 4, 5, 12, solidPixels(4, 4, color.RGBA{1, 2, 3, 4}))
	meta, out, err := imaging.Encode(device.ImageSource{Data: data, CapturedAt: capturedAt},
		device.Display{Width: 4, Height: 4}, imaging.Policy{})
	if !errors.Is(err, imaging.ErrInvalidSource) {
		t.Fatalf("Encode = (%v, %d bytes, %v), want ErrInvalidSource", meta, len(out), err)
	}
}

func TestDecodeCellRawAndPNGAgree(t *testing.T) {
	const width, height = 1080, 2400
	c := color.RGBA{R: 30, G: 60, B: 90, A: 0xff}
	pixels := solidPixels(width, height, c)
	raw := rawFrame(t, width, height, rawFormatRGBA, 16, pixels)
	pngData := pngFromImage(t, solidRGBA(width, height, c))

	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048, Quality: 80, MaxBytes: 2 << 20})
	source := imaging.Geometry{Width: width, Height: height}
	grid, err := encoder.PlanContactSheet(source, 6)
	if err != nil {
		t.Fatalf("PlanContactSheet: %v", err)
	}
	if grid.Cols != 3 || grid.Rows != 2 || grid.CellWidth != 460 || grid.CellHeight != 1022 {
		t.Fatalf("grid = %+v, want 3x2 cells 460x1022", grid)
	}

	rawCell, err := encoder.DecodeCell(raw, source, grid)
	if err != nil {
		t.Fatalf("DecodeCell(raw): %v", err)
	}
	pngCell, err := encoder.DecodeCell(pngData, source, grid)
	if err != nil {
		t.Fatalf("DecodeCell(png): %v", err)
	}
	if rawCell.Bounds().Dx() != grid.CellWidth || rawCell.Bounds().Dy() != grid.CellHeight {
		t.Fatalf("raw cell = %v, want %dx%d", rawCell.Bounds(), grid.CellWidth, grid.CellHeight)
	}
	if !bytes.Equal(rawCell.Pix, pngCell.Pix) {
		t.Fatal("raw and png cells differ")
	}
	for i := 0; i < len(rawCell.Pix); i += 4 {
		if rawCell.Pix[i+0] != c.R || rawCell.Pix[i+1] != c.G || rawCell.Pix[i+2] != c.B || rawCell.Pix[i+3] != 0xff {
			t.Fatalf("cell pixel %d = %v, want %v", i/4, rawCell.Pix[i:i+4], c)
		}
	}
}

func TestDecodeCellForcesRGBXOpaque(t *testing.T) {
	const width, height = 64, 48
	pixels := solidPixels(width, height, color.RGBA{R: 10, G: 20, B: 30, A: 0})
	raw := rawFrame(t, width, height, rawFormatRGBX, 12, pixels)
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048})
	source := imaging.Geometry{Width: width, Height: height}
	grid := imaging.Grid{Cols: 1, Rows: 1, CellWidth: width / 2, CellHeight: height / 2}
	cell, err := encoder.DecodeCell(raw, source, grid)
	if err != nil {
		t.Fatalf("DecodeCell: %v", err)
	}
	for i := 3; i < len(cell.Pix); i += 4 {
		if cell.Pix[i] != 0xff {
			t.Fatalf("RGBX cell alpha at %d = 0x%02x, want 0xff", i/4, cell.Pix[i])
		}
	}
}

func TestDecodeCellErrors(t *testing.T) {
	const width, height = 64, 48
	raw := rawFrame(t, width, height, rawFormatRGBA, 12, solidPixels(width, height, color.RGBA{1, 2, 3, 0xff}))
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048})
	source := imaging.Geometry{Width: width, Height: height}

	tests := []struct {
		name     string
		data     []byte
		expected imaging.Geometry
		grid     imaging.Grid
		want     error
	}{
		{name: "geometry mismatch", data: raw, expected: imaging.Geometry{Width: 32, Height: 48},
			grid: imaging.Grid{CellWidth: 16, CellHeight: 12}, want: imaging.ErrGeometry},
		{name: "invalid expected", data: raw, expected: imaging.Geometry{},
			grid: imaging.Grid{CellWidth: 16, CellHeight: 12}, want: imaging.ErrGeometry},
		{name: "invalid grid", data: raw, expected: source,
			grid: imaging.Grid{CellWidth: 0, CellHeight: 12}, want: imaging.ErrGeometry},
		{name: "grid larger than source", data: raw, expected: source,
			grid: imaging.Grid{CellWidth: width + 1, CellHeight: height}, want: imaging.ErrGeometry},
		{name: "invalid source", data: []byte("nope"), expected: source,
			grid: imaging.Grid{CellWidth: 16, CellHeight: 12}, want: imaging.ErrInvalidSource},
		{name: "oversized source", data: make([]byte, imaging.MaxSourceBytes+1), expected: source,
			grid: imaging.Grid{CellWidth: 16, CellHeight: 12}, want: imaging.ErrTooLarge},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cell, err := encoder.DecodeCell(tc.data, tc.expected, tc.grid)
			if !errors.Is(err, tc.want) {
				t.Fatalf("DecodeCell = (%v, %v), want %v", cell, err, tc.want)
			}
			if cell != nil {
				t.Fatalf("DecodeCell returned %v with %v", cell.Bounds(), err)
			}
		})
	}
}

// rawFrame assembles one raw screencap frame with a 12 or 16 byte header.
func rawFrame(t *testing.T, width, height int, format uint32, header int, pix []byte) []byte {
	t.Helper()
	if header != 12 && header != 16 {
		t.Fatalf("invalid raw header size %d", header)
	}
	if width != 0 && height != 0 && len(pix) != width*height*4 {
		t.Fatalf("pixel buffer = %d bytes, want %d", len(pix), width*height*4)
	}
	buf := make([]byte, header+len(pix))
	binary.LittleEndian.PutUint32(buf[0:4], uint32(width))
	binary.LittleEndian.PutUint32(buf[4:8], uint32(height))
	binary.LittleEndian.PutUint32(buf[8:12], format)
	copy(buf[header:], pix)
	return buf
}

func solidPixels(width, height int, c color.RGBA) []byte {
	pix := make([]byte, width*height*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i+0] = c.R
		pix[i+1] = c.G
		pix[i+2] = c.B
		pix[i+3] = c.A
	}
	return pix
}

func solidRGBA(width, height int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			offset := img.PixOffset(x, y)
			img.Pix[offset+0] = c.R
			img.Pix[offset+1] = c.G
			img.Pix[offset+2] = c.B
			img.Pix[offset+3] = c.A
		}
	}
	return img
}

func gradientRGBA(width, height int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			offset := img.PixOffset(x, y)
			img.Pix[offset+0] = ramp(x, width)
			img.Pix[offset+1] = ramp(y, height)
			img.Pix[offset+2] = 96
			img.Pix[offset+3] = 0xff
		}
	}
	return img
}

func pngFromImage(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test PNG: %v", err)
	}
	return buf.Bytes()
}

func encodeSource(t *testing.T, data []byte, display device.Display, policy imaging.Policy) ([]byte, int, int) {
	t.Helper()
	meta, out, err := imaging.Encode(device.ImageSource{Data: data, CapturedAt: capturedAt}, display, policy)
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	if meta == nil || len(out) == 0 {
		t.Fatalf("Encode returned meta=%v data=%d bytes", meta, len(out))
	}
	return out, meta.Width, meta.Height
}
