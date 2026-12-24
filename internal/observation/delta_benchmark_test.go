package observation

import (
	"bytes"
	"fmt"
	"github.com/malyjacob/mobile-use-vnext/internal/treetext"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

var benchmarkDeltaSink *protocol.ReadDelta

func benchmarkDeltaTree(size int) *protocol.ReadTree {
	leaves := make([]*protocol.ReadNode, 0, size-2)
	for i := 0; i < size-2; i++ {
		leaves = append(leaves, readR(
			fmt.Sprintf("n%d", i+3),
			protocol.RoleText,
			fmt.Sprintf("row-%d", i),
		))
	}
	return readRootR(readR("n2", protocol.RoleScroll, "content", leaves...))
}

func benchmarkDeltaPair(size int, scenario string) (*protocol.ReadTree, *protocol.ReadTree) {
	base := benchmarkDeltaTree(size)
	current := benchmarkDeltaTree(size)
	scroll := current.Root.Children[0]
	switch scenario {
	case "sparse_updates":
		updates := 16
		if updates > len(scroll.Children)/8 {
			updates = len(scroll.Children) / 8
		}
		if updates < 1 {
			updates = 1
		}
		stride := len(scroll.Children) / updates
		changed := 0
		for i := 0; i < len(scroll.Children) && changed < updates; i += stride {
			scroll.Children[i].Label = []string{fmt.Sprintf("updated-%d", i)}
			changed++
		}
	case "single_property":
		index := len(scroll.Children) / 2
		scroll.Children[index].Label = []string{"single-update"}
	case "subtree_wrap":
		wrapperRef := fmt.Sprintf("n%d", size+100_000)
		wrapper := readR(wrapperRef, protocol.RoleGroup, "wrapper", scroll)
		current.Root.Children = []*protocol.ReadNode{wrapper}
	case "subtree_unwrap":
		wrapperRef := fmt.Sprintf("n%d", size+100_000)
		wrapper := readR(wrapperRef, protocol.RoleGroup, "wrapper", scroll)
		base.Root.Children = []*protocol.ReadNode{wrapper}
		base = PackTree(base)
	case "subtree_reparent":
		base = benchmarkReparentDeltaTree(size, false)
		current = benchmarkReparentDeltaTree(size, true)
	case "unchanged":
	default:
		panic("unknown benchmark scenario")
	}
	return base, PackTree(current)
}

func benchmarkReparentDeltaTree(size int, reparent bool) *protocol.ReadTree {
	leaves := make([]*protocol.ReadNode, 0, size-4)
	for i := 0; i < size-4; i++ {
		leaves = append(leaves, readR(
			fmt.Sprintf("n%d", i+5),
			protocol.RoleText,
			fmt.Sprintf("row-%d", i),
		))
	}
	scroll := readR("n3", protocol.RoleScroll, "content", leaves...)
	source := readR("n2", protocol.RoleGroup, "source")
	destination := readR("n4", protocol.RoleGroup, "destination")
	if reparent {
		destination.Children = []*protocol.ReadNode{scroll}
	} else {
		source.Children = []*protocol.ReadNode{scroll}
	}
	return PackTree(readRootR(source, destination))
}

func benchmarkDeltaRestoresExactly(
	b *testing.B,
	base, current *protocol.ReadTree,
	delta *protocol.ReadDelta,
) {
	b.Helper()
	applied, err := ReadApply(base, delta)
	if err != nil {
		b.Fatalf("ReadApply: %v", err)
	}
	if !ReadEqual(applied, current) {
		b.Fatalf("ReadApply result differs from current")
	}
	appliedJSON, err := protocol.JSON(applied)
	if err != nil {
		b.Fatalf("encode applied tree: %v", err)
	}
	currentJSON, err := protocol.JSON(current)
	if err != nil {
		b.Fatalf("encode current tree: %v", err)
	}
	if !bytes.Equal(appliedJSON, currentJSON) {
		b.Fatalf("ReadApply canonical bytes differ from current")
	}
}

func BenchmarkStructuralDeltaB03(b *testing.B) {
	for _, size := range []int{32, 256, 2048, 20000} {
		for _, scenario := range []string{
			"sparse_updates",
			"single_property",
			"subtree_wrap",
			"subtree_unwrap",
			"subtree_reparent",
			"unchanged",
		} {
			name := fmt.Sprintf("%s/%d", scenario, size)
			b.Run(name, func(b *testing.B) {
				base, current := benchmarkDeltaPair(size, scenario)
				fullBytes, err := protocol.JSON(current)
				if err != nil {
					b.Fatalf("encode full snapshot: %v", err)
				}
				delta, err := ReadDiff("O1", base, current)
				if err != nil {
					b.Fatalf("ReadDiff: %v", err)
				}
				benchmarkDeltaRestoresExactly(b, base, current, delta)
				deltaBytes, err := protocol.JSON(delta)
				if err != nil {
					b.Fatalf("encode delta: %v", err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					benchmarkDeltaSink, err = ReadDiff("O1", base, current)
					if err != nil {
						b.Fatalf("ReadDiff: %v", err)
					}
				}
				b.ReportMetric(float64(len(deltaBytes))*100/float64(len(fullBytes)), "delta/full-%")
				b.ReportMetric(float64(len(deltaBytes)), "delta-bytes")
				b.ReportMetric(float64(len(fullBytes)), "full-bytes")
			})
		}
	}
}

func BenchmarkReadV8(b *testing.B) {
	for _, scenario := range []string{"long", "dense", "alternating", "deep", "near_budget", "three_bases"} {
		b.Run(scenario, func(b *testing.B) {
			base := benchmarkDeltaTree(256)
			target := UnpackTree(base)
			node := target.Root.Children[0]
			repeats := 1
			switch scenario {
			case "long":
				node.Children[0].Label = []string{strings.Repeat("汉", 4096)}
			case "dense":
				for _, child := range node.Children {
					child.Label[0] += "改"
				}
			case "alternating":
				var list []*protocol.ReadNode
				for i, child := range node.Children {
					list = append(list, child, readR("n"+itoa(i+500), protocol.RoleText, "新"))
				}
				node.Children = list
			case "deep":
				for i := range 96 {
					next := readR("n"+itoa(i+500), protocol.RoleGroup, "group")
					node.Children = append(node.Children, next)
					node = next
				}
			case "near_budget":
				node.Children[0].Label = []string{"x"}
				node.Children[0].Label[0] = strings.Repeat("x", 128*1024-len(mustJSON(target)))
			case "three_bases":
				repeats = 3
			}
			bases := []*protocol.ReadTree{base}
			for i := 1; i < repeats; i++ {
				other := UnpackTree(base)
				other.Root.Children[0].Children[i].Label = []string{"other"}
				bases = append(bases, other)
			}
			var deltaText, fullText, deltaJSON int
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				for i, source := range bases {
					d, err := ReadDiff("O100_"+itoa(i+1), source, target)
					if err != nil {
						b.Fatal(err)
					}
					ft, ok := treetext.EncodeFull("O100_4", target)
					if !ok {
						b.Fatal("full encoding")
					}
					dt, ok := treetext.EncodeDelta("O100_4", d)
					if !ok {
						b.Fatal("delta encoding")
					}
					fullText, deltaText, deltaJSON = len(ft), len(dt), len(mustJSON(d))
				}
			}
			b.ReportMetric(float64(deltaJSON), "deltaJSON-B")
			b.ReportMetric(float64(deltaText), "deltaText-B")
			b.ReportMetric(float64(len(mustJSON(target))), "fullJSON-B")
			b.ReportMetric(float64(fullText), "fullText-B")
		})
	}
}
