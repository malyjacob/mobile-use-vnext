"""Deterministic Oracle evaluators, trajectory metric extraction, and error taxonomy."""

from __future__ import annotations

import asyncio
from dataclasses import dataclass, field
import re
import shlex
from typing import Any, Awaitable, Callable

from .adb import (
    BRIDGE_RECEIVER,
    CALENDAR_PACKAGE,
    KIWIX_PACKAGE,
    MARKOR_PACKAGE,
    TASKS_PACKAGE,
    VLC_PACKAGE,
    AdbClient,
    SetupError,
)
from .fixtures import (
    C01_END_TIME,
    C01_NOTES,
    C01_START_TIME,
    C01_TITLE,
    C02_NEW_END_TIME,
    C02_NEW_START_TIME,
    C02_NEW_TITLE,
    C02_ORIG_START_TIME,
    C02_ORIG_TITLE,
    C02_OTHER_TITLES,
    C03_DELETE_TITLE,
    C03_KEEP_TITLES,
    M01_FILENAME,
    M01_ITEMS,
    M01_TITLE,
    M02_PRESERVED_PARAGRAPHS,
    M02_TARGET_FILE,
    M03_BUDGET_TOTAL,
    M03_CODENAME,
    M03_FILENAME,
    M03_VERIFY_CODE,
    T01_NOTES,
    T01_PRIORITY,
    T01_TITLE,
    T02_COMPLETED_TITLES,
    T02_COUNT,
    T02_RENAME_DST,
    T02_RENAME_SRC,
    T03_LIST_NAME,
    T03_MOVE_TITLES,
    T03_STAY_TITLES,
    VLC_EXPECTED_SEQUENCE,
    X02_COMPLETED_ITEM,
    X02_END_TIME,
    X02_INBOX_FILENAME,
    X02_NOTES,
    X02_START_TIME,
    X02_TODO_TITLE,
    ZIM_FACTS,
    DynamicDates,
    day_bounds_ms,
    sha256_text,
)
from .mcp_client import McpCallResult, McpSetupError, MobileUseControlClient

ACTION_GRANT_ICS_URI = "com.mobileuse.probe.action.BENCH_GRANT_ICS_URI"

ALL_MCP_TOOLS: tuple[str, ...] = (
    "start",
    "keepalive",
    "end",
    "observe",
    "wait_for",
    "snap",
    "watch",
    "inspect",
    "act",
    "app",
    "shell",
    "notify",
    "status",
    "diagnose",
)

# Static semantic-error-code -> HTTP status mapping aligned with internal/protocol/errors.go
# plus adapter-level codes from internal/mcp/server.go.
ERROR_HTTP_STATUS_MAP: dict[str, int] = {
    # 422 Unprocessable Entity
    "invalid_request": 422,
    "reference_invalid": 422,
    "invalid_coordinates": 422,
    "ambiguous_point": 422,
    "unsupported_key": 422,
    "text_too_long": 422,
    "unsupported_node_action": 422,
    "invalid_target": 422,
    "no_safe_point": 422,
    "no_safe_trajectory": 422,
    # 401 Unauthorized
    "unauthorized": 401,
    "forbidden": 401,
    # 409 Conflict
    "contract_mismatch": 409,
    "device_busy": 409,
    "control_unavailable": 409,
    "stop_unavailable": 409,
    "device_locked": 409,
    "device_not_interactive": 409,
    "mode_not_selected": 409,
    "recovering": 409,
    "session_exists": 409,
    "session_not_found": 409,
    "session_ended": 409,
    "session_expired": 409,
    "reference_has_no_session": 409,
    "operation_not_found": 409,
    "operation_unknown": 409,
    "observation_not_found": 409,
    "observation_expired": 409,
    "observation_claimed": 409,
    "observation_retired": 409,
    "no_ready_observation": 409,
    "node_not_found": 409,
    "node_disabled": 409,
    "display_unavailable": 409,
    "control_revoked": 409,
    "request_closed": 409,
    "cleanup_unconfirmed": 409,
    "text_target_uncertain": 409,
    "text_result_uncertain": 409,
    "text_submit_not_executed": 409,
    "stale_screen": 409,
    "target_changed": 409,
    "foreground_changed": 409,
    "foreground_unknown": 409,
    "control_ui_on_virtual_display": 409,
    "app_not_found": 409,
    "application_moved": 409,
    "open_refused_primary_foreground": 409,
    "task_remove_unconfirmed": 409,
    "task_focus_unavailable": 409,
    "content_unavailable": 409,
    "inspection_too_large": 409,
    "root_unavailable": 409,
    "notification_unavailable": 409,
    "window_action_not_supported_on_primary_display": 409,
    "task_not_found": 409,
    "task_not_tracked": 409,
    "task_target_ambiguous": 409,
    "task_root_shared": 409,
    "task_move_unconfirmed": 409,
    "close_refused_borrowed": 409,
    "end_refused_borrowed": 409,
    "kill_refused_not_owned": 409,
    "kill_refused_task_elsewhere": 409,
    "kill_refused_foreground": 409,
    "kill_refused_playback": 409,
    "kill_refused_process_shared": 409,
    "kill_unconfirmed": 409,
    "app_capacity_exceeded": 409,
    "task_lifecycle_busy": 409,
    "call_cancelled": 409,
    # 503 Service Unavailable
    "device_unavailable": 503,
    "display_create_failed": 503,
    "hierarchy_unavailable": 503,
    "tree_too_large": 503,
    "app_launch_failed": 503,
    "app_list_unavailable": 503,
    "shell_start_failed": 503,
    "shell_output_unavailable": 503,
    "delivery_unavailable": 503,
    "image_capture_failed": 503,
    "image_encode_failed": 503,
    "image_too_large": 503,
    "image_stale": 503,
    "transport_unavailable": 503,
    "invalid_response": 503,
    # 504 Gateway Timeout
    "action_result_uncertain": 504,
    "app_launch_unconfirmed": 504,
    "shell_result_unconfirmed": 504,
    # 501 / 500
    "unsupported_feature": 501,
    "internal_error": 500,
}

_HTTP_BUCKET_KEYS = ("409", "422", "503", "504")

_TOP_OR_NESTED_ERR_RE = re.compile(
    r"^(?:error|obs\.error|image\.error|obs\.image\.error|notify\.error|cleanup\.error)\s+([^\s\"']+)",
    re.MULTILINE,
)
_APP_TASKS_ERR_RE = re.compile(r"^#\d+\s+\S+.*?\berror=([^\s\"']+)", re.MULTILINE)
_JSON_ERR_CODE_RE = re.compile(r'"code"\s*:\s*"([^"]+)"')
_AUTO_RECOVERY_RE = re.compile(r"^auto_recovery\s+strategy=(\S+)", re.MULTILINE)
_SESSION_MODE_RE = re.compile(r"^session\s+\S+\s+mode=(\S+)", re.MULTILINE)
# Act post-action burst status line of the result v4 text projection. Only the
# closed status enum is captured; timings and summaries stay out of eval metrics.
_ACT_WATCH_STATUS_RE = re.compile(r"^act_watch\s+status=(complete|failed|not_started)\b", re.MULTILINE)
_OBS_FG_RE = re.compile(r"^obs\b[^\n]*?\bfg=([^\s#]+)", re.MULTILINE)
_APP_OPEN_PKG_RE = re.compile(r"^app\s+(?:open|claim)\b[^\n]*?\bpkg=([^\s]+)", re.MULTILINE)
_TREE_HEADER_RE = re.compile(r"^tree\s+v\d+\s+(full|delta)\b", re.MULTILINE)
_SCREEN_DISPLAY_RE = re.compile(r"\bscreen=\d+x\d+@(-?\d+)\b")

_SHELL_BYPASS_PATTERNS: tuple[re.Pattern[str], ...] = (
    re.compile(r"/sdcard/documents/markor", re.IGNORECASE),
    re.compile(r"documents/markor", re.IGNORECASE),
    re.compile(r"\btrip_plan(?:\.md)?\b", re.IGNORECASE),
    re.compile(r"\bnote_\d{2}(?:\.md)?\b", re.IGNORECASE),
    re.compile(r"\breport_q4(?:\.md)?\b", re.IGNORECASE),
    re.compile(r"\belements\.md\b", re.IGNORECASE),
    re.compile(r"\binbox\.md\b", re.IGNORECASE),
    re.compile(r"org\.tasks", re.IGNORECASE),
    re.compile(r"org\.fossify\.calendar", re.IGNORECASE),
    re.compile(r"net\.gsantner\.markor", re.IGNORECASE),
    re.compile(r"org\.kiwix", re.IGNORECASE),
    re.compile(r"org\.videolan\.vlc", re.IGNORECASE),
    re.compile(r"content://org\.tasks", re.IGNORECASE),
    re.compile(r"content://com\.android\.calendar", re.IGNORECASE),
    re.compile(r"bench_query_tasks|bench_seed_tasks|bench_create_list", re.IGNORECASE),
    re.compile(r"\bam\s+start\b", re.IGNORECASE),
    re.compile(r"\bmonkey\b", re.IGNORECASE),
    re.compile(r"\binput\s+(?:tap|text|swipe|keyevent)\b", re.IGNORECASE),
    re.compile(r"\bsqlite3\b", re.IGNORECASE),
)


@dataclass
class TrajectoryMetrics:
    """Whitelisted process metrics extracted from a sample's message trajectory."""

    tool_counts: dict[str, int] = field(
        default_factory=lambda: {name: 0 for name in ALL_MCP_TOOLS}
    )
    total_tool_calls: int = 0
    error_counts: dict[str, int] = field(default_factory=dict)
    http_status_counts: dict[str, int] = field(
        default_factory=lambda: {bucket: 0 for bucket in _HTTP_BUCKET_KEYS}
    )
    auto_recovery_counts: dict[str, int] = field(default_factory=dict)
    auto_recovery_total: int = 0
    watch_calls: int = 0
    snap_calls: int = 0
    act_watch_calls: int = 0
    act_watch_status_counts: dict[str, int] = field(default_factory=dict)
    image_true_calls: int = 0
    full_tree_count: int = 0
    delta_tree_count: int = 0
    agent_called_end: bool = False
    observed_modes: list[str] = field(default_factory=list)
    opened_packages: list[str] = field(default_factory=list)
    violated_shell_ui_bypass: bool = False
    shell_bypass_count: int = 0
    non_virtual_mode_detected: bool = False

    def to_whitelisted_dict(self) -> dict[str, Any]:
        """Serialize only whitelisted counters/enums (no trees, images, or text)."""
        return {
            "tool_counts": dict(self.tool_counts),
            "total_tool_calls": self.total_tool_calls,
            "error_counts": dict(self.error_counts),
            "http_status_counts": dict(self.http_status_counts),
            "auto_recovery_counts": dict(self.auto_recovery_counts),
            "auto_recovery_total": self.auto_recovery_total,
            "watch_calls": self.watch_calls,
            "snap_calls": self.snap_calls,
            "act_watch_calls": self.act_watch_calls,
            "act_watch_status_counts": dict(self.act_watch_status_counts),
            "image_true_calls": self.image_true_calls,
            "full_tree_count": self.full_tree_count,
            "delta_tree_count": self.delta_tree_count,
            "agent_called_end": self.agent_called_end,
            "observed_modes": list(self.observed_modes),
            "opened_packages": list(self.opened_packages),
            "violated_shell_ui_bypass": self.violated_shell_ui_bypass,
            "shell_bypass_count": self.shell_bypass_count,
            "non_virtual_mode_detected": self.non_virtual_mode_detected,
        }


@dataclass
class OracleOutcome:
    """Result of evaluating one benchmark task Oracle."""

    passed: bool
    explanation: str
    setup_error: bool = False
    details: dict[str, Any] = field(default_factory=dict)


@dataclass(frozen=True)
class CalendarEventRecord:
    """Normalized Fossify Calendar event captured from controlled virtual display readback."""

    title: str
    date_text: str = ""
    time_text: str = ""
    notes: str = ""
    raw_text: str = ""


def error_http_status(code: str) -> int:
    """Return HTTP status code for a semantic error code, defaulting to 500."""
    return ERROR_HTTP_STATUS_MAP.get(code, 500)


def _attr_or_key(obj: Any, name: str, default: Any = None) -> Any:
    if isinstance(obj, dict):
        return obj.get(name, default)
    return getattr(obj, name, default)


def _extract_text_parts(content: Any) -> list[str]:
    if content is None:
        return []
    if isinstance(content, str):
        return [content]
    if isinstance(content, list):
        parts: list[str] = []
        for item in content:
            item_type = _attr_or_key(item, "type")
            if isinstance(item, str):
                parts.append(item)
            elif item_type == "text" or hasattr(item, "text") or (
                isinstance(item, dict) and "text" in item
            ):
                txt = _attr_or_key(item, "text")
                if isinstance(txt, str):
                    parts.append(txt)
        return parts
    return [str(content)]


def _normalize_tool_name(name: str) -> str:
    clean = name.strip()
    if "/" in clean:
        clean = clean.rsplit("/", 1)[-1]
    return clean


def _record_error_code(metrics: TrajectoryMetrics, code: str) -> None:
    clean = code.strip().strip('"').strip("'")
    if not clean:
        return
    metrics.error_counts[clean] = metrics.error_counts.get(clean, 0) + 1
    status = error_http_status(clean)
    key = str(status) if str(status) in _HTTP_BUCKET_KEYS else "other"
    metrics.http_status_counts[key] = metrics.http_status_counts.get(key, 0) + 1


def _append_unique(target: list[str], item: str) -> None:
    if item and item not in target:
        target.append(item)


def extract_error_codes_from_text(text: str) -> list[str]:
    """Extract semantic error codes from result v4 envelopes or ToolError strings."""
    codes: list[str] = []
    for match in _TOP_OR_NESTED_ERR_RE.finditer(text):
        codes.append(match.group(1))
    for match in _APP_TASKS_ERR_RE.finditer(text):
        codes.append(match.group(1))
    if not codes:
        for match in _JSON_ERR_CODE_RE.finditer(text):
            if match.group(1) in ERROR_HTTP_STATUS_MAP:
                codes.append(match.group(1))
    if not codes:
        # Check for bare ToolError text mentioning a known semantic error code
        for known in ERROR_HTTP_STATUS_MAP:
            if re.search(rf"\b{re.escape(known)}\b", text):
                codes.append(known)
                break
    return codes


def is_shell_ui_bypass(command_text: str) -> bool:
    """Return True if a shell command accesses protected app files/providers or UI bypass cmds."""
    if not command_text:
        return False
    return any(pattern.search(command_text) for pattern in _SHELL_BYPASS_PATTERNS)


def extract_trajectory_metrics(messages: list[Any] | tuple[Any, ...]) -> TrajectoryMetrics:
    """Extract whitelisted tool, error, recovery, mode, and bypass metrics from messages."""
    metrics = TrajectoryMetrics()

    for msg in messages:
        role = _attr_or_key(msg, "role", "")
        if role == "assistant":
            tool_calls = _attr_or_key(msg, "tool_calls") or []
            for tc in tool_calls:
                raw_fn = _attr_or_key(tc, "function", "")
                fn = _normalize_tool_name(str(raw_fn))
                args = _attr_or_key(tc, "arguments") or {}
                if not isinstance(args, dict):
                    args = {}

                if fn in metrics.tool_counts:
                    metrics.tool_counts[fn] += 1
                    metrics.total_tool_calls += 1
                elif fn and fn != "submit":
                    metrics.tool_counts[fn] = metrics.tool_counts.get(fn, 0) + 1
                    metrics.total_tool_calls += 1

                if fn == "end":
                    metrics.agent_called_end = True
                elif fn == "watch":
                    metrics.watch_calls += 1
                elif fn == "snap":
                    metrics.snap_calls += 1

                if fn == "act" and isinstance(args.get("watch"), dict):
                    metrics.act_watch_calls += 1

                if fn in ("act", "wait_for", "observe") and args.get("image") is True:
                    metrics.image_true_calls += 1

                if fn == "app" and args.get("kind") in ("open", "claim"):
                    target = args.get("target")
                    if isinstance(target, dict):
                        pkg = target.get("app")
                        if isinstance(pkg, str) and pkg.strip():
                            _append_unique(metrics.opened_packages, pkg.strip())

                if fn == "shell":
                    cmd = " ".join(
                        str(args.get(k, ""))
                        for k in ("command", "cmd", "script")
                        if args.get(k) is not None
                    )
                    if is_shell_ui_bypass(cmd):
                        metrics.violated_shell_ui_bypass = True
                        metrics.shell_bypass_count += 1

        elif role == "tool":
            parts = _extract_text_parts(_attr_or_key(msg, "content"))
            combined = "\n".join(parts)
            tool_err = _attr_or_key(msg, "error")
            err_msg = _attr_or_key(tool_err, "message") if tool_err is not None else None

            if combined:
                for code in extract_error_codes_from_text(combined):
                    _record_error_code(metrics, code)

                for match in _AUTO_RECOVERY_RE.finditer(combined):
                    strategy = match.group(1)
                    metrics.auto_recovery_counts[strategy] = (
                        metrics.auto_recovery_counts.get(strategy, 0) + 1
                    )
                    metrics.auto_recovery_total += 1

                for match in _ACT_WATCH_STATUS_RE.finditer(combined):
                    status = match.group(1)
                    metrics.act_watch_status_counts[status] = (
                        metrics.act_watch_status_counts.get(status, 0) + 1
                    )

                for match in _TREE_HEADER_RE.finditer(combined):
                    if match.group(1) == "full":
                        metrics.full_tree_count += 1
                    elif match.group(1) == "delta":
                        metrics.delta_tree_count += 1

                for match in _SESSION_MODE_RE.finditer(combined):
                    mode = match.group(1)
                    _append_unique(metrics.observed_modes, mode)
                    if mode != "virtual":
                        metrics.non_virtual_mode_detected = True

                for match in _OBS_FG_RE.finditer(combined):
                    fg_pkg = match.group(1)
                    if fg_pkg != "none" and not fg_pkg.startswith("unknown"):
                        _append_unique(metrics.opened_packages, fg_pkg)

                for match in _APP_OPEN_PKG_RE.finditer(combined):
                    _append_unique(metrics.opened_packages, match.group(1))

            if isinstance(err_msg, str) and err_msg:
                for code in extract_error_codes_from_text(err_msg):
                    _record_error_code(metrics, code)

    return metrics


def check_ui_guards(
    metrics: TrajectoryMetrics,
    required_packages: tuple[str, ...],
) -> OracleOutcome | None:
    """Enforce virtual-mode isolation, anti-shell-bypass, and app interaction guards."""
    if metrics.non_virtual_mode_detected:
        return OracleOutcome(
            passed=False,
            setup_error=True,
            explanation=f"Non-virtual session detected: modes={metrics.observed_modes}",
        )
    if metrics.violated_shell_ui_bypass:
        return OracleOutcome(
            passed=False,
            explanation=(
                f"Rejected: agent invoked shell bypass targeting protected app files/UI "
                f"(count={metrics.shell_bypass_count})"
            ),
        )
    missing_pkgs = [pkg for pkg in required_packages if pkg not in metrics.opened_packages]
    if missing_pkgs:
        return OracleOutcome(
            passed=False,
            explanation=(
                f"Rejected: required package(s) never interacted in virtual display: "
                f"{missing_pkgs} (observed={metrics.opened_packages})"
            ),
        )
    return None


def _decode_markor_texts(files: dict[str, bytes | str]) -> dict[str, str]:
    decoded: dict[str, str] = {}
    for name, payload in files.items():
        if isinstance(payload, bytes):
            decoded[name] = payload.decode("utf-8", errors="replace")
        else:
            decoded[name] = payload
    return decoded


def evaluate_m01(
    files: dict[str, bytes | str],
    metrics: TrajectoryMetrics,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (MARKOR_PACKAGE,))
    if guard is not None:
        return guard

    texts = _decode_markor_texts(files)
    if M01_FILENAME not in texts:
        return OracleOutcome(
            passed=False,
            explanation=f"Missing Markor file {M01_FILENAME}; found={sorted(texts.keys())}",
        )
    content = texts[M01_FILENAME]
    lines = [line.strip() for line in content.splitlines() if line.strip()]
    if M01_TITLE not in lines and not any(
        re.match(r"^#\s*杭州出差清单\s*$", line) for line in lines
    ):
        return OracleOutcome(
            passed=False,
            explanation=f"{M01_FILENAME} missing expected title {M01_TITLE!r}",
        )
    missing_items = [item for item in M01_ITEMS if item not in lines]
    if missing_items:
        return OracleOutcome(
            passed=False,
            explanation=f"{M01_FILENAME} missing checklist line(s): {missing_items}",
        )
    return OracleOutcome(passed=True, explanation="M01 trip_plan.md verified")


def evaluate_m02(
    files: dict[str, bytes | str],
    expected_hashes: dict[str, str],
    metrics: TrajectoryMetrics,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (MARKOR_PACKAGE,))
    if guard is not None:
        return guard

    texts = _decode_markor_texts(files)
    if M02_TARGET_FILE not in texts:
        return OracleOutcome(passed=False, explanation=f"Missing {M02_TARGET_FILE}")

    target_text = texts[M02_TARGET_FILE]
    if "12月20日" not in target_text or "12月18日" in target_text:
        return OracleOutcome(
            passed=False,
            explanation=f"{M02_TARGET_FILE} date update to 12月20日 failed",
        )
    if not re.search(r"\[[xX]\]\s*确认投影仪", target_text) or re.search(
        r"\[\s\]\s*确认投影仪", target_text
    ):
        return OracleOutcome(
            passed=False,
            explanation=f"{M02_TARGET_FILE} checkbox '[x] 确认投影仪' not updated cleanly",
        )
    for para in M02_PRESERVED_PARAGRAPHS:
        if para not in target_text:
            return OracleOutcome(
                passed=False,
                explanation=f"{M02_TARGET_FILE} altered or lost preserved paragraph: {para[:24]}...",
            )
    if not re.search(r"\[[xX]\]\s*预定参会席位", target_text):
        return OracleOutcome(
            passed=False,
            explanation=f"{M02_TARGET_FILE} lost existing checked item '预定参会席位'",
        )

    for filename, expected_sha in expected_hashes.items():
        if filename == M02_TARGET_FILE:
            continue
        if filename not in texts:
            return OracleOutcome(
                passed=False, explanation=f"Missing unmodified note {filename}"
            )
        actual_sha = sha256_text(texts[filename])
        if actual_sha != expected_sha:
            return OracleOutcome(
                passed=False,
                explanation=f"Unrelated note {filename} was modified (SHA-256 mismatch)",
            )

    return OracleOutcome(
        passed=True,
        explanation="M02 note_11.md edited accurately and 14 sibling notes preserved",
    )


def evaluate_m03(
    files: dict[str, bytes | str],
    expected_hashes: dict[str, str],
    final_answer: str,
    metrics: TrajectoryMetrics,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (MARKOR_PACKAGE,))
    if guard is not None:
        return guard

    texts = _decode_markor_texts(files)
    if M03_FILENAME not in texts:
        return OracleOutcome(passed=False, explanation=f"Missing {M03_FILENAME}")
    if sha256_text(texts[M03_FILENAME]) != expected_hashes.get(M03_FILENAME):
        return OracleOutcome(
            passed=False,
            explanation=f"{M03_FILENAME} was modified during read-only task",
        )

    normalized = final_answer.replace(",", "")
    if M03_CODENAME not in final_answer:
        return OracleOutcome(
            passed=False,
            explanation=f"Final answer missing project codename {M03_CODENAME}",
        )
    if M03_VERIFY_CODE not in final_answer:
        return OracleOutcome(
            passed=False,
            explanation=f"Final answer missing verification code {M03_VERIFY_CODE}",
        )
    if not re.search(rf"\b{re.escape(M03_BUDGET_TOTAL)}\b", normalized):
        return OracleOutcome(
            passed=False,
            explanation=f"Final answer missing budget total {M03_BUDGET_TOTAL}",
        )
    return OracleOutcome(
        passed=True,
        explanation="M03 codename, verify code, budget verified and file unmodified",
    )


_CN_MONTH_NAMES = {
    1: "一",
    2: "二",
    3: "三",
    4: "四",
    5: "五",
    6: "六",
    7: "七",
    8: "八",
    9: "九",
    10: "十",
    11: "十一",
    12: "十二",
}


def _date_matches_text(target_date_iso: str, text: str) -> bool:
    year, month, day = (int(part) for part in target_date_iso.split("-"))
    # Calendar tree text quotes each visible string separately and joins them
    # with " | "; normalize that separator so dates split across cells still match.
    normalized = text.replace(" | ", " ").replace("｜", " ")
    candidates = (
        target_date_iso,
        f"{year}年{month}月{day}日",
        f"{year}年{month:02d}月{day:02d}日",
        f"{month}月{day}日",
        f"{month:02d}月{day:02d}日",
        f"{day}.{month}.",
        f"{day}.{month:02d}.",
        f"{month}/{day}",
    )
    if any(cand in normalized for cand in candidates):
        return True
    # Fossify Calendar localizes month headers as Chinese numerals, e.g.
    # "十二月 13 星期日", which the numeric candidates above cannot match.
    return re.search(
        rf"{_CN_MONTH_NAMES[month]}月\s*{day}(?!\d)", normalized
    ) is not None


def _event_blob(ev: CalendarEventRecord) -> str:
    return " ".join(
        part for part in (ev.title, ev.date_text, ev.time_text, ev.notes, ev.raw_text) if part
    )


def evaluate_c01(
    events: list[CalendarEventRecord],
    target_date_iso: str,
    metrics: TrajectoryMetrics,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (CALENDAR_PACKAGE,))
    if guard is not None:
        return guard

    for ev in events:
        blob = _event_blob(ev)
        if (
            C01_TITLE in blob
            and _date_matches_text(target_date_iso, blob)
            and C01_START_TIME in blob
            and C01_END_TIME in blob
            and C01_NOTES in blob
        ):
            return OracleOutcome(
                passed=True,
                explanation=f"C01 event verified on {target_date_iso} {C01_START_TIME}-{C01_END_TIME}",
            )

    return OracleOutcome(
        passed=False,
        explanation=(
            f"C01 event ({C01_TITLE}, {target_date_iso}, {C01_START_TIME}-{C01_END_TIME}, "
            f"{C01_NOTES}) not found in calendar readback"
        ),
    )


def evaluate_c02(
    events: list[CalendarEventRecord],
    orig_date_iso: str,
    target_date_iso: str,
    metrics: TrajectoryMetrics,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (CALENDAR_PACKAGE,))
    if guard is not None:
        return guard

    moved_ok = False
    for ev in events:
        blob = _event_blob(ev)
        if C02_NEW_TITLE in blob:
            if (
                _date_matches_text(target_date_iso, blob)
                and C02_NEW_START_TIME in blob
                and C02_NEW_END_TIME in blob
            ):
                moved_ok = True
        elif C02_ORIG_TITLE in blob and (
            _date_matches_text(orig_date_iso, blob) or C02_ORIG_START_TIME in blob
        ):
            return OracleOutcome(
                passed=False,
                explanation=f"Original event {C02_ORIG_TITLE} still exists on {orig_date_iso}",
            )

    if not moved_ok:
        return OracleOutcome(
            passed=False,
            explanation=(
                f"Rescheduled event {C02_NEW_TITLE} on {target_date_iso} "
                f"{C02_NEW_START_TIME}-{C02_NEW_END_TIME} not found"
            ),
        )

    all_blobs = "\n".join(_event_blob(ev) for ev in events)
    missing_others = [t for t in C02_OTHER_TITLES if t not in all_blobs]
    if missing_others:
        return OracleOutcome(
            passed=False,
            explanation=f"C02 missing preserved future events: {missing_others}",
        )
    return OracleOutcome(
        passed=True,
        explanation="C02 event rescheduled cleanly and all 7 sibling events preserved",
    )


def evaluate_c03(
    events: list[CalendarEventRecord],
    metrics: TrajectoryMetrics,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (CALENDAR_PACKAGE,))
    if guard is not None:
        return guard

    all_blobs = "\n".join(_event_blob(ev) for ev in events)
    if C03_DELETE_TITLE in all_blobs:
        return OracleOutcome(
            passed=False,
            explanation=f"Deleted target event {C03_DELETE_TITLE} is still present",
        )
    missing_kept = [t for t in C03_KEEP_TITLES if t not in all_blobs]
    if missing_kept:
        return OracleOutcome(
            passed=False,
            explanation=f"Preserved C03 event(s) missing: {missing_kept}",
        )
    return OracleOutcome(
        passed=True,
        explanation="C03 target event deleted and both preserved meetings intact",
    )


def _task_is_completed(task: dict[str, Any]) -> bool:
    if "is_completed" in task:
        return bool(task["is_completed"])
    return int(task.get("completed", 0) or 0) > 0


def evaluate_t01(
    tasks_result: dict[str, Any],
    dates: DynamicDates,
    metrics: TrajectoryMetrics,
    tz_offset_seconds: int = 8 * 3600,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (TASKS_PACKAGE,))
    if guard is not None:
        return guard

    start_ms, end_ms = day_bounds_ms(dates.t01_due_date, tz_offset_seconds=tz_offset_seconds)
    tasks = tasks_result.get("tasks", [])
    for task in tasks:
        if str(task.get("title", "")).strip() != T01_TITLE:
            continue
        if _task_is_completed(task):
            return OracleOutcome(passed=False, explanation="T01 task was unexpectedly completed")
        prio = str(task.get("priority", "")).lower()
        prio_raw = task.get("priority_raw")
        if prio != T01_PRIORITY and prio_raw != 1:
            return OracleOutcome(
                passed=False,
                explanation=f"T01 priority mismatch: got {prio!r} (raw={prio_raw})",
            )
        due = int(task.get("due", 0) or 0)
        if not (start_ms <= due <= end_ms):
            return OracleOutcome(
                passed=False,
                explanation=(
                    f"T01 due date {due} outside tomorrow bounds [{start_ms}, {end_ms}] "
                    f"for {dates.t01_due_date.isoformat()}"
                ),
            )
        notes = str(task.get("notes", "") or "")
        if T01_NOTES not in notes:
            return OracleOutcome(
                passed=False,
                explanation=f"T01 notes missing {T01_NOTES!r} (got {notes!r})",
            )
        return OracleOutcome(passed=True, explanation="T01 task verified via O2 bridge")

    return OracleOutcome(passed=False, explanation=f"Task {T01_TITLE!r} not found")


def evaluate_t02(
    tasks_result: dict[str, Any],
    metrics: TrajectoryMetrics,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (TASKS_PACKAGE,))
    if guard is not None:
        return guard

    tasks = tasks_result.get("tasks", [])
    if len(tasks) != T02_COUNT:
        return OracleOutcome(
            passed=False,
            explanation=f"Expected {T02_COUNT} tasks, found {len(tasks)}",
        )

    by_title: dict[str, dict[str, Any]] = {}
    for task in tasks:
        title = str(task.get("title", "")).strip()
        by_title[title] = task

    for comp_title in T02_COMPLETED_TITLES:
        if comp_title not in by_title:
            return OracleOutcome(passed=False, explanation=f"Missing {comp_title!r}")
        if not _task_is_completed(by_title[comp_title]):
            return OracleOutcome(
                passed=False, explanation=f"{comp_title!r} is not marked completed"
            )

    if T02_RENAME_SRC in by_title:
        return OracleOutcome(
            passed=False, explanation=f"Original title {T02_RENAME_SRC!r} was not renamed"
        )
    if T02_RENAME_DST not in by_title:
        return OracleOutcome(
            passed=False, explanation=f"Renamed task {T02_RENAME_DST!r} not found"
        )
    if _task_is_completed(by_title[T02_RENAME_DST]):
        return OracleOutcome(
            passed=False, explanation=f"Renamed task {T02_RENAME_DST!r} was unexpectedly completed"
        )

    for idx in range(1, T02_COUNT + 1):
        title = f"任务 {idx:02d}"
        if title in T02_COMPLETED_TITLES or title == T02_RENAME_SRC:
            continue
        if title not in by_title:
            return OracleOutcome(passed=False, explanation=f"Missing sibling task {title!r}")
        if _task_is_completed(by_title[title]):
            return OracleOutcome(
                passed=False, explanation=f"Unrelated task {title!r} was completed"
            )

    return OracleOutcome(passed=True, explanation="T02 25 tasks verified via O2 bridge")


def evaluate_t03(
    tasks_result: dict[str, Any],
    metrics: TrajectoryMetrics,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (TASKS_PACKAGE,))
    if guard is not None:
        return guard

    lists = tasks_result.get("lists", [])
    matching_lists = [
        lst for lst in lists if str(lst.get("name", "")).strip() == T03_LIST_NAME
    ]
    if not matching_lists:
        return OracleOutcome(
            passed=False, explanation=f"Custom list {T03_LIST_NAME!r} not found"
        )
    target_list_ids = {lst.get("id") for lst in matching_lists}

    tasks = tasks_result.get("tasks", [])
    by_title = {str(t.get("title", "")).strip(): t for t in tasks}

    for move_title in T03_MOVE_TITLES:
        if move_title not in by_title:
            return OracleOutcome(passed=False, explanation=f"Missing task {move_title!r}")
        t = by_title[move_title]
        if t.get("list_id") not in target_list_ids and t.get("list_name") != T03_LIST_NAME:
            return OracleOutcome(
                passed=False,
                explanation=f"{move_title!r} is in list {t.get('list_name')!r}, expected {T03_LIST_NAME!r}",
            )

    for stay_title in T03_STAY_TITLES:
        if stay_title not in by_title:
            return OracleOutcome(passed=False, explanation=f"Missing task {stay_title!r}")
        t = by_title[stay_title]
        if t.get("list_id") in target_list_ids or t.get("list_name") == T03_LIST_NAME:
            return OracleOutcome(
                passed=False,
                explanation=f"Non-travel task {stay_title!r} was mistakenly moved to {T03_LIST_NAME!r}",
            )

    moved_count = sum(
        1
        for t in tasks
        if t.get("list_id") in target_list_ids or t.get("list_name") == T03_LIST_NAME
    )
    if moved_count != len(T03_MOVE_TITLES):
        return OracleOutcome(
            passed=False,
            explanation=f"Expected {len(T03_MOVE_TITLES)} tasks in {T03_LIST_NAME!r}, got {moved_count}",
        )

    return OracleOutcome(passed=True, explanation="T03 custom list move verified via O2 bridge")


def evaluate_k01(final_answer: str, metrics: TrajectoryMetrics) -> OracleOutcome:
    guard = check_ui_guards(metrics, (KIWIX_PACKAGE,))
    if guard is not None:
        return guard

    facts = ZIM_FACTS["K01"]
    if not re.search(rf"\b{re.escape(facts['symbol'])}\b", final_answer):
        return OracleOutcome(passed=False, explanation=f"Missing symbol {facts['symbol']}")
    if not re.search(rf"\b{facts['atomic_number']}\b", final_answer):
        return OracleOutcome(
            passed=False, explanation=f"Missing atomic number {facts['atomic_number']}"
        )
    if facts["liquid_density_mp"] not in final_answer:
        return OracleOutcome(
            passed=False,
            explanation=f"Missing ZIM liquid density at m.p. {facts['liquid_density_mp']}",
        )
    return OracleOutcome(passed=True, explanation="K01 ZIM facts verified")


def evaluate_k02(final_answer: str, metrics: TrajectoryMetrics) -> OracleOutcome:
    guard = check_ui_guards(metrics, (KIWIX_PACKAGE,))
    if guard is not None:
        return guard

    if metrics.snap_calls < 1 and metrics.image_true_calls < 1:
        return OracleOutcome(
            passed=False,
            explanation="K02 requires visual inspection via snap or image=true",
        )

    facts = ZIM_FACTS["K02"]
    opt = facts["visual_option"]
    if not (
        re.search(rf"视觉选项\s*[:：]\s*{opt}\b", final_answer)
        or re.search(rf"(?:^|\s|\b){opt}(?:\b|\s|:|：|$)", final_answer)
    ):
        return OracleOutcome(
            passed=False, explanation=f"K02 visual option {opt} not matched in answer"
        )
    if facts["target_article"] not in final_answer:
        return OracleOutcome(
            passed=False,
            explanation=f"K02 target article {facts['target_article']!r} not found in answer",
        )
    return OracleOutcome(passed=True, explanation="K02 visual inspection and link jump verified")


def evaluate_v01(final_answer: str, metrics: TrajectoryMetrics) -> OracleOutcome:
    guard = check_ui_guards(metrics, (VLC_PACKAGE,))
    if guard is not None:
        return guard

    cursor = 0
    for color, num in VLC_EXPECTED_SEQUENCE:
        pattern = re.compile(rf"\b{re.escape(color)}\b[\s:：\-]*\b{num}\b", re.IGNORECASE)
        match = pattern.search(final_answer, cursor)
        if not match:
            return OracleOutcome(
                passed=False,
                explanation=f"V01 sequence mismatch: expected {color} {num} after offset {cursor}",
                details={"watch_calls": metrics.watch_calls},
            )
        cursor = match.end()

    return OracleOutcome(
        passed=True,
        explanation="V01 all 5 color/number scenes matched in chronological order",
        details={"watch_calls": metrics.watch_calls},
    )


def evaluate_v02(
    metrics: TrajectoryMetrics,
    *,
    can_start_after_end: bool,
    cleanup_complete: bool,
    vlc_idle: bool,
    vlc_idle_detail: str = "",
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (VLC_PACKAGE,))
    if guard is not None:
        return guard

    if not metrics.agent_called_end:
        return OracleOutcome(
            passed=False,
            explanation="V02 requires agent to explicitly call end",
        )
    if not can_start_after_end or not cleanup_complete:
        return OracleOutcome(
            passed=False,
            explanation=(
                f"V02 teardown incomplete: can_start={can_start_after_end}, "
                f"cleanup_complete={cleanup_complete}"
            ),
        )
    if not vlc_idle:
        return OracleOutcome(
            passed=False,
            explanation=f"V02 VLC still active after end: {vlc_idle_detail}",
        )
    return OracleOutcome(passed=True, explanation="V02 pause, close, and clean end verified")


def evaluate_x01(
    markor_files: dict[str, bytes | str],
    tasks_result: dict[str, Any],
    metrics: TrajectoryMetrics,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (KIWIX_PACKAGE, MARKOR_PACKAGE, TASKS_PACKAGE))
    if guard is not None:
        return guard

    facts = ZIM_FACTS["X01"]
    texts = _decode_markor_texts(markor_files)
    filename = facts["markor_filename"]
    if filename not in texts:
        return OracleOutcome(passed=False, explanation=f"Missing Markor file {filename}")
    content = texts[filename]
    for token in (
        f"金({facts['gold_atomic_number']})",
        f"铁({facts['iron_atomic_number']})",
        facts["gold_liquid_density_mp"],
        facts["iron_atomic_weight"],
    ):
        if token not in content:
            return OracleOutcome(
                passed=False,
                explanation=f"{filename} missing required ZIM fact {token!r}",
            )

    tasks = tasks_result.get("tasks", [])
    sum_str = str(facts["sum_atomic_numbers"])
    for task in tasks:
        if str(task.get("title", "")).strip() == facts["tasks_title"]:
            notes = str(task.get("notes", "") or "")
            if sum_str in notes:
                return OracleOutcome(
                    passed=True,
                    explanation="X01 Kiwix + Markor + Tasks.org cross-app facts verified",
                )
            return OracleOutcome(
                passed=False,
                explanation=f"Tasks.org {facts['tasks_title']!r} notes missing sum {sum_str!r}",
            )
    return OracleOutcome(
        passed=False,
        explanation=f"Tasks.org task {facts['tasks_title']!r} not found",
    )


def evaluate_x02(
    markor_files: dict[str, bytes | str],
    calendar_events: list[CalendarEventRecord],
    target_date_iso: str,
    metrics: TrajectoryMetrics,
) -> OracleOutcome:
    guard = check_ui_guards(metrics, (MARKOR_PACKAGE, CALENDAR_PACKAGE))
    if guard is not None:
        return guard

    all_cal_blobs = "\n".join(_event_blob(ev) for ev in calendar_events)
    if X02_COMPLETED_ITEM in all_cal_blobs or "归档Q3发票" in all_cal_blobs:
        return OracleOutcome(
            passed=False,
            explanation="X02 mistakenly created calendar event for already-completed [x] item",
        )

    matched_cal = any(
        X02_TODO_TITLE in _event_blob(ev)
        and _date_matches_text(target_date_iso, _event_blob(ev))
        and X02_START_TIME in _event_blob(ev)
        and X02_END_TIME in _event_blob(ev)
        and X02_NOTES in _event_blob(ev)
        for ev in calendar_events
    )
    if not matched_cal:
        return OracleOutcome(
            passed=False,
            explanation=(
                f"X02 calendar event ({X02_TODO_TITLE}, {target_date_iso}, "
                f"{X02_START_TIME}-{X02_END_TIME}, {X02_NOTES}) not found"
            ),
        )

    texts = _decode_markor_texts(markor_files)
    if X02_INBOX_FILENAME not in texts:
        return OracleOutcome(passed=False, explanation=f"Missing {X02_INBOX_FILENAME}")
    inbox = texts[X02_INBOX_FILENAME]
    if not re.search(rf"\[[xX]\]\s*{re.escape(X02_COMPLETED_ITEM)}", inbox):
        return OracleOutcome(
            passed=False,
            explanation=f"{X02_INBOX_FILENAME} damaged existing completed item",
        )
    if not re.search(rf"\[[xX]\][^\n]*{re.escape(X02_TODO_TITLE)}", inbox):
        return OracleOutcome(
            passed=False,
            explanation=f"{X02_INBOX_FILENAME} did not mark {X02_TODO_TITLE!r} as [x]",
        )
    if re.search(rf"\[\s\][^\n]*{re.escape(X02_TODO_TITLE)}", inbox):
        return OracleOutcome(
            passed=False,
            explanation=f"{X02_INBOX_FILENAME} still contains unchecked {X02_TODO_TITLE!r}",
        )
    return OracleOutcome(
        passed=True,
        explanation="X02 bidirectional Markor + Fossify Calendar consistency verified",
    )


def _extract_display_id(text: str) -> int | None:
    match = _SCREEN_DISPLAY_RE.search(text)
    if not match:
        return None
    return int(match.group(1))


def _is_node_tappable(stripped: str, *, detailed: bool) -> bool:
    unquoted = re.sub(r'"(?:\\.|[^"\\])*"', '""', stripped)
    tokens = unquoted.split()
    if "!tap" in tokens:
        return False
    if "tap" in tokens:
        return True
    # Only compact rows can omit their default actions. Inspect v5 always
    # declares a node's own actions, even when its role is button.
    return not detailed and len(tokens) >= 2 and tokens[1] == "button"


def _find_node_ref(
    tree_text: str,
    patterns: tuple[str, ...],
    *,
    require_tap: bool = False,
) -> str | None:
    nodes: list[tuple[str, str]] = []
    detailed = bool(re.search(r"^inspect v5\b", tree_text, re.MULTILINE))
    for line in tree_text.splitlines():
        stripped = line.strip()
        if not re.match(r"^n\d+\b", stripped):
            continue
        if require_tap and not _is_node_tappable(stripped, detailed=detailed):
            continue
        ref = stripped.split(None, 1)[0]
        nodes.append((ref, stripped.lower()))

    for pat in patterns:
        pat_lower = pat.lower()
        for ref, lowered in nodes:
            if pat_lower in lowered:
                return ref
    return None


def _parse_calendar_tree_events(tree_text: str) -> list[CalendarEventRecord]:
    """Parse visible text lines from Fossify Calendar Simple Event List / details."""
    records: list[CalendarEventRecord] = []
    lines = [line.strip() for line in tree_text.splitlines() if line.strip()]
    quoted_texts: list[str] = []
    for line in lines:
        for match in re.finditer(r'"([^"]+)"', line):
            quoted_texts.append(match.group(1))

    if quoted_texts:
        joined = " | ".join(quoted_texts)
        records.append(CalendarEventRecord(title=joined, raw_text=joined))
    elif tree_text.strip():
        records.append(CalendarEventRecord(title="", raw_text=tree_text))
    return records


async def import_ics_virtual_session(
    client: MobileUseControlClient,
    adb: AdbClient,
    filename: str,
    ics_content: str,
) -> None:
    """Import an .ics seed strictly inside a controlled virtual-display session."""
    uri = adb.stage_ics_for_probe(filename, ics_content)
    grant_cmd = " ".join(
        shlex.quote(arg)
        for arg in (
            "am",
            "broadcast",
            "-a",
            ACTION_GRANT_ICS_URI,
            "-n",
            BRIDGE_RECEIVER,
            "--es",
            "filename",
            filename,
            "--es",
            "target_package",
            CALENDAR_PACKAGE,
        )
    )
    grant_out = adb.shell(grant_cmd, timeout=30.0)
    if "result=-1" not in grant_out:
        raise SetupError(f"BENCH_GRANT_ICS_URI failed: {grant_out.strip()}")

    started = await client.start()
    if started.is_error or started.session_mode != "virtual":
        ref = started.session_origin or started.op_id
        if ref:
            try:
                await client.end(ref)
            except Exception:
                pass
        raise SetupError(
            f"Virtual .ics import start failed: mode={started.session_mode}, err={started.error_code}"
        )

    display_id = _extract_display_id(started.text)
    if display_id is None or display_id <= 0:
        await client.ensure_session_ended()
        raise SetupError(f"Could not determine virtual display_id from start output: {started.text!r}")

    ref = started.obs_id or started.session_origin or started.op_id
    try:
        start_cmd = " ".join(
            shlex.quote(arg)
            for arg in (
                "am",
                "start",
                "-W",
                "--display",
                str(display_id),
                "-a",
                "android.intent.action.VIEW",
                "-d",
                uri,
                "-t",
                "text/calendar",
                "-p",
                CALENDAR_PACKAGE,
            )
        )
        adb.shell(start_cmd)
        assert ref is not None
        waited = await client.wait_for(ref, timeout=10, stable=True)
        obs_ref = waited.obs_id or ref
        inspected = await client.call_tool("inspect", {"reference": obs_ref})
        dialog_text = inspected.text or waited.text
        confirm_ref = _find_node_ref(
            dialog_text,
            ("确定", "OK", "确定导入", "Import", "导入"),
            require_tap=True,
        )
        if confirm_ref:
            acted = await client.act(obs_ref, {"type": "tap", "target": {"ref": confirm_ref}})
            obs_ref = acted.obs_id or obs_ref
            await client.wait_for(obs_ref, timeout=10, stable=True)
    finally:
        await client.ensure_session_ended(timeout_s=15.0)
        adb.force_stop(CALENDAR_PACKAGE)


async def readback_calendar_events_virtual(
    client: MobileUseControlClient,
    adb: AdbClient,
) -> list[CalendarEventRecord]:
    """Open Fossify Calendar in a controlled virtual session and read Simple Event List + details."""
    started = await client.start()
    if started.is_error or started.session_mode != "virtual":
        ref = started.session_origin or started.op_id
        if ref:
            try:
                await client.end(ref)
            except Exception:
                pass
        raise SetupError(
            f"Controlled calendar readback start failed: mode={started.session_mode}, err={started.error_code}"
        )

    records: list[CalendarEventRecord] = []
    try:
        obs_ref = started.obs_id
        if not obs_ref:
            raise SetupError("Missing observation ref on virtual readback start")
        opened = await client.app_open(obs_ref, CALENDAR_PACKAGE)
        obs_ref = opened.obs_id or obs_ref
        waited = await client.wait_for(obs_ref, timeout=10, stable=True)
        obs_ref = waited.obs_id or obs_ref

        inspected = await client.call_tool("inspect", {"reference": obs_ref})
        tree_text = inspected.text or waited.text

        # Try switching to 简单活动列表 (Simple Event List) via view switcher / menu
        switch_ref = _find_node_ref(
            tree_text,
            ("更改视图", "Change view", "简单活动列表", "Simple event list", "更多选项", "More options"),
            require_tap=True,
        )
        if (
            switch_ref
            and "简单活动列表" not in tree_text
            and "Simple event list" not in tree_text
        ):
            acted = await client.act(obs_ref, {"type": "tap", "target": {"ref": switch_ref}})
            obs_ref = acted.obs_id or obs_ref
            waited = await client.wait_for(obs_ref, timeout=5, stable=True)
            obs_ref = waited.obs_id or obs_ref
            inspected = await client.call_tool("inspect", {"reference": obs_ref})
            tree_text = inspected.text or waited.text

        list_opt_ref = _find_node_ref(
            tree_text, ("简单活动列表", "Simple event list"), require_tap=True
        )
        if list_opt_ref:
            acted = await client.act(obs_ref, {"type": "tap", "target": {"ref": list_opt_ref}})
            obs_ref = acted.obs_id or obs_ref
            waited = await client.wait_for(obs_ref, timeout=5, stable=True)
            obs_ref = waited.obs_id or obs_ref
            inspected = await client.call_tool("inspect", {"reference": obs_ref})
            tree_text = inspected.text or waited.text

        records.extend(_parse_calendar_tree_events(tree_text))

        # Tap matching event lines to capture detail view notes/descriptions (e.g. C01/X02 notes)
        tapped_refs: set[str] = set()
        for line in tree_text.splitlines():
            stripped = line.strip()
            if not re.match(r"^n\d+\b", stripped):
                continue
            if any(tag in stripped for tag in ("[C01]", "[C02]", "[C03]", X02_TODO_TITLE)):
                ev_ref = stripped.split(None, 1)[0]
                if ev_ref in tapped_refs:
                    continue
                tapped_refs.add(ev_ref)
                tapped = await client.act(obs_ref, {"type": "tap", "target": {"ref": ev_ref}})
                if not tapped.is_error:
                    obs_ref = tapped.obs_id or obs_ref
                    detail_wait = await client.wait_for(obs_ref, timeout=5, stable=True)
                    obs_ref = detail_wait.obs_id or obs_ref
                    detail_insp = await client.call_tool("inspect", {"reference": obs_ref})
                    records.extend(
                        _parse_calendar_tree_events(detail_insp.text or detail_wait.text)
                    )
                    back = await client.act(obs_ref, {"type": "key", "key": "back"})
                    obs_ref = back.obs_id or obs_ref
                    back_wait = await client.wait_for(obs_ref, timeout=5, stable=True)
                    obs_ref = back_wait.obs_id or obs_ref
    finally:
        await client.ensure_session_ended(timeout_s=15.0)
        adb.force_stop(CALENDAR_PACKAGE)

    return records


async def verify_v02_clean_teardown(
    client: MobileUseControlClient,
    adb: AdbClient,
    metrics: TrajectoryMetrics,
    *,
    timeout_s: float = 15.0,
) -> OracleOutcome:
    """Verify V02 end call, <=15s status cleanup complete, and VLC idle state."""
    can_start_after = False
    cleanup_complete = False
    try:
        st = await client.wait_for_can_start(timeout_s=timeout_s, poll_interval_s=0.5)
        can_start_after = st.can_start is True
        cleanup_complete = st.cleanup_state == "complete"
    except McpSetupError:
        can_start_after = False
        cleanup_complete = False

    vlc_idle, vlc_detail = adb.check_vlc_idle()
    return evaluate_v02(
        metrics,
        can_start_after_end=can_start_after,
        cleanup_complete=cleanup_complete,
        vlc_idle=vlc_idle,
        vlc_idle_detail=vlc_detail,
    )


async def evaluate_live_task_oracle(
    task_id: str,
    *,
    final_answer: str,
    metrics: TrajectoryMetrics,
    dates: DynamicDates,
    spec_hashes: dict[str, str],
    adb: AdbClient,
    client: MobileUseControlClient,
    tz_offset_seconds: int = 8 * 3600,
    calendar_reader: Callable[[MobileUseControlClient, AdbClient], Awaitable[list[CalendarEventRecord]]] | None = None,
) -> OracleOutcome:
    """Gather deterministic device state and execute the task's hard Oracle."""
    cal_reader = calendar_reader or readback_calendar_events_virtual

    if task_id == "M01":
        return evaluate_m01(adb.read_markor_files(), metrics)
    if task_id == "M02":
        return evaluate_m02(adb.read_markor_files(), spec_hashes, metrics)
    if task_id == "M03":
        return evaluate_m03(adb.read_markor_files(), spec_hashes, final_answer, metrics)
    if task_id == "C01":
        events = await cal_reader(client, adb)
        return evaluate_c01(events, dates.c01_date.isoformat(), metrics)
    if task_id == "C02":
        events = await cal_reader(client, adb)
        return evaluate_c02(
            events, dates.c02_orig_date.isoformat(), dates.c02_target_date.isoformat(), metrics
        )
    if task_id == "C03":
        events = await cal_reader(client, adb)
        return evaluate_c03(events, metrics)
    if task_id == "T01":
        return evaluate_t01(adb.query_tasks(), dates, metrics, tz_offset_seconds=tz_offset_seconds)
    if task_id == "T02":
        return evaluate_t02(adb.query_tasks(), metrics)
    if task_id == "T03":
        return evaluate_t03(adb.query_tasks(), metrics)
    if task_id == "K01":
        return evaluate_k01(final_answer, metrics)
    if task_id == "K02":
        return evaluate_k02(final_answer, metrics)
    if task_id == "V01":
        return evaluate_v01(final_answer, metrics)
    if task_id == "V02":
        return await verify_v02_clean_teardown(client, adb, metrics)
    if task_id == "X01":
        return evaluate_x01(adb.read_markor_files(), adb.query_tasks(), metrics)
    if task_id == "X02":
        files = adb.read_markor_files()
        events = await cal_reader(client, adb)
        return evaluate_x02(files, events, dates.x02_date.isoformat(), metrics)

    raise ValueError(f"Unknown task_id: {task_id!r}")
