package android

import (
	"context"
	"math"
	"regexp"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

const (
	getSourceText    = "getSourceText"
	setSourceText    = "setSourceText"
	selectSourceText = "selectSourceText"
	closeSourceText  = "closeSourceText"
	maxAndroidInt    = math.MaxInt32
)

var (
	sourcePattern          = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}:[1-9][0-9]*$`)
	watchPattern           = regexp.MustCompile(`^[0-9a-f]{32}$`)
	errInvalidSourceTarget = newErr(CodeInvalidArgs, "invalid source text target", nil)
)

func validTextSource(source string) bool {
	return sourcePattern.MatchString(source)
}

func isSourceTextRPC(method string) bool {
	switch method {
	case getSourceText, setSourceText, selectSourceText, closeSourceText:
		return true
	}
	return false
}

// SelectSourceText dispatches a single move or restore. The engine owns the
// decision to restore and supplies the same watch for both calls.
func (d *Device) SelectSourceText(ctx context.Context, target device.TextTarget, position int, start bool) (device.TextResult, error) {
	if target.Source == "" || position < 0 || position > maxAndroidInt {
		return device.TextResult{Receipt: device.DispatchNotDispatched}, errInvalidSourceTarget
	}
	return d.dispatchText(ctx, target, selectSourceText, append(textArguments(target, nil), position, start))
}

// CloseSourceText releases only this write's watch on the bound generation.
func (d *Device) CloseSourceText(ctx context.Context, target device.TextTarget) error {
	if d == nil {
		return errNilDevice
	}
	if target.Source == "" {
		return errInvalidSourceTarget
	}
	if err := validateTextTarget(target); err != nil {
		return err
	}
	value, err := d.rpc(ctx, closeSourceText, textArguments(target, nil), d.timeout)
	if err != nil {
		return err
	}
	if value != true {
		return errTextResultInvalid
	}
	return nil
}

func decodeTextResult(value any, target device.TextTarget, method string) (device.TextResult, error) {
	m, ok := value.(map[string]any)
	if !ok || isSourceTextRPC(method) != (target.Source != "") {
		return device.TextResult{}, errTextResultInvalid
	}
	if target.Source == "" {
		// Never project a source reply onto a legacy target.
		for key := range m {
			switch key {
			case "candidateCount", "value", "issued", "accepted":
			default:
				return device.TextResult{}, errTextResultInvalid
			}
		}
	}
	switch method {
	case "getTextOnDisplay":
		return textResult(value)
	case "setTextOnDisplay":
		return textSetResult(value)
	case getSourceText, setSourceText, selectSourceText:
	default:
		return device.TextResult{}, errTextResultInvalid
	}
	// Four original members, three echoes and eleven evidence fields.
	if len(m) != 18 || m["source"] != target.Source || m["watch"] != target.Watch {
		return device.TextResult{}, errTextResultInvalid
	}
	window, ok := strictInt(m["window"])
	if !ok || window != target.WindowID {
		return device.TextResult{}, errTextResultInvalid
	}
	var result device.TextResult
	var err error
	if method == getSourceText {
		result, err = textResult(m)
		if m["issued"] != false || m["accepted"] != false || (result.CandidateCount != 1 && result.Value != nil) {
			return device.TextResult{}, errTextResultInvalid
		}
	} else {
		result, err = textSetResult(m)
	}
	if err != nil || result.CandidateCount > maxAndroidInt {
		return device.TextResult{}, errTextResultInvalid
	}
	evidence, ok := decodeTextEvidence(m)
	if !ok {
		return device.TextResult{}, errTextResultInvalid
	}
	result.Evidence = &evidence
	return result, nil
}

func decodeTextEvidence(m map[string]any) (device.TextEvidence, bool) {
	var e device.TextEvidence
	var ok bool
	for name, dest := range map[string]*int{
		"start": &e.Start, "end": &e.End, "seq": &e.Seq,
		"position": &e.Position, "age": &e.Age,
	} {
		*dest, ok = strictInt(m[name])
		if !ok || *dest < -1 || (name != "age" && *dest > maxAndroidInt) {
			return e, false
		}
	}
	for name, dest := range map[string]*bool{
		"selectable": &e.Selectable, "composing": &e.Composing,
		"listening": &e.Listening, "stable": &e.Stable, "conflict": &e.Conflict,
	} {
		*dest, ok = m[name].(bool)
		if !ok {
			return e, false
		}
	}
	if (e.Start == -1) != (e.End == -1) || e.Seq < 0 || e.Seq > 65 {
		return e, false
	}
	e.Event, _ = m["event"].(string)
	switch e.Event {
	case "none":
		// Moving resets the event, but never resets the watch sequence.
		return e, e.Age == -1 && e.Position == -1 && e.Seq <= 64
	case "lost":
		return e, !e.Listening && e.Position == -1 && e.Seq > 0 && e.Age >= 0
	case "changed":
		if e.Position != -1 {
			return e, false
		}
	case "exact", "mismatch", "empty": // A selection event need not be collapsed.
	default:
		return e, false
	}
	return e, e.Listening && e.Seq > 0 && e.Seq <= 64 && e.Age >= 0
}
