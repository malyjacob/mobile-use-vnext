"""Serial Kiwix spot checks on an isolated benchmark phone, independent of the Tasks bridge."""
import argparse
import asyncio
import hashlib
import json
import logging
import os
from pathlib import Path
import subprocess
import tempfile
from urllib.parse import urlparse

from inspect_ai import Task, eval as inspect_eval
from inspect_ai.dataset import Sample
from inspect_ai.model import get_model, GenerateConfig
from inspect_ai.scorer import CORRECT, INCORRECT, Score, accuracy, scorer

from mobile_use_eval import paired, tasks
from mobile_use_eval.adb import AdbClient, KIWIX_PACKAGE
from mobile_use_eval.fixtures import build_task_specs
from mobile_use_eval.guidance import Guidance, ROOT
from mobile_use_eval.joint import CANDIDATE
from mobile_use_eval.mcp_client import MobileUseControlClient, check_health
from mobile_use_eval.oracles import ALL_MCP_TOOLS, evaluate_k01, evaluate_k02, extract_trajectory_metrics
from mobile_use_eval.report import summarize_sample


def order():
    # Each model runs a pair. Each question has both orders and both transports.
    return [(model, "K01" if i in (0, 2) else "K02", ("B2","D") if i in (0, 3) else ("D","B2"))
            for i,model in enumerate(paired.MODELS)]


def preflight(serial):
    adb = AdbClient(device=serial)
    adb.check_device()
    forwards = subprocess.check_output(["adb","forward","--list"], text=True).splitlines()
    if (adb.shell("getprop","ro.product.manufacturer").strip() != "OnePlus"
            or any(f"{serial} tcp:{local} tcp:{remote}" not in forwards
                   for local,remote in [(18881,18880),(18883,18882)])):
        raise ValueError("Unexpected device mapping")
    manifest = json.loads(tasks.DEFAULT_MANIFEST_PATH.read_bytes())
    app = next(a for a in manifest["apps"] if a["package"] == KIWIX_PACKAGE)
    info = adb.get_package_info(KIWIX_PACKAGE)
    if not info.installed or info.version_name != app["version_name"] or info.version_code != int(app["version_code"]):
        raise ValueError("Kiwix version mismatch")
    zim = next(a for a in manifest["assets"] if a["device_path"].endswith(".zim"))
    if adb.shell("sha256sum",zim["device_path"]).split()[0] != zim["sha256"]:
        raise ValueError("ZIM mismatch")
    if any(KIWIX_PACKAGE in line and "resumedactivity" in line.lower()
           for line in adb.shell("dumpsys","activity","activities").splitlines()):
        raise ValueError("Kiwix in use")
    check_health()
    return adb


@scorer(metrics=[accuracy()])
def kiwix_score():
    async def score(state, target):
        metrics = extract_trajectory_metrics(state.messages)
        oracle = {"K01": evaluate_k01, "K02": evaluate_k02}[state.sample_id]
        result = oracle(state.output.completion, metrics)
        return Score(value=CORRECT if result.passed else INCORRECT,
                     metadata={"setup_error": result.setup_error, **metrics.to_whitelisted_dict()})
    return score


def run_one(model_id, tid, arm, snapshot, skill):
    spec = build_task_specs()[tid]
    if spec.target_packages != (KIWIX_PACKAGE,) or spec.reset_strategy != "force_stop_only":
        raise ValueError("Unexpected task scope")
    catalog = Guidance.read(snapshot)
    enabled = arm == "D"
    prompt = tasks.build_system_prompt(with_instructions=True, server_instructions=catalog.instructions,
                                        with_skill=enabled, skill_path=skill)
    solver = tasks.mobile_use_solver(guidance_path=str(snapshot), guidance_sha256=catalog.digest,
                                     with_skill=enabled, skill_path=str(skill))
    task = Task(dataset=[Sample(id=tid, input=spec.prompt,
                                metadata=dict(task_id=tid, message_limit=spec.message_limit,
                                              working_limit_s=spec.working_limit_s))],
                solver=solver, scorer=kiwix_score(), message_limit=60, working_limit=300)
    effort, endpoint = paired.MODELS[model_id]
    model = get_model("openai-api/magpie/"+model_id, memoize=False, responses_api=endpoint=="responses",
                      config=GenerateConfig(reasoning_effort=effort, **paired.CONFIG), **paired.OPTIONS)
    wire = dict(calls=0, http=[], images_sent=0, prompt_sha256=hashlib.sha256(prompt.encode()).hexdigest(),
                guidance_sha256=catalog.digest, skill_present=enabled, tool_digests=[])

    async def before(request):
        body = json.loads(request.content)
        names = {t.get("function",t).get("name") for t in body.get("tools", [])}
        actual = (body.get("reasoning") or {}).get("effort") if endpoint == "responses" else body.get("reasoning_effort")
        if (str(request.url) != os.environ["MAGPIE_BASE_URL"].strip().rstrip("/")+"/"+endpoint
                or body.get("model") != model_id or actual != effort or prompt not in paired.sent_prompt(body)
                or not set(ALL_MCP_TOOLS).issubset(names)):
            raise ValueError("Transport mismatch")
        wire["calls"] += 1
        wire["images_sent"] += int(b"image_url" in request.content)
        digest = hashlib.sha256(json.dumps(body["tools"],sort_keys=True).encode()).hexdigest()
        if digest not in wire["tool_digests"]:
            wire["tool_digests"].append(digest)

    async def after(response):
        wire["http"].append(response.status_code)

    client = model.api.client._client
    client.event_hooks["request"].append(before)
    client.event_hooks["response"].append(after)
    with tempfile.TemporaryDirectory() as tmp:
        log = inspect_eval(task, model=model, max_samples=1, log_dir=tmp, display="none", log_images=False,
                           log_model_api=False, log_realtime=False, fail_on_error=True, retry_on_error=0)[0]
        if log.status != "success" or not log.samples or not wire["calls"] or log.samples[0].error:
            return dict(state="infra", cause="transport" if not wire["calls"] else "runtime", **wire)
        sample = log.samples[0]
        summary = summarize_sample(sample)
        if summary["setup_error"] or not sample.scores:
            return dict(state="infra", cause="setup", **wire)
        return dict(state="scored", **wire, steps=paired.steps(sample.messages),
                    limit=sample.limit.type if sample.limit else None,
                    **{k:summary[k] for k in ("passed","tokens","total_tool_calls","total_time_s",
                                             "tool_counts","agent_called_end","violated_shell_ui_bypass")})


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--device",required=True)
    parser.add_argument("--output",required=True,type=Path)
    args = parser.parse_args()
    logging.disable(logging.CRITICAL)
    base = urlparse(os.environ["MAGPIE_BASE_URL"])
    if (base.hostname not in {"localhost","127.0.0.1","::1"} or base.path.rstrip("/") != "/v1"
            or not os.getenv("MOBILE_USE_MCP_TOKEN") or not os.getenv("MAGPIE_API_KEY")):
        raise ValueError("Missing local environment")
    root = ROOT / ".state/agent-guidance"
    snapshot = root/"snapshots"/CANDIDATE
    skill = root/"skill/v1/mobile-use/SKILL.md"
    args.output.mkdir(parents=True,exist_ok=True)
    plan_file = args.output/"plan.json"
    plan = dict(queue=order(),guidance=Guidance.read(snapshot).digest,
                skill_sha256=hashlib.sha256(skill.read_bytes()).hexdigest(),models=paired.MODELS,
                manifest=hashlib.sha256(tasks.DEFAULT_MANIFEST_PATH.read_bytes()).hexdigest())
    if plan_file.exists() and json.loads(plan_file.read_bytes()) != json.loads(json.dumps(plan)):
        raise ValueError("Changed live plan")
    paired.write_json(plan_file, plan)
    for model,tid,arms in order():
        for arm in arms:
            path = paired.trial_path(args.output,model,tid,arm)
            history = json.loads(path.read_bytes()) if path.exists() else []
            if history and history[-1]["state"]=="scored":
                continue
            adb = preflight(args.device)
            control = MobileUseControlClient()
            asyncio.run(control.preflight_virtual_mode())
            spec = build_task_specs()[tid]
            asyncio.run(tasks.reset_sample_environment(spec, adb, control))
            try:
                result = run_one(model,tid,arm,snapshot,skill)
            finally:
                asyncio.run(tasks.teardown_sample_environment(spec, adb, control))
            status = asyncio.run(control.status())
            result["released"] = status.can_start is True and status.session_mode == "virtual"
            history.append(dict(model=model,case=tid,arm=arm,**result))
            paired.write_json(path,history)
            print(model,tid,arm,result["state"],result.get("passed",result.get("cause")),result["calls"],
                  result["released"],flush=True)
            if result["state"]=="infra" or not result["released"]:
                raise SystemExit(1)


if __name__=="__main__":
    try:
        main()
    except Exception as error:
        raise SystemExit(type(error).__name__) from None
