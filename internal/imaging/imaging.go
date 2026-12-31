// Package imaging provides pure image post-processing with no device I/O and
// no publication.
package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// MediaTypeJPEG is the media type carried with every encoded image.
const MediaTypeJPEG = "image/jpeg"

var (
	// ErrInvalidSource reports that the source bytes are neither one decodable
	// PNG nor one complete raw screencap frame.
	ErrInvalidSource = errors.New("image source is not a valid PNG or raw screencap frame")
	// ErrGeometry reports that the decoded source does not match the target
	// display geometry.
	ErrGeometry = errors.New("image source does not match the target display geometry")
	// ErrTooLarge reports that the source or the encoded output exceeds its
	// budget.
	ErrTooLarge = errors.New("image exceeds the output budget")
	// ErrOutputTooLarge reports specifically that the encoded JPEG output
	// exceeded policy.MaxBytes (as opposed to source size/pixel limits). It
	// wraps ErrTooLarge so existing errors.Is(err, ErrTooLarge) checks hold.
	ErrOutputTooLarge = fmt.Errorf("%w: encoded output bytes", ErrTooLarge)
	// ErrFrameCount reports a contact-sheet frame count outside
	// [MinContactSheetFrames, MaxContactSheetFrames].
	ErrFrameCount = errors.New("frame count is outside the contact-sheet range")
)

const (
	defaultMaxLongSide = 1024
	defaultQuality     = 80
	defaultMaxBytes    = 512 * 1024

	// MaxSourceBytes is the hard byte budget of one image source. It bounds both
	// PNG sources and raw screencap frames (12/16 byte header plus pixels).
	MaxSourceBytes = 24 << 20
	// MaxSourcePixels caps the decoded pixel count, including compressed PNG.
	// For raw frames MaxSourceBytes imposes a lower limit.
	MaxSourcePixels = 16_000_000

	// MinContactSheetFrames and MaxContactSheetFrames bound one contact sheet.
	MinContactSheetFrames = 2
	MaxContactSheetFrames = 12
)

// Raw screencap header constants. Pixel data starts after the header, which is
// 12 bytes on older Android releases and 16 bytes since Android 8 (an extra
// colorspace word).
const (
	rawFormatRGBA8888 = 1 // RGBA_8888: the fourth byte is alpha
	rawFormatRGBX8888 = 2 // RGBX_8888: the fourth byte is padding, never alpha
	rawHeaderLegacy   = 12
	rawHeaderColor    = 16
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// Policy bounds the single JPEG output produced by Encode. A zero field selects
// that field's default.
type Policy struct {
	MaxLongSide int // longest output edge in pixels
	Quality     int // JPEG quality 1..100
	MaxBytes    int // encoded byte budget
}

// ValidateSource performs the header-only source check shared with the android
// layer. A PNG is accepted on its eight-byte signature and the byte budget
// alone, without decoding. A raw screencap frame is checked structurally:
// width, height, pixel budget, pixel format, exact byte length and one of the
// two header sizes. It never copies or decodes pixel data.
func ValidateSource(data []byte) error {
	if len(data) > MaxSourceBytes {
		return ErrTooLarge
	}
	if len(data) == 0 {
		return ErrInvalidSource
	}
	if isPNG(data) {
		return nil
	}
	_, err := parseRawHeader(data)
	return err
}

// Encode turns one device image source into the single bounded JPEG output.
// It validates the source geometry against display (same orientation, exact
// pixel size), scales proportionally down exactly once (never upscales), and
// encodes one JPEG. It accepts both PNG and raw RGBA_8888/RGBX_8888 screencap
// frames. PNG colour and alpha semantics are preserved through a regular
// decode; RGBX_8888 alpha bytes are always replaced with 0xff. The returned
// metadata has CapturedAt from source (RFC3339) along with the actual output
// width/height, MediaType=MediaTypeJPEG and no Base64; the engine replaces
// CapturedAt with the public phone-offset rendering and owns the transport
// carrier. Rotation is not applied: the source must already be in
// the display orientation.
func Encode(source device.ImageSource, display device.Display, policy Policy) (*protocol.ImageMeta, []byte, error) {
	return encodeFrame(source, display, nil, policy)
}

// EncodeCrop verifies the entire source, then borrows only the requested
// rectangle for sampling. Even a screen-sized selection is an explicit crop.
func EncodeCrop(source device.ImageSource, display device.Display, crop protocol.Bounds, policy Policy) (*protocol.ImageMeta, []byte, error) {
	return encodeFrame(source, display, &crop, policy)
}

func encodeFrame(source device.ImageSource, display device.Display, crop *protocol.Bounds, policy Policy) (*protocol.ImageMeta, []byte, error) {
	policy, err := normalizePolicy(policy)
	if err != nil {
		return nil, nil, err
	}
	if len(source.Data) == 0 {
		return nil, nil, ErrInvalidSource
	}
	if len(source.Data) > MaxSourceBytes {
		return nil, nil, ErrTooLarge
	}
	if source.CapturedAt.IsZero() {
		return nil, nil, ErrInvalidSource
	}

	decoded, err := decodeSource(source.Data)
	if err != nil {
		return nil, nil, err
	}
	if display.Width <= 0 || display.Height <= 0 {
		return nil, nil, ErrGeometry
	}
	if decoded.width != display.Width || decoded.height != display.Height {
		return nil, nil, ErrGeometry
	}

	if crop != nil {
		if !crop.InScreen(decoded.width, decoded.height) {
			return nil, nil, ErrGeometry
		}
		// The validated source pixel budget bounds both products. Preserve
		// stride, including at the right and bottom edges of a narrow slice.
		start := int64(crop.Top)*int64(decoded.stride) + 4*int64(crop.Left)
		end := int64(crop.Bottom-1)*int64(decoded.stride) + 4*int64(crop.Right)
		if start < 0 || end <= start || end > int64(len(decoded.pix)) {
			return nil, nil, ErrInvalidSource
		}
		decoded.pix = decoded.pix[start:end:end]
		decoded.width, decoded.height = crop.Width(), crop.Height()
	}
	dstW, dstH := outputSize(decoded.width, decoded.height, policy.MaxLongSide)
	var out *image.RGBA
	if dstW == decoded.width && dstH == decoded.height {
		out = decoded.toRGBA()
	} else {
		out = boxResampleSource(decoded, dstW, dstH)
	}

	data, err := encodeJPEG(out, policy)
	if err != nil {
		return nil, nil, err
	}

	meta := &protocol.ImageMeta{
		CapturedAt: source.CapturedAt.UTC().Format(time.RFC3339),
		Width:      dstW,
		Height:     dstH,
		MediaType:  MediaTypeJPEG,
		Crop:       crop,
	}
	return meta, data, nil
}

// normalizePolicy applies zero-value defaults and rejects negative values.
func normalizePolicy(policy Policy) (Policy, error) {
	if policy.MaxLongSide < 0 || policy.Quality < 0 || policy.MaxBytes < 0 {
		return Policy{}, errors.New("imaging: policy values must not be negative")
	}
	if policy.MaxLongSide == 0 {
		policy.MaxLongSide = defaultMaxLongSide
	}
	if policy.Quality == 0 {
		policy.Quality = defaultQuality
	}
	if policy.MaxBytes == 0 {
		policy.MaxBytes = defaultMaxBytes
	}
	if policy.Quality < 1 {
		policy.Quality = 1
	}
	if policy.Quality > 100 {
		policy.Quality = 100
	}
	return policy, nil
}

// SnapSize returns the wire dimensions of a single screen or crop.
func SnapSize(width, height int) (int, int) {
	return outputSize(width, height, defaultMaxLongSide)
}

// outputSize returns the proportional destination size. The source is never
// upscaled and both destination edges stay at least one pixel.
func outputSize(width, height, maxLongSide int) (int, int) {
	longSide := max(width, height)
	scale := 1.0
	if longSide > maxLongSide {
		scale = float64(maxLongSide) / float64(longSide)
	}
	dstW := max(1, int(math.Round(float64(width)*scale)))
	dstH := max(1, int(math.Round(float64(height)*scale)))
	if max(dstW, dstH) > maxLongSide {
		if dstW >= dstH {
			dstW = maxLongSide
			dstH = max(1, int(math.Round(float64(height)*float64(maxLongSide)/float64(width))))
		} else {
			dstH = maxLongSide
			dstW = max(1, int(math.Round(float64(width)*float64(maxLongSide)/float64(height))))
		}
	}
	return dstW, dstH
}

// isPNG reports whether data carries the eight-byte PNG signature.
func isPNG(data []byte) bool {
	return len(data) >= len(pngSignature) && bytes.Equal(data[:len(pngSignature)], pngSignature)
}

// rawHeader is the validated structure of a raw screencap frame.
type rawHeader struct {
	width  int
	height int
	offset int  // start of pixel data (12 or 16)
	opaque bool // RGBX_8888: ignore stored alpha, emit 0xff
}

// parseRawHeader validates a raw screencap frame header and its exact total
// length. It never reads pixel data beyond the length check.
func parseRawHeader(data []byte) (rawHeader, error) {
	if len(data) < rawHeaderLegacy {
		return rawHeader{}, ErrInvalidSource
	}
	width := uint64(binary.LittleEndian.Uint32(data[0:4]))
	height := uint64(binary.LittleEndian.Uint32(data[4:8]))
	format := binary.LittleEndian.Uint32(data[8:12])
	if width == 0 || height == 0 {
		return rawHeader{}, ErrInvalidSource
	}

	var opaque bool
	switch format {
	case rawFormatRGBA8888:
	case rawFormatRGBX8888:
		opaque = true
	default:
		return rawHeader{}, ErrInvalidSource
	}

	if width*height > MaxSourcePixels {
		return rawHeader{}, ErrTooLarge
	}

	payload := width * height * 4
	total := uint64(len(data))
	switch {
	case total == uint64(rawHeaderLegacy)+payload:
		return rawHeader{width: int(width), height: int(height), offset: rawHeaderLegacy, opaque: opaque}, nil
	case total == uint64(rawHeaderColor)+payload:
		return rawHeader{width: int(width), height: int(height), offset: rawHeaderColor, opaque: opaque}, nil
	default:
		return rawHeader{}, ErrInvalidSource
	}
}

// sourceImage is one decoded source ready for direct slice resampling. Raw
// frames borrow the caller's pixel buffer; PNG sources own a freshly decoded
// RGBA image. Either way pixels are premultiplied RGBA bytes with a 4-byte
// stride per pixel.
type sourceImage struct {
	pix    []byte
	stride int
	width  int
	height int
	opaque bool // RGBX_8888: alpha is padding and must be emitted as 0xff
}

// decodeSource decodes one PNG or raw screencap frame under the shared byte and
// pixel budgets.
func decodeSource(data []byte) (sourceImage, error) {
	if len(data) == 0 {
		return sourceImage{}, ErrInvalidSource
	}
	if len(data) > MaxSourceBytes {
		return sourceImage{}, ErrTooLarge
	}
	if isPNG(data) {
		return decodePNGSource(data)
	}
	header, err := parseRawHeader(data)
	if err != nil {
		return sourceImage{}, err
	}
	return sourceImage{
		pix:    data[header.offset:],
		stride: header.width * 4,
		width:  header.width,
		height: header.height,
		opaque: header.opaque,
	}, nil
}

// decodePNGSource decodes a PNG through the generic image path so every colour
// model and alpha mode ends up as premultiplied RGBA, matching the previous
// At().RGBA() semantics.
func decodePNGSource(data []byte) (sourceImage, error) {
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return sourceImage{}, ErrInvalidSource
	}
	if config.Width <= 0 || config.Height <= 0 {
		return sourceImage{}, ErrInvalidSource
	}
	if int64(config.Width)*int64(config.Height) > MaxSourcePixels {
		return sourceImage{}, ErrTooLarge
	}

	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return sourceImage{}, ErrInvalidSource
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return sourceImage{}, ErrInvalidSource
	}
	if width != config.Width || height != config.Height {
		return sourceImage{}, ErrInvalidSource
	}
	if int64(width)*int64(height) > MaxSourcePixels {
		return sourceImage{}, ErrTooLarge
	}

	rgba := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(rgba, rgba.Bounds(), img, bounds.Min, draw.Src)
	return sourceImage{
		pix:    rgba.Pix,
		stride: rgba.Stride,
		width:  width,
		height: height,
	}, nil
}

// toRGBA returns a full-size RGBA copy, forcing opaque alpha for RGBX sources.
func (src sourceImage) toRGBA() *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, src.width, src.height))
	for y := 0; y < src.height; y++ {
		srcRow := src.pix[y*src.stride : y*src.stride+src.width*4]
		dstRow := dst.Pix[y*dst.Stride : y*dst.Stride+src.width*4]
		copy(dstRow, srcRow)
		if src.opaque {
			for x := 0; x < src.width; x++ {
				dstRow[x*4+3] = 0xff
			}
		}
	}
	return dst
}

// boxResampleSource averages each destination pixel's source rectangle by
// reading the source bytes directly. It is deterministic integer arithmetic and
// allocates only the destination image and two small boundary tables per axis.
func boxResampleSource(src sourceImage, dstW, dstH int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))

	x0 := make([]int, dstW)
	x1 := make([]int, dstW)
	for x := 0; x < dstW; x++ {
		start := int(int64(x) * int64(src.width) / int64(dstW))
		end := int(int64(x+1) * int64(src.width) / int64(dstW))
		if end <= start {
			end = start + 1
		}
		x0[x], x1[x] = start, end
	}
	y0 := make([]int, dstH)
	y1 := make([]int, dstH)
	for y := 0; y < dstH; y++ {
		start := int(int64(y) * int64(src.height) / int64(dstH))
		end := int(int64(y+1) * int64(src.height) / int64(dstH))
		if end <= start {
			end = start + 1
		}
		y0[y], y1[y] = start, end
	}

	for y := 0; y < dstH; y++ {
		row := dst.Pix[y*dst.Stride : y*dst.Stride+dstW*4]
		for x := 0; x < dstW; x++ {
			var sumR, sumG, sumB, sumA uint64
			for sy := y0[y]; sy < y1[y]; sy++ {
				base := sy * src.stride
				for sx := x0[x]; sx < x1[x]; sx++ {
					off := base + sx*4
					sumR += uint64(src.pix[off+0])
					sumG += uint64(src.pix[off+1])
					sumB += uint64(src.pix[off+2])
					if !src.opaque {
						sumA += uint64(src.pix[off+3])
					}
				}
			}
			count := uint64((x1[x] - x0[x]) * (y1[y] - y0[y]))
			offset := x * 4
			row[offset+0] = uint8(sumR / count)
			row[offset+1] = uint8(sumG / count)
			row[offset+2] = uint8(sumB / count)
			if src.opaque {
				row[offset+3] = 0xff
			} else {
				row[offset+3] = uint8(sumA / count)
			}
		}
	}
	return dst
}

// encodeJPEG performs the single bounded JPEG encode shared by single images
// and contact sheets.
func encodeJPEG(img image.Image, policy Policy) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: policy.Quality}); err != nil {
		return nil, fmt.Errorf("imaging: encode JPEG: %w", err)
	}
	if buf.Len() > policy.MaxBytes {
		return nil, ErrOutputTooLarge
	}
	data := make([]byte, buf.Len())
	copy(data, buf.Bytes())
	return data, nil
}
