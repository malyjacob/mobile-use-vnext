package mcp

import (
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestDecorationTreeText(t *testing.T) {
	tree := testFullTree()
	node := tree.Root.Children[0].Children[1]
	node.Label = []string{"数字 0-9", "×100"}
	block := mustRenderTreeText(t, &protocol.Result{Observation: &protocol.Observation{ID: "O3", Tree: &protocol.ReadTreeValue{Full: tree}}})
	if !strings.Contains(block, `n4 "数字 0-9" "×100"`) {
		t.Fatal("summary label parts")
	}
}
