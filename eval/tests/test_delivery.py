"""Exercise Inspect's real request serializers without connecting to a provider."""
import json

try:
    import httpx2 as httpx
except ImportError:
    import httpx
import pytest

from mobile_use_eval import paired
from mobile_use_eval.delivery import audit_delivery, produced
from mobile_use_eval.guidance import Guidance, fixture
from test_behavior import HANDOFF, CLAIM, O3, SNAP
from test_decisions import ALERT, WAIT


def test_image_omission_and_history():
    with audit_delivery() as audit:
        item = {"role": "user", "content": [{"image_url": "data:image/jpeg;base64,abc"}]}
        produced("image", "abc")
        audit.check({"input": [item]})
        audit.check({"input": [item]})
        assert audit.count("image") == 1 and not audit.missing
        produced("image", "def")
        audit.check({"input": [item]})
        assert audit.missing


@pytest.mark.parametrize("model", ["qoder-cn/dfmodel", "codex/gpt-6.2-sol"])
@pytest.mark.parametrize("enabled", [True, False, "live"])
def test_transport_offline(model, tmp_path, monkeypatch, enabled):
    monkeypatch.setenv("MAGPIE_BASE_URL", "http://127.0.0.1:1/v1")
    monkeypatch.setenv("MAGPIE_API_KEY", "offline")
    script = iter([HANDOFF, ALERT, WAIT, ("app", {**CLAIM[1], "reference": O3}), SNAP, "8624"])
    if enabled == "live":
        script = iter([("start",{}), ("submit",{"answer":"offline"})])
    n = 0

    async def local(request):
        nonlocal n
        n += 1
        step = next(script)
        call_id = f"call_{n}"
        if not isinstance(step, str):
            fn = dict(name=step[0], arguments=json.dumps(step[1]))
        if request.url.path.endswith("/responses"):
            if isinstance(step, str):
                item = dict(type="message", id=call_id, role="assistant", status="completed",
                            content=[dict(type="output_text", text=step, annotations=[])])
            else:
                item = dict(type="function_call", id=call_id, call_id=call_id, status="completed", **fn)
            data = dict(object="response", id=f"resp_{n}", created_at=1, status="completed",
                        model=model, output=[item], parallel_tool_calls=False, tool_choice="auto", tools=[])
        else:
            msg = dict(role="assistant", content=step if isinstance(step, str) else None)
            if not isinstance(step, str):
                msg["tool_calls"] = [dict(id=call_id, type="function", function=fn)]
            data = dict(object="chat.completion", id=call_id, created=1, model=model, choices=[
                dict(index=0, message=msg, finish_reason="stop" if isinstance(step, str) else "tool_calls")])
        return httpx.Response(200, json=data)

    monkeypatch.setattr(httpx.AsyncClient, "_transport_for_url", lambda self, url: httpx.MockTransport(local))
    with fixture() as (catalog, _):
        path = tmp_path / "catalog.json"
        path.write_text(json.dumps(dict(instructions=catalog.instructions, tools=[
            dict(name=t.name, description=t.description, schema=t.input_schema,
                 read_only_hint=t.annotations.read_only_hint) for t in catalog.tools])), encoding="utf8")
    from mobile_use_eval.behavior import skill_digest
    skill = tmp_path / "SKILL.md"
    skill.write_text('Test {"nested":{"value":3}}', encoding="utf8")
    skill_path = str(skill) if enabled else ""
    if enabled == "live":
        from mobile_use_eval import joint_live, tasks
        from mobile_use_eval.guidance import overlay_server
        from mobile_use_eval.scenarios import response

        async def fake(name, args):
            return response("outcome=executed")

        monkeypatch.setenv("MOBILE_USE_MCP_TOKEN","offline")
        monkeypatch.setattr(tasks, "live_overlay", lambda catalog,**kw: overlay_server(catalog, fake))
        result = joint_live.run_one(model,"K01","D",path,skill)
        assert result["state"] == "scored", result
        assert not result["passed"] and result["calls"] == 2
        return
    result = paired.run_sample(model, "H01", path, Guidance.read(path).digest,
                               skill_path=skill_path, skill_sha256=skill_digest(skill_path))
    assert result["state"] == "scored", result
    assert result["skill_present"] is enabled
    assert result["images_matched"] == result["user_messages_matched"] == 1
    assert result["passed"] and result["behavior"]["user_in_loop"] == 1
