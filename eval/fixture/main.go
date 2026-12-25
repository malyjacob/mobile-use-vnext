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

	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
	"github.com/malyjacob/mobile-use-vnext/internal/mcp"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func check[T any](decode func([]byte) (*T, *p.APIError)) func([]byte) *p.APIError {
	return func(b []byte) *p.APIError { _, e := decode(b); return e }
}

var decoders = map[string]func([]byte) *p.APIError{
	"start": check(p.DecodeStart), "end": check(p.DecodeEnd), "keepalive": check(p.DecodeKeepalive),
	"status": check(p.DecodeStatus), "diagnose": check(p.DecodeDiagnose),
	"snap": check(p.DecodeSnap), "watch": check(p.DecodeWatch), "observe": check(p.DecodeObserve),
	"inspect": check(p.DecodeInspect), "notify": check(p.DecodeNotify), "shell": check(p.DecodeShell),
	"app": check(p.DecodeApp), "wait_for": check(p.DecodeWaitFor),
}

type request struct {
	Tool   string
	Args   json.RawMessage
	Frames [][]*p.ReadNode
	Colors []string
	Sheet  bool
}

// The private fixture pipe carries complete logical fields for each of the
// flat scene's compact nodes, including explicit false and unknown states.
// Unlike tool arguments, these do not come from an agent or the public wire.
type frameResult struct {
	Condition    string   `json:"condition"`
	Readable     bool     `json:"readable"`
	Matches      []string `json:"matches"`
	Total        int      `json:"total"`
	TargetTotal  int      `json:"target_total"`
	Unknown      []string `json:"unknown"`
	UnknownTotal int      `json:"unknown_total"`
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
	if q.Tool == "act" {
		act, err := p.DecodeAct(q.Args)
		if err != nil {
			return map[string]string{"error": err.Code}
		}
		// Validate before dispatch. The scene supplies wait_for frames separately
		// once the simulated action has actually changed the page.
		if act.WaitFor != nil {
			return map[string]int{"wait_timeout_s": act.WaitFor.EffectiveTimeoutSeconds()}
		}
		return struct{}{}
	}
	decode := decoders[q.Tool]
	if decode == nil {
		return map[string]string{"error": "invalid_request"}
	}
	if err := decode(q.Args); err != nil {
		return map[string]string{"error": err.Code}
	}
	var target *p.QueryTarget
	var state *p.QueryState
	var until string
	switch q.Tool {
	case "wait_for":
		w, _ := p.DecodeWaitFor(q.Args)
		target, state, until = w.Target, w.State, w.EffectiveUntil()
	case "inspect":
		i, _ := p.DecodeInspect(q.Args)
		target, state = i.Target, i.State
	default:
		return struct{}{}
	}
	matcher, err := observation.CompileQuery(target, state)
	if err != nil {
		return map[string]string{"error": err.Code}
	}
	frames := make([]frameResult, len(q.Frames))
	if matcher != nil {
		for i, nodes := range q.Frames {
			result := matcher.Evaluate(&p.ReadTree{
				Format: "full", Scope: p.Scope, View: p.ViewCompact,
				Root: &p.ReadNode{Ref: "n1", Role: p.RoleRoot, Children: nodes},
			})
			frames[i] = frameResult{
				Condition: result.Condition(until), Readable: result.Readable,
				Matches: result.Matches, Total: result.Total, TargetTotal: result.TargetTotal,
				Unknown: result.Unknown, UnknownTotal: result.UnknownTotal,
			}
		}
	}
	return map[string]any{"frames": frames}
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
