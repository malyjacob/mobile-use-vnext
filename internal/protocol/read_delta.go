package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"sort"
)

// ReadDelta declares the final compact tree relative to one named full O.
// Updates replace only the node's own fields. An omitted parent inherits its
// original children, while an empty list clears them.
type ReadDelta struct {
	Format   string                 `json:"format"`
	Base     string                 `json:"base"`
	View     string                 `json:"view"`
	Updates  []*ReadNode            `json:"updates,omitempty"`
	Children map[string][]ReadChild `json:"children,omitempty"`
}

// ReadChild is one of a new definition, a run of baseline refs, or the
// remaining baseline children of an existing parent. Only a new definition
// can have nested children, and those belong here rather than in Node.
type ReadChild struct {
	Node     *ReadNode
	Children []ReadChild
	Refs     []string
	Rest     bool
	Except   []string
}

// ValidObservationID checks the complete O token shared by JSON and text.
func ValidObservationID(value string) bool {
	if len(value) < 2 || len(value) > MaxReferenceLen || value[0] != 'O' {
		return false
	}
	for _, c := range value {
		if c <= ' ' || c >= 127 || c == '=' || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}

// LessPublicRef compares validated n-prefixed decimal refs without overflow.
func LessPublicRef(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

// ParentRefs gives both encoders the same deterministic parent order.
func (d *ReadDelta) ParentRefs() []string {
	refs := make([]string, 0, len(d.Children))
	for ref := range d.Children {
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(i, j int) bool { return LessPublicRef(refs[i], refs[j]) })
	return refs
}

// IsEmpty reports whether the target equals the named baseline.
func (d *ReadDelta) IsEmpty() bool {
	return len(d.Updates) == 0 && len(d.Children) == 0
}

// Validate checks everything that can be established without the baseline.
// Membership, inherited edges, survival and role continuity require ReadApply.
func (d *ReadDelta) Validate() error {
	if d == nil || d.Format != "delta" || d.View != ViewCompact || !ValidObservationID(d.Base) {
		return fmt.Errorf("invalid compact delta header")
	}
	check := deltaRefs{
		defined:  make(map[string]bool),
		existing: make(map[string]bool),
		attached: make(map[string]bool),
		excluded: make(map[string]bool),
	}
	for i, n := range d.Updates {
		if err := validateDeltaRow(n); err != nil {
			return err
		}
		if i > 0 && !LessPublicRef(d.Updates[i-1].Ref, n.Ref) {
			return fmt.Errorf("updates must be in strictly increasing ref order")
		}
		if n.Role == RoleRoot {
			if check.root != "" {
				return fmt.Errorf("multiple root updates")
			}
			check.root = n.Ref
		}
		check.existing[n.Ref] = true
	}
	for parent, children := range d.Children {
		if !ValidPublicRef(parent) || children == nil {
			return fmt.Errorf("invalid children block")
		}
		check.existing[parent] = true
		if err := check.list(parent, children, true); err != nil {
			return err
		}
	}
	for ref := range check.defined {
		if check.existing[ref] {
			return fmt.Errorf("new definition also used as a baseline ref")
		}
	}
	return nil
}

func validateDeltaRow(n *ReadNode) error {
	if n == nil || !ValidPublicRef(n.Ref) || n.Chain != nil || n.Children != nil {
		return fmt.Errorf("expected a single ordinary node definition")
	}
	if !n.Role.Valid() || (n.Axis != "" && !n.Axis.Valid()) {
		return fmt.Errorf("invalid node role or axis")
	}
	seen := make(map[Action]bool)
	for _, action := range n.Actions {
		if !action.Valid() || seen[action] {
			return fmt.Errorf("invalid or duplicate action")
		}
		seen[action] = true
	}
	return validateReadDefinition(ViewCompact, n, nil)
}

type deltaRefs struct {
	defined  map[string]bool
	existing map[string]bool
	attached map[string]bool
	excluded map[string]bool
	root     string
}

func (r deltaRefs) list(parent string, children []ReadChild, allowRest bool) error {
	// A nested refs directive can reattach an excluded node, so only direct
	// references and exclusions share this local uniqueness check.
	local := make(map[string]bool)
	for i, c := range children {
		switch {
		case c.Node != nil:
			if c.Rest || c.Refs != nil || c.Except != nil || c.Node.Role == RoleRoot || r.defined[c.Node.Ref] {
				return fmt.Errorf("invalid or repeated new definition")
			}
			if err := validateDeltaRow(c.Node); err != nil {
				return err
			}
			r.defined[c.Node.Ref] = true
			if err := r.list(parent, c.Children, false); err != nil {
				return err
			}
		case c.Rest:
			if !allowRest || c.Refs != nil || c.Children != nil || (c.Except != nil && len(c.Except) == 0) {
				return fmt.Errorf("invalid rest directive")
			}
			allowRest = false
			for _, ref := range c.Except {
				if !ValidPublicRef(ref) || ref == parent || ref == r.root || r.excluded[ref] || local[ref] {
					return fmt.Errorf("invalid or conflicting exclusion")
				}
				r.existing[ref], r.excluded[ref], local[ref] = true, true, true
			}
		default:
			if len(c.Refs) == 0 || c.Children != nil || c.Except != nil || (i > 0 && children[i-1].Refs != nil) {
				return fmt.Errorf("expected a nonempty run of refs")
			}
			for _, ref := range c.Refs {
				if !ValidPublicRef(ref) || ref == parent || ref == r.root || local[ref] || r.attached[ref] {
					return fmt.Errorf("invalid or conflicting child ref")
				}
				r.existing[ref], r.attached[ref], local[ref] = true, true, true
			}
		}
	}
	return nil
}

// MarshalJSONTo validates the complete declaration before emitting any rows.
func (d *ReadDelta) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := d.Validate(); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, field := range []struct{ name, value string }{
		{"format", d.Format}, {"base", d.Base}, {"view", d.View},
	} {
		if err := writeName(enc, field.name); err != nil {
			return err
		}
		if err := writeString(enc, field.value); err != nil {
			return err
		}
	}
	if len(d.Updates) > 0 {
		if err := writeName(enc, "updates"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, d.Updates); err != nil {
			return err
		}
	}
	if len(d.Children) > 0 {
		if err := writeName(enc, "children"); err != nil {
			return err
		}
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		for _, parent := range d.ParentRefs() {
			if err := writeName(enc, parent); err != nil {
				return err
			}
			if err := MarshalJSONTo(enc, d.Children[parent]); err != nil {
				return err
			}
		}
		if err := enc.WriteToken(jsontext.EndObject); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// MarshalJSONTo writes one list item after whole-delta validation.
func (c ReadChild) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch {
	case c.Node != nil:
		return writeReadDefinition(enc, c.Node, c.Children)
	case c.Rest:
		return MarshalJSONTo(enc, struct {
			Rest   bool     `json:"rest"`
			Except []string `json:"except,omitzero"`
		}{true, c.Except})
	default:
		return MarshalJSONTo(enc, struct {
			Refs []string `json:"refs"`
		}{c.Refs})
	}
}

// UnmarshalJSONFrom keeps absent collections distinct from explicit empty or
// null members. No partial declaration escapes on failure.
func (d *ReadDelta) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var wire struct {
		Format   string                         `json:"format"`
		Base     string                         `json:"base"`
		View     string                         `json:"view"`
		Updates  member[[]jsontext.Value]       `json:"updates"`
		Children member[map[string][]ReadChild] `json:"children"`
	}
	if err := json.UnmarshalDecode(dec, &wire, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if (wire.Updates.Present && len(wire.Updates.Value) == 0) || (wire.Children.Present && len(wire.Children.Value) == 0) {
		return fmt.Errorf("empty top-level delta collection")
	}
	out := ReadDelta{Format: wire.Format, Base: wire.Base, View: wire.View, Children: wire.Children.Value}
	for _, raw := range wire.Updates.Value {
		n, err := decodeDeltaRow(raw)
		if err != nil {
			return err
		}
		out.Updates = append(out.Updates, n)
	}
	if err := out.Validate(); err != nil {
		return err
	}
	*d = out
	return nil
}

func decodeDeltaRow(raw jsontext.Value) (*ReadNode, error) {
	var wire readOwnWire
	if err := json.Unmarshal(raw, &wire, json.RejectUnknownMembers(true)); err != nil {
		return nil, err
	}
	if wire.Bounds.Kind() == '"' {
		return nil, fmt.Errorf("hidden geometry must be omitted")
	}
	var n ReadNode
	if err := n.decodeOwn(wire, nil); err != nil {
		return nil, err
	}
	return &n, nil
}

// Decode children directly from the input stream. Re-reading the raw subtree
// at every nested definition would be quadratic for deep lists.
type newChildren []ReadChild

func (list *newChildren) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*[]ReadChild)(list)); err != nil {
		return err
	}
	if len(*list) == 0 {
		return fmt.Errorf("new definition must omit empty children")
	}
	return nil
}

// UnmarshalJSONFrom discriminates branches by member presence, including
// false, null and empty values which must never turn into another branch.
func (c *ReadChild) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var wire struct {
		Refs     member[[]string] `json:"refs"`
		Rest     member[bool]     `json:"rest"`
		Except   member[[]string] `json:"except"`
		Children newChildren      `json:"children"`
		Own      jsontext.Value   `json:",embed"`
	}
	if err := json.UnmarshalDecode(dec, &wire); err != nil {
		return err
	}
	if wire.Refs.Present || wire.Rest.Present || wire.Except.Present {
		if len(wire.Own) != 0 || wire.Children != nil || (wire.Rest.Present && !wire.Rest.Value) {
			return fmt.Errorf("invalid or mixed child directive")
		}
		*c = ReadChild{Refs: wire.Refs.Value, Rest: wire.Rest.Value, Except: wire.Except.Value}
		return nil
	}
	node, err := decodeDeltaRow(wire.Own)
	if err != nil {
		return err
	}
	*c = ReadChild{Node: node, Children: wire.Children}
	return nil
}
