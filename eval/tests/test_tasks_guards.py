"""Offline unit and reverse-control tests for task guards, prompts, resets, and teardowns."""

from __future__ import annotations

import asyncio
from pathlib import Path
from unittest.mock import AsyncMock, MagicMock

from inspect_ai import eval as inspect_eval
import pytest

from mobile_use_eval.adb import (
    KIWIX_PACKAGE,
    MARKOR_PACKAGE,
    VLC_PACKAGE,
    AdbClient,
    SetupError,
)
from mobile_use_eval.fixtures import build_task_specs
from mobile_use_eval.mcp_client import McpCallResult, McpSetupError, MobileUseControlClient
from mobile_use_eval.tasks import (
    build_system_prompt,
    mobile_use_e2e,
    parse_task_ids,
    reset_sample_environment,
    teardown_sample_environment,
    validate_max_samples,
)


def test_reverse_max_samples_not_one_rejected(tmp_path: Path) -> None:
    """Reverse control #3: max_samples=None or >1 must be rejected explicitly."""
    with pytest.raises(McpSetupError, match="max_samples=1"):
        validate_max_samples(None)
    with pytest.raises(McpSetupError, match="max_samples=1"):
        validate_max_samples(2)

    with pytest.raises(McpSetupError, match="max_samples=1"):
        mobile_use_e2e(task_ids="M01", device_date="2026-12-07", max_samples=None)
    with pytest.raises(McpSetupError, match="max_samples=1"):
        mobile_use_e2e(task_ids="M01", device_date="2026-12-07", max_samples=2)

    # Also verify inspect_ai.eval(..., max_samples=2) is rejected in on_task_start
    task_obj = mobile_use_e2e(task_ids="M01", device_date="2026-12-07", max_samples=1)
    log = inspect_eval(
        task_obj,
        model="mockllm/model",
        max_samples=2,
        log_dir=str(tmp_path / "logs"),
        display="none",
    )[0]
    assert log.status == "error"
    assert log.error is not None
    assert "max_samples=1" in log.error.message


def test_task_filtering_and_limits() -> None:
    assert len(parse_task_ids("")) == 15
    assert parse_task_ids("m01, x01") == ["M01", "X01"]
    with pytest.raises(ValueError, match="Unknown task_ids"):
        parse_task_ids("M01,Z99")

    t = mobile_use_e2e(task_ids="M01,X01", device_date="2026-12-07")
    by_id = {s.id: s for s in t.dataset}
    assert by_id["M01"].metadata["message_limit"] == 40
    assert by_id["M01"].metadata["working_limit_s"] == 180
    assert by_id["X01"].metadata["message_limit"] == 60
    assert by_id["X01"].metadata["working_limit_s"] == 300


def test_system_prompt_ab_toggles(tmp_path: Path) -> None:
    skill_file = tmp_path / "SKILL.md"
    skill_file.write_text("# Fake Skill\nUse playbooks.", encoding="utf-8")

    p_both = build_system_prompt(
        with_instructions=True,
        server_instructions="Server guide text",
        with_skill=True,
        skill_path=skill_file,
    )
    assert "Server guide text" in p_both
    assert "Use playbooks." in p_both

    p_neither = build_system_prompt(
        with_instructions=False,
        server_instructions="Server guide text",
        with_skill=False,
        skill_path=skill_file,
    )
    assert "Server guide text" not in p_neither
    assert "Use playbooks." not in p_neither


def test_reset_never_pm_clears_kiwix_vlc_markor(monkeypatch: pytest.MonkeyPatch) -> None:
    specs = build_task_specs("2026-12-07")
    adb = AdbClient(device="dummy")
    pm_cleared: list[str] = []
    force_stopped: list[str] = []
    markor_resets: list[dict[str, str]] = []

    monkeypatch.setattr(adb, "pm_clear", lambda pkg: pm_cleared.append(pkg))
    monkeypatch.setattr(adb, "force_stop", lambda pkg: force_stopped.append(pkg))
    monkeypatch.setattr(
        adb, "reset_markor_dir", lambda files=None: markor_resets.append(dict(files or {}))
    )

    client = MagicMock(spec=MobileUseControlClient)
    client.wait_for_can_start = AsyncMock(
        return_value=McpCallResult(tool_name="status", text="can_start=true", is_error=False, can_start=True)
    )

    asyncio.run(reset_sample_environment(specs["M02"], adb, client))
    asyncio.run(reset_sample_environment(specs["K01"], adb, client))
    asyncio.run(reset_sample_environment(specs["V01"], adb, client))

    assert MARKOR_PACKAGE not in pm_cleared
    assert KIWIX_PACKAGE not in pm_cleared
    assert VLC_PACKAGE not in pm_cleared
    assert KIWIX_PACKAGE in force_stopped
    assert VLC_PACKAGE in force_stopped
    assert len(markor_resets) == 1
    assert len(markor_resets[0]) == 15


def test_teardown_ends_session_and_force_stops(monkeypatch: pytest.MonkeyPatch) -> None:
    specs = build_task_specs("2026-12-07")
    adb = AdbClient(device="dummy")
    force_stopped: list[str] = []
    monkeypatch.setattr(adb, "force_stop", lambda pkg: force_stopped.append(pkg))

    client = MagicMock(spec=MobileUseControlClient)
    client.ensure_session_ended = AsyncMock(return_value=None)

    asyncio.run(teardown_sample_environment(specs["X01"], adb, client))
    client.ensure_session_ended.assert_awaited_once()
    assert set(force_stopped) == {KIWIX_PACKAGE, MARKOR_PACKAGE, "org.tasks"}


def test_reset_tasks_warms_virtual_before_seed(monkeypatch: pytest.MonkeyPatch) -> None:
    specs = build_task_specs("2026-12-07")
    adb = AdbClient(device="dummy")
    events: list[str] = []

    monkeypatch.setattr(adb, "reset_tasks_app", lambda: events.append("reset_tasks_app"))
    monkeypatch.setattr(adb, "seed_tasks", lambda payload: events.append(f"seed:{len(payload['tasks'])}") or {"ok": True})

    client = MagicMock(spec=MobileUseControlClient)
    client.wait_for_can_start = AsyncMock(
        return_value=McpCallResult(tool_name="status", text="can_start=true", is_error=False, can_start=True)
    )
    client.start = AsyncMock(
        side_effect=lambda: (events.append("start"), McpCallResult(tool_name="start", text="", is_error=False, session_mode="virtual", obs_id="O1_1", session_origin="P1_1"))[1]
    )
    client.app_open = AsyncMock(
        side_effect=lambda ref, pkg: (events.append(f"app_open:{pkg}"), McpCallResult(tool_name="app", text="", is_error=False, obs_id="O1_2"))[1]
    )
    client.wait_for = AsyncMock(
        return_value=McpCallResult(tool_name="wait_for", text="", is_error=False, obs_id="O1_3")
    )
    client.ensure_session_ended = AsyncMock(
        side_effect=lambda timeout_s=15.0: events.append("ensure_session_ended")
    )

    asyncio.run(reset_sample_environment(specs["T02"], adb, client))
    assert events == [
        "reset_tasks_app",
        "start",
        "app_open:org.tasks",
        "ensure_session_ended",
        "seed:25",
    ]


def test_tasks_py_loads_via_inspect_file_loader() -> None:
    """Inspect AI CLI loads tasks.py by file path outside package context (Python 3.13)."""
    from pathlib import Path
    from inspect_ai._eval.loader import load_tasks

    tasks_file = Path(__file__).resolve().parents[1] / "mobile_use_eval" / "tasks.py"
    loaded = load_tasks([str(tasks_file)], task_args={"task_ids": "M01"})
    assert len(loaded) == 1
    assert loaded[0].name == "mobile_use_e2e"
    assert [s.id for s in loaded[0].dataset] == ["M01"]


def test_resolve_hook_task_id_prefers_summary_and_sample_id_over_uuid() -> None:
    """SampleStart/SampleEnd carry a UUID in sample_id; task_id lives on summary/sample."""
    from types import SimpleNamespace
    from mobile_use_eval.tasks import _resolve_hook_task_id

    start_evt = SimpleNamespace(
        sample_id="69xvSm3aFxrGBw5VSmPjEb",
        summary=SimpleNamespace(id="M01", metadata={"task_id": "M01"}),
    )
    end_evt = SimpleNamespace(
        sample_id="69xvSm3aFxrGBw5VSmPjEb",
        sample=SimpleNamespace(id="T01", metadata={"task_id": "T01"}),
    )
    fallback_evt = SimpleNamespace(sample_id="V01")

    assert _resolve_hook_task_id(start_evt) == "M01"
    assert _resolve_hook_task_id(end_evt) == "T01"
    assert _resolve_hook_task_id(fallback_evt) == "V01"
