package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
)

// WarningView describes planning degradation; refs belong to the request observation.
type WarningView struct {
	Code string   `json:"code"`
	Refs []string `json:"refs,omitempty"`
}

var warningRef = regexp.MustCompile(`^n[1-9][0-9]*$`)

func ValidWarnings(v []WarningView) bool {
	if len(v) < 1 || len(v) > 2 {
		return false
	}
	seen := map[string]bool{}
	for _, w := range v {
		if seen[w.Code] {
			return false
		}
		seen[w.Code] = true
		switch w.Code {
		case "ambiguous_point", "overlapped_point", "overlapped_trajectory":
		default:
			return false
		}
		if len(w.Refs) > 3 {
			return false
		}
		refs := map[string]bool{}
		for _, r := range w.Refs {
			if !warningRef.MatchString(r) || refs[r] {
				return false
			}
			refs[r] = true
		}
	}
	return true
}
func (w *WarningView) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	raw, err := d.ReadValue()
	if err != nil {
		return err
	}
	var wire struct {
		Code member[string]   `json:"code"`
		Refs member[[]string] `json:"refs"`
	}
	if err = json.Unmarshal(raw, &wire, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	v := WarningView{Code: wire.Code.Value, Refs: wire.Refs.Value}
	if !wire.Code.Present || (wire.Refs.Present && len(v.Refs) == 0) || !ValidWarnings([]WarningView{v}) {
		return fmt.Errorf("invalid warning")
	}
	*w = v
	return nil
}
func (w WarningView) MarshalJSONTo(e *jsontext.Encoder) error {
	if !ValidWarnings([]WarningView{w}) {
		return fmt.Errorf("invalid warning")
	}
	type wire WarningView
	return json.MarshalEncode(e, wire(w))
}
