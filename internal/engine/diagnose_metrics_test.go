package engine

import (
	"context"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"testing"
)

func TestDiagnoseDistributions(t *testing.T) {
	for _, tc := range []struct {
		xs           []uint64
		limit        int
		half, lo, hi uint64
	}{{[]uint64{0, 1, 2, 3}, 8192, 1, 3, 3}, {[]uint64{1, 2, 3, 4}, 2, 2, 3, 4}, {[]uint64{2, 1, 3, 3}, 2, 2, 3, 3}, {[]uint64{90000}, 2, 90000, 90000, 90000}} {
		var f diagStream
		for _, x := range tc.xs {
			f.add(x, 1, tc.limit)
		}
		m := f.metric()
		if m.P50 == nil || *m.P50 != tc.half || tc.lo == tc.hi && (m.P95 == nil || *m.P95 != tc.lo) || tc.lo != tc.hi && (m.P95 != nil || *m.P95LowerMS != tc.lo || *m.P95UpperMS != tc.hi) {
			t.Fatal(m)
		}
	}
	var f diagStream
	for i := range 8193 {
		f.add(uint64(i), 1, 8192)
	}
	old := f
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 5 {
			if *old.metric().P50 != 4096 {
				t.Error("snapshot changed")
			}
		}
	}()
	for range 8193 {
		f.add(0, 1, 8192)
	}
	<-done
	if f.root.height > 19 || f.overflow != 1 || *f.metric().P50 != 0 || *old.metric().P50 != 4096 {
		t.Fatal("invalid AVL")
	}
}
func TestDiagnoseNodeIdentity(t *testing.T) {
	tree := func(a, b string) *protocol.ReadTree {
		return &protocol.ReadTree{Root: &protocol.ReadNode{Children: []*protocol.ReadNode{{Ref: a, Chain: []string{"n7"}}, {Ref: b}, {Ref: b}}}}
	}
	n, c, i := diagnosisNodes(context.Background(), tree("n1", "n2"), tree("n2", "n3"))
	if *n != 4 || c.NodeDelta != 0 || *i != (protocol.DiagnosisIdentity{Retained: 1, Created: 1, Retired: 1}) {
		t.Fatal(n, c, i)
	}
	_, c, i = diagnosisNodes(context.Background(), nil, tree("n2", "n3"))
	if c != nil || i != nil {
		t.Fatal("first frame")
	}
}
func BenchmarkDiagnoseStream(b *testing.B) {
	for _, tc := range []struct {
		name string
		n    int
	}{{"empty", 0}, {"typical", 256}, {"large", 512}, {"saturated", 8193}} {
		b.Run(tc.name, func(b *testing.B) {
			var f diagStream
			for i := range tc.n {
				f.add(uint64(i), 1, 8192)
			}
			b.ReportAllocs()
			for b.Loop() {
				_ = f.metric()
			}
		})
	}
}
