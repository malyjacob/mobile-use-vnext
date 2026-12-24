"""Physical scroll trajectory probe driver.

Runs the full com.mobileuse.probe scroll trajectory matrix (HTTP + HTTP MCP)
and asserts proposal §8.2.2 physical and protocol invariants. Output contains
only redacted numeric/boolean/enum fixture facts (no raw coordinates, refs,
node text, or tokens).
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

VERSIONS = json.loads((Path(__file__).resolve().parents[2] / "release/versions.json").read_text(encoding="utf-8"))
SERIAL = os.environ["PROBE_SERIAL"]
TOKEN = os.environ.pop("MU_LAYERS_TEMP", "") or os.environ.get("MOBILE_USE_TEST_TOKEN_ONEPLUS", "")
if not TOKEN:
    raise RuntimeError("missing_token")
PKG = "com.mobileuse.probe"

SCENES = [
    "feed_a", "feed_b", "dense", "dense_point",
    "amount_960", "amount_961",
    "wheel", "wheel_edge",
    "nested", "unknown", "risk_swap",
    "reselect", "new_cover",
    "drawer", "window_point", "window_pass",
]
AMOUNT_TIERS = ("step", "half", "page", "full")
AMOUNT_EXPECT = {
    "amount_960": {"step": 240, "half": 480, "page": 959, "full": 959},
    "amount_961": {"step": 240, "half": 480, "page": 960, "full": 960},
}
DYNAMIC_SCENES = {"risk_swap", "reselect", "new_cover"}
REJECT_STATIC = {"wheel_edge", "drawer", "window_point"}
REJECT_DYNAMIC = {"risk_swap", "new_cover"}
LONG_LIST_OBSERVED = {"feed_a", "feed_b", "dense", "dense_point", "nested", "unknown", "reselect", "window_pass"}

origin = None
display = None
generation = 1
instance = 0


def adb(*args):
    return subprocess.check_output(["adb", "-s", SERIAL, *args], timeout=15).decode("utf-8", errors="replace")


def rest(tool, **data):
    headers = {
        "Authorization": "Bearer " + TOKEN,
        "X-Mobile-Use-Contract": str(VERSIONS["contract_version"]),
        "Content-Type": "application/json",
    }
    if tool != "status":
        headers["X-Mobile-Use-Operation"] = "Pprobe" + uuid.uuid4().hex
    req = urllib.request.Request("http://127.0.0.1:18881/api/" + tool, json.dumps(data).encode("utf-8"), headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            return json.load(resp)
    except urllib.error.HTTPError as err:
        return json.load(err)


def call(tool, **data):
    resp = rest(tool, **data)
    if resp.get("error") and tool != "act":
        raise RuntimeError(tool, resp["error"].get("code"))
    return resp


def mcp_call(tool, **data):
    headers = {
        "Authorization": "Bearer " + TOKEN,
        "MCP-Protocol-Version": "2026-07-28",
        "Mcp-Method": "tools/call",
        "Mcp-Name": tool,
        "X-Mobile-Use-Result-Mode": "structured",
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
            "arguments": data,
        },
    }
    req = urllib.request.Request("http://127.0.0.1:18883/mcp", json.dumps(body).encode("utf-8"), headers=headers)
    try:
        with urllib.request.urlopen(req, timeout=60) as resp:
            raw = resp.read().decode("utf-8")
            if resp.headers.get_content_type() == "text/event-stream":
                raw = next(line[5:] for line in raw.splitlines() if line.startswith("data:") and "result" in line)
            outer = json.loads(raw)
    except urllib.error.HTTPError as err:
        raw = err.read().decode("utf-8")
        try:
            outer = json.loads(raw)
        except json.JSONDecodeError:
            raise RuntimeError("mcp_http", err.code)
    if outer.get("error"):
        raise RuntimeError("mcp", outer["error"].get("code"))
    res = outer.get("result", {})
    if res.get("isError"):
        return res.get("structuredContent") or {"error": {"code": "mcp_tool_error"}}
    return res.get("structuredContent", res)


def fact(inst, gen, advance=False):
    args = [
        "shell", "am", "broadcast",
        "-a", PKG + ".TRAJECTORY", "-p", PKG,
        "--ei", "instance", str(inst),
        "--ei", "generation", str(gen),
    ]
    if advance:
        args += ["--ez", "advance", "true"]
    out = adb(*args)
    return {k: int(v) for k, v in re.findall(r"([a-z_][a-z_0-9]*)=(-?\d+);", out)}


def wait_fixture(gen):
    global instance
    for _ in range(35):
        time.sleep(0.2)
        f = fact(instance, gen)
        if "instance" in f:
            instance = f["instance"]
        if f.get("ready") == 1:
            time.sleep(0.45)
            stable = fact(instance, gen)
            if "instance" in stable:
                instance = stable["instance"]
            if stable.get("ready") == 1 and stable.get("idle") == 1:
                return stable
    raise RuntimeError("fixture_ready")


def wait_settled(inst, gen):
    time.sleep(0.45)
    latest = fact(inst, gen)
    for _ in range(20):
        if latest.get("idle") == 1:
            return latest
        time.sleep(0.15)
        latest = fact(inst, gen)
    return latest


def launch_cmd(scene, disp, gen):
    return " ".join([
        "am", "start",
        "--display", str(disp),
        "-f", "0x10008000",
        "-n", PKG + "/.ScrollTrajectoryActivity",
        "--ei", "scene", str(SCENES.index(scene)),
        "--ei", "generation", str(gen),
    ])


def launch(scene, disp, gen):
    adb("shell", "am", "force-stop", PKG)
    time.sleep(0.3)
    call("shell", reference=origin, command=launch_cmd(scene, disp, gen))
    return wait_fixture(gen)


def launch_mcp(scene, disp, gen, ref):
    adb("shell", "am", "force-stop", PKG)
    time.sleep(0.3)
    mcp_call("shell", reference=ref, command=launch_cmd(scene, disp, gen))
    return wait_fixture(gen)


def walk(node):
    if not isinstance(node, dict):
        return
    yield node
    for child in node.get("children", []) or []:
        yield from walk(child)


def tree_refs(obs):
    root = (obs or {}).get("tree", {}).get("root")
    return {n["ref"] for n in walk(root) if isinstance(n, dict) and n.get("ref")}


def area_of(n):
    b = n["bounds"]
    return (b[2] - b[0]) * (b[3] - b[1])


def pick_node(obs, pred, smallest=False):
    matches = [n for n in walk(obs["tree"]["root"]) if pred(n)]
    if not matches:
        raise RuntimeError("target_missing")
    return (min if smallest else max)(matches, key=area_of)


def choose_target(obs, scene):
    return pick_node(
        obs,
        lambda n: "swipe" in n.get("actions", [])
        and (scene not in ("wheel", "wheel_edge") or n["bounds"][3] - n["bounds"][1] < 100),
        smallest=scene in ("dense_point", "window_point"),
    )


def find_risk_ref(target):
    children = [n for n in walk(target) if n is not target and "swipe" in n.get("actions", [])]
    if len(children) != 1:
        raise RuntimeError("risk_child_not_unique", len(children))
    return children[0]["ref"]


def check_initial_fixture(scene, f, disp):
    if f.get("ready") != 1 or f.get("idle") != 1:
        raise RuntimeError("fixture_not_ready", scene)
    if f.get("display") != disp:
        raise RuntimeError("fixture_display_mismatch", scene)
    for zero_key in ("down", "move", "up", "cancel", "click", "mask", "popup", "offset", "other"):
        if f.get(zero_key, 0) != 0:
            raise RuntimeError("fixture_nonzero_initial", scene, zero_key)


def inspect_target(invoke, obs_id, target):
    resp = invoke("inspect", reference=obs_id, ref=target["ref"])
    insp = resp.get("inspection") or {}
    root = (insp.get("blocks") or [{}])[0].get("root") or {}
    if insp.get("view") != "detailed" or root.get("ref") != target["ref"] or "swipe" not in (root.get("actions") or []):
        raise RuntimeError("inspect_mismatch", target.get("role"))


def observe_checked(invoke, ref, expected_display):
    resp = invoke("observe", reference=ref, full=True)
    obs = resp["observation"]
    if obs.get("foreground", {}).get("package") != PKG:
        raise RuntimeError("foreground", obs.get("foreground", {}).get("package"))
    if obs.get("screen", {}).get("display_id") != expected_display:
        raise RuntimeError("obs_display_mismatch")
    return obs


def act_operation(scene, target, amount):
    op = {"type": "scroll", "direction": "down", "amount": amount, "container": {"ref": target["ref"]}}
    if scene == "window_point":
        op["container"] = {"x": 5, "y": 1005}
    elif scene == "dense_point":
        op["container"] = {"x": target["bounds"][0] + 5, "y": target["bounds"][1] + 5}
    return op


def assert_case(scene, amount, resp, after, target, orig_refs, risk_ref, before_rev, invoke):
    case_id = f"{scene}:{amount}"
    warnings = resp.get("warnings") or []
    err = resp.get("error") or {}
    details = err.get("details") or {}
    outcome = resp.get("outcome") or ("not_executed" if err else None)

    if scene in REJECT_STATIC or scene in REJECT_DYNAMIC:
        if outcome != "not_executed":
            raise RuntimeError("expected_not_executed", case_id, outcome)
        if warnings:
            raise RuntimeError("rejected_has_warnings", case_id, len(warnings))
        for k in ("down", "move", "up", "cancel", "click", "mask",
                  "popup", "popup_move", "popup_up", "popup_cancel", "dy0", "other"):
            if after.get(k, 0) != 0:
                raise RuntimeError("rejection_dispatched", case_id, k, after.get(k))
        if scene in REJECT_STATIC:
            if err.get("code") != "no_safe_trajectory":
                raise RuntimeError("static_code", case_id, err.get("code"))
            if scene == "wheel_edge":
                if details.get("reason") != "insufficient_travel" or details.get("scope") != "target" or details.get("scope_ref") != target["ref"]:
                    raise RuntimeError("wheel_edge_details", details.get("reason"), details.get("scope"))
            elif scene == "drawer":
                if details.get("reason") != "trajectory_blocked" or details.get("scope") != "target" or details.get("scope_ref") != target["ref"]:
                    raise RuntimeError("drawer_details", details.get("reason"), details.get("scope"))
            elif scene == "window_point":
                if details.get("reason") != "trajectory_blocked" or details.get("scope") != "point" or "scope_ref" in details:
                    raise RuntimeError("window_point_details", details.get("reason"), details.get("scope"), "scope_ref" in details)
        else:
            if after.get("revision") != before_rev + 1:
                raise RuntimeError("dynamic_revision", case_id, after.get("revision"))
            if err.get("code") != "target_changed":
                raise RuntimeError("dynamic_code", case_id, err.get("code"))
            if (
                details.get("phase") != "revalidate"
                or details.get("kind") != "scroll"
                or details.get("reason") != "trajectory_blocked"
                or details.get("original_ref") != target["ref"]
                or "transient_retry" not in (details.get("recovery_attempted") or [])
            ):
                raise RuntimeError(
                    "dynamic_details",
                    case_id,
                    details.get("phase"),
                    details.get("kind"),
                    details.get("reason"),
                    details.get("recovery_attempted"),
                )
            fresh_obs = resp.get("observation")
            if fresh_obs and details.get("blocking_refs"):
                if fresh_obs.get("id") and invoke is not None:
                    for bref in details["blocking_refs"]:
                        insp = invoke("inspect", reference=fresh_obs["id"], ref=bref)
                        root = ((insp.get("inspection") or {}).get("blocks") or [{}])[0].get("root") or {}
                        if root.get("ref") != bref:
                            raise RuntimeError("blocking_refs_not_in_fresh_obs", case_id)
                elif (fresh_obs.get("tree") or {}).get("root"):
                    fresh_refs = tree_refs(fresh_obs)
                    if not set(details["blocking_refs"]).issubset(fresh_refs):
                        raise RuntimeError("blocking_refs_not_in_fresh_obs", case_id)
        return

    # Executed scenes
    if outcome != "executed":
        raise RuntimeError("expected_executed", case_id, outcome, err.get("code"), details.get("reason"))
    post_obs = resp.get("observation") or {}
    if post_obs.get("status") != "complete":
        raise RuntimeError("post_obs_not_complete", case_id, post_obs.get("status"))
    if after.get("down") != 1 or after.get("up") != 1 or after.get("move", 0) < 1 or after.get("cancel", 0) != 0:
        raise RuntimeError("window_trace", case_id, after.get("down"), after.get("move"), after.get("up"), after.get("cancel"))
    if after.get("drift", 0) > 1:
        raise RuntimeError("drift_exceeded", case_id, after.get("drift"))
    for zero_key in ("click", "mask", "other", "popup", "popup_move", "popup_up", "popup_cancel"):
        if after.get(zero_key, 0) != 0:
            raise RuntimeError("side_effect_nonzero", case_id, zero_key, after.get(zero_key))
    if after.get("dy0", 0) <= 0:
        raise RuntimeError("no_target_scroll", case_id, after.get("dy0"))
    for w in warnings:
        for ref in w.get("refs") or []:
            if ref not in orig_refs:
                raise RuntimeError("warning_ref_not_in_orig_obs", case_id)

    effect_state = (resp.get("effect") or {}).get("state")
    travel = after.get("travel", 0)

    if scene in ("feed_a", "feed_b"):
        if abs(travel - 1098) > 1 or after.get("card") != 0 or warnings:
            raise RuntimeError("feed_invariants", case_id, travel, after.get("card"), len(warnings))
    elif scene in ("dense", "dense_point"):
        if abs(travel - 1098) > 1 or after.get("card") != 1 or warnings:
            raise RuntimeError("dense_invariants", case_id, travel, after.get("card"), len(warnings))
    elif scene in AMOUNT_EXPECT:
        want = AMOUNT_EXPECT[scene][amount]
        if amount in ("page", "full"):
            if travel != want or after.get("edge") != 1 or after.get("zero") != 1 or after.get("card") != 1 or warnings:
                raise RuntimeError("amount_exact_1px", case_id, travel, want, after.get("edge"), after.get("zero"), after.get("card"))
        else:
            if abs(travel - want) > 1 or after.get("card") != 1 or warnings:
                raise RuntimeError("amount_tier", case_id, travel, want, after.get("card"))
    elif scene == "wheel":
        if abs(travel - 48) > 1 or after.get("start") != 1 or after.get("end") != 0 or after.get("onscreen") != 1 or warnings:
            raise RuntimeError("wheel_invariants", case_id, travel, after.get("start"), after.get("end"), after.get("onscreen"))
    elif scene == "nested":
        if abs(travel - 1098) > 1 or after.get("barrier") != 0 or after.get("cross") != 1 or warnings:
            raise RuntimeError("nested_invariants", case_id, travel, after.get("barrier"), after.get("cross"))
    elif scene == "unknown":
        if (
            abs(travel - 1098) > 1
            or len(warnings) != 1
            or warnings[0].get("code") != "overlapped_trajectory"
            or warnings[0].get("refs") != [risk_ref]
        ):
            raise RuntimeError("unknown_invariants", case_id, travel, len(warnings))
    elif scene == "reselect":
        if after.get("revision") != before_rev + 1 or abs(travel - 1098) > 1 or after.get("barrier") != 0 or warnings:
            raise RuntimeError("reselect_invariants", case_id, after.get("revision"), travel, after.get("barrier"))
    elif scene == "window_pass":
        if abs(travel - 1098) > 1 or after.get("cross") != 1 or after.get("popup") != 0 or warnings:
            raise RuntimeError("window_pass_invariants", case_id, travel, after.get("cross"), after.get("popup"))

    if scene in LONG_LIST_OBSERVED:
        if after.get("dy0", 0) < 549 or effect_state != "observed":
            raise RuntimeError("long_list_effect", case_id, after.get("dy0"), effect_state)


def package_result(label, amount, resp, after, before_rev, status_matched=None):
    err = resp.get("error") or {}
    details = err.get("details") or {}
    out = {
        "scene": label,
        "amount": amount,
        "outcome": resp.get("outcome") or ("not_executed" if err else None),
        "obs_status": (resp.get("observation") or {}).get("status"),
        "effect": (resp.get("effect") or {}).get("state"),
        "warnings": len(resp.get("warnings") or []),
        "warning_codes": [w.get("code") for w in (resp.get("warnings") or [])],
        "error_code": err.get("code"),
        "error_reason": details.get("reason"),
        "error_scope": details.get("scope"),
        "has_scope_ref": "scope_ref" in details,
        "recovery_attempted": details.get("recovery_attempted"),
        "travel": after.get("travel"),
        "drift": after.get("drift"),
        "main_delta": after.get("dy0"),
        "child_delta": after.get("other"),
        "child_down": after.get("child"),
        "child_cancel": after.get("child_cancel"),
        "down": after.get("down"),
        "move": after.get("move"),
        "up": after.get("up"),
        "cancel": after.get("cancel"),
        "start_in_view": after.get("start"),
        "end_in_view": after.get("end"),
        "onscreen": after.get("onscreen"),
        "card": after.get("card"),
        "barrier": after.get("barrier"),
        "cross": after.get("cross"),
        "edge": after.get("edge"),
        "zero": after.get("zero"),
        "click": after.get("click"),
        "mask": after.get("mask"),
        "popup_down": after.get("popup"),
        "revision": after.get("revision"),
        "revision_changed": after.get("revision") != before_rev,
    }
    if status_matched is not None:
        out["mcp_status_matched"] = status_matched
    return out


def run_http_case(scene, amount="page"):
    global instance
    f = launch(scene, display, generation)
    check_initial_fixture(scene, f, display)
    obs = observe_checked(call, origin, display)
    orig_refs = tree_refs(obs)
    target = choose_target(obs, scene)
    if scene not in ("window_point",):
        inspect_target(call, obs["id"], target)
    risk_ref = find_risk_ref(target) if scene == "unknown" else None
    op = act_operation(scene, target, amount)
    before_rev = f.get("revision", 0)
    if scene in DYNAMIC_SCENES:
        fact(instance, generation, advance=True)
        changed = {}
        for _ in range(25):
            time.sleep(0.2)
            changed = fact(instance, generation)
            if changed.get("ready") == 1 and changed.get("revision") == before_rev + 1:
                break
        if changed.get("revision") != before_rev + 1:
            raise RuntimeError("dynamic_fixture", scene)
    resp = call("act", reference=obs["id"], operation=op)
    after = wait_settled(instance, generation)
    assert_case(scene, amount, resp, after, target, orig_refs, risk_ref, before_rev, call)
    label = scene if scene not in AMOUNT_EXPECT else f"{scene}_{amount}"
    return package_result(label, amount, resp, after, before_rev)


def run_mcp_case(scene):
    global instance
    start_resp = mcp_call("start")
    if start_resp.get("session", {}).get("mode") != "virtual":
        raise RuntimeError("mcp_mode")
    mcp_origin = start_resp["operation_id"]
    mcp_display = start_resp["observation"]["screen"]["display_id"]
    try:
        f = launch_mcp(scene, mcp_display, generation, mcp_origin)
        check_initial_fixture(scene, f, mcp_display)
        obs = observe_checked(mcp_call, mcp_origin, mcp_display)
        orig_refs = tree_refs(obs)
        target = choose_target(obs, scene)
        inspect_target(mcp_call, obs["id"], target)
        risk_ref = find_risk_ref(target) if scene == "unknown" else None
        before_rev = f.get("revision", 0)
        resp = mcp_call("act", reference=obs["id"], operation=act_operation(scene, target, "page"))
        after = wait_settled(instance, generation)
        assert_case(scene, "page", resp, after, target, orig_refs, risk_ref, before_rev, mcp_call)
        act_op_id = resp.get("operation_id")
        if not act_op_id:
            raise RuntimeError("mcp_missing_operation_id", scene)
        st = mcp_call("status", reference=act_op_id)
        status_matched = (
            st.get("outcome") == resp.get("outcome")
            and (st.get("effect") or {}).get("state") == (resp.get("effect") or {}).get("state")
            and (st.get("warnings") or []) == (resp.get("warnings") or [])
        )
        if not status_matched:
            raise RuntimeError("mcp_status_mismatch", scene)
        return package_result("mcp_" + scene, "page", resp, after, before_rev, status_matched=True)
    finally:
        mcp_call("end", reference=mcp_origin)


def main():
    global origin, display, generation, instance
    if adb("shell", "getprop", "ro.product.brand").strip() != "OnePlus":
        raise RuntimeError("device")
    forwards = adb("forward", "--list").splitlines()
    if SERIAL + " tcp:18881 tcp:18880" not in forwards or SERIAL + " tcp:18883 tcp:18882" not in forwards:
        raise RuntimeError("forward")
    if call("status").get("can_start") is not True:
        raise RuntimeError("busy")

    start_resp = call("start")
    if start_resp.get("session", {}).get("mode") != "virtual":
        raise RuntimeError("session_mode")
    origin = start_resp["operation_id"]
    display = start_resp["observation"]["screen"]["display_id"]
    instance = 0
    generation = (uuid.uuid4().int & 0x7FFFFFFF) or 1
    adb("shell", "am", "force-stop", PKG)

    results = []
    amount_travels = {}
    try:
        for scene in SCENES:
            if scene in AMOUNT_EXPECT:
                for amt in AMOUNT_TIERS:
                    res = run_http_case(scene, amt)
                    results.append(res)
                    amount_travels[(scene, amt)] = res["travel"]
            else:
                results.append(run_http_case(scene, "page"))
        for amt in ("page", "full"):
            diff = amount_travels[("amount_961", amt)] - amount_travels[("amount_960", amt)]
            if diff != 1:
                raise RuntimeError("amount_1px_pair_diff", amt, diff)
        call("end", reference=origin)
        origin = None
        for scene in ("dense_point", "unknown"):
            results.append(run_mcp_case(scene))
        print(json.dumps({"pass": True, "count": len(results), "cases": results}, ensure_ascii=False))
    finally:
        if origin:
            call("end", reference=origin)
        adb("shell", "am", "force-stop", PKG)


if __name__ == "__main__":
    main()
