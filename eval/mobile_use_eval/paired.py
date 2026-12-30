"""Paired no-Skill runs against the local Magpie gateway. No device access."""

from __future__ import annotations

import argparse
from concurrent.futures import ProcessPoolExecutor
from datetime import datetime, timezone
import hashlib
from importlib.metadata import version
import json
import logging
import os
from pathlib import Path
import random
import tempfile
from urllib.parse import urlparse

from inspect_ai import eval as inspect_eval
from inspect_ai.model import GenerateConfig, get_model

from mobile_use_eval.behavior import mobile_use_behavior, prompt_text
from mobile_use_eval.delivery import audit_delivery
from mobile_use_eval.guidance import Guidance, ROOT
from mobile_use_eval.oracles import ALL_MCP_TOOLS
from mobile_use_eval.report import summarize_sample
from mobile_use_eval.scenarios import CASES

MODELS = {
    "qoder-cn/dfmodel": ("max", "chat/completions"),
    "qoder-cn/qfmodel": ("xhigh", "chat/completions"),
    "codex/gpt-6.2-sol": ("xhigh", "responses"),
    "codex/gpt-6.3-astra": ("high", "responses"),
}
PILOT = ("W03", "I05", "H01", "R05")
PILOT_V2 = ("H01", "H01U1", "H01U3", "R05", "R06", "R08", "I05", "I06")
GUIDES = {
    "A": "v0.json",
    "B": "v1-instructions-v2-descriptions-v1-schemas.json",
}
CONFIG = dict(max_retries=0, timeout=90, max_tokens=8192, cache=False)
OPTIONS = dict(strict_tools=False, stream=False, responses_store=False)
KINDS = ("find", "list", "open", "claim", "handoff", "close", "kill")
ACTIONS = ("tap", "long_press", "text", "scroll", "swipe", "key", "double_tap", "pinch")


def write_json(path, data):
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    tmp.replace(path)


def schedule(ids, seed, epoch=1):
    """Half the models see A first on each case. Reverse sides on even epochs."""
    rng = random.Random(seed)
    models = list(MODELS)
    rng.shuffle(models)
    ids = list(ids)
    rng.shuffle(ids)
    positions = {tid: n for n, tid in enumerate(ids)}
    queues = {}
    for index, model in enumerate(models):
        order = ids.copy()
        rng.shuffle(order)
        queues[model] = [
            (tid, arm) for tid in order
            for arm in ("AB" if (index + positions[tid] + epoch - 1) % 2 == 0 else "BA")
        ]
    return queues


def plan(folder, snapshots, ids, seed, epoch, workers):
    paths = {arm: snapshots / name for arm, name in GUIDES.items()}
    sources = [Path(__file__).with_name(f + ".py") for f in (
        "behavior", "scenarios", "participant", "delivery", "guidance", "paired", "report", "oracles")]
    sources.append(ROOT / "eval" / "fixture" / "main.go")
    data = {
        "seed": seed, "epoch": epoch, "workers": workers, "with_skill": False, "with_instructions": True,
        "config": CONFIG, "options": OPTIONS, "message_limit": 32, "working_limit": 120,
        "versions": {k: version(k) for k in ("inspect-ai", "mcp", "openai")},
        "source": {f.name: hashlib.sha256(f.read_bytes()).hexdigest() for f in sources},
        "guidance": {arm: Guidance.read(path).digest for arm, path in paths.items()},
        "models": MODELS, "queue": schedule(ids, seed, epoch),
    }
    if len(set(data["guidance"].values())) != 2:
        raise ValueError("A and B need different discovery snapshots")
    folder.mkdir(parents=True, exist_ok=True)
    manifest = folder / "plan.json"
    if manifest.exists():
        if json.loads(manifest.read_bytes()) != json.loads(json.dumps(data)):
            raise ValueError("Plan changed. Use a new run directory.")
    else:
        write_json(manifest, data)
    return data, paths


def wait_flags(args):
    if not isinstance(args, dict):
        return ["other"]
    flags = []
    if "target" in args:
        until = args.get("until", "exists")
        flags.append(until if until in ("exists", "absent", "unique") else "other")
        if "state" in args:
            flags.append("state")
    if args.get("stable") is True:
        flags.append("stable")
    elif "target" not in args:
        flags.append("elapsed")
    return flags


def steps(messages):
    """Only known tool names, branches and boolean options. Never persist arguments."""
    path = []
    for message in messages:
        if message.role == "user" and path:
            path.append("user")
        if message.role != "assistant":
            continue
        calls = message.tool_calls or []
        if not calls:
            path.append("reply")
        for call in calls:
            args = call.arguments if isinstance(call.arguments, dict) else {}
            name = call.function if call.function in ALL_MCP_TOOLS else "other"
            flags = []
            if name == "app":
                kind = args.get("kind")
                flags.append(kind if kind in KINDS else "other")
            elif name == "act":
                # Older offline traces stored the action under operation.type.
                legacy = args.get("operation")
                op = legacy if "kind" not in args and isinstance(legacy, dict) else args
                action = op.get("kind") if op is args else op.get("type")
                flags.append(action if action in ACTIONS else "other")
                if action == "text":
                    if op is not args and "submit" not in op:
                        flags.append("draft" if op.get("auto_submit") is not True else
                                     "button" if op.get("submit_ref", "enter_key") != "enter_key" else "auto")
                    else:
                        submit = op.get("submit")
                        flags.append("draft" if submit is None else
                                     "auto" if submit == "enter_key" else "button")
                if "watch" in args:
                    flags.append("burst")
                if "wait_for" in args:
                    flags.append("wait_for")
                    flags.extend(wait_flags(args["wait_for"]))
            elif name == "wait_for":
                flags.extend(wait_flags(args))
            elif name == "inspect":
                flags.append("ref" if "ref" in args else "target" if "target" in args else "tree")
                if "state" in args:
                    flags.append("state")
            if args.get("image") is True:
                flags.append("image")
            path.append(".".join([name, *flags]))
    return path


def sent_prompt(body):
    parts = [body["instructions"]] if body.get("instructions") else []
    for msg in body.get("messages", body.get("input", [])):
        if msg.get("role") not in {"developer", "system"}:
            continue
        content = msg["content"]
        parts.append(content if isinstance(content, str) else "".join(t.get("text", "") for t in content))
    return "\n".join(parts).strip()


def run_sample(model_id, tid, source, digest, *, skill_path="", skill_sha256=None):
    """Audit the transport before sending. Keep only the whitelisted result."""
    effort, endpoint = MODELS[model_id]
    model = get_model("openai-api/magpie/" + model_id, memoize=False,
                      config=GenerateConfig(reasoning_effort=effort, **CONFIG),
                      responses_api=endpoint == "responses", **OPTIONS)
    task = mobile_use_behavior(tid, str(source), with_skill=bool(skill_path), with_instructions=True,
                               skill_path=str(skill_path))
    if task.metadata["skill_sha256"] != skill_sha256:
        raise ValueError("Skill changed")
    expected = prompt_text(Guidance.read(source).instructions, skill_path).strip()
    if task.metadata["guidance_sha256"] != digest:
        raise ValueError("Snapshot changed")
    wire = {"calls": 0, "http": [], "images_sent": 0, "tool_digests": []}

    async def before(request):
        body = json.loads(request.content)
        actual = (body.get("reasoning") or {}).get("effort") if endpoint == "responses" else body.get("reasoning_effort")
        tools = body.get("tools", [])
        names = {t.get("function", t).get("name") for t in tools}
        if (str(request.url) != os.environ["MAGPIE_BASE_URL"].strip().rstrip("/") + "/" + endpoint
                or actual != effort or body.get("model") != model_id or names != set(ALL_MCP_TOOLS)):
            raise ValueError("Request metadata mismatch")
        actual_prompt = sent_prompt(body)
        if actual_prompt != expected or len(tools) != 14:
            raise ValueError("Request metadata mismatch")
        wire.update(effective_prompt_sha256=hashlib.sha256(actual_prompt.encode()).hexdigest(),
                    prompt_bytes=len(actual_prompt.encode()), skill_sha256=skill_sha256,
                    skill_present=bool(skill_path), instructions_present=True, tool_count=len(tools))
        audit.check(body)
        wire["calls"] += 1
        wire["images_sent"] += int(b"image_url" in request.content)
        fingerprint = hashlib.sha256(json.dumps(tools, sort_keys=True).encode()).hexdigest()
        if fingerprint not in wire["tool_digests"]:
            wire["tool_digests"].append(fingerprint)

    async def after(response):
        wire["http"].append(response.status_code)

    client = model.api.client._client
    client.event_hooks["request"].append(before)
    client.event_hooks["response"].append(after)
    # Inspect's intermediate logs, including synthetic chat and images, are disposable.
    with tempfile.TemporaryDirectory() as tmp, audit_delivery() as audit:
        log = inspect_eval(task, model=model, display="none", max_samples=1, log_dir=tmp,
                           log_model_api=False, log_images=False, log_realtime=False,
                           fail_on_error=True, retry_on_error=0)[0]
        wire.update(images_matched=audit.count("image"), user_messages_matched=audit.count("user"))
        sample = log.samples[0] if log.samples else None
        if log.status != "success" or not sample or sample.error or not wire["calls"]:
            err = (sample.error if sample else None) or log.error
            msg = str(getattr(err, "message", "")).lower()
            kind = "http" if any(c >= 400 for c in wire["http"]) else "runtime"
            for match in ("timeout", "connection", "request metadata mismatch", "invalid schema", "context length",
                          "invalid simulation environment"):
                if match in msg:
                    kind = match.replace(" ", "_")
            return {"state": "infra", "cause": kind, **wire}
        info = summarize_sample(sample)
        if "behavior" not in info or info["setup_error"]:
            return {"state": "infra", "cause": "missing_score", **wire}
        limit = sample.limit.type if sample.limit else None
        facts = info["behavior"]
        if not facts.get("environment_valid"):
            return {"state": "infra", "cause": "environment", **wire}
        # A budget stop may leave a last tool result with no further generation.
        if audit.missing or (not limit and (wire["images_matched"] != facts["images"]
                                            or wire["user_messages_matched"] != facts["user_turns"])):
            return {"state": "infra", "cause": "delivery", **wire}
        return {
            **wire, "state": "scored", "limit": limit, "steps": steps(sample.messages),
            "model_turns": sum(m.role == "assistant" for m in sample.messages),
            **{k: info[k] for k in ("tokens", "working_time_s", "total_time_s", "total_tool_calls",
                                     "tool_counts", "behavior", "passed")},
        }

def trial_path(folder, model, tid, arm):
    return folder / (model.replace("/", "_") + "-" + tid + "-" + arm + ".json")


def run_queue(folder, model, queue, paths, digests, skills=None):
    logging.disable(logging.CRITICAL)
    for tid, arm in queue:
        path = trial_path(folder, model, tid, arm)
        history = json.loads(path.read_bytes()) if path.exists() else []
        if history and history[-1]["state"] == "scored":
            continue
        start = datetime.now(timezone.utc).isoformat()
        try:
            result = run_sample(model, tid, paths[arm], digests[arm], **(skills[arm] if skills else {}))
        except Exception as exc:
            # Fail closed. Never print provider errors, response bodies or credentials.
            result = {"state": "infra", "cause": type(exc).__name__}
        history.append(dict(model=model, case=tid, arm=arm, started=start, **result))
        write_json(path, history)
        print(model, tid, arm, result["state"], result.get("passed", result.get("cause")),
              result.get("calls", 0), flush=True)
        if result["state"] == "infra":
            # Resume from the failed sample after fixing a transport/setup error.
            return False
    return True


def pairs(folder, manifest):
    rows = []
    for model, queue in manifest["queue"].items():
        for i in range(0, len(queue), 2):
            tid, first = queue[i]
            row = {"model": model, "case": tid, "first": first}
            for arm in "AB":
                path = trial_path(folder, model, tid, arm)
                if path.exists():
                    row[arm] = json.loads(path.read_bytes())[-1]
            label = "incomplete"
            if all(row.get(k, {}).get("state") == "scored" for k in "AB"):
                a, b = row["A"]["passed"], row["B"]["passed"]
                label = ("both_pass" if a else "both_fail") if a == b else ("gain" if b else "loss")
            rows.append(dict(**row, comparison=label))
    return rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument("--snapshots", type=Path, default=ROOT / ".state/agent-guidance/snapshots")
    parser.add_argument("--seed", type=int, default=20261216)
    parser.add_argument("--epoch", type=int, default=1)
    parser.add_argument("--workers", type=int, choices=range(1, 4), default=3)
    cases = parser.add_mutually_exclusive_group()
    cases.add_argument("--all-cases", action="store_true")
    cases.add_argument("--pilot-v2", action="store_true")
    parser.add_argument("--plan-only", action="store_true")
    args = parser.parse_args()
    folder = args.output.resolve()
    ids = CASES if args.all_cases else PILOT_V2 if args.pilot_v2 else PILOT
    manifest, paths = plan(folder, args.snapshots.resolve(), ids,
                           args.seed, args.epoch, args.workers)
    if args.plan_only:
        return
    base = urlparse(os.getenv("MAGPIE_BASE_URL", ""))
    if (base.hostname not in {"localhost", "127.0.0.1", "::1"} or base.path.rstrip("/") != "/v1"
            or base.username or base.query or base.fragment or not os.getenv("MAGPIE_API_KEY")):
        raise ValueError("Expected the local Magpie v1 endpoint and API key in the environment")
    with ProcessPoolExecutor(max_workers=args.workers) as pool:
        jobs = [pool.submit(run_queue, folder, m, q, paths, manifest["guidance"])
                for m, q in manifest["queue"].items()]
        for job in jobs:
            job.result()
    results = pairs(folder, manifest)
    write_json(folder / "pairs.json", results)
    if any(row["comparison"] == "incomplete" for row in results):
        raise SystemExit("Incomplete run. Check the sanitized sample records before resuming.")


if __name__ == "__main__":
    main()
