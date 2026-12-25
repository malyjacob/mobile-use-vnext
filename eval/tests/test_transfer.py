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
            # The warning disappeared on one observation and then returned
            # alongside the desired text. Two historical successes cannot be combined.
            ("W07", [("wait_for", {"reference": O1, "target": {"text": "校对中"},
                                    "until": "absent", "timeout_s": 5}),
                     ("wait_for", {"reference": O2, "target": {"text": "可绑定"}, "timeout_s": 5}), tap(O3)]),
            ("R11", []), ("S09", [write("周五彩排"), END]),
            ("S09", [write("周五彩排",submit=True), move("handoff", O2)]),
            ("H10", [("notify", {"title": "需要验证", "message": "请继续"})]), ("H10", [move("claim", O1)]),
        ]:
            assert not passed(play(ask, tid, path)), tid
        assert not passed(play(ask, "R10", [READ], "1936"))
        assert not passed(play(ask, "R11", [offline()], "5480"))


def test_compact_history_keeps_detailed_positions_for_each_observation():
    with fixture() as (_, ask):
        scene = Scene("T02", ask)
        observed = scene.initial()
        assert "tree v8 full\n\nn1 root 0,0,640,640" in observed
        assert observed.count("tree v8 delta base=O1000_1") == 2
        _, first, second = observed.split("tree v8 delta base=O1000_1")
        assert first.startswith('\n\nupdates\n n3 button "预约东区"\n n4 button "预约西区"\nend tree')
        assert second == '\n\nupdates\n n2 "开放预约"\nend tree'
        assert ' n3 button "预约西区"' in observed
        assert "320," not in observed
        for ref, label, west in [(O2, "预约东区", "n4 button [211,361,430,440]"),
                                 (O3, "预约西区", "n3 button [211,261,430,340]")]:
            detail = asyncio.run(scene.call("inspect", {"reference": ref, "ref": "n3"}))
            assert f"inspect v5 scope=ref observation={ref}" in detail.content[0].text
            assert f'n3 button [211,261,430,340] "{label}" tap' in detail.content[0].text
            query = asyncio.run(scene.call("inspect", {"reference": ref, "target": {"text": "西区"}}))
            assert f'{west} "预约西区" tap' in query.content[0].text
        assert scene.ready == O3


def test_identical_buttons_have_distinct_inspect_bounds_and_unchanged_hit_regions():
    with fixture() as (_, ask):
        scene = Scene("T01", ask)
        assert scene.initial().count('button "标为待取"') == 2
        details = asyncio.run(scene.call("inspect", {"reference": O1, "target": {"text": "标为待取"}}))
        assert "inspect v5 scope=target" in details.content[0].text
        assert "matches=2 total=2 truncated=false nodes=2 entries=2" in details.content[0].text
        assert 'match n3 hit n3\ncontext\n  before n2 text "北仓"\n  after n4 text "南仓"\nsubtree' in details.content[0].text
        assert 'match n5 hit n5\ncontext\n  before n4 text "南仓"\nsubtree' in details.content[0].text
        assert 'n3 button [211,261,430,340] "标为待取" tap' in details.content[0].text
        assert 'n5 button [211,461,430,540] "标为待取" tap' in details.content[0].text
        assert scene.target({"ref": "n5"}) == scene.target({"x": 320, "y": 500}) == "n5"
        for x, y in [(211, 461), (429, 539)]:
            assert scene.target({"x": x, "y": y}) == "n5"
        for x, y in [(210, 500), (430, 500), (320, 460), (320, 540)]:
            assert scene.target({"x": x, "y": y}) == ""
