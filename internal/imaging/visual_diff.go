package imaging

import (
	"encoding/binary"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// DecodeVisual binds the untrusted MUVS frame to the authenticated request.
// Generation, rotation and SFID come from the guarded round, not the pixels.
func DecodeVisual(q device.VisualRequest, b []byte) (device.VisualSample, error) {
	var empty device.VisualSample
	if !q.Valid() || len(b) < 28 || string(b[:4]) != "MUVS" || b[4] != 1 || b[6] > 2 || b[7] != 0 {
		return empty, ErrInvalidSource
	}
	le := binary.LittleEndian
	if le.Uint32(b[16:]) != uint32(q.Display.Width) || le.Uint32(b[20:]) != uint32(q.Display.Height) {
		return empty, ErrInvalidSource
	}
	s := device.VisualSample{
		Display: q.Display, Frame: le.Uint64(b[8:]), SameFrame: b[6] == 1, NoFrame: b[6] == 2,
		Width: int(le.Uint16(b[24:])), Height: int(le.Uint16(b[26:])), RGB: b[28:],
	}
	switch b[5] {
	case 1:
		s.Track = device.VisualRenderer
	case 2:
		s.Track = device.VisualScreencap
	default:
		return empty, ErrInvalidSource
	}
	if !ValidVisual(q, s) {
		return empty, ErrInvalidSource
	}
	return s, nil
}

// ValidVisual checks both decoded frames and samples supplied to the engine.
func ValidVisual(q device.VisualRequest, s device.VisualSample) bool {
	if !q.Valid() || q.Display != s.Display || (q.Track != device.VisualAuto && q.Track != s.Track) {
		return false
	}
	w, h := outputSize(q.Display.Width, q.Display.Height, q.Max)
	if s.Width != w || s.Height != h {
		return false
	}
	if s.NoFrame {
		return q.Track == device.VisualAuto && s.Track == device.VisualRenderer &&
			s.Display.ID > 0 && s.Display.Generation != "" &&
			s.Display.Rotation >= 0 && s.Display.Rotation <= 3 &&
			s.Frame == 0 && !s.SameFrame && len(s.RGB) == 0
	}
	switch s.Track {
	case device.VisualRenderer:
		if s.Display.ID <= 0 || s.Display.Generation == "" ||
			s.Display.Rotation < 0 || s.Display.Rotation > 3 ||
			s.Frame == 0 || s.Frame < q.Since {
			return false
		}
		if s.SameFrame {
			return q.Since == s.Frame && len(s.RGB) == 0
		}
	case device.VisualScreencap:
		if s.SameFrame || s.Frame != 0 {
			return false
		}
	default:
		return false
	}
	return len(s.RGB) == 3*w*h
}

// VisualFromSource uses the same half-open integer boxes as screenshot_thumb.
// Never compare a lossy JPEG or an image with an ambiguous raw header.
func VisualFromSource(q device.VisualRequest, source device.ImageSource) (device.VisualSample, error) {
	h, err := parseRawHeader(source.Data)
	if err != nil || !q.Valid() || q.Track != device.VisualScreencap || h.offset != rawHeaderColor || h.width != q.Display.Width || h.height != q.Display.Height {
		return device.VisualSample{}, ErrInvalidSource
	}
	src, err := decodeSource(source.Data)
	if err != nil {
		return device.VisualSample{}, err
	}
	w, ht := outputSize(h.width, h.height, q.Max)
	rgba := boxResampleSource(src, w, ht)
	rgb := make([]byte, w*ht*3)
	for i := 0; i < w*ht; i++ {
		copy(rgb[i*3:i*3+3], rgba.Pix[i*4:i*4+3])
	}
	return device.VisualSample{Display: q.Display, Track: q.Track, Width: w, Height: ht, RGB: rgb}, nil
}

// VisualChange compares two validated samples. The second result flags a
// double-black guard for bounded diagnostics, including renderer same-frame.
func VisualChange(a, b device.VisualSample) (string, bool) {
	if a.Display != b.Display || a.Track != b.Track || a.Width != b.Width || a.Height != b.Height ||
		a.NoFrame || b.NoFrame || a.SameFrame || a.Width <= 0 || a.Height <= 0 || a.Width > 256 || a.Height > 256 ||
		len(a.RGB) != 3*a.Width*a.Height {
		return protocol.VisualChangeUnknown, false
	}
	if b.SameFrame {
		if a.Track != device.VisualRenderer || a.Frame == 0 || a.Frame != b.Frame || len(b.RGB) != 0 {
			return protocol.VisualChangeUnknown, false
		}
		b.RGB = a.RGB
	}
	if len(b.RGB) != len(a.RGB) {
		return protocol.VisualChangeUnknown, false
	}
	var score, blackA, blackB int64
	n := int64(a.Width * a.Height)
	for i := 0; i < len(a.RGB); i += 3 {
		x, y := a.RGB[i:i+3], b.RGB[i:i+3]
		if max(x[0], x[1], x[2]) <= 2 {
			blackA++
		}
		if max(y[0], y[1], y[2]) <= 2 {
			blackB++
		}
		d := max(channelDiff(x[0], y[0]), channelDiff(x[1], y[1]), channelDiff(x[2], y[2]))
		score += int64(min(22, max(0, d-10)))
	}
	switch {
	case min(blackA, blackB)*200 >= 199*n:
		return protocol.VisualChangeUnknown, true
	case score*250 < 22*n:
		return protocol.VisualChangeUnchanged, false
	case score*10 < 22*n:
		return protocol.VisualChangeMinor, false
	default:
		return protocol.VisualChangeMajor, false
	}
}

func channelDiff(a, b byte) int { return int(max(a, b) - min(a, b)) }
