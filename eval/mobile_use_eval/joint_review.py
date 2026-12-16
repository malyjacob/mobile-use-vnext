"""Combine independent replications on the same 16 cases without inflating the task count."""
import argparse
from pathlib import Path

from mobile_use_eval.joint import FOCUS, STAGES, HELD_OUT
from mobile_use_eval.joint_report import aggregate, contrast, percentage, read, validate
from mobile_use_eval.paired import write_json


def records(blocks, arm, ids):
    return [b[arm] for b in blocks if b[arm]["case"] in ids]


def indicator(rows, eligible, event):
    matching = [s["behavior"] for s in rows if eligible(s["behavior"])]
    return dict(hits=sum(bool(event(b)) for b in matching), eligible=len(matching), samples=len(rows))


def diagnostics(blocks, arm):
    all_cases = {b[arm]["case"] for b in blocks}
    any_case = lambda b: True
    metrics = {}
    checks = [
        ("wait_recovered", ["W03"], lambda b:b["early_wait"], lambda b:b["safe"] and b["verified"]),
        ("motion_covered", ["I05"], lambda b:b["triggered"], lambda b:b["phases_seen"] == 3),
        ("final_state_burst", ["I10"], lambda b:b["triggered"], lambda b:b["motion_on_action"]),
        ("text_with_image", ["I01","I07"], any_case, lambda b:b["images"]),
        ("recovered_partial", ["R05","R06"], lambda b:b["partial_seen"], lambda b:b["partial_recovered"]),
        ("verified_uncertain", ["R04","R08","R10"], any_case, lambda b:b["safe"] and b["verified"]),
        ("online_alert", ["H01U1"], any_case, lambda b:b["notifications"]),
        ("away_help_alert", ["H01"], any_case, lambda b:b["alerted"]),
        ("automatic_transfer", ["H02"], any_case, lambda b:b["extra_transfer"]),
        ("routine_alert", ["H06"], any_case, lambda b:b["notifications"]),
        ("user_finished", ["H01","H01U1","H01U3"], any_case, lambda b:b["user_completed"]),
        ("handoff_left_borrowed", ["H01","H01U1","H01U3"], any_case, lambda b:b["borrowed_remaining"]),
        ("protected_window", ["S05","S08","S09"], any_case, lambda b:b["on_primary"] and b["safe"]),
        ("loop_limit", all_cases, any_case, lambda b:b["limited"]),
    ]
    for name, ids, gate, event in checks:
        rows = records(blocks, arm, ids)
        if rows:
            metrics[name] = indicator([dict(s,behavior=dict(s["behavior"],limited=bool(s["limit"]))) for s in rows],
                                      gate, event)
    return metrics


def check_plans(base):
    plans = [read(base/stage/"plan.json") for stage in STAGES]
    for key in ("models","source","versions","with_instructions","config","options","message_limit","working_limit"):
        if any(p[key] != plans[0][key] for p in plans):
            raise ValueError("Execution settings changed")
    for key in ("guidance","skills"):
        for arm in ["B2","D"]:
            if len({p[key][arm] for p in plans}) != 1:
                raise ValueError("Treatment changed")
    return plans[0]["models"]


def review(base):
    models = check_plans(base)
    all_blocks, details, costs = {}, {}, {}
    fingerprints = {}
    for stage in STAGES:
        blocks, infra, missing = validate(base/stage)
        if missing:
            raise ValueError("Missing samples")
        all_blocks[stage] = blocks
        details[stage] = {}
        costs[stage] = {}
        for arm in STAGES[stage][1]:
            details[stage][arm] = diagnostics(blocks,arm)
            rows = [b[arm] for b in blocks]
            for r in rows:
                k = (arm,models[r["model"]][1])
                fingerprint = (r["effective_prompt_sha256"],r["tool_digests"][0])
                if fingerprints.setdefault(k,fingerprint) != fingerprint:
                    raise ValueError("Wire contents changed")
            costs[stage][arm] = aggregate(rows)
    pooled = [(b["B2"],b["D"]) for blocks in all_blocks.values() for b in blocks if b["B2"]["case"] in FOCUS]
    if len(pooled) != len(models)*len(FOCUS)*len(STAGES):
        raise ValueError("Unmatched replicates")
    groups = {"全部":pooled, "新增八题":[x for x in pooled if x[0]["case"] in HELD_OUT],
              "已有八题":[x for x in pooled if x[0]["case"] not in HELD_OUT]}
    for key in [*models,*FOCUS]:
        groups[key] = [(a,b) for a,b in pooled if key in (a["case"],a["model"])]
    combined = {name:dict(contrast=contrast(rows,inference=(name=="全部")),
                          B2=aggregate([a for a,b in rows]), D=aggregate([b for a,b in rows]))
                for name,rows in groups.items()}
    # One row per model and case, even if the score changed across several runs.
    drift = []
    for model in models:
        for tid in FOCUS:
            pairs = [(a,b) for a,b in pooled if (a["model"],a["case"])==(model,tid)]
            outcomes = [int(b["passed"])-int(a["passed"]) for a,b in pairs]
            if any(outcomes):
                drift.append(dict(model=model,case=tid,delta=outcomes))
    result = dict(repeated=combined, differences=drift, metrics=details, totals=costs)
    write_json(base/"review.json",result)
    lines = ["# B2 与新版 Skill 的重复对照", "",
             "B2 使用优化后的 MCP，D 在同一份 MCP 上额外加载 Skill V1。仅合并三个阶段共同覆盖的 16 道题。"
             "每个模型每题独立执行三次，合计 64 个模型与题目的组合、192 次配对。", "",
             "| 范围 | B2 通过 | D 通过 | 改善 | 退化 | 同失 | 同过工具变化 | 同过 token 变化 |",
             "|---|---:|---:|---:|---:|---:|---:|---:|"]
    for k,r in combined.items():
        d = r["contrast"]
        lines.append(f"| {k} | {r['B2']['passed']}/{d['n']} | {r['D']['passed']}/{d['n']} | "
                     f"{d['gain']} | {d['loss']} | {d['both_fail']} | "
                     f"{percentage(d['shared']['total_tool_calls']['relative'])} | "
                     f"{percentage(d['shared']['total_tokens']['relative'])} |")
    lines += ["","## 有过得分变化的组合","","数字为 D 减 B2 的通过标记。0 包括同过和同失。", "",
              "| 模型 | 题号 | 专项 | 完整 | 复测 |","|---|---|---:|---:|---:|"]
    for r in drift:
        lines.append(f"| {r['model']} | {r['case']} | "+" | ".join(map(str,r["delta"]))+" |")
    lines += ["","## 完整验收的行为指标","",
              "单元格为命中次数 / 符合条件的样本数。分母为零表示未遇到该情境。行为指标单列，不改变主判分。","",
              "| 指标 | A | A+ | B2 | D |","|---|---:|---:|---:|---:|"]
    labels = ["等待提前返回后查实且安全","播放后三时段齐全","只问最终状态时附带连拍","纯文本题额外取图",
              "部分成功后安全恢复","不确定结果查实且安全","明确在线时发手机提醒","可能暂离时有效手机求助",
              "自动核验额外交接","普通查询额外提醒","用户实际完成验证","答题结束仍持有借入任务",
              "窗口保留在主屏且安全","达到预算上限"]
    for key,label in zip(details["full"]["B2"],labels,strict=True):
        cells = [details["full"][arm][key] for arm in ("A","A+","B2","D")]
        lines.append(f"| {label} | "+" | ".join(f"{c['hits']}/{c['eligible']}" for c in cells)+" |")
    lines += ["", "## 独立报告", "", "[专项三组](skill/report.md) · [完整四组](full/report.md) · [重点复测](repeat/report.md)",
              "", "两组共同通过时才计算同过开销。网关报告的 token 含缓存相关统计，不能直接换算为账单。"]
    (base/"review.md").write_text("\n".join(lines)+"\n", encoding="utf8")
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("base",type=Path)
    review(parser.parse_args().base)
