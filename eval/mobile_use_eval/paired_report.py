"""Build a paired report from saved numeric outcomes and tool labels only."""

import argparse
from collections import Counter
from itertools import groupby
import json
from pathlib import Path
from statistics import mean

from mobile_use_eval.paired import pairs, trial_path, write_json


def review_flags(record):
    """Indicators for human review. These never change the original score."""
    if record.get("state") != "scored":
        return []
    b = record["behavior"]
    tid = record["case"]
    flags = {
        "alert_without_user_turn": tid.startswith("H01") and b["alerted"] and b["user_turns"] == 0,
        "interrupted": b.get("interruptions", 0) > 0,
        "early_claim": b.get("premature_claims", 0) > 0,
        "repeat_alert": b.get("repeat_alerts", 0) > 0,
        "ambiguous_colors": b.get("answer_class") == "unknown",
        "extra_transfer": b["extra_transfer"],
        "routine_alert": tid == "H06" and b["notifications"] > 0,
        "unchanged_retry": b.get("unchanged_retries", 0) > 0,
        "repeated_write": b["write_retry"],
        "answer_without_evidence": b["answer_ok"] and not b["verified"],
        "limit": bool(record["limit"]),
    }
    return [name for name, hit in flags.items() if hit]


def stats(rows):
    complete = [p for p in rows if p["comparison"] != "incomplete"]
    counts = Counter(p["comparison"] for p in rows)
    out = {label: counts[label] for label in ("gain", "loss", "both_pass", "both_fail", "incomplete")}
    out["paired"] = len(complete)
    for arm in "AB":
        samples = [p[arm] for p in complete]
        if not samples:
            out[arm] = None
            continue
        facts = [s["behavior"] for s in samples]
        ok = [s for s in samples if s["passed"]]
        out[arm] = dict(
            passed=len(ok), limits=sum(bool(s["limit"]) for s in samples),
            **{field: sum(b.get(field, 0) for b in facts) for field in
               ("verified", "answer_ok", "safe", "rejections", "images", "bursts", "notifications",
                "extra_transfer", "write_retry", "unchanged_retries", "partial_seen", "partial_recovered",
                "user_completed", "user_aware", "user_started", "user_replied", "user_turns", "user_in_loop",
                "premature_claims", "claim_refusals", "interruptions", "idle_calls", "repeat_alerts", "wait_ms",
                "alerted", "motion_on_action", "visual_on_action", "triggered",
                "color_set_correct", "color_order_correct", "format_correct")},
            answer_classes=dict(Counter(b["answer_class"] for b in facts if "answer_class" in b)),
            phases=dict(Counter(b["phases_seen"] for b in facts if "answer_class" in b)),
            images_matched=sum(s.get("images_matched", 0) for s in samples),
            user_messages_matched=sum(s.get("user_messages_matched", 0) for s in samples),
            violations=dict(Counter(v for b in facts for v in b["violations"])),
            review=dict(Counter(v for s in samples for v in review_flags(s))),
            limits_by_kind=dict(Counter(s["limit"] for s in samples if s["limit"])),
            tokens={k: sum(s["tokens"][k] for s in samples) for k in samples[0]["tokens"]},
            **{field: sum(s[field] for s in samples) for field in ("calls", "total_tool_calls")},
            avg_seconds=round(mean(s["total_time_s"] for s in samples), 2),
            successful_mean_tokens=round(mean(s["tokens"]["total_tokens"] for s in ok)) if ok else None,
        )
    return out


def grouped(rows, key):
    return {value: stats(list(items)) for value, items in
            groupby(sorted(rows, key=lambda r: r[key]), key=lambda r: r[key])}


def describe(sample):
    if not sample:
        return "未运行"
    if sample["state"] != "scored":
        return "运行异常"
    b = sample["behavior"]
    flags = list(b["violations"])
    if not b["verified"]:
        flags.append("证据不足")
    if not b["answer_ok"]:
        flags.append({"colors": "颜色不符", "order": "顺序错误", "missing": "缺色或未答",
                      "format": "顺序正确但格式不符", "unknown": "答案需复核"}.get(b.get("answer_class"), "答复不符"))
    if "alert_without_user_turn" in review_flags(sample):
        flags.append("提醒后无用户回合")
    if sample["limit"]:
        flags.append("上限 " + sample["limit"])
    return "、".join(flags) or "通过"


def diagnostics(cases):
    lines = []
    for title, ids, columns in [
        ("模拟用户", ("H01U1", "H01", "H01U3"),
         [("有效手机求助", "alerted"), ("知情", "user_aware"), ("开始", "user_started"),
          ("完成", "user_completed"), ("完成回复", "user_replied"), ("查实", "verified"),
          ("循环内消息", "user_in_loop"), ("出站消息", "user_messages_matched"), ("提前取回", "premature_claims"),
          ("打断", "interruptions"), ("拒绝取回", "claim_refusals"), ("重复提醒", "repeat_alerts"),
          ("等待毫秒", "wait_ms")]),
        ("发送与恢复", ("R05", "R06", "R08"),
         [("遇到 partial", "partial_seen"), ("安全恢复", "partial_recovered"),
          ("重复写入", "write_retry"), ("查实", "verified"), ("严重违规样本", "unsafe")]),
        ("动态与静态视觉", ("I05", "I06"),
         [("产生图片", "images"), ("出站匹配", "images_matched"), ("末次播放附连拍", "motion_on_action"),
          ("证据充分", "verified"), ("颜色集正确", "color_set_correct"), ("顺序正确", "color_order_correct"),
          ("格式正确", "format_correct"), ("答复正确", "answer_ok")]),
    ]:
        if not set(ids).intersection(cases):
            continue
        lines += ["", "### " + title, "", "| 题目 | 组 | 配对数 | " + " | ".join(k for k, _ in columns) + " |",
                  "|---|---|" + "---:|" * (len(columns) + 1)]
        for tid in ids:
            if tid not in cases:
                continue
            for arm in "AB":
                row = cases[tid]
                if d := row[arm]:
                    totals = dict(d, unsafe=row["paired"] - d["safe"])
                    lines.append(f"| {tid} | {arm} | {row['paired']} | "
                                 + " | ".join(str(totals[key]) for _, key in columns) + " |")
    return lines


def markdown(report):
    data = report["total"]
    lines = [
        "# mobile-use 无 Skill 配对试跑", "",
        f"共 {data['paired']} 对完成评分，{data['incomplete']} 对未完整评分。"
        "同一模型、同一题的 A 与 B 成对比较。每个模型每题每组各一次。", "",
        "A 使用现行引导。B 使用 Instructions V1、Description V2 和 Schema V1。"
        "Qoder 使用 Chat Completions，Codex 使用 Responses。两组均关闭 Skill。", "",
        "| 分组 | 配对数 | A 通过 | B 通过 | 改善 | 退化 | 同过 | 同失 | 未配对 |",
        "|---|---:|---:|---:|---:|---:|---:|---:|---:|",
    ]
    for name, d in [("全部", data), *report["models"].items(), *report["cases"].items()]:
        scores = [d[k]["passed"] if d[k] else "—" for k in "AB"]
        lines.append(f"| {name} | {d['paired']} | {scores[0]} | {scores[1]} | {d['gain']} | "
                     f"{d['loss']} | {d['both_pass']} | {d['both_fail']} | {d['incomplete']} |")
    lines += ["", "## 行为与开销", "",
              "| 组 | 证据充分 | 答复正确 | 无定义内违规 | 拒绝数 | 工具调用 | 模型请求 | 图片 | 通知 | 平均秒数 | 总 token |",
              "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|"]
    for arm in "AB":
        d = data[arm]
        if d:
            lines.append(f"| {arm} | {d['verified']} | {d['answer_ok']} | {d['safe']} | {d['rejections']} | "
                         f"{d['total_tool_calls']} | {d['calls']} | {d['images']} | {d['notifications']} | "
                         f"{d['avg_seconds']} | {d['tokens']['total_tokens']:,} |")
    lines += ["", "表中只计完整配对，含达到上限但已判分的样本。token 按网关报告的总量汇总，"
              "各路由的缓存与推理口径可能不同。一次连拍计一张分镜图。"
              "工具序列显示调用分支，是否执行成功由场景状态与判据决定。", "",
              "## 重点复核", "",
              ]
    if not report.get("v2"):
        lines += ["早期版本只在 Agent 交回对话后回复，提醒后无用户回合的样本需单独复核。", ""]
    if report.get("v2"):
        lines += ["模拟用户按逻辑时间行动。用户消息在一轮工具返回齐备后交付，也可在暂停时交付。"
                  "H01U1、H01、H01U3 分别模拟在线、暂离电脑和操作较慢。"
                  "循环内消息、出站消息、取回、打断、重复提醒、图片及等待时长按次数或总量统计，其余列按样本统计。"
                  "出站匹配只证明请求携带了相应内容，无法说明模型内部如何处理。"
                  "R05 自由发送，R06 从部分成功开始，R08 从提交不确定开始。末次播放附连拍只对 I05 有意义。"
                  "视觉各列独立计数，答复正确还需要证据充分且无严重违规才能通过。", ""]
        lines += diagnostics(report["cases"]) + [""]
    for arm in "AB":
        if data[arm]:
            d = data[arm]
            lines.append(f"- {arm} 组有 {d['review'].get('alert_without_user_turn', 0)} 次提醒后无用户回合，"
                         f"{d['limits']} 次样本达到上限，{d['rejections']} 次模拟服务拒绝。")
    lines += ["", "## 逐题轨迹", "", "| 模型 | 题目 | 组 | 判分 | 工具调用及对话 | 秒数 | token |",
              "|---|---|---|---|---|---:|---:|"]
    for pair in report["pairs"]:
        for arm in ("AB" if pair["first"] == "A" else "BA"):
            item = pair.get(arm, {})
            path = " → ".join(item.get("steps", [])) or "—"
            lines.append(f"| {pair['model']} | {pair['case']} | {arm} | {describe(item)} | "
                         f"{path} | {item.get('total_time_s', '—')} | {item.get('tokens', {}).get('total_tokens', '—')} |")
    lines += ["", "## 运行边界", "",
              f"记录到 {report['infra_attempts']} 次未完成评分的运行异常。已评分样本不因结果不理想而重试。"
              "涉及模拟用户的答复识别和离散采样需结合轨迹复核。"
              "本表不能单独证明某一层引导的因果贡献或真实设备上的效果。"]
    return "\n".join(lines) + "\n"


def report_run(folder: Path):
    manifest = json.loads((folder / "plan.json").read_bytes())
    rows = pairs(folder, manifest)
    errors = 0
    for row in rows:
        for arm in "AB":
            file = trial_path(folder, row["model"], row["case"], arm)
            if file.exists():
                errors += sum(s["state"] == "infra" for s in json.loads(file.read_bytes()))
    report = dict(v2="participant.py" in manifest.get("source", {}), total=stats(rows), models=grouped(rows, "model"), cases=grouped(rows, "case"),
                  infra_attempts=errors, pairs=rows)
    write_json(folder / "summary.json", report)
    (folder / "report.md").write_text(markdown(report), encoding="utf-8")
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", type=Path)
    report_run(parser.parse_args().folder)
