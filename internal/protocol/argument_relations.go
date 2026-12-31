package protocol

import (
	"strings"
	"unicode/utf8"
)

// Conditions depending on multiple members use only the rejected object's
// shape and closed discriminator. They never resolve a reference or task.
func (s *argumentSurvey) relations(form, path string, obj argumentObject) {
	child := func(key string) string { return joinArgument(path, key) }
	switch form {
	case "status":
		ref := argumentString(obj["reference"])
		if strings.HasPrefix(ref, "O") && obj["wait_ms"] != nil {
			if n, err := parseExactDecimalInt(obj["wait_ms"]); err == nil && n > 0 && n <= MaxStatusWaitMS {
				s.report(dependencyPriority, "conflicting_fields", "wait_ms", "O 引用不支持正数 wait_ms；请省略或设为 0")
			}
		}
	case "act":
		if obj["watch"] != nil && obj["wait_for"] != nil {
			s.report(dependencyPriority, "conflicting_fields", "", "watch 与 wait_for 请按观察目的只保留一个")
		}
		if obj["watch"] != nil && string(obj["image"]) == "true" {
			s.report(dependencyPriority, "conflicting_fields", "", "需要连拍请移除 image 或设为 false；需要单图请移除 watch")
		}
		if obj["assume_action"] != nil && argumentFields(obj["target"])["ref"] == nil {
			s.report(dependencyPriority, "requires_field_value", child("assume_action"), "坐标操作请移除 assume_action，该选项只适用于 ref 目标")
		}
		if obj["bubble"] != nil && argumentFields(obj["target"])["ref"] == nil {
			s.report(dependencyPriority, "requires_field_value", child("bubble"), "坐标操作请移除 bubble；该选项只适用于 ref 目标")
		}
		if s.branch == "swipe" {
			a, b := argumentFields(obj["from"]), argumentFields(obj["to"])
			from, to := decodedArgumentPoint(a), decodedArgumentPoint(b)
			if from != nil && to != nil && *from == *to {
				s.report(dependencyPriority, "conflicting_fields", path, "from 与 to 请提供两个不同坐标")
			}
		}
	case "point":
		pixel := s.branch == "swipe" || s.branch == "double_tap" || s.branch == "pinch"
		if obj["ref"] != nil {
			if pixel {
				s.report(branchPriority, "field_not_allowed", child("ref"), "请移除 "+child("ref")+"，改为同时提供 x、y 两个整数像素坐标")
			} else if obj["x"] != nil || obj["y"] != nil {
				s.report(dependencyPriority, "conflicting_fields", path, path+" 请在 ref 和完整的 x、y 坐标之间二选一")
			}
		} else if obj["x"] == nil && obj["y"] == nil {
			hint := path + " 请提供 ref，或同时提供 x 和 y"
			if pixel {
				hint = path + " 请同时提供 x 和 y 两个整数坐标"
			}
			s.report(missingPriority, "missing_field", path, hint)
		}
	case "appTarget":
		if !appEffectiveMembers(s.branch)["target"] {
			return
		}
		if s.branch == AppKindOpen {
			if obj["task_id"] != nil {
				s.report(branchPriority, "field_not_allowed", child("task_id"), "open 只使用 target.app 包名，请移除 target.task_id 并提供 target.app")
			}
		} else if obj["task_id"] == nil && obj["app"] == nil {
			s.report(missingPriority, "missing_field", path, "target 请在 task_id 和 app 中二选一")
		} else if obj["task_id"] != nil && obj["app"] != nil {
			s.report(dependencyPriority, "conflicting_fields", path, "target.task_id 与 target.app 请二选一")
		}
	case "snap":
		ref := argumentString(obj["reference"])
		if obj["node"] != nil && obj["region"] != nil {
			s.report(dependencyPriority, "conflicting_fields", "", "node 与 region 请按截图目标只保留一个")
		}
		if obj["strict"] != nil && obj["node"] == nil {
			s.report(dependencyPriority, "requires_field_value", "strict", "节点截图请提供 node；其他截图请省略 strict")
		}
		if strings.HasPrefix(ref, "P") && (obj["node"] != nil || obj["region"].Kind() == '[') {
			s.report(dependencyPriority, "requires_field_value", "reference", "节点或矩形截图请使用对应观察的 O 编号；使用 P 时可选整屏或预设区域")
		}
	case "inspect", "wait_for", "waitOptions":
		if form == "inspect" && obj["ref"] != nil && obj["target"] != nil {
			s.report(dependencyPriority, "conflicting_fields", path, "单节点用 ref，查询用 target，请二选一")
		}
		if obj["state"] != nil && obj["target"] == nil {
			s.report(dependencyPriority, "requires_field_value", child("state"), child("state")+" 需要查询 target；无需状态筛选时请省略 state")
		}
		if obj["until"] != nil && obj["target"] == nil {
			s.report(dependencyPriority, "requires_field_value", child("until"), child("until")+" 需要 target；仅按时长等待时请省略 until")
		}
	case "state":
		if len(obj) == 0 {
			s.report(valuePriority, "empty_value", path, path+" 请提供 checked、selected、enabled、focused 或 value，或省略此对象")
		}
	case "queryTarget":
		if obj["text"] == nil && obj["role"] == nil && obj["action"] == nil {
			if obj["match"] == nil {
				s.report(missingPriority, "missing_field", path, path+" 请至少提供 text、role 或 action 之一")
			}
		}
		match := argumentString(obj["match"])
		if obj["match"] != nil && obj["text"] == nil {
			s.report(dependencyPriority, "requires_field_value", child("match"), child("match")+" 请与 "+child("text")+" 一起提供")
		}
		text := argumentString(obj["text"])
		if match == QueryMatchRegex && strings.TrimSpace(text) != "" && utf8.RuneCountInString(text) <= MaxQueryRunes {
			if _, issue := CompileWaitQuery(child("text"), text); issue != nil {
				s.offer(valuePriority, issue)
			}
		}
	}
}

func decodedArgumentPoint(obj argumentObject) *Point {
	point, _ := parsePoint(&rawTarget{Ref: obj["ref"], X: obj["x"], Y: obj["y"]})
	return point
}
