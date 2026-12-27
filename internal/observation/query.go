package observation

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Query describes objects in a single complete compact snapshot. A compiled
// query is reusable across previews but never associates refs across frames.
type Query struct {
	target protocol.QueryTarget
	state  protocol.QueryState
	folded string
	re     *regexp.Regexp
}

// CompileQuery validates both filters. A wait without a condition has no query.
func CompileQuery(target *protocol.QueryTarget, state *protocol.QueryState) (*Query, *protocol.APIError) {
	re, err := protocol.ValidateQuery(target, state)
	if err != nil || target == nil {
		return nil, err
	}
	q := &Query{target: *target, re: re}
	if state != nil {
		q.state = *state
	}
	if re == nil {
		q.folded = foldText(target.Text)
	}
	return q, nil
}

// QueryResult counts objects before and after filtering by state. Only the
// first QueryRefLimit refs in each class are retained for bounded summaries.
// Inspection additionally collects all match and unknown marks in tree order.
type QueryResult struct {
	Readable                         bool
	TargetTotal, Total, UnknownTotal int
	Matches, Unknown                 []string
	Marks                            []protocol.InspectionMark
}

// Condition reports the current frame alone, independently of the wait's
// time limit, stability gate or reason for exiting.
func (r QueryResult) Condition(until string) string {
	if !r.Readable {
		return protocol.WaitConditionUnknown
	}
	return protocol.QueryCondition(until, r.TargetTotal, r.Total, r.UnknownTotal)
}

// Evaluate inspects the complete compact snapshot, never just its delta.
func (q *Query) Evaluate(compact *protocol.ReadTree) QueryResult {
	result, _ := q.EvaluateContext(context.Background(), compact)
	return result
}

// EvaluateContext permits a long poll pass to stop between objects.
func (q *Query) EvaluateContext(ctx context.Context, compact *protocol.ReadTree) (QueryResult, error) {
	return q.scan(ctx, compact, nil)
}

// Inspect verifies text sources against the retained snapshot. Never infer
// ownership from equal text or proximity in a different tree.
func (q *Query) Inspect(tree *protocol.Tree, compact *protocol.ReadTree) (QueryResult, error) {
	return q.InspectWithDecorations(tree, compact, nil)
}

func (q *Query) InspectWithDecorations(tree *protocol.Tree, compact *protocol.ReadTree, d map[string][]int) (QueryResult, error) {
	origins := make(labelOrigins)
	if q.target.Text != "" {
		check := compactWithOrigins(tree, origins, d)
		if compact == nil || check == nil || check.View != compact.View ||
			check.Scope != compact.Scope || check.Format != compact.Format ||
			!equalReadNode(compact.Root, check.Root) {
			return QueryResult{}, errors.New("observation: inconsistent compact projection")
		}
	}
	return q.scan(context.Background(), compact, origins)
}

func (q *Query) scan(ctx context.Context, compact *protocol.ReadTree, origins labelOrigins) (QueryResult, error) {
	r := QueryResult{Matches: []string{}}
	if compact == nil || compact.View != protocol.ViewCompact || compact.Root == nil {
		return r, nil
	}
	// A projected snapshot has one ordinary definition per ref. Traversing
	// definitions once counts each object once, even for repeated labels.
	var visit func(n *protocol.ReadNode) error
	visit = func(n *protocol.ReadNode) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if n == nil {
			return nil
		}
		if !n.Context && n.Role != protocol.RoleRoot {
			r.Readable = true
			if ok, hits := q.targetHits(n, origins); ok {
				r.TargetTotal++
				kind := q.stateKind(n)
				switch kind {
				case "match":
					r.Total++
					if len(r.Matches) < protocol.QueryRefLimit {
						r.Matches = append(r.Matches, n.Ref)
					}
				case "unknown":
					r.UnknownTotal++
					if len(r.Unknown) < protocol.QueryRefLimit {
						r.Unknown = append(r.Unknown, n.Ref)
					}
				}
				if origins != nil && kind != "" {
					r.Marks = append(r.Marks, protocol.InspectionMark{Kind: kind, Ref: n.Ref, Hit: hits})
				}
			}
		}
		for _, child := range n.Children {
			if err := visit(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(compact.Root); err != nil {
		return QueryResult{}, err
	}
	return r, nil
}

func (q *Query) textMatches(segment string) bool {
	if q.re != nil {
		return q.re.MatchString(segment)
	}
	folded := foldText(segment)
	if q.target.Match == protocol.QueryMatchExact {
		return folded == q.folded
	}
	return strings.Contains(folded, q.folded)
}

func (q *Query) targetHits(n *protocol.ReadNode, origins labelOrigins) (bool, []string) {
	if (q.target.Role != "" && q.target.Role != n.Role) ||
		(q.target.Action != "" && !hasReadAction(n.Actions, q.target.Action)) {
		return false, nil
	}
	var hits []string
	if q.target.Text == "" {
		if origins != nil {
			hits = []string{n.Ref}
		}
		return true, hits
	}
	if n.Protected != nil && *n.Protected {
		return false, nil
	}
	// Parts belonging to the same source are consecutive. Hoisted labels
	// come from distinct passive leaves in preorder, and an object with
	// hoisted labels never carries a value or hint.
	add := func(ref string) {
		if len(hits) == 0 || hits[len(hits)-1] != ref {
			hits = append(hits, ref)
		}
	}
	for i, part := range n.Label {
		if !q.textMatches(part) {
			continue
		}
		if origins == nil {
			return true, nil
		}
		if refs := origins[n.Ref]; refs != nil {
			add(refs[i])
		} else {
			add(n.Ref)
		}
	}
	for _, field := range []*string{n.Value, n.Hint} {
		if field != nil && q.textMatches(*field) {
			if origins == nil {
				return true, nil
			}
			add(n.Ref)
			break
		}
	}
	return len(hits) > 0, hits
}

// A known mismatch wins even when a different requested field is unknown.
func (q *Query) stateKind(n *protocol.ReadNode) string {
	kind := "match"
	for _, f := range [...]struct{ want, got *bool }{
		{q.state.Checked, n.Checked}, {q.state.Selected, n.Selected},
		{q.state.Enabled, n.Enabled}, {q.state.Focused, n.Focused},
	} {
		switch {
		case f.want == nil:
		case f.got == nil:
			kind = "unknown"
		case *f.want != *f.got:
			return ""
		}
	}
	if q.state.Value != nil {
		switch {
		case n.Role != protocol.RoleInput:
			return ""
		case n.Value == nil || n.Protected != nil && *n.Protected:
			kind = "unknown"
		case *q.state.Value != *n.Value:
			return ""
		}
	}
	return kind
}

// foldExpansions covers the common full-casefold expansions that simple case
// folding cannot express (Latin, ligatures and the Armenian ligatures). The
// replacement text is already in the lowercase form produced by foldRune.
var foldExpansions = map[rune]string{
	'ß': "ss", 'ẞ': "ss", 'İ': "i\u0307",
	'ŉ': "\u02bcn", 'ǰ': "j\u030c",
	'ẖ': "h\u0331", 'ẗ': "t\u0308", 'ẘ': "w\u030a", 'ẙ': "y\u030a",
	'ẚ': "a\u02be",
	'ﬀ': "ff", 'ﬁ': "fi", 'ﬂ': "fl", 'ﬃ': "ffi", 'ﬄ': "ffl",
	'ﬅ': "st", 'ﬆ': "st",
	'ﬓ': "մն", 'ﬔ': "մե", 'ﬕ': "մի", 'ﬖ': "վն", 'ﬗ': "մխ",
}

// foldText returns the Unicode case-folded form used by literal queries. Simple
// folding is canonicalized to the smallest rune of its fold orbit and lowered,
// and the common multi-rune full-fold expansions are applied explicitly. This
// is still a literal substring test: no regular expression or selector
// language.
func foldText(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for _, r := range value {
		if expansion, ok := foldExpansions[r]; ok {
			b.WriteString(expansion)
			continue
		}
		b.WriteRune(foldRune(r))
	}
	return b.String()
}

// foldRune returns the lowercase representative of r under simple case
// folding. Both sides of a comparison use the same representative, so the
// choice of representative does not change matching, and expansion text can be
// written in the same lowercase form.
func foldRune(r rune) rune {
	minimum := r
	for folded := unicode.SimpleFold(r); folded != r; folded = unicode.SimpleFold(folded) {
		if folded < minimum {
			minimum = folded
		}
	}
	return unicode.ToLower(minimum)
}
