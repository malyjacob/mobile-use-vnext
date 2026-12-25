package protocol

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"unicode/utf8"
)

// Query counts describe the entire frame. Each unknown requires a state
// predicate, and only a bounded prefix of unknown refs is transmitted.
func queryCounts(total int, targetTotal *int, unknown []string, unknownTotal *int) (int, error) {
	u := 0
	if unknownTotal != nil {
		u = *unknownTotal
		if u <= 0 || targetTotal == nil {
			return 0, fmt.Errorf("invalid unknown_total")
		}
	}
	if total < 0 || targetTotal != nil && (*targetTotal < total || *targetTotal-total < u) {
		return 0, fmt.Errorf("inconsistent target_total and total")
	}
	if len(unknown) != min(u, QueryRefLimit) || (u == 0 && unknown != nil) || !distinctQueryRefs(unknown) {
		return 0, fmt.Errorf("invalid unknown refs")
	}
	return u, nil
}

func distinctQueryRefs(refs []string) bool {
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		if !ValidPublicRef(ref) || seen[ref] {
			return false
		}
		seen[ref] = true
	}
	return true
}

// QueryCondition evaluates a readable compact snapshot. Unique counts the
// entire target set before applying the state filter. A known mismatch also
// disproves uniqueness when there are other, unknown candidates.
func QueryCondition(until string, targets, matches, unknown int) string {
	if until == WaitTriggerUnique && targets != 1 {
		return WaitConditionUnmet
	}
	if matches == 0 && unknown != 0 {
		return WaitConditionUnknown
	}
	if (matches == 0) == (until == WaitTriggerAbsent) {
		return WaitConditionMet
	}
	return WaitConditionUnmet
}

// Validate checks published and replayable wait facts, without requiring a
// tree alongside the facts. The caller can compare an available O separately.
func (w *WaitResult) Validate() error {
	if w == nil || w.ElapsedMS < 0 {
		return fmt.Errorf("invalid wait duration")
	}
	switch w.Trigger {
	case WaitTriggerExists, WaitTriggerAbsent, WaitTriggerUnique, WaitTriggerTimeout:
	case WaitTriggerStable, WaitTriggerElapsed:
		if w.ObservationID != "" {
			return fmt.Errorf("non-target wait cannot report a target frame")
		}
	default:
		return fmt.Errorf("invalid wait.trigger")
	}
	if w.ObservationID != "" {
		if checkReference(w.ObservationID) != nil || w.ObservationID[0] != 'O' {
			return fmt.Errorf("invalid wait.observation_id")
		}
		switch w.Condition {
		case WaitConditionMet, WaitConditionUnmet, WaitConditionUnknown:
		default:
			return fmt.Errorf("invalid wait.condition")
		}
	} else if w.Condition != "" || w.Matches != nil {
		return fmt.Errorf("wait target facts require observation_id")
	}
	if w.Matches == nil {
		if w.Total != nil || w.TargetTotal != nil || w.Unknown != nil || w.UnknownTotal != nil || w.Truncated ||
			(w.Condition != "" && w.Condition != WaitConditionUnknown) {
			return fmt.Errorf("wait without readable target frame cannot report counts")
		}
		return nil
	}
	if w.Total == nil || len(w.Matches) != min(*w.Total, QueryRefLimit) || !distinctQueryRefs(w.Matches) {
		return fmt.Errorf("invalid wait.matches")
	}
	u, err := queryCounts(*w.Total, w.TargetTotal, w.Unknown, w.UnknownTotal)
	if err != nil {
		return err
	}
	for _, ref := range w.Unknown {
		if slices.Contains(w.Matches, ref) {
			return fmt.Errorf("wait unknown also appears in matches")
		}
	}
	if w.Truncated != (*w.Total > QueryRefLimit || u > QueryRefLimit) {
		return fmt.Errorf("inconsistent wait.truncated")
	}
	// A timeout does not encode which predicate the caller requested.
	if w.Trigger != WaitTriggerTimeout {
		t := *w.Total
		if w.TargetTotal != nil {
			t = *w.TargetTotal
		}
		if w.Condition != QueryCondition(w.Trigger, t, *w.Total, u) {
			return fmt.Errorf("wait.condition conflicts with target counts")
		}
	} else if w.Condition == WaitConditionUnknown && (u == 0 || *w.Total > 0) {
		return fmt.Errorf("inconsistent unknown wait condition")
	}
	return nil
}

// The two post-action plans cannot both run. Replays retain the original
// wait fact without attaching the old tree.
func validateWaitBinding(w *WaitResult, o *Observation, watch *ActWatchResult) error {
	if w != nil && watch != nil {
		return fmt.Errorf("wait and act_watch are mutually exclusive")
	}
	if w == nil || o == nil {
		return nil
	}
	if w.ObservationID != "" && w.ObservationID != o.ID {
		return fmt.Errorf("wait target refs belong to a different observation")
	}
	if o.ID != "" && w.ObservationID == "" {
		switch w.Trigger {
		case WaitTriggerExists, WaitTriggerAbsent, WaitTriggerUnique:
			return fmt.Errorf("target trigger missing observation binding")
		}
	}
	return nil
}

// inspectionContent is shared by the budget trial and final encoder. The tree
// branch charges only its nested tree. Both detail branches charge all fields
// below, including an empty block list and zero-valued required counters.
type inspectionContent struct {
	Scope        string             `json:"scope"`
	Tree         *ReadTree          `json:"tree,omitzero"`
	View         string             `json:"view,omitzero"`
	Matches      *int               `json:"matches,omitzero"`
	Total        *int               `json:"total,omitzero"`
	TargetTotal  *int               `json:"target_total,omitzero"`
	Unknown      []string           `json:"unknown,omitzero"`
	UnknownTotal *int               `json:"unknown_total,omitzero"`
	Truncated    *bool              `json:"truncated,omitzero"`
	Blocks       *[]InspectionBlock `json:"blocks,omitzero"`
}

func (v *InspectionView) content() inspectionContent {
	if v.Scope == "tree" {
		return inspectionContent{Scope: v.Scope, Tree: v.Tree}
	}
	return inspectionContent{Scope: v.Scope, View: v.View, Matches: &v.Matches, Total: &v.Total,
		TargetTotal: v.TargetTotal, Unknown: v.Unknown, UnknownTotal: v.UnknownTotal, Truncated: &v.Truncated, Blocks: &v.Blocks}
}

// ContentSize measures the exact canonical bytes of a trial selection. Trials
// may still be filling marks or reserving context flags, so only the final
// response is checked for consistency.
func (v *InspectionView) ContentSize() (int, error) {
	var charged any = v.content()
	if v.Scope == "tree" {
		charged = v.Tree
	}
	data, err := JSON(charged)
	return len(data), err
}

// MarshalJSONTo writes the source metadata once, outside the detail budget.
func (v *InspectionView) MarshalJSONTo(enc *jsontext.Encoder) error {
	if v == nil {
		return writeNull(enc)
	}
	if err := v.Validate(); err != nil {
		return err
	}
	return MarshalJSONTo(enc, struct {
		ObservationID string `json:"observation_id"`
		Origin        string `json:"origin"`
		Revision      int    `json:"revision"`
		CapturedAt    string `json:"captured_at"`
		inspectionContent
	}{v.ObservationID, v.Origin, v.Revision, v.CapturedAt, v.content()})
}

// Validate checks branch shape, delivery counts and all relationships that
// can be verified without access to the retained observation.
func (v *InspectionView) Validate() error {
	if v == nil {
		return fmt.Errorf("missing inspection")
	}
	switch v.Scope {
	case "tree":
		if v.Tree == nil || v.Tree.View != ViewDetailed || v.View != "" || v.Blocks != nil || v.Matches != 0 || v.Total != 0 ||
			v.Truncated || v.TargetTotal != nil || v.Unknown != nil || v.UnknownTotal != nil {
			return fmt.Errorf("tree inspection requires only a detailed complete tree")
		}
		return v.Tree.Validate()
	case "ref", "target":
		if v.Tree != nil || v.View != ViewDetailed || len(v.Blocks) > InspectionBlockLimit {
			return fmt.Errorf("invalid detailed inspection blocks")
		}
	default:
		return fmt.Errorf("invalid inspection scope")
	}
	u, err := queryCounts(v.Total, v.TargetTotal, v.Unknown, v.UnknownTotal)
	if err != nil {
		return err
	}
	if v.Scope == "ref" && (len(v.Blocks) != 1 || v.Matches != 1 || v.Total != 1 || v.TargetTotal != nil) {
		return fmt.Errorf("ref inspection must describe one object")
	}
	seen := make(map[string]bool)
	matches, unknown := 0, 0
	// Prefix refs may be outside the selected blocks. Whenever their nodes
	// are expanded they must appear as unknown marks, in the same order.
	prefix := 0
	listed := make(map[string]bool, len(v.Unknown))
	for i := range v.Blocks {
		block := &v.Blocks[i]
		if err := block.validate(v.Scope, seen); err != nil {
			return err
		}
		for _, mark := range block.Marks {
			if mark.Kind == "match" {
				matches++
				continue
			}
			unknown++
			if position := slices.Index(v.Unknown, mark.Ref); position >= 0 {
				if position < prefix {
					return fmt.Errorf("unknown marks out of order")
				}
				prefix = position + 1
				listed[mark.Ref] = true
			} else if u <= QueryRefLimit {
				return fmt.Errorf("unlisted unknown mark")
			} else {
				// Past the transmitted prefix, no earlier unknown can follow.
				prefix = QueryRefLimit
			}
		}
	}
	for _, ref := range v.Unknown {
		if seen[ref] && !listed[ref] {
			return fmt.Errorf("unknown node missing mark")
		}
	}
	// Unlisted marks can use only the unknown tail omitted from the prefix.
	if matches != v.Matches || matches > v.Total || unknown-len(listed) > u-len(v.Unknown) || (v.Total > 0 && matches == 0) ||
		(u > 0 && len(v.Blocks) == 0) || v.Truncated != (matches < v.Total || unknown < u || u > QueryRefLimit) {
		return fmt.Errorf("inconsistent inspection summary")
	}
	return nil
}

func (b *InspectionBlock) validate(scope string, seen map[string]bool) error {
	if b.Root == nil || len(b.Marks) == 0 || b.Marks[0].Ref != b.Root.Ref {
		return fmt.Errorf("inspection block must start with its root mark")
	}
	if err := validateReadDefinition(ViewDetailed, b.Root, seen); err != nil {
		return err
	}
	// Subtree membership and preorder can both be checked in linear time by
	// indexing each detailed node once before visiting any marks.
	type span struct {
		start, end int
		queryable  bool
	}
	spans := make(map[string]span)
	var walk func(*ReadNode) error
	walk = func(n *ReadNode) error {
		if n.IsChain() || !ValidPublicRef(n.Ref) || !n.Role.Valid() {
			return fmt.Errorf("invalid detailed node")
		}
		s := span{start: len(spans), queryable: !n.Context && n.Role != RoleRoot}
		spans[n.Ref] = s
		for _, c := range n.Children {
			if err := walk(c); err != nil {
				return err
			}
		}
		s.end = len(spans)
		spans[n.Ref] = s
		return nil
	}
	if err := walk(b.Root); err != nil {
		return err
	}
	last := -1
	for _, mark := range b.Marks {
		s, ok := spans[mark.Ref]
		if !ok || s.start <= last || mark.Kind != "match" && mark.Kind != "unknown" ||
			len(mark.Hit) == 0 || !distinctQueryRefs(mark.Hit) {
			return fmt.Errorf("invalid inspection mark")
		}
		if scope == "target" && !s.queryable {
			return fmt.Errorf("non-queryable target mark")
		}
		if scope == "ref" && (len(mark.Hit) != 1 || mark.Hit[0] != mark.Ref) {
			return fmt.Errorf("invalid ref mark source")
		}
		for _, ref := range mark.Hit {
			if source, ok := spans[ref]; !ok || source.start < s.start || source.start >= s.end {
				return fmt.Errorf("mark source outside subtree")
			}
		}
		last = s.start
	}
	last = -1
	for i, c := range b.Context {
		position := slices.Index([]string{"parent", "before", "after"}, c.Relation)
		length := utf8.RuneCountInString(c.Text)
		if position <= last || !ValidPublicRef(c.Ref) || !c.Role.Valid() || c.Role == RoleRoot ||
			position > 0 && (c.Text == "" || c.Role == RoleInput) || length > InspectionContextRunes || c.Shortened && length != InspectionContextRunes {
			return fmt.Errorf("invalid inspection context")
		}
		if _, inside := spans[c.Ref]; inside {
			return fmt.Errorf("context inside own block")
		}
		for _, prev := range b.Context[:i] {
			if prev.Ref == c.Ref {
				return fmt.Errorf("duplicate context ref")
			}
		}
		last = position
	}
	return nil
}
