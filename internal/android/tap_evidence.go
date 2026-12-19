package android

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
)

func validDisplayBinding(s string) bool {
	n, err := strconv.ParseUint(s, 10, 31)
	return err == nil && strconv.FormatUint(n, 10) == s
}

func validateTapAttribute(a xml.Attr) error {
	name := strings.ToLower(a.Name.Local)
	valid := false
	switch name {
	case "a11y-click", "region-read":
		valid = a.Value == "true" || a.Value == "false"
	case "window-meta-missing":
		valid = a.Value == "true"
	case "tap-hints":
		if len(a.Value) == 4 && a.Value[0] <= '3' {
			valid = true
			for _, ch := range a.Value {
				if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f') {
					valid = false
					break
				}
			}
		}
	default:
		return nil
	}
	if !valid || a.Name.Space != "" || a.Name.Local != name {
		return newErr(CodeHierarchy, "invalid private hierarchy attribute", nil)
	}
	return nil
}

// The legacy boolean decoder deliberately treats noncanonical values as
// present false. That is not enough evidence for a structural negative.
func readTapEvidence(a map[string]string) (m device.TapEvidence) {
	applyFlag(&m.HasA11yClick, &m.A11yClick, a, "a11y-click")
	applyFlag(&m.HasFocusable, &m.Focusable, a, "focusable")
	_, m.HasEditable = a["editable"]
	_, m.HasVisible = a["visible-to-user"]
	if raw, present := a["tap-hints"]; present {
		value, _ := strconv.ParseUint(raw, 16, 16) // validated during XML decoding
		m.HasHints, m.Hints = true, uint16(value)
	}
	if s, ok := a["clickable"]; ok && s != "true" && s != "false" {
		m.MalformedClickable = true
	}
	for _, key := range []string{"enabled", "checked", "selected", "focused", "long-clickable", "scrollable", "checkable", "password", "focusable", "editable", "visible-to-user"} {
		if s, ok := a[key]; ok && s != "true" && s != "false" {
			m.MalformedState = true
			break
		}
	}
	return m
}
