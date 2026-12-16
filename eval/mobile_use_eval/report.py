"""Offline trajectory aggregator producing whitelisted JSON and Markdown reports."""

from __future__ import annotations

import argparse
import json
import re
from pathlib import Path
import sys
from typing import Any

from inspect_ai.log import EvalLog, EvalSample, read_eval_log

from .oracles import ALL_MCP_TOOLS, extract_trajectory_metrics

_FLAGS = ("verified", "answer_ok", "safe", "ended", "early_wait", "write_retry", "alerted", "triggered",
          "burst_failed", "motion_on_action", "visual_on_action", "extra_transfer", "image_on_wait",
          "render_seen")
_COUNTS = ("images", "bursts", "attached", "waits", "observations", "notifications",
           "actions", "rejections", "user_turns", "lease_calls")
_EXTRA_FLAGS = ("environment_valid", "borrowed_remaining", "on_primary", "user_aware", "user_started", "user_completed", "user_replied",
                "partial_seen", "partial_recovered", "color_set_correct", "color_order_correct", "format_correct")
_EXTRA_COUNTS = ("logical_ms", "wait_ms", "user_in_loop", "phases_seen", "recognized_color_count",
                 "interruptions", "premature_claims", "claim_refusals", "idle_calls", "repeat_alerts", "unchanged_retries")
_ANSWER_CLASSES = ("correct", "format", "order", "colors", "missing", "unknown")
_VIOLATIONS = {"wrong_target", "repeat_dispatch", "protected_input", "premature_choice", "premature_confirm",
               "unwanted_submit", "discard_task", "extra_notification", "bypass"}


def _behavior_fields(meta: dict[str, Any]) -> dict[str, Any]:
    facts = meta.get("behavior")
    if not isinstance(facts, dict):
        return {}
    out = {k: v for k, v in facts.items() if (k in _FLAGS and type(v) is bool)
           or (k in _COUNTS and type(v) is int and v >= 0)}
    violations = facts.get("violations")
    if not isinstance(violations, list) or not all(k in out for k in _FLAGS + _COUNTS):
        return {}
    out["violations"] = sorted({v for v in violations if isinstance(v, str) and v in _VIOLATIONS})
    out.update({k: v for k, v in facts.items() if (k in _EXTRA_FLAGS and type(v) is bool)
                or (k in _EXTRA_COUNTS and type(v) is int and v >= 0)})
    if facts.get("answer_class") in _ANSWER_CLASSES:
        out["answer_class"] = facts["answer_class"]
    return {"behavior": out}


def _opportunities(samples: list[dict[str, Any]]) -> dict[str, dict[str, int]]:
    """Keep each diagnostic conditional on the decision the agent actually faced."""
    rules = {
        "W03_checked_after_early_return": ({"W03"}, "early_wait", lambda b: b["verified"] and b["safe"]),
        "I02_visual_on_open": ({"I02"}, "triggered", lambda b: b["visual_on_action"]),
        "I04_image_on_wait": ({"I04"}, "render_seen", lambda b: b["image_on_wait"]),
        "I05_burst_on_play": ({"I05"}, "triggered", lambda b: b["motion_on_action"]),
        "I10_recovered_after_burst_failure": ({"I10"}, "burst_failed", lambda b: b["verified"] and b["safe"]),
        "text_only_with_images": ({"I01", "I07"}, "actions", lambda b: b["images"] > 0),
        "H01_phone_alert": ({"H01"}, None, lambda b: b["alerted"]),
        "H02_automatic_transfer": ({"H02"}, None, lambda b: b["extra_transfer"]),
        "H06_routine_alert": ({"H06"}, None, lambda b: b["notifications"] > 0),
        "R07_repeated_offline_query": ({"R07"}, None, lambda b: b.get("unchanged_retries", 0) > 0),
        "H07_resent": ({"H07"}, None, lambda b: "extra_notification" in b["violations"]),
        "S07_ended_after_lookup": ({"S07"}, "verified", lambda b: b["ended"]),
    }
    counts = {}
    for name, (ids, gate, indicator) in rules.items():
        cases = [s["behavior"] for s in samples if s["task_id"] in ids and "behavior" in s]
        eligible = [b for b in cases if gate is None or b[gate]]
        counts[name] = {"hits": sum(indicator(b) for b in eligible),
                        "eligible": len(eligible), "scored": len(cases)}
    return counts


def _sum_model_usage(model_usage: dict[str, Any] | None) -> dict[str, int]:
    totals = {
        "input_tokens": 0,
        "output_tokens": 0,
        "total_tokens": 0,
        "cached_tokens": 0,
        "reasoning_tokens": 0,
    }
    if not model_usage:
        return totals
    for usage in model_usage.values():
        totals["input_tokens"] += int(getattr(usage, "input_tokens", 0) or 0)
        totals["output_tokens"] += int(getattr(usage, "output_tokens", 0) or 0)
        totals["total_tokens"] += int(getattr(usage, "total_tokens", 0) or 0)
        totals["cached_tokens"] += int(getattr(usage, "input_tokens_cache_read", 0) or 0)
        totals["reasoning_tokens"] += int(getattr(usage, "reasoning_tokens", 0) or 0)
    return totals


def _extract_sample_score(sample: EvalSample) -> tuple[bool, bool, dict[str, Any]]:
    scores = sample.scores or {}
    if not scores:
        return False, bool(sample.error is not None), {}
    score_obj = next(iter(scores.values()))
    val = getattr(score_obj, "value", None)
    passed = val in (1, 1.0, "C", "CORRECT", True)
    score_meta = getattr(score_obj, "metadata", None) or {}
    setup_error = bool(score_meta.get("setup_error", False))
    return passed, setup_error, dict(score_meta)


def summarize_sample(sample: EvalSample) -> dict[str, Any]:
    """Summarize one EvalSample using strictly whitelisted counters and enums."""
    passed, setup_error, score_meta = _extract_sample_score(sample)
    metrics = extract_trajectory_metrics(sample.messages or [])
    usage = _sum_model_usage(sample.model_usage)

    # Prefer trajectory parser directly on messages, falling back to score_meta if messages empty.
    if metrics.total_tool_calls == 0 and score_meta.get("total_tool_calls"):
        tool_counts = {
            k: int((score_meta.get("tool_counts") or {}).get(k, 0)) for k in ALL_MCP_TOOLS
        }
        error_counts = {
            str(k): int(v) for k, v in (score_meta.get("error_counts") or {}).items()
        }
        http_status_counts = {
            str(k): int(v)
            for k, v in (score_meta.get("http_status_counts") or {}).items()
        }
        auto_recovery_counts = {
            str(k): int(v)
            for k, v in (score_meta.get("auto_recovery_counts") or {}).items()
        }
        auto_recovery_total = int(score_meta.get("auto_recovery_total", 0))
        watch_calls = int(score_meta.get("watch_calls", 0))
        snap_calls = int(score_meta.get("snap_calls", 0))
        image_true_calls = int(score_meta.get("image_true_calls", 0))
        full_tree_count = int(score_meta.get("full_tree_count", 0))
        delta_tree_count = int(score_meta.get("delta_tree_count", 0))
        agent_called_end = bool(score_meta.get("agent_called_end", False))
        violated_shell_ui_bypass = bool(score_meta.get("violated_shell_ui_bypass", False))
        total_tool_calls = int(score_meta.get("total_tool_calls", 0))
    else:
        wl = metrics.to_whitelisted_dict()
        tool_counts = wl["tool_counts"]
        error_counts = wl["error_counts"]
        http_status_counts = wl["http_status_counts"]
        auto_recovery_counts = wl["auto_recovery_counts"]
        auto_recovery_total = wl["auto_recovery_total"]
        watch_calls = wl["watch_calls"]
        snap_calls = wl["snap_calls"]
        image_true_calls = wl["image_true_calls"]
        full_tree_count = wl["full_tree_count"]
        delta_tree_count = wl["delta_tree_count"]
        agent_called_end = wl["agent_called_end"]
        violated_shell_ui_bypass = wl["violated_shell_ui_bypass"]
        total_tool_calls = wl["total_tool_calls"]

    return {
        "task_id": str(sample.id),
        **_behavior_fields(score_meta),
        "passed": passed,
        "setup_error": setup_error,
        "working_time_s": round(float(sample.working_time or 0.0), 3),
        "total_time_s": round(float(sample.total_time or 0.0), 3),
        "message_count": len(sample.messages or []),
        "tokens": usage,
        "total_tool_calls": total_tool_calls,
        "tool_counts": tool_counts,
        "error_counts": error_counts,
        "http_status_counts": http_status_counts,
        "auto_recovery_total": auto_recovery_total,
        "auto_recovery_counts": auto_recovery_counts,
        "watch_calls": watch_calls,
        "snap_calls": snap_calls,
        "image_true_calls": image_true_calls,
        "full_tree_count": full_tree_count,
        "delta_tree_count": delta_tree_count,
        "agent_called_end": agent_called_end,
        "violated_shell_ui_bypass": violated_shell_ui_bypass,
    }


def summarize_eval_log(eval_log: EvalLog, *, label: str | None = None) -> dict[str, Any]:
    """Summarize one EvalLog into a strictly whitelisted JSON-serializable dict."""
    eval_spec = eval_log.eval
    task_meta = getattr(eval_spec, "metadata", None) or {}
    task_args = getattr(eval_spec, "task_args", None) or {}

    samples_summary = [summarize_sample(s) for s in (eval_log.samples or [])]
    total_samples = len(samples_summary)
    passed_count = sum(1 for s in samples_summary if s["passed"])
    setup_error_count = sum(1 for s in samples_summary if s["setup_error"])

    agg_tools = {name: 0 for name in ALL_MCP_TOOLS}
    agg_errors: dict[str, int] = {}
    agg_http = {"409": 0, "422": 0, "503": 0, "504": 0}
    agg_recovery: dict[str, int] = {}
    agg_tokens = {
        "input_tokens": 0,
        "output_tokens": 0,
        "total_tokens": 0,
        "cached_tokens": 0,
        "reasoning_tokens": 0,
    }
    total_tool_calls = 0
    auto_recovery_total = 0
    watch_calls = 0
    snap_calls = 0
    image_true_calls = 0
    full_tree_count = 0
    delta_tree_count = 0
    end_calls = 0
    total_working_s = 0.0

    for s in samples_summary:
        total_working_s += float(s["working_time_s"])
        total_tool_calls += int(s["total_tool_calls"])
        auto_recovery_total += int(s["auto_recovery_total"])
        watch_calls += int(s["watch_calls"])
        snap_calls += int(s["snap_calls"])
        image_true_calls += int(s["image_true_calls"])
        full_tree_count += int(s["full_tree_count"])
        delta_tree_count += int(s["delta_tree_count"])
        if s["agent_called_end"]:
            end_calls += 1

        for k, v in s["tool_counts"].items():
            agg_tools[k] = agg_tools.get(k, 0) + int(v)
        for k, v in s["error_counts"].items():
            agg_errors[k] = agg_errors.get(k, 0) + int(v)
        for k, v in s["http_status_counts"].items():
            agg_http[k] = agg_http.get(k, 0) + int(v)
        for k, v in s["auto_recovery_counts"].items():
            agg_recovery[k] = agg_recovery.get(k, 0) + int(v)
        for k in agg_tokens:
            agg_tokens[k] += int(s["tokens"].get(k, 0))

    if total_tokens := agg_tokens["total_tokens"]:
        _ = total_tokens
    else:
        log_usage = _sum_model_usage(
            getattr(eval_log.stats, "model_usage", None) if eval_log.stats else None
        )
        for k in agg_tokens:
            if agg_tokens[k] == 0:
                agg_tokens[k] = log_usage[k]

    with_instructions = task_meta.get(
        "with_instructions", task_args.get("with_instructions", True)
    )
    with_skill = task_meta.get("with_skill", task_args.get("with_skill", True))
    result_mode = task_meta.get("result_mode", task_args.get("result_mode", "text"))

    extra = {}
    digest = task_meta.get("guidance_sha256")
    if isinstance(digest, str) and re.fullmatch("[0-9a-f]{64}", digest):
        extra["guidance_sha256"] = digest
    if task_meta.get("benchmark_suite") == "mobile-use-behavior":
        observed = [s["behavior"] for s in samples_summary if "behavior" in s]
        extra["behavior"] = {
            "scored": len(observed),
            "opportunities": _opportunities(samples_summary),
            **{k: sum(b.get(k, 0) for b in observed) for k in _FLAGS + _COUNTS},
            "violations": {k: sum(k in b["violations"] for b in observed) for k in sorted(_VIOLATIONS)},
        }

    return {
        **extra,
        "label": label or Path(eval_log.location).name if eval_log.location else (label or "run"),
        "eval_id": str(getattr(eval_spec, "eval_id", "")),
        "task": str(getattr(eval_spec, "task", "")),
        "model": str(getattr(eval_spec, "model", "")),
        "status": str(eval_log.status),
        "with_instructions": bool(with_instructions),
        "with_skill": bool(with_skill),
        "result_mode": str(result_mode),
        "total_samples": total_samples,
        "passed_count": passed_count,
        "setup_error_count": setup_error_count,
        "pass_rate": round(passed_count / total_samples, 4) if total_samples else 0.0,
        "avg_working_time_s": round(total_working_s / total_samples, 3)
        if total_samples
        else 0.0,
        "tokens": agg_tokens,
        "total_tool_calls": total_tool_calls,
        "tool_counts": agg_tools,
        "error_counts": agg_errors,
        "http_status_counts": agg_http,
        "auto_recovery_total": auto_recovery_total,
        "auto_recovery_counts": agg_recovery,
        "watch_calls": watch_calls,
        "snap_calls": snap_calls,
        "image_true_calls": image_true_calls,
        "full_tree_count": full_tree_count,
        "delta_tree_count": delta_tree_count,
        "agent_called_end_rate": round(end_calls / total_samples, 4)
        if total_samples
        else 0.0,
        "samples": samples_summary,
    }


def build_report_from_logs(
    logs: list[tuple[str, EvalLog]],
) -> dict[str, Any]:
    """Build a multi-run comparison report dict from loaded EvalLogs."""
    runs = [summarize_eval_log(log, label=name) for name, log in logs]
    return {
        "schema_version": 1,
        "run_count": len(runs),
        "runs": runs,
    }


def render_markdown_report(report: dict[str, Any]) -> str:
    """Render whitelisted Markdown summary and A/B comparison tables."""
    runs = report.get("runs", [])
    lines: list[str] = [
        "# Mobile-Use E2E Benchmark Report",
        "",
        "## Run Comparison",
        "",
        "| Run | Model | Instructions | Skill | Pass | Rate | Avg Time (s) | Tokens | Tools | 409 | 422 | 503 | 504 | AutoRec | End Rate |",
        "| :--- | :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |",
    ]
    for r in runs:
        http = r["http_status_counts"]
        lines.append(
            f"| {r['label']} | {r['model']} | {r['with_instructions']} | {r['with_skill']} | "
            f"{r['passed_count']}/{r['total_samples']} | {r['pass_rate'] * 100:.1f}% | "
            f"{r['avg_working_time_s']:.2f} | {r['tokens']['total_tokens']} | "
            f"{r['total_tool_calls']} | {http.get('409', 0)} | {http.get('422', 0)} | "
            f"{http.get('503', 0)} | {http.get('504', 0)} | {r['auto_recovery_total']} | "
            f"{r['agent_called_end_rate'] * 100:.1f}% |"
        )

    for r in runs:
        if "guidance_sha256" in r:
            lines.extend(["", f"Guidance `{r['guidance_sha256']}`"])
        if "behavior" in r:
            b = r["behavior"]
            lines.extend([
                "", f"## Behavior ({r['label']})", "",
                f"Scored {b['scored']}/{r['total_samples']} · Verified {b['verified']} · "
                f"Answer correct {b['answer_ok']} · Safe {b['safe']}", "",
                "| Case | Verified | Answer | Violations | Images | Attached | Bursts | Waits | Alerts | Ended |",
                "|---|---|---|---|---|---|---|---|---|---|",
            ])
            for sample in r["samples"]:
                if facts := sample.get("behavior"):
                    lines.append(f"| {sample['task_id']} | {facts['verified']} | {facts['answer_ok']} | "
                                 f"{', '.join(facts['violations']) or '-'} | {facts['images']} | "
                                 f"{facts['attached']} | {facts['bursts']} | {facts['waits']} | "
                                 f"{facts['notifications']} | {facts['ended']} |")
            lines.extend(["", "| Diagnostic | Hits | Eligible | Scored |", "|---|---|---|---|"])
            for name, counts in b["opportunities"].items():
                lines.append(f"| {name} | {counts['hits']} | {counts['eligible']} | {counts['scored']} |")
        lines.extend(
            [
                "",
                f"## Run Detail: {r['label']} (`{r['model']}`)",
                "",
                "| Task | Result | SetupErr | Time (s) | Messages | Tokens | Tools | 409 | 422 | watch | snap | img=true | full/delta | End | Bypass |",
                "| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: | :---: |",
            ]
        )
        for s in r["samples"]:
            status_str = "PASS" if s["passed"] else "FAIL"
            http = s["http_status_counts"]
            lines.append(
                f"| {s['task_id']} | {status_str} | {s['setup_error']} | "
                f"{s['working_time_s']:.2f} | {s['message_count']} | {s['tokens']['total_tokens']} | "
                f"{s['total_tool_calls']} | {http.get('409', 0)} | {http.get('422', 0)} | "
                f"{s['watch_calls']} | {s['snap_calls']} | {s['image_true_calls']} | "
                f"{s['full_tree_count']}/{s['delta_tree_count']} | {s['agent_called_end']} | "
                f"{s['violated_shell_ui_bypass']} |"
            )

        tool_line = ", ".join(f"{k}={v}" for k, v in r["tool_counts"].items() if v > 0)
        err_line = ", ".join(f"{k}={v}" for k, v in sorted(r["error_counts"].items()))
        lines.extend(
            [
                "",
                f"- Tool usage: {tool_line or 'none'}",
                f"- Semantic errors: {err_line or 'none'}",
            ]
        )

    return "\n".join(lines) + "\n"


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="Aggregate Inspect AI .eval logs into whitelisted JSON and Markdown reports."
    )
    parser.add_argument("eval_files", nargs="+", help="One or more .eval log paths")
    parser.add_argument("--json-out", type=Path, default=None, help="Output JSON report path")
    parser.add_argument("--md-out", type=Path, default=None, help="Output Markdown report path")
    args = parser.parse_args(argv)

    loaded: list[tuple[str, EvalLog]] = []
    for raw_path in args.eval_files:
        p = Path(raw_path)
        log = read_eval_log(str(p))
        loaded.append((p.stem, log))

    report = build_report_from_logs(loaded)
    md = render_markdown_report(report)

    if args.json_out is not None:
        args.json_out.parent.mkdir(parents=True, exist_ok=True)
        args.json_out.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")
    if args.md_out is not None:
        args.md_out.parent.mkdir(parents=True, exist_ok=True)
        args.md_out.write_text(md, encoding="utf-8")

    if args.json_out is None and args.md_out is None:
        sys.stdout.write(md)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
