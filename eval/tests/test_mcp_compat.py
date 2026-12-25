"""Offline unit and compatibility tests for the MCP entry."""

from __future__ import annotations

import asyncio
from dataclasses import dataclass, field
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import threading
from typing import Any
from unittest.mock import AsyncMock

import pytest

from mobile_use_eval.mcp_client import (
    McpSetupError,
    MobileUseControlClient,
    mobile_use_streamable_client,
    parse_result_v4_text,
    resolve_mcp_token,
)

SESSION_ID = "session-compat-1"
PROTOCOL_VERSION = "2025-11-25"


def test_act_preserves_omitted_and_empty_wait_options_and_top_level_image() -> None:
    client = MobileUseControlClient()
    client.call_tool = AsyncMock()
    operation = {"type": "tap", "target": {"ref": "n3"}}
    for options in (None, {}, {"target": {"role": "input"}, "state": {"value": ""}}):
        asyncio.run(client.act("O1", operation, image=True, wait_for=options))
        expected = {"reference": "O1", "operation": operation, "image": True}
        if options is not None:
            expected["wait_for"] = options
        client.call_tool.assert_awaited_once_with("act", expected)
        client.call_tool.reset_mock()


def test_wait_for_preserves_target_and_explicit_empty_state_values() -> None:
    client = MobileUseControlClient()
    client.call_tool = AsyncMock()
    target = {"role": "input", "action": "text", "text": "姓名", "match": "exact"}
    state = {"value": "", "focused": False}
    asyncio.run(client.wait_for("O1", 4, target=target, state=state, until="unique", stable=True))
    client.call_tool.assert_awaited_once_with("wait_for", {
        "reference": "O1", "timeout_s": 4, "target": target, "state": state,
        "until": "unique", "stable": True,
    })


def test_check_health_ignores_host_proxy_environment(monkeypatch: pytest.MonkeyPatch) -> None:
    import mobile_use_eval.mcp_client as mcp_client

    captured: dict[str, object] = {}

    class _Response:
        status_code = 200

        def json(self) -> dict[str, str]:
            return {"status": "ok"}

    def _fake_get(url: str, **kwargs: object) -> _Response:
        captured.update(kwargs)
        captured["url"] = url
        return _Response()

    monkeypatch.setattr(mcp_client.httpx, "get", _fake_get)
    assert mcp_client.check_health("http://127.0.0.1:18881/health")["status"] == "ok"
    assert captured["trust_env"] is False


def test_resolve_mcp_token_priority_and_no_secret_leak(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.delenv("MOBILE_USE_MCP_TOKEN", raising=False)
    missing = tmp_path / "missing.txt"
    with pytest.raises(McpSetupError):
        resolve_mcp_token(missing)

    token_file = tmp_path / "token.txt"
    token_file.write_text("file-secret-value\n", encoding="utf-8")
    assert resolve_mcp_token(token_file) == "file-secret-value"

    monkeypatch.setenv("MOBILE_USE_MCP_TOKEN", "env-secret-value")
    assert resolve_mcp_token(token_file) == "env-secret-value"


def test_parse_result_v4_text() -> None:
    text = (
        "result v4 ok op=P101_1 state=done\n"
        "can_start=false\n"
        "blocking_code=session_exists\n"
        "blocking_operation_id=P99_1\n"
        "session active mode=virtual origin=P99_1\n"
        "obs O99_2 fg=net.gsantner.markor#42 at=12:00:00 screen=1080x2400@61\n"
        "cleanup complete\n"
        "app_items v1 kind=list count=1\n"
        "#42 net.gsantner.markor borrowed origin_display=0\n"
        "end app_items\n"
        "end result\n"
    )
    parsed = parse_result_v4_text(text)
    assert parsed["op_id"] == "P101_1"
    assert parsed["can_start"] is False
    assert parsed["blocking_code"] == "session_exists"
    assert parsed["session_mode"] == "virtual"
    assert parsed["session_origin"] == "P99_1"
    assert parsed["obs_id"] == "O99_2"
    assert parsed["cleanup_state"] == "complete"
    assert parsed["app_items"] == [
        {
            "task_id": 42,
            "package": "net.gsantner.markor",
            "ownership": "borrowed",
            "origin_display": 0,
        }
    ]


@dataclass
class _RecordedRequest:
    http_method: str
    rpc_method: str | None
    status: int
    has_session_id: bool
    session_matches: bool
    protocol_header: str | None


@dataclass
class _StatefulLegacyState:
    active_session: str | None = None
    requests: list[_RecordedRequest] = field(default_factory=list)
    lock: threading.Lock = field(default_factory=threading.Lock)

    def record(
        self,
        http_method: str,
        rpc_method: str | None,
        status: int,
        session_id: str | None,
        protocol_header: str | None,
    ) -> None:
        with self.lock:
            self.requests.append(
                _RecordedRequest(
                    http_method=http_method,
                    rpc_method=rpc_method,
                    status=status,
                    has_session_id=bool(session_id),
                    session_matches=session_id == self.active_session if session_id else False,
                    protocol_header=protocol_header,
                )
            )


class _StatefulLegacyServer(ThreadingHTTPServer):
    daemon_threads = True

    def __init__(self, address: tuple[str, int], state: _StatefulLegacyState) -> None:
        super().__init__(address, _StatefulLegacyCompatHandler)
        self.state = state


class _StatefulLegacyCompatHandler(BaseHTTPRequestHandler):
    """Minimal stateful Streamable HTTP legacy server for the unmodified client."""

    server: _StatefulLegacyServer

    def log_message(self, format: str, *args: object) -> None:  # noqa: A002
        return

    def _send_bytes(
        self,
        status: int,
        body: bytes = b"",
        extra_headers: dict[str, str] | None = None,
        content_type: str | None = None,
    ) -> None:
        self.send_response(status)
        if content_type is not None:
            self.send_header("Content-Type", content_type)
        if extra_headers:
            for key, value in extra_headers.items():
                self.send_header(key, value)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        if body:
            self.wfile.write(body)

    def _send_json(
        self,
        status: int,
        payload: dict[str, Any],
        extra_headers: dict[str, str] | None = None,
    ) -> None:
        self._send_bytes(
            status,
            json.dumps(payload).encode("utf-8"),
            extra_headers=extra_headers,
            content_type="application/json",
        )

    def _read_json(self) -> Any:
        length = int(self.headers.get("Content-Length", "0"))
        raw = self.rfile.read(length)
        return json.loads(raw.decode("utf-8"))

    def do_GET(self) -> None:
        session_id = self.headers.get("Mcp-Session-Id")
        if session_id != self.server.state.active_session:
            self.server.state.record(
                "GET", None, 404, session_id, self.headers.get("MCP-Protocol-Version")
            )
            self._send_bytes(404)
            return
        self.server.state.record(
            "GET", None, 405, session_id, self.headers.get("MCP-Protocol-Version")
        )
        self._send_bytes(405)

    def do_DELETE(self) -> None:
        session_id = self.headers.get("Mcp-Session-Id")
        protocol_header = self.headers.get("MCP-Protocol-Version")
        if session_id != self.server.state.active_session:
            self.server.state.record("DELETE", None, 404, session_id, protocol_header)
            self._send_bytes(404)
            return
        if protocol_header != PROTOCOL_VERSION:
            self.server.state.record("DELETE", None, 400, session_id, protocol_header)
            self._send_bytes(400)
            return
        self.server.state.record("DELETE", None, 204, session_id, protocol_header)
        self.server.state.active_session = None
        self._send_bytes(204)

    def do_POST(self) -> None:
        payload = self._read_json()
        session_id = self.headers.get("Mcp-Session-Id")
        protocol_header = self.headers.get("MCP-Protocol-Version")
        if not isinstance(payload, dict):
            self.server.state.record("POST", None, 400, session_id, protocol_header)
            self._send_bytes(400)
            return
        method = payload.get("method", "")

        if method == "initialize":
            params = payload.get("params") or {}
            requested = params.get("protocolVersion", "")
            answered = (
                requested
                if requested in ("2025-11-25", "2025-06-18")
                else PROTOCOL_VERSION
            )
            self.server.state.active_session = SESSION_ID
            self.server.state.record("POST", method, 200, session_id, protocol_header)
            self._send_json(
                200,
                {
                    "jsonrpc": "2.0",
                    "id": payload.get("id"),
                    "result": {
                        "protocolVersion": answered,
                        "capabilities": {"tools": {}},
                        "serverInfo": {"name": "mobile-use-stub", "version": "0.68.0"},
                        "instructions": "stub instructions",
                    },
                },
                extra_headers={"Mcp-Session-Id": SESSION_ID},
            )
            return

        if session_id != self.server.state.active_session:
            self.server.state.record("POST", method, 404, session_id, protocol_header)
            self._send_bytes(404)
            return
        if protocol_header != PROTOCOL_VERSION:
            self.server.state.record("POST", method, 400, session_id, protocol_header)
            self._send_bytes(
                400,
                (
                    "Bad Request: Unsupported protocol version "
                    "(supported versions: 2025-11-25,2025-06-18)"
                ).encode("utf-8"),
                content_type="text/plain; charset=utf-8",
            )
            return

        if method.startswith("notifications/"):
            self.server.state.record("POST", method, 202, session_id, protocol_header)
            self._send_bytes(202)
            return

        if method == "tools/list":
            self.server.state.record("POST", method, 200, session_id, protocol_header)
            self._send_json(
                200,
                {
                    "jsonrpc": "2.0",
                    "id": payload.get("id"),
                    "result": {
                        "tools": [
                            {
                                "name": "status",
                                "description": "status stub",
                                "inputSchema": {
                                    "type": "object",
                                    "properties": {},
                                    "additionalProperties": False,
                                },
                            }
                        ]
                    },
                },
            )
            return

        if method == "tools/call":
            self.server.state.record("POST", method, 200, session_id, protocol_header)
            self._send_json(
                200,
                {
                    "jsonrpc": "2.0",
                    "id": payload.get("id"),
                    "result": {
                        "content": [
                            {
                                "type": "text",
                                "text": "result v4 ok op=P1 state=done\ncan_start=true\nend result",
                            }
                        ],
                        "isError": False,
                    },
                },
            )
            return

        self.server.state.record("POST", method, 400, session_id, protocol_header)
        self._send_bytes(400)


def test_unmodified_mcp_client_completes_stateful_legacy_session() -> None:
    """Unmodified mcp==2.3.0 completes initialize, tools, tool call and DELETE 204."""
    state = _StatefulLegacyState()
    server = _StatefulLegacyServer(("127.0.0.1", 0), state)
    port = server.server_address[1]
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    url = f"http://127.0.0.1:{port}/mcp"

    async def _run() -> None:
        async with mobile_use_streamable_client(
            url=url, token="test-tok", result_mode="text"
        ) as (read_stream, write_stream):
            from mcp import ClientSession

            async with ClientSession(read_stream, write_stream) as session:
                init_result = await session.initialize()
                assert init_result.protocol_version == PROTOCOL_VERSION
                tools = await session.list_tools()
                assert [tool.name for tool in tools.tools] == ["status"]
                result = await session.call_tool("status", {})
                assert not getattr(
                    result, "is_error", getattr(result, "isError", False)
                )

    try:
        asyncio.run(_run())
        with state.lock:
            requests = list(state.requests)
        posts = [record for record in requests if record.http_method == "POST"]
        initialize = [record for record in posts if record.rpc_method == "initialize"]
        assert len(initialize) == 1
        assert initialize[0].status == 200
        assert not initialize[0].has_session_id

        session_posts = [record for record in posts if record.rpc_method != "initialize"]
        assert {record.rpc_method for record in session_posts} >= {
            "notifications/initialized",
            "tools/list",
            "tools/call",
        }
        assert all(record.has_session_id for record in session_posts)
        assert all(record.session_matches for record in session_posts)
        assert all(record.protocol_header == PROTOCOL_VERSION for record in session_posts)
        assert all(record.status == 200 or record.status == 202 for record in session_posts)

        deletes = [record for record in requests if record.http_method == "DELETE"]
        assert len(deletes) == 1
        assert deletes[0].status == 204
        assert deletes[0].has_session_id
        assert deletes[0].session_matches
        assert deletes[0].protocol_header == PROTOCOL_VERSION
    finally:
        server.shutdown()
        server.server_close()
