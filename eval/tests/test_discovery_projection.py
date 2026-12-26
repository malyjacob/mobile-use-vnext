"""Check the real discovery snapshot at Inspect's ToolParams and mock model boundaries."""

from copy import deepcopy
import os
import subprocess

import pytest
from inspect_ai import eval as inspect_eval
from inspect_ai.model import ModelOutput, get_model
from inspect_ai.tool import ToolParams

from mobile_use_eval.behavior import SKILL, mobile_use_behavior
from mobile_use_eval.guidance import Guidance, ROOT
from mobile_use_eval.oracles import ALL_MCP_TOOLS


@pytest.fixture(scope="module")
def discovery(tmp_path_factory):
    path = tmp_path_factory.mktemp("discovery") / "catalog.json"
    path.write_bytes(subprocess.check_output(
        ["go", "run", "./eval/fixture", "-export"], cwd=ROOT,
        env={**os.environ, "GOEXPERIMENT": "jsonv2"},
    ))
    return path, Guidance.read(path)


def project(schema):
    return ToolParams.model_validate(schema).model_dump(by_alias=True, exclude_none=True)


def model_visible_params(schema):
    """Mirror Inspect's MCP tool wrapper, which fills a missing description with its name."""
    params = project(schema)
    for name, param in params.get("properties", {}).items():
        if not param.get("description"):
            param["description"] = name
    return params


def assert_region_visible(schema):
    region = schema["properties"]["region"]
    if region.get("anyOf") != [
        {"type": "string", "enum": ["top", "middle", "bottom"]},
        {"type": "array", "items": {"type": "integer"}},
    ]:
        raise AssertionError("snap.region alternatives missing or changed")
    # Inspect drops minItems/maxItems. Keep the length next to the field.
    if "four integers" not in region.get("description", "").lower():
        raise AssertionError("snap.region length hint missing")


def test_snap_region_projection(discovery):
    _, catalog = discovery
    snap = next(t.input_schema for t in catalog.tools if t.name == "snap")
    assert_region_visible(project(snap))

    # The two disjoint types also work with oneOf on the server, but the
    # pinned ToolParams then removes both alternatives before the model.
    legacy = deepcopy(snap)
    region = legacy["properties"]["region"]
    region["oneOf"] = region.pop("anyOf")
    projected = project(legacy)
    assert set(projected["properties"]["region"]) == {"description"}
    with pytest.raises(AssertionError, match="alternatives"):
        assert_region_visible(projected)


def dropped_keys(source, visible, path):
    """Compare keys by property and branch index, reporting paths, never payloads."""
    if isinstance(source, dict):
        for key, value in source.items():
            if key not in visible:
                yield f"{path}.{key}"
            else:
                yield from dropped_keys(value, visible[key], f"{path}.{key}")
    elif isinstance(source, list):
        assert len(source) == len(visible), path
        for index, value in enumerate(source):
            yield from dropped_keys(value, visible[index], f"{path}[{index}]")


def expected_projection_losses():
    """Every known omission in inspect-ai 0.3.295; reassess with the schemas."""
    expected = {"inspect.not", "act.not", "act.properties.wait_for.not"}
    for selector in ("inspect", "wait_for", "act.properties.wait_for"):
        expected.update(f"{selector}.{suffix}" for suffix in (
            "if", "then", "properties.target.minProperties", "properties.target.if",
            "properties.target.then", "properties.state.minProperties",
        ))
    operation = "act.properties.operation.anyOf"
    expected.update(f"{operation}[{i}].not" for i in (0, 4))  # tap/long_press, key
    expected.update(f"{operation}[1].{k}" for k in ("if", "then"))  # text
    # Single-layer {ref,x,y} selectors lose minProperties: tap/long_press target,
    # text target and scroll container.
    for index in (0, 1):
        expected.add(f"{operation}[{index}].properties.target.minProperties")
    expected.add(f"{operation}[3].properties.container.minProperties")
    modifiers = f"{operation}[4].properties.modifiers"
    expected.add(f"{modifiers}.uniqueItems")
    for array in ("snap.properties.region.anyOf[1]", "app.properties.query.anyOf[1]", modifiers):
        expected.update(f"{array}.{k}" for k in ("minItems", "maxItems"))
    return expected


def test_tool_params_projection_losses(discovery):
    _, catalog = discovery
    lost = {key for tool in catalog.tools
            for key in dropped_keys(tool.input_schema, project(tool.input_schema), tool.name)}
    expected = expected_projection_losses()
    assert lost == expected


def test_field_hints_survive_projection(discovery):
    """A description in another tool cannot rescue a stripped field constraint."""
    _, catalog = discovery
    props = {t.name: project(t.input_schema)["properties"] for t in catalog.tools}

    def require(field, *hints):
        for hint in hints:
            assert hint in field.get("description", ""), hint

    act = props["act"]
    require(act["watch"], "Omit wait_for", "image=true", "image=false")
    require(act["wait_for"], "reference and image at the top level", "Mutually exclusive with watch")
    require(props["app"]["query"], "1–16 nonblank", "rejected for other kinds")
    require(props["inspect"]["ref"], "Omit target and state")
    for entry in (props["inspect"], props["wait_for"], act["wait_for"]["properties"]):
        require(entry["target"], "at least one of text, role or action")
        require(entry["target"]["properties"]["match"], "Only with text")
        require(entry["state"], "Only with target", "at least one state")
        if "until" in entry:
            require(entry["until"], "Only with target")
            require(entry["timeout_s"], "Minimum 2", "stable=true")
    actions = {name: b["properties"]
               for b in act["operation"]["anyOf"]
               for name in b["properties"]["type"]["enum"]}
    for name in ("tap", "long_press"):
        require(actions[name]["bubble"], "For a ref only", "omit for coordinates")
    # Inspect drops minProperties from every single-layer {ref,x,y} selector, so
    # the adjacent field description must carry the exclusivity hint.
    for kind, member in (("tap", "target"), ("long_press", "target"), ("text", "target"), ("scroll", "container")):
        field = actions[kind][member]
        assert "minProperties" not in field
        require(field, "{ref}", "{x,y}", "never mix")
    require(actions["text"]["submit_ref"], "Requires explicit auto_submit=true")
    require(actions["key"]["modifiers"], "One to four distinct", "HOME", "APP_SWITCH")


def test_discovery_bundle_digest(discovery):
    """Lock the cross-attachment discovery bundle digest from the proposal."""
    _, catalog = discovery
    assert catalog.digest == "d9ad253cd5510d0a834ff5066d2241bdae1724736f722d0dd7771a6fb31bc17c"


@pytest.mark.parametrize("with_skill", [False, True])
def test_model_visible_catalog(discovery, with_skill, tmp_path):
    path, catalog = discovery
    skill = SKILL.read_text(encoding="utf-8").strip()
    visible = {}

    def generate(messages, tools, choice, config):
        system = messages[0].text
        if system.count(catalog.instructions.strip()) != 1 or system.count(skill) != int(with_skill):
            pytest.fail("unexpected instructions or Skill delivery")
        assert len(tools) == len(ALL_MCP_TOOLS) == 14
        assert {t.name for t in tools} == set(ALL_MCP_TOOLS)
        for tool in tools:
            visible[tool.name] = (
                tool.description, tool.parameters.model_dump(by_alias=True, exclude_none=True)
            )
        # Only the delivery path is under test, without evaluating any model decision.
        return ModelOutput.from_content("mockllm", "offline")

    task = mobile_use_behavior(task_ids="I05", guidance_path=str(path), with_skill=with_skill)
    log = inspect_eval(task, model=get_model("mockllm/catalog", custom_outputs=generate),
                       log_dir=str(tmp_path), display="none", fail_on_error=True)[0]
    assert log.status == "success"
    for tool in catalog.tools:
        if visible[tool.name] != (tool.description, model_visible_params(tool.input_schema)):
            pytest.fail(f"{tool.name} changed between ToolParams and mock model")
    assert_region_visible(visible["snap"][1])
    branches = visible["act"][1]["properties"]["operation"]["anyOf"]
    assert [b["properties"]["type"]["enum"] for b in branches] == [
        ["tap", "long_press"], ["text"], ["swipe"], ["scroll"], ["key"], ["double_tap"], ["pinch"],
    ]
    assert set(visible["app"][1]["properties"]) == {
        "kind", "query", "reference", "scope", "app", "target", "restore_foreground",
        "allow_borrowed", "allow_stop_playback",
    }
