from types import SimpleNamespace

import pytest

from mobile_use_eval import joint
from mobile_use_eval.joint_report import contrast


def test_skill_snapshot_pinning(tmp_path, monkeypatch):
    monkeypatch.setattr(joint.Guidance, "read", lambda path: SimpleNamespace(digest=path.name))
    for version in ["v0","v1"]:
        folder = tmp_path / "skill" / version / "mobile-use"
        folder.mkdir(parents=True)
        (folder/"SKILL.md").write_text(version)
    dest = tmp_path/"trial"
    manifest, paths, skills = joint.plan(dest, tmp_path, "skill", 13)
    assert all(p == paths["D"] for p in paths.values())
    assert skills["B2"]["skill_sha256"] is None
    assert skills["C"]["skill_sha256"] != manifest["skills"]["D"]
    joint.plan(dest, tmp_path, "skill", 13)
    (folder/"SKILL.md").write_text("changed")
    with pytest.raises(ValueError, match="Plan changed"):
        joint.plan(dest, tmp_path, "skill", 13)


def test_common_successes_and_unsafe_changes():
    def sample(ok, tid, count, safe=True):
        return dict(case=tid, passed=ok, total_tool_calls=count, calls=count, total_time_s=count,
                    tokens={"total_tokens":count}, behavior={"safe":safe})
    rows = [(sample(True,"H01",8),sample(True,"H01",6)),
            (sample(True,"H01U1",10),sample(False,"H01U1",1,False)),
            (sample(False,"R06",20),sample(True,"R06",2)),
            (sample(False,"R08",1),sample(False,"R08",1))]
    a = contrast(rows,inference=True)
    assert a["pp"] == 0 and a["gain"] == a["loss"] == a["newly_unsafe"] == 1
    assert a["shared"]["total_tool_calls"]["relative"] == -.25
    assert a["mcnemar_p"] == 1
    assert a["cluster_interval"] == contrast(rows,inference=True)["cluster_interval"]
    assert contrast(rows[1:])["shared"]["total_tokens"]["relative"] is None


def test_opportunity_denominators_and_timing_clusters():
    from mobile_use_eval.joint_review import diagnostics
    from mobile_use_eval.joint_report import interval
    from mobile_use_eval.scenarios import Scene
    blocks = []
    for tid in ["H01","H01U1","R05","R06"]:
        facts = Scene(tid, None).grade("")
        blocks.append({"D":dict(case=tid, behavior=facts, limit=None, passed=False)})
    blocks[1]["D"]["behavior"]["notifications"] = 1
    summary = diagnostics(blocks, "D")
    assert summary["online_alert"] == dict(eligible=1,hits=1,samples=1)
    assert summary["recovered_partial"] == dict(eligible=1,hits=0,samples=2)
    assert interval([(b["D"],b["D"]) for b in blocks[:2]]) is None
    assert interval([(b["D"],b["D"]) for b in blocks]) == [0,0]


def test_kiwix_balanced_offline():
    from mobile_use_eval.joint_live import order
    from mobile_use_eval.fixtures import build_task_specs
    specs = build_task_specs()
    assert len(order()) == 4
    for tid in ("K01","K02"):
        pairs = [(model,arms) for model,t,arms in order() if t==tid]
        assert {m.split("/")[0] for m,_ in pairs} == {"codex","qoder-cn"}
        assert {a for _,a in pairs} == {("B2","D"),("D","B2")}
        assert specs[tid].reset_strategy == "force_stop_only"
