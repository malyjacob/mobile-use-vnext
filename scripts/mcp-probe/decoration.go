package main

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func (s *snapRun) decoration() *checkError {
	if err := s.launch("decoration"); err != nil {
		return err
	}
	if s.mode() != resultModeBoth {
		return failf("requires_both")
	}
	if !snapPause(s.ctx, 1100*time.Millisecond) {
		return failf("cancelled")
	}
	var last map[string]bool
	var wheel, mark string
	for step, action := range []string{"MORE", "SHIFT", "BREAK", "GAP", "SIDE", "EMPTY", ""} {
		out, err := s.call(s.ctx, "observe", map[string]any{"reference": s.start.OperationID, "full": true})
		if err != nil {
			return err
		}
		var data struct {
			Observation struct {
				Tree protocol.ReadTree `json:"tree"`
			} `json:"observation"`
		}
		o := out.view.Observation
		if o == nil || o.Foreground == nil || o.Foreground.Package != controlledAppPackage ||
			o.Foreground.TaskID == nil || *o.Foreground.TaskID != s.task || o.Screen == nil || o.Screen.DisplayID == nil || *o.Screen.DisplayID != s.display ||
			json.Unmarshal(out.structured, &data) != nil || data.Observation.Tree.Root == nil {
			return failf("fixture_observation", field("code", codeOf(out.view)))
		}
		root := data.Observation.Tree.Root
		id := out.view.Observation.ID
		refs := map[string]bool{}
		var empty *protocol.ReadNode
		var marks, numbers, fixed, normal, obfuscated, changed int
		var walk func(*protocol.ReadNode)
		walk = func(n *protocol.ReadNode) {
			refs[n.Ref] = true
			if last != nil && !last[n.Ref] {
				changed++
			}
			if slices.Contains(n.Label, "GJ#MR7FJ") {
				marks++
			}
			if slices.Contains(n.Label, "FIXED") {
				fixed++
			}
			if len(n.Label) == 1 && len(n.Label[0]) == 1 && strings.Contains("0123456789", n.Label[0]) {
				numbers++
			}
			if n.Resource != nil {
				switch *n.Resource {
				case "normal_control":
					normal++
				case "obfuscated":
					obfuscated++
					empty = n
				}
			}
			for i, c := range n.Children {
				if c.Resource != nil && *c.Resource == "normal_control" && i > 0 {
					empty = n.Children[i-1]
				}
				walk(c)
			}
		}
		walk(root)
		last = refs
		s.reporter.pass("frame", fmt.Sprintf("step=%d nodes=%d new_refs=%d bytes=%d marks=%d digits=%d fixed=%d normal=%d placeholder=%d", step, len(refs), changed, len(strings.Join(out.texts, "")), marks, numbers, fixed, normal, obfuscated))
		m, d := snapFind(root, "GJ#MR7FJ"), snapFind(root, "数字 0-9")
		if fixed != 8 || normal != 1 || empty == nil || len(empty.Label) != 0 || m == nil {
			return failf("missing_controls")
		}
		count := 52
		if step > 0 {
			count++
		}
		if marks != 1 || !slices.Equal(m.Label, []string{"GJ#MR7FJ", fmt.Sprintf("×%d", count)}) || obfuscated != 0 || empty.Resource != nil || mark != "" && m.Ref != mark {
			return failf("fold_marks")
		}
		mark = m.Ref
		if step < 3 {
			if numbers != 0 || d == nil || !slices.Equal(d.Label, []string{"数字 0-9", "×100"}) || wheel != "" && d.Ref != wheel {
				return failf("fold_digits")
			}
			wheel = d.Ref
		} else if d != nil || numbers != 100 {
			return failf("broken_cycle")
		}
		if step == 0 {
			q, err := s.call(s.ctx, "inspect", map[string]any{"reference": id, "target": map[string]any{"text": "GJ#MR7FJ", "match": "exact"}})
			if err != nil {
				return err
			}
			var check struct {
				Inspection struct {
					Total  int                        `json:"total"`
					Blocks []protocol.InspectionBlock `json:"blocks"`
				} `json:"inspection"`
			}
			if json.Unmarshal(q.structured, &check) != nil || check.Inspection.Total != marks {
				return failf("query_count", fmt.Sprintf("total=%d", check.Inspection.Total))
			}
			blocks := check.Inspection.Blocks
			if len(blocks) != 1 || blocks[0].Root == nil || blocks[0].Root.Ref != m.Ref || !slices.Equal(blocks[0].Root.Label, m.Label) || len(blocks[0].Root.Children) != 0 {
				return failf("summary_detail")
			}
			for _, strict := range []bool{false, true} {
				r, err := s.call(s.ctx, "snap", map[string]any{"reference": id, "node": m.Ref, "strict": strict})
				if err != nil {
					return err
				}
				if strict && codeOf(r.view) != "invalid_target" || !strict && len(r.images) != 1 {
					return failf("summary_snap", field("code", codeOf(r.view)))
				}
			}
			s.reporter.pass("query_and_snap")
		}
		if step >= 4 && snapFind(root, []string{"GAP1", "SIDE2", "EMPTY3"}[step-4]) == nil {
			return failf("counter")
		}
		if action == "" {
			break
		}
		target := snapFind(root, action)
		if action == "EMPTY" {
			target = empty
		}
		if target == nil {
			return failf("missing_target")
		}
		r, err := s.call(s.ctx, "act", map[string]any{"reference": id, "operation": map[string]any{"type": "tap", "target": map[string]any{"ref": target.Ref}}})
		if err != nil {
			return err
		}
		if resultOutcome(r) != outcomeExecuted || r.view.Observation == nil || r.view.Observation.Tree == nil {
			return failf("tap", field("code", codeOf(r.view)))
		}
		s.reporter.pass("tap", field("format", r.view.Observation.Tree.Format), fmt.Sprintf("bytes=%d", len(strings.Join(r.texts, ""))))
	}
	s.sessionClosed = s.endCheck(s.ctx, s.start.OperationID)
	return nil
}
