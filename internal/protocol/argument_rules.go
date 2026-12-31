package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (s *argumentSurvey) required(form, key string, obj argumentObject) bool {
	switch form {
	case "app":
		if key == "kind" {
			return true
		}
		return (key == "reference" || key == "target") && appEffectiveMembers(s.branch)[key]
	case "appTarget":
		return s.branch == AppKindOpen && key == "app"
	case "notify":
		return true
	case "status", "diagnose":
		return false
	case "act":
		switch key {
		case "kind":
			return true
		case "target":
			return slices.Contains(actionMembers[s.branch], "target")
		case "text", "key", "from", "to", "direction":
			return slices.Contains(actionMembers[s.branch], key)
		}
	case "point":
		if key == "x" || key == "y" {
			return obj["ref"] == nil && (obj["x"] != nil || obj["y"] != nil)
		}
	}
	return key == "reference" || form == "wait_for" && key == "timeout_s" || form == "shell" && key == "command"
}

func (s *argumentSurvey) fieldHint(form, key, path, fieldForm string) string {
	switch key {
	case "reference":
		if s.tool == "app" {
			if s.branch == AppKindList {
				return "list 的 reference 请提供 O 或 P 编号"
			}
			return s.branch + " 的 reference 请提供 ready O 编号"
		}
		if s.tool == "inspect" || s.tool == "act" {
			return path + " 请提供 O 观察编号"
		}
		return path + " 请提供 O 或 P 开头的字符串编号"
	case "frames":
		return fmt.Sprintf("%s 请传 %d–%d 的整数，例如 6", path, MinWatchFrames, MaxWatchFrames)
	case "fps":
		return path + " 请传数字 0.5、1 或 2"
	case "duration_minutes":
		return fmt.Sprintf("%s 请传 %d–%d 的整数分钟", path, MinKeepaliveDurationMinutes, MaxKeepaliveDurationMinutes)
	case "wait_ms":
		if form == "status" {
			return fmt.Sprintf("%s 请传 0–%d 的整数毫秒", path, MaxStatusWaitMS)
		}
		return fmt.Sprintf("%s 请传 0–%d 的整数毫秒", path, MaxWaitMS)
	case "timeout_s":
		if form == "shell" {
			return fmt.Sprintf("%s 请传 %d–%d 的整数秒", path, MinShellTimeoutSeconds, MaxShellTimeoutSeconds)
		}
		return fmt.Sprintf("%s 请传 %d–%d 的整数秒", path, MinWaitTimeoutSeconds, MaxWaitTimeoutSeconds)
	case "duration_ms":
		return fmt.Sprintf("%s 请传 %d–%d 的整数毫秒", path, MinSwipeDurationMS, MaxSwipeDurationMS)
	case "task_id":
		return path + " 请提供正整数任务编号"
	case "node":
		return path + " 请提供公开节点编号，例如 n1"
	case "ref":
		if form == "inspect" {
			return path + " 请提供公开节点编号，例如 n1"
		}
		return path + " 请提供非空节点编号，例如 n1"
	case "app":
		return path + " 请提供字符串形式的应用包名，例如 com.example.app"
	case "target":
		if fieldForm == "appTarget" {
			if s.branch == AppKindOpen {
				return "target 请提供含 app 包名的对象"
			}
			return "target 请提供对象，task_id 与 app 二选一"
		}
		if fieldForm == "queryTarget" {
			return path + " 请提供含 text、role 或 action 的查询对象"
		}
	case "title", "message":
		return path + " 请传非空白字符串"
	case "query":
		if s.branch == AppKindFind {
			return path + " 请传字符串或 1–16 项非空白字符串数组"
		}
		return path + " 在此分支可省略；如提供请传字符串"
	case "region":
		return path + " 请传 top、middle、bottom 或含 4 个整数的矩形数组"
	case "modifiers":
		return path + " 请传含 1–4 个不同修饰键的字符串数组，可选 CTRL、ALT、SHIFT、META"
	case "x", "y":
		return path + " 请提供非负整数像素坐标"
	case "submit":
		return path + " 请传 enter_key 或公开节点编号，例如 n1"
	case "direction":
		if s.branch == "pinch" {
			return path + " 请传 expand 或 contract"
		}
		return path + " 请传 up、down、left 或 right"
	case "amount":
		if s.branch == "pinch" {
			return path + " 请传 small 或 normal"
		}
		return path + " 请传 step、half、page 或 full"
	case "role":
		return path + " 请传 group、text、button、input、checkbox、radio、switch、toggle、scroll、image 或 view"
	case "action":
		return path + " 请传 tap、long_press、text 或 swipe"
	case "until":
		return path + " 请传 exists、absent 或 unique"
	case "match":
		return path + " 请传 contains、exact 或 regex"
	case "scope":
		return path + " 请传 session 或 primary"
	}
	switch fieldForm {
	case "bool":
		return path + " 请传 JSON 布尔值 true 或 false"
	case "int":
		return path + " 请传整数"
	case "string":
		return path + " 请传字符串"
	case "point":
		if s.branch == "swipe" || s.branch == "double_tap" || s.branch == "pinch" {
			return path + " 请提供同时含 x 和 y 的坐标对象"
		}
		return path + " 请提供含 ref 或同时含 x 和 y 的对象"
	default:
		return path + " 请传 JSON 对象"
	}
}

func (s *argumentSurvey) value(form, key, path, kind string, v jsontext.Value, hint string, obj argumentObject) {
	switch kind {
	case "region", "query", "modifiers":
		if v.Kind() == '[' && (kind != "query" || s.branch == AppKindFind) {
			s.array(path, kind, v)
			return
		}
		if v.Kind() != '"' || kind == "modifiers" {
			s.report(typePriority, "wrong_type", path, hint)
			return
		}
		s.stringValue(form, key, path, argumentString(v), hint, obj)
	case "string":
		if v.Kind() != '"' {
			s.report(typePriority, "wrong_type", path, hint)
			return
		}
		s.stringValue(form, key, path, argumentString(v), hint, obj)
	case "bool":
		if v.Kind() != 't' && v.Kind() != 'f' {
			s.report(typePriority, "wrong_type", path, hint)
		}
	case "number":
		var n float64
		if v.Kind() != '0' {
			s.report(typePriority, "wrong_type", path, hint)
		} else if err := json.Unmarshal(v, &n); err != nil || !ValidWatchFPS(n) {
			s.report(valuePriority, "invalid_enum", path, hint)
		}
	case "int":
		n, ok := s.integer(path, v, hint)
		if !ok {
			if form == "watchOptions" && key == "frames" && argumentField(s.best) == path {
				s.best.WithDetail("limit", MaxWatchFrames)
			}
			return
		}
		var issue *APIError
		switch key {
		case "x", "y":
			if n < 0 {
				issue = Invalid(hint)
			}
		case "task_id":
			if n <= 0 && appEffectiveMembers(s.branch)["target"] {
				issue = Invalid(hint)
			}
		case "wait_ms":
			if form == "status" {
				if n < 0 || n > MaxStatusWaitMS {
					issue = Invalid(hint).WithDetail("limit_ms", MaxStatusWaitMS)
				}
			} else if n < 0 || n > MaxWaitMS {
				issue = Invalid(hint).WithDetail("limit_ms", MaxWaitMS)
			}
		case "duration_ms":
			_, issue = parseSwipeDuration(v)
		case "duration_minutes":
			_, issue = (&KeepaliveRequest{HasDurationMinutes: true, DurationMinutes: n}).EffectiveDurationMinutes()
		case "frames":
			_, issue = effectiveWatchFrames(n, true)
		case "timeout_s":
			if form == "shell" {
				_, issue = (&ShellRequest{HasTimeoutSeconds: true, TimeoutSeconds: n}).EffectiveTimeoutSeconds()
			} else {
				issue = validateWaitOptions(nil, "", n, string(obj["stable"]) == "true")
			}
		}
		if issue != nil {
			if key == "timeout_s" && form != "shell" && n >= MinWaitTimeoutSeconds && n <= MaxWaitTimeoutSeconds {
				hint = fmt.Sprintf("%s 在 stable=true 时至少需要 %d 秒", path, MinStableWaitTimeoutSeconds)
			}
			s.domain(issue, "out_of_range", path, hint)
		}
	}
}

func (s *argumentSurvey) domain(source *APIError, reason, path, hint string) {
	e := argumentError(reason, path, hint)
	for _, key := range []string{"limit", "limit_ms", "limit_s", "allowed_scopes", "allowed_kinds"} {
		if v, ok := source.Details[key]; ok {
			e.WithDetail(key, v)
		}
	}
	s.offer(valuePriority, e)
}

func (s *argumentSurvey) integer(path string, v jsontext.Value, hint string) (int, bool) {
	if v.Kind() != '0' || strings.ContainsAny(string(v), ".eE") {
		s.report(typePriority, "wrong_type", path, hint)
		return 0, false
	}
	n, err := strconv.Atoi(string(v))
	if err != nil {
		s.report(valuePriority, "out_of_range", path, hint+"，数值须在整数表示范围内")
		return 0, false
	}
	return n, true
}

func (s *argumentSurvey) length(path string, limit int, unit string) {
	e := argumentError("invalid_length", path, fmt.Sprintf("%s 请缩短至 %d %s以内", path, limit, unit)).WithDetail("limit", limit)
	s.offer(valuePriority, e)
}

func (s *argumentSurvey) stringValue(form, key, path, val, hint string, obj argumentObject) {
	// Ineffective app members retain their wire type check, but not value checks.
	if form == "app" && key != "kind" && !appEffectiveMembers(s.branch)[key] {
		return
	}
	if form == "appTarget" && !appEffectiveMembers(s.branch)["target"] {
		return
	}
	// Selector values have already been resolved at the higher priority.
	switch key {
	case "reference":
		if err := checkReference(val); err != nil {
			switch {
			case val == "":
				s.report(valuePriority, "empty_value", path, hint)
			case len(val) > MaxReferenceLen:
				s.report(valuePriority, "invalid_length", path, fmt.Sprintf("%s，最长 %d 字节", hint, MaxReferenceLen))
			default:
				s.report(valuePriority, "invalid_format", path, hint)
			}
		} else if form == "inspect" && val[0] != 'O' {
			s.report(valuePriority, "invalid_format", path, hint)
		}
	case "region":
		if val != "top" && val != "middle" && val != "bottom" {
			s.report(valuePriority, "invalid_enum", path, hint)
		}
	case "ref", "node":
		if val == "" {
			s.report(valuePriority, "empty_value", path, hint)
			return
		}
		if form == "inspect" && (len(val) > MaxReferenceLen || !ValidPublicRef(val)) {
			reason := "invalid_format"
			if len(val) > MaxReferenceLen {
				reason = "invalid_length"
			}
			s.offer(valuePriority, argumentError(reason, path, fmt.Sprintf("%s，最长 %d 字节", hint, MaxReferenceLen)).WithDetail("limit", MaxReferenceLen))
		} else if key == "node" && !ValidPublicRef(val) {
			s.report(valuePriority, "invalid_format", path, hint)
		}
	case "submit":
		if err := checkSubmit(val); err != nil {
			switch {
			case val == "":
				s.report(valuePriority, "empty_value", path, hint)
			case len(val) > MaxSubmitLen:
				s.length(path, MaxSubmitLen, "字节")
			default:
				s.report(valuePriority, "invalid_format", path, hint)
			}
		}
	case "app":
		if !ValidPackageName(val) {
			s.report(valuePriority, "invalid_format", path, hint)
		}
	case "scope":
		if val != "" && val != AppScopeSession && val != AppScopePrimary {
			s.offer(valuePriority, argumentError("invalid_enum", path, hint).WithDetail("allowed_scopes", []string{AppScopeSession, AppScopePrimary}))
		}
	case "direction", "amount":
		var err *APIError
		switch {
		case key == "direction" && s.branch == "pinch":
			_, err = parsePinchDirection(obj[key])
		case key == "direction":
			_, err = parseScrollDirection(obj[key])
		case s.branch == "pinch":
			_, err = parsePinchAmount(obj[key])
		default:
			_, err = parseScrollAmount(obj[key])
		}
		if err != nil {
			s.report(valuePriority, "invalid_enum", path, hint)
		}
	case "title", "message", "text", "value", "command", "query":
		limit := MaxTextRunes
		switch {
		case key == "title":
			limit = MaxNotifyTitleRunes
		case key == "command":
			limit = MaxCommandRunes
		case key == "query" || key == "value" || form == "queryTarget":
			limit = MaxQueryRunes
		}
		if utf8.RuneCountInString(val) > limit {
			s.length(path, limit, "个码点")
			return
		}
		if (key == "title" || key == "message" || form == "queryTarget") && strings.TrimSpace(val) == "" {
			s.report(valuePriority, "empty_value", path, path+" 请提供非空白字符串")
		} else if key == "command" {
			if val == "" {
				s.report(valuePriority, "empty_value", path, "请在 command 提供非空命令字符串")
			} else if strings.ContainsRune(val, 0) {
				s.report(valuePriority, "invalid_format", path, "请移除 command 中的 NUL 字符")
			}
		}
	case "until", "match", "role", "action":
		if val == "" {
			s.report(valuePriority, "empty_value", path, hint)
			return
		}
		var ok bool
		switch key {
		case "until":
			ok = val == WaitTriggerExists || val == WaitTriggerAbsent || val == WaitTriggerUnique
		case "match":
			ok = val == QueryMatchContains || val == QueryMatchExact || val == QueryMatchRegex
		case "role":
			ok = Role(val).Valid() && Role(val) != RoleRoot
		case "action":
			ok = Action(val).Valid()
		}
		if !ok {
			s.report(valuePriority, "invalid_enum", path, hint)
		}
	}
}

func (s *argumentSurvey) array(path, kind string, v jsontext.Value) {
	items := argumentList(v)
	var min, max int
	switch kind {
	case "region":
		min, max = 4, 4
	case "query":
		min, max = 1, MaxAppQueryTerms
	case "modifiers":
		min, max = 1, len(KeyModifierOrder)
	}
	if len(items) < min || len(items) > max {
		hint := fmt.Sprintf("%s 请提供 %d–%d 项", path, min, max)
		if kind == "region" {
			hint = path + " 请按 [左,上,右,下] 提供 4 个整数"
		}
		e := argumentError("invalid_length", path, hint)
		if kind == "query" || kind == "modifiers" && len(items) > max {
			e.WithDetail("limit", max)
		}
		s.offer(valuePriority, e)
		// Items only have meaningful positions within a supported cardinality.
		return
	}
	seen := make(map[string]bool)
	for i, v := range items {
		p := argumentIndex(path, i)
		expected := "字符串"
		if kind == "region" {
			expected = "整数"
		}
		hint := p + " 请传" + expected
		if kind == "query" {
			hint = p + " 请传 1–256 码点的非空白字符串"
		}
		if kind == "modifiers" {
			hint = p + " 请传 CTRL、ALT、SHIFT 或 META 字符串"
		}
		if v.Kind() == 'n' {
			s.report(nullPriority, "null_not_allowed", p, hint)
			continue
		}
		if kind == "region" {
			s.integer(p, v, hint)
			continue
		}
		if v.Kind() != '"' {
			s.report(typePriority, "wrong_type", p, hint)
			continue
		}
		val := argumentString(v)
		if kind == "query" {
			if strings.TrimSpace(val) == "" {
				s.report(valuePriority, "empty_value", p, hint)
			}
			if utf8.RuneCountInString(val) > MaxQueryRunes {
				s.length(p, MaxQueryRunes, "个码点")
			}
		} else {
			if seen[val] {
				s.report(valuePriority, "duplicate_item", p, "请移除 "+p+" 的重复修饰键")
			}
			seen[val] = true
		}
	}
}
