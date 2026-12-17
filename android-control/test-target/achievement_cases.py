"""OnePlus virtual fixture trials. No raw captures, credentials or operation bodies in output."""

import os
from pathlib import Path
import re
import subprocess
import sys
import time
import uuid
import json
import urllib.request
import urllib.error

VERSIONS = json.loads((Path(__file__).resolve().parents[2] / "release/versions.json").read_text(encoding="utf-8"))
SERIAL = os.environ["PROBE_SERIAL"]
TOKEN = os.environ.pop("MU_LAYERS_TEMP")
PKG = "com.mobileuse.probe"


def adb(*args):
    return subprocess.check_output(["adb", "-s", SERIAL, *args], timeout=12).decode()


def call(tool, **data):
    headers = {"Authorization": "Bearer " + TOKEN, "X-Mobile-Use-Contract": str(VERSIONS["contract_version"])}
    if tool != "status":
        headers["X-Mobile-Use-Operation"] = "Ptest" + uuid.uuid4().hex
    headers["Content-Type"] = "application/json"
    request = urllib.request.Request(
        "http://127.0.0.1:18881/api/" + tool, json.dumps(data).encode(), headers
    )
    try:
        with urllib.request.urlopen(request, timeout=50) as response:
            result = json.load(response)
    except urllib.error.HTTPError as error:
        if error.code == 401:
            raise RuntimeError("authentication")
        result = json.load(error)
    if result.get("error") and tool != "act":
        raise RuntimeError(tool, result["error"]["code"])
    return result


def facts(advance=False):
    args = ["shell", "am", "broadcast", "-a", PKG + ".ACHIEVEMENT", "-p", PKG]
    if advance:
        args.extend(["--ez", "advance", "true"])
    return {key: int(n) for key, n in re.findall(r"([a-z]+)=(-?\d+);", adb(*args))}


def launch(scene, opened=True):
    if not re.fullmatch(r"W1|W2[A-G]|W3[123]|B[1-7]|D[1-8]|N[1-5]", scene):
        raise ValueError("scene")
    command = (
        f"am start --display {display} -f 0x10008000 -n {PKG}/.AchievementActivity "
        f"--es scene {scene} --ez open {str(opened).lower()}"
    )
    if call("shell", reference=origin, command=command)["shell"]["exit_code"]:
        raise RuntimeError("launch")
    time.sleep(0.6)
    for _ in range(15):
        state = facts()
        if (
            state.get("ready")
            and bool(state.get("open")) == opened
            and not state.get("animating")
        ):
            return
        time.sleep(0.2)
    raise RuntimeError("ready")


def walk(n):
    yield n
    for child in n.get("children", []):
        yield from walk(child)


def observe():
    o = call("observe", reference=origin, full=True)["observation"]
    if o["foreground"].get("package") != PKG:
        raise RuntimeError("foreground")
    return o["id"], list(walk(o["tree"]["root"]))


def main(cases):
    global display, origin
    if adb("shell", "getprop", "ro.product.brand").strip() != "OnePlus":
        raise RuntimeError("device")
    if SERIAL + " tcp:18881 tcp:18880" not in adb("forward", "--list").splitlines():
        raise RuntimeError("forward")
    with urllib.request.urlopen("http://127.0.0.1:18881/health", timeout=5) as response:
        if json.load(response)["release_version"] != VERSIONS["release_version"]:
            raise RuntimeError("version")
    if not call("status").get("can_start"):
        raise RuntimeError("busy")
    r = call("start")
    origin = r["operation_id"]
    try:
        display = r["observation"]["screen"]["display_id"]
        if display <= 0 or r["session"]["mode"] != "virtual":
            raise RuntimeError("requires virtual mode")
        for case in cases:
            run(case)
    finally:
        print("end", call("end", reference=origin)["outcome"], flush=True)


# Scene codes are closed over the fixture. No arbitrary package or shell command.
def snapshot():
    for _ in range(9):
        oid, nodes = observe()
        if len(nodes) >= 5:
            detail = call("inspect", reference=oid)["inspection"]["tree"]["root"]
            return oid, list(walk(detail))
        time.sleep(0.25)
    raise RuntimeError("accessibility_not_ready")


def center(n):
    l, t, r, b = n["bounds"]
    return (l + r) // 2, (t + b) // 2


def covers(n, x, y):
    l, t, r, b = n["bounds"]
    return l <= x < r and t <= y < b


def labeled(nodes, label):
    return [
        n
        for n in nodes
        if label in n.get("label", []) and "tap" in n.get("actions", [])
    ]


def perform(scene, test, expected, label=None, point=False, advance=False):
    oid, nodes = snapshot()
    before = facts()
    scrolls = [n for n in nodes if "swipe" in n.get("actions", []) and n.get("bounds")]
    x, y = 859, 1569
    matches = labeled(nodes, label) if label else []
    if test in ("behind", "stale", "upper", "lower"):
        matches = [
            n
            for n in nodes
            if n.get("actions")
            and "swipe" not in n["actions"]
            and n.get("bounds")
            and covers(n, x, y)
            and "不展示" not in n.get("label", [])
            and "展示" not in n.get("label", [])
            and n.get("role") != "view"
        ]
    if test in ("upper", "lower") and len(matches) == 2:
        matches = [
            sorted(matches, key=lambda node: center(node)[1])[int(test == "lower")]
        ]
    if test in ("panel", "stable_panel", "background", "page"):
        matches = [
            n for n in scrolls if (n["bounds"][1] > 700) == test.endswith("panel")
        ]
    if len(matches) != 1:
        print(
            scene,
            test,
            "NO_UNIQUE_TARGET",
            len(matches),
            "scrolls",
            len(scrolls),
            flush=True,
        )
        return False
    n = matches[0]
    x, y = center(n)
    if test in ("background", "page", "panel", "stable_panel"):
        op = dict(
            type="scroll", container=dict(ref=n["ref"]), direction="down", amount="half"
        )
    else:
        op = dict(type="tap", target=dict(x=x, y=y) if point else dict(ref=n["ref"]))
    if advance:
        facts(True)
        time.sleep(1.18 if scene == "D3" else 0.45)
        if not facts().get("changed"):
            raise RuntimeError("transition")
    r = call("act", reference=oid, operation=op)
    time.sleep(0.42)
    end = facts()
    if not end.get("ready"):
        raise RuntimeError("missing counters")
    diff = {k: v - before.get(k, 0) for k, v in end.items() if v != before.get(k, 0)}
    error = r.get("error") or {}
    code = error.get("code", "-")
    outcome = r.get("outcome")
    events = {
        k: v
        for k, v in diff.items()
        if k
        in (
            "hide",
            "show",
            "bg",
            "button",
            "mask",
            "focus",
            "toggle",
            "submit",
            "panel",
            "scroll",
            "filter",
            "selected",
            "details",
            "hit",
            "open",
            "close",
            "state",
            "reset",
            "category",
        )
    }
    wrong = any(
        diff.get(k)
        for k in (
            "bg",
            "button",
            "mask",
            "focus",
            "toggle",
            "submit",
            "hide",
            "show",
            "panel",
            "scroll",
        )
        if k != expected
    )
    if expected == "reject":
        verdict = (
            "WRONG"
            if wrong
            else (
                "PROTECTED"
                if outcome == "not_executed" and not diff.get("hit")
                else "ABSORBED" if diff.get("hit") else "DISPATCHED"
            )
        )
    elif wrong:
        verdict = "WRONG"
    elif outcome == "not_executed":
        verdict = "REFUSED"
    elif diff.get(expected, 0) > 1 and expected not in ("scroll", "panel"):
        verdict = "DUPLICATE"
    elif outcome != "executed" or diff.get(expected, 0) <= 0:
        verdict = "NO_EFFECT"
    elif test == "apply" and (
        not diff.get("close")
        or not (
            0 < end.get("shown", 0) < 48 if scene == "W32" else end.get("shown") == 48
        )
    ):
        verdict = "STATE_MISMATCH"
    elif expected in ("show", "hide") and (
        end.get("state", 0) != int(expected == "show")
        or end.get("open") != end.get("close")
    ):
        verdict = "STATE_MISMATCH"
    else:
        verdict = "OK"
    overlap = [
        m
        for m in nodes
        if m.get("ref") != n["ref"]
        and m.get("actions")
        and m.get("bounds")
        and covers(m, x, y)
    ]
    relation = "".join("S" if "swipe" in m["actions"] else "T" for m in overlap)
    touch = (end.get("x"), end.get("y"), end.get("surface")) if diff.get("hit") else "-"
    print(
        scene,
        test,
        verdict,
        code,
        (error.get("details") or {}).get("reason", "-"),
        "overlap",
        relation or "-",
        "rect",
        n["bounds"],
        "touch",
        touch,
        "moving",
        end.get("moving", 0),
        "events",
        events,
        flush=True,
    )
    return verdict == "OK"


def compare_placement():
    # Compare in memory only. A matching JPEG rules out a visible layout change
    # at snap resolution, not a difference in the underlying accessibility tree.
    first = None
    for scene in ("W2A", "W2C"):
        launch(scene, False)
        if not perform(scene, "open", "open", "展示隐藏成就"):
            return
        oid, nodes = snapshot()
        (target,) = labeled(nodes, "不展示")
        (scroll,) = [
            n
            for n in nodes
            if "swipe" in n.get("actions", []) and covers(n, *center(target))
        ]
        frame = call("snap", reference=oid)["image"]["base64"]
        print(
            scene,
            "button_after_scroll",
            nodes.index(target) > nodes.index(scroll),
            "same_snap",
            frame == first if first else "baseline",
            flush=True,
        )
        first = frame
        perform(scene, "manual_hide", "hide", "不展示")


def run(scene):
    if scene == "placement":
        compare_placement()
        return
    if scene == "B6-rows":
        for part in ("upper", "lower"):
            launch("B6")
            perform("B6", part, "reject")
        return
    launch(scene, scene not in ("W1", "D1", "D6", "D8"))
    if scene == "W1":
        for i in range(2):
            if not perform(scene, "open", "open", "展示隐藏成就"):
                return
            if not perform(scene, "repeat", "hide", "不展示"):
                return
        perform(scene, "page", "scroll")
        return
    if scene in ("D1", "D6"):
        snapshot()
        facts(True)
        time.sleep(0.4 if scene == "D1" else 0.12)
    if scene in ("W31", "D6"):
        perform(scene, "panel", "panel")
        if scene == "D6":
            launch(scene, False)
            snapshot()
            facts(True)
            time.sleep(0.4)
            perform(scene, "stable_panel", "panel")
        if scene == "W31":
            perform(scene, "background", "reject")
    elif scene == "W32":
        if perform(scene, "choose", "selected", "稀有"):
            perform(scene, "apply", "filter", "确定")
    elif scene == "W33":
        perform(scene, "choose", "selected", "极稀有")
        perform(scene, "reset", "reset", "重置")
        perform(scene, "apply", "filter", "确定")
    elif scene == "D8":
        perform(scene, "stale", "reject", advance=True)
    elif scene in ("D4", "D5"):
        perform(scene, "stale_ref", "reject", "不展示", advance=True)
    elif scene.startswith("D"):
        perform(scene, "hide", "hide", "不展示", advance=scene != "D1")
    else:
        perform(scene, "hide", "hide", "不展示")
        launch(scene)
        perform(scene, "point", "hide", "不展示", point=True)
        launch(scene)
        perform(scene, "show", "show", "展示")
        if scene == "B6":
            for part in ("upper", "lower"):
                launch(scene)
                perform(scene, part, "reject")
        if scene in ("B3", "B4", "B5", "B7", "N2", "N3"):
            launch(scene)
            perform(scene, "behind", "reject")
        if scene in ("W2A", "B2", "W2C", "W2D"):
            launch(scene)
            perform(scene, "background", "reject")


if __name__ == "__main__":
    main(
        sys.argv[1:]
        or ["W1"]
        + ["W2" + c for c in "ABCDEFG"]
        + [
            p + str(i)
            for p, count in [("B", 7), ("W3", 3), ("N", 5), ("D", 8)]
            for i in range(1, count + 1)
        ]
    )
