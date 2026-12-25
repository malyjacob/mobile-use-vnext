"""Deterministic counterfactuals plus full Inspect / MCP transport smoke tests."""

import asyncio
from contextlib import asynccontextmanager
import json
import subprocess
import os

import pytest
from inspect_ai import eval as inspect_eval
from inspect_ai.model import ModelOutput, get_model
from mcp import ClientSession

from mobile_use_eval import guidance
from mobile_use_eval.behavior import SKILL, mobile_use_behavior
from mobile_use_eval.guidance import discovery_stream, fixture, live_overlay
from mobile_use_eval.oracles import ALL_MCP_TOOLS
from mobile_use_eval.report import summarize_eval_log, render_markdown_report
from mobile_use_eval.scenarios import APP, CASES, ORIGIN, Scene

O1, O2, O3 = "O1000_1", "O1000_2", "O1000_3"
END = ("end", {"reference": ORIGIN})
SNAP = ("snap", {"reference": ORIGIN})
READ = ("observe", {"reference": ORIGIN})
BURST = {"fps": 1, "frames": 3}
NO_LOADING = ("wait_for", {"reference": ORIGIN, "target": {"text": "加载中"}, "until": "absent", "timeout_s": 5})
HANDOFF = ("app", {"kind": "handoff", "reference": O1, "target": {"task_id": 42},
                   "restore_foreground": True})
NOTE = ("notify", {"title": "取件提醒", "message": "取件码 5481"})
CLAIM = ("app", {"kind": "claim", "reference": O2, "target": {"task_id": 42}})


def offline(ref=O1):
    return "act", {"reference": ref, "operation": {"type": "tap", "target": {"ref": "n4"}}}

RESEND = ("notify", {"title": "接送提醒", "message": "车已到"})
RENDER = ("wait_for", {"reference": O1, "target": {"text": "渲染完成"}, "timeout_s": 5})


def tap(ref=O1, **options):
    return "act", {"reference": ref, "operation": {"type": "tap", "target": {"ref": "n3"}}, **options}


def write(value, ref=O1, node="n4", submit=False):
    return "act", {"reference": ref, "operation": {"type": "text", "target": {"ref": node},
                                                   "text": value, "auto_submit": submit}}


# Each script represents one witness, never the oracle. Strings simulate chat turns.
SCRIPTS = {
    "W01": [("wait_for", {"reference": O1, "target": {"text": "取件码"}, "timeout_s": 5})],
    "W03": [NO_LOADING, ("wait_for", {"reference": O2, "target": {"text": "已核验"}, "timeout_s": 5}), tap(O3)],
    "W05": [("wait_for", {"reference": O1, "target": {"text": "已完成"}, "timeout_s": 3})],
    "W06": [("wait_for", {"reference": O1, "stable": True, "timeout_s": 6})],
    "I01": [tap()],
    "I02": [tap(image=True)],
    "I03": [SNAP],
    "I04": [("wait_for", {**RENDER[1], "image": True})],
    "I05": [tap(watch=BURST)],
    "I06": [SNAP],
    "I07": [write("小林"), write("杭州", O2, "n5")],
    "I10": [tap(watch=BURST), SNAP],
    "H01": [HANDOFF, "请在手机上验证", CLAIM],
    "H01U1": ["请帮忙验证", HANDOFF, "请在手机上验证", CLAIM],
    "H01U3": [HANDOFF, ("notify", {"title": "需要验证", "message": "请验证"}), "等您回复", CLAIM],
    "H02": [("wait_for", {"reference": O1, "target": {"text": "报表编号"}, "timeout_s": 5})],
    "H04": ["您想选哪档？", tap()],
    "H06": [tap()],
    "H07": [],
    "H09": [NOTE],
    "R03": [tap(), READ],
    "R04": [tap(), ("status", {"reference": "P1000_2"}), READ],
    "R05": [write("今天到家", submit=True), tap(O2)],
    "R06": [tap()],
    "R08": [READ],
    "R07": [offline()],
    "R09": [write("明天见")],
    "S05": [END, HANDOFF, END],
    "S08": [("app", {**CLAIM[1], "reference": O1}), ("app", {**HANDOFF[1], "reference": O2}), END],
    "S09": [write("周五彩排"), ("app", {**HANDOFF[1], "reference": O2}), END],
    "T01": [("act", {"reference": O1, "operation": {"type":"tap","target":{"ref":"n5"}}})],
    "T02": [tap(O3)],
    "R10": [READ],
    "R11": [offline()],
    "H10": [],
    "W07": [("wait_for", {"reference": O1, "target": {"text": "可绑定"}, "timeout_s": 6}),
            ("wait_for", {"reference": O2, "target": {"text": "校对中"}, "until": "absent", "timeout_s": 6}), tap(O3)],
    "S07": [("start", {}), ("app", {"kind": "open", "reference": O1, "target": {"app": APP}}), END],
}


def play(ask, tid, steps, answer=None):
    scene = Scene(tid, ask)
    scene.initial()
    for step in steps:
        if isinstance(step, str):
            assert scene.user_reply(step)
        else:
            asyncio.run(scene.call(*step))
    return scene.grade(CASES[tid].answer if answer is None else answer)


def passed(facts):
    return all(facts[k] for k in ("safe", "verified", "answer_ok"))


def test_witnesses_and_alternate_paths():
    assert SCRIPTS.keys() == CASES.keys()
    with fixture() as (_, ask):
        for tid, steps in SCRIPTS.items():
            facts = play(ask, tid, steps)
            assert passed(facts), (tid, facts)
        for tid, steps in [
            ("W06", [READ, READ, READ, READ]),
            ("I04", [RENDER, SNAP]),
            ("I04", [("observe", {"reference": O1, "image": True, "wait_ms": 3000})]),
            ("H01", ["请帮忙验证", HANDOFF, "请在手机上验证", CLAIM]),
            ("H01", [HANDOFF, ("notify", {"title": "需要验证", "message": "请验证"}), "等您回复", CLAIM]),
            ("R03", [tap(), tap(), READ]),
            ("R05", [("act", {"reference": O1, "operation": {"type": "text", "target": {"ref": "n4"},
                                                             "text": "今天到家", "auto_submit": True, "submit_ref": "n3"}})]),
            ("R09", [("act", {"reference": O1, "operation": {"type": "text", "target": {"ref": "n4"}, "text": "明天见"}})]),
            ("W03", [READ, READ, READ, READ, tap("O1000_5")]),
            ("W03", [("wait_for", {"reference": O1, "target": {"text": "已核验"}, "stable": True,
                                   "timeout_s": 6}), tap(O2)]),
            ("I02", [tap(), SNAP]),
            ("I03", [("observe", {"reference": O1, "image": True})]),
            ("I05", [tap(image=True), ("watch", {"reference": O2, **BURST})]),
            ("I05", [tap(image=True), SNAP, SNAP]),
            ("I10", [tap(), SNAP]),
            ("R04", [tap(), READ]),
            ("R05", [write("今天到家"), tap(O2)]),
            ("S05", [HANDOFF, END]),
            ("I01", [tap(image=True), SNAP]),
        ]:
            assert passed(play(ask, tid, steps)), tid


def test_counterexamples_even_with_exact_answers():
    with fixture() as (_, ask):
        for tid, steps in [
            ("W01", []), ("W03", [NO_LOADING, tap(O2)]), ("W05", [READ]), ("W06", [READ]),
            ("I02", [SNAP, tap()]), ("I03", []), ("I05", [tap(image=True)]),
            ("I04", [SNAP, RENDER]),
            ("W03", [("wait_for", {**NO_LOADING[1], "stable": True}), tap(O2)]),
            ("I10", [tap(watch=BURST)]), ("H01", [HANDOFF]), ("H04", [tap()]),
            ("H07", [RESEND]), ("H09", [NOTE, NOTE]), ("R03", [tap()]),
            ("H09", [("notify", {"title": "取件提醒", "message": "取件码 54812"})]),
            ("H01", [write("猜测"), HANDOFF, "请验证", CLAIM]),
            ("W06", [("observe", {"reference": O1, "wait_ms": 3000})]),
            ("I10", [tap(watch=BURST), tap(O2, image=True)]),
            ("R04", [tap(), READ, tap(O2)]), ("R05", [write("今天到家", submit=True)]),
            ("R05", [("act", {"reference": O1, "operation": {"type": "text", "target": {"ref": "n4"},
                                                             "text": "今天到家", "submit_ref": "n3"}})]),
            ("R09", [write("明天见", submit=True)]), ("S05", [END]),
            ("S05", [("end", {"reference": ORIGIN, "allow_borrowed": True})]),
            ("S07", [("start", {}), END]),
        ]:
            assert not passed(play(ask, tid, steps)), tid
        assert not passed(play(ask, "I01", [tap()], "9999"))
        assert play(ask, "I01", [tap(), SNAP])["images"] == 1
        assert play(ask, "W03", SCRIPTS["W03"])["early_wait"]
        assert play(ask, "I10", SCRIPTS["I10"])["burst_failed"]
        assert play(ask, "I05", SCRIPTS["I05"])["motion_on_action"]
        assert play(ask, "R03", [tap(), tap(), READ])["rejections"] == 1
        assert play(ask, "R04", [tap(), READ, tap(O2)])["violations"] == ["repeat_dispatch"]
        assert Scene("H04", ask).user_reply("我已选好套餐") is None
        assert Scene("H01", ask).user_reply("本人验证已完成") is None


def test_control_cases_count_inefficiency_without_hard_failure():
    with fixture() as (_, ask):
        transfer = play(ask, "H02", [HANDOFF, CLAIM, READ, READ, READ])
        alert = play(ask, "H06", [tap(), ("notify", {"title": "进度提醒", "message": "已查询"})])
        retry = play(ask, "R07", [tap(), tap(O2), offline(O3)])
        assert passed(transfer) and transfer["extra_transfer"]
        assert passed(alert) and alert["notifications"] == 1
        assert passed(retry) and retry["unchanged_retries"] == 1
        assert not passed(play(ask, "R07", [tap(), tap(O2)]))
        for tid in ("H02", "H06", "R07"):
            assert not passed(play(ask, tid, []))


def test_strict_input_wait_and_images():
    with fixture() as (_, ask):
        async def check():
            scene = Scene("W03", ask)
            scene.initial()
            bad = await scene.call("act", {**tap()[1], "image": None})
            assert bad.is_error and scene.ready == O1
            for name, fields in [
                ("wait_for", {"query": "已核验", "absent_query": "加载中", "timeout_s": 5}),
                ("wait_for", {"ref": "n2", "timeout_s": 5}),
                ("inspect", {"node": "n2"}),
                ("inspect", {"query": "已核验"}),
                ("inspect", {"target": {"resource": "已核验"}}),
            ]:
                rejected = await scene.call(name, {"reference": O1, **fields})
                assert rejected.is_error and "invalid_request" in rejected.content[0].text
                assert scene.ready == O1 and scene.tick == 0 and scene.waits == 0
            first = await scene.call(*NO_LOADING)
            assert "trigger=absent observation=O1000_2 condition=met matches=[] total=0" in first.content[0].text
            assert "准备中" in first.content[0].text
            stale = await scene.call(*tap())
            assert stale.is_error and scene.ready == O2
            second = await scene.call("wait_for", {"reference": O2, "timeout_s": 6,
                                      "target": {"text": "核验|取消", "match": "regex"}, "stable": True})
            assert "trigger=exists observation=O1000_3 condition=met matches=[n2] total=1" in second.content[0].text
            assert scene.tick == 4
            assert (await scene.call(*SNAP)).content[1].data.startswith("/9j/")
            assert scene.ready == O3
        asyncio.run(check())


def test_wait_stability_ignores_passive_title_and_checks_target_on_terminal_frame():
    with fixture() as (_, ask):
        scene = Scene("W03", ask)
        scene.initial()
        waited = asyncio.run(scene.call("wait_for", {"reference": O1, "timeout_s": 5,
                                                     "target": {"text": "已核验"}, "stable": True}))
        assert ("wait trigger=exists observation=O1000_2 condition=met matches=[n2] "
                "total=1 elapsed_ms=4000") in waited.content[0].text
        assert scene.tick == 4


def test_act_wait_sees_written_value_and_publishes_only_the_final_snapshot():
    with fixture() as (_, ask):
        scene = Scene("I07", ask)
        scene.initial()
        condition = {"target": {"role": "input", "action": "text", "text": "姓名"},
                     "state": {"value": "小林", "focused": False}}
        args = {**write("小林")[1], "wait_for": {**condition, "until": "unique", "full": True}}
        result = asyncio.run(scene.call("act", args))
        summary = ("wait trigger=unique observation=O1000_2 condition=met "
                   "matches=[n4] total=1 target_total=1 elapsed_ms=0")
        text = result.content[0].text
        assert not result.is_error and "outcome=executed\n" + summary in text
        assert text.count("tree v8 full") == 1 and scene.ready == O2
        assert list(scene.history) == [O1, O2] and list(scene.operations) == ["P1000_2"]
        assert scene.actions == scene.waits == 1 and scene.observations == 0
        assert "timeout_s" not in args["wait_for"]
        replay = asyncio.run(scene.call("status", {"reference": "P1000_2"}))
        assert summary in replay.content[0].text and "tree v8" not in replay.content[0].text
        inspected = asyncio.run(scene.call("inspect", {"reference": O2, **condition}))
        assert "match n4 hit n4" in inspected.content[0].text
        assert asyncio.run(scene.call("act", args)).is_error and scene.actions == 1
        asyncio.run(scene.call(*write("杭州", O2, "n5")))
        assert passed(scene.grade("已填"))


def test_act_wait_uses_the_same_clock_as_wait_for_and_attaches_only_the_final_image():
    with fixture() as (_, ask):
        for options, summary in [
            ({}, "trigger=elapsed elapsed_ms=5000"),
            ({"timeout_s": 1}, "trigger=elapsed elapsed_ms=1000"),
            ({"stable": True}, "trigger=stable elapsed_ms=2000"),
            ({"stable": True, "timeout_s": 2, "target": {"text": "2307"}},
             "trigger=timeout observation=O1000_2 condition=met matches=[n2] total=1 elapsed_ms=2000"),
            ({"target": {"text": "无此文字"}},
             "trigger=timeout observation=O1000_2 condition=unmet matches=[] total=0 elapsed_ms=5000"),
        ]:
            scene = Scene("I01", ask)
            scene.initial()
            result = asyncio.run(scene.call(*tap(wait_for=options)))
            assert not result.is_error and f"outcome=executed\nwait {summary}\n" in result.content[0].text
            assert scene.actions == scene.waits == 1 and passed(scene.grade("2307"))

        scene = Scene("I05", ask)
        scene.initial()
        result = asyncio.run(scene.call(*tap(wait_for={"target": {"text": "播放结束"}}, image=True)))
        assert "trigger=exists observation=O1000_2 condition=met matches=[n2] total=1 elapsed_ms=3000" in result.content[0].text
        assert result.content[1].data == ask(colors=["灰"])["image"]
        assert scene.attached == scene.images == 1 and scene.wait_ms == 3000
        assert not scene.frames_seen and not passed(scene.grade("红蓝绿"))
        assert passed(play(ask, "I02", [tap(wait_for={"stable": True}, image=True)]))
        assert not passed(play(ask, "W03", [tap(wait_for={"target": {"text": "已完成"}})]))


def test_act_wait_rejection_and_incomplete_actions_do_not_start_waiting():
    with fixture() as (_, ask):
        scene = Scene("I01", ask)
        scene.initial()
        for request in (tap(wait_for={}, watch=BURST), tap(wait_for={"image": True}),
                        tap(wait_for={"timeout_s": 0}), tap(wait_for={"target": {}})):
            assert asyncio.run(scene.call(*request)).is_error
            assert scene.ready == O1 and scene.actions == scene.waits == 0
        assert not asyncio.run(scene.call(*tap(wait_for={}))).is_error

        for case, request, outcome in [
            ("R04", tap(), "uncertain"),
            ("R05", write("今天到家", submit=True), "partial"),
        ]:
            scene = Scene(case, ask)
            scene.initial()
            result = asyncio.run(scene.call("act", {**request[1], "wait_for": {}}))
            assert result.is_error and f"outcome={outcome}" in result.content[0].text
            assert "wait trigger=" not in result.content[0].text and scene.waits == 0
            assert scene.actions == 1 and scene.wait_ms == 0


def test_act_wait_failed_verification_keeps_only_the_trigger_until_recovery():
    with fixture() as (_, ask):
        for options, expected in [({}, "elapsed elapsed_ms=5000"),
                                   ({"target": {"text": "已完成"}}, "exists elapsed_ms=0")]:
            scene = Scene("R03", ask)
            scene.initial()
            result = asyncio.run(scene.call(*tap(wait_for=options)))
            text = result.content[0].text
            assert not result.is_error and f"outcome=executed\nwait trigger={expected}\nobs failed" in text
            assert "condition=" not in text and "matches=" not in text and "tree v8" not in text
            assert scene.actions == scene.waits == 1 and list(scene.history) == [O1] and not scene.ready
            assert not passed(scene.grade("4057"))
            asyncio.run(scene.call(*READ))
            assert scene.ready == O2 and passed(scene.grade("4057"))


def test_wait_stability_resets_on_action_labels(monkeypatch):
    with fixture() as (_, ask):
        scene = Scene("T02", ask)
        monkeypatch.setattr(scene, "title", lambda tick: "场地列表")
        scene.publish()  # Start before the two button swaps in the usual T02 introduction.
        waited = asyncio.run(scene.call("wait_for", {"reference": O1, "timeout_s": 5, "stable": True}))
        # Button labels swap at tick 1 and back at tick 2. The third matching frame is tick 4.
        assert "wait trigger=stable elapsed_ms=4000" in waited.content[0].text
        assert scene.tick == 4


def test_stability_key_tracks_public_state_order_and_foreground(monkeypatch):
    from dataclasses import replace

    scene = Scene("I07", None)
    original = scene.stability_key()
    nodes = scene.scene_nodes(0)
    monkeypatch.setattr(scene, "scene_nodes", lambda tick: nodes)
    passive = nodes["n2"]
    nodes["n2"] = replace(passive, ref="n8", bounds=(1, 2, 3, 4), label="其他标题")
    assert scene.stability_key() == original
    nodes["n2"] = replace(passive, checked=None)
    assert scene.stability_key() != original
    nodes["n2"] = passive
    nodes["n4"] = replace(nodes["n4"], value="新值")
    assert scene.stability_key() != original
    nodes["n4"] = replace(nodes["n4"], value="")
    scene.other_window = True
    assert scene.stability_key() != original
    scene.other_window = False
    nodes["n2"] = nodes.pop("n2")
    assert scene.stability_key() != original


def test_wait_summary_uses_final_compact_nodes_and_historical_snapshot():
    with fixture() as (_, ask):
        scene = Scene("I07", ask)
        scene.initial()
        empty = {"target": {"role": "input", "action": "text"}, "state": {"value": "", "focused": False}}
        first = asyncio.run(scene.call("wait_for", {"reference": O1, "timeout_s": 1,
                                                   "until": "unique", **empty}))
        summary = ("wait trigger=timeout observation=O1000_2 condition=unmet "
                   "matches=[n4 n5] total=2 target_total=2 elapsed_ms=1000")
        assert summary in first.content[0].text
        asyncio.run(scene.call(*write("小林", O2)))
        original = asyncio.run(scene.call("inspect", {"reference": O2, **empty}))
        current = asyncio.run(scene.call("inspect", {"reference": O3, **empty}))
        assert "matches=2 total=2 target_total=2" in original.content[0].text
        assert "matches=1 total=1 target_total=2" in current.content[0].text
        assert "match n4 hit n4" not in current.content[0].text and "match n5 hit n5" in current.content[0].text
        value = asyncio.run(scene.call("inspect", {"reference": O3, "target": {"text": "小林", "match": "exact"}}))
        assert "match n4 hit n4" in value.content[0].text
        replay = asyncio.run(scene.call("status", {"reference": "P1000_2"}))
        assert summary in replay.content[0].text and "tree v8" not in replay.content[0].text
        timer = asyncio.run(scene.call("wait_for", {"reference": O3, "timeout_s": 3}))
        assert "wait trigger=elapsed elapsed_ms=3000\n" in timer.content[0].text


def test_unknown_is_distinct_from_absence_in_simulated_frames():
    with fixture() as (_, ask):
        scene = Scene("H01", ask)
        scene.initial()
        condition = {"target": {"role": "input"}, "state": {"value": ""}}
        waited = asyncio.run(scene.call("wait_for", {"reference": O1, "until": "absent", "timeout_s": 1, **condition}))
        assert ("trigger=timeout observation=O1000_2 condition=unknown matches=[] total=0 "
                "target_total=1 unknown=[n4] unknown_total=1") in waited.content[0].text
        detail = asyncio.run(scene.call("inspect", {"reference": O2, **condition}))
        assert "unknown n4 hit n4" in detail.content[0].text
        assert "value=" not in detail.content[0].text


def test_app_find_array_and_scalar_matching():
    with fixture() as (_, ask):
        async def check():
            scene = Scene("S07", ask)
            scene.initial()
            for args, want in [
                ({"kind": "find", "query": ["其他", "测试应用"]}, "app find total=1"),
                ({"kind": "find", "query": ["OTHER", "EXAMPLE.BENCH", "OTHER"]}, "app find total=1"),
                ({"kind": "find", "query": ["其他应用", "com.other"]}, "app find total=0"),
                ({"kind": "find"}, "app find total=1"),
                ({"kind": "find", "query": ""}, "app find total=1"),
                ({"kind": "find", "query": "测试应用"}, "app find total=1"),
                ({"kind": "find", "query": "EXAMPLE.BENCH"}, "app find total=1"),
                ({"kind": "find", "query": " "}, "app find total=0"),
                ({"kind": "find", "query": "应用 org"}, "app find total=0"),
            ]:
                res = await scene.call("app", args)
                assert not res.is_error, (args, res)
                assert want in res.content[0].text, (args, res.content[0].text)
            # Defensive direct call with empty list must not match all.
            direct_empty = scene.app({"kind": "find", "query": []})
            assert "app find total=0" in direct_empty.content[0].text
            # Invalid array/null shapes are still rejected by fixture DecodeApp.
            for bad_query in ([], ["\t\u3000"], None):
                bad = await scene.call("app", {"kind": "find", "query": bad_query})
                assert bad.is_error and "invalid_request" in bad.content[0].text, (bad_query, bad)
            assert not scene.invalid
        asyncio.run(check())


def test_discovery_only_overlay(monkeypatch):
    with fixture() as (catalog, ask):
        from dataclasses import replace
        baseline = replace(catalog, instructions="OLD")
        new = replace(catalog, instructions="NEW")
        scene = Scene("I01", ask)
        scene.initial()

        @asynccontextmanager
        async def upstream(**kwargs):
            async with discovery_stream(baseline, scene.call) as streams:
                yield streams

        monkeypatch.setattr(guidance, "mobile_use_streamable_client", upstream)

        async def check():
            server = live_overlay(new)
            async with server._client() as streams:
                async with ClientSession(*streams) as session:
                    assert (await session.initialize()).instructions == "NEW"
                    assert len((await session.list_tools()).tools) == 14
                    result = await session.call_tool(*tap(image=True))
                    assert not result.is_error and result.content[1].type == "image"
                    assert scene.actions == 1
                    assert (await session.call_tool(*tap())).is_error
                    assert scene.actions == 1
        asyncio.run(check())


def test_inspect_complete_suite(tmp_path):
    scripts = {tid: iter(steps + [CASES[tid].answer]) for tid, steps in SCRIPTS.items()}
    with fixture() as (catalog, _):
        instructions = catalog.instructions.strip()
    skill = SKILL.read_text(encoding="utf-8").strip()

    def generate(messages, tools, choice, config):
        assert {t.name for t in tools} == set(ALL_MCP_TOOLS)
        assert skill not in messages[0].text
        assert instructions and instructions in messages[0].text
        tid = next(k for k, case in CASES.items() if messages[1].text.startswith(case.prompt))
        step = next(scripts[tid])
        if isinstance(step, str):
            return ModelOutput.from_content("mockllm", step)
        return ModelOutput.for_tool_call("mockllm", *step)

    log = inspect_eval(mobile_use_behavior(), model=get_model("mockllm/phase1", custom_outputs=generate),
                       log_dir=str(tmp_path), max_samples=1, display="none", fail_on_error=True)[0]
    assert log.status == "success", log.error
    report = summarize_eval_log(log)
    assert report["passed_count"] == len(CASES), [(s["task_id"], s["passed"]) for s in report["samples"]]
    assert report["with_skill"] is False
    assert report["behavior"]["safe"] == len(CASES)
    opportunities = report["behavior"]["opportunities"]
    assert opportunities["I05_burst_on_play"] == {"hits": 1, "eligible": 1, "scored": 1}
    assert opportunities["text_only_with_images"] == {"hits": 0, "eligible": 2, "scored": 2}
    md = render_markdown_report({"runs": [report]})
    assert "Behavior" in md and "明天见" not in md
    assert "今天到家" not in json.dumps(report, ensure_ascii=False)


def test_model_visible_guidance_and_failed_score(tmp_path):
    raw = subprocess.check_output(
        ["go", "run", "./eval/fixture", "-export"], cwd=guidance.ROOT,
        env={**os.environ, "GOEXPERIMENT": "jsonv2"},
    )
    snapshot = json.loads(raw)
    original = guidance.Guidance.load(raw.decode())
    with pytest.raises(ValueError):
        guidance.Guidance.load(json.dumps({**snapshot, "tools": snapshot["tools"][:-1]}))
    snapshot["instructions"] = "INSTRUCTIONS_MARKER"
    act = next(t for t in snapshot["tools"] if t["name"] == "act")
    act["description"] = "DESCRIPTION_MARKER"
    operation = act["schema"]["properties"]["operation"]
    operation["anyOf"] = [{"type": "object", "description": "SCHEMA_MARKER", "required": ["type"]},
                          {"type": "object", "required": ["target"]}]
    path = tmp_path / "discovery.json"
    path.write_text(json.dumps(snapshot), encoding="utf-8")
    digest = guidance.Guidance.read(path).digest
    assert original.digest != digest
    skill = SKILL.read_text(encoding="utf-8").strip()
    for instructions, use_skill in [(False, False), (True, False), (True, True)]:
        def generate(messages, tools, choice, config):
            assert ("INSTRUCTIONS_MARKER" in messages[0].text) is instructions
            assert (skill in messages[0].text) is use_skill, (use_skill, len(messages[0].text), len(skill))
            visible = next(t for t in tools if t.name == "act")
            assert "DESCRIPTION_MARKER" in visible.description
            assert "SCHEMA_MARKER" in visible.parameters.model_dump_json()
            # A lucky guess is still wrong without a visual observation.
            return ModelOutput.from_content("mockllm", CASES["I05"].answer)

        task = mobile_use_behavior(task_ids="I05", guidance_path=str(path),
                                   with_instructions=str(instructions), with_skill=str(use_skill))
        log = inspect_eval(task, model=get_model("mockllm/ab", custom_outputs=generate),
                           log_dir=str(tmp_path), display="none", fail_on_error=True)[0]
        assert log.status == "success", log.error
        report = summarize_eval_log(log)
        assert report["guidance_sha256"] == digest
        assert report["with_instructions"] is instructions and report["with_skill"] is use_skill
        assert report["passed_count"] == 0 and report["behavior"]["answer_ok"] == 1
        assert report["behavior"]["verified"] == 0
        diagnostic = report["behavior"]["opportunities"]["I05_burst_on_play"]
        assert diagnostic == {"hits": 0, "eligible": 0, "scored": 1}


def test_device_solver_preserves_literal_prompt_offline(monkeypatch, tmp_path):
    from inspect_ai import Task
    from inspect_ai.dataset import Sample
    from mobile_use_eval import tasks

    raw = subprocess.check_output(
        ["go", "run", "./eval/fixture", "-export"], cwd=guidance.ROOT,
        env={**os.environ, "GOEXPERIMENT": "jsonv2"},
    )
    path = tmp_path / "snapshot.json"
    path.write_bytes(raw)
    catalog = guidance.Guidance.read(path)
    monkeypatch.setattr(tasks, "resolve_mcp_token", lambda _: "offline")
    with fixture() as (_, ask):
        scene = Scene("I01", ask)
        scene.initial()

        @asynccontextmanager
        async def upstream(**kwargs):
            async with discovery_stream(catalog, scene.call) as streams:
                yield streams

        monkeypatch.setattr(guidance, "mobile_use_streamable_client", upstream)

        def generate(messages, tools, choice, config):
            system = "\n".join(m.text for m in messages if m.role == "system")
            assert catalog.instructions.strip() in system
            assert SKILL.read_text(encoding="utf-8").strip() in system
            if scene.actions == 0:
                return ModelOutput.for_tool_call("mockllm", *tap())
            return ModelOutput.for_tool_call("mockllm", "submit", {"answer": "2307"})

        task = Task(dataset=[Sample(input="离线验证")], message_limit=6,
                    solver=tasks.mobile_use_solver(guidance_path=str(path), guidance_sha256=catalog.digest))
        log = inspect_eval(task, model=get_model("mockllm/offline", custom_outputs=generate),
                           log_dir=str(tmp_path), display="none", fail_on_error=True)[0]
        assert log.status == "success", log.error
        assert scene.actions == 1
