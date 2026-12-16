"""Frozen four-layer comparisons. Each worker handles one independent block at a time."""
from __future__ import annotations

import argparse
from concurrent.futures import ProcessPoolExecutor
import hashlib
from importlib.metadata import version
from itertools import permutations
import json
import os
from pathlib import Path
import random
from urllib.parse import urlparse

from mobile_use_eval import paired
from mobile_use_eval.behavior import skill_digest
from mobile_use_eval.guidance import Guidance, ROOT
from mobile_use_eval.scenarios import CASES


HELD_OUT = ("S08", "T01", "T02", "W07", "R10", "R11", "S09", "H10")
FOCUS = ("W03", "I05", "I10", "H01", "H01U1", "R06", "R08", "S05") + HELD_OUT
STAGES = {
    "skill": (FOCUS, ("B2", "C", "D")),
    "full": (tuple(CASES), ("A", "A+", "B2", "D")),
    "repeat": (FOCUS, ("B2", "D")),
}
BASELINE = "v0.json"
CANDIDATE = "v2-instructions-v3-descriptions-v1-schemas.json"
ARMS = {"A": (BASELINE, None), "A+": (BASELINE, "v0"), "B2": (CANDIDATE, None),
        "C": (CANDIDATE, "v0"), "D": (CANDIDATE, "v1")}


def schedule(stage, seed):
    cases, arms = STAGES[stage]
    rng = random.Random(seed)
    models = list(paired.MODELS)
    order = list(cases)
    rng.shuffle(models)
    rng.shuffle(order)
    if len(arms) == 4:
        # Williams design balances both period and preceding treatment per case.
        sequences = [tuple(arms[(i+k) % 4] for k in (0, 1, 3, 2)) for i in range(4)]
    else:
        sequences = list(permutations(arms))
    if len(arms) == 3:
        # Adjacent pairs reverse each other, so each contrast is 2:2 per case.
        heads = [seq for seq in sequences if seq < seq[::-1]]
        rng.shuffle(heads)
        sequences = [item for seq in heads for item in (seq, seq[::-1])]
    else:
        rng.shuffle(sequences)
    blocks = []
    for j, tid in enumerate(order):
        for i, model in enumerate(models):
            index = j + i
            if len(arms) == 3:
                # Use four distinct sequences per case. In blocks of three cases
                # every sequence occurs twice across the four models.
                index = 4*j + (i + j//3) % 4
            group = sequences[index % len(sequences)]
            blocks.append((model, [(tid, arm) for arm in group]))
    return blocks


def plan(folder, root, stage, seed):
    paths, skills, digests = {}, {}, {}
    for arm in STAGES[stage][1]:
        snapshot, skill = ARMS[arm]
        paths[arm] = root / "snapshots" / snapshot
        digests[arm] = Guidance.read(paths[arm]).digest
        path = str(root / "skill" / skill / "mobile-use" / "SKILL.md") if skill else ""
        skills[arm] = dict(skill_path=path, skill_sha256=skill_digest(path))
    sources = [Path(__file__).with_name(name+".py") for name in
               ("joint", "paired", "behavior", "scenarios", "participant", "guidance", "delivery", "report", "oracles")]
    sources.append(ROOT / "eval/fixture/main.go")
    data = dict(stage=stage, seed=seed, models=paired.MODELS, config=paired.CONFIG, options=paired.OPTIONS,
                message_limit=32, working_limit=120, with_instructions=True, guidance=digests,
                skills={a: s["skill_sha256"] for a, s in skills.items()},
                source={p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in sources},
                versions={k: version(k) for k in ("inspect-ai", "mcp", "openai")},
                blocks=schedule(stage, seed))
    if ("C" in skills and data["skills"]["C"] == data["skills"]["D"]) or (
            "A" in digests and digests["A"] == digests["D"]):
        raise ValueError("Identical experimental inputs")
    folder.mkdir(parents=True, exist_ok=True)
    file = folder / "plan.json"
    if file.exists():
        if json.loads(file.read_bytes()) != json.loads(json.dumps(data)):
            raise ValueError("Plan changed. Select a fresh output directory.")
    else:
        paired.write_json(file, data)
    return data, paths, skills


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("stage", choices=STAGES)
    parser.add_argument("--root", type=Path, default=ROOT / ".state/agent-guidance")
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--seed", type=int, required=True)
    parser.add_argument("--workers", type=int, choices=range(1, 17), default=8)
    parser.add_argument("--plan-only", action="store_true")
    args = parser.parse_args()
    folder = args.output.resolve()
    plan_data, paths, skills = plan(folder, args.root.resolve(), args.stage, args.seed)
    if args.plan_only:
        return
    base = urlparse(os.getenv("MAGPIE_BASE_URL", ""))
    if (base.hostname not in {"localhost", "127.0.0.1", "::1"} or base.path.rstrip("/") != "/v1"
            or base.username or base.query or base.fragment or not os.getenv("MAGPIE_API_KEY")):
        raise ValueError("Expected local Magpie v1 and environment credentials")
    with ProcessPoolExecutor(max_workers=args.workers) as pool:
        jobs = [pool.submit(paired.run_queue, folder, model, queue, paths, plan_data["guidance"], skills)
                for model, queue in plan_data["blocks"]]
        if not all(job.result() for job in jobs):
            raise SystemExit("Incomplete blocks. Resume the frozen plan to retry infrastructure failures.")


if __name__ == "__main__":
    main()
