"""Typed ADB helpers for benchmark preflight, state reset, and Oracle readback."""

from __future__ import annotations

import json
import re
import shlex
import subprocess
import tempfile
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

MARKOR_PACKAGE = "net.gsantner.markor"
MARKOR_DIR = "/sdcard/Documents/markor"
CALENDAR_PACKAGE = "org.fossify.calendar"
TASKS_PACKAGE = "org.tasks"
KIWIX_PACKAGE = "org.kiwix.kiwixmobile.standalone"
VLC_PACKAGE = "org.videolan.vlc"
PROBE_PACKAGE = "com.mobileuse.probe"

BENCH_FILE_AUTHORITY = "com.mobileuse.probe.benchfiles"
BRIDGE_RECEIVER = "com.mobileuse.probe/.BenchTasksBridgeReceiver"
ACTION_QUERY_TASKS = "com.mobileuse.probe.action.BENCH_QUERY_TASKS"
ACTION_SEED_TASKS = "com.mobileuse.probe.action.BENCH_SEED_TASKS"
ACTION_CREATE_LIST = "com.mobileuse.probe.action.BENCH_CREATE_LIST"

FORBIDDEN_PM_CLEAR_PACKAGES = frozenset(
    {
        MARKOR_PACKAGE,
        KIWIX_PACKAGE,
        VLC_PACKAGE,
    }
)

_VERSION_CODE_RE = re.compile(r"versionCode=(\d+)")
_VERSION_NAME_RE = re.compile(r"versionName=([^\s]+)")
_PERM_GRANTED_RE = re.compile(
    r"^\s*([A-Za-z0-9_.]+):\s*granted=(true|false)\b", re.MULTILINE
)
_BROADCAST_RESULT_RE = re.compile(r"Broadcast completed:\s*result=(-?\d+)")


class AdbError(RuntimeError):
    """Base error raised for ADB execution failures."""


class SetupError(AdbError):
    """Raised when device preconditions, permissions, or resets fail."""


@dataclass(frozen=True)
class DeviceInfo:
    """Verified target Android device properties."""

    serial: str
    abi: str
    sdk: int
    model: str
    local_date: str


@dataclass(frozen=True)
class PackageInfo:
    """Parsed `dumpsys package` metadata for an installed Android package."""

    package: str
    installed: bool
    version_name: str | None = None
    version_code: int | None = None
    runtime_permissions: dict[str, bool] = field(default_factory=dict)


def parse_dumpsys_package(pkg: str, dump: str) -> PackageInfo:
    """Parse `dumpsys package <pkg>` output into a PackageInfo structure."""
    if not dump or "Unable to find package:" in dump or f"Package [{pkg}]" not in dump:
        return PackageInfo(package=pkg, installed=False)

    version_code_match = _VERSION_CODE_RE.search(dump)
    version_name_match = _VERSION_NAME_RE.search(dump)
    perms: dict[str, bool] = {}
    for match in _PERM_GRANTED_RE.finditer(dump):
        perms[match.group(1)] = match.group(2) == "true"

    return PackageInfo(
        package=pkg,
        installed=True,
        version_name=version_name_match.group(1) if version_name_match else None,
        version_code=int(version_code_match.group(1)) if version_code_match else None,
        runtime_permissions=perms,
    )


def parse_vlc_idle(media_session_dump: str, services_dump: str) -> tuple[bool, str]:
    """Evaluate `dumpsys media_session` and `dumpsys activity services` for VLC playback."""
    active_session_reasons: list[str] = []
    in_vlc_session = False
    for raw_line in media_session_dump.splitlines():
        line = raw_line.strip()
        if not line:
            continue
        if VLC_PACKAGE in line and ("Session" in line or line.startswith(VLC_PACKAGE)):
            in_vlc_session = True
        elif re.match(r"^[A-Za-z0-9_.]+/[A-Za-z0-9_.$]+", line) and VLC_PACKAGE not in line:
            in_vlc_session = False

        if in_vlc_session:
            if "active=true" in line:
                active_session_reasons.append("media_session active=true")
            if re.search(r"PlaybackState\s*\{[^}]*\bstate=(?:3|4|5|6|PLAYING|BUFFERING)\b", line):
                active_session_reasons.append(f"media_session playing ({line})")

    if active_session_reasons:
        return False, "; ".join(active_session_reasons)

    in_vlc_service = False
    for raw_line in services_dump.splitlines():
        line = raw_line.strip()
        if "ServiceRecord{" in line:
            in_vlc_service = VLC_PACKAGE in line
        if in_vlc_service:
            if "isForeground=true" in line:
                return False, "VLC foreground service still running"
            if "PlaybackService" in line and "app=ProcessRecord{" in line:
                return False, "VLC PlaybackService process still attached"

    return True, "vlc idle"


def _validate_single_filename(filename: str, *, required_suffix: str | None = None) -> str:
    if (
        not filename
        or filename in (".", "..")
        or "/" in filename
        or "\\" in filename
        or "\x00" in filename
        or ".." in filename
    ):
        raise ValueError(f"Invalid filename: {filename!r}")
    if required_suffix and not filename.lower().endswith(required_suffix.lower()):
        raise ValueError(f"Filename {filename!r} must end with {required_suffix!r}")
    return filename


class AdbClient:
    """Typed ADB client for benchmark setup, reset, and deterministic verification."""

    def __init__(self, device: str | None = None, adb_bin: str = "adb") -> None:
        self.device = device
        self.adb_bin = adb_bin

    def _base_cmd(self, *, include_device: bool = True) -> list[str]:
        cmd = [self.adb_bin]
        if include_device and self.device:
            cmd.extend(["-s", self.device])
        return cmd

    def _run(
        self,
        *args: str,
        input_bytes: bytes | None = None,
        check: bool = True,
        timeout: float = 30.0,
        include_device: bool = True,
    ) -> subprocess.CompletedProcess[bytes]:
        cmd = self._base_cmd(include_device=include_device) + list(args)
        try:
            proc = subprocess.run(
                cmd,
                input=input_bytes,
                capture_output=True,
                timeout=timeout,
                check=False,
            )
        except OSError as exc:
            raise AdbError(f"Failed to invoke {cmd[0]}: {exc}") from exc
        except subprocess.TimeoutExpired as exc:
            raise AdbError(f"ADB command timed out after {timeout}s: {' '.join(cmd)}") from exc

        if check and proc.returncode != 0:
            stderr = proc.stderr.decode("utf-8", errors="replace").strip()
            stdout = proc.stdout.decode("utf-8", errors="replace").strip()
            detail = stderr or stdout or f"exit code {proc.returncode}"
            raise AdbError(f"ADB command failed ({' '.join(cmd)}): {detail}")
        return proc

    def _run_text(
        self,
        *args: str,
        input_bytes: bytes | None = None,
        check: bool = True,
        timeout: float = 30.0,
        include_device: bool = True,
    ) -> str:
        proc = self._run(
            *args,
            input_bytes=input_bytes,
            check=check,
            timeout=timeout,
            include_device=include_device,
        )
        return proc.stdout.decode("utf-8", errors="replace")

    def shell(
        self,
        *args: str,
        input_bytes: bytes | None = None,
        check: bool = True,
        timeout: float = 30.0,
    ) -> str:
        return self._run_text(
            "shell", *args, input_bytes=input_bytes, check=check, timeout=timeout
        )

    def check_device(self) -> DeviceInfo:
        """Verify target device is online, arm64-v8a, and SDK >= 36."""
        devices_out = self._run_text("devices", include_device=False)
        online: list[str] = []
        for line in devices_out.splitlines():
            match = re.match(r"^(\S+)\s+device\s*$", line.strip())
            if match:
                online.append(match.group(1))

        if self.device:
            if self.device not in online:
                raise SetupError(
                    f"Requested device {self.device!r} is not online (online={online})"
                )
            serial = self.device
        else:
            if not online:
                raise SetupError("No online ADB devices found")
            if len(online) > 1:
                raise SetupError(
                    f"Multiple ADB devices online ({online}); pass explicit device serial"
                )
            serial = online[0]

        abi = self._run_text(
            "-s", serial, "shell", "getprop", "ro.product.cpu.abi", include_device=False
        ).strip()
        abilist = self._run_text(
            "-s", serial, "shell", "getprop", "ro.product.cpu.abilist", include_device=False
        ).strip()
        sdk_raw = self._run_text(
            "-s", serial, "shell", "getprop", "ro.build.version.sdk", include_device=False
        ).strip()
        model = self._run_text(
            "-s", serial, "shell", "getprop", "ro.product.model", include_device=False
        ).strip()
        local_date = self._run_text(
            "-s", serial, "shell", "date", "+%F", include_device=False
        ).strip()

        try:
            sdk = int(sdk_raw)
        except ValueError as exc:
            raise SetupError(f"Invalid Android SDK version from device: {sdk_raw!r}") from exc

        if abi != "arm64-v8a" and "arm64-v8a" not in abilist.split(","):
            raise SetupError(
                f"Unsupported ABI abi={abi!r} abilist={abilist!r} (expected arm64-v8a)"
            )
        if sdk < 36:
            raise SetupError(f"Unsupported Android SDK API level {sdk} (expected >= 36)")
        if not re.match(r"^\d{4}-\d{2}-\d{2}$", local_date):
            raise SetupError(f"Unexpected device local date format: {local_date!r}")

        return DeviceInfo(
            serial=serial,
            abi=abi,
            sdk=sdk,
            model=model,
            local_date=local_date,
        )

    def get_package_info(self, pkg: str) -> PackageInfo:
        """Query `dumpsys package <pkg>` and parse version and permission flags."""
        dump = self.shell("dumpsys", "package", pkg)
        return parse_dumpsys_package(pkg, dump)

    def check_calendar_isolated(self, pkg: str = CALENDAR_PACKAGE) -> PackageInfo:
        """Verify Fossify Calendar does NOT hold READ_CALENDAR or WRITE_CALENDAR."""
        info = self.get_package_info(pkg)
        if not info.installed:
            raise SetupError(f"Package not installed: {pkg}")
        for perm in (
            "android.permission.READ_CALENDAR",
            "android.permission.WRITE_CALENDAR",
        ):
            if info.runtime_permissions.get(perm, False):
                raise SetupError(
                    f"Privacy guard violation: {pkg} has {perm} granted=true; "
                    "must remain granted=false to protect user calendars"
                )
        return info

    def force_stop(self, pkg: str) -> None:
        self.shell("am", "force-stop", pkg)

    def pm_clear(self, pkg: str) -> None:
        if pkg in FORBIDDEN_PM_CLEAR_PACKAGES:
            raise SetupError(
                f"pm clear is strictly forbidden for {pkg} to preserve onboarding and directory isolation"
            )
        out = self.shell("pm", "clear", pkg).strip()
        if "Success" not in out:
            raise SetupError(f"pm clear {pkg} failed: {out}")

    def pm_grant(self, pkg: str, perm: str) -> None:
        self.shell("pm", "grant", pkg, perm)

    def get_appops(self, pkg: str, op: str) -> str:
        return self.shell("cmd", "appops", "get", pkg, op).strip()

    def reset_markor_dir(self, files: dict[str, str] | None = None) -> None:
        """Clear and recreate /sdcard/Documents/markor/ and push UTF-8 seed files."""
        appops = self.get_appops(MARKOR_PACKAGE, "MANAGE_EXTERNAL_STORAGE")
        if not re.search(r":\s*allow\b", appops):
            raise SetupError(
                f"{MARKOR_PACKAGE} MANAGE_EXTERNAL_STORAGE is not allowed: {appops!r}"
            )

        validated: dict[str, str] = {}
        for filename, content in (files or {}).items():
            clean_name = _validate_single_filename(filename)
            validated[clean_name] = content

        self.force_stop(MARKOR_PACKAGE)
        self.shell("rm", "-rf", MARKOR_DIR)
        self.shell("mkdir", "-p", MARKOR_DIR)

        if validated:
            with tempfile.TemporaryDirectory() as tmpdir:
                tmp_root = Path(tmpdir)
                for clean_name, content in validated.items():
                    local_file = tmp_root / clean_name
                    local_file.write_bytes(content.encode("utf-8"))
                    self._run("push", str(local_file), f"{MARKOR_DIR}/{clean_name}")

    def read_markor_files(self) -> dict[str, bytes]:
        """Read all regular files strictly within /sdcard/Documents/markor/."""
        listing = self.shell(
            f"if [ -d {shlex.quote(MARKOR_DIR)} ]; then ls -1A {shlex.quote(MARKOR_DIR)}; fi"
        )
        names = [line.strip() for line in listing.splitlines() if line.strip()]
        if not names:
            return {}

        result: dict[str, bytes] = {}
        with tempfile.TemporaryDirectory() as tmpdir:
            tmp_root = Path(tmpdir)
            for name in names:
                clean_name = _validate_single_filename(name)
                local_file = tmp_root / clean_name
                self._run("pull", f"{MARKOR_DIR}/{clean_name}", str(local_file))
                result[clean_name] = local_file.read_bytes()
        return result

    def reset_tasks_app(self) -> None:
        """Reset Tasks.org cleanly and grant POST_NOTIFICATIONS.

        Note: On Android 16, `pm clear org.tasks` leaves `org.tasks` in
        `stopped=true`, so external ContentProvider calls fail/return null until
        `org.tasks` is launched once in virtual display (`stopped=false`).
        Callers must warm `org.tasks` via MCP `app(open)` before `seed_tasks()`.
        """
        self.force_stop(TASKS_PACKAGE)
        self.pm_clear(TASKS_PACKAGE)
        self.pm_grant(TASKS_PACKAGE, "android.permission.POST_NOTIFICATIONS")

    def _run_tasks_bridge(
        self,
        action: str,
        *,
        extras: list[str] | None = None,
        seed_payload: dict[str, Any] | None = None,
    ) -> dict[str, Any]:
        if seed_payload is not None:
            payload_bytes = json.dumps(seed_payload, ensure_ascii=False).encode("utf-8")
            remote_cmd = (
                f"run-as {shlex.quote(PROBE_PACKAGE)} sh -c "
                f"{shlex.quote('mkdir -p files && cat > files/bench-tasks-seed.json')}"
            )
            self.shell(remote_cmd, input_bytes=payload_bytes)

        cmd_args = [
            "am",
            "broadcast",
            "-a",
            action,
            "-n",
            BRIDGE_RECEIVER,
        ]
        if extras:
            cmd_args.extend(extras)
        broadcast_cmd = " ".join(shlex.quote(arg) for arg in cmd_args)
        broadcast_out = self.shell(broadcast_cmd, timeout=60.0)
        res_match = _BROADCAST_RESULT_RE.search(broadcast_out)
        if not res_match or int(res_match.group(1)) != -1:
            raise SetupError(
                f"Tasks bridge broadcast {action} did not return RESULT_OK (-1): {broadcast_out.strip()}"
            )

        raw_proc = self._run(
            "exec-out",
            "run-as",
            PROBE_PACKAGE,
            "cat",
            "files/bench-tasks-result.json",
            timeout=30.0,
        )
        raw_text = raw_proc.stdout.decode("utf-8", errors="replace").strip()
        try:
            data = json.loads(raw_text)
        except ValueError as exc:
            raise SetupError(
                f"Tasks bridge {action} produced invalid JSON in files/bench-tasks-result.json"
            ) from exc

        if not isinstance(data, dict) or not data.get("ok"):
            err_code = data.get("error") if isinstance(data, dict) else "unknown"
            detail = data.get("detail") if isinstance(data, dict) else raw_text
            raise SetupError(f"Tasks bridge {action} failed ({err_code}): {detail}")
        return data

    def seed_tasks(self, payload: dict[str, Any]) -> dict[str, Any]:
        """Seed lists and tasks into Tasks.org via BenchTasksBridgeReceiver."""
        return self._run_tasks_bridge(ACTION_SEED_TASKS, seed_payload=payload)

    def create_tasks_list(self, list_name: str) -> dict[str, Any]:
        """Create a list in Tasks.org via BenchTasksBridgeReceiver."""
        return self._run_tasks_bridge(
            ACTION_CREATE_LIST, extras=["--es", "list_name", list_name]
        )

    def query_tasks(
        self, *, include_deleted: bool = False, probe_api: bool = False
    ) -> dict[str, Any]:
        """Query all lists and tasks from Tasks.org via BenchTasksBridgeReceiver."""
        extras: list[str] = []
        if include_deleted:
            extras.extend(["--ez", "include_deleted", "true"])
        if probe_api:
            extras.extend(["--ez", "probe_api", "true"])
        return self._run_tasks_bridge(ACTION_QUERY_TASKS, extras=extras or None)

    def reset_calendar_app(self) -> None:
        """Reset Fossify Calendar cleanly and enforce system calendar isolation."""
        self.force_stop(CALENDAR_PACKAGE)
        self.pm_clear(CALENDAR_PACKAGE)
        self.pm_grant(CALENDAR_PACKAGE, "android.permission.POST_NOTIFICATIONS")
        self.check_calendar_isolated(CALENDAR_PACKAGE)

    def stage_ics_for_probe(self, filename: str, ics_content: str) -> str:
        """Push an .ics file to com.mobileuse.probe files/bench-ics/ and return content URI."""
        clean_name = _validate_single_filename(filename, required_suffix=".ics")
        inner_cmd = f"mkdir -p files/bench-ics && cat > {shlex.quote(f'files/bench-ics/{clean_name}')}"
        remote_cmd = f"run-as {shlex.quote(PROBE_PACKAGE)} sh -c {shlex.quote(inner_cmd)}"
        self.shell(remote_cmd, input_bytes=ics_content.encode("utf-8"))
        return f"content://{BENCH_FILE_AUTHORITY}/{clean_name}"

    def check_vlc_idle(self) -> tuple[bool, str]:
        """Check that VLC has no active media session or foreground playback service."""
        media_dump = self.shell("dumpsys", "media_session")
        services_dump = self.shell("dumpsys", "activity", "services", VLC_PACKAGE)
        return parse_vlc_idle(media_dump, services_dump)
