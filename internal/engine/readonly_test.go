package engine

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// ------------------------------------------------------------- read-only fixtures

func readonlyStringPtr(value string) *string { return &value }

func readonlyTree(root *protocol.Node) *protocol.Tree {
	return &protocol.Tree{Format: "full", Scope: protocol.Scope, Root: root}
}

func readonlyNode(ref string, role protocol.Role, labels ...string) *protocol.Node {
	node := &protocol.Node{
		Ref: ref, Role: role,
		Bounds: &protocol.Bounds{Left: 0, Top: 0, Right: 10, Bottom: 10},
	}
	if len(labels) > 0 {
		node.Label = labels
	}
	return node
}

// attachObservation installs one retained observation fixture. A nil tree
// reproduces an evicted tree body with the header still present.
func attachObservation(t *testing.T, e *Engine, id, agent, status string, tree *protocol.Tree) {
	t.Helper()
	capturedAt := time.Now().Add(-time.Minute)
	obs := &observationState{
		ID: id, Origin: "Pfixture", Revision: 4, Agent: agent,
		CapturedAt: capturedAt, ActionableUntil: capturedAt.Add(time.Hour),
		Status: status,
	}
	if tree != nil {
		obs.Projection = &Projection{Tree: tree}
		obs.Compact = observation.ProjectCompactTree(tree)
	}
	e.mu.Lock()
	e.observations[id] = obs
	e.mu.Unlock()
}

func inspectionMatchRefs(view *protocol.InspectionView) []string {
	refs := make([]string, 0, view.Matches)
	for _, b := range view.Blocks {
		for _, mark := range b.Marks {
			if mark.Kind == "match" {
				refs = append(refs, mark.Ref)
			}
		}
	}
	return refs
}

func equalStrings(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func hasDiagnosisIssue(view *protocol.DiagnosisView, phase, code string) bool {
	for _, issue := range view.Issues {
		if issue.Phase == phase && issue.Code == code {
			return true
		}
	}
	return false
}

func parseDiagnosisTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatalf("diagnosis time is not RFC3339: %v", err)
	}
	return parsed
}

func detailedTreeBytes(t *testing.T, root *protocol.Node) int {
	t.Helper()
	tree := observation.ProjectDetailedTree(readonlyTree(root))
	if tree == nil || tree.Validate() != nil {
		t.Fatalf("invalid detailed tree fixture")
	}
	encoded, err := protocol.JSON(tree)
	if err != nil {
		t.Fatalf("encode detailed tree: %v", err)
	}
	return len(encoded)
}

func detailedTreeWithSize(t *testing.T, size int) *protocol.Node {
	t.Helper()
	root := readonlyNode("n1", protocol.RoleRoot)
	child := readonlyNode("n2", protocol.RoleText, "x")
	root.Children = []*protocol.Node{child}
	oneByteLabel := detailedTreeBytes(t, root)
	if size <= oneByteLabel {
		t.Fatalf("detailed tree base is %d bytes, cannot reach %d", oneByteLabel, size)
	}
	child.Label[0] = strings.Repeat("x", 1+size-oneByteLabel)
	if got := detailedTreeBytes(t, root); got != size {
		t.Fatalf("detailed tree size = %d, want %d", got, size)
	}
	return root
}

func detailedSubtreeContentBytes(t *testing.T, node *protocol.Node) int {
	t.Helper()
	v := protocol.InspectionView{Scope: "ref", View: "detailed", Matches: 1, Total: 1, Blocks: []protocol.InspectionBlock{
		{Root: observation.ProjectDetailedNode(node), Marks: []protocol.InspectionMark{{Kind: "match", Ref: node.Ref, Hit: []string{node.Ref}}}},
	}}
	size, err := v.ContentSize()
	if err != nil {
		t.Fatal(err)
	}
	return size
}

func detailedSubtreeWithSize(t *testing.T, size int) (*protocol.Node, string) {
	t.Helper()
	root := readonlyNode("n1", protocol.RoleRoot)
	child := readonlyNode("n2", protocol.RoleText, "x")
	root.Children = []*protocol.Node{child}
	oneByteLabel := detailedSubtreeContentBytes(t, child)
	if size <= oneByteLabel {
		t.Fatalf("detailed subtree base is %d bytes, cannot reach %d", oneByteLabel, size)
	}
	child.Label[0] = strings.Repeat("x", 1+size-oneByteLabel)
	if got := detailedSubtreeContentBytes(t, child); got != size {
		t.Fatalf("detailed subtree size = %d, want %d", got, size)
	}
	return root, child.Ref
}

// ------------------------------------------------------------- inspect

func TestInspectReturnsTreeAndSubtree(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	tree := currentTree(t, h.engine)

	result, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: start.Observation.ID})
	if apiErr != nil {
		t.Fatalf("inspect tree rejected: %v", apiErr)
	}
	if result.OperationID != "" || result.Outcome != "" {
		t.Fatalf("inspect must be read-only: %+v", result)
	}
	if result.IncludeSession || result.Session != nil || result.Cleanup != nil {
		t.Fatalf("inspect must carry no session/cleanup: %+v", result)
	}
	view := result.Inspection
	if view == nil || view.Scope != "tree" || view.Tree == nil || view.Tree.Root == nil {
		t.Fatalf("inspect tree view: %+v", view)
	}
	if view.ObservationID != start.Observation.ID || view.Revision != 1 || view.CapturedAt == "" {
		t.Fatalf("inspect header: %+v", view)
	}
	if view.Tree.Format != "full" || view.Tree.Scope != protocol.Scope {
		t.Fatalf("inspect tree header: %+v", view.Tree)
	}
	if view.Tree.Root.Ref != tree.Root.Ref {
		t.Fatalf("inspect tree root %q, want %q", view.Tree.Root.Ref, tree.Root.Ref)
	}

	button := findRole(tree.Root, protocol.RoleButton)
	if button == nil {
		t.Fatal("fixture button missing")
	}
	subtree, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: start.Observation.ID, Ref: button.Ref,
	})
	if apiErr != nil {
		t.Fatalf("inspect subtree rejected: %v", apiErr)
	}
	if subtree.Inspection.Scope != "ref" || subtree.Inspection.Blocks[0].Root == nil ||
		subtree.Inspection.Blocks[0].Root.Ref != button.Ref {
		t.Fatalf("inspect subtree: %+v", subtree.Inspection)
	}

	if missing, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: start.Observation.ID, Ref: "n404",
	}); apiErr != nil || missing == nil || missing.Error == nil ||
		missing.Error.Code != protocol.CodeNodeNotFound || missing.HTTPStatus != 409 {
		t.Fatalf("missing node must be a controlled 409 result: res=%+v err=%+v", missing, apiErr)
	} else {
		requireRecoveryAction(t, missing, protocol.RecoveryActionRevise, msgInspectNodeNotFound)
	}
}

func TestInspectQueryMatchesLabelValueHintExcludesResource(t *testing.T) {
	h := newHarness(t)
	root := readonlyNode("n1", protocol.RoleRoot)
	confirm := readonlyNode("n2", protocol.RoleButton, "确定")
	input := readonlyNode("n3", protocol.RoleInput, "姓名")
	input.Value = readonlyStringPtr("张三")
	input.Hint = readonlyStringPtr("请输入姓名")
	resource := readonlyNode("n4", protocol.RoleView)
	resource.Resource = readonlyStringPtr("com.example:id/确认")
	okButton := readonlyNode("n5", protocol.RoleText, "OK")
	german := readonlyNode("n6", protocol.RoleText, "Straße")
	root.Children = []*protocol.Node{confirm, input, resource, okButton, german}
	attachObservation(t, h.engine, "O901", "agent", ObservationRetired, readonlyTree(root))

	for _, tc := range []struct {
		query string
		refs  []string
	}{
		{"确", []string{"n2"}}, {"请输入", []string{"n3"}},
		{"姓名", []string{"n3"}},
		{"张", []string{"n3"}},
		{"ok", []string{"n5"}},
		{"strasse", []string{"n6"}},
		{"STRASSE", []string{"n6"}},
		{"没有任何命中", nil},
	} {
		result, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
			Reference: "O901", Target: &protocol.QueryTarget{Text: tc.query},
		})
		if apiErr != nil {
			t.Fatalf("query %q rejected: %v", tc.query, apiErr)
		}
		view := result.Inspection
		if view.Scope != "target" || view.Matches != view.Total {
			t.Fatalf("query %q view: %+v", tc.query, view)
		}
		if view.Total != len(tc.refs) {
			t.Fatalf("query %q total %d, want %d", tc.query, view.Total, len(tc.refs))
		}
		if refs := inspectionMatchRefs(view); !equalStrings(refs, tc.refs) {
			t.Fatalf("query %q refs %v, want %v", tc.query, refs, tc.refs)
		}
		if view.Truncated {
			t.Fatalf("query %q must report truncated=false", tc.query)
		}
		for _, block := range view.Blocks {
			if len(block.Marks) != 1 || !equalStrings(block.Marks[0].Hit, []string{block.Root.Ref}) {
				t.Fatal("source lost")
			}
		}
	}

	// Empty blocks stay a JSON array, never null.
	result, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: "O901", Target: &protocol.QueryTarget{Text: "没有"},
	})
	if apiErr != nil {
		t.Fatalf("empty query result rejected: %v", apiErr)
	}
	if result.Inspection.Matches != 0 || result.Inspection.Blocks == nil {
		t.Fatalf("empty blocks must be an empty array: %+v", result.Inspection)
	}
	encoded, err := protocol.JSON(result)
	if err != nil {
		t.Fatalf("encode result: %v", err)
	}
	if !strings.Contains(string(encoded), `"blocks":[]`) {
		t.Fatalf("empty blocks must encode as []")
	}
}

func TestInspectReadableForEveryRetainedStatus(t *testing.T) {
	h := newHarness(t)
	tree := readonlyTree(readonlyNode("n1", protocol.RoleRoot))
	for i, status := range []string{
		ObservationReady, ObservationClaimed, ObservationRetired, ObservationExpired,
	} {
		id := "O91" + string(rune('0'+i))
		attachObservation(t, h.engine, id, "agent", status, tree)
		result, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: id})
		if apiErr != nil {
			t.Fatalf("status %s rejected: %v", status, apiErr)
		}
		if result.Inspection == nil || result.Inspection.Scope != "tree" {
			t.Fatalf("status %s view: %+v", status, result.Inspection)
		}
	}
}

func TestInspectRejectsForeignMissingAndEvictedContent(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()

	if res, apiErr := h.engine.Inspect("other", &protocol.InspectRequest{
		Reference: start.Observation.ID,
	}); apiErr != nil || res == nil || res.Error == nil ||
		res.Error.Code != protocol.CodeObservationGone || res.HTTPStatus != 409 {
		t.Fatalf("foreign owner must be observation_not_found/409: res=%+v err=%+v", res, apiErr)
	} else {
		requireRecoveryAction(t, res, protocol.RecoveryActionRevise, msgInspectObsNotFound)
	}
	if res, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: "O404",
	}); apiErr != nil || res == nil || res.Error == nil ||
		res.Error.Code != protocol.CodeObservationGone || res.HTTPStatus != 409 {
		t.Fatalf("missing observation must be observation_not_found/409: res=%+v err=%+v", res, apiErr)
	} else {
		requireRecoveryAction(t, res, protocol.RecoveryActionRevise, msgInspectObsNotFound)
	}
	attachObservation(t, h.engine, "O902", "agent", ObservationRetired, nil)
	if res, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: "O902",
	}); apiErr != nil || res == nil || res.Error == nil ||
		res.Error.Code != protocol.CodeContentUnavailable || res.HTTPStatus != 409 {
		t.Fatalf("evicted content must be content_unavailable/409: res=%+v err=%+v", res, apiErr)
	} else {
		requireControlledMessage(t, res.Error.Message,
			"原观察内容已不可用"+slimSuffixContentUnavailable, "O902", "PRIVACY_CANARY")
		requireRecoveryAction(t, res, protocol.RecoveryActionCheck, msgInspectContentUnavailable)
	}
}

func TestInspectBudgetsRejectOversizedUnits(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()

	h.engine.cfg.MaxFullTreeBytes = 64
	if res, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: start.Observation.ID,
	}); apiErr != nil || res == nil || res.Error == nil ||
		res.Error.Code != protocol.CodeInspectionTooLarge || res.HTTPStatus != 409 ||
		res.Error.Details["limit"] != 64 {
		t.Fatalf("full tree over budget: res=%+v err=%+v", res, apiErr)
	} else {
		requireControlledMessage(t, res.Error.Message, slimMsgInspectionTooLarge,
			"O903", "宽", "PRIVACY_CANARY")
		requireRecoveryAction(t, res, protocol.RecoveryActionRevise, msgInspectTooLargeTree)
	}

	huge := readonlyNode("n1", protocol.RoleRoot)
	child := readonlyNode("n2", protocol.RoleText, strings.Repeat("宽", 20000))
	huge.Children = []*protocol.Node{child}
	attachObservation(t, h.engine, "O903", "agent", ObservationRetired, readonlyTree(huge))

	if res, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: "O903", Ref: "n2",
	}); apiErr != nil || res == nil || res.Error == nil ||
		res.Error.Code != protocol.CodeInspectionTooLarge || res.HTTPStatus != 409 ||
		res.Error.Details["limit"] != h.engine.cfg.MaxInspectionUnitBytes {
		t.Fatalf("oversized subtree: res=%+v err=%+v", res, apiErr)
	} else {
		requireControlledMessage(t, res.Error.Message, slimMsgInspectionTooLarge,
			"O903", "n2", "宽")
		requireRecoveryAction(t, res, protocol.RecoveryActionRevise, msgInspectTooLargeRef)
	}
	if res, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: "O903", Target: &protocol.QueryTarget{Text: "宽"},
	}); apiErr != nil || res == nil || res.Error == nil ||
		res.Error.Code != protocol.CodeInspectionTooLarge || res.HTTPStatus != 409 {
		t.Fatalf("oversized query hit: res=%+v err=%+v", res, apiErr)
	} else {
		requireControlledMessage(t, res.Error.Message, slimMsgInspectionTooLarge,
			"O903", "宽")
		requireRecoveryAction(t, res, protocol.RecoveryActionRevise, msgInspectTooLargeTarget)
	}
}

func TestInspectDetailedTreeBudgetBoundary(t *testing.T) {
	const limit = 128 * 1024
	h := newHarness(t)
	root := detailedTreeWithSize(t, limit)
	attachObservation(t, h.engine, "O905", "agent", ObservationRetired, readonlyTree(root))

	result, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: "O905",
	})
	if apiErr != nil {
		t.Fatalf("inspect tree at its exact budget: %v", apiErr)
	}
	encoded, err := protocol.JSON(result.Inspection.Tree)
	if err != nil {
		t.Fatalf("encode accepted detailed tree: %v", err)
	}
	if len(encoded) != limit {
		t.Fatalf("accepted detailed tree = %d bytes, want %d", len(encoded), limit)
	}

	h.engine.cfg.MaxFullTreeBytes = limit + 1
	if _, err := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: "O905"}); err != nil {
		t.Fatal(err)
	}
	h.engine.cfg.MaxFullTreeBytes = limit - 1
	if res, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: "O905",
	}); apiErr != nil || res == nil || res.Error == nil ||
		res.Error.Code != protocol.CodeInspectionTooLarge || res.HTTPStatus != 409 ||
		res.Error.Details["limit"] != limit-1 {
		t.Fatalf("detailed tree at N-1: res=%+v err=%+v", res, apiErr)
	} else {
		requireRecoveryAction(t, res, protocol.RecoveryActionRevise, msgInspectTooLargeTree)
	}
}

func TestInspectSubtreeBudgetBoundary(t *testing.T) {
	const limit = 32 * 1024
	h := newHarness(t)
	root, ref := detailedSubtreeWithSize(t, limit)
	attachObservation(t, h.engine, "O906", "agent", ObservationRetired, readonlyTree(root))

	result, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: "O906", Ref: ref,
	})
	if apiErr != nil {
		t.Fatalf("inspect subtree at its exact budget: %v", apiErr)
	}
	size, err := result.Inspection.ContentSize()
	if err != nil || size != limit {
		t.Fatalf("content at N: %d %v", size, err)
	}
	h.engine.cfg.MaxInspectionUnitBytes = limit + 1
	if _, err := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: "O906", Ref: ref}); err != nil {
		t.Fatal(err)
	}
	h.engine.cfg.MaxInspectionUnitBytes = limit - 1
	if res, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: "O906", Ref: ref,
	}); apiErr != nil || res == nil || res.Error == nil ||
		res.Error.Code != protocol.CodeInspectionTooLarge || res.HTTPStatus != 409 ||
		res.Error.Details["limit"] != limit-1 {
		t.Fatalf("detailed subtree at N-1: res=%+v err=%+v", res, apiErr)
	} else {
		requireRecoveryAction(t, res, protocol.RecoveryActionRevise, msgInspectTooLargeRef)
	}
}

func TestInspectQueryBudgetAndPrefix(t *testing.T) {
	h := newHarness(t)
	root := readonlyNode("n1", protocol.RoleRoot)
	for i := 2; i <= 7; i++ {
		n := readonlyNode(fmt.Sprintf("n%d", i), protocol.RoleButton, "needle")
		n.Actions = []protocol.Action{"tap"}
		root.Children = append(root.Children, n)
	}
	attachObservation(t, h.engine, "O907", "agent", ObservationRetired, readonlyTree(root))
	req := &protocol.InspectRequest{Reference: "O907", Target: &protocol.QueryTarget{Text: "needle"}}
	got, err := h.engine.Inspect("agent", req)
	if err != nil || got.Inspection.Matches != 5 || got.Inspection.Total != 6 || !got.Inspection.Truncated || len(got.Inspection.Blocks) != 5 {
		t.Fatalf("five blocks: %v %+v", err, got)
	}
	for _, count := range []int{2, 1} {
		prefix := *got.Inspection
		prefix.Blocks = prefix.Blocks[:count]
		prefix.Matches = count
		limit, e := prefix.ContentSize()
		if e != nil {
			t.Fatal(e)
		}
		for _, offset := range []int{1, 0, -1} {
			h.engine.cfg.MaxInspectionUnitBytes = limit + offset
			reply, e := h.engine.Inspect("agent", req)
			want := count
			if offset < 0 {
				want--
			}
			if want == 0 {
				if e != nil || reply == nil || reply.Error == nil ||
					reply.Error.Code != protocol.CodeInspectionTooLarge || reply.HTTPStatus != 409 ||
					reply.Error.Details["limit"] != limit-1 {
					t.Fatalf("first block overflow: res=%+v err=%v", reply, e)
				}
				requireRecoveryAction(t, reply, protocol.RecoveryActionRevise, msgInspectTooLargeTarget)
				continue
			}
			if e != nil || reply.Inspection.Matches != want || !reflect.DeepEqual(reply.Inspection.Blocks, prefix.Blocks[:want]) {
				t.Fatalf("prefix %d %+d: %v %+v", count, offset, e, reply)
			}
		}
	}
}

func TestInspectNestedMarksAndContext(t *testing.T) {
	h := newHarness(t)
	root := readonlyNode("n1", protocol.RoleRoot)
	group := readonlyNode("n2", protocol.RoleGroup, strings.Repeat("旅", 49))
	root.Children = []*protocol.Node{group}
	button := readonlyNode("n5", protocol.RoleButton, "a | match n9 hit n6")
	button.Actions = []protocol.Action{"tap"}
	group.Children = []*protocol.Node{readonlyNode("n3", "text", "before"), readonlyNode("n4", "image"), button, readonlyNode("n6", "text", "after")}
	for i := 7; i <= 14; i++ {
		child := readonlyNode(fmt.Sprintf("n%d", i), "button", "a")
		child.Actions = []protocol.Action{"tap"}
		button.Children = append(button.Children, child)
	}
	attachObservation(t, h.engine, "O908", "agent", ObservationRetired, readonlyTree(root))
	req := &protocol.InspectRequest{Reference: "O908", Target: &protocol.QueryTarget{Action: "tap"}}
	reply, err := h.engine.Inspect("agent", req)
	if err != nil {
		t.Fatal(err)
	}
	v := reply.Inspection
	if len(v.Blocks) != 1 || v.Matches != 9 || v.Total != 9 || v.Truncated || len(v.Blocks[0].Marks) != 9 {
		t.Fatalf("nested marks: %+v", v)
	}
	b := v.Blocks[0]
	if len(b.Context) != 3 || b.Context[0].Text != strings.Repeat("旅", 48) || !b.Context[0].Shortened || b.Context[1].Ref != "n3" || b.Context[2].Ref != "n6" {
		t.Fatalf("context: %+v", b.Context)
	}
	ref, err := h.engine.Inspect("agent", &protocol.InspectRequest{Reference: "O908", Ref: "n5"})
	if err != nil || !reflect.DeepEqual(ref.Inspection.Blocks[0].Context, b.Context) || !reflect.DeepEqual(ref.Inspection.Blocks[0].Root, b.Root) {
		t.Fatalf("ref content: %v", err)
	}
	v.Blocks[0].Context = nil
	v.Blocks[0].ContextTruncated = true
	n, e := v.ContentSize()
	if e != nil {
		t.Fatal(e)
	}
	h.engine.cfg.MaxInspectionUnitBytes = n
	reply, err = h.engine.Inspect("agent", req)
	if err != nil || !reflect.DeepEqual(reply.Inspection, v) {
		t.Fatalf("context cut: %v", err)
	}
}

func TestInspectUnknownBudgetAndAncestor(t *testing.T) {
	h := newHarness(t)
	req := &protocol.InspectRequest{Reference: "O909", Target: &protocol.QueryTarget{Role: "switch"}, State: &protocol.QueryState{Checked: new(false)}}
	read := func(root *protocol.Node) *protocol.InspectionView {
		attachObservation(t, h.engine, req.Reference, "agent", ObservationRetired, readonlyTree(root))
		result, err := h.engine.Inspect("agent", req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := protocol.JSON(result); err != nil {
			t.Fatal(err)
		}
		return result.Inspection
	}
	root := readonlyNode("n1", "root")
	for i := 2; i <= 26; i++ {
		n := readonlyNode(fmt.Sprintf("n%d", i), "switch", "x")
		if i >= 23 {
			n.Checked = new(false)
		}
		root.Children = append(root.Children, n)
	}
	v := read(root)
	if len(v.Blocks) != 5 || v.Blocks[0].Root.Ref != "n2" || !equalStrings(inspectionMatchRefs(v), []string{"n23", "n24", "n25", "n26"}) || !v.Truncated || *v.UnknownTotal != 21 || len(v.Unknown) != 20 || *v.TargetTotal != 25 {
		t.Fatalf("priority and order: %+v", v)
	}
	parent := root.Children[0]
	parent.Children = []*protocol.Node{root.Children[21]}
	root.Children = []*protocol.Node{parent, root.Children[22]}
	v = read(root)
	if len(v.Blocks) != 2 || len(v.Blocks[0].Marks) != 2 || v.Blocks[0].Marks[0].Kind != "unknown" || v.Blocks[0].Marks[1].Kind != "match" || v.Truncated {
		t.Fatalf("ancestor: %+v", v)
	}
	parent.Label = []string{strings.Repeat("x", 33000)}
	v = read(root)
	if len(v.Blocks) != 2 || v.Blocks[0].Root.Ref != "n23" || v.Matches != 2 || !v.Truncated || !equalStrings(v.Unknown, []string{"n2"}) {
		t.Fatalf("failed merge lost descendants: %+v", v)
	}
	root.Children = []*protocol.Node{root.Children[1], parent}
	v = read(root)
	if v.Blocks[0].Root.Ref != "n24" {
		t.Fatal("selection was reordered")
	}
}

func TestInspectRenewsOnlyTheActiveSessionLease(t *testing.T) {
	h := newHarnessWithClock(t, false)
	start := h.startSession()
	expires := time.Now().Add(30 * time.Second)
	renewAfter := time.Now()
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = expires
	obs := h.engine.observations[start.Observation.ID]
	until := obs.ActionableUntil
	operations := len(h.engine.operations)
	nextOperation := h.engine.nextOperation
	nextObservation := h.engine.nextObservation
	h.engine.mu.Unlock()

	if _, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: start.Observation.ID,
	}); apiErr != nil {
		t.Fatalf("inspect tree: %v", apiErr)
	}
	if _, apiErr := h.engine.Inspect("agent", &protocol.InspectRequest{
		Reference: start.Observation.ID, Target: &protocol.QueryTarget{Text: "ok"},
	}); apiErr != nil {
		t.Fatalf("inspect query: %v", apiErr)
	}

	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	if h.engine.session.ExpiresAt.Before(renewAfter.Add(19*time.Minute+50*time.Second)) ||
		h.engine.session.ExpiresAt.After(time.Now().Add(20*time.Minute+10*time.Second)) {
		t.Fatalf("inspect did not fill the ordinary activity window: %v", h.engine.session.ExpiresAt)
	}
	if h.engine.observations[start.Observation.ID].Status != ObservationReady {
		t.Fatalf("inspect changed observation status")
	}
	if !h.engine.observations[start.Observation.ID].ActionableUntil.Equal(until) {
		t.Fatalf("inspect changed actionable_until")
	}
	if len(h.engine.operations) != operations || h.engine.nextOperation != nextOperation ||
		h.engine.nextObservation != nextObservation {
		t.Fatalf("inspect allocated a new operation or observation")
	}
	if h.engine.work != nil ||
		baselineWithID(h.engine.baselines, h.engine.activeBaselineID) != nil {
		t.Fatalf("inspect took work or acknowledged a baseline")
	}
}

// ------------------------------------------------------------- keepalive

func TestKeepaliveRenewsSessionOnly(t *testing.T) {
	h := newHarnessWithClock(t, false)
	start := h.startSession()
	before := time.Now().Add(5 * time.Second)
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = before
	obs := h.engine.observations[start.Observation.ID]
	until := obs.ActionableUntil
	h.engine.mu.Unlock()

	result, apiErr := h.engine.Keepalive("agent", "PK1", &protocol.KeepaliveRequest{
		Reference: start.Observation.ID,
	})
	if apiErr != nil {
		t.Fatalf("keepalive rejected: %v", apiErr)
	}
	if result.Outcome != OutcomeExecuted || !result.IncludeSession || result.Session == nil {
		t.Fatalf("keepalive result: %+v", result)
	}
	if result.Session.State != SessionActive || result.Session.ExpiresAt == "" {
		t.Fatalf("keepalive session view: %+v", result.Session)
	}
	expires, err := time.Parse(time.RFC3339Nano, result.Session.ExpiresAt)
	if err != nil {
		t.Fatalf("expires_at is not RFC3339: %v", err)
	}
	if !expires.After(before) {
		t.Fatalf("keepalive did not extend the lease")
	}

	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	if !h.engine.session.ExpiresAt.Equal(expires) {
		t.Fatalf("result expires_at does not match the stored lease")
	}
	if !obs.ActionableUntil.Equal(until) {
		t.Fatalf("keepalive changed observation actionable_until")
	}
	if obs.Status != ObservationReady {
		t.Fatalf("keepalive changed observation status: %s", obs.Status)
	}
	op := h.engine.operations["PK1"]
	if op == nil || op.State != OperationFinished || op.Phase != "renewed" ||
		op.Outcome != OutcomeExecuted {
		t.Fatalf("keepalive operation: %+v", op)
	}
}

func TestKeepaliveDuplicateDoesNotExtendAgain(t *testing.T) {
	h := newHarnessWithClock(t, false)
	start := h.startSession()
	if _, apiErr := h.engine.Keepalive("agent", "PKdup", &protocol.KeepaliveRequest{
		Reference: start.Observation.ID,
	}); apiErr != nil {
		t.Fatalf("first keepalive rejected: %v", apiErr)
	}
	frozen := time.Now().Add(30 * time.Second)
	h.engine.mu.Lock()
	h.engine.session.ExpiresAt = frozen
	h.engine.mu.Unlock()

	duplicate, apiErr := h.engine.Keepalive("agent", "PKdup", &protocol.KeepaliveRequest{
		Reference: start.OperationID,
	})
	if apiErr != nil {
		t.Fatalf("duplicate keepalive rejected: %v", apiErr)
	}
	if duplicate.OperationID != "PKdup" || duplicate.OperationState != OperationFinished ||
		duplicate.Outcome != OutcomeExecuted {
		t.Fatalf("duplicate view: %+v", duplicate)
	}
	if duplicate.Session == nil {
		t.Fatalf("duplicate view must keep the session fact")
	}
	expires, err := time.Parse(time.RFC3339Nano, duplicate.Session.ExpiresAt)
	if err != nil {
		t.Fatalf("expires_at is not RFC3339: %v", err)
	}
	if !expires.Equal(frozen) {
		t.Fatalf("duplicate keepalive extended the lease")
	}
	h.engine.mu.Lock()
	defer h.engine.mu.Unlock()
	if !h.engine.session.ExpiresAt.Equal(frozen) {
		t.Fatalf("duplicate keepalive mutated the lease")
	}
}

func TestKeepaliveWhileWorkInProgress(t *testing.T) {
	h := newHarnessWithClock(t, false)
	start := h.startSession()
	h.engine.mu.Lock()
	work := &workState{
		OperationID: "Pblock", Agent: "agent", Kind: WorkObserve, Phase: "capture",
		SessionEpoch: h.engine.session.Epoch, Start: time.Now(),
		Ctx: context.Background(), Cancel: func() {},
	}
	h.engine.work = work
	h.engine.session.ExpiresAt = time.Now().Add(3 * time.Second)
	h.engine.mu.Unlock()
	defer func() {
		h.engine.mu.Lock()
		if h.engine.work == work {
			h.engine.work = nil
		}
		h.engine.mu.Unlock()
	}()

	result, apiErr := h.engine.Keepalive("agent", "PKbusy", &protocol.KeepaliveRequest{
		Reference: start.Observation.ID,
	})
	if apiErr != nil {
		t.Fatalf("keepalive must not require the work position: %v", apiErr)
	}
	if result.Outcome != OutcomeExecuted {
		t.Fatalf("keepalive result: %+v", result)
	}
	if !h.engine.IsBusy() {
		t.Fatalf("keepalive released the ordinary work position")
	}
}

func TestKeepaliveRejectsForeignUnknownAndNoSession(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()

	result, apiErr := h.engine.Keepalive("other", "", &protocol.KeepaliveRequest{
		Reference: start.Observation.ID,
	})
	if apiErr != nil || result.Error == nil || result.Error.Code != protocol.CodeObservationGone {
		t.Fatalf("foreign O: apiErr=%v result=%+v", apiErr, result)
	}
	result, apiErr = h.engine.Keepalive("other", "", &protocol.KeepaliveRequest{
		Reference: start.OperationID,
	})
	if apiErr != nil || result.Error == nil || result.Error.Code != protocol.CodeOperationNotFound {
		t.Fatalf("foreign P: apiErr=%v result=%+v", apiErr, result)
	}
	result, apiErr = h.engine.Keepalive("agent", "", &protocol.KeepaliveRequest{
		Reference: "Pnever",
	})
	if apiErr != nil || result.Error == nil || result.Error.Code != protocol.CodeOperationUnknown {
		t.Fatalf("unknown P: apiErr=%v result=%+v", apiErr, result)
	}

	// A bare engine has no session at all: both O and P references report the
	// controlled no-session fact instead of inventing a lease.
	bare := New(DefaultConfig("instance-test", "agent"), nil, newFakeDevice(),
		&fakeStore{}, &testProjector{builder: observation.NewBuilder()}, testDiffer{})
	attachObservation(t, bare, "O920", "agent", ObservationRetired,
		readonlyTree(readonlyNode("n1", protocol.RoleRoot)))
	bare.mu.Lock()
	bare.operations["P920"] = &operationState{
		ID: "P920", Agent: "agent", Kind: "notify",
		State: OperationFinished, Outcome: OutcomeExecuted,
	}
	bare.mu.Unlock()
	for _, reference := range []string{"O920", "P920"} {
		res, apiErr := bare.Keepalive("agent", "", &protocol.KeepaliveRequest{Reference: reference})
		if apiErr != nil {
			t.Fatalf("no-session keepalive %s: %v", reference, apiErr)
		}
		if res.Error == nil || res.Error.Code != protocol.CodeReferenceNoSession {
			t.Fatalf("no-session keepalive %s: %+v", reference, res)
		}
		requireRecoveryCall(t, res, protocol.RecoveryCallStatusSelf(), "")
	}
}

func TestKeepaliveRejectsEndedAndExpiredSession(t *testing.T) {
	t.Run("ended", func(t *testing.T) {
		h := newHarness(t)
		start := h.startSession()
		if _, apiErr := h.engine.End("agent", "", start.OperationID); apiErr != nil {
			t.Fatalf("end rejected: %v", apiErr)
		}
		result, apiErr := h.engine.Keepalive("agent", "", &protocol.KeepaliveRequest{
			Reference: start.OperationID,
		})
		if apiErr != nil {
			t.Fatalf("keepalive transport error: %v", apiErr)
		}
		if result.Error == nil || result.Error.Code != protocol.CodeSessionEnded {
			t.Fatalf("ended session keepalive: %+v", result)
		}
		requireRecoveryCall(t, result, protocol.RecoveryCallStatusSelf(), "")
		if result.Session == nil || result.Session.State != SessionEnded {
			t.Fatalf("ended session view: %+v", result.Session)
		}
	})

	t.Run("expired", func(t *testing.T) {
		h := newHarnessWithClock(t, false)
		start := h.startSession()
		h.engine.mu.Lock()
		h.engine.session.ExpiresAt = time.Now().Add(-time.Second)
		h.engine.mu.Unlock()
		result, apiErr := h.engine.Keepalive("agent", "", &protocol.KeepaliveRequest{
			Reference: start.Observation.ID,
		})
		if apiErr != nil {
			t.Fatalf("keepalive transport error: %v", apiErr)
		}
		if result.Error == nil || result.Error.Code != protocol.CodeSessionExpired {
			t.Fatalf("expired session keepalive: %+v", result)
		}
	})
}

func TestKeepaliveRejectedDuringShutdown(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	h.engine.Shutdown(ctx)
	_, apiErr := h.engine.Keepalive("agent", "", &protocol.KeepaliveRequest{
		Reference: start.Observation.ID,
	})
	if apiErr == nil || apiErr.Code != protocol.CodeDeviceUnavailable || apiErr.HTTPStatus != 503 {
		t.Fatalf("shutdown keepalive: %+v", apiErr)
	}
}

// ------------------------------------------------------------- diagnose

func TestDiagnoseOwnCleanState(t *testing.T) {
	h := newHarness(t)
	result, apiErr := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{Detail: true})
	if apiErr != nil {
		t.Fatalf("diagnose rejected: %v", apiErr)
	}
	if result.OperationID != "" || result.Error != nil {
		t.Fatalf("diagnose must not fabricate an operation or error: %+v", result)
	}
	view := result.Diagnosis
	if view == nil || view.Coverage != "own_records" || view.Summary != "本人保留记录中没有操作" {
		t.Fatalf("clean diagnosis: %+v", view)
	}
	if len(view.Issues) != 0 || view.ErrorCounts != nil || len(view.Timeline) != 0 || view.Truncated {
		t.Fatalf("clean diagnosis carried entries: %+v", view)
	}
	if _, ok := view.TimingMS["service_uptime"]; !ok {
		t.Fatalf("clean diagnosis is missing service_uptime: %+v", view.TimingMS)
	}
}

func TestDiagnoseReportsOwnRecentFailure(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	failed, apiErr := h.engine.Observe(context.Background(), "agent", "Pbad",
		&protocol.ObserveRequest{Reference: "Pmissing"})
	if apiErr != nil {
		t.Fatalf("observe transport error: %v", apiErr)
	}
	if failed.Error == nil || failed.Error.Code != protocol.CodeOperationUnknown {
		t.Fatalf("fixture failure: %+v", failed)
	}

	result, apiErr := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{Detail: true})
	if apiErr != nil {
		t.Fatalf("diagnose rejected: %v", apiErr)
	}
	view := result.Diagnosis
	if view.Coverage != "session" || view.Summary != "当前会话记录到操作错误" {
		t.Fatalf("own diagnosis: %+v", view)
	}
	if !hasDiagnosisIssue(view, "admission", protocol.CodeOperationUnknown) {
		t.Fatalf("failure issue missing: %+v", view.Issues)
	}
	if len(view.Timeline) == 0 {
		t.Fatalf("failure timeline missing")
	}
	for _, key := range []string{"service_uptime"} {
		if _, ok := view.TimingMS[key]; !ok {
			t.Fatalf("timing %s missing: %+v", key, view.TimingMS)
		}
	}

	// Other agents never see those records.
	other, apiErr := h.engine.Diagnose("other", &protocol.DiagnoseRequest{Detail: true})
	if apiErr != nil {
		t.Fatalf("foreign diagnose rejected: %v", apiErr)
	}
	if other.Diagnosis.Coverage != "own_records" || hasDiagnosisIssue(other.Diagnosis, "admission", protocol.CodeOperationUnknown) {
		t.Fatalf("foreign diagnose leaked records: %+v", other.Diagnosis)
	}
}

func TestDiagnoseReferenceCoverage(t *testing.T) {
	h := newHarness(t)
	start := h.startSession()

	failed, apiErr := h.engine.Start(context.Background(), "agent", "Pstart2")
	if apiErr != nil {
		t.Fatalf("start transport error: %v", apiErr)
	}
	if failed.Outcome != OutcomeNotExecuted {
		t.Fatalf("fixture start should be rejected: %+v", failed)
	}

	byOperation, apiErr := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{
		Reference: "Pstart2", HasRef: true,
	})
	if apiErr != nil {
		t.Fatalf("diagnose operation rejected: %v", apiErr)
	}
	view := byOperation.Diagnosis
	if view.Coverage != "original_record" || view.Operation != "Pstart2" ||
		view.Outcome != OutcomeNotExecuted {
		t.Fatalf("operation diagnosis: %+v", view)
	}
	if !hasDiagnosisIssue(view, "admission", protocol.CodeSessionExists) {
		t.Fatalf("operation issue missing: %+v", view.Issues)
	}
	if _, ok := view.TimingMS["operation"]; !ok {
		t.Fatalf("operation timing missing: %+v", view.TimingMS)
	}
	if view.Summary != "原操作记录到错误" {
		t.Fatalf("operation summary: %q", view.Summary)
	}

	byObservation, apiErr := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{
		Reference: start.Observation.ID, HasRef: true,
	})
	if apiErr != nil {
		t.Fatalf("diagnose observation rejected: %v", apiErr)
	}
	if byObservation.Diagnosis.Coverage != "original_record" ||
		byObservation.Diagnosis.Operation != "" || byObservation.Diagnosis.ErrorCounts != nil ||
		byObservation.Diagnosis.Summary != "原观察记录可用" {
		t.Fatalf("observation diagnosis: %+v", byObservation.Diagnosis)
	}

	unknown, apiErr := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{
		Reference: "Pnever", HasRef: true,
	})
	if apiErr != nil {
		t.Fatalf("unknown diagnose rejected: %v", apiErr)
	}
	if unknown.Diagnosis.Coverage != "record_unavailable" ||
		unknown.Diagnosis.Summary != "未找到可用的原记录" ||
		len(unknown.Diagnosis.Issues) != 0 || unknown.Diagnosis.Truncated {
		t.Fatalf("unknown diagnosis: %+v", unknown.Diagnosis)
	}

	foreign, apiErr := h.engine.Diagnose("other", &protocol.DiagnoseRequest{
		Reference: start.OperationID, HasRef: true,
	})
	if apiErr != nil {
		t.Fatalf("foreign diagnose rejected: %v", apiErr)
	}
	if foreign.Diagnosis.Coverage != "record_unavailable" ||
		foreign.Diagnosis.Operation != "" {
		t.Fatalf("foreign diagnosis leaked records: %+v", foreign.Diagnosis)
	}
}

func TestDiagnoseBudgetDropsOldestAndFlagsTruncation(t *testing.T) {
	view := &protocol.DiagnosisView{
		Summary:  "记录到近期问题",
		Coverage: "own_records", Window: emptyWindowForBudget(),
		TimingMS: map[string]int64{"service_uptime": 1},
	}
	for i := 0; i < 8; i++ {
		view.Issues = append(view.Issues, protocol.DiagnosisIssue{
			Phase: "admission" + string(rune(97+i)), Code: protocol.CodeDeviceBusy,
		})
		view.Timeline = append(view.Timeline, protocol.DiagnosisEvent{
			At: "2026-11-09T00:00:00Z", Tool: "observe", OperationID: "P1", Retained: new(true), Error: protocol.CodeDeviceBusy,
		})
	}
	trimDiagnosisBudget(view, 550)
	encoded, err := protocol.JSON(view)
	if err != nil {
		t.Fatalf("encode diagnosis: %v", err)
	}
	if len(encoded) > 550 {
		t.Fatalf("diagnosis uses %d bytes, budget 550", len(encoded))
	}
	if !view.Truncated {
		t.Fatalf("trimmed diagnosis must report truncated=true")
	}
	if len(view.Timeline) != 0 {
		t.Fatalf("oldest timeline events must be dropped first: %d left", len(view.Timeline))
	}
	if len(view.Issues) == 0 || len(view.Issues) >= 8 {
		t.Fatalf("issues were not bounded: %d", len(view.Issues))
	}

	small := &protocol.DiagnosisView{Summary: "原记录可用", Coverage: "own_records", Window: emptyWindowForBudget()}
	trimDiagnosisBudget(small, maxDiagnosisBytes)
	if small.Truncated {
		t.Fatalf("a small diagnosis must not be truncated")
	}
}

func TestDiagnoseTimelineIsOrdered(t *testing.T) {
	h := newHarness(t)
	h.startSession()
	for i := 0; i < 3; i++ {
		if _, apiErr := h.engine.Observe(context.Background(), "agent",
			"Pf"+string(rune('a'+i)), &protocol.ObserveRequest{Reference: "Pmissing"}); apiErr != nil {
			t.Fatalf("fixture observe transport error: %v", apiErr)
		}
	}
	result, apiErr := h.engine.Diagnose("agent", &protocol.DiagnoseRequest{Detail: true})
	if apiErr != nil {
		t.Fatalf("diagnose rejected: %v", apiErr)
	}
	previous := time.Time{}
	for i, event := range result.Diagnosis.Timeline {
		at := parseDiagnosisTime(t, event.At)
		if i > 0 && at.Before(previous) {
			t.Fatalf("timeline is not oldest-first at %d", i)
		}
		previous = at
	}
}

// ------------------------------------------------------------- notify

func TestNotifySavesWithoutSession(t *testing.T) {
	eng := New(DefaultConfig("instance-test", "agent"), nil, newFakeDevice(),
		&fakeStore{}, &testProjector{builder: observation.NewBuilder()}, testDiffer{})
	result, apiErr := eng.Notify("agent", "", &protocol.NotifyRequest{Title: "标题一", Message: "第一条"})
	if apiErr != nil {
		t.Fatalf("notify rejected: %v", apiErr)
	}
	if result.Outcome != OutcomeExecuted || result.MessageID != "M1" ||
		result.Saved == nil || !*result.Saved {
		t.Fatalf("notify result: %+v", result)
	}
	if result.Notification == nil || result.Notification.State != "queued" ||
		result.Notification.Error != nil {
		t.Fatalf("notify notification branch: %+v", result.Notification)
	}
	if result.Session != nil || result.IncludeSession || result.Cleanup != nil {
		t.Fatalf("notify must not attach a session or cleanup")
	}
	second, apiErr := eng.Notify("agent", "", &protocol.NotifyRequest{Title: "标题二", Message: "第二条"})
	if apiErr != nil {
		t.Fatalf("second notify rejected: %v", apiErr)
	}
	if second.MessageID != "M2" {
		t.Fatalf("message ids must be monotonic, got %q", second.MessageID)
	}
	eng.mu.Lock()
	count := len(eng.messages)
	eng.mu.Unlock()
	if count != 2 {
		t.Fatalf("stored messages %d, want 2", count)
	}
}

func TestNotifyDuplicatePSavesOnce(t *testing.T) {
	eng := New(DefaultConfig("instance-test", "agent"), nil, newFakeDevice(),
		&fakeStore{}, &testProjector{builder: observation.NewBuilder()}, testDiffer{})
	first, apiErr := eng.Notify("agent", "PNdup", &protocol.NotifyRequest{Title: "标题一", Message: "第一条"})
	if apiErr != nil {
		t.Fatalf("first notify rejected: %v", apiErr)
	}
	if first.MessageID != "M1" {
		t.Fatalf("first message id %q", first.MessageID)
	}
	duplicate, apiErr := eng.Notify("agent", "PNdup", &protocol.NotifyRequest{Title: "标题二", Message: "第二条"})
	if apiErr != nil {
		t.Fatalf("duplicate notify rejected: %v", apiErr)
	}
	if duplicate.OperationID != "PNdup" || duplicate.OperationState != OperationFinished ||
		duplicate.Outcome != OutcomeExecuted {
		t.Fatalf("duplicate view: %+v", duplicate)
	}
	eng.mu.Lock()
	count := len(eng.messages)
	storedID := ""
	if count == 1 {
		storedID = eng.messages[0].ID
	}
	eng.mu.Unlock()
	if count != 1 || storedID != "M1" {
		t.Fatalf("duplicate P saved a second message: count=%d id=%q", count, storedID)
	}
}

func TestNotifyCapacityStaysBounded(t *testing.T) {
	eng := New(DefaultConfig("instance-test", "agent"), nil, newFakeDevice(),
		&fakeStore{}, &testProjector{builder: observation.NewBuilder()}, testDiffer{})
	for i := 0; i < 300; i++ {
		if _, apiErr := eng.Notify("agent", "", &protocol.NotifyRequest{Title: "t", Message: "x"}); apiErr != nil {
			t.Fatalf("notify %d rejected: %v", i, apiErr)
		}
	}
	eng.mu.Lock()
	count := len(eng.messages)
	firstID := eng.messages[0].ID
	lastID := eng.messages[count-1].ID
	eng.mu.Unlock()
	if count != maxStoredMessages {
		t.Fatalf("message count %d, want %d", count, maxStoredMessages)
	}
	if firstID != "M45" || lastID != "M300" {
		t.Fatalf("eviction kept %q..%q", firstID, lastID)
	}

	// Repeated large messages must hit the byte bound, not only the count bound.
	large := New(DefaultConfig("instance-test", "agent"), nil, newFakeDevice(),
		&fakeStore{}, &testProjector{builder: observation.NewBuilder()}, testDiffer{})
	long := strings.Repeat("字", protocol.MaxTextRunes)
	for i := 0; i < 90; i++ {
		if _, apiErr := large.Notify("agent", "", &protocol.NotifyRequest{Title: "标", Message: long}); apiErr != nil {
			t.Fatalf("large notify %d rejected: %v", i, apiErr)
		}
	}
	large.mu.Lock()
	count = len(large.messages)
	bytes := large.messageBytes
	lastID = large.messages[count-1].ID
	large.mu.Unlock()
	if bytes > maxStoredMessageBytes || count >= 90 {
		t.Fatalf("byte bound not enforced: count=%d bytes=%d", count, bytes)
	}
	if lastID != "M90" {
		t.Fatalf("last message id %q, want M90", lastID)
	}
}

func TestNotifyRejectsEmptyAndOversizedText(t *testing.T) {
	eng := New(DefaultConfig("instance-test", "agent"), nil, newFakeDevice(),
		&fakeStore{}, &testProjector{builder: observation.NewBuilder()}, testDiffer{})
	for name, req := range map[string]*protocol.NotifyRequest{
		"empty-title":    {Title: "", Message: "ok"},
		"blank-title":    {Title: " \t\n", Message: "ok"},
		"overlong-title": {Title: strings.Repeat("t", protocol.MaxNotifyTitleRunes+1), Message: "ok"},
		"empty-message":  {Title: "ok", Message: ""},
		"blank-message":  {Title: "ok", Message: " \t\n"},
		"overlong-msg":   {Title: "ok", Message: strings.Repeat("x", protocol.MaxTextRunes+1)},
	} {
		got, apiErr := eng.Notify("agent", "", req)
		if apiErr != nil {
			t.Fatalf("%s notify transport error: %v", name, apiErr)
		}
		if got.Error == nil || got.Error.Code != protocol.CodeInvalidRequest ||
			got.Outcome != OutcomeNotExecuted {
			t.Fatalf("%s result: %+v", name, got)
		}
	}
	eng.mu.Lock()
	count := len(eng.messages)
	eng.mu.Unlock()
	if count != 0 {
		t.Fatalf("invalid text stored %d messages", count)
	}
}

func TestNotifyQueuedIsIndependentOfAppState(t *testing.T) {
	h := newHarness(t)
	h.engine.mu.Lock()
	h.engine.app.Notifications = false
	h.engine.mu.Unlock()
	disabled, apiErr := h.engine.Notify("agent", "", &protocol.NotifyRequest{Title: "提醒标题", Message: "提醒"})
	if apiErr != nil {
		t.Fatalf("disabled notify rejected: %v", apiErr)
	}
	if disabled.Saved == nil || !*disabled.Saved || disabled.Notification == nil ||
		disabled.Notification.State != "queued" || disabled.Notification.Error != nil {
		t.Fatalf("disabled app must not change the saved/queued fact: %+v", disabled)
	}

	h.engine.mu.Lock()
	h.engine.app.Notifications = true
	h.engine.app.LastSync = time.Now().Add(-time.Minute)
	h.engine.mu.Unlock()
	stale, apiErr := h.engine.Notify("agent", "", &protocol.NotifyRequest{Title: "提醒标题", Message: "提醒"})
	if apiErr != nil {
		t.Fatalf("stale notify rejected: %v", apiErr)
	}
	if stale.Saved == nil || !*stale.Saved || stale.Notification == nil ||
		stale.Notification.State != "queued" || stale.Notification.Error != nil {
		t.Fatalf("stale app must not change the saved/queued fact: %+v", stale)
	}
}

type lockedBuffer struct {
	mu     sync.Mutex
	buffer strings.Builder
}

func (b *lockedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(data)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

func TestNotifyNeverLogsMessageText(t *testing.T) {
	out := &lockedBuffer{}
	logger := eventlog.New(out, "instance-test")
	eng := New(DefaultConfig("instance-test", "agent"), logger, newFakeDevice(),
		&fakeStore{}, &testProjector{builder: observation.NewBuilder()}, testDiffer{})
	secretTitle := "敏感标题-不要出现在日志"
	secret := "敏感消息-不要出现在日志"
	result, apiErr := eng.Notify("agent", "", &protocol.NotifyRequest{Title: secretTitle, Message: secret})
	if apiErr != nil {
		t.Fatalf("notify rejected: %v", apiErr)
	}
	if result.Error != nil {
		t.Fatalf("notify returned an unexpected error: %+v", result.Error)
	}
	if result.Notification == nil || result.Notification.State != "queued" ||
		result.Notification.Error != nil {
		t.Fatalf("notification branch must only state the queued fact: %+v", result.Notification)
	}
	logger.Close()
	logged := out.String()
	if logged == "" {
		t.Fatalf("expected a bounded notify event")
	}
	if strings.Contains(logged, secretTitle) || strings.Contains(logged, "敏感标题") ||
		strings.Contains(logged, secret) || strings.Contains(logged, "敏感消息") {
		t.Fatalf("log leaked the message title or text")
	}
	if findEngineEvent(parseEngineEvents(t, logged), "notify.saved", nil) == nil {
		t.Fatalf("bounded notify event missing")
	}
	eng.mu.Lock()
	count := len(eng.messages)
	eng.mu.Unlock()
	if count != 1 {
		t.Fatalf("stored messages %d, want 1", count)
	}
}

func emptyWindowForBudget() *protocol.DiagnosisWindow {
	return &protocol.DiagnosisWindow{Stats: protocol.DiagnosisStats{Coverage: "retained_records"}, Tools: map[string]uint64{}}
}
