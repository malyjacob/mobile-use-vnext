package engine

import (
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/treetext"
)

// Keep the byte comparison on the public projection path. Feeding the encoder
// pre-hidden nodes would miss a regression in projection or baseline selection.
func TestCompactContainerBoundsBlocks(t *testing.T) {
	node := func(ref string, role protocol.Role, box protocol.Bounds, label string, actions ...protocol.Action) *protocol.Node {
		n := &protocol.Node{
			Ref: ref, Role: role, Bounds: &box, Actions: actions,
			Enabled: new(true), Focused: new(false), Selected: new(false),
			Checked: new(false), Protected: new(false),
		}
		if label != "" {
			n.Label = []string{label}
		}
		return n
	}
	root := node("n1", protocol.RoleRoot, protocol.Bounds{Right: 1080, Bottom: 2400}, "")
	header := node("n2", protocol.RoleButton, protocol.Bounds{Right: 1080, Bottom: 240}, "设置", protocol.ActionTap)
	header.TapConfidence = protocol.TapDeclared
	back := node("n3", protocol.RoleButton, protocol.Bounds{Left: 24, Top: 60, Right: 144, Bottom: 180}, "返回", protocol.ActionTap)
	input := node("n4", protocol.RoleInput, protocol.Bounds{Left: 192, Top: 60, Right: 1020, Bottom: 180}, "搜索设置", protocol.ActionText)
	input.Value, input.Hint = new(""), new("输入关键词")
	header.Children = []*protocol.Node{back, input}
	scroll := node("n5", protocol.RoleScroll, protocol.Bounds{Top: 300, Right: 1080, Bottom: 2400}, "", protocol.ActionSwipe)
	scroll.Axis = protocol.AxisY
	toggle := node("n6", protocol.RoleSwitch, protocol.Bounds{Left: 906, Top: 300, Right: 1026, Bottom: 420}, "启用", protocol.ActionTap)
	toggle.Checked = new(true)
	label := node("n8", protocol.RoleText, protocol.Bounds{Top: 420, Right: 1080, Bottom: 540}, "网络")
	scroll.Children = []*protocol.Node{toggle, label}
	details := node("n9", protocol.RoleGroup, protocol.Bounds{Top: 2000, Right: 1080, Bottom: 2200}, "详情")
	root.Children = []*protocol.Node{header, scroll, details}

	const baseID, nextID = "O4821_72", "O4821_73"
	base := observation.ProjectCompactTree(&protocol.Tree{Root: root})
	const wantFull = `tree v7 full nodes=8

n1 root 0,0,1080,2400
 n2 button "设置" tap_confidence=declared
  n3 button "返回"
  n4 input "搜索设置" value="" hint="输入关键词"
 n5 scroll 0,300,1080,2400 axis=y
  n6 switch "启用" tap checked=true
  n8 "网络"
 n9 group "详情"
end tree
`
	if full, ok := treetext.EncodeFull(baseID, base); !ok || full != wantFull || len(full) != 281 {
		t.Errorf("full block: rendered=%v bytes=%d, want exact 281-byte fixture", ok, len(full))
	}
	if backNode := base.Root.Children[0].Children[0]; backNode.Bounds.Kind != protocol.GeometryHidden {
		t.Error("ordinary button still delivers geometry")
	}

	moved := root.Clone()
	box := moved.Children[0].Children[0].Bounds
	box.Left += 20
	box.Right += 20
	current := observation.ProjectCompactTree(&protocol.Tree{Root: moved})
	delta, err := observation.ReadDiff(baseID, base, current)
	if err != nil {
		t.Fatal(err)
	}
	if !delta.IsEmpty() {
		t.Error("ordinary movement produced a compact difference")
	}
	const wantDelta = "tree v7 delta base=_72 changes=0\n\nend tree\n"
	if block, ok := treetext.EncodeDelta(nextID, delta); !ok || block != wantDelta || len(block) != 43 {
		t.Errorf("delta block: rendered=%v bytes=%d, want exact 43-byte fixture", ok, len(block))
	}
}
