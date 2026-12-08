"""Restore the benchmark apps to a clean, idle state.

Run this after every benchmark attempt, regardless of pass/fail:
- force-stop all five benchmark apps;
- clear the Markor benchmark directory;
- reset Fossify Calendar and Tasks.org private data and re-grant notification;
- remove transient probe bridge files;
- verify versions, privacy guard, and permissions are ready for the next run.
"""

from __future__ import annotations

import argparse
from pathlib import Path
import sys

SCRIPT_DIR = Path(__file__).resolve().parent
EVAL_DIR = SCRIPT_DIR.parent
if str(EVAL_DIR) not in sys.path:
    sys.path.insert(0, str(EVAL_DIR))

from mobile_use_eval.adb import (  # noqa: E402
    CALENDAR_PACKAGE,
    KIWIX_PACKAGE,
    MARKOR_PACKAGE,
    PROBE_PACKAGE,
    TASKS_PACKAGE,
    VLC_PACKAGE,
    AdbClient,
)


BENCHMARK_PACKAGES = (
    MARKOR_PACKAGE,
    CALENDAR_PACKAGE,
    TASKS_PACKAGE,
    KIWIX_PACKAGE,
    VLC_PACKAGE,
)


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--device", default="", help="ADB serial; defaults to the single online device")
    return parser.parse_args()


def clear_probe_transients(adb: AdbClient) -> None:
    # Probe files are private to com.mobileuse.probe (test-target is debuggable).
    command = (
        f"run-as {PROBE_PACKAGE} sh -c "
        "'rm -rf files/bench-tasks-result.json files/bench-tasks-seed.json files/bench-ics'"
    )
    adb.shell(command)


def main() -> int:
    args = parse_args()
    try:
        adb = AdbClient(device=args.device or None)
        device = adb.check_device()
        print(f"[OK] Device {device.serial} online (sdk={device.sdk})")

        for package in BENCHMARK_PACKAGES:
            adb.force_stop(package)
        print("[OK] Five benchmark apps force-stopped")

        adb.reset_markor_dir({})
        print("[OK] Markor benchmark directory cleared")

        adb.reset_calendar_app()
        print("[OK] Fossify Calendar reset and privacy guard verified")

        adb.reset_tasks_app()
        print("[OK] Tasks.org reset and POST_NOTIFICATIONS granted")

        clear_probe_transients(adb)
        print("[OK] Probe bridge transient files cleared")

        for package in BENCHMARK_PACKAGES:
            adb.force_stop(package)
        print("[PASS] Benchmark cleanup and restore complete")
        return 0
    except Exception as exc:
        print(f"[FAIL] Benchmark cleanup failed: {type(exc).__name__}: {exc}")
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
