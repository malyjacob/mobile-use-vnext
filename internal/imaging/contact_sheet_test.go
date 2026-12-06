package imaging_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
)

var (
	portraitSource  = imaging.Geometry{Width: 1080, Height: 2400}
	landscapeSource = imaging.Geometry{Width: 2400, Height: 1080}
)

func TestPlanContactSheetContract(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048, Quality: 75, MaxBytes: 2 << 20})
	tests := []struct {
		name   string
		source imaging.Geometry
		frames int
		want   imaging.Grid
	}{
		{name: "portrait 2", source: portraitSource, frames: 2, want: imaging.Grid{Cols: 2, Rows: 1, CellWidth: 922, CellHeight: 2048}},
		{name: "portrait 4", source: portraitSource, frames: 4, want: imaging.Grid{Cols: 4, Rows: 1, CellWidth: 509, CellHeight: 1131}},
		{name: "portrait 6", source: portraitSource, frames: 6, want: imaging.Grid{Cols: 3, Rows: 2, CellWidth: 460, CellHeight: 1022}},
		{name: "portrait 8", source: portraitSource, frames: 8, want: imaging.Grid{Cols: 4, Rows: 2, CellWidth: 460, CellHeight: 1022}},
		{name: "portrait 9", source: portraitSource, frames: 9, want: imaging.Grid{Cols: 5, Rows: 2, CellWidth: 406, CellHeight: 903}},
		{name: "portrait 12", source: portraitSource, frames: 12, want: imaging.Grid{Cols: 6, Rows: 2, CellWidth: 338, CellHeight: 751}},
		{name: "landscape 2", source: landscapeSource, frames: 2, want: imaging.Grid{Cols: 1, Rows: 2, CellWidth: 2048, CellHeight: 922}},
		{name: "landscape 4", source: landscapeSource, frames: 4, want: imaging.Grid{Cols: 1, Rows: 4, CellWidth: 1131, CellHeight: 509}},
		{name: "landscape 6", source: landscapeSource, frames: 6, want: imaging.Grid{Cols: 2, Rows: 3, CellWidth: 1022, CellHeight: 460}},
		{name: "landscape 8", source: landscapeSource, frames: 8, want: imaging.Grid{Cols: 2, Rows: 4, CellWidth: 1022, CellHeight: 460}},
		{name: "landscape 9", source: landscapeSource, frames: 9, want: imaging.Grid{Cols: 2, Rows: 5, CellWidth: 903, CellHeight: 406}},
		{name: "landscape 12", source: landscapeSource, frames: 12, want: imaging.Grid{Cols: 2, Rows: 6, CellWidth: 751, CellHeight: 338}},
		{name: "fractional grid score", source: imaging.Geometry{Width: 5, Height: 28}, frames: 11,
			want: imaging.Grid{Cols: 11, Rows: 1, CellWidth: 5, CellHeight: 28}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			grid, err := encoder.PlanContactSheet(tc.source, tc.frames)
			if err != nil {
				t.Fatalf("PlanContactSheet: %v", err)
			}
			if grid != tc.want {
				t.Fatalf("grid = %+v, want %+v", grid, tc.want)
			}
			assertGridContract(t, tc.source, tc.frames, grid, 2048)
		})
	}
}

// TestPlanContactSheetSmallSource pins the contract ordering: the winning grid
// is chosen from the unclamped scale, and only then is the cell size clamped to
// at most native pixels.
func TestPlanContactSheetSmallSource(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048})
	tests := []struct {
		name   string
		source imaging.Geometry
		want   imaging.Grid
	}{
		{name: "unclamped scale picks one column", source: imaging.Geometry{Width: 800, Height: 600},
			want: imaging.Grid{Cols: 1, Rows: 2, CellWidth: 800, CellHeight: 600}},
		{name: "exact scale tie prefers more columns", source: imaging.Geometry{Width: 100, Height: 100},
			want: imaging.Grid{Cols: 2, Rows: 1, CellWidth: 100, CellHeight: 100}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			grid, err := encoder.PlanContactSheet(tc.source, 2)
			if err != nil {
				t.Fatalf("PlanContactSheet: %v", err)
			}
			if grid != tc.want {
				t.Fatalf("grid = %+v, want %+v", grid, tc.want)
			}
			if grid.CellWidth > tc.source.Width || grid.CellHeight > tc.source.Height {
				t.Fatalf("cell %dx%d upscaled source %dx%d", grid.CellWidth, grid.CellHeight, tc.source.Width, tc.source.Height)
			}
		})
	}
}

func TestPlanContactSheetErrors(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048})
	if _, err := encoder.PlanContactSheet(portraitSource, 1); !errors.Is(err, imaging.ErrFrameCount) {
		t.Fatalf("frames=1 error = %v, want ErrFrameCount", err)
	}
	if _, err := encoder.PlanContactSheet(portraitSource, 13); !errors.Is(err, imaging.ErrFrameCount) {
		t.Fatalf("frames=13 error = %v, want ErrFrameCount", err)
	}
	if _, err := encoder.PlanContactSheet(imaging.Geometry{}, 6); !errors.Is(err, imaging.ErrGeometry) {
		t.Fatalf("zero geometry error = %v, want ErrGeometry", err)
	}
	if _, err := encoder.PlanContactSheet(imaging.Geometry{Width: -1, Height: 10}, 6); !errors.Is(err, imaging.ErrGeometry) {
		t.Fatalf("negative geometry error = %v, want ErrGeometry", err)
	}
	tiny := imaging.NewEncoder(imaging.Policy{MaxLongSide: 5})
	if _, err := tiny.PlanContactSheet(portraitSource, 12); !errors.Is(err, imaging.ErrTooLarge) {
		t.Fatalf("tiny long side error = %v, want ErrTooLarge", err)
	}
	negative := imaging.NewEncoder(imaging.Policy{MaxLongSide: -1})
	if _, err := negative.PlanContactSheet(portraitSource, 6); err == nil {
		t.Fatal("negative option did not return an error")
	}
}

func TestPlanContactSheetNilEncoderUsesDefaults(t *testing.T) {
	var encoder *imaging.Encoder
	grid, err := encoder.PlanContactSheet(portraitSource, 6)
	if err != nil {
		t.Fatalf("PlanContactSheet: %v", err)
	}
	if grid.Cols != 3 || grid.Rows != 2 {
		t.Fatalf("grid = %+v, want 3x2", grid)
	}
	canvasLong := max(grid.Cols*grid.CellWidth+(grid.Cols-1)*4, grid.Rows*grid.CellHeight+(grid.Rows-1)*4)
	if canvasLong > 1024 {
		t.Fatalf("default long side = %d, want <= 1024", canvasLong)
	}
}

func TestEncodeContactSheetFrames(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048, Quality: 90, MaxBytes: 4 << 20})
	tests := []struct {
		name   string
		source imaging.Geometry
		frames int
	}{
		{name: "portrait 2", source: portraitSource, frames: 2},
		{name: "portrait 4", source: portraitSource, frames: 4},
		{name: "portrait 6", source: portraitSource, frames: 6},
		{name: "portrait 8", source: portraitSource, frames: 8},
		{name: "portrait 9", source: portraitSource, frames: 9},
		{name: "portrait 12", source: portraitSource, frames: 12},
		{name: "landscape 2", source: landscapeSource, frames: 2},
		{name: "landscape 4", source: landscapeSource, frames: 4},
		{name: "landscape 6", source: landscapeSource, frames: 6},
		{name: "landscape 8", source: landscapeSource, frames: 8},
		{name: "landscape 9", source: landscapeSource, frames: 9},
		{name: "landscape 12", source: landscapeSource, frames: 12},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			planned, err := encoder.PlanContactSheet(tc.source, tc.frames)
			if err != nil {
				t.Fatalf("PlanContactSheet: %v", err)
			}
			cells := uniqueCells(planned.CellWidth, planned.CellHeight, tc.frames)
			encoded, grid, err := encoder.EncodeContactSheet(cells, tc.source)
			if err != nil {
				t.Fatalf("EncodeContactSheet: %v", err)
			}
			if grid != planned {
				t.Fatalf("grid = %+v, want %+v", grid, planned)
			}
			if encoded.MediaType != imaging.MediaTypeJPEG {
				t.Fatalf("media type = %q, want %q", encoded.MediaType, imaging.MediaTypeJPEG)
			}
			wantW := planned.Cols*planned.CellWidth + (planned.Cols-1)*4
			wantH := planned.Rows*planned.CellHeight + (planned.Rows-1)*4
			if encoded.Width != wantW || encoded.Height != wantH {
				t.Fatalf("encoded size = %dx%d, want %dx%d", encoded.Width, encoded.Height, wantW, wantH)
			}
			if max(encoded.Width, encoded.Height) > 2048 {
				t.Fatalf("encoded long side = %d, want <= 2048", max(encoded.Width, encoded.Height))
			}
			sheet := decodeRGBA(t, encoded.Data)
			if sheet.Bounds().Dx() != wantW || sheet.Bounds().Dy() != wantH {
				t.Fatalf("decoded sheet = %v, want %dx%d", sheet.Bounds(), wantW, wantH)
			}

			for i := 0; i < tc.frames; i++ {
				x := (i % planned.Cols) * (planned.CellWidth + 4)
				y := (i / planned.Cols) * (planned.CellHeight + 4)
				want := frameColor(i)
				got := pixelAt(sheet, x+planned.CellWidth/2, y+planned.CellHeight/2)
				if diffColor(got, want) > 16 {
					t.Fatalf("cell %d center = %v, want %v", i+1, got, want)
				}
				white, dark := badgePixelCounts(sheet, x, y)
				if white < 5 {
					t.Fatalf("cell %d badge has %d white pixels, want >= 5", i+1, white)
				}
				if dark < 5 {
					t.Fatalf("cell %d badge has %d dark pixels, want >= 5", i+1, dark)
				}
			}

			for i := tc.frames; i < planned.Cols*planned.Rows; i++ {
				x := (i % planned.Cols) * (planned.CellWidth + 4)
				y := (i / planned.Cols) * (planned.CellHeight + 4)
				if mean := regionMean(sheet, image.Rect(x+planned.CellWidth/4, y+planned.CellHeight/4,
					x+planned.CellWidth*3/4, y+planned.CellHeight*3/4)); mean > 25 {
					t.Fatalf("empty slot %d mean = %d, want < 25", i+1, mean)
				}
			}
		})
	}
}

// TestEncodeContactSheetBadgesAreNumbered pins that every filled cell carries
// its own "#N" badge: the glyph differs per index and white/dark contrast
// exists. Removing badge drawing leaves a uniform gray cell and fails.
func TestEncodeContactSheetBadgesAreNumbered(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048, Quality: 100, MaxBytes: 4 << 20})
	planned, err := encoder.PlanContactSheet(portraitSource, 6)
	if err != nil {
		t.Fatalf("PlanContactSheet: %v", err)
	}
	cells := make([]*image.RGBA, 6)
	for i := range cells {
		cells[i] = solidRGBA(planned.CellWidth, planned.CellHeight, color.RGBA{R: 128, G: 128, B: 128, A: 0xff})
	}
	encoded, grid, err := encoder.EncodeContactSheet(cells, portraitSource)
	if err != nil {
		t.Fatalf("EncodeContactSheet: %v", err)
	}
	sheet := decodeRGBA(t, encoded.Data)

	crops := make([][]byte, 3)
	for i := 0; i < 3; i++ {
		x := i * (grid.CellWidth + 4)
		white, dark := badgePixelCounts(sheet, x, 0)
		if white < 5 || dark < 5 {
			t.Fatalf("cell %d badge white/dark = %d/%d, want both >= 5", i+1, white, dark)
		}
		crops[i] = cropPixels(sheet, x, 0, 38, 18)
	}
	for i := 1; i < len(crops); i++ {
		if bytes.Equal(crops[0], crops[i]) {
			t.Fatalf("badge crop of cell 1 equals cell %d: numbering is not rendered", i+1)
		}
	}
}

func TestEncodeContactSheetBadgesStayInsideCells(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048, Quality: 100, MaxBytes: 4 << 20})
	source := imaging.Geometry{Width: 16, Height: 64}
	cells := uniqueCells(source.Width, source.Height, 2)
	encoded, grid, err := encoder.EncodeContactSheet(cells, source)
	if err != nil {
		t.Fatalf("EncodeContactSheet: %v", err)
	}
	if grid.Cols != 2 || grid.Rows != 1 {
		t.Fatalf("grid = %+v, want 2x1", grid)
	}
	sheet := decodeRGBA(t, encoded.Data)
	if mean := regionMean(sheet, image.Rect(grid.CellWidth, 0, grid.CellWidth+4, 18)); mean > 8 {
		t.Fatalf("gutter mean = %d, want <= 8", mean)
	}
}

func TestEncodeContactSheetDoesNotUpscale(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048, Quality: 90, MaxBytes: 4 << 20})
	source := imaging.Geometry{Width: 1000, Height: 2000}
	cells := uniqueCells(100, 200, 2)
	encoded, grid, err := encoder.EncodeContactSheet(cells, source)
	if err != nil {
		t.Fatalf("EncodeContactSheet: %v", err)
	}
	if grid.CellWidth != 100 || grid.CellHeight != 200 {
		t.Fatalf("cell = %dx%d, want captured 100x200 (never upscaled)", grid.CellWidth, grid.CellHeight)
	}
	if grid.Cols != 2 || grid.Rows != 1 {
		t.Fatalf("grid = %+v, want 2x1", grid)
	}
	if encoded.Width != 204 || encoded.Height != 200 {
		t.Fatalf("encoded size = %dx%d, want 204x200", encoded.Width, encoded.Height)
	}
}

func TestEncodeContactSheetSecondDownsample(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048, Quality: 90, MaxBytes: 4 << 20})
	cells := uniqueCells(400, 900, 12)
	encoded, grid, err := encoder.EncodeContactSheet(cells, portraitSource)
	if err != nil {
		t.Fatalf("EncodeContactSheet: %v", err)
	}
	if grid != (imaging.Grid{Cols: 6, Rows: 2, CellWidth: 338, CellHeight: 751}) {
		t.Fatalf("grid = %+v, want 6x2 cells 338x751", grid)
	}
	if encoded.Width != 2048 || encoded.Height != 1506 {
		t.Fatalf("encoded size = %dx%d, want 2048x1506", encoded.Width, encoded.Height)
	}
}

func TestEncodeContactSheetReflowsShortCapture(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048, Quality: 90, MaxBytes: 4 << 20})
	requested, err := encoder.PlanContactSheet(portraitSource, 12)
	if err != nil {
		t.Fatalf("PlanContactSheet: %v", err)
	}
	cells := uniqueCells(requested.CellWidth, requested.CellHeight, 6)
	encoded, grid, err := encoder.EncodeContactSheet(cells, portraitSource)
	if err != nil {
		t.Fatalf("EncodeContactSheet: %v", err)
	}
	if grid != (imaging.Grid{Cols: 3, Rows: 2, CellWidth: 338, CellHeight: 751}) {
		t.Fatalf("grid = %+v, want 3x2 cells 338x751", grid)
	}
	if encoded.Width != 1022 || encoded.Height != 1506 {
		t.Fatalf("encoded size = %dx%d, want 1022x1506", encoded.Width, encoded.Height)
	}
	sheet := decodeRGBA(t, encoded.Data)
	// The short capture keeps the pre-shrunk cells: no upscale to 460x1022.
	for i := 0; i < 6; i++ {
		x := (i % grid.Cols) * (grid.CellWidth + 4)
		y := (i / grid.Cols) * (grid.CellHeight + 4)
		if got, want := pixelAt(sheet, x+grid.CellWidth/2, y+grid.CellHeight/2), frameColor(i); diffColor(got, want) > 16 {
			t.Fatalf("cell %d center = %v, want %v", i+1, got, want)
		}
	}
}

func TestEncodeContactSheetHonorsMaxLongSide(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 300, Quality: 80, MaxBytes: 4 << 20})
	planned, err := encoder.PlanContactSheet(portraitSource, 12)
	if err != nil {
		t.Fatalf("PlanContactSheet: %v", err)
	}
	cells := uniqueCells(planned.CellWidth, planned.CellHeight, 12)
	encoded, grid, err := encoder.EncodeContactSheet(cells, portraitSource)
	if err != nil {
		t.Fatalf("EncodeContactSheet: %v", err)
	}
	if grid != (imaging.Grid{Cols: 6, Rows: 2, CellWidth: 46, CellHeight: 104}) {
		t.Fatalf("grid = %+v, want 6x2 cells 46x104", grid)
	}
	if encoded.Width != 296 || encoded.Height != 212 {
		t.Fatalf("encoded size = %dx%d, want 296x212", encoded.Width, encoded.Height)
	}
	if max(encoded.Width, encoded.Height) > 300 {
		t.Fatalf("encoded long side = %d, want <= 300", max(encoded.Width, encoded.Height))
	}
}

func TestEncodeContactSheetErrors(t *testing.T) {
	encoder := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048, Quality: 80, MaxBytes: 4 << 20})

	if _, _, err := encoder.EncodeContactSheet(uniqueCells(64, 64, 1), portraitSource); !errors.Is(err, imaging.ErrFrameCount) {
		t.Fatalf("one cell error = %v, want ErrFrameCount", err)
	}
	if _, _, err := encoder.EncodeContactSheet(uniqueCells(64, 64, 13), portraitSource); !errors.Is(err, imaging.ErrFrameCount) {
		t.Fatalf("thirteen cells error = %v, want ErrFrameCount", err)
	}

	nilCell := uniqueCells(64, 64, 2)
	nilCell[0] = nil
	if _, _, err := encoder.EncodeContactSheet(nilCell, portraitSource); !errors.Is(err, imaging.ErrInvalidSource) {
		t.Fatalf("nil cell error = %v, want ErrInvalidSource", err)
	}

	mismatched := uniqueCells(64, 64, 2)
	mismatched[1] = solidRGBA(32, 64, frameColor(1))
	if _, _, err := encoder.EncodeContactSheet(mismatched, portraitSource); !errors.Is(err, imaging.ErrGeometry) {
		t.Fatalf("mismatched cells error = %v, want ErrGeometry", err)
	}

	if _, _, err := encoder.EncodeContactSheet(uniqueCells(64, 64, 2), imaging.Geometry{}); !errors.Is(err, imaging.ErrGeometry) {
		t.Fatalf("invalid source error = %v, want ErrGeometry", err)
	}

	tight := imaging.NewEncoder(imaging.Policy{MaxLongSide: 2048, Quality: 80, MaxBytes: 1})
	if _, _, err := tight.EncodeContactSheet(uniqueCells(64, 64, 2), portraitSource); !errors.Is(err, imaging.ErrTooLarge) {
		t.Fatalf("tiny byte budget error = %v, want ErrTooLarge", err)
	}

	negative := imaging.NewEncoder(imaging.Policy{MaxBytes: -1})
	if _, _, err := negative.EncodeContactSheet(uniqueCells(64, 64, 2), portraitSource); err == nil {
		t.Fatal("negative option did not return an error")
	}
}

func assertGridContract(t *testing.T, source imaging.Geometry, frames int, grid imaging.Grid, maxLongSide int) {
	t.Helper()
	if grid.Cols < 1 || grid.Rows < 1 || grid.Cols*grid.Rows < frames {
		t.Fatalf("grid %+v cannot hold %d frames", grid, frames)
	}
	if (grid.Rows-1)*grid.Cols >= frames || (grid.Cols-1)*grid.Rows >= frames {
		t.Fatalf("grid %+v is not minimal for %d frames", grid, frames)
	}
	if grid.CellWidth < 1 || grid.CellHeight < 1 {
		t.Fatalf("grid %+v has an empty cell", grid)
	}
	if grid.CellWidth > source.Width || grid.CellHeight > source.Height {
		t.Fatalf("grid %+v upscales source %+v", grid, source)
	}
	canvasW := grid.Cols*grid.CellWidth + (grid.Cols-1)*4
	canvasH := grid.Rows*grid.CellHeight + (grid.Rows-1)*4
	if canvasW > maxLongSide || canvasH > maxLongSide {
		t.Fatalf("canvas %dx%d exceeds long side %d", canvasW, canvasH, maxLongSide)
	}
}

func uniqueCells(width, height, count int) []*image.RGBA {
	cells := make([]*image.RGBA, count)
	for i := range cells {
		cells[i] = solidRGBA(width, height, frameColor(i))
	}
	return cells
}

func frameColor(index int) color.RGBA {
	return color.RGBA{
		R: uint8(40 + index*12),
		G: uint8(70 + index*5),
		B: uint8(130 + index*2),
		A: 0xff,
	}
}

func decodeRGBA(t *testing.T, data []byte) *image.RGBA {
	t.Helper()
	img := decodeJPEG(t, data)
	bounds := img.Bounds()
	rgba := image.NewRGBA(bounds)
	draw.Draw(rgba, bounds, img, bounds.Min, draw.Src)
	return rgba
}

func pixelAt(img *image.RGBA, x, y int) color.RGBA {
	offset := img.PixOffset(x, y)
	return color.RGBA{R: img.Pix[offset], G: img.Pix[offset+1], B: img.Pix[offset+2], A: img.Pix[offset+3]}
}

func diffColor(a, b color.RGBA) int {
	diff := 0
	for _, pair := range [][2]uint8{{a.R, b.R}, {a.G, b.G}, {a.B, b.B}} {
		d := int(pair[0]) - int(pair[1])
		if d < 0 {
			d = -d
		}
		if d > diff {
			diff = d
		}
	}
	return diff
}

// badgePixelCounts counts high-contrast badge pixels inside the maximum badge
// rectangle (38x18: "#12" plus padding) at one cell origin.
func badgePixelCounts(img *image.RGBA, x, y int) (white, dark int) {
	rect := image.Rect(x, y, x+38, y+18).Intersect(img.Bounds())
	for py := rect.Min.Y; py < rect.Max.Y; py++ {
		for px := rect.Min.X; px < rect.Max.X; px++ {
			c := pixelAt(img, px, py)
			if c.R >= 200 && c.G >= 200 && c.B >= 200 {
				white++
			}
			if c.R <= 60 && c.G <= 60 && c.B <= 60 {
				dark++
			}
		}
	}
	return white, dark
}

func cropPixels(img *image.RGBA, x, y, width, height int) []byte {
	rect := image.Rect(x, y, x+width, y+height).Intersect(img.Bounds())
	out := make([]byte, 0, rect.Dx()*rect.Dy()*4)
	for py := rect.Min.Y; py < rect.Max.Y; py++ {
		start := img.PixOffset(rect.Min.X, py)
		out = append(out, img.Pix[start:start+rect.Dx()*4]...)
	}
	return out
}

func regionMean(img *image.RGBA, rect image.Rectangle) int {
	rect = rect.Intersect(img.Bounds())
	if rect.Empty() {
		return 0
	}
	total := 0
	count := 0
	for py := rect.Min.Y; py < rect.Max.Y; py++ {
		for px := rect.Min.X; px < rect.Max.X; px++ {
			c := pixelAt(img, px, py)
			total += int(c.R) + int(c.G) + int(c.B)
			count += 3
		}
	}
	if count == 0 {
		return 0
	}
	return total / count
}
