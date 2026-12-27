package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// The ordinary decoder owns admission, normalization and specialized error codes.
// Only an already rejected argument object needs the original token kinds and
// presence bits to explain its primary fault. Never run this on a service Result.
func decodeArguments[T any](tool string, body []byte, decode func([]byte) (*T, *APIError)) (*T, *APIError) {
	req, err := decode(body)
	if err == nil || err.Code != CodeInvalidRequest {
		return req, err
	}
	if tool == "app" && len(body) > maxAppBodyBytes {
		return nil, ArgumentBodyTooLarge(maxAppBodyBytes)
	}
	return nil, explainArguments(tool, body, err)
}

func ArgumentBodyTooLarge(limit int64) *APIError {
	return Invalid(fmt.Sprintf("请缩短请求体，使编码后的 JSON 不超过 %d 字节", limit)).WithDetail("reason", "body_too_large")
}

type argumentObject map[string]jsontext.Value

// These are wire member names, not user strings. The form of an object also
// determines the set of path segments that may leave the decoder.
var argumentMembers = map[string]map[string]string{
	"start":        {},
	"status":       {"reference": "string"},
	"diagnose":     {"reference": "string"},
	"observe":      {"reference": "string", "wait_ms": "int", "full": "bool", "image": "bool"},
	"end":          {"reference": "string", "allow_borrowed": "bool"},
	"keepalive":    {"reference": "string", "duration_minutes": "int"},
	"shell":        {"reference": "string", "command": "string", "root": "bool", "timeout_s": "int"},
	"notify":       {"title": "string", "message": "string"},
	"snap":         {"reference": "string", "node": "string", "strict": "bool", "region": "region"},
	"watch":        {"reference": "string", "fps": "number", "frames": "int"},
	"watchOptions": {"fps": "number", "frames": "int"},
	"inspect":      {"reference": "string", "ref": "string", "target": "queryTarget", "state": "state"},
	"wait_for":     {"reference": "string", "image": "bool", "target": "queryTarget", "state": "state", "timeout_s": "int", "stable": "bool", "until": "string", "full": "bool"},
	"waitOptions":  {"target": "queryTarget", "state": "state", "timeout_s": "int", "stable": "bool", "until": "string", "full": "bool"},
	"act":          {"reference": "string", "watch": "watchOptions", "wait_for": "waitOptions", "image": "bool", "kind": "string", "target": "point", "from": "point", "to": "point", "container": "point", "direction": "string", "amount": "string", "duration_ms": "int", "key": "string", "modifiers": "modifiers", "bubble": "bool", "assume_action": "bool", "text": "string", "auto_submit": "bool", "submit_ref": "string"},
	"point":        {"x": "int", "y": "int", "ref": "string"},
	"app":          {"kind": "string", "reference": "string", "query": "query", "scope": "string", "app": "string", "target": "appTarget", "restore_foreground": "bool", "allow_borrowed": "bool", "allow_stop_playback": "bool"},
	"appTarget":    {"app": "string", "task_id": "int"},
	"queryTarget":  {"text": "string", "match": "string", "role": "string", "action": "string"},
	"state":        {"selected": "bool", "enabled": "bool", "focused": "bool", "checked": "bool", "value": "string"},
}

var actCommonMembers = []string{"reference", "kind", "image", "watch", "wait_for"}

var actionMembers = map[string][]string{
	"tap": {"target", "bubble", "assume_action"}, "long_press": {"target", "bubble", "assume_action"},
	"text":  {"target", "text", "auto_submit", "submit_ref"},
	"swipe": {"from", "to", "duration_ms"}, "scroll": {"container", "direction", "amount"},
	"key": {"key", "modifiers"}, "double_tap": {"target"}, "pinch": {"target", "direction", "amount"},
}

type argumentSurvey struct {
	tool, branch string
	best         *APIError
	priority     int
}

func argumentError(reason, field, hint string) *APIError {
	e := Invalid(hint).WithDetail("reason", reason)
	if field != "" {
		e.WithDetail("field", field)
	}
	return e
}

func argumentField(err *APIError) string {
	field, _ := err.Details["field"].(string)
	return field
}

func argumentReason(err *APIError) string {
	reason, _ := err.Details["reason"].(string)
	return reason
}

func joinArgument(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func argumentIndex(path string, index int) string { return fmt.Sprintf("%s[%d]", path, index) }

func argumentPathLess(a, b string) bool {
	// The public array forms contain scalars. Indices in the same array compare numerically.
	ap, ai, aArray := strings.Cut(a, "[")
	bp, bi, bArray := strings.Cut(b, "[")
	if aArray && bArray && ap == bp && len(ai) != len(bi) {
		return len(ai) < len(bi)
	}
	return a < b
}

func (s *argumentSurvey) offer(priority int, e *APIError) {
	if e == nil {
		return
	}
	if s.best == nil || priority < s.priority || priority == s.priority && (argumentPathLess(argumentField(e), argumentField(s.best)) ||
		argumentField(e) == argumentField(s.best) && argumentReason(e) < argumentReason(s.best)) {
		s.priority, s.best = priority, e
	}
}

const (
	selectorPriority = iota
	namePriority
	branchPriority
	missingPriority
	nullPriority
	typePriority
	valuePriority
	dependencyPriority
)

func (s *argumentSurvey) report(priority int, reason, path, hint string) {
	s.offer(priority, argumentError(reason, path, hint))
}

func argumentString(v jsontext.Value) string {
	if v.Kind() != '"' {
		return ""
	}
	var out string
	_ = json.Unmarshal(v, &out)
	return out
}

func argumentFields(v jsontext.Value) argumentObject {
	if v.Kind() != '{' {
		return nil
	}
	var obj argumentObject
	_ = json.Unmarshal(v, &obj)
	return obj
}

func argumentList(v jsontext.Value) []jsontext.Value {
	var items []jsontext.Value
	_ = json.Unmarshal(v, &items)
	return items
}

// Follow only locally declared segments. A numeric key in an object is never
// an array index. In a syntax error we may know only the enclosing object.
func safeArgumentPointer(tool string, ptr jsontext.Pointer) string {
	path, form := "", tool
	for token := range ptr.Tokens() {
		if members, ok := argumentMembers[form]; ok {
			next, known := members[token]
			if !known {
				break
			}
			path, form = joinArgument(path, token), next
		} else {
			// A union may contain an invalid object with arbitrary numeric keys.
			// No index is safe until the array token itself has been verified.
			break
		}
	}
	return path
}

func explainArguments(tool string, body []byte, original *APIError) *APIError {
	dec := jsontext.NewDecoder(bytes.NewReader(body))
	raw, err := dec.ReadValue()
	if err != nil {
		var syn *jsontext.SyntacticError
		path := ""
		if errors.As(err, &syn) {
			path = safeArgumentPointer(tool, syn.JSONPointer)
		}
		if errors.Is(err, jsontext.ErrDuplicateName) {
			hint := "对象中的同名字段只保留一次"
			if path != "" {
				hint = path + " 所在位置有重复字段，同名字段只保留一次"
			}
			return argumentError("duplicate_field", path, hint)
		}
		if len(bytes.TrimSpace(body)) == 0 {
			return argumentError("invalid_json", "", "请发送一个 JSON 参数对象，"+minimalArguments(tool))
		}
		return argumentError("invalid_json", path, "请修正 JSON 语法，发送一个完整的参数对象")
	}
	first := raw.Clone() // ReadValue reuses its backing storage on the next read.
	if _, err = dec.ReadValue(); err == nil {
		return argumentError("trailing_value", "", "只发送一个 JSON 对象，移除其后的值")
	}
	if !errors.Is(err, io.EOF) {
		return argumentError("invalid_json", "", "请移除对象后的非法内容，发送一个完整的 JSON 对象")
	}
	if first.Kind() != '{' {
		return argumentError("expected_object", "", "参数根值请传 JSON 对象，"+minimalArguments(tool))
	}
	obj := argumentFields(first)
	s := argumentSurvey{tool: tool}
	switch tool {
	case "app":
		s.selectBranch(obj, "", "kind", AppKinds)
	case "act":
		s.selectBranch(obj, "", "kind", slices.Sorted(maps.Keys(actionMembers)))
	}
	if s.best != nil {
		return s.best
	}
	s.object(tool, "", obj)
	if s.best != nil {
		return s.best
	}
	// Preserve a controlled domain message if a later contract extends a rule
	// before adding its more specific explanation.
	return original.WithDetail("reason", "invalid_format")
}

func minimalArguments(tool string) string {
	switch tool {
	case "start", "status", "diagnose":
		return "可传 {}"
	case "act":
		return "提供 reference、kind 与对应动作参数"
	case "app":
		return "提供 kind 和该分支所需参数，例如 {\"kind\":\"find\"}"
	case "notify":
		return "提供 title 和 message 两个字符串"
	case "wait_for":
		return "提供 reference 和整数秒 timeout_s"
	case "shell":
		return "提供 reference 和 command"
	default:
		return "提供 reference 及该工具要求的字段"
	}
}

func asciiFieldVariant(key, canonical string) bool {
	if len(key) != len(canonical) || key == canonical {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != canonical[i] {
			return false
		}
	}
	return true
}

func caseHint(path string, present bool, variants int) string {
	if present {
		return "保留规范字段 " + path + "，移除其余大小写变体"
	}
	if variants > 1 {
		return "请将这些大小写变体合并为一个规范字段 " + path
	}
	return "请将字段改名为 " + path + "，保留原值"
}

func (s *argumentSurvey) selectBranch(obj argumentObject, parent, key string, allowed []string) {
	path := joinArgument(parent, key)
	v, exists := obj[key]
	variants := 0
	for name := range obj {
		if asciiFieldVariant(name, key) {
			variants++
		}
	}
	hint := "请用 " + path + " 选择分支，可选 " + strings.Join(allowed, "、")
	switch {
	case variants > 0:
		s.report(selectorPriority, "field_case", path, caseHint(path, exists, variants))
	case !exists:
		s.report(selectorPriority, "missing_field", path, hint)
	case v.Kind() == 'n':
		s.report(selectorPriority, "null_not_allowed", path, hint)
	case v.Kind() != '"':
		s.report(selectorPriority, "wrong_type", path, hint+"（字符串）")
	default:
		s.branch = argumentString(v)
		if !slices.Contains(allowed, s.branch) {
			e := argumentError("invalid_enum", path, hint)
			if s.tool == "app" && key == "kind" {
				e.WithDetail("allowed_kinds", AppKinds)
			}
			s.offer(selectorPriority, e)
		}
	}
}

func (s *argumentSurvey) allowedFields(form string) string {
	fields := slices.Sorted(maps.Keys(argumentMembers[form]))
	if form == "act" && s.branch != "" {
		fields = slices.Concat(actCommonMembers, actionMembers[s.branch])
	}
	return strings.Join(fields, "、")
}

func (s *argumentSurvey) object(form, path string, obj argumentObject) {
	members := argumentMembers[form]
	variants := make(map[string]int)
	unknown := false
	for key := range obj {
		if _, ok := members[key]; ok {
			continue
		}
		canonical := strings.ToLower(key)
		if _, known := members[canonical]; known && asciiFieldVariant(key, canonical) {
			variants[canonical]++
		} else {
			unknown = true
		}
	}
	for name, count := range variants {
		p := joinArgument(path, name)
		hint := caseHint(p, obj[name] != nil, count)
		if form == "act" && !slices.Contains(actCommonMembers, name) && !slices.Contains(actionMembers[s.branch], name) {
			hint = "当前动作不使用 " + p + "，请移除该字段的大小写变体"
		} else if form == "appTarget" && s.branch == AppKindOpen && name == "task_id" {
			hint = "open 使用 target.app 包名，请移除 target.task_id 的大小写变体"
		}
		s.report(namePriority, "field_case", p, hint)
	}
	if unknown {
		location := path
		if location == "" {
			location = s.tool
		}
		hint := location + " 只接受 " + s.allowedFields(form) + "，请移除未声明的字段"
		switch form {
		case "start":
			hint = "start 请只发送空对象 {}"
		case "notify":
			hint = "notify 只接受 title 和 message，请将通知正文放在 message 并移除其他字段"
		}
		s.report(namePriority, "unknown_field", path, hint)
	}
	for key, fieldForm := range members {
		p := joinArgument(path, key)
		v := obj[key]
		required := s.required(form, key, obj)
		if v == nil {
			if required {
				s.report(missingPriority, "missing_field", p, s.fieldHint(form, key, p, fieldForm))
			}
			continue
		}
		if form == "act" && !slices.Contains(actCommonMembers, key) && !slices.Contains(actionMembers[s.branch], key) {
			s.report(branchPriority, "field_not_allowed", p, "请从 "+s.branch+" 动作中移除 "+p+"；该动作使用 "+s.allowedFields(form))
			continue
		}
		hint := s.fieldHint(form, key, p, fieldForm)
		if v.Kind() == 'n' {
			if !required && path == "" && (form == "status" || form == "diagnose" || key == "full" || key == "image" || key == "wait_ms") {
				hint += "；使用默认行为时可省略该字段"
			}
			s.report(nullPriority, "null_not_allowed", p, hint)
			continue
		}
		if _, ok := argumentMembers[fieldForm]; ok {
			if v.Kind() != '{' {
				s.report(typePriority, "wrong_type", p, hint)
				continue
			}
			s.object(fieldForm, p, argumentFields(v))
			continue
		}
		s.value(form, key, p, fieldForm, v, hint, obj)
	}
	s.relations(form, path, obj)
}
