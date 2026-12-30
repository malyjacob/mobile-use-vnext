package mcp

import (
	"fmt"
	"strconv"
	"strings"
)

const diagnosisWindowOrder = "session stats timing_ms operations retention tools actions app_actions issues historical_issues error_counts warning_counts wait wait_breakdown wait_ms observation quality quality_stop tree visual nodes identity scroll text auto_recovery watch queue cache performance_ms cleanup schedule performance stages slowest events timeline"
const diagnosisRecordOrder = "operation_info session references input lifecycle timing_ms text_input scroll auto_recovery wait_plan wait watch act_watch warnings error observation source capture screen quality tree comparison identity visual cleanup schedule stages issues timeline"

func diagnosisKV(name string, raw []byte) (string, bool) {
	members, values, ok := resultMemberMap(raw)
	if !ok {
		return "", false
	}
	var tokens []string
	for _, m := range members {
		key := m.name
		value := compactResultJSON(m.value)
		if s, ok := rawStringValue(m.value); ok && resultToken(s) {
			value = s
		}
		if name == "observation" && key == "id" {
			key = "O"
		}
		if (name == "source" || name == "events" || name == "slowest") && key == "operation_id" {
			key = "op"
		}
		if name == "events" {
			if key == "kind" {
				continue
			}
			if key == "code" {
				key, _ = rawStringValue(values["kind"])
			}
		}
		tokens = append(tokens, key+"="+value)
	}
	return strings.Join(tokens, " "), true
}
func renderDiagnosisV4(w *resultV4Writer, raw []byte) bool {
	members, v, ok := resultMemberMap(raw)
	if !ok {
		return false
	}
	summary, ok := rawStringValue(v["summary"])
	if !ok {
		return false
	}
	coverage, ok := rawStringValue(v["coverage"])
	if !ok || !resultToken(coverage) {
		return false
	}
	trunc, ok := rawBoolValue(v["truncated"])
	if !ok {
		return false
	}
	header := "diagnosis summary=" + quoteResult(summary) + " coverage=" + coverage + " truncated=" + strconv.FormatBool(trunc)
	for _, k := range []string{"events_limited", "arithmetic_limited", "operation", "outcome"} {
		if b, ok := v[k]; ok {
			key := k
			if k == "operation" {
				key = "op"
			}
			value := string(b)
			if s, ok := rawStringValue(b); ok {
				value = s
			}
			if !resultToken(value) {
				return false
			}
			header += " " + key + "=" + value
		}
	}
	w.line(header)
	order := diagnosisWindowOrder
	if coverage == "original_record" {
		order = diagnosisRecordOrder
		if v["operation"] == nil {
			order = "session timing_ms observation source capture screen quality tree comparison identity visual lifecycle cleanup issues timeline"
		}
	}
	for _, key := range strings.Fields(order) {
		b, ok := v[key]
		if !ok {
			continue
		}
		if rawIsNull(b) {
			w.fallback("/diagnosis/"+key, b)
			continue
		}
		switch key {
		case "tools", "actions", "app_actions", "issues", "historical_issues", "error_counts", "warning_counts", "quality_stop", "timing_ms", "schedule":
			w.line("diagnosis." + key + "=" + compactResultJSON(b))
		case "warnings", "performance", "stages", "slowest", "events", "timeline":
			rows, valid := rawArrayValue(b)
			if !valid {
				return false
			}
			if len(rows) == 0 {
				continue
			}
			var block strings.Builder
			switch key {
			case "performance", "stages":
				fmt.Fprintf(&block, "%s v1 unit=ms\n", key)
			case "events", "slowest":
				fmt.Fprintf(&block, "%s v1 entries=%d\n", key, len(rows))
			case "timeline":
				fmt.Fprintf(&block, "timeline v2 events=%d\n", len(rows))
			}
			for _, row := range rows {
				if key == "timeline" {
					block.WriteString("event " + compactResultJSON(row) + "\n")
					continue
				}
				kv, ok := diagnosisKV(key, row)
				if !ok {
					return false
				}
				if key == "warnings" {
					w.line("diagnosis.warning " + kv)
					continue
				}
				prefix := map[string]string{"performance": "perf", "stages": "stage", "slowest": "slow", "events": "event"}[key]
				block.WriteString(prefix + " " + kv + "\n")
			}
			if key != "warnings" {
				block.WriteString("end " + key + "\n")
				w.block(block.String())
			}
		default:
			kv, ok := diagnosisKV(key, b)
			if !ok {
				return false
			}
			if key == "operation_info" {
				key = "operation"
			}
			w.line("diagnosis." + key + " " + kv)
		}
	}
	for _, m := range members {
		if !strings.Contains(" summary coverage truncated operation outcome events_limited arithmetic_limited "+order+" ", " "+m.name+" ") {
			w.fallback("/diagnosis/"+pointerPart(m.name), m.value)
		}
	}
	return true
}
