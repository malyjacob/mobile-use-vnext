"""Offline unit tests for trajectory parsing and whitelisted report aggregation."""

from __future__ import annotations

import json
from pathlib import Path

from inspect_ai.log import (
    EvalConfig,
    EvalDataset,
    EvalLog,
    EvalSample,
    EvalSpec,
    EvalStats,
    write_eval_log,
)
from inspect_ai.model import (
    ChatMessageAssistant,
    ChatMessageTool,
    ChatMessageUser,
    ContentImage,
    ContentText,
    ModelUsage,
)
from inspect_ai.scorer import Score
from inspect_ai.tool import ToolCall, ToolCallError

from mobile_use_eval import report
from mobile_use_eval.oracles import ALL_MCP_TOOLS


def _synthetic_eval_log() -> EvalLog:
    messages = [
        ChatMessageUser(content="SENSITIVE_USER_PROMPT_SECRET"),
        ChatMessageAssistant(
            content="starting",
            tool_calls=[
                ToolCall(id="c1", function="start", arguments={}),
                ToolCall(id="c2", function="app", arguments={"kind": "open", "reference": "O1_1", "target": {"app": "org.videolan.vlc"}}),
                ToolCall(id="c3", function="act", arguments={"reference": "O1_2", "operation": {"type": "tap", "target": {"ref": "n4"}}, "image": True}),
                ToolCall(id="c4", function="snap", arguments={"reference": "O1_3"}),
                ToolCall(id="c5", function="watch", arguments={"reference": "O1_3", "fps": 0.5, "frames": 5}),
                ToolCall(id="c6", function="shell", arguments={"command": "echo PRIVATE_CMD_SECRET"}),
                ToolCall(id="c7", function="end", arguments={"reference": "P1_1"}),
            ],
        ),
        ChatMessageTool(
            tool_call_id="c1",
            function="start",
            content=[
                ContentText(
                    text=(
                        "result v4 ok op=P1_1\n"
                        "session active mode=virtual origin=P1_1\n"
                        "obs O1_1 fg=none at=10:00:00 screen=1080x2400@61\n"
                        "\ntree v8 full\n\n"
                        "n1 root 0,0,1080,2400 \"SENSITIVE_RAW_TREE_SECRET\"\n"
                        ' n3 group "old"\n  n2 button "Ava" selected=true\n'
                        ' n4 group "new"\n  n5 "other"\n'
                        "end tree\nend result"
                    )
                )
            ],
        ),
        ChatMessageTool(
            tool_call_id="c3",
            function="act",
            content=[
                ContentText(
                    text=(
                        "result v4 err op=P1_2 outcome=not_executed\n"
                        "auto_recovery strategy=transient_retry original_ref=n4 recovered_ref=n4 attempts=1\n"
                        "obs O1_2 fg=org.videolan.vlc#77\n"
                        "obs.error hierarchy_unavailable \"err\"\n"
                        "image.error image_capture_failed \"err\"\n"
                        "error target_changed \"changed\"\n"
                        "\ntree v8 delta base=O1_1\n\nupdates\n n2 button \"Ava\"\n\n"
                        "children n3 []\n\nchildren n4\n refs n2\n rest\n"
                        "end tree\nend result"
                    )
                ),
                ContentImage(image="data:image/jpeg;base64,SECRETBASE64IMAGEPAYLOAD"),
            ],
        ),
        ChatMessageTool(
            tool_call_id="c4",
            function="snap",
            content="result v4 err op=P1_3\nerror invalid_request \"bad\"\nend result",
            error=ToolCallError(type="unknown", message="action_result_uncertain"),
        ),
        ChatMessageTool(
            tool_call_id="c5",
            function="watch",
            content=(
                "result v4 ok op=P1_4\n"
                "app_tasks v1 count=1\n"
                "#77 partial error=task_remove_unconfirmed \"busy\"\n"
                "end app_tasks\nend result"
            ),
        ),
    ]

    sample = EvalSample(
        id="V01",
        epoch=1,
        input="SENSITIVE_USER_PROMPT_SECRET",
        target="V01_PASS",
        messages=messages,
        scores={
            "mobile_use_scorer": Score(
                value="C",
                explanation="V01 passed",
                metadata={"task_id": "V01", "setup_error": False},
            )
        },
        model_usage={
            "deepseek/deepseek-flash": ModelUsage(
                input_tokens=1000,
                output_tokens=200,
                total_tokens=1200,
                input_tokens_cache_read=256,
                reasoning_tokens=50,
            )
        },
        working_time=12.5,
        total_time=15.0,
    )

    return EvalLog(
        status="success",
        eval=EvalSpec(
            eval_id="eval-test-1",
            run_id="run-test-1",
            created="2026-12-07T16:00:00Z",
            task="mobile_use_e2e",
            task_id="mobile_use_e2e",
            model="deepseek/deepseek-flash",
            dataset=EvalDataset(name="bench", samples=1, sample_ids=["V01"]),
            config=EvalConfig(max_samples=1),
            metadata={
                "with_instructions": True,
                "with_skill": True,
                "result_mode": "text",
                "mcp_token": "SECRET_TOKEN_SHOULD_NEVER_APPEAR",
            },
        ),
        samples=[sample],
        stats=EvalStats(started_at="2026-12-07T16:00:00Z"),
    )


def test_trajectory_metrics_and_report_aggregation(tmp_path: Path) -> None:
    log_path = tmp_path / "run_a.eval"
    write_eval_log(_synthetic_eval_log(), str(log_path))

    json_out = tmp_path / "summary.json"
    md_out = tmp_path / "summary.md"
    rc = report.main([str(log_path), "--json-out", str(json_out), "--md-out", str(md_out)])
    assert rc == 0

    raw_json = json_out.read_text(encoding="utf-8")
    raw_md = md_out.read_text(encoding="utf-8")

    for forbidden in (
        "SENSITIVE_USER_PROMPT_SECRET",
        "SENSITIVE_RAW_TREE_SECRET",
        "PRIVATE_CMD_SECRET",
        "SECRETBASE64IMAGEPAYLOAD",
        "SECRET_TOKEN_SHOULD_NEVER_APPEAR",
    ):
        assert forbidden not in raw_json
        assert forbidden not in raw_md

    data = json.loads(raw_json)
    assert data["run_count"] == 1
    run = data["runs"][0]
    assert run["passed_count"] == 1
    assert run["total_samples"] == 1
    assert run["pass_rate"] == 1.0
    assert run["tokens"]["total_tokens"] == 1200
    assert run["tokens"]["cached_tokens"] == 256
    assert run["tokens"]["reasoning_tokens"] == 50

    assert set(run["tool_counts"].keys()) == set(ALL_MCP_TOOLS)
    assert run["tool_counts"]["start"] == 1
    assert run["tool_counts"]["app"] == 1
    assert run["tool_counts"]["act"] == 1
    assert run["tool_counts"]["snap"] == 1
    assert run["tool_counts"]["watch"] == 1
    assert run["tool_counts"]["shell"] == 1
    assert run["tool_counts"]["end"] == 1
    assert run["total_tool_calls"] == 7

    assert run["error_counts"]["target_changed"] == 1
    assert run["error_counts"]["hierarchy_unavailable"] == 1
    assert run["error_counts"]["image_capture_failed"] == 1
    assert run["error_counts"]["invalid_request"] == 1
    assert run["error_counts"]["task_remove_unconfirmed"] == 1
    assert run["error_counts"]["action_result_uncertain"] == 1

    assert run["http_status_counts"]["409"] == 2
    assert run["http_status_counts"]["422"] == 1
    assert run["http_status_counts"]["503"] == 2
    assert run["http_status_counts"]["504"] == 1

    assert run["auto_recovery_total"] == 1
    assert run["auto_recovery_counts"] == {"transient_retry": 1}
    assert run["watch_calls"] == 1
    assert run["snap_calls"] == 1
    assert run["image_true_calls"] == 1
    assert run["full_tree_count"] == 1
    assert run["delta_tree_count"] == 1
    assert run["agent_called_end_rate"] == 1.0

    assert "Mobile-Use E2E Benchmark Report" in raw_md
    assert "V01" in raw_md
