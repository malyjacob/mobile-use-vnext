package engine

import (
	"cmp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/observation"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// inspectionSource is the immutable reading material of one retained
// observation. It is copied out under the state lock; the tree it points at is
// immutable, so traversal and encoding happen without holding e.mu.
type inspectionSource struct {
	decorations map[string][]int
	id          string
	origin      string
	revision    int
	epoch       int64
	capturedAt  time.Time
	tree        *protocol.Tree
	compact     *protocol.ReadTree
}

// Inspect returns historical reading material for one retained observation. It
// performs no device I/O, takes no work position, confirms no
// baseline and allocates no observation or operation. The historical view is
// always detailed: every retained public field and every known rectangle is
// expanded, no chain is folded and no geometry is hidden.
func (e *Engine) Inspect(agent string, req *protocol.InspectRequest) (*protocol.Result, *protocol.APIError) {
	if req == nil {
		return nil, protocol.Invalid("inspect 请求缺失")
	}
	if apiErr := req.ValidateOptions(); apiErr != nil {
		return nil, apiErr
	}
	matcher, apiErr := observation.CompileQuery(req.Target, req.State)
	if apiErr != nil {
		return nil, apiErr
	}
	source, apiErr := e.inspectionSource(agent, req.Reference)
	if apiErr != nil {
		return inspectErrorResult(apiErr, inspectRequestScope(req)), nil
	}
	formatter := e.publicTimeFormatterSnapshot()
	view := &protocol.InspectionView{
		ObservationID: source.id,
		Origin:        source.origin,
		Revision:      source.revision,
		CapturedAt:    formatter.format(source.capturedAt),
	}
	if req.Target == nil && req.Ref == "" {
		apiErr = e.inspectionTree(view, source.tree.Root)
	} else {
		apiErr = e.inspectObjects(view, source, req, matcher)
	}
	if apiErr != nil {
		return inspectErrorResult(apiErr, inspectRequestScope(req)), nil
	}
	// The historical material stays readable even when the session ended while
	// the tree was traversed. Only a successful read whose source observation
	// still belongs to this caller's current live session renews that lease.
	e.mu.Lock()
	if current := e.observations[source.id]; current != nil && current.SessionEpoch == source.epoch {
		e.renewCurrentSessionLocked(e.sessionByEpochLocked(source.epoch), time.Now())
	}
	e.mu.Unlock()
	return &protocol.Result{Inspection: view}, nil
}

func inspectRequestScope(req *protocol.InspectRequest) string {
	if req == nil {
		return "tree"
	}
	if req.Ref != "" {
		return "ref"
	}
	if req.Target != nil {
		return "target"
	}
	return "tree"
}

func inspectErrorResult(apiErr *protocol.APIError, scope string) *protocol.Result {
	status := apiErr.HTTPStatus
	if status == 0 {
		status = protocol.Status(apiErr.Code)
	}
	return &protocol.Result{
		Error:      apiErr.Public(),
		HTTPStatus: status,
		Recovery: planRecovery(recoveryFacts{
			Tool:         "inspect",
			ErrorCode:    apiErr.Code,
			InspectScope: scope,
		}),
	}
}

// inspectionSource resolves one observation by id and ownership. Every status
// (ready/claimed/retired/expired) stays readable while its tree is retained.
func (e *Engine) inspectionSource(agent, observationID string) (*inspectionSource, *protocol.APIError) {
	e.mu.Lock()
	defer e.mu.Unlock()
	obs := e.observations[observationID]
	if obs == nil || obs.Agent != agent {
		return nil, protocol.NewError(409, protocol.CodeObservationGone, "原观察不可用")
	}
	tree := obs.tree()
	if tree == nil || tree.Root == nil {
		return nil, protocol.NewError(409, protocol.CodeContentUnavailable, "原观察内容已不可用；重新 observe 只能获取当前新屏，无法复原历史页面")
	}
	return &inspectionSource{
		id: obs.ID, origin: obs.Origin, revision: obs.Revision, epoch: obs.SessionEpoch,
		capturedAt: obs.CapturedAt, tree: tree, decorations: obs.Projection.DecorationSource, compact: obs.Compact,
	}, nil
}

// inspectionTree returns the complete detailed tree within the full-tree
// budget. The budget is measured on the detailed public encoding, never on the
// compact observation encoding.
func (e *Engine) inspectionTree(view *protocol.InspectionView, root *protocol.Node) *protocol.APIError {
	tree := observation.ProjectDetailedTree(&protocol.Tree{
		Format: "full", Scope: protocol.Scope, Root: root,
	})
	if tree == nil || tree.Validate() != nil {
		return protocol.Internal()
	}
	encoded, err := protocol.JSON(tree)
	if err != nil {
		return protocol.Internal()
	}
	if len(encoded) > e.cfg.MaxFullTreeBytes {
		return inspectionTooLarge(e.cfg.MaxFullTreeBytes)
	}
	view.Scope = "tree"
	view.Tree = tree
	return nil
}

// A candidate covers a half-open interval in the preorder of marks. Build
// intervals before copying any subtree, even if every nested node matches.
type inspectionCandidate struct {
	node, parent      *protocol.Node
	child, start, end int
}

func inspectionCandidates(root *protocol.Node, marks []protocol.InspectionMark) ([]inspectionCandidate, bool) {
	// Compact projection preserves the order and identity of retained nodes.
	// A missed ref must never silently attach to the next detailed node.
	candidates := make([]inspectionCandidate, 0, len(marks))
	var walk func(*protocol.Node, *protocol.Node, int)
	walk = func(node, parent *protocol.Node, child int) {
		i := len(candidates)
		if node == nil || i == len(marks) {
			return
		}
		marked := node.Ref == marks[i].Ref
		if marked {
			candidates = append(candidates, inspectionCandidate{node: node, parent: parent, child: child, start: i})
		}
		for j, n := range node.Children {
			walk(n, node, j)
		}
		if marked {
			candidates[i].end = len(candidates)
		}
	}
	walk(root, nil, 0)
	return candidates, len(candidates) == len(marks)
}

func (e *Engine) inspectObjects(view *protocol.InspectionView, source *inspectionSource, req *protocol.InspectRequest, matcher *observation.Query) *protocol.APIError {
	view.View = protocol.ViewDetailed
	var marks []protocol.InspectionMark
	if req.Ref != "" {
		view.Scope, view.Total = "ref", 1
		marks = []protocol.InspectionMark{{Kind: "match", Ref: req.Ref, Hit: []string{req.Ref}}}
	} else {
		view.Scope = "target"
		if source.compact == nil {
			return protocol.Internal()
		}
		q, err := matcher.InspectWithDecorations(source.tree, source.compact, source.decorations)
		if err != nil {
			return protocol.Internal()
		}
		view.Total, marks = q.Total, q.Marks
		if req.State != nil {
			view.TargetTotal = new(q.TargetTotal)
		}
		if q.UnknownTotal > 0 {
			view.Unknown, view.UnknownTotal = q.Unknown, new(q.UnknownTotal)
		}
	}
	candidates, ok := inspectionCandidates(source.tree.Root, marks)
	if !ok {
		if req.Ref != "" {
			return protocol.NewError(409, protocol.CodeNodeNotFound, "原节点不在该观察中")
		}
		return protocol.Internal()
	}
	return selectInspectionBlocks(view, candidates, marks, e.cfg.MaxInspectionUnitBytes)
}

type inspectionSelection struct {
	candidate inspectionCandidate
	block     protocol.InspectionBlock
	context   []protocol.InspectionContext
}

// Keep the selection in detailed tree order even though matches get first
// choice. Trying an unknown ancestor may replace several previously chosen
// descendants. Never mutate the last fitting selection on a failed trial.
func selectInspectionBlocks(view *protocol.InspectionView, candidates []inspectionCandidate, marks []protocol.InspectionMark, limit int) *protocol.APIError {
	var selected []inspectionSelection
	view.Blocks = []protocol.InspectionBlock{}
selectRoots:
	for _, kind := range []string{"match", "unknown"} {
		for i := 0; i < len(candidates); {
			if len(selected) == protocol.InspectionBlockLimit {
				break selectRoots
			}
			c := candidates[i]
			if marks[i].Kind != kind {
				i++
				continue
			}
			i = c.end
			if slices.ContainsFunc(selected, func(s inspectionSelection) bool {
				return s.candidate.start <= c.start && c.start < s.candidate.end
			}) {
				continue
			}
			trial := make([]inspectionSelection, 0, len(selected)+1)
			for _, old := range selected {
				if old.candidate.start < c.start || old.candidate.start >= c.end {
					trial = append(trial, old)
				}
			}
			context := c.summaries()
			trial = append(trial, inspectionSelection{candidate: c, context: context, block: protocol.InspectionBlock{
				Root: observation.ProjectDetailedNode(c.node), Marks: marks[c.start:c.end], ContextTruncated: len(context) > 0,
			}})
			slices.SortFunc(trial, func(a, b inspectionSelection) int { return cmp.Compare(a.candidate.start, b.candidate.start) })
			next := *view
			next.Blocks = make([]protocol.InspectionBlock, len(trial))
			next.Matches = 0
			displayed := 0
			for j, s := range trial {
				next.Blocks[j] = s.block
				displayed += len(s.block.Marks)
				for _, mark := range s.block.Marks {
					if mark.Kind == "match" {
						next.Matches++
					}
				}
			}
			next.Truncated = displayed < len(marks) || (view.UnknownTotal != nil && *view.UnknownTotal > len(view.Unknown))
			size, err := next.ContentSize()
			if err != nil {
				return protocol.Internal()
			}
			if size > limit {
				if len(selected) == 0 {
					return inspectionTooLarge(limit)
				}
				break selectRoots
			}
			*view, selected = next, trial
		}
	}
	// Only optional summaries can be clipped. The flag was reserved as part
	// of each mandatory block, including when no summary fits.
	for i, s := range selected {
		b := &view.Blocks[i]
		for _, row := range s.context {
			b.Context = append(b.Context, row)
			b.ContextTruncated = len(b.Context) < len(s.context)
			size, err := view.ContentSize()
			if err != nil {
				return protocol.Internal()
			}
			if size > limit {
				b.Context = b.Context[:len(b.Context)-1]
				if len(b.Context) == 0 {
					b.Context = nil
				}
				b.ContextTruncated = true
			}
		}
	}
	size, err := view.ContentSize()
	if err != nil {
		return protocol.Internal()
	}
	if size > limit {
		return inspectionTooLarge(limit)
	}
	return nil
}

func (c inspectionCandidate) summaries() []protocol.InspectionContext {
	p := c.parent
	if p == nil {
		return nil
	}
	var summaries []protocol.InspectionContext
	if p.Role != protocol.RoleRoot && !p.Context {
		summaries = append(summaries, inspectionSummary("parent", p))
	}
	for _, step := range []int{-1, 1} {
		relation := "before"
		if step > 0 {
			relation = "after"
		}
		for j := c.child + step; j >= 0 && j < len(p.Children); j += step {
			n := p.Children[j]
			if n == nil || len(n.Children) > 0 || len(n.Actions) > 0 || n.Role == protocol.RoleInput || n.Context || n.Protected != nil && *n.Protected {
				break
			}
			row := inspectionSummary(relation, n)
			if row.Text != "" {
				summaries = append(summaries, row)
				break
			}
		}
	}
	return summaries
}

func inspectionSummary(relation string, n *protocol.Node) protocol.InspectionContext {
	row := protocol.InspectionContext{Relation: relation, Ref: n.Ref, Role: n.Role}
	if n.Protected != nil && *n.Protected {
		return row
	}
	for _, label := range n.Label {
		if strings.TrimSpace(label) == "" {
			continue
		}
		row.Text = label
		if utf8.RuneCountInString(label) > protocol.InspectionContextRunes {
			row.Text = string([]rune(label)[:protocol.InspectionContextRunes])
			row.Shortened = true
		}
		break
	}
	return row
}

// inspectionTooLarge reports one required unit that cannot fit its budget.
func inspectionTooLarge(limit int) *protocol.APIError {
	return protocol.NewError(409, protocol.CodeInspectionTooLarge, "所需内容超过补看预算；请改用 ref 或更窄的 target 缩小范围").
		WithDetail("limit", limit)
}
