"""OnePlus tap routing comparisons. Retain only fixture counts and outcomes."""

import json
import re
import sys
import time
import urllib.request

import achievement_cases as base


def mcp_act(**arguments):
    if (
        base.SERIAL + " tcp:18883 tcp:18882"
        not in base.adb("forward", "--list").splitlines()
    ):
        raise RuntimeError("MCP forward")
    body = dict(
        jsonrpc="2.0",
        id=1,
        method="tools/call",
        params=dict(
            name="act",
            arguments=arguments,
            _meta={
                "io.modelcontextprotocol/protocolVersion": "2026-07-28",
                "io.modelcontextprotocol/clientCapabilities": {},
            },
        ),
    )
    headers = {
        "Authorization": "Bearer " + base.TOKEN,
        "X-Mobile-Use-Result-Mode": "structured",
        "Content-Type": "application/json",
        "Accept": "application/json, text/event-stream",
        "MCP-Protocol-Version": "2026-07-28",
        "Mcp-Method": "tools/call",
        "Mcp-Name": "act",
    }
    req = urllib.request.Request(
        "http://127.0.0.1:18883/mcp", json.dumps(body).encode(), headers
    )
    with urllib.request.urlopen(req, timeout=50) as res:
        raw = res.read().decode()
        if res.headers.get_content_type() == "text/event-stream":
            raw = next(
                line[5:]
                for line in raw.splitlines()
                if line.startswith("data:") and "result" in line
            )
        return json.loads(raw)["result"]["structuredContent"]


def layer_snapshot():
    oid, nodes = base.snapshot()
    labels = [label for n in nodes for label in n.get("label", [])]
    counts = dict(
        (k, int(v))
        for label in labels
        for k, v in re.findall(r"([a-z_]+)=(\d+)", label)
    )
    (chosen,) = base.labeled(nodes, "Chosen")
    (other,) = [n for n in nodes if "Other" in n.get("label", [])]
    if chosen["bounds"] != other["bounds"] or not counts:
        raise RuntimeError("fixture geometry or counters")
    return (
        oid,
        chosen,
        other,
        counts,
        nodes.index(chosen) < nodes.index(other),
        "Shield" in labels,
    )


def run(case):
    if case in ("W2A", "W2C"):
        for op, label, expect in (
            ("ref", "不展示", "hide"),
            ("point", "不展示", "hide"),
            ("show", "展示", "show"),
        ):
            base.launch(case)
            base.perform(case, op, expect, label, point=op == "point")
        return
    if case in ("D8", "B3"):
        base.launch(case, case == "B3")
        base.perform(
            case, "behind" if case == "B3" else "stale", "reject", advance=case == "D8"
        )
        return
    match = re.fullmatch(
        r"(mcp-)?(scroll|button|strong|flip|add):(ref|point|other)", case
    )
    if not match:
        raise ValueError("case")
    mcp, scene, mode = match.groups()
    command = (
        f"am start --display {base.display} -f 0x10008000 -n {base.PKG}/.LayerActivity "
        f"--es scene intent_{scene} --ei delay_ms 2200 --ez equal_order {'false' if scene=='strong' else 'true'}"
    )
    if base.call("shell", reference=base.origin, command=command)["shell"]["exit_code"]:
        raise RuntimeError("launch")
    time.sleep(0.65)
    oid, chosen, other, counts, first, shield = layer_snapshot()
    if (
        any(counts.values())
        or not first
        or shield
        or ("swipe" in other.get("actions", [])) != (scene in ("scroll", "add"))
    ):
        raise RuntimeError(
            "initial ordering, actions or counts",
            first,
            shield,
            any(counts.values()),
            other.get("actions"),
        )
    x, y = base.center(chosen)
    target = (
        dict(x=x, y=y)
        if mode == "point"
        else dict(ref=(other if mode == "other" else chosen)["ref"])
    )
    if scene in ("add", "flip"):
        time.sleep(2.3)
    args = dict(reference=oid, operation=dict(type="tap", target=target))
    r = mcp_act(**args) if mcp else base.call("act", **args)
    time.sleep(0.38)
    _, _, _, after, first, shield = layer_snapshot()
    if (
        first != (scene != "flip")
        or shield != (scene == "add")
        or after["flipped"] != int(scene in ("add", "flip"))
    ):
        raise RuntimeError("transition")
    error = r.get("error") or {}
    print(
        case,
        r.get("outcome"),
        error.get("code", "-"),
        (error.get("details") or {}).get("reason", "-"),
        "down",
        after["front_down"],
        after["back_down"],
        "click",
        after["chosen"],
        after["other"],
        after["shield"],
        "center",
        (after["x"], after["y"]) == (x, y),
        "changed",
        after["flipped"],
        flush=True,
    )


if __name__ == "__main__":
    base.run = run
    base.main(
        sys.argv[1:]
        or [
            "scroll:ref",
            "scroll:point",
            "button:ref",
            "button:point",
            "strong:ref",
            "strong:point",
            "add:ref",
            "add:point",
            "flip:ref",
            "button:other",
            "W2A",
            "W2C",
            "B3",
            "D8",
        ]
    )
