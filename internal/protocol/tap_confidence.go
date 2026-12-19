package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
)

// TapConfidence grades the evidence for this node's own tap, never the
// likelihood of a particular physical or application-level outcome.
type TapConfidence string

const (
	TapNative   TapConfidence = "native"
	TapDeclared TapConfidence = "declared"
	TapInferred TapConfidence = "inferred"
)

func (c TapConfidence) Valid() bool { return c == TapNative || c == TapDeclared || c == TapInferred }

// For returns the complete-node logical value. Only complete nodes have a
// default. The empty value with no tap denotes an inapplicable property.
func (c TapConfidence) For(actions []Action) TapConfidence {
	if c == "" && slices.Contains(actions, ActionTap) {
		return TapNative
	}
	return c
}

func (c *TapConfidence) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var v string
	if err := json.UnmarshalDecode(dec, &v); err != nil {
		return err
	}
	if !TapConfidence(v).Valid() {
		return fmt.Errorf("invalid tap_confidence")
	}
	*c = TapConfidence(v)
	return nil
}

func (c TapConfidence) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !c.Valid() {
		return fmt.Errorf("invalid tap_confidence")
	}
	return writeString(enc, string(c))
}

// ValidTapConfidence checks the complete node after recovering actions. A
// button's implicit tap exists only in compact text, never in JSON.
func ValidTapConfidence(actions []Action, c TapConfidence, excluded bool) bool {
	if !slices.Contains(actions, ActionTap) {
		return c == ""
	}
	return !excluded && (c == "" || c.Valid())
}

func decodeNodeConfidence(raw jsontext.Value, actions []Action, excluded bool) (TapConfidence, error) {
	var c TapConfidence
	if len(raw) != 0 {
		if isJSONNull(raw) {
			return "", fmt.Errorf("null tap_confidence on complete node")
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			return "", err
		}
	}
	if !ValidTapConfidence(actions, c, excluded) {
		return "", fmt.Errorf("tap_confidence conflicts with node")
	}
	return c.For(actions), nil
}

func writeNodeConfidence(enc *jsontext.Encoder, actions []Action, c TapConfidence, excluded bool) error {
	if !ValidTapConfidence(actions, c, excluded) {
		return fmt.Errorf("tap_confidence conflicts with node")
	}
	if c == "" || c == TapNative {
		return nil
	}
	if err := writeName(enc, "tap_confidence"); err != nil {
		return err
	}
	return writeString(enc, string(c))
}

// CheckTapSet rejects contradictions that can be detected without the base.
func CheckTapSet(actions Field[[]Action], c Field[*TapConfidence]) error {
	if !c.Set {
		return nil
	}
	if (c.Value != nil && !c.Value.Valid()) ||
		(actions.Set && slices.Contains(actions.Value, ActionTap) != (c.Value != nil)) {
		return fmt.Errorf("tap_confidence conflicts with actions")
	}
	return nil
}

// ApplyTapSet uses the old logical value, never the default of the new
// action list. Thus adding tap requires an explicit grade, even for native.
func ApplyTapSet(old []Action, c TapConfidence, actions Field[[]Action], change Field[*TapConfidence], excluded bool) (TapConfidence, error) {
	if err := CheckTapSet(actions, change); err != nil {
		return "", err
	}
	next := c.For(old)
	if change.Set {
		if excluded {
			return "", fmt.Errorf("tap_confidence cannot be set on this node")
		}
		next = ""
		if change.Value != nil {
			next = *change.Value
		}
	}
	if actions.Set {
		old = actions.Value
	}
	if slices.Contains(old, ActionTap) != (next != "") || !ValidTapConfidence(old, next, excluded) {
		return "", fmt.Errorf("incomplete tap_confidence transition")
	}
	return next, nil
}

func (s *SetNode) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	type wire SetNode
	var w wire
	if err := json.UnmarshalDecode(dec, &w, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if err := CheckTapSet(w.Actions, w.TapConfidence); err != nil {
		return err
	}
	*s = SetNode(w)
	return nil
}

func (s SetNode) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := CheckTapSet(s.Actions, s.TapConfidence); err != nil {
		return err
	}
	type wire SetNode
	return MarshalJSONTo(enc, wire(s))
}

func (s ReadSetNode) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := CheckTapSet(s.Actions, s.TapConfidence); err != nil {
		return err
	}
	type wire ReadSetNode
	return MarshalJSONTo(enc, wire(s))
}

// Error details stay maps for client compatibility. Validate the closed
// candidate object before exposing that map and normalize explicit native.
func validateCandidateDetails(details map[string]any) error {
	v, present := details["candidates"]
	if !present {
		return nil
	}
	candidates, ok := v.([]any)
	if !ok || len(candidates) > 4 {
		return fmt.Errorf("invalid candidate list")
	}
	for _, item := range candidates {
		c, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("invalid candidate")
		}
		for k := range c {
			switch k {
			case "ref", "role", "bounds", "actions", "executable", "relation", "tap_confidence":
			default:
				return fmt.Errorf("unexpected candidate member")
			}
		}
		ref, refOK := c["ref"].(string)
		role, roleOK := c["role"].(string)
		_, execOK := c["executable"].(bool)
		relation, relationOK := c["relation"].(string)
		bounds, boundsOK := c["bounds"].([]any)
		list, listOK := c["actions"].([]any)
		if !refOK || ref == "" || !roleOK || !Role(role).Valid() || !execOK || !relationOK || relation == "" || !boundsOK || len(bounds) != 4 || !listOK {
			return fmt.Errorf("invalid candidate fields")
		}
		tap := false
		for _, a := range list {
			value, ok := a.(string)
			if !ok || !Action(value).Valid() {
				return fmt.Errorf("invalid candidate actions")
			}
			tap = tap || Action(value) == ActionTap
		}
		if value, has := c["tap_confidence"]; has {
			grade, ok := value.(string)
			if !ok || !TapConfidence(grade).Valid() || !tap || Role(role) == RoleRoot {
				return fmt.Errorf("invalid candidate tap_confidence")
			}
			if TapConfidence(grade) == TapNative {
				delete(c, "tap_confidence")
			}
		}
	}
	return nil
}
