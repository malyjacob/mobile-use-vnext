"""Eval-only MCP discovery overlay. Tool calls stay on the selected backend."""

from __future__ import annotations

import asyncio
from collections.abc import Awaitable, Callable
from contextlib import asynccontextmanager, contextmanager
from dataclasses import dataclass
import hashlib
import json
import os
from pathlib import Path
import subprocess
from typing import Any

from inspect_ai.tool._mcp._local import MCPServerLocal
from mcp import ClientSession, types
from mcp.server.lowlevel import Server
from mcp.shared.memory import create_client_server_memory_streams

from .mcp_client import mobile_use_streamable_client
from .oracles import ALL_MCP_TOOLS

ROOT = Path(__file__).resolve().parents[2]


def coerce_bool(val: bool | str) -> bool:
    if isinstance(val, bool):
        return val
    lowered = str(val).strip().lower()
    if lowered in ("1", "true", "yes", "on"):
        return True
    if lowered in ("0", "false", "no", "off"):
        return False
    raise ValueError(f"Invalid boolean flag value: {val!r}")


@dataclass(frozen=True)
class Guidance:
    instructions: str
    tools: list[types.Tool]
    digest: str

    @classmethod
    def load(cls, raw: str) -> Guidance:
        data = json.loads(raw)
        tools = [
            types.Tool(
                name=item["name"], description=item["description"],
                input_schema=item["schema"],
                annotations=types.ToolAnnotations(read_only_hint=item["read_only_hint"]),
            )
            for item in data["tools"]
        ]
        if (sorted(tool.name for tool in tools) != sorted(ALL_MCP_TOOLS)
                or any(not t.description or t.input_schema.get("type") != "object" for t in tools)
                or not isinstance(data["instructions"], str)):
            raise ValueError("Expected the complete mobile-use discovery catalog")
        canonical = json.dumps(data, sort_keys=True, separators=(",", ":"))
        return cls(data["instructions"], tools, hashlib.sha256(canonical.encode()).hexdigest())

    @classmethod
    def read(cls, path: str) -> Guidance:
        return cls.load(Path(path).read_text(encoding="utf-8-sig"))


@contextmanager
def fixture():
    """One private pipe per sample. Discovery changes never replace request decoders."""
    with subprocess.Popen(
        ["go", "run", "./eval/fixture"], cwd=ROOT,
        env={**os.environ, "GOEXPERIMENT": "jsonv2"},
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, encoding="utf-8",
    ) as proc:
        assert proc.stdin and proc.stdout
        try:
            catalog = Guidance.load(proc.stdout.readline())

            def ask(**payload: Any) -> dict:
                proc.stdin.write(json.dumps(payload, ensure_ascii=False) + "\n")
                proc.stdin.flush()
                line = proc.stdout.readline()
                if not line:
                    raise RuntimeError("fixture closed")
                return json.loads(line)

            yield catalog, ask
        finally:
            proc.stdin.close()
            if proc.wait(timeout=10):
                raise RuntimeError("fixture failed")


Call = Callable[[str, dict], Awaitable[types.CallToolResult]]


@asynccontextmanager
async def discovery_stream(catalog: Guidance, call: Call):
    async def list_tools(ctx, params):
        return types.ListToolsResult(tools=catalog.tools)

    async def call_tool(ctx, params):
        return await call(params.name, params.arguments or {})

    server = Server("mobile-use", instructions=catalog.instructions,
                    on_list_tools=list_tools, on_call_tool=call_tool)
    async with create_client_server_memory_streams() as (client, backend):
        async with asyncio.TaskGroup() as group:
            task = group.create_task(server.run(*backend, server.create_initialization_options()))
            try:
                yield client
            finally:
                task.cancel()


def overlay_server(catalog: Guidance, call: Call) -> MCPServerLocal:
    return MCPServerLocal(lambda: discovery_stream(catalog, call), name="mobile-use", events=True)


def live_overlay(catalog: Guidance, **connection: Any) -> MCPServerLocal:
    """Override discovery only. No retry, replay, or access to ADB from this layer."""
    @asynccontextmanager
    async def transport():
        async with mobile_use_streamable_client(**connection) as streams:
            async with ClientSession(*streams) as upstream:
                await upstream.initialize()
                live = await upstream.list_tools()
                if sorted(t.name for t in live.tools) != sorted(ALL_MCP_TOOLS):
                    raise RuntimeError("mobile-use live tool set mismatch")
                async with discovery_stream(catalog, upstream.call_tool) as streams_out:
                    yield streams_out

    return MCPServerLocal(transport, name="mobile-use", events=True,
                          timeout=int(connection.get("read_timeout", 300)))
