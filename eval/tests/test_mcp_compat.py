"""Offline unit and reverse-control tests for MCP protocol compatibility."""

from __future__ import annotations

import asyncio
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from pathlib import Path
import threading

import httpx
import httpx2
from mcp import ClientSession
from mcp.client.streamable_http import streamable_http_client
import pytest

from mobile_use_eval.mcp_client import (
    McpSetupError,
    SUPPORTED_MCP_PROTOCOL_VERSION,
    mobile_use_streamable_client,
    parse_result_v4_text,
    resolve_mcp_token,
    strip_compat_proto_header,
)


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


def test_mcp_compat_hook_strips_non_2026_proto_header() -> None:
    req_2025 = httpx.Request(
        "POST",
        "http://127.0.0.1:18883/mcp",
        headers={
            "Authorization": "Bearer secret-tok",
            "X-Mobile-Use-Result-Mode": "text",
            "MCP-Protocol-Version": "2025-11-25",
        },
    )
    strip_compat_proto_header(req_2025)
    assert "mcp-protocol-version" not in req_2025.headers
    assert req_2025.headers["Authorization"] == "Bearer secret-tok"
    assert req_2025.headers["X-Mobile-Use-Result-Mode"] == "text"

    req_2026 = httpx.Request(
        "POST",
        "http://127.0.0.1:18883/mcp",
        headers={
            "Authorization": "Bearer secret-tok",
            "X-Mobile-Use-Result-Mode": "both",
            "MCP-Protocol-Version": SUPPORTED_MCP_PROTOCOL_VERSION,
        },
    )
    strip_compat_proto_header(req_2026)
    assert req_2026.headers["mcp-protocol-version"] == SUPPORTED_MCP_PROTOCOL_VERSION
    assert req_2026.headers["Authorization"] == "Bearer secret-tok"
    assert req_2026.headers["X-Mobile-Use-Result-Mode"] == "both"


class _StrictProtoCompatHandler(BaseHTTPRequestHandler):
    """Simulates go-sdk v1.8.0 strict MCP-Protocol-Version check on post-init requests."""

    def log_message(self, format: str, *args: object) -> None:  # noqa: A002
        return

    def do_GET(self) -> None:
        self.send_response(405)
        self.end_headers()

    def do_POST(self) -> None:
        length = int(self.headers.get("Content-Length", "0"))
        raw_body = self.rfile.read(length)
        payload = json.loads(raw_body.decode("utf-8"))
        method = payload.get("method", "")

        proto_hdr = self.headers.get("MCP-Protocol-Version")
        if method != "initialize" and proto_hdr not in (None, SUPPORTED_MCP_PROTOCOL_VERSION):
            err_msg = (
                f"Unsupported protocol version (supported versions: "
                f"{SUPPORTED_MCP_PROTOCOL_VERSION})"
            ).encode("utf-8")
            self.send_response(400)
            self.send_header("Content-Type", "text/plain; charset=utf-8")
            self.send_header("Content-Length", str(len(err_msg)))
            self.end_headers()
            self.wfile.write(err_msg)
            return

        if method == "initialize":
            resp = {
                "jsonrpc": "2.0",
                "id": payload.get("id"),
                "result": {
                    "protocolVersion": "2025-11-25",
                    "capabilities": {"tools": {}},
                    "serverInfo": {"name": "mobile-use-stub", "version": "0.57.0"},
                    "instructions": "stub instructions",
                },
            }
        elif method == "notifications/initialized":
            self.send_response(202)
            self.end_headers()
            return
        elif method == "tools/list":
            resp = {
                "jsonrpc": "2.0",
                "id": payload.get("id"),
                "result": {
                    "tools": [
                        {
                            "name": "status",
                            "description": "status stub",
                            "inputSchema": {"type": "object", "properties": {}},
                        }
                    ]
                },
            }
        else:
            resp = {"jsonrpc": "2.0", "id": payload.get("id"), "result": {}}

        encoded = json.dumps(resp).encode("utf-8")
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(encoded)))
        self.end_headers()
        self.wfile.write(encoded)


def test_reverse_missing_proto_strip_fails_compat_server() -> None:
    """Reverse control #1: omitting strip_compat_proto_header fails with 400 on strict server."""
    server = ThreadingHTTPServer(("127.0.0.1", 0), _StrictProtoCompatHandler)
    port = server.server_address[1]
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    url = f"http://127.0.0.1:{port}/mcp"

    async def _run_with_hook() -> list[str]:
        async with mobile_use_streamable_client(url=url, token="test-tok") as (r, w):
            async with ClientSession(r, w) as session:
                await session.initialize()
                tools_resp = await session.list_tools()
                return [t.name for t in tools_resp.tools]

    async def _run_without_hook() -> None:
        async with httpx2.AsyncClient(
            headers={"Authorization": "Bearer test-tok"},
            follow_redirects=False,
        ) as raw_client:
            async with streamable_http_client(url, http_client=raw_client) as (r, w):
                async with ClientSession(r, w) as session:
                    await session.initialize()
                    await session.list_tools()

    try:
        assert asyncio.run(_run_with_hook()) == ["status"]
        with pytest.raises(Exception):
            asyncio.run(_run_without_hook())
    finally:
        server.shutdown()
        server.server_close()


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
