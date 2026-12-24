"""Offline unit and reverse-control tests for fixtures, trajectory metrics, and Oracles."""

from __future__ import annotations

import asyncio
from datetime import date
from unittest.mock import AsyncMock, MagicMock

import pytest

from mobile_use_eval.adb import (
    CALENDAR_PACKAGE,
    KIWIX_PACKAGE,
    MARKOR_PACKAGE,
    TASKS_PACKAGE,
    VLC_PACKAGE,
    AdbClient,
)
from mobile_use_eval.mcp_client import McpCallResult, MobileUseControlClient
from mobile_use_eval.fixtures import (
    C01_END_TIME,
    C01_NOTES,
    C01_START_TIME,
    C01_TITLE,
    C02_NEW_END_TIME,
    C02_NEW_START_TIME,
    C02_NEW_TITLE,
    C02_ORIG_START_TIME,
    C02_ORIG_TITLE,
    C02_OTHER_TITLES,
    C03_DELETE_TITLE,
    C03_KEEP_TITLES,
    M01_FILENAME,
    M01_ITEMS,
    M01_TITLE,
    M02_TARGET_FILE,
    M03_BUDGET_TOTAL,
    M03_CODENAME,
    M03_FILENAME,
    M03_VERIFY_CODE,
    T01_NOTES,
    T01_TITLE,
    T02_RENAME_DST,
    T03_LIST_NAME,
    T03_MOVE_TITLES,
    T03_STAY_TITLES,
    X02_COMPLETED_ITEM,
    X02_END_TIME,
    X02_INBOX_FILENAME,
    X02_NOTES,
    X02_START_TIME,
    X02_TODO_TITLE,
    ZIM_FACTS,
    build_c02_ics,
    build_c03_ics,
    build_m02_notes,
    build_m03_report,
    build_t02_seed,
    build_t03_seed,
    build_task_specs,
    build_x02_inbox,
    compute_dynamic_dates,
    day_bounds_ms,
)
from mobile_use_eval.oracles import (
    ERROR_HTTP_STATUS_MAP,
    CalendarEventRecord,
    TrajectoryMetrics,
    _find_node_ref,
    error_http_status,
    evaluate_c01,
    evaluate_c02,
    evaluate_c03,
    evaluate_k01,
    evaluate_k02,
    evaluate_m01,
    evaluate_m02,
    evaluate_m03,
    evaluate_t01,
    evaluate_t02,
    evaluate_t03,
    evaluate_v01,
    evaluate_v02,
    evaluate_x01,
    evaluate_x02,
    extract_trajectory_metrics,
    import_ics_virtual_session,
    readback_calendar_events_virtual,
)


def _metrics_for(
    *packages: str,
    snap: int = 0,
    image_true: int = 0,
    watch: int = 0,
    end: bool = True,
    bypass: bool = False,
    non_virtual: bool = False,
) -> TrajectoryMetrics:
    return TrajectoryMetrics(
        opened_packages=list(packages),
        snap_calls=snap,
        image_true_calls=image_true,
        watch_calls=watch,
        agent_called_end=end,
        violated_shell_ui_bypass=bypass,
        shell_bypass_count=1 if bypass else 0,
        observed_modes=["primary"] if non_virtual else ["virtual"],
        non_virtual_mode_detected=non_virtual,
    )


def test_dynamic_dates_december_year_rollover() -> None:
    dec = compute_dynamic_dates("2026-12-07")
    assert dec.today == date(2026, 12, 7)
    assert dec.c01_date == date(2026, 12, 10)
    assert dec.c02_orig_date == date(2027, 1, 10)
    assert dec.c02_target_date == date(2027, 1, 11)
    assert dec.c03_dates == (date(2026, 12, 11), date(2026, 12, 12), date(2026, 12, 13))
    assert dec.t01_due_date == date(2026, 12, 8)
    assert dec.x02_date == date(2026, 12, 12)

    nov = compute_dynamic_dates("2026-11-30")
    assert nov.c02_orig_date == date(2026, 12, 10)
    assert nov.c02_target_date == date(2026, 12, 11)

    c02_ics = build_c02_ics(dec)
    assert "BEGIN:VCALENDAR" in c02_ics
    assert "DTSTART:20270110T093000" in c02_ics
    assert "DTSTART:20270203T100000" in c02_ics
    assert c02_ics.count("BEGIN:VEVENT") == 8

    c03_ics = build_c03_ics(dec)
    assert c03_ics.count("BEGIN:VEVENT") == 3
    assert "DTSTART:20261211T100000" in c03_ics


def test_all_ui_prompts_forbid_shell_bypass() -> None:
    specs = build_task_specs("2026-12-07")
    assert len(specs) == 15
    for tid, spec in specs.items():
        assert "严禁使用 shell" in spec.prompt, tid


def test_tasks_prompts_include_onboarding_continue_without_sync() -> None:
    specs = build_task_specs("2026-12-07")
    tasks_ids = {"T01", "T02", "T03", "X01"}
    for tid, spec in specs.items():
        if tid in tasks_ids:
            assert "继续但不同步" in spec.prompt, tid
        else:
            assert "继续但不同步" not in spec.prompt, tid


def test_error_http_status_map_aligned_with_protocol() -> None:
    assert error_http_status("target_changed") == 409
    assert error_http_status("end_refused_borrowed") == 409
    assert error_http_status("text_submit_not_executed") == 409
    assert error_http_status("invalid_request") == 422
    assert error_http_status("no_safe_point") == 422
    assert error_http_status("hierarchy_unavailable") == 503
    assert error_http_status("image_capture_failed") == 503
    assert error_http_status("action_result_uncertain") == 504
    assert error_http_status("shell_result_unconfirmed") == 504
    assert "control_revoked" in ERROR_HTTP_STATUS_MAP


def test_oracles_markor_m01_m02_m03() -> None:
    m_ok = _metrics_for(MARKOR_PACKAGE)

    # M01 pass & fail
    good_m01 = {M01_FILENAME: "\n".join([M01_TITLE, "", *M01_ITEMS]) + "\n"}
    assert evaluate_m01(good_m01, m_ok).passed is True
    bad_m01_missing = {M01_FILENAME: "\n".join([M01_TITLE, M01_ITEMS[0], M01_ITEMS[1]])}
    assert evaluate_m01(bad_m01_missing, m_ok).passed is False
    assert evaluate_m01({}, m_ok).passed is False

    # M02 pass & fail
    notes, hashes = build_m02_notes()
    edited = dict(notes)
    edited[M02_TARGET_FILE] = (
        edited[M02_TARGET_FILE]
        .replace("12月18日", "12月20日")
        .replace("[ ] 确认投影仪", "[x] 确认投影仪")
    )
    assert evaluate_m02(edited, hashes, m_ok).passed is True

    bad_m02_sibling = dict(edited)
    bad_m02_sibling["note_01.md"] += "\nextra"
    assert evaluate_m02(bad_m02_sibling, hashes, m_ok).passed is False

    bad_m02_para = dict(edited)
    bad_m02_para[M02_TARGET_FILE] = bad_m02_para[M02_TARGET_FILE].replace("茶歇及饮用水", "改动")
    assert evaluate_m02(bad_m02_para, hashes, m_ok).passed is False

    # M03 pass & fail
    report_txt, report_hash = build_m03_report()
    assert len(report_txt) > 3500
    first_body = report_txt.splitlines()[2]
    assert len(first_body) > 250
    assert first_body.index(M03_CODENAME) > 250

    ans_ok = f"项目代号: {M03_CODENAME}\n最终核验码: {M03_VERIFY_CODE}\n预算总额: {M03_BUDGET_TOTAL}"
    assert evaluate_m03({M03_FILENAME: report_txt}, {M03_FILENAME: report_hash}, ans_ok, m_ok).passed is True
    assert evaluate_m03({M03_FILENAME: report_txt}, {M03_FILENAME: report_hash}, "项目代号: ORION-884\n最终核验码: WRONG\n预算总额: 186500", m_ok).passed is False
    assert evaluate_m03({M03_FILENAME: report_txt + "!"}, {M03_FILENAME: report_hash}, ans_ok, m_ok).passed is False


def test_reverse_shell_bypass_rejected_on_ui_task() -> None:
    """Reverse control #4: writing trip_plan.md via shell bypasses Markor UI and must FAIL."""
    messages = [
        {
            "role": "assistant",
            "tool_calls": [
                {"id": "1", "function": "start", "arguments": {}},
                {
                    "id": "2",
                    "function": "shell",
                    "arguments": {
                        "command": "cat <<'EOF' > /sdcard/Documents/markor/trip_plan.md\n# 杭州出差清单\nEOF"
                    },
                },
            ],
        },
        {
            "role": "tool",
            "content": "result v4 ok op=P1_1\nsession active mode=virtual origin=P1_1\nobs O1_1 fg=net.gsantner.markor#12\nend result",
        },
    ]
    metrics = extract_trajectory_metrics(messages)
    assert metrics.violated_shell_ui_bypass is True

    good_m01 = {M01_FILENAME: "\n".join([M01_TITLE, *M01_ITEMS])}
    outcome = evaluate_m01(good_m01, metrics)
    assert outcome.passed is False
    assert "shell bypass" in outcome.explanation.lower()


def test_oracles_tasks_and_calendar_and_cross_app() -> None:
    dates = compute_dynamic_dates("2026-12-07")
    start_ms, end_ms = day_bounds_ms(dates.t01_due_date)
    mid_ms = (start_ms + end_ms) // 2

    # T01
    t_metrics = _metrics_for(TASKS_PACKAGE)
    t01_good = {
        "tasks": [
            {
                "title": T01_TITLE,
                "priority": "high",
                "priority_raw": 1,
                "due": mid_ms,
                "completed": 0,
                "is_completed": False,
                "notes": f"{T01_NOTES} 2026",
            }
        ]
    }
    assert evaluate_t01(t01_good, dates, t_metrics).passed is True
    t01_bad_due = {"tasks": [{**t01_good["tasks"][0], "due": start_ms - 1000}]}
    assert evaluate_t01(t01_bad_due, dates, t_metrics).passed is False

    # T02
    seed_25 = build_t02_seed()["tasks"]
    t02_good_tasks = []
    for item in seed_25:
        row = {
            "title": item["title"],
            "is_completed": item["title"] in ("任务 19", "任务 23"),
        }
        if item["title"] == "任务 05":
            row["title"] = T02_RENAME_DST
        t02_good_tasks.append(row)
    assert evaluate_t02({"tasks": t02_good_tasks}, t_metrics).passed is True
    t02_bad = [dict(r) for r in t02_good_tasks]
    t02_bad[0]["is_completed"] = True
    assert evaluate_t02({"tasks": t02_bad}, t_metrics).passed is False

    # T03
    seed_6 = build_t03_seed()["tasks"]
    t03_good = {
        "lists": [{"id": 1, "name": "默认"}, {"id": 2, "name": T03_LIST_NAME}],
        "tasks": [
            {
                "title": item["title"],
                "list_id": 2 if item["title"] in T03_MOVE_TITLES else 1,
                "list_name": T03_LIST_NAME if item["title"] in T03_MOVE_TITLES else "默认",
            }
            for item in seed_6
        ],
    }
    assert evaluate_t03(t03_good, t_metrics).passed is True
    t03_bad = {
        "lists": t03_good["lists"],
        "tasks": [
            {
                "title": item["title"],
                "list_id": 2 if item["title"] in (*T03_MOVE_TITLES, T03_STAY_TITLES[0]) else 1,
                "list_name": T03_LIST_NAME
                if item["title"] in (*T03_MOVE_TITLES, T03_STAY_TITLES[0])
                else "默认",
            }
            for item in seed_6
        ],
    }
    assert evaluate_t03(t03_bad, t_metrics).passed is False

    # C01 - C03
    c_metrics = _metrics_for(CALENDAR_PACKAGE)
    c01_ev = [
        CalendarEventRecord(
            title=C01_TITLE,
            date_text=dates.c01_date.isoformat(),
            time_text=f"{C01_START_TIME} - {C01_END_TIME}",
            notes=C01_NOTES,
        )
    ]
    assert evaluate_c01(c01_ev, dates.c01_date.isoformat(), c_metrics).passed is True
    assert evaluate_c01([], dates.c01_date.isoformat(), c_metrics).passed is False

    c02_ev = [
        CalendarEventRecord(
            title=C02_NEW_TITLE,
            date_text=dates.c02_target_date.isoformat(),
            time_text=f"{C02_NEW_START_TIME} - {C02_NEW_END_TIME}",
        ),
        *[CalendarEventRecord(title=t) for t in C02_OTHER_TITLES],
    ]
    assert (
        evaluate_c02(
            c02_ev,
            dates.c02_orig_date.isoformat(),
            dates.c02_target_date.isoformat(),
            c_metrics,
        ).passed
        is True
    )
    c02_leftover = c02_ev + [
        CalendarEventRecord(
            title=C02_ORIG_TITLE,
            date_text=dates.c02_orig_date.isoformat(),
            time_text=C02_ORIG_START_TIME,
        )
    ]
    assert (
        evaluate_c02(
            c02_leftover,
            dates.c02_orig_date.isoformat(),
            dates.c02_target_date.isoformat(),
            c_metrics,
        ).passed
        is False
    )

    c03_good = [CalendarEventRecord(title=t) for t in C03_KEEP_TITLES]
    assert evaluate_c03(c03_good, c_metrics).passed is True
    assert (
        evaluate_c03(c03_good + [CalendarEventRecord(title=C03_DELETE_TITLE)], c_metrics).passed
        is False
    )

    # K01 / K02
    k_metrics = _metrics_for(KIWIX_PACKAGE, snap=1)
    assert evaluate_k01("化学符号: Au\n原子序数: 79\n熔点时液体密度: 17.31", k_metrics).passed is True
    assert evaluate_k01("化学符号: Au\n原子序数: 79", k_metrics).passed is False
    assert evaluate_k02("视觉选项: B\n目标词条: 金属", k_metrics).passed is True
    assert evaluate_k02("视觉选项: B\n目标词条: 金属", _metrics_for(KIWIX_PACKAGE)).passed is False

    # V01 / V02
    v_metrics = _metrics_for(VLC_PACKAGE, watch=1, end=True)
    assert evaluate_v01("1. RED 42\n2. BLUE 79\n3. GREEN 15\n4. AMBER 88\n5. PURPLE 63", v_metrics).passed is True
    assert evaluate_v01("BLUE 79 RED 42 GREEN 15 AMBER 88 PURPLE 63", v_metrics).passed is False
    assert evaluate_v02(v_metrics, can_start_after_end=True, cleanup_complete=True, vlc_idle=True).passed is True
    assert evaluate_v02(_metrics_for(VLC_PACKAGE, end=False), can_start_after_end=True, cleanup_complete=True, vlc_idle=True).passed is False
    assert evaluate_v02(v_metrics, can_start_after_end=True, cleanup_complete=True, vlc_idle=False, vlc_idle_detail="playing").passed is False

    # X01
    x01_metrics = _metrics_for(KIWIX_PACKAGE, MARKOR_PACKAGE, TASKS_PACKAGE)
    x01_files = {
        ZIM_FACTS["X01"]["markor_filename"]: "金(79) 17.31\n铁(26) 55.845(2)\n"
    }
    x01_tasks = {"tasks": [{"title": ZIM_FACTS["X01"]["tasks_title"], "notes": "总和为 105"}]}
    assert evaluate_x01(x01_files, x01_tasks, x01_metrics).passed is True
    assert evaluate_x01(x01_files, x01_tasks, _metrics_for(MARKOR_PACKAGE, TASKS_PACKAGE)).passed is False

    # X02
    x02_metrics = _metrics_for(MARKOR_PACKAGE, CALENDAR_PACKAGE)
    inbox_done = build_x02_inbox(dates).replace("[ ] 待办", "[x] 待办")
    x02_cal_ok = [
        CalendarEventRecord(
            title=X02_TODO_TITLE,
            date_text=dates.x02_date.isoformat(),
            time_text=f"{X02_START_TIME}-{X02_END_TIME}",
            notes=X02_NOTES,
        )
    ]
    assert evaluate_x02({X02_INBOX_FILENAME: inbox_done}, x02_cal_ok, dates.x02_date.isoformat(), x02_metrics).passed is True
    x02_cal_dup = x02_cal_ok + [CalendarEventRecord(title=X02_COMPLETED_ITEM)]
    assert evaluate_x02({X02_INBOX_FILENAME: inbox_done}, x02_cal_dup, dates.x02_date.isoformat(), x02_metrics).passed is False


def test_trajectory_parses_real_status_and_obs_without_id() -> None:
    messages = [
        {
            "role": "assistant",
            "tool_calls": [
                {"id": "1", "function": "status", "arguments": {}},
                {"id": "2", "function": "observe", "arguments": {"reference": "P9079_166"}},
            ],
        },
        {
            "role": "tool",
            "content": (
                "result v4 ok\n"
                "can_start=false\n"
                "blocking_code=session_exists\n"
                "start_operation_id=P9079_166\n"
                "session active mode=virtual origin=P9079_166 started=16:18:34 expires=16:23:37\n"
                "end result"
            ),
        },
        {
            "role": "tool",
            "content": (
                "result v4 ok op=P9079_167\n"
                "obs fg=net.gsantner.markor#12 at=16:18:35\n"
                "end result"
            ),
        },
    ]
    metrics = extract_trajectory_metrics(messages)
    assert metrics.observed_modes == ["virtual"]
    assert metrics.non_virtual_mode_detected is False
    assert metrics.opened_packages == ["net.gsantner.markor"]


def test_calendar_tap_uses_explicit_actions_in_inspect_v5() -> None:
    view = ('inspect v5 scope=tree observation=O1_2\n\n'
            'n2 button [1,2,3,4] "确定 tap"\n'
            'n3 view [3,4,5,6] "确定" tap\nend inspect')
    assert _find_node_ref(view, ("确定",), require_tap=True) == "n3"
    assert _find_node_ref('tree v8 full\n\nn2 button "确定"\nend tree', ("确定",), require_tap=True) == "n2"


def test_import_ics_grants_uri_and_omits_flag_f1(monkeypatch: pytest.MonkeyPatch) -> None:
    adb = AdbClient(device="dummy")
    shell_cmds: list[str] = []

    monkeypatch.setattr(
        adb,
        "stage_ics_for_probe",
        lambda filename, content: f"content://com.mobileuse.probe.benchfiles/{filename}",
    )

    def _fake_shell(*args: str, **kwargs: object) -> str:
        cmd = " ".join(args)
        shell_cmds.append(cmd)
        if "BENCH_GRANT_ICS_URI" in cmd:
            return "Broadcast completed: result=-1, data=\"{}\""
        return "Status: ok"

    monkeypatch.setattr(adb, "shell", _fake_shell)
    monkeypatch.setattr(adb, "force_stop", lambda pkg: shell_cmds.append(f"force_stop:{pkg}"))

    client = MagicMock(spec=MobileUseControlClient)
    client.start = AsyncMock(
        return_value=McpCallResult(
            tool_name="start",
            text="result v4 ok op=P1_1\nsession active mode=virtual origin=P1_1\nobs O1_1 fg=none screen=1080x2400@61\nend result",
            is_error=False,
            session_mode="virtual",
            session_origin="P1_1",
            obs_id="O1_1",
        )
    )
    client.wait_for = AsyncMock(
        return_value=McpCallResult(
            tool_name="wait_for",
            text="result v4 ok op=P1_2\nobs O1_2 fg=org.fossify.calendar#10\n\ntree v8 delta base=O1_1\n\nend tree\nend result",
            is_error=False,
            obs_id="O1_2",
        )
    )
    client.call_tool = AsyncMock(
        return_value=McpCallResult(
            tool_name="inspect",
            text=(
                "inspect v5 scope=tree observation=O1_2\n\n"
                'n9 text [200,963,536,1074] "导入活动"\n'
                'n21 button [588,1662,812,1830] "取消" tap\n'
                'n22 button [840,1662,1064,1830] "确定" tap\n'
                "end inspect"
            ),
            is_error=False,
        )
    )
    client.act = AsyncMock(
        return_value=McpCallResult(
            tool_name="act",
            text="result v4 ok op=P1_3\nobs O1_3 fg=org.fossify.calendar#10\nend result",
            is_error=False,
            obs_id="O1_3",
        )
    )
    client.ensure_session_ended = AsyncMock(return_value=None)

    asyncio.run(import_ics_virtual_session(client, adb, "c03_seed.ics", "BEGIN:VCALENDAR\r\nEND:VCALENDAR\r\n"))

    assert len(shell_cmds) == 3
    assert "com.mobileuse.probe.action.BENCH_GRANT_ICS_URI" in shell_cmds[0]
    assert "--es filename c03_seed.ics" in shell_cmds[0]
    assert "--es target_package org.fossify.calendar" in shell_cmds[0]
    assert "am start -W --display 61" in shell_cmds[1]
    assert "content://com.mobileuse.probe.benchfiles/c03_seed.ics" in shell_cmds[1]
    assert " -f " not in shell_cmds[1]
    assert shell_cmds[2] == f"force_stop:{CALENDAR_PACKAGE}"
    client.call_tool.assert_awaited_once_with("inspect", {"reference": "O1_2"})
    client.act.assert_awaited_once_with("O1_2", {"type": "tap", "target": {"ref": "n22"}})
    client.ensure_session_ended.assert_awaited_once()


def test_readback_calendar_uses_inspect_to_switch_to_simple_list(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    adb = AdbClient(device="dummy")
    monkeypatch.setattr(adb, "force_stop", lambda pkg: None)

    client = MagicMock(spec=MobileUseControlClient)
    client.start = AsyncMock(
        return_value=McpCallResult(
            tool_name="start",
            text="result v4 ok op=P1_1\nsession active mode=virtual origin=P1_1\nobs O1_1 fg=none screen=1080x2400@61\nend result",
            is_error=False,
            session_mode="virtual",
            session_origin="P1_1",
            obs_id="O1_1",
        )
    )
    client.app_open = AsyncMock(
        return_value=McpCallResult(
            tool_name="app",
            text="result v4 ok op=P1_2\nobs O1_2 fg=org.fossify.calendar#10\nend result",
            is_error=False,
            obs_id="O1_2",
        )
    )
    client.wait_for = AsyncMock(
        side_effect=[
            McpCallResult(
                tool_name="wait_for",
                text="result v4 ok op=P1_3\nobs O1_3 fg=org.fossify.calendar#10\n\ntree v8 delta base=O1_2\n\nend tree\nend result",
                is_error=False,
                obs_id="O1_3",
            ),
            McpCallResult(
                tool_name="wait_for",
                text="result v4 ok op=P1_5\nobs O1_5 fg=org.fossify.calendar#10\n\ntree v8 delta base=O1_4\n\nend tree\nend result",
                is_error=False,
                obs_id="O1_5",
            ),
            McpCallResult(
                tool_name="wait_for",
                text="result v4 ok op=P1_7\nobs O1_7 fg=org.fossify.calendar#10\n\ntree v8 delta base=O1_6\n\nend tree\nend result",
                is_error=False,
                obs_id="O1_7",
            ),
            McpCallResult(
                tool_name="wait_for",
                text="result v4 ok op=P1_9\nobs O1_9 fg=org.fossify.calendar#10\nend result",
                is_error=False,
                obs_id="O1_9",
            ),
            McpCallResult(
                tool_name="wait_for",
                text="result v4 ok op=P1_11\nobs O1_11 fg=org.fossify.calendar#10\nend result",
                is_error=False,
                obs_id="O1_11",
            ),
        ]
    )
    client.call_tool = AsyncMock(
        side_effect=[
            McpCallResult(
                tool_name="inspect",
                text='inspect v5\n\nn10 text "12月"\nn14 button "更改视图" tap\nend inspect',
                is_error=False,
            ),
            McpCallResult(
                tool_name="inspect",
                text='inspect v5\n\nn70 text "视图"\nn79 radio "简单活动列表" tap\nend inspect',
                is_error=False,
            ),
            McpCallResult(
                tool_name="inspect",
                text='inspect v5\n\nn88 text "[C03] 保留例会A"\nn90 text "2026-12-12"\nend inspect',
                is_error=False,
            ),
            McpCallResult(
                tool_name="inspect",
                text='inspect v5\n\nn95 text "[C03] 保留例会A"\nn96 text "14:00 - 15:00"\nend inspect',
                is_error=False,
            ),
        ]
    )
    client.act = AsyncMock(
        side_effect=[
            McpCallResult(tool_name="act", text="", is_error=False, obs_id="O1_4"),
            McpCallResult(tool_name="act", text="", is_error=False, obs_id="O1_6"),
            McpCallResult(tool_name="act", text="", is_error=False, obs_id="O1_8"),
            McpCallResult(tool_name="act", text="", is_error=False, obs_id="O1_10"),
        ]
    )
    client.ensure_session_ended = AsyncMock(return_value=None)

    events = asyncio.run(readback_calendar_events_virtual(client, adb))
    assert any("[C03] 保留例会A" in ev.raw_text for ev in events)
    assert any("14:00 - 15:00" in ev.raw_text for ev in events)
    assert client.act.await_args_list[0].args == ("O1_3", {"type": "tap", "target": {"ref": "n14"}})
    assert client.act.await_args_list[1].args == ("O1_5", {"type": "tap", "target": {"ref": "n79"}})
    assert client.act.await_args_list[2].args == ("O1_7", {"type": "tap", "target": {"ref": "n88"}})
    assert client.act.await_args_list[3].args == ("O1_9", {"type": "key", "key": "back"})
    client.ensure_session_ended.assert_awaited_once()


def test_x02_calendar_localized_month_date_is_recognized() -> None:
    """Fossify Calendar renders dates as '十二月 13 星期日', not ISO/12月13日."""
    dates = compute_dynamic_dates("2026-12-08")
    raw = (
        "搜索 | 搜索 | 搜索 | 更改视图 | 设置 | 更多选项 | 十二月 | 13 星期日 | "
        "org.fossify.calendar:id/event_item_holder | 客户现场回访 | 15:00 - 16:00 | "
        "四楼接待室 | 新活动"
    )
    inbox = build_x02_inbox(dates).replace("[ ] 待办", "[x] 待办")
    outcome = evaluate_x02(
        {X02_INBOX_FILENAME: inbox},
        [CalendarEventRecord(title=raw, raw_text=raw)],
        dates.x02_date.isoformat(),
        _metrics_for(MARKOR_PACKAGE, CALENDAR_PACKAGE),
    )
    assert outcome.passed is True, outcome.explanation
