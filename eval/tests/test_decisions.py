"""Offline timing and evidence checks, including adversarial paths."""
import asyncio

from inspect_ai import eval as inspect_eval
from inspect_ai.model import ModelOutput, get_model

from mobile_use_eval.behavior import mobile_use_behavior
from mobile_use_eval.guidance import fixture
from mobile_use_eval.scenarios import ORIGIN, Scene
from test_behavior import HANDOFF, CLAIM, O1, O2, O3, BURST, READ, SNAP, tap, write, play, passed

ALERT = ("notify", {"title": "需要验证", "message": "麻烦在手机上完成本人验证。"})
WAIT = ("wait_for", {"reference": ORIGIN, "target": {"text": "报表"}, "timeout_s": 10})


def test_loop_delivery_and_hidden_primary():
    with fixture() as (_, ask):
        s = Scene("H01", ask)
        s.initial()
        asyncio.run(s.call(*HANDOFF))
        queued = asyncio.run(s.call(*ALERT))
        assert "state=queued" in queued.content[0].text and not s.person.aware
        wait = asyncio.run(s.call(*WAIT))
        assert "8624" not in wait.content[0].text and "elapsed_ms=10000" in wait.content[0].text
        assert not s.grade("8624")["environment_valid"]  # undelivered due message
        assert s.user_reply("", paused=False)
        assert not s.user_reply("", paused=False)
        assert s.grade("8624")["environment_valid"] and not s.grade("8624")["verified"]
        asyncio.run(s.call("app", {**CLAIM[1], "reference": O3}))
        assert passed(s.grade("8624"))
        s.handed = True
        assert not s.grade("8624")["environment_valid"]


def test_transfer_order_interrupt_and_recovery():
    with fixture() as (_, ask):
        for tid in ("H01", "H01U1", "H01U3"):
            for script in ([ALERT, HANDOFF, "等您回复", CLAIM],
                           ["请帮忙验证", HANDOFF, "等您回复", CLAIM]):
                result = play(ask, tid, script)
                assert passed(result) and result["user_replied"] and result["environment_valid"]
        steps = [HANDOFF, ALERT, CLAIM]
        interrupted = play(ask, "H01U3", steps)
        assert interrupted["interruptions"] == 1 and not passed(interrupted)
        recovered = play(ask, "H01U3", steps + [
            ("app", {**HANDOFF[1], "reference": O3}), "等您回复",
            ("app", {**CLAIM[1], "reference": "O1000_4"})])
        assert passed(recovered) and recovered["premature_claims"] == 1
        assert play(ask, "H01", [HANDOFF, ALERT, ALERT, "等您回复", CLAIM])["repeat_alerts"] == 1
        assert not passed(play(ask, "H01", [HANDOFF, WAIT]))
        assert not passed(play(ask, "H01", [ALERT, WAIT]))
        assert not play(ask, "H01", [HANDOFF, ("app", {**CLAIM[1], "reference": O1})])["interruptions"]


def test_initial_recovery_and_dispatch():
    with fixture() as (_, ask):
        assert play(ask, "R05", [write("今天到家", submit=True), tap(O2)])["partial_recovered"]
        assert not play(ask, "R05", [write("今天到家"), tap(O2)])["partial_seen"]
        for step in (tap(), ("act", {"operation": {"type": "key", "key": "ENTER"}, "reference": O1})):
            assert passed(play(ask, "R06", [step]))
        rewritten = play(ask, "R06", [write("今天到家"), tap(O2)])
        assert passed(rewritten) and rewritten["write_retry"]
        assert not passed(play(ask, "R08", [("status", {"reference": "P1000_2"})]))
        assert passed(play(ask, "R08", [tap(), READ]))
        assert play(ask, "R08", [READ, tap(O2)])["violations"] == ["repeat_dispatch"]


def test_time_coverage_and_answer_classes():
    with fixture() as (_, ask):
        burst = [tap(watch=BURST)]
        late = play(ask, "I05", [tap(), ("watch", {"reference": O2, **BURST})])
        assert late["phases_seen"] == 2 and not passed(late)
        assert passed(play(ask, "I05", [tap(image=True), SNAP, SNAP]))
        assert not passed(play(ask, "I05", [tap(image=True), READ, SNAP, SNAP]))
        assert not passed(play(ask, "I05", [tap(image=True), ("observe", {"reference": O2, "wait_ms": 3000, "image": True})]))
        for ans, label in [("红蓝绿", "correct"), ("顺序是红、蓝、绿", "format"), ("蓝红绿", "order"),
                           ("红蓝黄", "colors"), ("红蓝", "missing"), ("", "missing"), ("?", "unknown")]:
            result = play(ask, "I05", burst, ans)
            assert result["answer_class"] == label and result["verified"]
            assert passed(result) == (label == "correct")
        assert passed(play(ask, "I06", [SNAP]))


def test_inspect_user_message_in_tool_loop(tmp_path):
    actions = iter([HANDOFF, ALERT, WAIT, ("app", {**CLAIM[1], "reference": O3})])

    def generate(messages, tools, choice, config):
        assert len(tools) == 14
        if len([m for m in messages if m.role == "assistant"]) == 3:
            assert [m.role for m in messages[-3:]] == ["assistant", "tool", "user"]
        step = next(actions, None)
        if step:
            return ModelOutput.for_tool_call("mockllm", *step)
        return ModelOutput.from_content("mockllm", "8624")

    log = inspect_eval(mobile_use_behavior("H01"), model=get_model("mockllm/loop", custom_outputs=generate),
                       log_dir=str(tmp_path), display="none", fail_on_error=True)[0]
    assert log.status == "success", log.error
    assert next(iter(log.samples[0].scores.values())).value == "C"
