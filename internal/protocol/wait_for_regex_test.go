package protocol

import (
	"regexp/syntax"
	"strings"
	"testing"
)

func TestDecodeWaitForRegexAdmission(t *testing.T) {
	cases := []struct {
		name    string
		pattern string
		denied  bool
		limit   bool
	}{
		{"dynamic page", `第\s*\d+\s*页`, false, false},
		{"alternation", `加载(中|失败)`, false, false},
		{"resource-like literal", `.*:id/btn_.*`, false, false},
		{"anchored", `^第\d+页$`, false, false},
		{"zero-width repetition inside text", `a{0}b`, false, false},
		{"whole pattern zero width", `.*`, true, false},
		{"star zero width", `a*`, true, false},
		{"optional zero width", `a?`, true, false},
		{"begin anchor only", `^`, true, false},
		{"end anchor only", `$`, true, false},
		{"word boundary only", `\b`, true, false},
		{"zero repeat only", `a{0}`, true, false},
		{"empty group", `(?:)`, true, false},
		{"syntax error", `查询(`, true, false},
		{"parse size too large", `(?:(?:abcd){1000}){1000}`, true, true},
		{"program too large", `(?:abcdefghij){500}`, true, true},
		{"program under bound", `(?:abcdefghij){100}`, false, false},
		{"program at bound", `a{1000}b{1000}c{1000}d{1000}e{94}`, false, false},
		{"program one over", `a{1000}b{1000}c{1000}d{1000}e{95}`, true, true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			body := `{"reference":"O1","timeout_s":1,"target":{"text":"` +
				strings.ReplaceAll(testCase.pattern, `\`, `\\`) + `","match":"regex"}}`
			request, apiErr := DecodeWaitFor([]byte(body))
			if !testCase.denied {
				if apiErr != nil {
					t.Fatalf("decode rejected %q: %v", testCase.pattern, apiErr)
				}
				if request.Target.Text != testCase.pattern {
					t.Fatalf("query = %q, want %q", request.Target.Text, testCase.pattern)
				}
				return
			}
			if apiErr == nil || apiErr.Code != CodeInvalidRequest {
				t.Fatalf("decode admitted %q: %+v, %+v", testCase.pattern, request, apiErr)
			}
			if strings.Contains(apiErr.Message, testCase.pattern) {
				t.Fatalf("error echoed the pattern: %q", apiErr.Message)
			}
			if testCase.limit {
				if got := apiErr.Details["limit"]; got != MaxQueryRegexProgram {
					t.Fatalf("limit = %v, want %d", got, MaxQueryRegexProgram)
				}
			} else if _, ok := apiErr.Details["limit"]; ok {
				t.Fatalf("unexpected limit detail: %+v", apiErr.Details)
			}
			if got := apiErr.Details["field"]; got != "target.text" {
				t.Fatalf("field = %v, want target.text", got)
			}
		})
	}
}

func TestRegexCanMatchEmptyWidth(t *testing.T) {
	cases := []struct {
		pattern string
		empty   bool
	}{
		{`第\s*\d+\s*页`, false},
		{`^第\d+页$`, false},
		{`.*:id/btn_.*`, false},
		{`a{0}b`, false},
		{`.*`, true},
		{`a*`, true},
		{`a?`, true},
		{`^`, true},
		{`$`, true},
		{`\b`, true},
		{`a{0}`, true},
		{`(?:)`, true},
		{`a|`, true},
		{`a{2}`, false},
		{`a{2}b?`, false},
	}
	for _, testCase := range cases {
		t.Run(testCase.pattern, func(t *testing.T) {
			parsed, err := syntax.Parse("(?i)"+testCase.pattern, syntax.Perl)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if got := regexCanMatchEmptyWidth(parsed); got != testCase.empty {
				t.Fatalf("regexCanMatchEmptyWidth(%q) = %v, want %v", testCase.pattern, got, testCase.empty)
			}
		})
	}
}
