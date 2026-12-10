"""Thin MCP compatibility wrapper and control client for mobile-use-vnext."""

from __future__ import annotations

import asyncio
import base64
import os
import re
import time
from contextlib import AsyncExitStack, asynccontextmanager
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, AsyncIterator

import httpx
import httpx2
from inspect_ai.tool._mcp._local import MCPServerLocal
from mcp import ClientSession
from mcp.client.streamable_http import streamable_http_client
from mcp.types import CallToolResult, ImageContent, TextContent

DEFAULT_MCP_URL = "http://127.0.0.1:18883/mcp"
DEFAULT_HEALTH_URL = "http://127.0.0.1:18881/health"
DEFAULT_TOKEN_FILE = Path(".state/eval-probe/mcp_token.txt")
SUPPORTED_MCP_PROTOCOL_VERSION = "2026-07-28"

_HEADER_RE = re.compile(r"^result v4 (ok|err)(.*)$")
_OBS_RE = re.compile(r"^obs\s+(O\S+)\b")
_CLEANUP_RE = re.compile(r"^cleanup\s+(\S+)")
_ERROR_RE = re.compile(
    r"^(?:error|obs\.error|image\.error|obs\.image\.error|notify\.error|cleanup\.error)\s+(\S+)"
)
_APP_LIST_ITEM_RE = re.compile(
    r"^#(\d+)\s+(\S+)\s+(\S+)(?:\s+origin_display=(-?\d+))?$"
)


class McpClientError(RuntimeError):
    """Base error raised by the mobile-use MCP client."""


class McpSetupError(McpClientError):
    """Raised when service health, virtual mode preflight, or token setup fails."""


def resolve_mcp_token(token_file: Path | None = None) -> str:
    """Resolve the bearer token from MOBILE_USE_MCP_TOKEN or token_file.

    Never logs or includes the token value in any exception message.
    """
    env_token = os.environ.get("MOBILE_USE_MCP_TOKEN", "").strip()
    if env_token:
        return env_token

    path = Path(token_file) if token_file is not None else DEFAULT_TOKEN_FILE
    if not path.is_file():
        raise McpSetupError(
            f"MCP token not configured (set MOBILE_USE_MCP_TOKEN or create {path})"
        )
    try:
        file_token = path.read_text(encoding="utf-8").strip()
    except OSError as exc:
        raise McpSetupError(f"Failed to read MCP token file {path}: {type(exc).__name__}") from exc
    if not file_token:
        raise McpSetupError(f"MCP token file is empty: {path}")
    return file_token


def strip_compat_proto_header(request: httpx.Request) -> None:
    """Strip mcp-protocol-version unless it equals 2026-07-28.

    Python mcp==2.3.0 negotiates 2025-11-25 on initialize and attaches
    MCP-Protocol-Version: 2025-11-25 to subsequent POST requests, which
    go-sdk v1.8.0 rejects with 400 Bad Request.
    """
    value = request.headers.get("mcp-protocol-version")
    if value is not None and value != SUPPORTED_MCP_PROTOCOL_VERSION:
        request.headers.pop("mcp-protocol-version", None)


async def _async_strip_compat_proto_header(request: httpx2.Request) -> None:
    strip_compat_proto_header(request)  # type: ignore[arg-type]


@asynccontextmanager
async def mobile_use_streamable_client(
    url: str = DEFAULT_MCP_URL,
    token: str | None = None,
    result_mode: str = "text",
    timeout: float = 120.0,
    read_timeout: float = 300.0,
) -> AsyncIterator[tuple[Any, Any]]:
    """Open an authenticated MCP Streamable HTTP transport yielding (read, write)."""
    resolved_token = resolve_mcp_token() if token is None else token.strip()
    if not resolved_token:
        raise McpSetupError("MCP token must not be empty")
    if result_mode not in ("text", "both"):
        raise ValueError(f"Unsupported result_mode: {result_mode!r}")

    headers = {
        "Authorization": f"Bearer {resolved_token}",
        "X-Mobile-Use-Result-Mode": result_mode,
    }
    client_timeout = httpx2.Timeout(timeout, read=read_timeout)
    async with httpx2.AsyncClient(
        headers=headers,
        timeout=client_timeout,
        follow_redirects=False,
        trust_env=False,
        event_hooks={"request": [_async_strip_compat_proto_header]},
    ) as http_client:
        async with streamable_http_client(url, http_client=http_client) as (
            read_stream,
            write_stream,
        ):
            yield read_stream, write_stream


def create_inspect_mcp_server(
    url: str = DEFAULT_MCP_URL,
    token: str | None = None,
    result_mode: str = "text",
    timeout: float = 120.0,
    read_timeout: float = 300.0,
) -> MCPServerLocal:
    """Create an Inspect AI MCPServerLocal wrapping mobile_use_streamable_client."""
    return MCPServerLocal(
        lambda: mobile_use_streamable_client(
            url=url,
            token=token,
            result_mode=result_mode,
            timeout=timeout,
            read_timeout=read_timeout,
        ),
        name="mobile-use",
        events=True,
        timeout=int(read_timeout),
    )


async def fetch_server_instructions(
    url: str = DEFAULT_MCP_URL,
    token: str | None = None,
    timeout: float = 30.0,
) -> str:
    """Perform an MCP initialize handshake and return ServerInstructions text."""
    async with mobile_use_streamable_client(
        url=url,
        token=token,
        result_mode="text",
        timeout=timeout,
        read_timeout=timeout,
    ) as (read_stream, write_stream):
        async with ClientSession(read_stream, write_stream) as session:
            init_result = await session.initialize()
            return init_result.instructions or ""


def check_health(
    health_url: str = DEFAULT_HEALTH_URL,
    timeout: float = 5.0,
) -> dict[str, Any]:
    """Query GET /health and return the validated JSON payload."""
    try:
        # The benchmark endpoints are loopback-only; ignore host proxy settings
        # (including malformed no_proxy entries such as "[::1]").
        response = httpx.get(
            health_url, timeout=timeout, follow_redirects=False, trust_env=False
        )
    except httpx.HTTPError as exc:
        raise McpSetupError(f"Health request to {health_url} failed: {exc}") from exc

    if response.status_code != 200:
        raise McpSetupError(
            f"Health endpoint {health_url} returned HTTP {response.status_code}"
        )
    try:
        payload = response.json()
    except ValueError as exc:
        raise McpSetupError(f"Health endpoint {health_url} returned invalid JSON") from exc

    if not isinstance(payload, dict) or payload.get("status") != "ok":
        raise McpSetupError(f"Health endpoint {health_url} reported unhealthy status")
    return payload


def parse_result_v4_text(text: str) -> dict[str, Any]:
    """Parse key control fields from an MCP result v4 compact text envelope."""
    parsed: dict[str, Any] = {
        "op_id": None,
        "operation_state": None,
        "outcome": None,
        "can_start": None,
        "blocking_code": None,
        "blocking_operation_id": None,
        "start_operation_id": None,
        "session_state": None,
        "session_mode": None,
        "session_origin": None,
        "session_reason": None,
        "obs_id": None,
        "cleanup_state": None,
        "error_code": None,
        "app_items": [],
    }
    in_app_items = False
    for raw_line in text.splitlines():
        line = raw_line.strip()
        if not line:
            continue
        if in_app_items:
            if line == "end app_items":
                in_app_items = False
                continue
            item_match = _APP_LIST_ITEM_RE.match(line)
            if item_match:
                origin_display = item_match.group(4)
                parsed["app_items"].append(
                    {
                        "task_id": int(item_match.group(1)),
                        "package": item_match.group(2),
                        "ownership": item_match.group(3),
                        "origin_display": int(origin_display)
                        if origin_display is not None
                        else None,
                    }
                )
            continue

        if line.startswith("app_items v1 kind=list"):
            in_app_items = True
            continue

        if header_match := _HEADER_RE.match(line):
            rest = header_match.group(2)
            for token in rest.split():
                if token.startswith("op="):
                    parsed["op_id"] = token[3:]
                elif token.startswith("state="):
                    parsed["operation_state"] = token[6:]
                elif token.startswith("outcome="):
                    parsed["outcome"] = token[8:]
            continue

        if line == "can_start=true":
            parsed["can_start"] = True
        elif line == "can_start=false":
            parsed["can_start"] = False
        elif line.startswith("blocking_code="):
            parsed["blocking_code"] = line.split("=", 1)[1]
        elif line.startswith("blocking_operation_id="):
            parsed["blocking_operation_id"] = line.split("=", 1)[1]
        elif line.startswith("start_operation_id="):
            parsed["start_operation_id"] = line.split("=", 1)[1]
        elif line == "session=null":
            parsed["session_state"] = None
            parsed["session_mode"] = None
            parsed["session_origin"] = None
            parsed["session_reason"] = None
        elif line.startswith("session "):
            tokens = line.split()
            if len(tokens) >= 2:
                parsed["session_state"] = tokens[1]
                for token in tokens[2:]:
                    if token.startswith("mode="):
                        parsed["session_mode"] = token[5:]
                    elif token.startswith("origin="):
                        parsed["session_origin"] = token[7:]
                    elif token.startswith("reason="):
                        parsed["session_reason"] = token[7:]
        elif obs_match := _OBS_RE.match(line):
            parsed["obs_id"] = obs_match.group(1)
        elif cleanup_match := _CLEANUP_RE.match(line):
            parsed["cleanup_state"] = cleanup_match.group(1)
        elif err_match := _ERROR_RE.match(line):
            if parsed["error_code"] is None:
                parsed["error_code"] = err_match.group(1)
    return parsed


@dataclass
class McpCallResult:
    """Structured result from an MCP tool invocation."""

    tool_name: str
    text: str
    is_error: bool
    images: list[tuple[str, bytes]] = field(default_factory=list)
    op_id: str | None = None
    operation_state: str | None = None
    outcome: str | None = None
    can_start: bool | None = None
    blocking_code: str | None = None
    blocking_operation_id: str | None = None
    start_operation_id: str | None = None
    session_state: str | None = None
    session_mode: str | None = None
    session_origin: str | None = None
    session_reason: str | None = None
    obs_id: str | None = None
    cleanup_state: str | None = None
    error_code: str | None = None
    app_items: list[dict[str, Any]] = field(default_factory=list)
    raw_result: CallToolResult | None = None

    @classmethod
    def from_call_tool_result(
        cls, tool_name: str, result: CallToolResult
    ) -> "McpCallResult":
        text_parts: list[str] = []
        images: list[tuple[str, bytes]] = []
        for item in result.content:
            if isinstance(item, TextContent):
                text_parts.append(item.text)
            elif isinstance(item, ImageContent):
                mime = getattr(item, "mime_type", None) or getattr(
                    item, "mimeType", "image/jpeg"
                )
                images.append((mime, base64.b64decode(item.data)))
        text = "\n".join(text_parts)
        parsed = parse_result_v4_text(text)
        is_error = bool(
            getattr(result, "is_error", getattr(result, "isError", False))
        )
        return cls(
            tool_name=tool_name,
            text=text,
            is_error=is_error,
            images=images,
            op_id=parsed["op_id"],
            operation_state=parsed["operation_state"],
            outcome=parsed["outcome"],
            can_start=parsed["can_start"],
            blocking_code=parsed["blocking_code"],
            blocking_operation_id=parsed["blocking_operation_id"],
            start_operation_id=parsed["start_operation_id"],
            session_state=parsed["session_state"],
            session_mode=parsed["session_mode"],
            session_origin=parsed["session_origin"],
            session_reason=parsed["session_reason"],
            obs_id=parsed["obs_id"],
            cleanup_state=parsed["cleanup_state"],
            error_code=parsed["error_code"],
            app_items=parsed["app_items"],
            raw_result=result,
        )


class MobileUseControlClient:
    """Lightweight async MCP client for hooks, preflight checks, and Oracle readback."""

    def __init__(
        self,
        url: str = DEFAULT_MCP_URL,
        token: str | None = None,
        result_mode: str = "text",
        timeout: float = 120.0,
        read_timeout: float = 300.0,
    ) -> None:
        self.url = url
        self.token = token
        self.result_mode = result_mode
        self.timeout = timeout
        self.read_timeout = read_timeout
        self._stack: AsyncExitStack | None = None
        self._session_obj: ClientSession | None = None

    async def __aenter__(self) -> "MobileUseControlClient":
        stack = AsyncExitStack()
        try:
            read_stream, write_stream = await stack.enter_async_context(
                mobile_use_streamable_client(
                    url=self.url,
                    token=self.token,
                    result_mode=self.result_mode,
                    timeout=self.timeout,
                    read_timeout=self.read_timeout,
                )
            )
            session = await stack.enter_async_context(
                ClientSession(read_stream, write_stream)
            )
            await session.initialize()
        except Exception:
            await stack.aclose()
            raise
        self._stack = stack
        self._session_obj = session
        return self

    async def __aexit__(self, exc_type: Any, exc_val: Any, exc_tb: Any) -> None:
        stack = self._stack
        self._stack = None
        self._session_obj = None
        if stack is not None:
            await stack.aclose()

    @asynccontextmanager
    async def _session(self) -> AsyncIterator[ClientSession]:
        if self._session_obj is not None:
            yield self._session_obj
            return
        async with mobile_use_streamable_client(
            url=self.url,
            token=self.token,
            result_mode=self.result_mode,
            timeout=self.timeout,
            read_timeout=self.read_timeout,
        ) as (read_stream, write_stream):
            async with ClientSession(read_stream, write_stream) as session:
                await session.initialize()
                yield session

    async def call_tool(
        self, name: str, arguments: dict[str, Any] | None = None
    ) -> McpCallResult:
        args = {} if arguments is None else arguments
        async with self._session() as session:
            result = await session.call_tool(name, args)
        return McpCallResult.from_call_tool_result(name, result)

    async def status(self, reference: str | None = None) -> McpCallResult:
        args: dict[str, Any] = {}
        if reference is not None:
            args["reference"] = reference
        return await self.call_tool("status", args)

    async def start(self) -> McpCallResult:
        return await self.call_tool("start", {})

    async def end(
        self, reference: str, allow_borrowed: bool = False
    ) -> McpCallResult:
        args: dict[str, Any] = {"reference": reference}
        if allow_borrowed:
            args["allow_borrowed"] = True
        return await self.call_tool("end", args)

    async def app_open(self, reference: str, pkg: str) -> McpCallResult:
        return await self.call_tool(
            "app",
            {
                "kind": "open",
                "reference": reference,
                "target": {"app": pkg},
            },
        )

    async def app_list(
        self,
        reference: str,
        scope: str | None = None,
        app: str | None = None,
    ) -> McpCallResult:
        args: dict[str, Any] = {"kind": "list", "reference": reference}
        if scope is not None:
            args["scope"] = scope
        if app is not None:
            args["app"] = app
        return await self.call_tool("app", args)

    async def app_handoff(
        self,
        reference: str,
        task_id: int | None = None,
        app: str | None = None,
        restore_foreground: bool = False,
    ) -> McpCallResult:
        target: dict[str, Any] = {}
        if task_id is not None:
            target["task_id"] = task_id
        if app is not None:
            target["app"] = app
        args: dict[str, Any] = {
            "kind": "handoff",
            "reference": reference,
            "target": target,
        }
        if restore_foreground:
            args["restore_foreground"] = True
        return await self.call_tool("app", args)

    async def act(
        self,
        reference: str,
        operation: dict[str, Any],
        image: bool = False,
    ) -> McpCallResult:
        args: dict[str, Any] = {"reference": reference, "operation": operation}
        if image:
            args["image"] = True
        return await self.call_tool("act", args)

    async def observe(
        self,
        reference: str,
        full: bool = False,
        image: bool = False,
        wait_ms: int = 0,
    ) -> McpCallResult:
        args: dict[str, Any] = {"reference": reference}
        if full:
            args["full"] = True
        if image:
            args["image"] = True
        if wait_ms > 0:
            args["wait_ms"] = wait_ms
        return await self.call_tool("observe", args)

    async def wait_for(
        self,
        reference: str,
        timeout: int,
        query: str | None = None,
        absent_query: str | None = None,
        stable: bool = False,
        full: bool = False,
        image: bool = False,
        query_mode: str | None = None,
    ) -> McpCallResult:
        args: dict[str, Any] = {"reference": reference, "timeout_s": timeout}
        if query is not None:
            args["query"] = query
        if absent_query is not None:
            args["absent_query"] = absent_query
        if query_mode is not None:
            args["query_mode"] = query_mode
        if stable:
            args["stable"] = True
        if full:
            args["full"] = True
        if image:
            args["image"] = True
        return await self.call_tool("wait_for", args)

    async def wait_for_can_start(
        self, timeout_s: float = 15.0, poll_interval_s: float = 0.5
    ) -> McpCallResult:
        deadline = time.monotonic() + timeout_s
        last = await self.status()
        while last.can_start is not True:
            if time.monotonic() >= deadline:
                raise McpSetupError(
                    "Timed out waiting for can_start=true "
                    f"(blocking_code={last.blocking_code}, cleanup={last.cleanup_state})"
                )
            await asyncio.sleep(poll_interval_s)
            last = await self.status()
        return last

    async def preflight_virtual_mode(self) -> McpCallResult:
        """Verify device-mcp opens sessions in virtual mode, then cleanly close it."""
        st = await self.status()
        if st.can_start is not True:
            raise McpSetupError(
                f"Service not ready to start session (can_start={st.can_start}, "
                f"blocking_code={st.blocking_code})"
            )

        started = await self.start()
        if started.is_error:
            raise McpSetupError(
                f"Virtual-mode preflight start failed: error={started.error_code}"
            )
        ref = started.session_origin or started.op_id or started.obs_id
        if started.session_mode != "virtual":
            if ref:
                try:
                    await self.end(ref)
                except Exception:
                    pass
            raise McpSetupError(
                f"Refusing to run: session.mode={started.session_mode!r} (expected 'virtual')"
            )

        if ref:
            ended = await self.end(ref)
            if ended.is_error and ended.error_code not in (
                "session_ended",
                "session_expired",
                "reference_has_no_session",
            ):
                raise McpSetupError(
                    f"Virtual-mode preflight end failed: error={ended.error_code}"
                )
        await self.wait_for_can_start(timeout_s=15.0)
        return started

    async def ensure_session_ended(
        self, timeout_s: float = 15.0, reference: str | None = None
    ) -> McpCallResult | None:
        """Safely end any active session, returning borrowed tasks if refused."""
        st = await self.status()
        if st.can_start is True and st.session_state in (None, "ended"):
            return st
        has_live_session = (
            st.session_state in ("active", "starting")
            or st.blocking_code == "session_exists"
        )
        if not has_live_session and reference is None:
            return await self.wait_for_can_start(timeout_s=timeout_s)

        ref = reference or st.session_origin or st.start_operation_id or st.op_id
        if not ref:
            return await self.wait_for_can_start(timeout_s=timeout_s)

        end_res = await self.end(ref)
        if end_res.is_error and end_res.error_code == "end_refused_borrowed":
            listed = await self.app_list(ref, scope="session")
            borrowed = [
                item
                for item in listed.app_items
                if item.get("ownership") == "borrowed"
            ]
            obs_ref = end_res.obs_id or st.obs_id
            if not obs_ref:
                obs_res = await self.observe(ref)
                obs_ref = obs_res.obs_id
            for item in borrowed:
                if not obs_ref:
                    obs_res = await self.observe(ref)
                    obs_ref = obs_res.obs_id
                if not obs_ref:
                    raise McpSetupError(
                        "Cannot handoff borrowed task without a ready observation"
                    )
                handoff_res = await self.app_handoff(
                    obs_ref, task_id=int(item["task_id"])
                )
                if handoff_res.is_error:
                    raise McpSetupError(
                        f"Failed to handoff borrowed task #{item['task_id']}: "
                        f"error={handoff_res.error_code}"
                    )
                obs_ref = handoff_res.obs_id
            end_res = await self.end(ref)

        if end_res.is_error and end_res.error_code not in (
            "session_ended",
            "session_expired",
            "reference_has_no_session",
            "control_revoked",
        ):
            raise McpSetupError(
                f"Failed to end active session {ref}: error={end_res.error_code}"
            )
        return await self.wait_for_can_start(timeout_s=timeout_s)
