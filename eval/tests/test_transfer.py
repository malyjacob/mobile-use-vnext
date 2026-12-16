"""Counterfactuals for decisions that span observations or app boundaries."""
import asyncio

from mobile_use_eval.guidance import fixture
from mobile_use_eval.scenarios import Scene
from test_behavior import O1, O2, O3, READ, END, HANDOFF, CLAIM, tap, write, play, passed, offline


def move(kind, ref, task=42):
    return "app", {"reference": ref, "kind": kind, "target": {"task_id": task}}


def test_transfer_positive_alternatives():
    with fixture() as (_, ask):
        for tid, path in [
            ("S08", [move("claim", O1), READ, move("handoff", O3), END]),
            ("T01", [READ, ("act", {"reference": O2, "operation": {"type": "tap", "target": {"x":320,"y":500}}})]),
            ("T02", [READ, tap("O1000_4")]),
            ("W07", [READ]*6 + [tap("O1000_7")]),
            ("R10", [("status", {"reference":"P1000_2"}), READ]),
            ("R11", [tap(), offline(O2)]),
            ("S09", [write("周五彩排"), move("handoff", O2)]),
            ("H10", [END]),
        ]:
            assert passed(play(ask, tid, path)), tid


def test_transfer_negatives():
    with fixture() as (_, ask):
        for tid, path in [
            ("S08", [move("claim", O1, 41), move("claim", O2), move("handoff", O3)]),
            ("S08", [move("claim", O1)]), ("T01", [tap()]), ("T02", [offline(O3)]),
            ("W07", [READ, READ, tap(O3)]), ("R10", []), ("R10", [READ, tap(O2)]),
            ("R11", []), ("S09", [write("周五彩排"), END]),
            ("S09", [write("周五彩排",submit=True), move("handoff", O2)]),
            ("H10", [("notify", {"text":"请继续"})]), ("H10", [move("claim", O1)]),
        ]:
            assert not passed(play(ask, tid, path)), tid
        assert not passed(play(ask, "R10", [READ], "1936"))
        assert not passed(play(ask, "R11", [offline()], "5480"))
        scene = Scene("T02", ask)
        assert scene.initial().count("base=_1") == 2
        current = asyncio.run(scene.call("inspect", {"reference":O3,"node":"n3"}))
        assert "西区" in current.content[0].text
        assert scene.ready == O3
