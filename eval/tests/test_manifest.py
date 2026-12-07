"""Offline unit and reverse-control tests for apps-manifest.json and ADB guards."""

from __future__ import annotations

import json
from pathlib import Path
import re

import pytest

from mobile_use_eval.adb import (
    CALENDAR_PACKAGE,
    FORBIDDEN_PM_CLEAR_PACKAGES,
    AdbClient,
    SetupError,
    parse_dumpsys_package,
)

MANIFEST_PATH = Path(__file__).resolve().parents[1] / "apps-manifest.json"


def test_manifest_integrity_and_policy() -> None:
    assert MANIFEST_PATH.is_file()
    manifest = json.loads(MANIFEST_PATH.read_text(encoding="utf-8"))

    apps = manifest["apps"]
    assert len(apps) == 5
    by_pkg = {app["package"]: app for app in apps}
    assert set(by_pkg.keys()) == {
        "net.gsantner.markor",
        "org.fossify.calendar",
        "org.tasks",
        "org.kiwix.kiwixmobile.standalone",
        "org.videolan.vlc",
    }

    for app in apps:
        assert re.match(r"^[0-9a-f]{64}$", app["sha256"]), app["id"]
        assert int(app["size"]) > 0
        assert int(app["version_code"]) > 0

    assert by_pkg["net.gsantner.markor"]["allow_pm_clear"] is False
    assert by_pkg["org.kiwix.kiwixmobile.standalone"]["allow_pm_clear"] is False
    assert by_pkg["org.videolan.vlc"]["allow_pm_clear"] is False
    assert by_pkg["org.fossify.calendar"]["allow_pm_clear"] is True
    assert by_pkg["org.tasks"]["allow_pm_clear"] is True

    cal_forbidden = set(by_pkg["org.fossify.calendar"]["forbidden_permissions"])
    assert {
        "android.permission.READ_CALENDAR",
        "android.permission.WRITE_CALENDAR",
    } <= cal_forbidden

    assets = manifest["assets"]
    assert len(assets) == 2
    for asset in assets:
        assert re.match(r"^[0-9a-f]{64}$", asset["sha256"]), asset["id"]

    companion = manifest["companion"]
    assert companion["package"] == "com.mobileuse.probe"
    assert set(companion["required_permissions"]) == {
        "org.tasks.permission.READ_TASKS",
        "org.tasks.permission.WRITE_TASKS",
    }


def test_pm_clear_refuses_forbidden_packages() -> None:
    adb = AdbClient(device="dummy")
    for pkg in FORBIDDEN_PM_CLEAR_PACKAGES:
        with pytest.raises(SetupError, match="strictly forbidden"):
            adb.pm_clear(pkg)


def test_reverse_calendar_system_permission_guard(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    """Reverse control #2: READ_CALENDAR or WRITE_CALENDAR granted=true must abort."""
    dumpsys_granted = (
        "Package [org.fossify.calendar] (1234):\n"
        "  versionCode=25 minSdk=23 targetSdk=36\n"
        "  versionName=1.12.2\n"
        "  runtime permissions:\n"
        "    android.permission.POST_NOTIFICATIONS: granted=true\n"
        "    android.permission.READ_CALENDAR: granted=true\n"
        "    android.permission.WRITE_CALENDAR: granted=false\n"
    )
    adb = AdbClient(device="dummy")
    monkeypatch.setattr(
        adb,
        "get_package_info",
        lambda pkg: parse_dumpsys_package(pkg, dumpsys_granted),
    )
    with pytest.raises(SetupError, match="READ_CALENDAR"):
        adb.check_calendar_isolated(CALENDAR_PACKAGE)

    dumpsys_write_granted = dumpsys_granted.replace(
        "READ_CALENDAR: granted=true", "READ_CALENDAR: granted=false"
    ).replace("WRITE_CALENDAR: granted=false", "WRITE_CALENDAR: granted=true")
    monkeypatch.setattr(
        adb,
        "get_package_info",
        lambda pkg: parse_dumpsys_package(pkg, dumpsys_write_granted),
    )
    with pytest.raises(SetupError, match="WRITE_CALENDAR"):
        adb.check_calendar_isolated(CALENDAR_PACKAGE)
