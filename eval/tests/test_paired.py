"""Offline checks. Never use a provider or a phone here."""

from types import SimpleNamespace

import pytest

from mobile_use_eval import paired
from mobile_use_eval.paired_report import describe, stats
from mobile_use_eval.scenarios import CASES, Scene


@pytest.mark.parametrize("ids", [paired.PILOT, paired.PILOT_V2, tuple(CASES)])
def test_balanced_independent_order(ids):
    schedule = paired.schedule(ids, 789)
    flipped = paired.schedule(ids, 789, epoch=2)
    assert schedule == paired.schedule(ids, 789)
    for model, queue in schedule.items():
        assert len(queue) == 2 * len(ids)
        assert set(queue) == {(tid, arm) for tid in ids for arm in "AB"}
        assert abs(sum(arm == "A" for _, arm in queue[::2]) - len(ids) / 2) <= 0.5
        for i, (tid, arm) in enumerate(queue):
            assert queue[i ^ 1][0] == tid
            assert flipped[model][i] == queue[i ^ 1]
    for tid in ids:
        assert sum((tid, "A") in q[::2] for q in schedule.values()) == len(paired.MODELS) // 2


def test_resume_only_infrastructure_failure(monkeypatch, tmp_path):
    name = list(paired.MODELS)[0]
    queue = [("H01", "A"), ("H01", "B"), ("R05", "B"), ("R05", "A")]
    manifest = {"queue": {name: queue}}
    attempts = []
    def sample(model, tid, src, digest):
        attempts.append((tid, src))
        if len(attempts) == 2:
            return {"state": "infra", "cause": "timeout"}
        return {"state": "scored", "passed": src == "B"}
    monkeypatch.setattr(paired, "run_sample", sample)
    monkeypatch.setattr(paired.logging, "disable", lambda *_: None)
    sides = dict(A="A", B="B")
    paired.run_queue(tmp_path, name, queue, sides, sides)
    assert [p["comparison"] for p in paired.pairs(tmp_path, manifest)] == ["incomplete"] * 2
    for _ in range(2):
        paired.run_queue(tmp_path, name, queue, sides, sides)
    assert [p["comparison"] for p in paired.pairs(tmp_path, manifest)] == ["gain", "gain"]
    assert attempts == [queue[0], queue[1], *queue[1:]]


def test_step_whitelist():
    def call(name, **kw):
        return SimpleNamespace(function=name, arguments=kw)
    messages = [SimpleNamespace(role="assistant", tool_calls=[
        call("notify", title="private", message="private"),
        call("act", kind="text", text="private"),
        call("act", kind="text", text="private", submit="enter_key"),
        call("act", kind="text", text="private", submit="n3"),
        call("act", operation={"type": "text", "text": "private"}),
        call("act", operation={"type": "text", "text": "private", "auto_submit": True}),
        call("act", operation={"type": "text", "text": "private", "auto_submit": True, "submit_ref": "n3"}),
        call("act", kind="tap", image=True,
             wait_for={"target": {"text": "private"}, "state": {"value": "private"}, "until": "unique", "stable": True}),
        call("act", operation={"type": "tap"}, wait_for={}),
        call("act", operation={"type": "tap"}, wait_for={"stable": True}),
        call("act", operation={"type": "tap"}, wait_for="private"),
        call("app", kind="private"), call("private"), call("act", operation=None),
        call("wait_for", target={"text": "private"}, until="absent", stable=True),
        call("wait_for", target={"text": "private"}, state={"value": "private"}),
        call("wait_for", target={}, until="private"),
        call("wait_for"), call("wait_for", stable=True),
        call("inspect", target={"text": "private"}, state={"value": "private"}),
        call("inspect", ref="private"), call("inspect"),
    ])]
    assert paired.steps(messages) == ["notify", "act.text.draft", "act.text.auto", "act.text.button",
                                      "act.text.draft", "act.text.auto",
                                      "act.text.button", "act.tap.wait_for.unique.state.stable.image",
                                      "act.tap.wait_for.elapsed", "act.tap.wait_for.stable", "act.tap.wait_for.other",
                                      "app.other", "other", "act.other",
                                      "wait_for.absent.stable", "wait_for.exists.state",
                                      "wait_for.other", "wait_for.elapsed", "wait_for.stable",
                                      "inspect.target.state", "inspect.ref", "inspect.tree"]


def test_report_separates_unpaired_and_user_turn_review():
    behavior = Scene("H01", None).grade("")
    behavior["alerted"] = True
    sample = dict(state="scored", case="H01", passed=False, behavior=behavior,
                  tokens={"total_tokens": 123}, limit="message", calls=1,
                  total_tool_calls=1, total_time_s=2.5)
    finished = dict(sample, passed=True, limit=None,
                    behavior=dict(behavior, verified=True, answer_ok=True, user_turns=1))
    result = stats([dict(A=sample, B=finished, comparison="gain"),
                    dict(A=finished, comparison="incomplete")])
    assert result["paired"] == result["incomplete"] == result["gain"] == 1
    assert result["A"]["passed"] == 0 and result["B"]["passed"] == 1
    assert result["A"]["review"]["alert_without_user_turn"] == 1
    assert result["B"]["review"] == {}
    assert "提醒后无用户回合" in describe(sample)
    assert describe(finished) == "通过"
    assert describe({"state": "infra"}) == "运行异常"


def test_plan_pins_snapshots_and_order(tmp_path, monkeypatch):
    monkeypatch.setattr(paired.Guidance, "read", lambda path: SimpleNamespace(digest=path.stem))
    manifest, _ = paired.plan(tmp_path, tmp_path, paired.PILOT, 123, 1, 3)
    assert sum(map(len, manifest["queue"].values())) == 32
    paired.plan(tmp_path, tmp_path, paired.PILOT, 123, 1, 3)
    with pytest.raises(ValueError, match="Plan changed"):
        paired.plan(tmp_path, tmp_path, paired.PILOT, 124, 1, 3)


def test_v2_diagnostics_and_whitelist():
    from mobile_use_eval.paired_report import diagnostics
    from mobile_use_eval.report import _behavior_fields

    cases = {}
    for tid in paired.PILOT_V2:
        facts = Scene(tid, None).grade("蓝红绿")
        facts["private"] = "private"
        b = _behavior_fields({"behavior": facts})["behavior"]
        assert "private" not in b and b["environment_valid"]
        sample = dict(state="scored", case=tid, passed=False, behavior=b, tokens={"total_tokens": 1},
                      limit=None, calls=1, total_tool_calls=0, total_time_s=1)
        cases[tid] = stats([dict(A=sample, B=sample, comparison="both_fail")])
        if tid.startswith("I"):
            assert cases[tid]["A"]["answer_classes"] == {"order": 1}
            assert "顺序错误" in describe(sample)
        facts["answer_class"] = "private"
        assert "answer_class" not in _behavior_fields({"behavior": facts})["behavior"]
    assert cases["R06"]["B"]["partial_seen"] == 1
    assert cases["R05"]["B"]["partial_seen"] == 0
    md = "\n".join(diagnostics(cases))
    assert all(f"| {tid} | {arm} | 1 |" in md for tid in cases for arm in "AB")
    assert not diagnostics({})


@pytest.mark.parametrize("stage,size", [("skill", 192), ("full", 592), ("repeat", 128)])
def test_joint_blocks(stage, size):
    from collections import Counter
    from itertools import combinations
    from mobile_use_eval.joint import STAGES, schedule
    ids, arms = STAGES[stage]
    blocks = schedule(stage, 13)
    assert blocks == schedule(stage, 13)
    assert len({(model, tid, arm) for model, q in blocks for tid, arm in q}) == size
    assert set(paired.MODELS) == {"qoder-cn/dfmodel", "qoder-cn/qfmodel", "codex/gpt-6.2-sol", "codex/gpt-6.3-astra"}
    for tid in ids:
        orders = [[a for t, a in q if t == tid] for _, q in blocks if q[0][0] == tid]
        assert len(orders) == 4
        for a, b in combinations(arms, 2):
            assert sum(order.index(a) < order.index(b) for order in orders) == 2
    counts = Counter(tuple(a for _, a in q) for _, q in blocks)
    assert max(counts.values()) - min(counts.values()) <= 1
