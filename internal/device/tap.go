package device

// TapEvidence holds only inputs to inference. XML order precedes display
// filtering. Indexing a retained slice cannot recover that order.
type TapEvidence struct {
	HasA11yClick       bool
	A11yClick          bool
	HasHints           bool
	Hints              uint16
	HasFocusable       bool
	Focusable          bool
	HasVisible         bool
	HasEditable        bool
	MalformedClickable bool `json:",omitzero"`
	MalformedState     bool `json:",omitzero"`
	WindowMetaMissing  bool `json:",omitzero"`
	SourceOrdinal      int
	FilteredChild      bool `json:",omitzero"`
	Detached           bool `json:",omitzero"`
}

// TapProof is frame-private. Only its public confidence category is projected.
type TapProof string

const (
	TapNone     TapProof = "none"
	TapNative   TapProof = "native"
	TapDeclared TapProof = "declared"
	TapGroup    TapProof = "inferred_G"
	TapRow      TapProof = "inferred_R"
	TapUnit     TapProof = "inferred_I"
)

// DirectTap is the complete non-structural decision, independent of enabled.
func (n *RawNode) DirectTap() TapProof {
	if n.HasClickable && n.Clickable {
		return TapNative
	}
	if n.TapEvidence.HasA11yClick && n.TapEvidence.A11yClick {
		return TapDeclared
	}
	return TapNone
}

func (n *RawNode) TapProof() TapProof {
	if n == nil {
		return TapNone
	}
	if n.tapProof != nil {
		return *n.tapProof
	}
	// Standalone raw objects (e.g. a single-node classifier) have no
	// structural context. Engine captures are always prepared before use.
	return n.DirectTap()
}

func (n *RawNode) EffectiveTap() bool { return n.TapProof() != TapNone }

// TapPrepared is an in-memory seal. Decoding a diagnostic document, even
// with a proof table of the right length, never sets it.
func (c *Capture) TapPrepared() bool {
	return c != nil && len(c.Nodes) > 0 && c.preparedNodes == &c.Nodes[0] && len(c.TapProofs) == len(c.Nodes)
}

// WithTapProofs adopts the fresh table. Raw input nodes remain immutable,
// including when a device or a test fixture reuses its original storage.
func (c Capture) WithTapProofs(proofs []TapProof, stopped func() bool) *Capture {
	if len(proofs) == 0 || len(proofs) != len(c.Nodes) {
		return nil
	}
	source := c.Nodes
	c.Nodes = make([]RawNode, len(source))
	c.TapProofs = proofs
	for i := range source {
		if i%128 == 0 && stopped() {
			return nil
		}
		c.Nodes[i] = source[i]
		c.Nodes[i].tapProof = &c.TapProofs[i]
	}
	c.preparedNodes = &c.Nodes[0]
	return &c
}
