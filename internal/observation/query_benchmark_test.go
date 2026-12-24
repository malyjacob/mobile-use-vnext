package observation

import (
	"fmt"
	"strings"
	"testing"

	p "github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Keep the frame independent of device capture and baselines. Projection is
// measured separately to expose the incremental cost of matching and tracing.
func BenchmarkCompactQuery(b *testing.B) {
	deep := rootT()
	parent := deep.Root
	for i := range 64 {
		button := plainT(fmt.Sprintf("n%d", i+2), p.RoleButton)
		button.Actions = []p.Action{p.ActionTap}
		button.Label = []string{"repeated"}
		parent.Children = []*p.Node{button}
		parent = button
	}
	large := rootT()
	for i := range 256 {
		leaf := plainT(fmt.Sprintf("n%d", i+2), p.RoleText)
		leaf.Label = []string{strings.Repeat("ab", 220) + "text"}
		large.Root.Children = append(large.Root.Children, leaf)
	}
	for _, tc := range []struct {
		name string
		tree *p.Tree
		text string
	}{
		{"Card", newCardFixture().tree, "推荐"},
		{"Deep", deep, "repeated"},
		{"Large", large, "text"},
		{"Miss", large, "xyz"},
	} {
		q := mustQuery(b, p.QueryTarget{Text: tc.text}, nil)
		compact := ProjectCompactTree(tc.tree)
		size := len(mustJSON(compact))
		if size == 0 {
			b.Fatal("invalid frame")
		}
		b.Run(tc.name+"/Projection", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				ProjectCompactTree(tc.tree)
			}
			b.ReportMetric(float64(size), "compact-B")
		})
		b.Run(tc.name+"/Evaluate", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				q.Evaluate(compact)
			}
			b.ReportMetric(float64(size), "compact-B")
		})
		b.Run(tc.name+"/Inspect", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := q.Inspect(tc.tree, compact); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(size), "compact-B")
		})
	}
}
