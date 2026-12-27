package observation

import (
	"fmt"
 "testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
	"github.com/malyjacob/mobile-use-vnext/internal/treetext"
)

// BenchmarkFixedFull compares the projection and encoding work only. Both
// paths get identical captures and immutable bases, with no device or timer.
func BenchmarkFixedFull(b *testing.B) {
	for _, scenario := range []string{"static", "insert", "return", "repeat", "pool"} {
		for _, legacy := range []bool{true, false} {
			name := "shared"
			if legacy {
				name = "perBase"
			}
			b.Run(scenario+"/"+name, func(b *testing.B) {
				labels := make([]string, 16)
				for i := range labels {
					labels[i] = fmt.Sprintf("row-%d", i)
					if scenario == "repeat" {
						labels[i] = "same"
					}
				}
				builder := NewBuilder()
				build := func(rows []string) *Snapshot {
					s, err := builder.Build(historyFrame(rows...))
					if err != nil {
						b.Fatal(err)
					}
					return s
				}
				var bases []*Snapshot
				if scenario == "pool" {
					for i := 0; i < 4; i++ {
						bases = append(bases, build([]string{fmt.Sprint(i)}))
					}
				}
				bases = append(bases, build(labels))
				if scenario == "return" || scenario == "pool" {
					build([]string{"detail"})
				}
				if scenario == "insert" {
					labels = append(labels, "coupon")
					build(labels)
				}
				target := historyFrame(labels...)
				target, err := PrepareTap(target, nil)
				if err != nil {
					b.Fatal(err)
				}
				compact := make([]*protocol.ReadTree, len(bases))
				for i, s := range bases {
					compact[i] = ProjectCompactTree(s.Tree)
				}
				expected := bases[len(bases)-1]
				if scenario == "insert" {
					expected = builder.prev
				}
				const id = "O1000_9"
				var visits, projections, size, kept int
				var fallback bool
				b.ReportAllocs()
				for b.Loop() {
					visits, projections = 0, 1
					var hist []*Snapshot
					if !legacy && bases[len(bases)-1]!=builder.prev {
						hist = bases
					}
					s, _, stats, err := builder.buildAgainst(b.Context(), builder.prev, target, builder.nextRef, hist)
					if err != nil {
						b.Fatal(err)
					}
					visits = stats.history.visits
					current := ProjectCompactTree(s.Tree)
					best := s
					size = 0
					fallback = true
					var full string
					if !legacy {
						full, _ = treetext.EncodeFull(id, current)
					}
					for i, base := range bases {
						if legacy {
							projections++
							s, _, err = builder.CandidateAgainst(base, target)
							if err != nil {
								b.Fatal(err)
							}
							current = ProjectCompactTree(s.Tree)
							full, _ = treetext.EncodeFull(id, current)
						}
						delta, err := ReadDiff(fmt.Sprintf("O1000_%d", i+1), compact[i], current)
						if err != nil {
							b.Fatal(err)
						}
						text, ok := treetext.EncodeDelta(id, delta)
						if !ok || len(full) == 0 {
							b.Fatal("encoding failed")
						}
						if len(text)*10 < len(full)*8 && (fallback || len(text) < size) {
							fallback = false
							size = len(text)
							best = s
						}
					}
					if fallback {
						text, _ := treetext.EncodeFull(id, ProjectCompactTree(best.Tree))
						size = len(text)
					}
					kept = 0
					if scenario != "repeat" {
						for i, r := range best.Refs[1:] {
							if expected.Refs[i+1] == r {
								kept++
							}
						}
					}
				}
				b.ReportMetric(float64(projections), "projections/op")
				b.ReportMetric(float64(visits), "visits/op")
				b.ReportMetric(float64(size), "wire-B/op")
				if scenario != "repeat" {
					b.ReportMetric(float64(kept), "kept/op")
				}
				n := 0
				if fallback {
					n++
				}
				b.ReportMetric(float64(n), "fallback/op")
			})
		}
	}
}
