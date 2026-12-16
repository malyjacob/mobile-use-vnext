// Command fixture supplies the real discovery catalog and pure protocol checks
// to the offline behavior suite. No engine, credentials, device or listener.
package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"strings"

	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/mcp"
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func check[T any](decode func([]byte) (*T, *p.APIError)) func([]byte) *p.APIError {
	return func(b []byte) *p.APIError { _, e := decode(b); return e }
}

var decoders = map[string]func([]byte) *p.APIError{
	"start": check(p.DecodeStart), "end": check(p.DecodeEnd), "keepalive": check(p.DecodeKeepalive),
	"status": check(p.DecodeStatus), "diagnose": check(p.DecodeDiagnose), "act": check(p.DecodeAct),
	"snap": check(p.DecodeSnap), "watch": check(p.DecodeWatch), "observe": check(p.DecodeObserve),
	"inspect": check(p.DecodeInspect), "notify": check(p.DecodeNotify), "shell": check(p.DecodeShell),
	"app": check(p.DecodeApp), "wait_for": check(p.DecodeWaitFor),
}

type request struct {
	Tool   string
	Args   json.RawMessage
	Frames [][]string
	Colors []string
	Sheet  bool
}

func match(fields []string, query, mode string) bool {
	if query == "" {
		return false
	}
	if mode == p.QueryModeRegex {
		re, err := p.CompileWaitQuery("query", query)
		if err != nil {
			return false
		}
		for _, s := range fields {
			if re.MatchString(s) {
				return true
			}
		}
	} else {
		for _, s := range fields {
			if strings.Contains(strings.ToLower(s), strings.ToLower(query)) {
				return true
			}
		}
	}
	return false
}

// Synthetic color tiles are the only image payload. Never read a screenshot.
func tiles(names []string, sheet bool) map[string]string {
	palette := map[string]color.RGBA{
		"红": {225, 16, 16, 255}, "绿": {0, 190, 10, 255},
		"蓝": {0, 20, 225, 255}, "灰": {128, 128, 128, 255},
	}
	if sheet {
		cells := make([]*image.RGBA, len(names))
		for i, name := range names {
			cell := image.NewRGBA(image.Rect(0, 0, 160, 160))
			tiles := []rune(name)
			for j, tile := range tiles {
				rect := image.Rect(j*160/len(tiles), 0, (j+1)*160/len(tiles), 160)
				draw.Draw(cell, rect, image.NewUniform(palette[string(tile)]), image.Point{}, draw.Src)
			}
			cells[i] = cell
		}
		encoded, grid, err := imaging.NewEncoder(imaging.Policy{}).EncodeContactSheet(
			cells, imaging.Geometry{Width: 160, Height: 160})
		if err != nil {
			panic(err)
		}
		return map[string]string{"image": base64.StdEncoding.EncodeToString(encoded.Data),
			"grid": fmt.Sprintf("%dx%d", grid.Cols, grid.Rows)}
	}
	img := image.NewRGBA(image.Rect(0, 0, 128*len(names), 128))
	for i, name := range names {
		draw.Draw(img, image.Rect(i*128, 0, (i+1)*128, 128), image.NewUniform(palette[name]), image.Point{}, draw.Src)
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		panic(err)
	}
	return map[string]string{"image": base64.StdEncoding.EncodeToString(b.Bytes())}
}

func answer(q request) any {
	if len(q.Colors) > 0 && len(q.Colors) <= 12 {
		return tiles(q.Colors, q.Sheet)
	}
	decode := decoders[q.Tool]
	if decode == nil {
		return map[string]string{"error": "invalid_request"}
	}
	if err := decode(q.Args); err != nil {
		return map[string]string{"error": err.Code}
	}
	if q.Tool != "wait_for" {
		return struct{}{}
	}
	w, _ := p.DecodeWaitFor(q.Args)
	matches := make([][]string, len(q.Frames))
	for i, fields := range q.Frames {
		if w.HasQuery && match(fields, w.Query, w.QueryMode) {
			matches[i] = append(matches[i], "query")
		}
		if w.HasAbsentQuery && !match(fields, w.AbsentQuery, w.QueryMode) {
			matches[i] = append(matches[i], "absent_query")
		}
	}
	return map[string]any{"matches": matches}
}

func main() {
	export := flag.Bool("export", false, "only emit the discovery snapshot")
	flag.Parse()
	out := json.NewEncoder(os.Stdout)
	if err := out.Encode(map[string]any{"instructions": mcp.ServerInstructions(), "tools": mcp.CatalogSnapshot()}); err != nil {
		panic(err)
	}
	if *export {
		return
	}
	scan := bufio.NewScanner(os.Stdin)
	scan.Buffer(nil, 1<<20)
	for scan.Scan() {
		var q request
		if json.Unmarshal(scan.Bytes(), &q) != nil {
			panic("invalid fixture input")
		}
		if err := out.Encode(answer(q)); err != nil {
			panic(err)
		}
	}
}
