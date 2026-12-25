package android

import (
	"math"
	"regexp"
	"unicode/utf8"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

const (
	getSourceText = "getSourceText"
	setSourceText = "setSourceText"
	maxAndroidInt = math.MaxInt32
	// Private source evidence budget, independent of the public request limit.
	maxTextBeforeRunes = 4096
)

var (
	sourcePattern          = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}:[1-9][0-9]*$`)
	errInvalidSourceTarget = newErr(CodeInvalidArgs, "invalid source text target", nil)
)

func validTextSource(source string) bool {
	return sourcePattern.MatchString(source)
}

func isSourceTextRPC(method string) bool {
	return method == getSourceText || method == setSourceText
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
	case getSourceText, setSourceText:
	default:
		return device.TextResult{}, errTextResultInvalid
	}
	// All eight base fields are required below. Only a set may add a snapshot.
	before, hasBefore := m["textBeforeWhenShowingHint"]
	fields := 8
	if hasBefore {
		fields++
	}
	if len(m) != fields || m["source"] != target.Source {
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
	if hasBefore {
		text, ok := before.(string)
		if method != setSourceText || !result.Accepted || !result.Issued ||
			result.CandidateCount != 1 || result.Value == nil || !ok || text == "" ||
			len(text) > maxTextBeforeRunes*utf8.UTFMax || !utf8.ValidString(text) ||
			utf8.RuneCountInString(text) > maxTextBeforeRunes {
			return device.TextResult{}, errTextResultInvalid
		}
		result.TextBeforeWhenShowingHint = &text
	}
	hintMatches, ok := m["hintMatchesText"].(bool)
	if !ok {
		return device.TextResult{}, errTextResultInvalid
	}
	focused, ok := m["focused"].(bool)
	if !ok {
		return device.TextResult{}, errTextResultInvalid
	}
	if (result.Value == nil || result.CandidateCount != 1) && (hintMatches || focused) {
		return device.TextResult{}, errTextResultInvalid
	}
	result.HintMatchesText = hintMatches
	result.Focused = focused
	return result, nil
}
