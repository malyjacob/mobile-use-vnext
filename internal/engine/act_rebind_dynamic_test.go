package engine

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// TestActRebindIntraSubtreeDuplicateAndResourceAnchors covers the A2 duplicate
// accounting fix (red before fix) and resource-id / anchor ladder branches.
func TestActRebindIntraSubtreeDuplicateAndResourceAnchors(t *testing.T) {
	t.Run("A2 same node Text equals Description", func(t *testing.T) {
		display := targetProofDisplay()
		bounds := device.Rect{Left: 100, Top: 400, Right: 700, Bottom: 520}
		oldBtn := revalButton(1, 0, 1, display.ID, bounds, "批量管理", "批量管理", "")
		freshBtn := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 120, Top: 260, Right: 720, Bottom: 380}, "批量管理", "批量管理", "")
		original := revalCapture(display, revalRoot(display.ID, 1), oldBtn)
		fresh := revalCapture(display, revalRoot(display.ID, 1), freshBtn)
		actRebindTestDecision(t, actRebindTestRequest(t, "tap", &original, 1, &fresh), actRebindContainer, "", 1)
	})

	t.Run("A2 container description repeats child text", func(t *testing.T) {
		display := targetProofDisplay()
		makeFrame := func(top int) device.Capture {
			rowBounds := device.Rect{Left: 80, Top: top, Right: 900, Bottom: top + 160}
			row := revalButton(1, 0, 1, display.ID, rowBounds, "", "高级设置", "")
			child := actRebindTestLabel("高级设置",
				device.Rect{Left: 100, Top: top + 40, Right: 400, Bottom: top + 100})
			child.Index, child.Parent, child.Depth = 2, 1, 2
			row.Children = []int{2}
			return revalCapture(display, revalRoot(display.ID, 1), row, child)
		}
		original, fresh := makeFrame(500), makeFrame(260)
		actRebindTestDecision(t, actRebindTestRequest(t, "tap", &original, 1, &fresh), actRebindContainer, "", 1)
	})

	t.Run("guard editable Text equals Description stays isolated", func(t *testing.T) {
		display := targetProofDisplay()
		oldInput := revalEditText(1, 0, 1, display.ID,
			device.Rect{Left: 100, Top: 560, Right: 430, Bottom: 630}, "", "Search archive", "", false)
		freshInput := revalEditText(1, 0, 1, display.ID,
			device.Rect{Left: 120, Top: 210, Right: 440, Bottom: 285}, "Search archive", "Search archive", "", false)
		original := revalCapture(display, revalRoot(display.ID, 1), oldInput)
		fresh := revalCapture(display, revalRoot(display.ID, 1), freshInput)
		actRebindTestDecision(t, actRebindTestRequest(t, "text", &original, 1, &fresh), actRebindText, actRebindTestNoTarget, 1)
	})

	t.Run("2a unique resource id icon button rebinds", func(t *testing.T) {
		display := targetProofDisplay()
		bounds := device.Rect{Left: 60, Top: 500, Right: 200, Bottom: 640}
		oldBtn := revalButton(1, 0, 1, display.ID, bounds, "", "", "com.example:id/icon_refresh")
		freshBtn := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 70, Top: 700, Right: 210, Bottom: 840}, "", "", "com.example:id/icon_refresh")
		original := revalCapture(display, revalRoot(display.ID, 1), oldBtn)
		fresh := revalCapture(display, revalRoot(display.ID, 1), freshBtn)
		actRebindTestDecision(t, actRebindTestRequest(t, "tap", &original, 1, &fresh), actRebindContainer, "", 1)
	})

	t.Run("2a anti blank placeholder guard rejects empty shell", func(t *testing.T) {
		display := targetProofDisplay()
		bounds := device.Rect{Left: 60, Top: 500, Right: 400, Bottom: 640}
		oldBtn := revalButton(1, 0, 1, display.ID, bounds, "刷新", "", "com.example:id/icon_refresh")
		freshBtn := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 70, Top: 700, Right: 410, Bottom: 840}, "", "", "com.example:id/icon_refresh")
		original := revalCapture(display, revalRoot(display.ID, 1), oldBtn)
		fresh := revalCapture(display, revalRoot(display.ID, 1), freshBtn)
		// Stage 1 cannot find "刷新"; candidate own text is empty so only the 2a
		// anti-blank-placeholder guard blocks this same-id empty shell.
		decision, apiErr := planActRebind(actRebindTestRequest(t, "tap", &original, 1, &fresh))
		if apiErr != nil || decision.Frame != nil {
			t.Fatalf("empty placeholder shell must not rebind: decision=%+v err=%v", decision, apiErr)
		}
	})

	t.Run("2a ResourceID repeated in original never binds via 2a", func(t *testing.T) {
		display := targetProofDisplay()
		makeFrame := func(top int) device.Capture {
			b1 := revalButton(1, 0, 1, display.ID, device.Rect{Left: 40, Top: top, Right: 240, Bottom: top + 120}, "", "", "obfuscated")
			b2 := revalButton(2, 0, 1, display.ID, device.Rect{Left: 300, Top: top + 300, Right: 500, Bottom: top + 420}, "", "", "obfuscated")
			return revalCapture(display, revalRoot(display.ID, 1, 2), b1, b2)
		}
		original, fresh := makeFrame(300), makeFrame(450)
		decision, apiErr := planActRebind(actRebindTestRequest(t, "tap", &original, 1, &fresh))
		if apiErr != nil || decision.Frame != nil {
			t.Fatalf("repeated obfuscated ResourceID must not bind: decision=%+v err=%v", decision, apiErr)
		}
	})

	t.Run("2b composite resource role text disambiguates", func(t *testing.T) {
		display := targetProofDisplay()
		makeFrame := func(top int) device.Capture {
			// Target carries "详情" with ResourceID title; "详情" also appears on a
			// differently-resourced button and title ResourceID also appears on a
			// differently-labelled button, so neither exact text nor ResourceID is
			// unique on its own, while (ResourceID, Role, "详情") is unique.
			target := revalButton(1, 0, 1, display.ID,
				device.Rect{Left: 50, Top: top, Right: 450, Bottom: top + 120}, "详情", "", "pkg:id/title")
			sameText := revalButton(2, 0, 1, display.ID,
				device.Rect{Left: 50, Top: 900, Right: 450, Bottom: 1020}, "详情", "", "pkg:id/other")
			sameRes := revalButton(3, 0, 1, display.ID,
				device.Rect{Left: 500, Top: 900, Right: 950, Bottom: 1020}, "别的标题", "", "pkg:id/title")
			return revalCapture(display, revalRoot(display.ID, 1, 2, 3), target, sameText, sameRes)
		}
		original, fresh := makeFrame(300), makeFrame(520)
		actRebindTestDecision(t, actRebindTestRequest(t, "tap", &original, 1, &fresh), actRebindContainer, "", 1)
	})

	t.Run("2b never borrows another same-resource control text", func(t *testing.T) {
		display := targetProofDisplay()
		mk := func(index, parent, depth int, bounds device.Rect, text, res string, clickable bool) device.RawNode {
			var n device.RawNode
			if clickable {
				n = revalButton(index, parent, depth, display.ID, bounds, "", "", res)
			} else {
				n = actRebindTestLabel(text, bounds)
				n.Index, n.Parent, n.Depth = index, parent, depth
			}
			return n
		}
		withChild := func(btnIdx int, b device.RawNode, l device.RawNode) (device.RawNode, device.RawNode) {
			b.Children = []int{btnIdx + 1}
			return b, l
		}
		t1, t1l := withChild(1, mk(1, 0, 1, device.Rect{Left: 100, Top: 400, Right: 300, Bottom: 500}, "", "pkg:id/btn", true),
			mk(2, 1, 2, device.Rect{Left: 115, Top: 430, Right: 285, Bottom: 470}, "详情", "", false))
		t2, t2l := withChild(3, mk(3, 0, 1, device.Rect{Left: 700, Top: 1400, Right: 900, Bottom: 1500}, "", "pkg:id/btn", true),
			mk(4, 3, 2, device.Rect{Left: 715, Top: 1430, Right: 885, Bottom: 1470}, "详情", "", false))
		x1, x1l := withChild(5, mk(5, 0, 1, device.Rect{Left: 700, Top: 1750, Right: 900, Bottom: 1850}, "", "pkg:id/btn", true),
			mk(6, 5, 2, device.Rect{Left: 715, Top: 1780, Right: 885, Bottom: 1820}, "取消", "", false))
		original := revalCapture(display, revalRoot(display.ID, 1, 3, 5), t1, t1l, t2, t2l, x1, x1l)

		// Fresh: cWrong sits near old target and uniquely carries (btn, RoleButton, "取消"),
		// a text T_orig never had. (btn, "详情") appears twice in fresh so cOrigFar cannot
		// match 2b via "详情" either. Without restricting t to T_orig's subtree, 2b binds cWrong.
		c1, c1l := withChild(1, mk(1, 0, 1, device.Rect{Left: 120, Top: 410, Right: 320, Bottom: 510}, "", "pkg:id/btn", true),
			mk(2, 1, 2, device.Rect{Left: 135, Top: 440, Right: 305, Bottom: 480}, "取消", "", false))
		c2, c2l := withChild(3, mk(3, 0, 1, device.Rect{Left: 700, Top: 1400, Right: 900, Bottom: 1500}, "", "pkg:id/btn", true),
			mk(4, 3, 2, device.Rect{Left: 715, Top: 1430, Right: 885, Bottom: 1470}, "详情", "", false))
		c3, c3l := withChild(5, mk(5, 0, 1, device.Rect{Left: 100, Top: 1500, Right: 300, Bottom: 1600}, "", "pkg:id/btn", true),
			mk(6, 5, 2, device.Rect{Left: 115, Top: 1530, Right: 285, Bottom: 1570}, "详情", "", false))
		fresh := revalCapture(display, revalRoot(display.ID, 1, 3, 5), c1, c1l, c2, c2l, c3, c3l)

		actRebindTestDecision(t, actRebindTestRequest(t, "tap", &original, 1, &fresh),
			actRebindContainer, targetChangedReasonTargetAmbiguous, 0)
	})
}

// TestActRebindN3DigitsAndM3SkeletonRelaxation covers N3 numeric/skeleton
// anchors in rebind and E3 and M3 removal of the 2/3 Jaccard gate.
func TestActRebindN3DigitsAndM3SkeletonRelaxation(t *testing.T) {
	t.Run("digit-bearing exact labels in container and text A2", func(t *testing.T) {
		for _, label := range []string{"Wi-Fi 6", "赛博朋克2077", "5G"} {
			t.Run("container "+label, func(t *testing.T) {
				display := targetProofDisplay()
				oldBtn := revalButton(1, 0, 1, display.ID,
					device.Rect{Left: 100, Top: 500, Right: 600, Bottom: 620}, label, "", "")
				freshBtn := revalButton(1, 0, 1, display.ID,
					device.Rect{Left: 120, Top: 800, Right: 620, Bottom: 920}, label, "", "")
				original := revalCapture(display, revalRoot(display.ID, 1), oldBtn)
				fresh := revalCapture(display, revalRoot(display.ID, 1), freshBtn)
				actRebindTestDecision(t, actRebindTestRequest(t, "tap", &original, 1, &fresh), actRebindContainer, "", 1)
			})
		}
		for _, label := range []string{"Search archive ２", "Wi-Fi 6", "赛博朋克2077"} {
			t.Run("text A2 "+label, func(t *testing.T) {
				display := targetProofDisplay()
				oldIn := revalEditText(1, 0, 1, display.ID,
					device.Rect{Left: 100, Top: 560, Right: 500, Bottom: 640}, "", label, "", false)
				freshIn := revalEditText(1, 0, 1, display.ID,
					device.Rect{Left: 110, Top: 260, Right: 510, Bottom: 340}, "", label, "", false)
				original := revalCapture(display, revalRoot(display.ID, 1), oldIn)
				fresh := revalCapture(display, revalRoot(display.ID, 1), freshIn)
				actRebindTestDecision(t, actRebindTestRequest(t, "text", &original, 1, &fresh), actRebindText, "", 1)
			})
		}
	})

	t.Run("unique N3 skeletons recover count changes", func(t *testing.T) {
		for _, pair := range [][2]string{{"第3名", "第4名"}, {"选项1", "选项2"}} {
			t.Run(pair[0]+"_to_"+pair[1], func(t *testing.T) {
				display := targetProofDisplay()
				oldBtn := revalButton(1, 0, 1, display.ID,
					device.Rect{Left: 100, Top: 400, Right: 600, Bottom: 520}, pair[0], "", "")
				freshBtn := revalButton(1, 0, 1, display.ID,
					device.Rect{Left: 100, Top: 700, Right: 600, Bottom: 820}, pair[1], "", "")
				original := revalCapture(display, revalRoot(display.ID, 1), oldBtn)
				fresh := revalCapture(display, revalRoot(display.ID, 1), freshBtn)
				actRebindTestDecision(t, actRebindTestRequest(t, "tap", &original, 1, &fresh), actRebindContainer, "", 1)
			})
		}
	})

	t.Run("two option skeletons on fresh reject without guessing", func(t *testing.T) {
		display := targetProofDisplay()
		oldBtn := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 100, Top: 400, Right: 500, Bottom: 520}, "选项1", "", "")
		original := revalCapture(display, revalRoot(display.ID, 1), oldBtn)
		fresh := revalCapture(display, revalRoot(display.ID, 1, 2),
			revalButton(1, 0, 1, display.ID, device.Rect{Left: 100, Top: 700, Right: 500, Bottom: 820}, "选项2", "", ""),
			revalButton(2, 0, 1, display.ID, device.Rect{Left: 100, Top: 900, Right: 500, Bottom: 1020}, "选项7", "", ""))
		actRebindTestDecision(t, actRebindTestRequest(t, "tap", &original, 1, &fresh), actRebindContainer, actRebindTestNoTarget, 1)
	})

	t.Run("repeated purchase with 3like child skips stage 3 via repeatedExact", func(t *testing.T) {
		display := targetProofDisplay()
		makeFrame := func(top1, top2 int, badge string) device.Capture {
			c1 := revalButton(1, 0, 1, display.ID, device.Rect{Left: 50, Top: top1, Right: 500, Bottom: top1 + 180}, "购买", "", "")
			lbl := actRebindTestLabel(badge, device.Rect{Left: 70, Top: top1 + 40, Right: 150, Bottom: top1 + 80})
			lbl.Index, lbl.Parent, lbl.Depth = 2, 1, 2
			c1.Children = []int{2}
			c2 := revalButton(3, 0, 1, display.ID, device.Rect{Left: 50, Top: top2, Right: 500, Bottom: top2 + 180}, "购买", "", "")
			root := revalRoot(display.ID, 1, 3)
			return revalCapture(display, root, c1, lbl, c2)
		}
		original := makeFrame(300, 700, "3赞")
		fresh := makeFrame(360, 760, "4赞")
		decision, apiErr := planActRebind(actRebindTestRequest(t, "tap", &original, 1, &fresh))
		if apiErr == nil || apiErr.Code != protocol.CodeTargetChanged ||
			apiErr.Details["reason"] != targetChangedReasonTargetAmbiguous || decision.Frame != nil {
			t.Fatalf("repeated purchase must stay target_ambiguous without stage-3 bypass: decision=%+v err=%#v", decision, apiErr)
		}
	})

	t.Run("pure numeric tokens never anchor", func(t *testing.T) {
		if !isDynamicNumericToken("\t17") || !isDynamicNumericToken("17\n") || !isDynamicNumericToken("１２") {
			t.Fatal("whitespace/unicode pure numeric tokens must be dynamic numeric")
		}
		display := targetProofDisplay()
		for _, pair := range [][2]string{{"\t17", "\t18"}, {"10", "11"}} {
			oldBtn := revalButton(1, 0, 1, display.ID, device.Rect{Left: 100, Top: 400, Right: 300, Bottom: 500}, pair[0], "", "")
			freshBtn := revalButton(1, 0, 1, display.ID, device.Rect{Left: 100, Top: 600, Right: 300, Bottom: 700}, pair[1], "", "")
			original := revalCapture(display, revalRoot(display.ID, 1), oldBtn)
			fresh := revalCapture(display, revalRoot(display.ID, 1), freshBtn)
			decision, apiErr := planActRebind(actRebindTestRequest(t, "tap", &original, 1, &fresh))
			if apiErr != nil || decision.Attempted || decision.Frame != nil {
				t.Fatalf("pure numeric %v must not attempt rebind: decision=%+v err=%v", pair, decision, apiErr)
			}
		}
		if subtreeSkeletonMatch([]string{"10"}, []string{"11"}) {
			t.Fatal("pure numeric replacement must fail subtreeSkeletonMatch")
		}
	})

	t.Run("M3 big subtitle change and own business word flip", func(t *testing.T) {
		display := targetProofDisplay()
		makeCard := func(top int, title, subtitle string) device.Capture {
			card := revalButton(1, 0, 1, display.ID,
				device.Rect{Left: 50, Top: top, Right: 950, Bottom: top + 200}, "", "", "")
			l1 := actRebindTestLabel(title, device.Rect{Left: 70, Top: top + 20, Right: 500, Bottom: top + 60})
			l2 := actRebindTestLabel(subtitle, device.Rect{Left: 70, Top: top + 90, Right: 600, Bottom: top + 140})
			l1.Index, l1.Parent, l1.Depth = 2, 1, 2
			l2.Index, l2.Parent, l2.Depth = 3, 1, 2
			card.Children = []int{2, 3}
			return revalCapture(display, revalRoot(display.ID, 1), card, l1, l2)
		}
		// inter=1 ("主标题"), union=3 under skeleton multiset: old 2/3 Jaccard fails.
		original := makeCard(400, "共同标题", "短")
		fresh := makeCard(650, "共同标题", "一段完全刷新且长度大不相同的副标题说明")
		actRebindTestDecision(t, actRebindTestRequest(t, "tap", &original, 1, &fresh), actRebindContainer, "", 1)

		// Own business word flip is rejected even with the same ResourceID.
		oldConfirm := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 100, Top: 400, Right: 500, Bottom: 540}, "确认", "", "pkg:id/confirm")
		freshCancel := revalButton(1, 0, 1, display.ID,
			device.Rect{Left: 100, Top: 700, Right: 500, Bottom: 840}, "取消", "", "pkg:id/confirm")
		cOld := revalCapture(display, revalRoot(display.ID, 1), oldConfirm)
		cNew := revalCapture(display, revalRoot(display.ID, 1), freshCancel)
		flipDecision, flipErr := planActRebind(actRebindTestRequest(t, "tap", &cOld, 1, &cNew))
		if flipErr != nil || flipDecision.Frame != nil {
			t.Fatalf("business word flip must not rebind: decision=%+v err=%v", flipDecision, flipErr)
		}
	})

	t.Run("subtreeSkeletonMatch N3 true while submit match stays strict", func(t *testing.T) {
		if !subtreeSkeletonMatch([]string{"第3名"}, []string{"第4名"}) ||
			!subtreeSkeletonMatch([]string{"选项1", "共同"}, []string{"选项2", "共同"}) {
			t.Fatal("N3 subtreeSkeletonMatch must accept digit-only unique skeletons")
		}
		for _, pair := range [][2]string{{"10", "11"}, {"确认", "取消"}, {"商品A", "商品B"}, {"商品A1", "商品B1"}} {
			if subtreeSkeletonMatch([]string{pair[0]}, []string{pair[1]}) {
				t.Fatalf("subtreeSkeletonMatch must reject %q -> %q", pair[0], pair[1])
			}
		}

		display := device.Display{ID: 12, Width: 1080, Height: 2400, Density: 420}
		bounds := device.Rect{Left: 100, Top: 200, Right: 300, Bottom: 300}
		capture := func(rebuilt bool, texts []string) device.Capture {
			root := revalRoot(display.ID, 1)
			if rebuilt {
				root.ClassName = "android.widget.LinearLayout"
			}
			nodes := []device.RawNode{root, revalButton(1, 0, 1, display.ID, bounds, "", "", "")}
			for _, text := range texts {
				index := len(nodes)
				child := transparentNode(index, 1, 2, display.ID, bounds)
				child.ClassName, child.Text = "android.widget.TextView", text
				nodes[1].Children = append(nodes[1].Children, index)
				nodes = append(nodes, child)
			}
			return revalCapture(display, nodes...)
		}
		original := capture(false, []string{"第3名"})
		rebuilt := capture(true, []string{"第4名"})
		m := assertTierMatch(t, original, rebuilt, 1, 1, actProbeUnique, 4)
		if !m.independentSubtree {
			t.Fatal("Tier 4 must return subtree evidence for N3 skeleton match")
		}
		_, state := matchKeyboardShiftedSubmitNode(context.Background(), nil,
			&original, &rebuilt, &original.Nodes[1], false, defaultActMatchLimits())
		if state != actProbeNone {
			t.Fatalf("matchKeyboardShiftedSubmitNode must stay exact, got state %v", state)
		}
	})
}

// ---------------------------------------------------------------- T1 tests

type templateCardFixture struct {
	capture device.Capture
	cards   [3]int
	titles  [3]int
	buttons [3]int
}

func newTemplateCardFixture(tops [3]int, titles [3]string, btnText, btnRes string) templateCardFixture {
	display := targetProofDisplay()
	capture := revalCapture(display, revalRoot(display.ID))
	var f templateCardFixture
	for i := 0; i < 3; i++ {
		cardIdx := len(capture.Nodes)
		cardBounds := device.Rect{Left: 40, Top: tops[i], Right: 1040, Bottom: tops[i] + 200}
		card := revalButton(cardIdx, 0, 1, display.ID, cardBounds, "", "", "")
		card.ClassName = "android.widget.LinearLayout"
		title := actRebindTestLabel(titles[i],
			device.Rect{Left: 320, Top: tops[i] + 50, Right: 900, Bottom: tops[i] + 100})
		titleIdx := cardIdx + 1
		btnIdx := cardIdx + 2
		title.Index, title.Parent, title.Depth = titleIdx, cardIdx, 2
		btnBounds := device.Rect{Left: 70, Top: tops[i] + 40, Right: 270, Bottom: tops[i] + 130}
		btn := revalButton(btnIdx, cardIdx, 2, display.ID, btnBounds, btnText, "", btnRes)
		card.Children = []int{titleIdx, btnIdx}
		capture.Nodes = append(capture.Nodes, card, title, btn)
		f.cards[i], f.titles[i], f.buttons[i] = cardIdx, titleIdx, btnIdx
	}
	capture.Nodes[0].Children = []int{f.cards[0], f.cards[1], f.cards[2]}
	f.capture = capture
	return f
}

func TestActRebindT1ParentCardTemplateButton(t *testing.T) {
	titles := [3]string{"帖子甲", "帖子乙", "帖子丙"}
	topsOld := [3]int{100, 360, 620}
	topsNew := [3]int{180, 440, 700}

	t.Run("repeated text template button rebinds within its unique card", func(t *testing.T) {
		oldF := newTemplateCardFixture(topsOld, titles, "赞", "")
		freshF := newTemplateCardFixture(topsNew, titles, "赞", "")
		for targetCard := 0; targetCard < 3; targetCard++ {
			req := actRebindTestRequest(t, "tap", &oldF.capture, oldF.buttons[targetCard], &freshF.capture)
			actRebindTestDecision(t, req, actRebindContainer, "", freshF.buttons[targetCard])
		}
	})

	t.Run("repeated icon buttons with obfuscated resource id scope to card", func(t *testing.T) {
		oldF := newTemplateCardFixture(topsOld, titles, "", "obfuscated_icon")
		freshF := newTemplateCardFixture(topsNew, titles, "", "obfuscated_icon")
		req := actRebindTestRequest(t, "tap", &oldF.capture, oldF.buttons[2], &freshF.capture)
		actRebindTestDecision(t, req, actRebindContainer, "", freshF.buttons[2])
	})

	t.Run("original card missing never cross-binds another card", func(t *testing.T) {
		oldF := newTemplateCardFixture(topsOld, titles, "赞", "")
		freshTitles := [3]string{"替代卡片", titles[1], titles[2]}
		freshF := newTemplateCardFixture(topsNew, freshTitles, "赞", "")
		req := actRebindTestRequest(t, "tap", &oldF.capture, oldF.buttons[0], &freshF.capture)
		decision, apiErr := planActRebind(req)
		if decision.Frame != nil || apiErr == nil ||
			apiErr.Code != protocol.CodeTargetChanged || apiErr.Details["reason"] != targetChangedReasonTargetAmbiguous {
			t.Fatalf("missing card must never cross-bind: decision=%+v err=%#v", decision, apiErr)
		}
	})

	t.Run("two identical buttons inside one original card rejected", func(t *testing.T) {
		oldF := newTemplateCardFixture(topsOld, titles, "赞", "")
		freshF := newTemplateCardFixture(topsNew, titles, "赞", "")
		extra := revalButton(0, oldF.cards[0], 2, oldF.capture.Display.ID,
			device.Rect{Left: 500, Top: topsOld[0] + 40, Right: 700, Bottom: topsOld[0] + 130}, "赞", "", "")
		actRebindTestAppend(&oldF.capture, oldF.cards[0], extra)
		req := actRebindTestRequest(t, "tap", &oldF.capture, oldF.buttons[0], &freshF.capture)
		decision, _ := planActRebind(req)
		if decision.Frame != nil {
			t.Fatalf("ambiguous template inside original card must not bind: %+v", decision)
		}
	})

	t.Run("two matching buttons inside fresh card rejected ambiguous", func(t *testing.T) {
		oldF := newTemplateCardFixture(topsOld, titles, "赞", "")
		freshF := newTemplateCardFixture(topsNew, titles, "赞", "")
		extra := revalButton(0, freshF.cards[0], 2, freshF.capture.Display.ID,
			device.Rect{Left: 140, Top: topsNew[0] + 40, Right: 340, Bottom: topsNew[0] + 130}, "赞", "", "")
		actRebindTestAppend(&freshF.capture, freshF.cards[0], extra)
		req := actRebindTestRequest(t, "tap", &oldF.capture, oldF.buttons[0], &freshF.capture)
		decision, apiErr := planActRebind(req)
		if decision.Frame != nil || apiErr == nil || apiErr.Details["reason"] != targetChangedReasonTargetAmbiguous {
			t.Fatalf("two fresh matches inside card must be ambiguous: decision=%+v err=%#v", decision, apiErr)
		}
	})

	t.Run("card-relative relX drift beyond 0.25 rejected", func(t *testing.T) {
		display := targetProofDisplay()
		build := func(btnLeft int, otherTop int) device.Capture {
			c1 := revalButton(1, 0, 1, display.ID,
				device.Rect{Left: 40, Top: 300, Right: 500, Bottom: 500}, "", "", "")
			c1.ClassName = "android.widget.LinearLayout"
			b1 := revalButton(2, 1, 2, display.ID,
				device.Rect{Left: btnLeft, Top: 330, Right: btnLeft + 300, Bottom: 410}, "赞", "", "")
			t1 := actRebindTestLabel("卡一", device.Rect{Left: 360, Top: 350, Right: 490, Bottom: 390})
			t1.Index, t1.Parent, t1.Depth = 3, 1, 2
			c1.Children = []int{2, 3}
			c2 := revalButton(4, 0, 1, display.ID,
				device.Rect{Left: 40, Top: otherTop, Right: 500, Bottom: otherTop + 200}, "", "", "")
			c2.ClassName = "android.widget.LinearLayout"
			b2 := revalButton(5, 4, 2, display.ID,
				device.Rect{Left: btnLeft, Top: otherTop + 30, Right: btnLeft + 300, Bottom: otherTop + 110}, "赞", "", "")
			t2 := actRebindTestLabel("卡二", device.Rect{Left: 360, Top: otherTop + 50, Right: 490, Bottom: otherTop + 90})
			t2.Index, t2.Parent, t2.Depth = 6, 4, 2
			c2.Children = []int{5, 6}
			return revalCapture(display, revalRoot(display.ID, 1, 4), c1, b1, t1, c2, b2, t2)
		}
		original := build(50, 800) // relX = (200-40)/460 = 0.348
		fresh := build(175, 880)   // relX = (325-40)/460 = 0.620, delta = 0.272 > 0.25; h-overlap 175/300 > 50%
		req := actRebindTestRequest(t, "tap", &original, 2, &fresh)
		decision, apiErr := planActRebind(req)
		if decision.Frame != nil {
			t.Fatalf("relX drift >0.25 must reject T1: decision=%+v err=%v", decision, apiErr)
		}
	})

	t.Run("wide inner title carrying card anchor does not hijack minimal card root", func(t *testing.T) {
		display := targetProofDisplay()
		makeFrame := func(tops [3]int, titles [3]string) device.Capture {
			capture := revalCapture(display, revalRoot(display.ID))
			cardIdxs, btnIdxs := make([]int, 0, 3), make([]int, 0, 3)
			for i := 0; i < 3; i++ {
				cardIdx := len(capture.Nodes)
				cardBounds := device.Rect{Left: 40, Top: tops[i], Right: 1040, Bottom: tops[i] + 500}
				card := revalButton(cardIdx, 0, 1, display.ID, cardBounds, "", "", "")
				card.ClassName = "android.widget.LinearLayout"
				titleIdx := cardIdx + 1
				// Title is a non-interactive label wide enough to satisfy card geometry
				// (area ratio 0.76, horizontal overlap 100%) and carry the card anchor.
				title := actRebindTestLabel(titles[i], device.Rect{Left: 40, Top: tops[i], Right: 1040, Bottom: tops[i] + 380})
				title.Index, title.Parent, title.Depth = titleIdx, cardIdx, 2
				btnIdx := cardIdx + 2
				btnBounds := device.Rect{Left: 70, Top: tops[i] + 400, Right: 270, Bottom: tops[i] + 490}
				btn := revalButton(btnIdx, cardIdx, 2, display.ID, btnBounds, "赞", "", "obfuscated_like")
				card.Children = []int{titleIdx, btnIdx}
				capture.Nodes = append(capture.Nodes, card, title, btn)
				cardIdxs = append(cardIdxs, cardIdx)
				btnIdxs = append(btnIdxs, btnIdx)
			}
			capture.Nodes[0].Children = cardIdxs
			return capture
		}
		titles := [3]string{"订单 1001", "订单 8848", "订单 9902"}
		original := makeFrame([3]int{60, 660, 1260}, titles)
		fresh := makeFrame([3]int{140, 740, 1340}, titles)
		req := actRebindTestRequest(t, "tap", &original, 6, &fresh)
		actRebindTestDecision(t, req, actRebindContainer, "", 6)
	})

	t.Run("one-sided ResourceID rejected", func(t *testing.T) {
		oldF := newTemplateCardFixture(topsOld, titles, "赞", "pkg:id/like")
		freshF := newTemplateCardFixture(topsNew, titles, "赞", "") // missing ResourceID on fresh button
		req := actRebindTestRequest(t, "tap", &oldF.capture, oldF.buttons[1], &freshF.capture)
		decision, _ := planActRebind(req)
		if decision.Frame != nil {
			t.Fatalf("one-sided missing ResourceID must reject T1: decision=%+v", decision)
		}

		oldF2 := newTemplateCardFixture(topsOld, titles, "赞", "")
		freshF2 := newTemplateCardFixture(topsNew, titles, "赞", "pkg:id/like")
		req2 := actRebindTestRequest(t, "tap", &oldF2.capture, oldF2.buttons[1], &freshF2.capture)
		decision2, _ := planActRebind(req2)
		if decision2.Frame != nil {
			t.Fatalf("one-sided extra ResourceID must reject T1: decision=%+v", decision2)
		}
	})

	t.Run("anonymous icon button without ResourceID rejected by T1", func(t *testing.T) {
		oldF := newTemplateCardFixture(topsOld, titles, "", "")
		freshF := newTemplateCardFixture(topsNew, titles, "", "")
		req := actRebindTestRequest(t, "tap", &oldF.capture, oldF.buttons[0], &freshF.capture)
		decision, apiErr := planActRebind(req)
		if apiErr != nil || decision.Frame != nil {
			t.Fatalf("anonymous textless resourceless button must not rebind via T1: decision=%+v err=%v", decision, apiErr)
		}
	})

	t.Run("anonymous target without ResourceID is not attempted via parent card alone", func(t *testing.T) {
		oldF := newTemplateCardFixture(topsOld, titles, "", "")
		freshF := newTemplateCardFixture(topsNew, titles, "", "")
		for _, idx := range []int{oldF.buttons[0], oldF.buttons[1]} {
			req := actRebindTestRequest(t, "tap", &oldF.capture, idx, &freshF.capture)
			decision, apiErr := planActRebind(req)
			if apiErr != nil || decision != (actRebindDecision{}) {
				t.Fatalf("anonymous target without ResourceID must keep Attempted=false even with parent card: decision=%+v err=%v", decision, apiErr)
			}
		}
	})

	t.Run("root-level repeated buttons have no parent card and stay ambiguous", func(t *testing.T) {
		display := targetProofDisplay()
		makeFrame := func(top1, top2 int) device.Capture {
			return revalCapture(display, revalRoot(display.ID, 1, 2),
				revalButton(1, 0, 1, display.ID, device.Rect{Left: 50, Top: top1, Right: 450, Bottom: top1 + 140}, "赞", "", ""),
				revalButton(2, 0, 1, display.ID, device.Rect{Left: 50, Top: top2, Right: 450, Bottom: top2 + 140}, "赞", "", ""))
		}
		original := makeFrame(300, 700)
		fresh := makeFrame(340, 760)
		req := actRebindTestRequest(t, "tap", &original, 1, &fresh)
		decision, apiErr := planActRebind(req)
		if decision.Frame != nil || apiErr == nil ||
			apiErr.Code != protocol.CodeTargetChanged || apiErr.Details["reason"] != targetChangedReasonTargetAmbiguous {
			t.Fatalf("root-level repeated buttons must be target_ambiguous: decision=%+v err=%#v", decision, apiErr)
		}
	})
}

// ---------------------------------------------------------------- L2 / bubble / coextensive tests

func rebindReqWithPlan(t *testing.T, obs *observationState, plan *tapPlan, kind, reason string, fresh *device.Capture) actRebindRequest {
	t.Helper()
	oldView, apiErr := collectTapPublicView(obs)
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	projector := &testProjector{builder: observation.NewBuilder()}
	preview, err := projector.Preview(fresh)
	if err != nil {
		t.Fatal(err)
	}
	freshView, apiErr := buildTapPublicView(preview.Tree, fresh, preview.Source)
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	return actRebindRequest{
		Kind: kind, Reason: reason, TargetRef: plan.targetRef,
		Obs: obs, OrigView: oldView, OrigRaw: plan.targetRaw, OrigPlan: plan,
		Fresh: fresh, FreshView: freshView,
	}
}

func TestActRebindL2BubbleAndCoextensive(t *testing.T) {
	l2Plan := func(t *testing.T) (device.Capture, *observationState, *tapPlan) {
		t.Helper()
		c := intentCapture(pointFallbackDisplay(), "button")
		c.Nodes[2].Text, c.Nodes[2].TextSet = "高级设置", true
		obs := intentObservation(t, c)
		target := publicNodeByRawIndex(obs.Projection, 2)
		_, _, plan, apiErr := staticTapRefCheck(obs, &protocol.Operation{
			Type: "tap", Target: &protocol.Target{UseRef: true, Ref: target.Ref},
		})
		if apiErr != nil || plan == nil || plan.relaxLevel != relaxLevelL2 {
			t.Fatalf("want static L2 plan, got %+v err=%v", plan, apiErr)
		}
		return c, obs, plan
	}

	t.Run("static L2 rebind with conserved enclosing signatures and scope accept tier4", func(t *testing.T) {
		c, obs, plan := l2Plan(t)
		if !canRebindActTarget("tap", plan.targetRef, targetChangedReasonTargetMissing, plan) {
			t.Fatal("canRebindActTarget must allow static L2")
		}
		fresh := overlapClone(c)
		freshBounds := device.Rect{Left: 110, Top: 360, Right: 510, Bottom: 560}
		fresh.Nodes[2].Bounds, fresh.Nodes[2].RawBounds, fresh.Nodes[2].ScreenBounds = freshBounds, freshBounds, freshBounds
		decision, rebindErr := planActRebind(rebindReqWithPlan(t, obs, plan, "tap", targetChangedReasonTargetMissing, &fresh))
		if rebindErr != nil || decision.Frame == nil || !freshBounds.Contains(decision.Frame.x, decision.Frame.y) {
			t.Fatalf("L2 rebind must succeed under conserved signatures and tier4Proven accept: decision=%+v err=%#v", decision, rebindErr)
		}
	})

	t.Run("static L2 new enclosing signature rejected scope_blocked", func(t *testing.T) {
		c, obs, plan := l2Plan(t)
		fresh := overlapClone(c)
		freshBounds := device.Rect{Left: 110, Top: 360, Right: 510, Bottom: 560}
		fresh.Nodes[2].Bounds, fresh.Nodes[2].RawBounds, fresh.Nodes[2].ScreenBounds = freshBounds, freshBounds, freshBounds
		cover := revalButton(len(fresh.Nodes), 0, 1, fresh.Display.ID,
			device.Rect{Left: 50, Top: 320, Right: 600, Bottom: 620}, "新增包围容器", "", "")
		cover.HasDrawingOrder, cover.DrawingOrder = true, 0
		cover.WindowID, cover.HasWindowID = 7, true
		actRebindTestAppend(&fresh, 0, cover)
		fresh.Nodes[0].Children = []int{2, 1, cover.Index}

		decision, rebindErr := planActRebind(rebindReqWithPlan(t, obs, plan, "tap", targetChangedReasonTargetMissing, &fresh))
		if decision.Frame != nil || rebindErr == nil || rebindErr.Code != protocol.CodeTargetChanged ||
			rebindErr.Details["reason"] != targetChangedReasonScopeBlocked {
			t.Fatalf("new enclosing layer must reject as scope_blocked: decision=%+v err=%#v", decision, rebindErr)
		}
	})

	t.Run("static L3 never rebinds", func(t *testing.T) {
		p := &tapPlan{relaxLevel: relaxLevelL3}
		if canRebindActTarget("tap", "n1", targetChangedReasonTargetMissing, p) {
			t.Fatal("L3 tap must not rebind")
		}
		if _, _, ok := actRebindAdmission(actRebindRequest{
			Kind: "tap", TargetRef: "n1", Reason: targetChangedReasonTargetMissing, OrigPlan: p,
		}); ok {
			t.Fatal("planActRebind admission must reject L3")
		}
	})

	t.Run("bubble_ancestor child_changed unit binding returns child ref and ancestor frame", func(t *testing.T) {
		display := targetProofDisplay()
		cardBounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 800}
		childBounds := device.Rect{Left: 200, Top: 400, Right: 700, Bottom: 600}
		original := bubblePage(display, cardBounds, childBounds, "高级设置", false)
		obs := intentObservation(t, original)
		childPub := publicNodeByRawIndex(obs.Projection, 2)
		_, _, plan, apiErr := staticTapRefCheck(obs, &protocol.Operation{
			Type: "tap", Target: &protocol.Target{UseRef: true, Ref: childPub.Ref},
		})
		if apiErr != nil || plan == nil || plan.bubbleAncestorRaw == nil {
			t.Fatalf("want bubble_ancestor plan, got %+v err=%v", plan, apiErr)
		}
		if !canRebindActTarget("tap", childPub.Ref, targetChangedReasonChildChanged, plan) {
			t.Fatal("canRebindActTarget must allow bubble_ancestor on child_changed")
		}
		newCardBounds := device.Rect{Left: 120, Top: 500, Right: 920, Bottom: 1000}
		newChildBounds := device.Rect{Left: 220, Top: 600, Right: 720, Bottom: 800}
		fresh := bubblePage(display, newCardBounds, newChildBounds, "高级设置", false)
		req := rebindReqWithPlan(t, obs, plan, "tap", targetChangedReasonChildChanged, &fresh)
		decision, rebindErr := planActRebind(req)
		if rebindErr != nil || decision.Frame == nil || decision.Strategy != actRebindContainer {
			t.Fatalf("bubble_ancestor rebind failed: decision=%+v err=%#v", decision, rebindErr)
		}
		freshView := req.FreshView
		childRawIndex, ok1 := freshView.source[decision.RecoveredRef]
		ancestorRawIndex, ok2 := freshView.source[decision.Target.Ref]
		if !ok1 || !ok2 || childRawIndex != 2 || ancestorRawIndex != 1 {
			t.Fatalf("RecoveredRef must name child and Target must name ancestor: childRaw=%d ancestorRaw=%d", childRawIndex, ancestorRawIndex)
		}
		if decision.Raw != &fresh.Nodes[1] || decision.Frame.raw != &fresh.Nodes[1] ||
			!decision.Frame.raw.Bounds.Contains(decision.Frame.x, decision.Frame.y) {
			t.Fatalf("bubble frame must execute ancestor point: frame=%+v", decision.Frame)
		}
	})

	t.Run("bubble_ancestor Act integration executes and replays recovery", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			cardBounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 800}
			childBounds := device.Rect{Left: 200, Top: 400, Right: 700, Bottom: 600}
			h.device.scriptCaptures(bubbleStep(cardBounds, childBounds, "高级设置", false))
			start := h.startSession()
			child := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "高级设置")
			newCardBounds := device.Rect{Left: 120, Top: 500, Right: 920, Bottom: 1000}
			newChildBounds := device.Rect{Left: 220, Top: 600, Right: 720, Bottom: 800}
			var freshCap device.Capture
			h.device.scriptCaptures(func(_ *fakeDevice, display device.Display) (device.Capture, error) {
				freshCap = bubblePage(display, newCardBounds, newChildBounds, "高级设置", false)
				return freshCap, nil
			})
			request := h.tapRefRequest(t, start.Observation.ID, child.Ref)
			result := h.actWith(t, "PbubbleRebind", request)
			proposalRequireExecuted(t, result)
			preview, err := h.engine.projector.Preview(&freshCap)
			if err != nil {
				t.Fatal(err)
			}
			wantRecovered := projectionPublicRefForRaw(preview, 2)
			if result.AutoRecovery == nil || result.AutoRecovery.Strategy != protocol.AutoRecoveryContainerRebind ||
				result.AutoRecovery.Attempts != 1 || result.AutoRecovery.OriginalRef != child.Ref ||
				result.AutoRecovery.RecoveredRef != wantRecovered {
				t.Fatalf("auto_recovery = %+v, want container_rebind original=%s recovered=%s",
					result.AutoRecovery, child.Ref, wantRecovered)
			}
			tapBubbleProposalRequireTapWithin(t, h, newCardBounds)
			requireRecoveryReplay(t, h, request, result)
		})
	})

	t.Run("bubble_ancestor without legal ancestor keeps original reason not scope_blocked", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			cardBounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 800}
			childBounds := device.Rect{Left: 200, Top: 400, Right: 700, Bottom: 600}
			h.device.scriptCaptures(bubbleStep(cardBounds, childBounds, "高级设置", false))
			start := h.startSession()
			child := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "高级设置")
			h.device.scriptCaptures(func(_ *fakeDevice, display device.Display) (device.Capture, error) {
				label := tapRawNode(1, 0, 1, display.ID, childBounds, "android.widget.TextView", "高级设置", false, false)
				return revalCapture(display, revalRoot(display.ID, 1), label), nil
			})
			result := h.actP(t, "PbubbleNoAnc", start.Observation.ID, protocol.Operation{
				Type: "tap", Target: &protocol.Target{UseRef: true, Ref: child.Ref},
			})
			requireNotExecuted(t, result, protocol.CodeTargetChanged)
			reason, _ := result.Error.Details["reason"].(string)
			if reason == targetChangedReasonScopeBlocked || reason == "" {
				t.Fatalf("missing ancestor must preserve original non-scope_blocked reason, got %q", reason)
			}
			if result.AutoRecovery != nil {
				t.Fatalf("rejected bubble rebind saved auto_recovery: %+v", result.AutoRecovery)
			}
			proposalRequireNoDispatch(t, h)
		})
	})

	t.Run("bubble_ancestor TapProof change yields capability_changed on first frame", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h := newHarness(t)
			cardBounds := device.Rect{Left: 100, Top: 300, Right: 900, Bottom: 800}
			childBounds := device.Rect{Left: 200, Top: 400, Right: 700, Bottom: 600}
			h.device.scriptCaptures(bubbleStep(cardBounds, childBounds, "高级设置", false))
			start := h.startSession()
			child := mustFindNodeByTextOrResource(t, currentTree(t, h.engine).Root, "高级设置")
			newCardBounds := device.Rect{Left: 120, Top: 500, Right: 920, Bottom: 1000}
			newChildBounds := device.Rect{Left: 220, Top: 600, Right: 720, Bottom: 800}
			h.device.scriptCaptures(func(_ *fakeDevice, display device.Display) (device.Capture, error) {
				f := bubblePage(display, newCardBounds, newChildBounds, "高级设置", false)
				useDeclared(&f.Nodes[1])
				return f, nil
			})
			before := h.device.captureCount()
			result := h.actP(t, "PbubbleProof", start.Observation.ID, protocol.Operation{
				Type: "tap", Target: &protocol.Target{UseRef: true, Ref: child.Ref},
			})
			requireActRejectionDetails(t, result, "tap", child.Ref, targetChangedReasonCapabilityChanged)
			requireRecoveryAttempts(t, result, protocol.AutoRecoveryContainerRebind)
			proposalRequireNoDispatch(t, h)
			if h.device.captureCount() != before+1 {
				t.Fatalf("ProofChanged must not pay Attempt 2 capture: before=%d after=%d", before, h.device.captureCount())
			}
		})
	})

	coextPlan := func(t *testing.T, kind, parentText, delegateText, delegateRes string) *observationStateAndPlan {
		t.Helper()
		display := targetProofDisplay()
		bounds := device.Rect{Left: 100, Top: 400, Right: 520, Bottom: 600}
		parent := proposalClickableNode(1, 0, 1, display, bounds, "android.widget.FrameLayout", parentText)
		delegate := revalButton(2, 1, 2, display.ID, bounds, delegateText, "", delegateRes)
		delegate.Parent, delegate.Depth = 1, 2
		root := revalRoot(display.ID, 1)
		capture := revalCapture(display, root, parent, delegate)
		capture.Nodes[1].Children = []int{2}
		badge := revalButton(0, 1, 2, display.ID, device.Rect{Left: 100, Top: 400, Right: 120, Bottom: 420}, "badge", "", "badge")
		actRebindTestAppend(&capture, 1, badge)
		obs := intentObservation(t, capture)
		target := publicNodeByRawIndex(obs.Projection, 1)
		_, _, plan, apiErr := staticTapRefCheck(obs, &protocol.Operation{
			Type: kind, Target: &protocol.Target{UseRef: true, Ref: target.Ref},
		})
		if apiErr != nil || plan == nil || plan.delegateRaw == nil || plan.strategy != tapModeCoextensiveChild {
			t.Fatalf("static coextensive_child plan missing: kind=%s plan=%+v err=%v", kind, plan, apiErr)
		}
		return &observationStateAndPlan{obs: obs, plan: plan}
	}

	t.Run("coextensive_child four fresh shapes", func(t *testing.T) {
		d := targetProofDisplay()
		bounds := device.Rect{Left: 100, Top: 400, Right: 520, Bottom: 600}

		t.Run("outer text inner textless executor drills into B", func(t *testing.T) {
			fx := coextPlan(t, "tap", "壳文案", "", "exec_id")
			outer := proposalClickableNode(1, 0, 1, d, bounds, "android.widget.FrameLayout", "壳文案")
			inner := revalButton(2, 1, 2, d.ID, bounds, "", "", "exec_id")
			outer.Children = []int{2}
			fresh := revalCapture(d, revalRoot(d.ID, 1), outer, inner)
			req := rebindReqWithPlan(t, fx.obs, fx.plan, "tap", targetChangedReasonTargetMissing, &fresh)
			decision, apiErr := planActRebind(req)
			targetIdx, okT := req.FreshView.source[decision.Target.Ref]
			if apiErr != nil || decision.Frame == nil || decision.Raw != &fresh.Nodes[2] ||
				decision.Frame.raw != &fresh.Nodes[2] || !okT || targetIdx != 2 ||
				decision.RecoveredRef != decision.Target.Ref {
				t.Fatalf("coext drill to B mismatch: decision=%+v err=%#v", decision, apiErr)
			}
		})

		t.Run("double same text drills into inner B", func(t *testing.T) {
			fx := coextPlan(t, "tap", "同文", "同文", "exec_id")
			outer := revalButton(1, 0, 1, d.ID, bounds, "同文", "", "shell")
			inner := revalButton(2, 1, 2, d.ID, bounds, "同文", "", "exec_id")
			outer.Children = []int{2}
			fresh := revalCapture(d, revalRoot(d.ID, 1), outer, inner)
			req := rebindReqWithPlan(t, fx.obs, fx.plan, "tap", targetChangedReasonLineageChanged, &fresh)
			decision, apiErr := planActRebind(req)
			targetIdx, okT := req.FreshView.source[decision.Target.Ref]
			if apiErr != nil || decision.Frame == nil || decision.Raw != &fresh.Nodes[2] || !okT || targetIdx != 2 {
				t.Fatalf("double text must drill to inner B: decision=%+v err=%#v", decision, apiErr)
			}
		})

		t.Run("outer different action branch 2 pool drills to long press delegate", func(t *testing.T) {
			fx := coextPlan(t, "long_press", "长按壳", "", "exec_lp")
			if !fx.plan.delegateParentOtherAction {
				t.Fatalf("expected delegateParentOtherAction plan, got %+v", fx.plan)
			}
			outer := proposalClickableNode(1, 0, 1, d, bounds, "android.widget.FrameLayout", "长按壳") // tap only, not long_press
			inner := revalButton(2, 1, 2, d.ID, bounds, "", "", "exec_lp")
			outer.Children = []int{2}
			fresh := revalCapture(d, revalRoot(d.ID, 1), outer, inner)
			req := rebindReqWithPlan(t, fx.obs, fx.plan, "long_press", targetChangedReasonTargetMissing, &fresh)
			decision, apiErr := planActRebind(req)
			targetIdx, okT := req.FreshView.source[decision.Target.Ref]
			if apiErr != nil || decision.Frame == nil || decision.Raw != &fresh.Nodes[2] || !okT || targetIdx != 2 {
				t.Fatalf("outer other-action delegation must drill to B: decision=%+v err=%#v", decision, apiErr)
			}
		})

		t.Run("split shell merged single node executes directly", func(t *testing.T) {
			fx := coextPlan(t, "tap", "壳文案", "", "exec_m")
			// Merged single button carrying the outer shell's label and no child blocker.
			merged := revalButton(1, 0, 1, d.ID, bounds, "壳文案", "", "")
			fresh := revalCapture(d, revalRoot(d.ID, 1), merged)
			req := rebindReqWithPlan(t, fx.obs, fx.plan, "tap", targetChangedReasonTargetMissing, &fresh)
			decision, apiErr := planActRebind(req)
			targetIdx, okT := req.FreshView.source[decision.Target.Ref]
			if apiErr != nil || decision.Frame == nil || decision.Raw != &fresh.Nodes[1] || !okT || targetIdx != 1 {
				t.Fatalf("merged single control must bind directly: decision=%+v err=%#v", decision, apiErr)
			}
		})
	})

	t.Run("text delegate, bubble_colocated and L3 coextensive stay forbidden", func(t *testing.T) {
		for _, tc := range []struct {
			kind string
			tap  *tapPlan
		}{
			{"text", &tapPlan{delegateRaw: &device.RawNode{}}},
			{"tap", &tapPlan{colocatedRaw: &device.RawNode{}}},
			{"long_press", &tapPlan{colocatedRaw: &device.RawNode{}}},
			{"tap", &tapPlan{delegateRaw: &device.RawNode{}, relaxLevel: relaxLevelL3}},
		} {
			if canRebindActTarget(tc.kind, "n1", targetChangedReasonTargetMissing, tc.tap) {
				t.Fatalf("forbidden rebind admitted: kind=%s tap=%+v", tc.kind, tc.tap)
			}
		}
	})
}

type observationStateAndPlan struct {
	obs  *observationState
	plan *tapPlan
}
