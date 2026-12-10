package protocol

import (
	"regexp/syntax"
	"strings"
	"testing"
)

func TestDecodeWaitForQueryModeStrict(t *testing.T) {
	cases := []struct {
		name   string
		body   string
		mode   string
		denied bool
	}{
		{"omitted mode is literal", `{"reference":"O1","timeout_s":1,"query":"完成"}`, "", false},
		{"explicit literal", `{"reference":"O1","timeout_s":1,"query":"完成","query_mode":"literal"}`, QueryModeLiteral, false},
		{"explicit regex", `{"reference":"O1","timeout_s":1,"query":"第\\d+页","query_mode":"regex"}`, QueryModeRegex, false},
		{"regex without conditions is accepted", `{"reference":"O1","timeout_s":1,"query_mode":"regex"}`, QueryModeRegex, false},
		{"unknown mode", `{"reference":"O1","timeout_s":1,"query":"完成","query_mode":"glob"}`, "", true},
		{"empty mode", `{"reference":"O1","timeout_s":1,"query":"完成","query_mode":""}`, "", true},
		{"null mode", `{"reference":"O1","timeout_s":1,"query":"完成","query_mode":null}`, "", true},
		{"number mode", `{"reference":"O1","timeout_s":1,"query":"完成","query_mode":1}`, "", true},
		{"case variant member", `{"reference":"O1","timeout_s":1,"query":"完成","Query_Mode":"regex"}`, "", true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			request, apiErr := DecodeWaitFor([]byte(testCase.body))
			if testCase.denied {
				if apiErr == nil || apiErr.Code != CodeInvalidRequest || apiErr.HTTPStatus != 422 {
					t.Fatalf("decode = %+v, %+v; want invalid_request", request, apiErr)
				}
				return
			}
			if apiErr != nil {
				t.Fatalf("decode rejected: %v", apiErr)
			}
			if request.QueryMode != testCase.mode {
				t.Fatalf("query mode = %q, want %q", request.QueryMode, testCase.mode)
			}
			effective, apiErr := request.EffectiveQueryMode()
			if apiErr != nil {
				t.Fatalf("effective mode: %v", apiErr)
			}
			want := testCase.mode
			if want == "" {
				want = QueryModeLiteral
			}
			if effective != want {
				t.Fatalf("effective mode = %q, want %q", effective, want)
			}
		})
	}
}

func TestDecodeWaitForRegexAdmission(t *testing.T) {
	cases := []struct {
		name    string
		pattern string
		denied  bool
		limit   bool
	}{
		{"dynamic page", `第\s*\d+\s*页`, false, false},
		{"alternation", `加载(中|失败)`, false, false},
		{"resource", `.*:id/btn_.*`, false, false},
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
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			body := `{"reference":"O1","timeout_s":1,"query":"` +
				strings.ReplaceAll(testCase.pattern, `\`, `\\`) + `","query_mode":"regex"}`
			request, apiErr := DecodeWaitFor([]byte(body))
			if !testCase.denied {
				if apiErr != nil {
					t.Fatalf("decode rejected %q: %v", testCase.pattern, apiErr)
				}
				if request.Query != testCase.pattern {
					t.Fatalf("query = %q, want %q", request.Query, testCase.pattern)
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
			if got := apiErr.Details["field"]; got != "query" {
				t.Fatalf("field = %v, want query", got)
			}
		})
	}
}

func TestWaitForQueryModeNegationIsNotFolded(t *testing.T) {
	request, apiErr := DecodeWaitFor([]byte(
		`{"reference":"O1","timeout_s":1,"query":"\\D","absent_query":"\\d","query_mode":"regex"}`))
	if apiErr != nil {
		t.Fatalf("regex negation rejected: %v", apiErr)
	}
	if !request.HasQuery || !request.HasAbsentQuery {
		t.Fatalf("conditions lost: %+v", request)
	}
	if _, apiErr := DecodeWaitFor([]byte(
		`{"reference":"O1","timeout_s":1,"query":"a","absent_query":"a","query_mode":"regex"}`)); apiErr == nil {
		t.Fatal("identical regex conditions were admitted")
	}
}

func TestWaitForQueryModeEncodePresence(t *testing.T) {
	omitted := &WaitForRequest{Reference: "O1", Query: "完成", HasQuery: true, TimeoutSeconds: 5}
	body, err := omitted.Encode()
	if err != nil {
		t.Fatalf("encode omitted: %v", err)
	}
	if strings.Contains(string(body), "query_mode") {
		t.Fatalf("omitted mode was written: %s", body)
	}

	literal := &WaitForRequest{Reference: "O1", Query: "完成", HasQuery: true,
		QueryMode: QueryModeLiteral, TimeoutSeconds: 5}
	body, err = literal.Encode()
	if err != nil {
		t.Fatalf("encode literal: %v", err)
	}
	if !strings.Contains(string(body), `"query_mode":"literal"`) {
		t.Fatalf("explicit literal was dropped: %s", body)
	}
	decoded, apiErr := DecodeWaitFor(body)
	if apiErr != nil {
		t.Fatalf("decode literal: %v", apiErr)
	}
	if decoded.QueryMode != QueryModeLiteral {
		t.Fatalf("literal presence lost: %+v", decoded)
	}

	regex := &WaitForRequest{Reference: "O1", Query: `第\d+页`, HasQuery: true,
		QueryMode: QueryModeRegex, TimeoutSeconds: 5}
	body, err = regex.Encode()
	if err != nil {
		t.Fatalf("encode regex: %v", err)
	}
	decoded, apiErr = DecodeWaitFor(body)
	if apiErr != nil {
		t.Fatalf("decode regex: %v", apiErr)
	}
	if *decoded != *regex {
		t.Fatalf("regex round trip = %+v, want %+v", decoded, regex)
	}

	invalid := &WaitForRequest{Reference: "O1", QueryMode: "glob", TimeoutSeconds: 5}
	if _, err := invalid.Encode(); err == nil {
		t.Fatal("invalid mode was encoded")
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
