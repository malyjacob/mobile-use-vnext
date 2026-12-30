"""Physical text two-tier probe driver for com.mobileuse.probe.

Covers the isolated probe matrix for the act.text two-tier redesign. Only
redacted counters, booleans, closed enums and error codes are printed.
"""

import json
import os
import re
import subprocess
import sys
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
VERSIONS = json.loads((ROOT / "release/versions.json").read_text(encoding="utf-8"))
SERIAL = os.environ["PROBE_SERIAL"]
SERVICE_PORT = int(os.environ.get("PROBE_SERVICE_PORT", "18881"))
MCP_PORT = int(os.environ.get("PROBE_MCP_PORT", "18883"))
PKG = "com.mobileuse.probe"

SCENES = [
    "clear_hint_match", "clear_hint_unexposed", "clear_null_id_churn",
    "clear_auto_blur", "dual_focus_ref_and_submit", "dual_focus_coord_delayed",
    "richtext_normalize", "write_rejected_false", "fake_box_jump",
    "boundary_non_editable_and_password", "mcp_modes_parity", "decorated_prefix",
]

REQUIRED_FACTS = {
    "instance", "generation", "display_id", "scene", "ready",
    "main_resumed", "target_resumed", "primary_set_text_calls",
    "reject_empty_set_text_calls", "ghost_set_text_calls",
    "set_selection_calls", "primary_buffer_len", "reject_empty_buffer_len",
    "primary_focused", "primary_focus_taps", "id_churn_count",
    "enter_key_calls", "submit_btn_clicks", "fake_btn_clicks",
    "non_editable_clicks", "target_activity_launched",
    "target_set_text_calls", "target_buffer_len", "target_focused",
}

origin = None
display = None
generation = 0
instance = None
TOKEN = ""


def adb(*args):
    return subprocess.check_output(["adb", "-s", SERIAL, *args], timeout=20).decode("utf-8", errors="replace")


def _token():
    brand = adb("shell", "getprop", "ro.product.brand").strip()
    if brand == "OnePlus":
        name = "MOBILE_USE_TEST_TOKEN_ONEPLUS"
    elif brand == "Redmi":
        name = "MOBILE_USE_TEST_TOKEN_REDMI"
    else:
        raise RuntimeError("device_brand")
    value = os.environ.get(name, "")
    if not value:
        raise RuntimeError("missing_token")
    return value


def rest_raw(tool, payload, op_id=None, mode=None):
    headers = {
        "Authorization": "Bearer " + TOKEN,
        "X-Mobile-Use-Contract": str(VERSIONS["contract_version"]),
        "Content-Type": "application/json",
    }
    if tool != "status":
        headers["X-Mobile-Use-Operation"] = op_id or ("Pprobe" + uuid.uuid4().hex)
    req = urllib.request.Request(
        f"http://127.0.0.1:{SERVICE_PORT}/api/" + tool, json.dumps(payload).encode("utf-8"), headers)
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            return resp.status, json.load(resp)
    except urllib.error.HTTPError as err:
        return err.code, json.load(err)


def call(tool, op_id=None, **data):
    status, body = rest_raw(tool, data, op_id=op_id)
    if body.get("error") and tool not in ("act", "inspect"):
        raise RuntimeError("rest_error", tool, body["error"].get("code"))
    return body


def act_rest(op_id, reference, operation):
    status, body = rest_raw("act", {"reference": reference, **operation}, op_id=op_id)
    return status, body


def mcp_result(tool, arguments, mode="structured"):
    headers = {
        "Authorization": "Bearer " + TOKEN,
        "MCP-Protocol-Version": "2026-07-28",
        "Mcp-Method": "tools/call",
        "Mcp-Name": tool,
        "X-Mobile-Use-Result-Mode": mode,
        "Content-Type": "application/json",
        "Accept": "application/json, text/event-stream",
    }
    body = {
        "jsonrpc": "2.0",
        "id": int(uuid.uuid4().int % 1000000),
        "method": "tools/call",
        "params": {
            "_meta": {
                "io.modelcontextprotocol/protocolVersion": "2026-07-28",
                "io.modelcontextprotocol/clientCapabilities": {},
            },
            "name": tool,
            "arguments": arguments,
        },
    }
    req = urllib.request.Request(f"http://127.0.0.1:{MCP_PORT}/mcp", json.dumps(body).encode("utf-8"), headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            raw = resp.read().decode("utf-8")
            if resp.headers.get_content_type() == "text/event-stream":
                raw = next(line[5:] for line in raw.splitlines() if line.startswith("data:") and "result" in line)
            outer = json.loads(raw)
    except urllib.error.HTTPError as err:
        raise RuntimeError("mcp_http", err.code)
    if outer.get("error"):
        raise RuntimeError("mcp_error", outer["error"].get("code"))
    return outer.get("result", {})


def mcp_structured(tool, arguments):
    result = mcp_result(tool, arguments, "structured")
    content = result.get("structuredContent")
    if isinstance(content, dict):
        return content
    if result.get("isError"):
        raise RuntimeError("mcp_tool_error", tool)
    raise RuntimeError("mcp_structured_missing", tool)


def parse_broadcast(output):
    marker = "data="
    at = output.find(marker)
    if at < 0:
        raise RuntimeError("fixture_no_broadcast_data")
    raw = output[at + len(marker):].strip().splitlines()[0].strip()
    try:
        if raw.startswith('"') and raw.endswith('"'):
            raw = raw[1:-1]
        value = json.loads(raw)
    except Exception:
        raise RuntimeError("fixture_broadcast_invalid")
    if not isinstance(value, dict):
        raise RuntimeError("fixture_broadcast_not_object")
    return value


def fact(gen, inst=None):
    args = ["shell", "am", "broadcast", "-a", PKG + ".TEXT_REDESIGN", "-p", PKG,
            "--ei", "generation", str(gen)]
    if inst is not None:
        args += ["--ei", "instance", str(inst)]
    return parse_broadcast(adb(*args))


def wait_fixture(gen, expected_display, scene):
    global instance
    last = None
    for _ in range(50):
        time.sleep(0.2)
        try:
            current = fact(gen, instance)
        except RuntimeError as err:
            if str(err) in ("fixture_no_broadcast_data",):
                continue
            raise
        if current.get("instance") and instance is None:
            instance = current["instance"]
        missing = REQUIRED_FACTS - set(current)
        if missing:
            raise RuntimeError("fixture_missing_field", sorted(missing)[0])
        last = current
        if current.get("generation") != gen or current.get("scene") != scene:
            continue
        if (current.get("ready") is True and current.get("main_resumed") is True
                and current.get("display_id") == expected_display):
            for key in ("primary_set_text_calls", "reject_empty_set_text_calls", "ghost_set_text_calls",
                        "set_selection_calls", "primary_focus_taps", "id_churn_count", "enter_key_calls",
                        "submit_btn_clicks", "fake_btn_clicks", "non_editable_clicks",
                        "target_set_text_calls"):
                if current.get(key) != 0:
                    raise RuntimeError("fixture_nonzero_initial", key)
            if current.get("target_activity_launched") is not False:
                raise RuntimeError("fixture_target_initially_launched")
            return current
    raise RuntimeError("fixture_ready", last.get("ready") if isinstance(last, dict) else None)


def launch_rest(scene):
    global generation, instance
    generation += 1
    instance = None
    command = (f"am start --display {display} --activity-clear-top -n {PKG}/.TextRedesignActivity "
               f"--es scene {scene} --ei generation {generation}")
    call("shell", reference=origin, command=command)
    return wait_fixture(generation, display, scene)


def launch_mcp(scene, session_ref, session_display):
    global generation, instance
    generation += 1
    instance = None
    command = (f"am start --display {session_display} --activity-clear-top -n {PKG}/.TextRedesignActivity "
               f"--es scene {scene} --ei generation {generation}")
    mcp_structured("shell", {"reference": session_ref, "command": command})
    return wait_fixture(generation, session_display, scene)


def walk(node):
    if not isinstance(node, dict):
        return
    yield node
    for child in node.get("children", []) or []:
        yield from walk(child)


def root_of(obs):
    tree = (obs or {}).get("tree") or {}
    full = tree.get("full") if isinstance(tree, dict) else None
    if isinstance(full, dict):
        return full.get("root")
    if isinstance(tree, dict):
        return tree.get("root")
    return None


def inspection_root(resp):
    inspection = resp.get("inspection") or {}
    tree = inspection.get("tree") or {}
    if isinstance(tree, dict):
        if isinstance(tree.get("root"), dict):
            return tree.get("root")
        full = tree.get("full")
        if isinstance(full, dict) and isinstance(full.get("root"), dict):
            return full.get("root")
    blocks = inspection.get("blocks") or []
    if len(blocks) == 1 and isinstance(blocks[0].get("root"), dict):
        return blocks[0]["root"]
    raise RuntimeError("inspection_tree_missing")


def locate_with(inspector, obs, token=None, role=None, protected=None):
    resp = inspector({"reference": obs["id"]})
    if resp.get("error"):
        raise RuntimeError("inspect_error", resp["error"].get("code"))
    root = inspection_root(resp)
    matches = []
    for node in walk(root):
        if role is not None and node.get("role") != role:
            continue
        if protected is not None and node.get("protected") is not protected:
            continue
        if token is not None:
            labels = node.get("label") or []
            if isinstance(labels, str):
                labels = [labels]
            if not any(token == label or token in label for label in labels):
                continue
        matches.append(node)
    if token is not None and len(matches) > 1:
        exact = []
        for node in matches:
            labels = node.get("label") or []
            if isinstance(labels, str):
                labels = [labels]
            if any(token == label for label in labels):
                exact.append(node)
        if len(exact) == 1:
            matches = exact
    if len(matches) != 1:
        raise RuntimeError("target_resolution", len(matches))
    ref = matches[0].get("ref")
    if not isinstance(ref, str) or not ref.startswith("n"):
        raise RuntimeError("target_ref_invalid")
    return ref


def locate_rest(obs, **kwargs):
    return locate_with(lambda args: rest_raw("inspect", args)[1], obs, **kwargs)


def locate_mcp(obs, **kwargs):
    return locate_with(lambda args: mcp_structured("inspect", args), obs, **kwargs)


def inspect_bounds(invoke, obs_id, ref):
    resp = invoke("inspect", {"reference": obs_id, "ref": ref})
    root = inspection_root(resp)
    bounds = root.get("bounds")
    if not isinstance(bounds, list) or len(bounds) != 4:
        raise RuntimeError("inspect_bounds_invalid")
    return bounds


def rest_invoke(tool, arguments):
    status, body = rest_raw(tool, arguments)
    if status != 200:
        raise RuntimeError("rest_status", tool, status)
    return body


def observe_rest(ref):
    resp = call("observe", reference=ref, full=True)
    obs = resp.get("observation") or {}
    if obs.get("foreground", {}).get("package") != PKG:
        raise RuntimeError("observe_foreground")
    if obs.get("screen", {}).get("display_id") != display:
        raise RuntimeError("observe_display")
    if obs.get("status") != "complete":
        raise RuntimeError("observe_status")
    return obs


def observe_mcp(session_ref, session_display):
    resp = mcp_structured("observe", {"reference": session_ref, "full": True})
    obs = resp.get("observation") or {}
    if obs.get("foreground", {}).get("package") != PKG:
        raise RuntimeError("observe_foreground")
    if obs.get("screen", {}).get("display_id") != session_display:
        raise RuntimeError("observe_display")
    return obs


def text_operation(ref=None, coord=None, text="", submit=None):
    if ref is not None:
        target = {"ref": ref}
    else:
        target = {"x": coord[0], "y": coord[1]}
    op = {"kind": "text", "target": target, "text": text}
    if submit is not None:
        op["submit"] = submit
    return op


def assert_status(status, expected, label):
    if status != expected:
        raise RuntimeError("http_status", label, status, expected)


def assert_ready_observation(resp, label):
    obs = resp.get("observation")
    if not isinstance(obs, dict) or obs.get("status") != "complete" or not str(obs.get("id", "")).startswith("O"):
        raise RuntimeError("observation_missing_or_failed", label)
    return obs


def assert_no_observation(resp, label):
    if resp.get("observation"):
        raise RuntimeError("unexpected_observation", label)


def assert_warnings(resp, expected, label):
    actual = resp.get("warnings") or []
    if actual != expected:
        raise RuntimeError("warnings_mismatch", label, len(actual), len(expected))


def assert_no_text_input(resp, label):
    if resp.get("text_input"):
        raise RuntimeError("unexpected_text_input", label)


def assert_text_input(resp, write, submit, label):
    value = resp.get("text_input")
    if value != {"write": write, "submit": submit}:
        raise RuntimeError("text_input_mismatch", label)


def assert_recovery_omitted(resp, label):
    if resp.get("recovery"):
        raise RuntimeError("recovery_not_omitted", label)


def assert_recovery_observe_p(resp, label):
    rec = resp.get("recovery") or {}
    if rec.get("entry") != "observe" or rec.get("reference") != "P" or rec.get("input_state") != "retired":
        raise RuntimeError("recovery_observe_mismatch", label)


def assert_error_shape(resp, outcome, code, stage, reason, label, dispatch=None):
    err = resp.get("error") or {}
    details = err.get("details") or {}
    if resp.get("outcome") != outcome:
        raise RuntimeError("outcome_mismatch", label, resp.get("outcome"))
    if err.get("code") != code or details.get("stage") != stage or details.get("reason") != reason:
        raise RuntimeError("error_shape", label, err.get("code"), details.get("stage"), details.get("reason"))
    if dispatch is not None:
        got = details.get("dispatch")
        if not isinstance(got, dict) or set(got.keys()) != {"focus", "write", "submit"} or got != dispatch:
            raise RuntimeError("dispatch_mismatch", label)
    return err, details


def assert_physical(f, label, **expected):
    for key, value in expected.items():
        if f.get(key) != value:
            raise RuntimeError("physical_mismatch", label, key, f.get(key), value)


def assert_partial_replay_status(rest_call, p_id, reference, operation, label):
    status, replay = rest_call(p_id, reference, operation)
    if status not in (409, 200):
        raise RuntimeError("replay_status", label, status)
    assert_no_observation(replay, label + ":replay")
    assert_recovery_observe_p(replay, label + ":replay")
    status_body = rest_raw("status", {"reference": p_id})[1]
    assert_no_observation(status_body, label + ":status")
    assert_recovery_observe_p(status_body, label + ":status")


def assert_focus_delivery_replay_status(p_id, reference, operation, label):
    status, replay = rest_raw("act", {"reference": reference, **operation}, op_id=p_id)
    if status not in (409, 200):
        raise RuntimeError("replay_status", label, status)
    assert_no_observation(replay, label + ":replay")
    assert_recovery_observe_p(replay, label + ":replay")
    status_body = rest_raw("status", {"reference": p_id})[1]
    assert_no_observation(status_body, label + ":status")
    assert_recovery_observe_p(status_body, label + ":status")


def scene_decorated_prefix():
    """Identical readbacks can correspond to two different real buffer lengths."""
    cases = []
    for scene, mode in [
        ("prefix_decoration", "write"), ("prefix_buffer", "write"),
        ("prefix_decoration", "enter"), ("prefix_buffer", "enter"),
        ("prefix_decoration", "button"), ("prefix_buffer", "button"),
        ("prefix_exact", "button"),
    ]:
        label = scene + ":" + mode
        launch_rest(scene)
        obs = observe_rest(origin)
        field = locate_rest(obs, token="TR:editor_primary")
        button = locate_rest(obs, token="TR:btn_submit") if mode == "button" else None
        value = "咖啡😀A"
        exact = scene == "prefix_exact"
        submit = None if mode == "write" else ("enter_key" if mode == "enter" else button)
        operation = text_operation(ref=field, text=value, submit=submit)
        code, resp = act_rest(None, obs["id"], operation)
        assert_status(code, 200, label)
        after = assert_ready_observation(resp, label)
        assert_recovery_omitted(resp, label)
        warnings = [] if exact else [{
            "code": "text_readback_mismatch", "stage": "verify",
            "reason": "suspected_decorated_prefix", "expected_len": 4, "actual_len": 8,
        }]
        if scene == "prefix_decoration" and mode == "enter":
            warnings.append({
                "code": "text_enter_newline", "stage": "submit",
                "reason": "newline_inserted",
            })
        assert_warnings(resp, warnings, label)
        if resp.get("outcome") != "executed":
            raise RuntimeError("outcome_mismatch", label)
        if submit is not None:
            assert_text_input(resp, "executed", "executed", label)
        else:
            assert_no_text_input(resp, label)
        status_code, saved = rest_raw("status", {"reference": resp["operation_id"]})
        if status_code != 200 or saved.get("outcome") != resp["outcome"]:
            raise RuntimeError("status_mismatch", label, status_code)
        assert_warnings(saved, warnings, label + ":status")
        expected_public = value if exact else "搜索, " + value
        expected_len = 8 if scene == "prefix_buffer" else 4
        if mode == "enter":
            if scene == "prefix_buffer":
                expected_public += "搜索, \n"
                expected_len += 5
            else:
                expected_public += "\n"
                expected_len += 1
        tree = inspection_root(call("inspect", reference=after["id"]))
        if [n.get("value") for n in walk(tree) if n.get("role") == "input"] != [expected_public]:
            raise RuntimeError("public_value", label)
        current = fact(generation, instance)
        assert_physical(current, label, primary_set_text_calls=1, set_selection_calls=0,
                        primary_buffer_len=expected_len,
                        enter_key_calls=int(mode == "enter"),
                        submit_btn_clicks=int(mode == "button"))
        cases.append({"scene": scene, "mode": mode, "http": code,
                      "length": current["primary_buffer_len"], "writes": current["primary_set_text_calls"],
                      "enter": current["enter_key_calls"], "taps": current["submit_btn_clicks"],
                      "selection": current["set_selection_calls"]})
    return {"scene": "decorated_prefix", "checks": cases}


def scene_clear_hint_match():
    global generation, instance
    f = launch_rest("clear_hint_match")
    obs = observe_rest(origin)
    ref = locate_rest(obs, token="TR:editor_hint_match")
    op = text_operation(ref=ref, text="")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 200, "clear_hint_match:clear")
    if resp.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "clear_hint_match:clear")
    assert_warnings(resp, [], "clear_hint_match:clear")
    assert_no_text_input(resp, "clear_hint_match:clear")
    post = assert_ready_observation(resp, "clear_hint_match:clear")
    current = fact(generation, instance)
    assert_physical(current, "clear_hint_match:clear", set_selection_calls=0,
                    primary_set_text_calls=1, primary_buffer_len=0, enter_key_calls=0,
                    submit_btn_clicks=0)
    guard = locate_rest(post, token="TR:editor_hint_nonempty_guard")
    op2 = text_operation(ref=guard, text="其他文本")
    status, resp2 = act_rest(None, post["id"], op2)
    assert_status(status, 200, "clear_hint_match:nonempty")
    if resp2.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "clear_hint_match:nonempty")
    assert_warnings(resp2, [{
        "code": "text_readback_mismatch", "stage": "verify", "reason": "length_changed",
        "expected_len": 4, "actual_len": 5,
    }], "clear_hint_match:nonempty")
    assert_no_text_input(resp2, "clear_hint_match:nonempty")
    assert_ready_observation(resp2, "clear_hint_match:nonempty")
    current = fact(generation, instance)
    assert_physical(current, "clear_hint_match:nonempty", set_selection_calls=0,
                    primary_set_text_calls=1, primary_buffer_len=0)
    return {"case": "clear_hint_match", "clear_executed": True, "nonempty_warning": True}


def scene_clear_hint_unexposed():
    f = launch_rest("clear_hint_unexposed")
    obs = observe_rest(origin)
    ref = locate_rest(obs, token="TR:editor_hint_unexposed")
    op = text_operation(ref=ref, text="")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 200, "clear_hint_unexposed:write_only")
    if resp.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "clear_hint_unexposed:write_only")
    assert_warnings(resp, [{
        "code": "text_readback_mismatch", "stage": "verify", "reason": "cleared_non_empty",
        "expected_len": 0, "actual_len": 4,
    }], "clear_hint_unexposed:write_only")
    assert_no_text_input(resp, "clear_hint_unexposed:write_only")
    assert_ready_observation(resp, "clear_hint_unexposed:write_only")
    current = fact(generation, instance)
    assert_physical(current, "clear_hint_unexposed:write_only", set_selection_calls=0,
                    primary_set_text_calls=1, primary_buffer_len=0, enter_key_calls=0)

    launch_rest("clear_hint_unexposed")
    obs = observe_rest(origin)
    ref = locate_rest(obs, token="TR:editor_hint_unexposed")
    op = text_operation(ref=ref, text="", submit="enter_key")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 200, "clear_hint_unexposed:auto")
    if resp.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "clear_hint_unexposed:auto")
    assert_text_input(resp, "executed", "executed", "clear_hint_unexposed:auto")
    assert_warnings(resp, [{
        "code": "text_readback_mismatch", "stage": "verify", "reason": "cleared_non_empty",
        "expected_len": 0, "actual_len": 4,
    }], "clear_hint_unexposed:auto")
    assert_ready_observation(resp, "clear_hint_unexposed:auto")
    assert_recovery_omitted(resp, "clear_hint_unexposed:auto")
    current = fact(generation, instance)
    assert_physical(current, "clear_hint_unexposed:auto", set_selection_calls=0,
                    primary_set_text_calls=1, primary_buffer_len=1, enter_key_calls=1)
    return {"case": "clear_hint_unexposed", "write_only_warning": True, "auto_executed_with_warning": True}


def scene_clear_null_id_churn():
    f = launch_rest("clear_null_id_churn")
    obs = observe_rest(origin)
    ref = locate_rest(obs, token="TR:editor_null_churn")
    op = text_operation(ref=ref, text="")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 200, "clear_null_id_churn")
    if resp.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "clear_null_id_churn")
    assert_warnings(resp, [], "clear_null_id_churn")
    assert_no_text_input(resp, "clear_null_id_churn")
    assert_ready_observation(resp, "clear_null_id_churn")
    current = fact(generation, instance)
    assert_physical(current, "clear_null_id_churn", set_selection_calls=0,
                    primary_set_text_calls=1, primary_buffer_len=0)
    if current.get("id_churn_count", 0) < 1:
        raise RuntimeError("id_churn_missing")
    return {"case": "clear_null_id_churn", "id_churn": True}


def scene_clear_auto_blur():
    launch_rest("clear_auto_blur")
    obs = observe_rest(origin)
    ref = locate_rest(obs, token="TR:editor_auto_blur")
    op = text_operation(ref=ref, text="")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 200, "clear_auto_blur:write_only")
    if resp.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "clear_auto_blur:write_only")
    assert_warnings(resp, [], "clear_auto_blur:write_only")
    assert_no_text_input(resp, "clear_auto_blur:write_only")
    assert_ready_observation(resp, "clear_auto_blur:write_only")
    current = fact(generation, instance)
    assert_physical(current, "clear_auto_blur:write_only", set_selection_calls=0,
                    primary_set_text_calls=1, primary_buffer_len=0,
                    primary_focused=False, enter_key_calls=0)

    launch_rest("clear_auto_blur")
    obs = observe_rest(origin)
    ref = locate_rest(obs, token="TR:editor_auto_blur")
    op = text_operation(ref=ref, text="", submit="enter_key")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 409, "clear_auto_blur:auto")
    assert_error_shape(resp, "partial", "text_submit_not_executed", "submit",
                       "submit_target_unconfirmed", "clear_auto_blur:auto")
    assert_text_input(resp, "executed", "not_executed", "clear_auto_blur:auto")
    assert_warnings(resp, [], "clear_auto_blur:auto")
    assert_ready_observation(resp, "clear_auto_blur:auto")
    assert_recovery_omitted(resp, "clear_auto_blur:auto")
    assert_partial_replay_status(act_rest, resp.get("operation_id"), obs["id"], op, "clear_auto_blur:auto")
    current = fact(generation, instance)
    assert_physical(current, "clear_auto_blur:auto", set_selection_calls=0,
                    primary_set_text_calls=1, primary_buffer_len=0,
                    primary_focused=False, enter_key_calls=0)
    return {"case": "clear_auto_blur", "write_only_executed": True, "auto_partial": True}


def scene_dual_focus_ref_and_submit():
    f = launch_rest("dual_focus_ref_and_submit")
    obs = observe_rest(origin)
    primary = locate_rest(obs, token="TR:editor_primary")
    ghost = locate_rest(obs, token="TR:editor_ghost")
    op = text_operation(ref=primary, text="title")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 200, "dual_focus:ref")
    if resp.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "dual_focus:ref")
    assert_warnings(resp, [{
        "code": "text_focus_conflict", "stage": "focus",
        "reason": "multiple_focused_editors", "refs": [ghost],
    }], "dual_focus:ref")
    assert_no_text_input(resp, "dual_focus:ref")
    assert_ready_observation(resp, "dual_focus:ref")
    current = fact(generation, instance)
    assert_physical(current, "dual_focus:ref", set_selection_calls=0,
                    primary_set_text_calls=1, ghost_set_text_calls=0,
                    enter_key_calls=0, submit_btn_clicks=0)

    launch_rest("dual_focus_ref_and_submit")
    obs = observe_rest(origin)
    primary = locate_rest(obs, token="TR:editor_primary")
    ghost = locate_rest(obs, token="TR:editor_ghost")
    op = text_operation(ref=primary, text="title2", submit="enter_key")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 409, "dual_focus:auto_enter")
    assert_error_shape(resp, "partial", "text_submit_not_executed", "submit",
                       "submit_context_unconfirmed", "dual_focus:auto_enter")
    assert_text_input(resp, "executed", "not_executed", "dual_focus:auto_enter")
    assert_warnings(resp, [{
        "code": "text_focus_conflict", "stage": "focus",
        "reason": "multiple_focused_editors", "refs": [ghost],
    }], "dual_focus:auto_enter")
    assert_ready_observation(resp, "dual_focus:auto_enter")
    assert_recovery_omitted(resp, "dual_focus:auto_enter")
    assert_partial_replay_status(act_rest, resp.get("operation_id"), obs["id"], op, "dual_focus:auto_enter")
    current = fact(generation, instance)
    assert_physical(current, "dual_focus:auto_enter", set_selection_calls=0,
                    primary_set_text_calls=1, ghost_set_text_calls=0,
                    enter_key_calls=0, submit_btn_clicks=0)

    launch_rest("dual_focus_ref_and_submit")
    obs = observe_rest(origin)
    primary = locate_rest(obs, token="TR:editor_primary")
    ghost = locate_rest(obs, token="TR:editor_ghost")
    submit_ref = locate_rest(obs, token="TR:btn_submit")
    op = text_operation(ref=primary, text="title3", submit=submit_ref)
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 200, "dual_focus:auto_submit_ref")
    if resp.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "dual_focus:auto_submit_ref")
    assert_text_input(resp, "executed", "executed", "dual_focus:auto_submit_ref")
    assert_warnings(resp, [{
        "code": "text_focus_conflict", "stage": "focus",
        "reason": "multiple_focused_editors", "refs": [ghost],
    }], "dual_focus:auto_submit_ref")
    assert_ready_observation(resp, "dual_focus:auto_submit_ref")
    current = fact(generation, instance)
    assert_physical(current, "dual_focus:auto_submit_ref", set_selection_calls=0,
                    primary_set_text_calls=1, ghost_set_text_calls=0,
                    enter_key_calls=0, submit_btn_clicks=1)
    return {"case": "dual_focus_ref_and_submit", "ref_warning": True, "enter_partial": True,
            "submit_ref_executed": True}


def scene_dual_focus_coord_delayed():
    f = launch_rest("dual_focus_coord_delayed")
    obs = observe_rest(origin)
    primary = locate_rest(obs, token="TR:editor_primary")
    ghost = locate_rest(obs, token="TR:editor_ghost")
    bounds = inspect_bounds(lambda tool, args: rest_invoke(tool, args), obs["id"], primary)
    coord = ((bounds[0] + bounds[2]) // 2, (bounds[1] + bounds[3]) // 2)
    op = text_operation(coord=coord, text="delayed")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 200, "dual_focus_coord")
    if resp.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "dual_focus_coord")
    assert_warnings(resp, [{
        "code": "text_focus_conflict", "stage": "focus",
        "reason": "multiple_focused_editors", "refs": [ghost],
    }], "dual_focus_coord")
    assert_no_text_input(resp, "dual_focus_coord")
    assert_ready_observation(resp, "dual_focus_coord")
    current = fact(generation, instance)
    assert_physical(current, "dual_focus_coord", set_selection_calls=0,
                    primary_focus_taps=1, primary_set_text_calls=1,
                    ghost_set_text_calls=0)
    return {"case": "dual_focus_coord_delayed", "delayed_focus": True}


def scene_richtext_normalize():
    f = launch_rest("richtext_normalize")
    obs = observe_rest(origin)
    ws = locate_rest(obs, token="TR:editor_ws")
    trunc = locate_rest(obs, token="TR:editor_trunc")
    keep = locate_rest(obs, token="TR:editor_keep_nl")
    op1 = text_operation(ref=ws, text="a\nb")
    status, resp1 = act_rest(None, obs["id"], op1)
    assert_status(status, 200, "richtext:ws_write")
    if resp1.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "richtext:ws_write")
    assert_warnings(resp1, [{
        "code": "text_readback_mismatch", "stage": "verify",
        "reason": "whitespace_normalized", "expected_len": 3, "actual_len": 3,
    }], "richtext:ws_write")
    assert_no_text_input(resp1, "richtext:ws_write")
    post1 = assert_ready_observation(resp1, "richtext:ws_write")
    current = fact(generation, instance)
    assert_physical(current, "richtext:ws_write", set_selection_calls=0)

    ws2 = locate_rest(post1, token="TR:editor_ws")
    op2 = text_operation(ref=ws2, text="c\nd", submit="enter_key")
    status, resp2 = act_rest(None, post1["id"], op2)
    assert_status(status, 200, "richtext:ws_enter")
    if resp2.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "richtext:ws_enter")
    assert_text_input(resp2, "executed", "executed", "richtext:ws_enter")
    assert_warnings(resp2, [{
        "code": "text_readback_mismatch", "stage": "verify",
        "reason": "whitespace_normalized", "expected_len": 3, "actual_len": 3,
    }], "richtext:ws_enter")
    post2 = assert_ready_observation(resp2, "richtext:ws_enter")
    assert_recovery_omitted(resp2, "richtext:ws_enter")
    current = fact(generation, instance)
    assert_physical(current, "richtext:ws_enter", set_selection_calls=0, enter_key_calls=1, submit_btn_clicks=0)

    trunc_ref = locate_rest(post2, token="TR:editor_trunc")
    submit_btn = locate_rest(post2, token="TR:btn_submit")
    op3 = text_operation(ref=trunc_ref, text="1234567", submit=submit_btn)
    status, resp3 = act_rest(None, post2["id"], op3)
    assert_status(status, 200, "richtext:trunc_button")
    if resp3.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "richtext:trunc_button")
    assert_text_input(resp3, "executed", "executed", "richtext:trunc_button")
    assert_warnings(resp3, [{
        "code": "text_readback_mismatch", "stage": "verify",
        "reason": "length_changed", "expected_len": 7, "actual_len": 5,
    }], "richtext:trunc_button")
    post3 = assert_ready_observation(resp3, "richtext:trunc_button")
    current = fact(generation, instance)
    assert_physical(current, "richtext:trunc_button", set_selection_calls=0, enter_key_calls=1, submit_btn_clicks=1)

    keep_ref = locate_rest(post3, token="TR:editor_keep_nl")
    op4 = text_operation(ref=keep_ref, text="")
    status, resp4 = act_rest(None, post3["id"], op4)
    assert_status(status, 200, "richtext:keep_nl")
    if resp4.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "richtext:keep_nl")
    assert_warnings(resp4, [{
        "code": "text_readback_mismatch", "stage": "verify",
        "reason": "cleared_non_empty", "expected_len": 0, "actual_len": 1,
    }], "richtext:keep_nl")
    assert_no_text_input(resp4, "richtext:keep_nl")
    assert_ready_observation(resp4, "richtext:keep_nl")
    current = fact(generation, instance)
    assert_physical(current, "richtext:keep_nl", set_selection_calls=0, enter_key_calls=1, submit_btn_clicks=1)
    return {"case": "richtext_normalize", "white_space": True, "truncated": True,
            "keep_newline": True, "enter_executed": True, "button_executed": True}


def scene_write_rejected_false():
    checks = []
    # Retired auto_submit / submit_ref must return 422 invalid_request and preserve O.
    launch_rest("write_rejected_false")
    obs = observe_rest(origin)
    ref = locate_rest(obs, token="TR:editor_reject")
    for bad_key, bad_val in (("auto_submit", True), ("submit_ref", "enter_key")):
        bad_op = {"kind": "text", "target": {"ref": ref}, "text": "x", bad_key: bad_val}
        code, resp = act_rest(None, obs["id"], bad_op)
        assert_status(code, 422, f"retired:{bad_key}")
        if (resp.get("error") or {}).get("code") != "invalid_request":
            raise RuntimeError("retired_error_code", bad_key, (resp.get("error") or {}).get("code"))
        assert_no_observation(resp, f"retired:{bad_key}")
    # Confirm O is still usable after 422 rejections.
    valid_op = text_operation(ref=ref, text="new")
    status, resp = act_rest(None, obs["id"], valid_op)
    assert_status(status, 409, "rejected_false:after_retired_422")
    assert_error_shape(resp, "uncertain", "text_result_uncertain", "write", "write_rejected",
                       "rejected_false:after_retired_422")
    assert_ready_observation(resp, "rejected_false:after_retired_422")

    for token, calls_key, len_key in (
        ("TR:editor_reject", "primary_set_text_calls", "primary_buffer_len"),
        ("TR:editor_reject_empty", "reject_empty_set_text_calls", "reject_empty_buffer_len"),
    ):
        for text_val in ("new", ""):
            for mode in ("write", "enter", "button"):
                label = f"{token}:{mode}:{'empty' if text_val == '' else 'nonempty'}"
                launch_rest("write_rejected_false")
                obs = observe_rest(origin)
                field = locate_rest(obs, token=token)
                submit = None
                if mode == "enter":
                    submit = "enter_key"
                elif mode == "button":
                    submit = locate_rest(obs, token="TR:btn_submit")
                op = text_operation(ref=field, text=text_val, submit=submit)
                status, resp = act_rest(None, obs["id"], op)
                assert_status(status, 409, label)
                _, details = assert_error_shape(
                    resp, "uncertain", "text_result_uncertain", "write", "write_rejected", label)
                if details.get("candidate_count") != 1:
                    raise RuntimeError("candidate_count_mismatch", label, details.get("candidate_count"))
                disp = details.get("dispatch") or {}
                if disp.get("write") != "dispatched" or disp.get("submit") != "not_attempted":
                    raise RuntimeError("dispatch_mismatch", label, disp)
                post = assert_ready_observation(resp, label)
                if post.get("id") == obs.get("id"):
                    raise RuntimeError("reused_old_observation", label)
                assert_recovery_omitted(resp, label)
                assert_warnings(resp, [], label)
                if submit is None:
                    assert_no_text_input(resp, label)
                else:
                    assert_text_input(resp, "uncertain", "not_executed", label)
                assert_focus_delivery_replay_status(resp["operation_id"], obs["id"], op, label)
                current = fact(generation, instance)
                assert_physical(current, label, set_selection_calls=0,
                                enter_key_calls=0, submit_btn_clicks=0,
                                **{calls_key: 1, len_key: 4})
                checks.append(label)
    return {"case": "write_rejected_false", "retired_422_preserved_o": True, "checks": len(checks)}


def scene_fake_box_jump():
    f = launch_rest("fake_box_jump")
    obs = observe_rest(origin)
    fake = locate_rest(obs, token="TR:fake_input_btn")
    op_ref = text_operation(ref=fake, text="Hello world.")
    status, resp = act_rest(None, obs["id"], op_ref)
    assert_status(status, 422, "fake_box:ref")
    assert_error_shape(resp, "not_executed", "text_target_uncertain", "target",
                       "target_not_editable", "fake_box:ref",
                       dispatch={"focus": "not_attempted", "write": "not_attempted", "submit": "not_attempted"})
    assert_warnings(resp, [], "fake_box:ref")
    assert_no_observation(resp, "fake_box:ref")
    current = fact(generation, instance)
    assert_physical(current, "fake_box:ref", set_selection_calls=0,
                    primary_set_text_calls=0, ghost_set_text_calls=0,
                    enter_key_calls=0, submit_btn_clicks=0, non_editable_clicks=0,
                    fake_btn_clicks=0, target_activity_launched=False, target_set_text_calls=0)

    bounds = inspect_bounds(lambda tool, args: rest_invoke(tool, args), obs["id"], fake)
    coord = ((bounds[0] + bounds[2]) // 2, (bounds[1] + bounds[3]) // 2)
    op = text_operation(coord=coord, text="Hello world.")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 409, "fake_box:coord")
    assert_error_shape(resp, "uncertain", "text_target_uncertain", "focus", "focus_unconfirmed",
                       "fake_box:coord",
                       dispatch={"focus": "dispatched", "write": "not_attempted", "submit": "not_attempted"})
    post = assert_ready_observation(resp, "fake_box:coord")
    assert_recovery_omitted(resp, "fake_box:coord")
    assert_no_text_input(resp, "fake_box:coord")
    if post.get("id") == obs.get("id"):
        raise RuntimeError("fake_box:reused_old_observation")
    target_ref = locate_rest(post, token="TR:target_real_editor")
    for _ in range(20):
        current = fact(generation, instance)
        if current.get("target_activity_launched") is True:
            break
        time.sleep(0.1)
    assert_physical(current, "fake_box:coord", set_selection_calls=0,
                    fake_btn_clicks=1, target_activity_launched=True,
                    target_set_text_calls=0, target_resumed=True)
    p_id = resp.get("operation_id")
    assert_focus_delivery_replay_status(p_id, obs["id"], op, "fake_box:coord")

    op4 = text_operation(ref=target_ref, text="Hello world.")
    status, resp4 = act_rest(None, post["id"], op4)
    assert_status(status, 200, "fake_box:write")
    if resp4.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "fake_box:write")
    assert_warnings(resp4, [], "fake_box:write")
    assert_no_text_input(resp4, "fake_box:write")
    post2 = assert_ready_observation(resp4, "fake_box:write")
    current = fact(generation, instance)
    assert_physical(current, "fake_box:write", set_selection_calls=0,
                    target_set_text_calls=1, target_buffer_len=12, enter_key_calls=0)

    target_ref2 = locate_rest(post2, token="TR:target_real_editor")
    op5 = text_operation(ref=target_ref2, text="")
    status, resp5 = act_rest(None, post2["id"], op5)
    assert_status(status, 200, "fake_box:clear")
    if resp5.get("outcome") != "executed":
        raise RuntimeError("outcome_mismatch", "fake_box:clear")
    assert_warnings(resp5, [], "fake_box:clear")
    assert_no_text_input(resp5, "fake_box:clear")
    assert_ready_observation(resp5, "fake_box:clear")
    current = fact(generation, instance)
    assert_physical(current, "fake_box:clear", set_selection_calls=0,
                    target_buffer_len=0, enter_key_calls=0)
    return {"case": "fake_box_jump", "static_rejected": True, "focus_delivered": True,
            "target_written": True, "target_cleared": True}


def scene_boundary_non_editable_and_password():
    f = launch_rest("boundary_non_editable_and_password")
    obs = observe_rest(origin)
    password = locate_rest(obs, role="input", protected=True)
    op = text_operation(ref=password, text="1234")
    status, resp = act_rest(None, obs["id"], op)
    assert_status(status, 422, "boundary:password")
    err, details = assert_error_shape(resp, "not_executed", "text_target_uncertain", "target",
                                     "target_protected", "boundary:password")
    if "candidates" in details:
        raise RuntimeError("boundary:password_candidates")
    assert_warnings(resp, [], "boundary:password")
    assert_no_observation(resp, "boundary:password")
    current = fact(generation, instance)
    assert_physical(current, "boundary:password", set_selection_calls=0,
                    primary_set_text_calls=0, ghost_set_text_calls=0, submit_btn_clicks=0,
                    fake_btn_clicks=0, non_editable_clicks=0, enter_key_calls=0,
                    target_set_text_calls=0)

    pad = locate_rest(obs, token="TR:non_editable_pad")
    bounds = inspect_bounds(lambda tool, args: rest_invoke(tool, args), obs["id"], pad)
    coord = ((bounds[0] + bounds[2]) // 2, (bounds[1] + bounds[3]) // 2)
    op2 = text_operation(coord=coord, text="abc")
    status, resp2 = act_rest(None, obs["id"], op2)
    assert_status(status, 409, "boundary:pad")
    assert_error_shape(resp2, "uncertain", "text_target_uncertain", "focus", "focus_unconfirmed",
                       "boundary:pad",
                       dispatch={"focus": "dispatched", "write": "not_attempted", "submit": "not_attempted"})
    assert_ready_observation(resp2, "boundary:pad")
    assert_recovery_omitted(resp2, "boundary:pad")
    assert_no_text_input(resp2, "boundary:pad")
    current = fact(generation, instance)
    assert_physical(current, "boundary:pad", set_selection_calls=0,
                    non_editable_clicks=1, primary_set_text_calls=0)
    return {"case": "boundary_non_editable_and_password", "protected_rejected": True,
            "pad_focus_delivered": True}


def parse_text_facts(text):
    lines = text.splitlines()
    if not lines or not lines[0].startswith("result v4 "):
        raise RuntimeError("text_header_invalid")
    header = lines[0]
    tokens = header.split()
    fields = {}
    for token in tokens[2:]:
        if "=" in token:
            key, value = token.split("=", 1)
            fields[key] = value
    outcome = fields.get("outcome")
    if outcome is None:
        outcome = "executed" if header.startswith("result v4 ok") else None
    op_id = fields.get("op")
    error_code = None
    details = {}
    details_present = False
    text_input = None
    warnings = []
    obs_present = False
    recovery = None
    for line in lines[1:]:
        if line.startswith("error "):
            parts = line.split()
            if len(parts) >= 2:
                error_code = parts[1]
        elif line.startswith("error.details="):
            details_present = True
            details = json.loads(line[len("error.details="):])
        elif line.startswith("text_input "):
            if text_input is not None:
                raise RuntimeError("text_duplicate_text_input")
            text_input = {}
            for token in line.split()[1:]:
                key, value = token.split("=", 1)
                text_input[key] = value
            if set(text_input.keys()) != {"write", "submit"}:
                raise RuntimeError("text_text_input_shape")
        elif line.startswith("warning "):
            w = {}
            last = None
            for token in line.split()[1:]:
                key, value = token.split("=", 1)
                if key == "expected_len" or key == "actual_len":
                    if value.startswith("0") and len(value) > 1:
                        raise RuntimeError("text_warning_length")
                    w[key] = int(value)
                elif key == "refs":
                    w[key] = value.split(",")
                else:
                    w[key] = value
                last = key
            warnings.append(w)
        elif line.startswith("obs "):
            obs_present = True
        elif line.startswith("recovery "):
            raw = {}
            for token in line.split()[1:]:
                key, value = token.split("=", 1)
                raw[key] = value
            reference = raw.get("ref", "")
            if reference.startswith("P") or reference.startswith("O"):
                reference = reference[0]
            recovery = {
                "entry": raw.get("entry"),
                "reference": reference,
                "input_state": raw.get("input"),
            }
            if raw.get("cause"):
                recovery["cause"] = raw["cause"]
        elif line.startswith("json v1 path=\"/warnings\"") or line.startswith("json v1 path=\"/text_input\""):
            raise RuntimeError("text_unexpected_fallback")
    if details_present and ("stage" not in details or "reason" not in details):
        raise RuntimeError("text_error_details_missing")
    return {
        "outcome": outcome,
        "operation_id": op_id,
        "error_code": error_code,
        "stage": details.get("stage") if details_present else None,
        "reason": details.get("reason") if details_present else None,
        "dispatch": details.get("dispatch") if details_present else None,
        "text_input": text_input,
        "warnings": warnings,
        "observation": obs_present,
        "recovery": recovery,
    }


def structured_facts(result):
    error = result.get("error") or {}
    details = error.get("details") or {}
    return {
        "outcome": result.get("outcome"),
        "operation_id": result.get("operation_id"),
        "error_code": error.get("code"),
        "stage": details.get("stage"),
        "reason": details.get("reason"),
        "dispatch": details.get("dispatch"),
        "text_input": result.get("text_input"),
        "warnings": result.get("warnings") or [],
        "observation": bool(result.get("observation")),
        "recovery": result.get("recovery"),
    }


def signature(facts):
    recovery = facts.get("recovery")
    rec_sig = None
    if recovery:
        rec_sig = (recovery.get("entry"), recovery.get("input_state"))
    return (
        facts.get("outcome"), facts.get("error_code"), facts.get("stage"),
        facts.get("reason"), facts.get("text_input"), facts.get("warnings"),
        bool(facts.get("observation")), rec_sig,
    )


def mcp_mode_facts(raw, mode):
    structured = raw.get("structuredContent")
    texts = [item.get("text", "") for item in raw.get("content", []) if item.get("type") == "text"]
    fact_result = None
    if mode in ("structured", "both"):
        if not isinstance(structured, dict):
            raise RuntimeError("mcp_structured_missing")
        fact_result = structured_facts(structured)
    if mode in ("text", "both"):
        if len(texts) != 1:
            raise RuntimeError("mcp_text_missing")
        parsed = parse_text_facts(texts[0])
        if mode == "text":
            if structured is not None:
                raise RuntimeError("mcp_text_mode_structured_present")
            fact_result = parsed
        else:
            if not isinstance(structured, dict):
                raise RuntimeError("mcp_both_structured_missing")
            sf = structured_facts(structured)
            if signature(sf) != signature(parsed):
                raise RuntimeError("mcp_both_mode_mismatch")
    return fact_result


def mcp_warning_line_check(text, expected_line):
    lines = text.splitlines()
    warnings = [line for line in lines if line.startswith("warning ")]
    if warnings != [expected_line]:
        raise RuntimeError("mcp_warning_line_mismatch")
    if any(line.startswith("json v1 path=\"/warnings\"") for line in lines):
        raise RuntimeError("mcp_warning_fallback")
    if any("selection_restore" in line for line in lines):
        raise RuntimeError("mcp_selection_restore_present")


def scene_mcp_modes_parity():
    start = mcp_structured("start", {})
    if (start.get("session") or {}).get("mode") != "virtual":
        raise RuntimeError("mcp_session_mode")
    mcp_origin = start.get("operation_id")
    mcp_display = ((start.get("observation") or {}).get("screen") or {}).get("display_id")
    if not mcp_origin or mcp_display is None:
        raise RuntimeError("mcp_start_missing")
    verified = 0
    try:
        for mode in ("text", "structured", "both"):
            launch_mcp("dual_focus_ref_and_submit", mcp_origin, mcp_display)
            obs = observe_mcp(mcp_origin, mcp_display)
            primary = locate_mcp(obs, token="TR:editor_primary")
            ghost = locate_mcp(obs, token="TR:editor_ghost")
            op = text_operation(ref=primary, text="title")
            raw = mcp_result("act", {"reference": obs["id"], **op}, mode)
            facts = mcp_mode_facts(raw, mode)
            if facts["outcome"] != "executed" or facts["error_code"] is not None:
                raise RuntimeError("mcp_focus_ref_outcome")
            expected_warnings = [{
                "code": "text_focus_conflict", "stage": "focus",
                "reason": "multiple_focused_editors", "refs": [ghost],
            }]
            if facts["warnings"] != expected_warnings:
                raise RuntimeError("mcp_focus_ref_warnings")
            if facts["text_input"] is not None or not facts["observation"]:
                raise RuntimeError("mcp_focus_ref_shape")
            if mode in ("text", "both"):
                text = [c.get("text", "") for c in raw.get("content", []) if c.get("type") == "text"][0]
                mcp_warning_line_check(
                    text,
                    f"warning code=text_focus_conflict stage=focus reason=multiple_focused_editors refs={ghost}")
            verified += 1

            launch_mcp("dual_focus_ref_and_submit", mcp_origin, mcp_display)
            obs = observe_mcp(mcp_origin, mcp_display)
            primary = locate_mcp(obs, token="TR:editor_primary")
            ghost = locate_mcp(obs, token="TR:editor_ghost")
            op = text_operation(ref=primary, text="title2", submit="enter_key")
            raw = mcp_result("act", {"reference": obs["id"], **op}, mode)
            facts = mcp_mode_facts(raw, mode)
            if facts["outcome"] != "partial" or facts["error_code"] != "text_submit_not_executed":
                raise RuntimeError("mcp_focus_partial_shape")
            if facts["stage"] != "submit" or facts["reason"] != "submit_context_unconfirmed":
                raise RuntimeError("mcp_focus_partial_details")
            if facts["text_input"] != {"write": "executed", "submit": "not_executed"}:
                raise RuntimeError("mcp_focus_partial_text_input")
            partial_warnings = [{
                "code": "text_focus_conflict", "stage": "focus",
                "reason": "multiple_focused_editors", "refs": [ghost],
            }]
            if facts["warnings"] != partial_warnings or not facts["observation"] or facts["recovery"]:
                raise RuntimeError("mcp_focus_partial_warnings_or_obs")
            p_id = facts["operation_id"]
            status_raw = mcp_result("status", {"reference": p_id}, mode)
            status_facts = mcp_mode_facts(status_raw, mode)
            if status_facts["observation"] or not status_facts["recovery"]:
                raise RuntimeError("mcp_focus_status_shape")
            rec = status_facts["recovery"]
            if rec.get("entry") != "observe" or rec.get("input_state") != "retired":
                raise RuntimeError("mcp_focus_status_recovery")
            if rec.get("reference") != "P":
                raise RuntimeError("mcp_focus_status_reference")
            if mode in ("text", "both"):
                text = [c.get("text", "") for c in raw.get("content", []) if c.get("type") == "text"][0]
                if "recovery entry=" in text:
                    raise RuntimeError("mcp_focus_first_recovery_present")
                if "obs " not in text:
                    raise RuntimeError("mcp_focus_first_observation_missing")
                mcp_warning_line_check(
                    text,
                    f"warning code=text_focus_conflict stage=focus reason=multiple_focused_editors refs={ghost}")
            verified += 1

            launch_mcp("richtext_normalize", mcp_origin, mcp_display)
            obs = observe_mcp(mcp_origin, mcp_display)
            ws = locate_mcp(obs, token="TR:editor_ws")
            op = text_operation(ref=ws, text="a\nb")
            raw = mcp_result("act", {"reference": obs["id"], **op}, mode)
            facts = mcp_mode_facts(raw, mode)
            expected = [{
                "code": "text_readback_mismatch", "stage": "verify",
                "reason": "whitespace_normalized", "expected_len": 3, "actual_len": 3,
            }]
            if facts["outcome"] != "executed" or facts["warnings"] != expected or facts["text_input"] is not None:
                raise RuntimeError("mcp_richtext_shape")
            if mode in ("text", "both"):
                text = [c.get("text", "") for c in raw.get("content", []) if c.get("type") == "text"][0]
                mcp_warning_line_check(
                    text,
                    "warning code=text_readback_mismatch stage=verify reason=whitespace_normalized expected_len=3 actual_len=3")
            verified += 1

            launch_mcp("fake_box_jump", mcp_origin, mcp_display)
            obs = observe_mcp(mcp_origin, mcp_display)
            fake = locate_mcp(obs, token="TR:fake_input_btn")
            inspect = mcp_structured("inspect", {"reference": obs["id"], "ref": fake})
            bounds = inspection_root(inspect).get("bounds")
            if not isinstance(bounds, list) or len(bounds) != 4:
                raise RuntimeError("mcp_inspect_bounds")
            coord = ((bounds[0] + bounds[2]) // 2, (bounds[1] + bounds[3]) // 2)
            op = text_operation(coord=coord, text="Hello world.")
            raw = mcp_result("act", {"reference": obs["id"], **op}, mode)
            facts = mcp_mode_facts(raw, mode)
            if (facts["outcome"] != "uncertain" or facts["error_code"] != "text_target_uncertain"
                    or facts["stage"] != "focus" or facts["reason"] != "focus_unconfirmed"):
                raise RuntimeError("mcp_focus_unconfirmed_shape")
            if not facts["observation"] or facts["recovery"]:
                raise RuntimeError("mcp_focus_unconfirmed_delivery")
            p_id = facts["operation_id"]
            status_raw = mcp_result("status", {"reference": p_id}, mode)
            status_facts = mcp_mode_facts(status_raw, mode)
            if status_facts["observation"] or not status_facts["recovery"]:
                raise RuntimeError("mcp_focus_unconfirmed_status")
            if (status_facts["recovery"] or {}).get("entry") != "observe" or \
                    (status_facts["recovery"] or {}).get("input_state") != "retired":
                raise RuntimeError("mcp_focus_unconfirmed_recovery")
            if mode in ("text", "both"):
                text = [c.get("text", "") for c in raw.get("content", []) if c.get("type") == "text"][0]
                if "recovery entry=" in text or "obs " not in text:
                    raise RuntimeError("mcp_focus_unconfirmed_text")
                status_text = [c.get("text", "") for c in status_raw.get("content", []) if c.get("type") == "text"][0]
                if "obs " in status_text or "recovery entry=observe" not in status_text:
                    raise RuntimeError("mcp_focus_unconfirmed_status_text")
            verified += 1
    finally:
        mcp_structured("end", {"reference": mcp_origin})
    return {"case": "mcp_modes_parity", "verified": verified}


def main():
    global origin, display, TOKEN
    if sys.argv[1:] not in ([], ["--decorated-prefix"]):
        raise SystemExit("usage: text_redesign_cases.py [--decorated-prefix]")
    prefix_only = bool(sys.argv[1:])
    forwards = adb("forward", "--list").splitlines()
    if (f"{SERIAL} tcp:{SERVICE_PORT} tcp:18880" not in forwards or
            f"{SERIAL} tcp:{MCP_PORT} tcp:18882" not in forwards):
        raise RuntimeError("forward")
    TOKEN = _token()
    if call("status").get("can_start") is not True:
        raise RuntimeError("busy")
    start = call("start")
    origin = start["operation_id"]
    results = []
    try:
        if start.get("session", {}).get("mode") != "virtual":
            raise RuntimeError("session_mode")
        display = start["observation"]["screen"]["display_id"]
        runners = (scene_decorated_prefix,) if prefix_only else (
            scene_clear_hint_match, scene_clear_hint_unexposed,
            scene_clear_null_id_churn, scene_clear_auto_blur,
            scene_dual_focus_ref_and_submit, scene_dual_focus_coord_delayed,
            scene_richtext_normalize, scene_write_rejected_false,
            scene_fake_box_jump, scene_boundary_non_editable_and_password,
            scene_decorated_prefix,
        )
        for runner in runners:
            results.append(runner())
        call("end", reference=origin)
        origin = None
        if not prefix_only:
            results.append(scene_mcp_modes_parity())
        print(json.dumps({"pass": True, "count": len(results), "cases": results}, ensure_ascii=False))
    finally:
        if origin:
            try:
                call("end", reference=origin)
            except Exception:
                pass
        adb("shell", "am", "force-stop", PKG)


if __name__ == "__main__":
    main()
