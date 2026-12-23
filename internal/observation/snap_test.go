package observation

import (
	"fmt"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestSnapFinalFoldedLeavesAndCost(t *testing.T) {
	card := actionNodeT("n2", protocol.RoleView, rectT(940, 2300, 1120, 2420), protocol.ActionTap)
	wrap := nodeT("n3", protocol.RoleView, rectT(930, 2290, 1080, 2400))
	inner := nodeT("n4", protocol.RoleView, rectT(931, 2291, 1080, 2400))
	wrap.Children = []*protocol.Node{inner}
	inner.Children = []*protocol.Node{
		nodeT("n5", protocol.RoleText, rectT(932, 2294, 1080, 2350), "label"),
		nodeT("n6", protocol.RoleImage, rectT(925, 2300, 1050, 2310)), // over by one
		nodeT("n7", protocol.RoleImage, rectT(926, 2300, 940, 2310)),  // touches B
		nodeT("n8", protocol.RoleImage, rectT(926, 2300, 939, 2310)),  // overlaps only the label
		nodeT("n9", protocol.RoleImage, rectT(0, 0, 1080, 2400)),
		nodeT("n10", protocol.RoleImage, rectT(1081, 2300, 1110, 2400)),
	}
	card.Children = []*protocol.Node{wrap}
	tree := rootT(card, nodeT("n11", protocol.RoleText, rectT(926, 2290, 1060, 2390), "sibling"))
	tree.Root.Bounds = rectT(0, 0, 1080, 2400)
	compact := ProjectCompactTree(tree)
	if !Folded(tree, compact, "n2") || Folded(tree, compact, "n3") || Folded(tree, compact, "n5") {
		t.Fatal("wrong final leaf")
	}
	size, crops, err := SnapshotCostAndCrops(nil, tree, compact)
	want := *rectT(932, 2294, 1080, 2400)
	if err != nil || len(crops) != 1 || crops["n2"] != want {
		t.Fatalf("crops %v: %v", crops, err)
	}
	base, _ := protocol.JSON(snapshotCostWire{FullTree: tree})
	if size <= len(base) {
		t.Fatal("crop cost missing")
	}
	if again, err := SnapshotCost(nil, tree); err != nil || again != size {
		t.Fatal("unstable accounting")
	}
	card.Children = append(card.Children, actionNodeT("n12", protocol.RoleButton, rectT(950, 2320, 1020, 2390), protocol.ActionTap))
	size, crops, err = SnapshotCostAndCrops(nil, tree, ProjectCompactTree(tree))
	base, _ = protocol.JSON(snapshotCostWire{FullTree: tree})
	if err != nil || len(crops) != 0 || size != len(base) {
		t.Fatal("unfolded parent or empty cost", crops, err)
	}
}

func BenchmarkSnapProjection(b *testing.B) {
	tree := rootT()
	for i := range 100 {
		card := actionNodeT(fmt.Sprintf("n%d", i*2+2), protocol.RoleView, rectT(20, 80, 220, 180), protocol.ActionTap)
		card.Children = []*protocol.Node{nodeT(fmt.Sprintf("n%d", i*2+3), protocol.RoleImage, rectT(10, 85, 35, 105))}
		tree.Root.Children = append(tree.Root.Children, card)
	}
	for _, add := range []bool{false, true} {
		b.Run(fmt.Sprintf("crops=%v", add), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				compact := ProjectCompactTree(tree)
				if !add {
					compact = nil
				}
				cost, crops, err := SnapshotCostAndCrops(&device.Capture{}, tree, compact)
				if err != nil || add && len(crops) != 100 {
					b.Fatal(err, len(crops))
				}
				b.ReportMetric(float64(cost), "retained-B")
			}
		})
	}
}

func TestSnapFoldedWalkLinear(t *testing.T) {
	for _, tc := range []struct{ width, depth int }{{1, 256}, {512, 1}, {30, 12}} {
		tree := rootT()
		compact := &protocol.ReadTree{Root: &protocol.ReadNode{Ref: tree.Root.Ref}}
		id := 1
		next := func() string { id++; return fmt.Sprintf("n%d", id) }
		for range tc.width {
			card := actionNodeT(next(), protocol.RoleView, rectT(20, 100, 220, 200), protocol.ActionTap)
			tree.Root.Children = append(tree.Root.Children, card)
			compact.Root.Children = append(compact.Root.Children, &protocol.ReadNode{Ref: card.Ref})
			parent := card
			for range tc.depth {
				child := nodeT(next(), protocol.RoleView, rectT(20, 110, 180, 150))
				parent.Children = []*protocol.Node{child}
				parent = child
			}
			parent.Children = []*protocol.Node{nodeT(next(), protocol.RoleImage, rectT(10, 115, 30, 135))}
		}
		expanded := 0
		visits := visitCrops(tree, compact, func(ref string, b protocol.Bounds) { expanded++ })
		if visits != id+1+tc.width || expanded != tc.width {
			t.Fatalf("shape=%v visits=%d full=%d expanded=%d", tc, visits, id, expanded)
		}
	}
}
