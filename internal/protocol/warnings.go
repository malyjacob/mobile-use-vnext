package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
)

// MaxWarnings bounds one result's controlled warnings: at most two planning
// warnings plus three runtime text warnings and one completion warning.
const MaxWarnings = 6
const WarningActionCompletionUnknown = "action_completion_unknown"

// WarningView describes one controlled planning degradation or runtime text
// verification fact. Refs always belong to the request observation. Stage,
// Reason, ExpectedLen and ActualLen are closed per-code optional facts; lengths
// are Unicode code point counts and never contain user text.
type WarningView struct {
	Code        string   `json:"code"`
	Stage       string   `json:"stage,omitempty"`
	Reason      string   `json:"reason,omitempty"`
	ExpectedLen *int     `json:"expected_len,omitempty"`
	ActualLen   *int     `json:"actual_len,omitempty"`
	Refs        []string `json:"refs,omitempty"`
}

var warningRef = regexp.MustCompile(`^n[1-9][0-9]*$`)

func validWarningRefs(refs []string) bool {
	if len(refs) > 3 {
		return false
	}
	seen := map[string]bool{}
	for _, r := range refs {
		if !warningRef.MatchString(r) || seen[r] {
			return false
		}
		seen[r] = true
	}
	return true
}

func ValidWarnings(v []WarningView) bool {
	if len(v) < 1 || len(v) > MaxWarnings {
		return false
	}
	seen := map[string]bool{}
	for _, w := range v {
		if seen[w.Code] {
			return false
		}
		seen[w.Code] = true
		if w.Refs != nil && len(w.Refs) == 0 {
			return false
		}
		switch w.Code {
		case WarningActionCompletionUnknown:
			if w.Stage != "" || w.Reason != "" || w.Refs != nil || w.ExpectedLen != nil || w.ActualLen != nil {
				return false
			}
		case "action_assumed":
			if len(w.Refs) != 1 {
				return false
			}
			fallthrough
		case "ambiguous_point", "overlapped_point", "overlapped_trajectory":
			if w.Stage != "" || w.Reason != "" || w.ExpectedLen != nil || w.ActualLen != nil {
				return false
			}
			if !validWarningRefs(w.Refs) {
				return false
			}
		case "text_focus_conflict":
			if w.Stage != "focus" || w.Reason != "multiple_focused_editors" ||
				w.ExpectedLen != nil || w.ActualLen != nil {
				return false
			}
			if !validWarningRefs(w.Refs) {
				return false
			}
		case "text_readback_mismatch":
			if w.Stage != "verify" || len(w.Refs) > 0 {
				return false
			}
			switch w.Reason {
			case "cleared_non_empty", "suspected_decorated_prefix", "whitespace_normalized", "length_changed", "content_changed":
			default:
				return false
			}
			if (w.ExpectedLen == nil) != (w.ActualLen == nil) {
				return false
			}
			if w.ExpectedLen != nil && (*w.ExpectedLen < 0 || *w.ActualLen < 0) {
				return false
			}
		case "text_readback_unavailable":
			if w.Stage != "verify" || len(w.Refs) > 0 ||
				w.ExpectedLen != nil || w.ActualLen != nil {
				return false
			}
			switch w.Reason {
			case "node_stale", "readback_timeout", "readback_failed":
			default:
				return false
			}
		case "text_enter_newline":
			if w.Stage != "submit" || w.Reason != "newline_inserted" ||
				w.ExpectedLen != nil || w.ActualLen != nil || len(w.Refs) > 0 {
				return false
			}
		default:
			return false
		}
	}
	if len(v) == MaxWarnings && v[MaxWarnings-1].Code != WarningActionCompletionUnknown {
		return false
	}
	return true
}

func (w *WarningView) UnmarshalJSONFrom(d *jsontext.Decoder) error {
	raw, err := d.ReadValue()
	if err != nil {
		return err
	}
	var wire struct {
		Code        member[string]   `json:"code"`
		Stage       member[string]   `json:"stage"`
		Reason      member[string]   `json:"reason"`
		ExpectedLen member[int]      `json:"expected_len"`
		ActualLen   member[int]      `json:"actual_len"`
		Refs        member[[]string] `json:"refs"`
	}
	if err = json.Unmarshal(raw, &wire, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if !wire.Code.Present || wire.Code.Value == "" {
		return fmt.Errorf("invalid warning")
	}
	if wire.Refs.Present && len(wire.Refs.Value) == 0 {
		return fmt.Errorf("invalid warning")
	}
	if (wire.Stage.Present && wire.Stage.Value == "") ||
		(wire.Reason.Present && wire.Reason.Value == "") {
		return fmt.Errorf("invalid warning")
	}
	v := WarningView{
		Code:   wire.Code.Value,
		Stage:  wire.Stage.Value,
		Reason: wire.Reason.Value,
		Refs:   wire.Refs.Value,
	}
	if wire.ExpectedLen.Present {
		n := wire.ExpectedLen.Value
		v.ExpectedLen = &n
	}
	if wire.ActualLen.Present {
		n := wire.ActualLen.Value
		v.ActualLen = &n
	}
	if !ValidWarnings([]WarningView{v}) {
		return fmt.Errorf("invalid warning")
	}
	*w = v
	return nil
}

func (w WarningView) MarshalJSONTo(e *jsontext.Encoder) error {
	if !ValidWarnings([]WarningView{w}) {
		return fmt.Errorf("invalid warning")
	}
	if err := e.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(e, "code"); err != nil {
		return err
	}
	if err := writeString(e, w.Code); err != nil {
		return err
	}
	for _, field := range []struct {
		name  string
		value string
	}{{"stage", w.Stage}, {"reason", w.Reason}} {
		if field.value == "" {
			continue
		}
		if err := writeName(e, field.name); err != nil {
			return err
		}
		if err := writeString(e, field.value); err != nil {
			return err
		}
	}
	for _, field := range []struct {
		name  string
		value *int
	}{{"expected_len", w.ExpectedLen}, {"actual_len", w.ActualLen}} {
		if field.value == nil {
			continue
		}
		if err := writeName(e, field.name); err != nil {
			return err
		}
		if err := writeInt(e, *field.value); err != nil {
			return err
		}
	}
	if len(w.Refs) > 0 {
		if err := writeName(e, "refs"); err != nil {
			return err
		}
		if err := e.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}
		for _, ref := range w.Refs {
			if err := writeString(e, ref); err != nil {
				return err
			}
		}
		if err := e.WriteToken(jsontext.EndArray); err != nil {
			return err
		}
	}
	return e.WriteToken(jsontext.EndObject)
}
