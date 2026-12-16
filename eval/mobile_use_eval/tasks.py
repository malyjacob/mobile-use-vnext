"""Inspect AI task, solver, scorer, and lifecycle hooks for mobile-use-vnext E2E benchmark."""

from __future__ import annotations

from dataclasses import replace
from datetime import date
import json
from pathlib import Path
import re
from typing import Any

from inspect_ai import Task, task
from inspect_ai.agent import react
from inspect_ai.dataset import Sample
from inspect_ai.hooks import Hooks, SampleEnd, SampleStart, TaskEnd, TaskStart, hooks
from inspect_ai.scorer import CORRECT, INCORRECT, Score, Scorer, Target, accuracy, scorer
from inspect_ai.solver import Generate, Solver, TaskState, solver, system_message
from inspect_ai.util import message_limit, working_limit

from mobile_use_eval.adb import (
    KIWIX_PACKAGE,
    MARKOR_PACKAGE,
    TASKS_PACKAGE,
    AdbClient,
    SetupError,
)
from mobile_use_eval.fixtures import (
    ALL_TASK_IDS,
    DynamicDates,
    TaskSpec,
    build_task_specs,
    compute_dynamic_dates,
)
from mobile_use_eval.mcp_client import (
    DEFAULT_HEALTH_URL,
    DEFAULT_MCP_URL,
    DEFAULT_TOKEN_FILE,
    McpSetupError,
    MobileUseControlClient,
    check_health,
    create_inspect_mcp_server,
    fetch_server_instructions,
    resolve_mcp_token,
)
from mobile_use_eval.oracles import (
    evaluate_live_task_oracle,
    extract_trajectory_metrics,
    import_ics_virtual_session,
)
from mobile_use_eval.guidance import Guidance, coerce_bool, live_overlay

BENCHMARK_SUITE_ID = "mobile-use-e2e"
REPO_ROOT = Path(__file__).resolve().parents[2]
DEFAULT_MANIFEST_PATH = REPO_ROOT / "eval" / "apps-manifest.json"
DEFAULT_SKILL_PATH = REPO_ROOT / "skills" / "mobile-use" / "SKILL.md"

BASE_SYSTEM_PROMPT = (
    "You are an Android automation agent operating strictly inside an isolated virtual display "
    "(mode=virtual) via the mobile-use-vnext MCP tools.\n"
    "Rules:\n"
    "1. Call start({}) to open a virtual session, use app(find)/app(open) to launch target apps, "
    "and use act / wait_for / inspect / snap / watch to complete the task.\n"
    "2. Never use shell to read, write, delete, or modify target app files, media, or databases "
    "to bypass the app UI, and never use shell for am start, monkey, pm list, or input.\n"
    "3. Omit all unused optional JSON fields; never send explicit null.\n"
    "4. When finished, follow any required output format precisely and call end(reference) to "
    "cleanly close the virtual display session."
)


class _RunContext:
    """In-memory per-eval runtime state (never serialized to logs or metadata)."""

    def __init__(
        self,
        *,
        mcp_url: str,
        health_url: str,
        token_file: Path,
        result_mode: str,
        device: str | None,
        with_instructions: bool,
        with_skill: bool,
        manifest_path: Path,
        specs: dict[str, TaskSpec],
        dates: DynamicDates,
        tz_offset_seconds: int = 8 * 3600,
        token: str = "",
        server_instructions: str = "",
        adb: AdbClient | None = None,
        control_client: MobileUseControlClient | None = None,
        health_info: dict[str, Any] | None = None,
    ) -> None:
        self.mcp_url = mcp_url
        self.health_url = health_url
        self.token_file = token_file
        self.result_mode = result_mode
        self.device = device
        self.with_instructions = with_instructions
        self.with_skill = with_skill
        self.manifest_path = manifest_path
        self.specs = specs
        self.dates = dates
        self.tz_offset_seconds = tz_offset_seconds
        self.token = token
        self.server_instructions = server_instructions
        self.adb = adb
        self.control_client = control_client
        self.health_info: dict[str, Any] = {} if health_info is None else health_info


_ACTIVE_RUNS: dict[str, _RunContext] = {}
_RUN_ERRORS: dict[str, str] = {}
_SAMPLE_ERRORS: dict[tuple[str, str], str] = {}


def validate_max_samples(max_samples: int | None) -> int:
    """Enforce strict single-device serial execution (max_samples must equal 1)."""
    if max_samples != 1:
        raise McpSetupError(
            f"mobile_use_e2e requires max_samples=1 for single-device serial execution "
            f"(got {max_samples!r})"
        )
    return 1


def parse_task_ids(task_ids: str | list[str] | tuple[str, ...] | None) -> list[str]:
    """Parse and validate comma-separated or sequence task_ids filter."""
    if task_ids is None or task_ids == "":
        return list(ALL_TASK_IDS)
    if isinstance(task_ids, str):
        items = [part.strip().upper() for part in task_ids.split(",") if part.strip()]
    else:
        items = [str(part).strip().upper() for part in task_ids if str(part).strip()]
    if not items:
        return list(ALL_TASK_IDS)
    unknown = [item for item in items if item not in ALL_TASK_IDS]
    if unknown:
        raise ValueError(f"Unknown task_ids: {unknown}; valid={list(ALL_TASK_IDS)}")
    return items


def _parse_tz_offset_seconds(offset_str: str) -> int:
    match = re.match(r"^([+-])(\d{2}):?(\d{2})$", offset_str.strip())
    if not match:
        return 8 * 3600
    sign = 1 if match.group(1) == "+" else -1
    hours = int(match.group(2))
    minutes = int(match.group(3))
    return sign * (hours * 3600 + minutes * 60)


def verify_device_manifest_and_guards(
    adb: AdbClient,
    manifest_path: Path,
    selected_task_ids: list[str],
) -> None:
    """Verify 5 pinned apps, privacy/permission guards, on-device assets, and companion probe."""
    if not manifest_path.is_file():
        raise SetupError(f"Manifest not found: {manifest_path}")
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))

    for app in manifest.get("apps", []):
        pkg = app["package"]
        info = adb.get_package_info(pkg)
        if not info.installed:
            raise SetupError(f"Required benchmark app not installed: {pkg}")
        if info.version_name != app["version_name"] or info.version_code != int(
            app["version_code"]
        ):
            raise SetupError(
                f"Package version mismatch for {pkg}: got {info.version_name} "
                f"({info.version_code}), expected {app['version_name']} ({app['version_code']})"
            )
        if pkg == "org.fossify.calendar":
            adb.check_calendar_isolated(pkg)
        if pkg == MARKOR_PACKAGE:
            appops = adb.get_appops(pkg, "MANAGE_EXTERNAL_STORAGE")
            if not re.search(r":\s*allow\b", appops):
                raise SetupError(
                    f"{pkg} MANAGE_EXTERNAL_STORAGE is not allowed: {appops!r}"
                )

    companion = manifest.get("companion", {})
    probe_pkg = companion.get("package")
    if probe_pkg:
        probe_info = adb.get_package_info(probe_pkg)
        if not probe_info.installed:
            raise SetupError(f"Companion app not installed: {probe_pkg}")
        for perm in companion.get("required_permissions", []):
            if not probe_info.runtime_permissions.get(perm, False):
                raise SetupError(
                    f"Companion {probe_pkg} missing required permission: {perm}"
                )

    for asset in manifest.get("assets", []):
        remote_path = asset["device_path"]
        out = adb.shell("sha256sum", remote_path)
        match = re.match(r"^([0-9a-fA-F]{64})\s+", out.strip())
        if not match:
            raise SetupError(f"Missing or unreadable device asset {remote_path}: {out.strip()}")
        if not asset.get("generated"):
            expected_sha = str(asset["sha256"]).lower()
            if match.group(1).lower() != expected_sha:
                raise SetupError(
                    f"Asset SHA-256 mismatch at {remote_path}: "
                    f"got {match.group(1).lower()}, expected {expected_sha}"
                )


async def warm_tasks_app_virtual(
    client: MobileUseControlClient,
) -> None:
    """Launch org.tasks once in a controlled virtual session so Android exits stopped=true."""
    started = await client.start()
    if started.is_error or started.session_mode != "virtual" or not started.obs_id:
        ref = started.session_origin or started.op_id
        if ref:
            try:
                await client.end(ref)
            except Exception:
                pass
        raise SetupError(
            f"Virtual warm-up for {TASKS_PACKAGE} failed: "
            f"mode={started.session_mode}, err={started.error_code}"
        )
    try:
        opened = await client.app_open(started.obs_id, TASKS_PACKAGE)
        obs_ref = opened.obs_id or started.obs_id
        await client.wait_for(obs_ref, timeout=10, stable=True)
    finally:
        await client.ensure_session_ended(timeout_s=15.0)


async def reset_sample_environment(
    spec: TaskSpec,
    adb: AdbClient,
    client: MobileUseControlClient,
) -> None:
    """Execute per-task deterministic reset and seed injection in SampleStart."""
    await client.wait_for_can_start(timeout_s=15.0)

    if spec.reset_strategy == "clear_dir":
        adb.reset_markor_dir(spec.markor_files)
    elif spec.reset_strategy == "pm_clear_plus_ics":
        adb.reset_calendar_app()
        if spec.ics_content and spec.ics_filename:
            await import_ics_virtual_session(
                client, adb, spec.ics_filename, spec.ics_content
            )
    elif spec.reset_strategy == "pm_clear_plus_bridge":
        adb.reset_tasks_app()
        await warm_tasks_app_virtual(client)
        if spec.tasks_seed and spec.tasks_seed.get("tasks"):
            adb.seed_tasks(spec.tasks_seed)
    elif spec.reset_strategy == "force_stop_only":
        for pkg in spec.target_packages:
            adb.force_stop(pkg)
    elif spec.reset_strategy == "cross_x01":
        adb.force_stop(KIWIX_PACKAGE)
        adb.reset_markor_dir({})
        adb.reset_tasks_app()
        await warm_tasks_app_virtual(client)
    elif spec.reset_strategy == "cross_x02":
        adb.reset_markor_dir(spec.markor_files)
        adb.reset_calendar_app()
    else:
        raise SetupError(f"Unknown reset_strategy: {spec.reset_strategy!r}")


async def teardown_sample_environment(
    spec: TaskSpec,
    adb: AdbClient,
    client: MobileUseControlClient,
) -> None:
    """Ensure virtual session is cleanly ended and target apps are force-stopped."""
    try:
        await client.ensure_session_ended(timeout_s=15.0)
    finally:
        for pkg in spec.target_packages:
            try:
                adb.force_stop(pkg)
            except Exception:
                pass


def _resolve_hook_task_id(data: Any) -> str:
    """Resolve benchmark task_id ('M01', ...) from SampleStart/SampleEnd (sample_id is a UUID)."""
    summary = getattr(data, "summary", None)
    if summary is not None:
        meta = getattr(summary, "metadata", None) or {}
        if meta.get("task_id"):
            return str(meta["task_id"])
        if getattr(summary, "id", None) is not None:
            return str(summary.id)
    sample = getattr(data, "sample", None)
    if sample is not None:
        meta = getattr(sample, "metadata", None) or {}
        if meta.get("task_id"):
            return str(meta["task_id"])
        if getattr(sample, "id", None) is not None:
            return str(sample.id)
    return str(getattr(data, "sample_id", ""))


@hooks("mobile_use_bench_hooks", "Lifecycle hooks for mobile-use-vnext E2E benchmark")
class MobileUseBenchHooks(Hooks):
    """Enforce max_samples=1, virtual-mode preflight, per-task reset, and safe teardown."""

    async def on_task_start(self, data: TaskStart) -> None:
        meta = data.spec.metadata or {}
        if meta.get("benchmark_suite") != BENCHMARK_SUITE_ID:
            return

        _RUN_ERRORS.pop(data.eval_id, None)
        try:
            validate_max_samples(data.spec.config.max_samples)

            mcp_url = str(meta.get("mcp_url", DEFAULT_MCP_URL))
            health_url = str(meta.get("health_url", DEFAULT_HEALTH_URL))
            token_file = Path(str(meta.get("token_file", DEFAULT_TOKEN_FILE)))
            result_mode = str(meta.get("result_mode", "text"))
            device = meta.get("device") or None
            with_instructions = bool(meta.get("with_instructions", True))
            with_skill = bool(meta.get("with_skill", True))
            manifest_path = Path(str(meta.get("manifest_path", DEFAULT_MANIFEST_PATH)))
            device_date_str = str(meta.get("device_date") or "")
            selected_ids = list(meta.get("selected_task_ids", ALL_TASK_IDS))

            health_info = check_health(health_url=health_url)
            adb = AdbClient(device=device)
            dev_info = adb.check_device()
            verify_device_manifest_and_guards(adb, manifest_path, selected_ids)

            tz_raw = adb.shell("date", "+%z").strip()
            tz_offset = _parse_tz_offset_seconds(tz_raw)

            effective_date = device_date_str or dev_info.local_date
            dates = compute_dynamic_dates(effective_date)
            specs = build_task_specs(effective_date)

            token = resolve_mcp_token(token_file)
            instructions = ""
            if with_instructions and not meta.get("guidance_sha256"):
                instructions = await fetch_server_instructions(url=mcp_url, token=token)

            control_client = MobileUseControlClient(
                url=mcp_url, token=token, result_mode=result_mode
            )
            await control_client.preflight_virtual_mode()

            _ACTIVE_RUNS[data.eval_id] = _RunContext(
                mcp_url=mcp_url,
                health_url=health_url,
                token_file=token_file,
                result_mode=result_mode,
                device=device,
                with_instructions=with_instructions,
                with_skill=with_skill,
                manifest_path=manifest_path,
                specs=specs,
                dates=dates,
                tz_offset_seconds=tz_offset,
                token=token,
                server_instructions=instructions,
                adb=adb,
                control_client=control_client,
                health_info={
                    "release_version": health_info.get("release_version"),
                    "contract_version": health_info.get("contract_version"),
                    "service_instance_id": health_info.get("service_instance_id"),
                },
            )
        except Exception as exc:
            _RUN_ERRORS[data.eval_id] = str(exc)
            raise

    async def on_sample_start(self, data: SampleStart) -> None:
        if data.eval_id in _RUN_ERRORS:
            return
        ctx = _ACTIVE_RUNS.get(data.eval_id)
        if ctx is None or ctx.adb is None or ctx.control_client is None:
            return
        task_id = _resolve_hook_task_id(data)
        spec = ctx.specs[task_id]
        try:
            await reset_sample_environment(spec, ctx.adb, ctx.control_client)
        except Exception as exc:
            _SAMPLE_ERRORS[(data.eval_id, task_id)] = str(exc)
            raise

    async def on_sample_end(self, data: SampleEnd) -> None:
        task_id = _resolve_hook_task_id(data)
        _SAMPLE_ERRORS.pop((data.eval_id, task_id), None)
        ctx = _ACTIVE_RUNS.get(data.eval_id)
        if ctx is None or ctx.adb is None or ctx.control_client is None:
            return
        spec = ctx.specs.get(task_id)
        if spec is not None:
            await teardown_sample_environment(spec, ctx.adb, ctx.control_client)

    async def on_task_end(self, data: TaskEnd) -> None:
        _ACTIVE_RUNS.pop(data.eval_id, None)
        _RUN_ERRORS.pop(data.eval_id, None)
        for key in [k for k in _SAMPLE_ERRORS if k[0] == data.eval_id]:
            _SAMPLE_ERRORS.pop(key, None)


def build_system_prompt(
    *,
    with_instructions: bool,
    server_instructions: str,
    with_skill: bool,
    skill_path: Path = DEFAULT_SKILL_PATH,
) -> str:
    """Assemble the system prompt with optional ServerInstructions and SKILL.md."""
    parts = [BASE_SYSTEM_PROMPT]
    if with_instructions and server_instructions.strip():
        parts.append("## MCP Server Instructions\n" + server_instructions.strip())
    if with_skill and skill_path.is_file():
        skill_text = skill_path.read_text(encoding="utf-8").strip()
        if skill_text:
            parts.append("## Mobile Use Playbook\n" + skill_text)
    return "\n\n".join(parts)


@solver
def mobile_use_setup_guard() -> Solver:
    """Propagate any hook-level setup/concurrency error into the task run before LLM calls."""

    async def setup(state: TaskState, generate: Generate) -> TaskState:
        if _RUN_ERRORS:
            err_msg = next(iter(_RUN_ERRORS.values()))
            raise McpSetupError(err_msg)
        task_id = str((state.metadata or {}).get("task_id") or state.sample_id)
        for (_, sid), err_msg in _SAMPLE_ERRORS.items():
            if sid == task_id:
                raise McpSetupError(err_msg)
        return state

    return setup


@solver
def mobile_use_solver(
    *,
    mcp_url: str = DEFAULT_MCP_URL,
    token_file: str = str(DEFAULT_TOKEN_FILE),
    result_mode: str = "text",
    with_instructions: bool = True,
    with_skill: bool = True,
    skill_path: str = str(DEFAULT_SKILL_PATH),
    guidance_path: str = "",
    guidance_sha256: str = "",
) -> Solver:
    """Solver driving Inspect AI react() over the mobile-use-vnext MCP server."""

    async def solve(state: TaskState, generate: Generate) -> TaskState:
        meta = state.metadata or {}
        task_id = str(meta.get("task_id") or state.sample_id)
        msg_lim = int(meta.get("message_limit", 40))
        work_lim = int(meta.get("working_limit_s", 180))

        ctx = next(iter(_ACTIVE_RUNS.values()), None)
        token = ctx.token if ctx and ctx.token else resolve_mcp_token(Path(token_file))
        instructions = ctx.server_instructions if ctx else ""
        catalog = Guidance.read(guidance_path) if guidance_path else None
        if catalog is not None:
            if catalog.digest != guidance_sha256:
                raise ValueError("guidance snapshot changed during evaluation")
            if not with_instructions:
                catalog = replace(catalog, instructions="")
            instructions = catalog.instructions

        prompt_text = build_system_prompt(
            with_instructions=with_instructions,
            server_instructions=instructions,
            with_skill=with_skill,
            skill_path=Path(skill_path),
        )
        state = await system_message("{guidance}", guidance=prompt_text)(state, generate)

        connection = dict(
            url=mcp_url,
            token=token,
            result_mode=result_mode,
            timeout=120.0,
            read_timeout=300.0,
        )
        mcp_server = (live_overlay(catalog, **connection) if catalog is not None
                      else create_inspect_mcp_server(**connection))
        agent = react(tools=[mcp_server])
        with message_limit(msg_lim), working_limit(work_lim):
            return await agent(state)

    return solve


@scorer(metrics=[accuracy()])
def mobile_use_scorer() -> Scorer:
    """Deterministic hard Oracle scorer plus whitelisted trajectory metrics."""

    async def score(state: TaskState, target: Target) -> Score:
        meta = state.metadata or {}
        task_id = str(meta.get("task_id") or state.sample_id)
        final_answer = state.output.completion if state.output else ""
        metrics = extract_trajectory_metrics(state.messages)

        base_meta: dict[str, Any] = {
            "task_id": task_id,
            "setup_error": False,
            **metrics.to_whitelisted_dict(),
        }

        if metrics.non_virtual_mode_detected:
            base_meta["setup_error"] = True
            return Score(
                value=INCORRECT,
                answer="",
                explanation=f"setup_error: non-virtual mode observed ({metrics.observed_modes})",
                metadata=base_meta,
            )

        ctx = next(iter(_ACTIVE_RUNS.values()), None)
        if ctx is None or ctx.adb is None or ctx.control_client is None:
            base_meta["setup_error"] = True
            return Score(
                value=INCORRECT,
                answer="",
                explanation="setup_error: missing active benchmark run context",
                metadata=base_meta,
            )

        spec = ctx.specs[task_id]

        # For V02, check status & VLC idle before forcing session teardown if agent skipped end;
        # for all other tasks, safely close any leftover session before Oracle readback.
        if task_id != "V02":
            try:
                await ctx.control_client.ensure_session_ended(timeout_s=15.0)
            except Exception as exc:
                base_meta["setup_error"] = True
                return Score(
                    value=INCORRECT,
                    answer="",
                    explanation=f"setup_error: session cleanup failed ({type(exc).__name__})",
                    metadata=base_meta,
                )

        try:
            outcome = await evaluate_live_task_oracle(
                task_id,
                final_answer=final_answer,
                metrics=metrics,
                dates=ctx.dates,
                spec_hashes=spec.markor_hashes,
                adb=ctx.adb,
                client=ctx.control_client,
                tz_offset_seconds=ctx.tz_offset_seconds,
            )
        except (SetupError, McpSetupError) as exc:
            base_meta["setup_error"] = True
            return Score(
                value=INCORRECT,
                answer="",
                explanation=f"setup_error: {exc}",
                metadata=base_meta,
            )

        base_meta["setup_error"] = outcome.setup_error
        if outcome.details:
            base_meta["oracle_details"] = outcome.details
        return Score(
            value=CORRECT if outcome.passed else INCORRECT,
            answer="",
            explanation=outcome.explanation,
            metadata=base_meta,
        )

    return score


def _resolve_initial_device_date(device: str | None, device_date: str) -> str:
    if device_date.strip():
        return date.fromisoformat(device_date.strip()).isoformat()
    try:
        adb = AdbClient(device=device or None)
        raw = adb.shell("date", "+%F").strip()
        return date.fromisoformat(raw).isoformat()
    except Exception:
        return date.today().isoformat()


@task
def mobile_use_e2e(
    task_ids: str = "",
    with_instructions: bool | str = True,
    with_skill: bool | str = True,
    result_mode: str = "text",
    mcp_url: str = DEFAULT_MCP_URL,
    health_url: str = DEFAULT_HEALTH_URL,
    token_file: str = str(DEFAULT_TOKEN_FILE),
    device: str = "",
    device_date: str = "",
    manifest_path: str = str(DEFAULT_MANIFEST_PATH),
    max_samples: int | None = 1,
    guidance_path: str = "",
) -> Task:
    """Inspect AI E2E benchmark task for mobile-use-vnext in virtual display mode."""
    validate_max_samples(max_samples)
    if result_mode not in ("text", "both"):
        raise ValueError(f"Unsupported result_mode: {result_mode!r}")

    use_instructions = coerce_bool(with_instructions)
    use_skill = coerce_bool(with_skill)
    digest = Guidance.read(guidance_path).digest if guidance_path else ""
    selected_ids = parse_task_ids(task_ids)
    effective_date = _resolve_initial_device_date(device or None, device_date)
    specs = build_task_specs(effective_date)

    samples: list[Sample] = []
    for tid in selected_ids:
        spec = specs[tid]
        samples.append(
            Sample(
                id=tid,
                input=spec.prompt,
                target=f"{tid}_PASS",
                metadata={
                    "task_id": tid,
                    "category": spec.category,
                    "is_cross_app": spec.is_cross_app,
                    "message_limit": spec.message_limit,
                    "working_limit_s": spec.working_limit_s,
                    "target_packages": list(spec.target_packages),
                    "reset_strategy": spec.reset_strategy,
                    "device_date": effective_date,
                    **spec.metadata,
                },
            )
        )

    return Task(
        dataset=samples,
        setup=mobile_use_setup_guard(),
        solver=mobile_use_solver(
            mcp_url=mcp_url,
            token_file=token_file,
            result_mode=result_mode,
            with_instructions=use_instructions,
            with_skill=use_skill,
            guidance_path=guidance_path,
            guidance_sha256=digest,
        ),
        scorer=mobile_use_scorer(),
        max_samples=1,
        message_limit=60,
        working_limit=300,
        metadata={
            "benchmark_suite": BENCHMARK_SUITE_ID,
            "guidance_sha256": digest,
            "mcp_url": mcp_url,
            "health_url": health_url,
            "token_file": token_file,
            "device": device,
            "device_date": effective_date,
            "result_mode": result_mode,
            "with_instructions": use_instructions,
            "with_skill": use_skill,
            "manifest_path": manifest_path,
            "selected_task_ids": selected_ids,
        },
    )
