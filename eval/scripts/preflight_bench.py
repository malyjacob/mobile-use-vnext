"""Runtime preflight for the mobile-use-vnext E2E benchmark.

Checks the device-service health endpoint, resolves the MCP token, performs an
MCP initialize handshake, opens and closes a virtual-display session, and
requires can_start=true afterwards. No benchmark sample is started here.
"""

from __future__ import annotations

import argparse
import asyncio
from pathlib import Path
import sys

SCRIPT_DIR = Path(__file__).resolve().parent
EVAL_DIR = SCRIPT_DIR.parent
if str(EVAL_DIR) not in sys.path:
    sys.path.insert(0, str(EVAL_DIR))

from mobile_use_eval.mcp_client import (  # noqa: E402
    DEFAULT_HEALTH_URL,
    DEFAULT_MCP_URL,
    DEFAULT_TOKEN_FILE,
    McpSetupError,
    MobileUseControlClient,
    check_health,
    resolve_mcp_token,
)


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mcp-url", default=DEFAULT_MCP_URL)
    parser.add_argument("--health-url", default=DEFAULT_HEALTH_URL)
    parser.add_argument("--token-file", type=Path, default=DEFAULT_TOKEN_FILE)
    return parser.parse_args()


async def check_mcp(args: argparse.Namespace, token: str) -> None:
    client = MobileUseControlClient(url=args.mcp_url, token=token, result_mode="text")
    started = await client.preflight_virtual_mode()
    status = await client.status()
    if status.can_start is not True:
        raise McpSetupError(
            "MCP preflight did not return to can_start=true "
            f"(blocking_code={status.blocking_code}, cleanup={status.cleanup_state})"
        )
    print(
        "[OK] MCP virtual preflight passed: "
        f"mode={started.session_mode} can_start={status.can_start}"
    )


def main() -> int:
    args = parse_args()
    try:
        health = check_health(health_url=args.health_url)
        print(
            "[OK] Service health: "
            f"release={health.get('release_version')} contract={health.get('contract_version')}"
        )
        token = resolve_mcp_token(args.token_file)
        asyncio.run(check_mcp(args, token))
    except Exception as exc:
        print(f"[FAIL] Runtime preflight failed: {type(exc).__name__}: {exc}")
        return 1
    print("[PASS] Runtime preflight checks passed.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
