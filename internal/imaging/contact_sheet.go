package imaging

import (
	"image"
	"image/color"
	"math"
	"strconv"
)

const (
	// contactSheetGap is the fixed 4px gutter between cells.
	contactSheetGap = 4
	// badgeScale enlarges every 5x7 font pixel into a 2x2 block.
	badgeScale = 2
)

// Geometry is one source frame pixel size.
type Geometry struct {
	Width  int
	Height int
}

// Grid is one contact-sheet layout. CellWidth and CellHeight are the pixels of
// each packed cell after planning (never upscaled) and after any second
// downscale applied by EncodeContactSheet.
type Grid struct {
	Cols       int
	Rows       int
	CellWidth  int
	CellHeight int
}

// Encoded is one bounded JPEG output and its actual pixel size.
type Encoded struct {
	Data      []byte
	Width     int
	Height    int
	MediaType string
}

// Encoder is the injectable contact-sheet planner and encoder. Options carries
// the same Policy used by Encode: MaxLongSide bounds the whole sheet,
// Quality drives the single JPEG encode and MaxBytes bounds its bytes.
type Encoder struct {
	Options Policy
}

// NewEncoder returns an encoder with the supplied options.
func NewEncoder(options Policy) *Encoder {
	return &Encoder{Options: options}
}

// optionsOrZero returns the configured options, tolerating a nil encoder.
func (e *Encoder) optionsOrZero() Policy {
	if e == nil {
		return Policy{}
	}
	return e.Options
}

// PlanContactSheet picks the grid that maximizes the proportional scale for
// frames cells of source geometry, exactly as the watch contract defines:
//
//	cols >= 1, rows >= 1, cols*rows >= frames,
//	(rows-1)*cols < frames, (cols-1)*rows < frames,
//	scale = min((maxLongSide-(cols-1)*gap)/(cols*srcW),
//	            (maxLongSide-(rows-1)*gap)/(rows*srcH))
//
// The largest unclamped scale wins; ties prefer fewer empty slots and then more
// columns. Only after the grid is chosen is the scale clamped to at most 1 so
// cells are never upscaled (small sources keep native pixels).
func (e *Encoder) PlanContactSheet(source Geometry, frames int) (Grid, error) {
	if source.Width <= 0 || source.Height <= 0 {
		return Grid{}, ErrGeometry
	}
	if frames < MinContactSheetFrames || frames > MaxContactSheetFrames {
		return Grid{}, ErrFrameCount
	}
	policy, err := normalizePolicy(e.optionsOrZero())
	if err != nil {
		return Grid{}, err
	}
	return planGrid(source, frames, policy.MaxLongSide)
}

// planGrid selects the contract grid and derives its final cell size.
func planGrid(source Geometry, frames, maxLongSide int) (Grid, error) {
	if maxLongSide < 1 {
		return Grid{}, ErrTooLarge
	}

	bestCols, bestRows := 0, 0
	bestMaxCellW, bestMaxCellH := 0, 0
	bestScale := -1.0
	bestEmpty := 0

	for cols := 1; cols <= frames; cols++ {
		rows := (frames + cols - 1) / cols
		if cols*rows < frames {
			continue
		}
		if (rows-1)*cols >= frames || (cols-1)*rows >= frames {
			continue
		}
		availableW := maxLongSide - (cols-1)*contactSheetGap
		availableH := maxLongSide - (rows-1)*contactSheetGap
		maxCellW, maxCellH := availableW/cols, availableH/rows
		if maxCellW < 1 || maxCellH < 1 {
			continue
		}
		scaleW := float64(availableW) / (float64(cols) * float64(source.Width))
		scaleH := float64(availableH) / (float64(rows) * float64(source.Height))
		scale := math.Min(scaleW, scaleH)
		empty := cols*rows - frames

		better := scale > bestScale
		if scale == bestScale {
			if empty < bestEmpty {
				better = true
			} else if empty == bestEmpty && cols > bestCols {
				better = true
			}
		}
		if !better && bestCols != 0 {
			continue
		}
		bestCols, bestRows = cols, rows
		bestMaxCellW, bestMaxCellH = maxCellW, maxCellH
		bestScale = scale
		bestEmpty = empty
	}

	if bestCols == 0 {
		return Grid{}, ErrTooLarge
	}

	// Never upscale: the contract compares the unclamped scale above, but the
	// actual cell is capped at native source pixels.
	effective := math.Min(bestScale, 1)
	cellW := clampCellSize(int(math.Round(float64(source.Width)*effective)), bestMaxCellW, source.Width)
	cellH := clampCellSize(int(math.Round(float64(source.Height)*effective)), bestMaxCellH, source.Height)
	return Grid{Cols: bestCols, Rows: bestRows, CellWidth: cellW, CellHeight: cellH}, nil
}

// clampCellSize keeps one planned cell edge positive and inside both the grid
// budget and the native source size.
func clampCellSize(value, budget, native int) int {
	if value > budget {
		value = budget
	}
	if value > native {
		value = native
	}
	if value < 1 {
		value = 1
	}
	return value
}

// DecodeCell decodes one source frame, verifies it against expected geometry
// and downsamples it to the grid cell size. Raw RGBA_8888/RGBX_8888 and PNG are
// both accepted. The grid cell must not exceed the source (never upscale). The
// raw pixel buffer is released when this call returns; only the small cell is
// kept.
func (e *Encoder) DecodeCell(data []byte, expected Geometry, grid Grid) (*image.RGBA, error) {
	if expected.Width <= 0 || expected.Height <= 0 {
		return nil, ErrGeometry
	}
	if grid.CellWidth <= 0 || grid.CellHeight <= 0 {
		return nil, ErrGeometry
	}
	decoded, err := decodeSource(data)
	if err != nil {
		return nil, err
	}
	if decoded.width != expected.Width || decoded.height != expected.Height {
		return nil, ErrGeometry
	}
	if grid.CellWidth > decoded.width || grid.CellHeight > decoded.height {
		return nil, ErrGeometry
	}
	return boxResampleSource(decoded, grid.CellWidth, grid.CellHeight), nil
}

// EncodeContactSheet packs the captured cells into one bounded JPEG contact
// sheet. The grid is recomputed for the actual cell count, so a short capture
// reflows instead of leaving holes. When the recomputed cells are at least as
// large as the captured ones the sheet packs them tightly without upscaling;
// otherwise every captured cell is downsampled once more. Cells fill row-major
// and each filled cell gets a high-contrast "#N" badge in its top-left corner.
func (e *Encoder) EncodeContactSheet(cells []*image.RGBA, source Geometry) (Encoded, Grid, error) {
	if source.Width <= 0 || source.Height <= 0 {
		return Encoded{}, Grid{}, ErrGeometry
	}
	frames := len(cells)
	if frames < MinContactSheetFrames || frames > MaxContactSheetFrames {
		return Encoded{}, Grid{}, ErrFrameCount
	}

	actualW, actualH := 0, 0
	for i, cell := range cells {
		if cell == nil {
			return Encoded{}, Grid{}, ErrInvalidSource
		}
		width, height := cell.Bounds().Dx(), cell.Bounds().Dy()
		if width <= 0 || height <= 0 {
			return Encoded{}, Grid{}, ErrGeometry
		}
		if i == 0 {
			actualW, actualH = width, height
			continue
		}
		if width != actualW || height != actualH {
			return Encoded{}, Grid{}, ErrGeometry
		}
	}

	policy, err := normalizePolicy(e.optionsOrZero())
	if err != nil {
		return Encoded{}, Grid{}, err
	}
	planned, err := planGrid(source, frames, policy.MaxLongSide)
	if err != nil {
		return Encoded{}, Grid{}, err
	}

	cellW, cellH := actualW, actualH
	if planned.CellWidth < actualW || planned.CellHeight < actualH {
		// Second downsample: stay at or below both the recomputed target and the
		// captured cell, so the sheet budget and the no-upscale rule both hold.
		cellW = min(planned.CellWidth, actualW)
		cellH = min(planned.CellHeight, actualH)
	}

	canvasW := planned.Cols*cellW + (planned.Cols-1)*contactSheetGap
	canvasH := planned.Rows*cellH + (planned.Rows-1)*contactSheetGap
	canvas := image.NewRGBA(image.Rect(0, 0, canvasW, canvasH))
	for i := 0; i < len(canvas.Pix); i += 4 {
		canvas.Pix[i+0] = 0
		canvas.Pix[i+1] = 0
		canvas.Pix[i+2] = 0
		canvas.Pix[i+3] = 0xff
	}

	for i, cell := range cells {
		col := i % planned.Cols
		row := i / planned.Cols
		x := col * (cellW + contactSheetGap)
		y := row * (cellH + contactSheetGap)
		scaled := cell
		if cell.Bounds().Dx() != cellW || cell.Bounds().Dy() != cellH {
			scaled = resizeRGBA(cell, cellW, cellH)
		}
		blitRGBA(canvas, x, y, scaled)
		cellRect := image.Rect(x, y, x+cellW, y+cellH)
		drawBadge(canvas.SubImage(cellRect).(*image.RGBA), x, y, i+1)
	}

	data, err := encodeJPEG(canvas, policy)
	if err != nil {
		return Encoded{}, Grid{}, err
	}
	return Encoded{
			Data:      data,
			Width:     canvasW,
			Height:    canvasH,
			MediaType: MediaTypeJPEG,
		},
		Grid{Cols: planned.Cols, Rows: planned.Rows, CellWidth: cellW, CellHeight: cellH},
		nil
}

// resizeRGBA downsamples one already-decoded premultiplied RGBA cell.
func resizeRGBA(src *image.RGBA, width, height int) *image.RGBA {
	bounds := src.Bounds()
	return boxResampleSource(sourceImage{
		pix:    src.Pix,
		stride: src.Stride,
		width:  bounds.Dx(),
		height: bounds.Dy(),
	}, width, height)
}

// blitRGBA copies one cell into the canvas at (x, y). Both images are
// premultiplied RGBA, so rows can be copied verbatim.
func blitRGBA(dst *image.RGBA, x, y int, src *image.RGBA) {
	width := src.Bounds().Dx()
	height := src.Bounds().Dy()
	for row := 0; row < height; row++ {
		dstOffset := (y+row)*dst.Stride + x*4
		srcOffset := row * src.Stride
		copy(dst.Pix[dstOffset:dstOffset+width*4], src.Pix[srcOffset:srcOffset+width*4])
	}
}

// badgeFont is a dependency-free 5x7 bitmap font for the badge characters.
// Each row uses the low five bits, most significant bit leftmost.
var badgeFont = map[byte][7]uint8{
	'#': {0b01010, 0b01010, 0b11111, 0b01010, 0b11111, 0b01010, 0b01010},
	'0': {0b01110, 0b10001, 0b10011, 0b10101, 0b11001, 0b10001, 0b01110},
	'1': {0b00100, 0b01100, 0b00100, 0b00100, 0b00100, 0b00100, 0b01110},
	'2': {0b01110, 0b10001, 0b00001, 0b00010, 0b00100, 0b01000, 0b11111},
	'3': {0b11111, 0b00010, 0b00100, 0b00010, 0b00001, 0b10001, 0b01110},
	'4': {0b00010, 0b00110, 0b01010, 0b10010, 0b11111, 0b00010, 0b00010},
	'5': {0b11111, 0b10000, 0b11110, 0b00001, 0b00001, 0b10001, 0b01110},
	'6': {0b00110, 0b01000, 0b10000, 0b11110, 0b10001, 0b10001, 0b01110},
	'7': {0b11111, 0b00001, 0b00010, 0b00100, 0b01000, 0b01000, 0b01000},
	'8': {0b01110, 0b10001, 0b10001, 0b01110, 0b10001, 0b10001, 0b01110},
	'9': {0b01110, 0b10001, 0b10001, 0b01111, 0b00001, 0b00010, 0b01100},
}

// drawBadge paints "#N" on a dark strip in the top-left corner of one cell.
func drawBadge(dst *image.RGBA, x0, y0, index int) {
	label := "#" + strconv.Itoa(index)
	const (
		glyphW  = 5 * badgeScale
		glyphH  = 7 * badgeScale
		spacing = badgeScale
		padding = 2
	)
	textW := len(label)*glyphW + (len(label)-1)*spacing
	barW := textW + 2*padding
	barH := glyphH + 2*padding
	fillRect(dst, x0, y0, barW, barH, color.RGBA{R: 16, G: 16, B: 16, A: 0xff})

	for i := 0; i < len(label); i++ {
		glyph, ok := badgeFont[label[i]]
		if !ok {
			continue
		}
		gx := x0 + padding + i*(glyphW+spacing)
		gy := y0 + padding
		for row := 0; row < 7; row++ {
			bits := glyph[row]
			for col := 0; col < 5; col++ {
				if bits&(1<<uint(4-col)) == 0 {
					continue
				}
				fillRect(dst, gx+col*badgeScale, gy+row*badgeScale, badgeScale, badgeScale,
					color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff})
			}
		}
	}
}

// fillRect paints an axis-aligned rectangle, clipped to dst.
func fillRect(dst *image.RGBA, x, y, width, height int, c color.RGBA) {
	rect := image.Rect(x, y, x+width, y+height).Intersect(dst.Bounds())
	if rect.Empty() {
		return
	}
	for py := rect.Min.Y; py < rect.Max.Y; py++ {
		offset := dst.PixOffset(rect.Min.X, py)
		for px := rect.Min.X; px < rect.Max.X; px++ {
			dst.Pix[offset+0] = c.R
			dst.Pix[offset+1] = c.G
			dst.Pix[offset+2] = c.B
			dst.Pix[offset+3] = c.A
			offset += 4
		}
	}
}
