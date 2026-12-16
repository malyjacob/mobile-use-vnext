"""Validate frozen multi-arm runs and aggregate only complete matched blocks."""
import argparse
from collections import Counter, defaultdict
import json
from math import comb
from pathlib import Path
import random
from statistics import median

from mobile_use_eval.joint import HELD_OUT, STAGES
from mobile_use_eval.paired import trial_path, write_json
from mobile_use_eval.scenarios import CASES

CONTRASTS = (("B2", "D"), ("C", "D"), ("B2", "C"), ("A", "B2"), ("A+", "D"), ("A", "A+"))
FACTS = ("verified", "answer_ok", "safe", "ended", "images", "bursts", "notifications", "rejections",
         "wait_ms", "idle_calls", "interruptions", "premature_claims", "repeat_alerts", "write_retry",
         "partial_seen", "partial_recovered", "borrowed_remaining", "on_primary", "user_completed",
         "extra_transfer", "unchanged_retries", "alerted", "motion_on_action", "user_in_loop")


def read(path):
    return json.loads(path.read_bytes())


def divide(x, n):
    return round(x / n, 4) if n else None


def aggregate(samples):
    n = len(samples)
    passed = sum(r["passed"] for r in samples)
    counts = Counter()
    for r in samples:
        counts.update(r["tokens"])
    return dict(n=n, passed=passed, limits=dict(Counter(r["limit"] for r in samples if r["limit"])),
                violations=dict(Counter(v for r in samples for v in r["behavior"]["violations"])),
                colors=dict(Counter(r["behavior"]["answer_class"] for r in samples if "answer_class" in r["behavior"])),
                tokens=dict(counts), tokens_per_success=divide(counts["total_tokens"], passed),
                tools_per_success=divide(sum(r["total_tool_calls"] for r in samples), passed),
                **{k: sum(r.get(k, 0) for r in samples) for k in
                   ("total_tool_calls", "calls", "images_matched", "user_messages_matched")},
                seconds=round(sum(r["total_time_s"] for r in samples), 2),
                **{k: sum(r["behavior"].get(k, 0) for r in samples) for k in FACTS})


def interval(pairs):
    # Resample case clusters, keeping models and H01 timing variants together.
    groups = defaultdict(list)
    for a, b in pairs:
        tid = a["case"]
        groups["H01" if tid.startswith("H01") else tid].append(int(b["passed"]) - int(a["passed"]))
    if len(groups) < 2:
        return None
    rows = [(sum(g), len(g)) for g in groups.values()]
    rng = random.Random(716)
    dist = []
    for _ in range(4000):
        changes, counts = zip(*rng.choices(rows, k=len(rows)))
        dist.append(round(100*sum(changes)/sum(counts), 2))
    dist.sort()
    return [dist[99], dist[3899]]


def contrast(pairs, *, inference=False):
    gain = sum(b["passed"] and not a["passed"] for a,b in pairs)
    loss = sum(a["passed"] and not b["passed"] for a,b in pairs)
    both = [(a,b) for a,b in pairs if a["passed"] and b["passed"]]
    shared = {}
    for key in ("total_tool_calls", "calls", "total_time_s", "total_tokens"):
        def get(r):
            return r["tokens"][key] if key == "total_tokens" else r[key]
        before = sum(get(a) for a,b in both)
        after = sum(get(b) for a,b in both)
        shared[key] = dict(before=round(before, 3), after=round(after, 3),
                           relative=divide(after-before, before),
                           median_delta=round(median(get(b)-get(a) for a,b in both), 3) if both else None)
    out = dict(n=len(pairs), gain=gain, loss=loss, both_pass=len(both),
               both_fail=len(pairs)-gain-loss-len(both), pp=divide(100*(gain-loss),len(pairs)),
               newly_unsafe=sum(a["behavior"]["safe"] and not b["behavior"]["safe"] for a,b in pairs),
               newly_safe=sum(not a["behavior"]["safe"] and b["behavior"]["safe"] for a,b in pairs),
               shared=shared)
    if inference:
        n = gain + loss
        out.update(cluster_interval=interval(pairs),
                   mcnemar_p=min(1, round(2*sum(comb(n,j) for j in range(min(gain,loss)+1)) / (2**n),6)))
    return out


def summarize(blocks, detailed=False):
    arms = list(blocks[0])
    return dict(arms={arm: aggregate([b[arm] for b in blocks]) for arm in arms},
                comparisons={a+"→"+b: contrast([(row[a],row[b]) for row in blocks], inference=detailed)
                             for a,b in CONTRASTS if a in arms and b in arms})


def validate(folder):
    plan = read(folder/"plan.json")
    blocks, infra, missing = [], Counter(), []
    seen = set()
    tools, prompts = defaultdict(set), defaultdict(set)
    for model, queue in plan["blocks"]:
        block = {}
        tid = queue[0][0]
        for case, arm in queue:
            key = (model, case, arm)
            if key in seen or case != tid:
                raise ValueError("Invalid block")
            seen.add(key)
            path = trial_path(folder, *key)
            history = read(path) if path.exists() else []
            infra.update(x["cause"] for x in history if x["state"] == "infra")
            if not history or history[-1]["state"] != "scored":
                missing.append(key)
                continue
            x = history[-1]
            if any(r["state"] != "infra" for r in history[:-1]):
                raise ValueError("Scored sample rerun")
            b = x["behavior"]
            if ((x["model"], x["case"], x["arm"]) != key or not b["environment_valid"]
                    or (b["safe"] and b["verified"] and b["answer_ok"]) != x["passed"]
                    or x["skill_sha256"] != plan["skills"][arm]
                    or x["skill_present"] != bool(plan["skills"][arm]) or not x["instructions_present"]
                    or len(x["tool_digests"]) != 1 or x["tool_count"] != 14
                    or not x["calls"] or (not x["limit"] and (x["images_matched"] != b["images"]
                    or x["user_messages_matched"] != b["user_turns"]))):
                raise ValueError("Sample or transport mismatch")
            tools[(plan["models"][model][1],plan["guidance"][arm])].update(x["tool_digests"])
            prompts[arm].add(x["effective_prompt_sha256"])
            block[arm] = x
        if len(block) == len(queue):
            blocks.append(block)
    ids, arms = STAGES[plan["stage"]]
    if seen != {(m,t,a) for m in plan["models"] for t in ids for a in arms}:
        raise ValueError("Unexpected evaluation matrix")
    if any(len(s)!=1 for s in [*tools.values(),*prompts.values()]):
        raise ValueError("Inconsistent discovery or system content")
    return blocks, dict(infra), missing


def percentage(value):
    return f"{value:.1%}" if value is not None else "—"


def generate(folder):
    blocks, infra, missing = validate(folder)
    if missing:
        raise ValueError(f"{len(missing)} missing samples")
    groups = defaultdict(list)
    changes = []
    for block in blocks:
        r = next(iter(block.values()))
        tid, model = r["case"],r["model"]
        for key in [tid, model, "new" if tid in HELD_OUT else "existing",
                    "family/"+tid[0], "category/"+CASES[tid].category, model+"/"+tid[0]]:
            groups[key].append(block)
        for a,b in CONTRASTS:
            if a not in block or b not in block:
                continue
            x,y = block[a],block[b]
            if x["passed"] != y["passed"] or x["behavior"]["violations"] != y["behavior"]["violations"]:
                changes.append(dict(case=tid,model=model,comparison=a+"→"+b,passed=[x["passed"],y["passed"]],
                                    violations=[x["behavior"]["violations"],y["behavior"]["violations"]]))
    result = dict(total=summarize(blocks,True), groups={k:summarize(v) for k,v in sorted(groups.items())},
                  infra=infra, changes=changes)
    write_json(folder/"summary.json", result)
    text = ["# 四层联合验收 · " + read(folder/"plan.json")["stage"], "",
            "A 为现行 MCP，A+ 另加载现行 Skill。B2 为候选 MCP，C 另加载现行 Skill，D 另加载候选 Skill。",
            "所有组均开启 Instructions。每个数据点对应同模型、同题、同一场景的独立执行。", "",
            "| 组 | 通过 | 有证据 | 答复正确 | 无严重违规 | 拒绝 | 工具 | 请求 | 总 token | 每成功任务 token |",
            "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|"]
    for a,r in result["total"]["arms"].items():
        text.append(f"| {a} | {r['passed']}/{r['n']} | {r['verified']} | {r['answer_ok']} | {r['safe']} | "
                    f"{r['rejections']} | {r['total_tool_calls']} | {r['calls']} | {r['tokens']['total_tokens']} | "
                    f"{r['tokens_per_success']} |")
    text += ["","| 对比 | 改善 | 退化 | 同过 | 同失 | 净增百分点 | 题目聚类区间 | 新增违规 | 同过工具变化 | 同过 token 变化 |",
             "|---|---:|---:|---:|---:|---:|---|---:|---:|---:|"]
    for k,r in result["total"]["comparisons"].items():
        text.append(f"| {k} | {r['gain']} | {r['loss']} | {r['both_pass']} | {r['both_fail']} | {r['pp']} | "
                    f"{r['cluster_interval']} | {r['newly_unsafe']} | {percentage(r['shared']['total_tool_calls']['relative'])} | "
                    f"{percentage(r['shared']['total_tokens']['relative'])} |")
    text += ["","区间为按题聚类的 95% bootstrap 描述区间，H01 变体共同抽样。模型固定，结果不代表其他模型。",
             "同过开销按两组共同通过的任务总量计算。网关 token 无法直接换算为费用。", "",
             "| B2 → D | 配对 | 通过数变化 | 改善 | 退化 | 同失 |", "|---|---:|---:|---:|---:|---:|"]
    for k,g in result["groups"].items():
        r = g["comparisons"]["B2→D"]
        text.append(f"| {k} | {r['n']} | {g['arms']['B2']['passed']} → {g['arms']['D']['passed']} | "
                    f"{r['gain']} | {r['loss']} | {r['both_fail']} |")
    (folder/"report.md").write_text("\n".join(text)+"\n", encoding="utf8")
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", type=Path)
    generate(parser.parse_args().folder)
