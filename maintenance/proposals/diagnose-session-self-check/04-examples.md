# 04 供执行者对照的 MCP 文本

下列为合成回执，工具请求为 JSON。不同小节独立。数值用于解释字段，不能作为实测证据。[01](01-contract.md) 定义字段和省略，[03](03-metrics.md) 定义样本排序。先构造结构化夹具，再由生产排版器生成文本与逆解析对照，不直接拼接这些字符串作为生产结果。

## 1. 默认自检 {}

```text
result v4 ok
diagnosis summary="当前会话记录到 1 次等待超时" coverage=session truncated=false
diagnosis.session origin=P3439_222 state=active mode=virtual elapsed_ms=12400
diagnosis.stats coverage=full_session
diagnosis.operations total=2 retained=2 finished=2 running=0 errors=0 uncertain=0 partial=0
diagnosis.tools={"start":1,"wait_for":1}
diagnosis.issues=[]
diagnosis.wait total=1 timeout=1 timeout_met=0 timeout_unmet=1 timeout_unknown=0 timeout_unspecified=0
diagnosis.observation published=2 complete=2 partial=0 failed=0
diagnosis.quality stable=1 unstable=1 unknown=0
diagnosis.performance_ms p50=1200 p95=8124 max=8124
events v1 entries=1
event op=P3439_223 tool=wait_for wait=timeout condition=unmet elapsed_ms=8026 retained=true
end events
end result
```

可见 issues 为空与 wait 超时同时成立。若该场景的 P 已被淘汰，计数仍在，代表行改为 retained=false。

## 2. 同一快照的详细自检 {"detail":true}

```text
result v4 ok
diagnosis summary="当前会话记录到 1 次等待超时" coverage=session truncated=false
diagnosis.session origin=P3439_222 state=active mode=virtual elapsed_ms=12400 started=2026-12-30T20:40:44+08:00
diagnosis.stats coverage=full_session
diagnosis.timing_ms={"service_uptime":3184285,"session_elapsed":12400}
diagnosis.operations total=2 retained=2 finished=2 running=0 errors=0 uncertain=0 partial=0
diagnosis.retention operations_evicted=0 observations_retained=2
diagnosis.tools={"start":1,"wait_for":1}
diagnosis.issues=[]
diagnosis.wait total=1 timeout=1 timeout_met=0 timeout_unmet=1 timeout_unknown=0 timeout_unspecified=0
diagnosis.wait_breakdown standalone=1 attached=0 exists=0 absent=0 unique=0 stable=0 elapsed=0 timeout=1
diagnosis.wait_ms total=8026 max=8026
diagnosis.observation published=2 complete=2 partial=0 failed=0
diagnosis.quality stable=1 unstable=1 unknown=0
diagnosis.quality_stop={"stable":1,"timeout":1}
diagnosis.tree full=1 delta=1 unchanged=1 matched_base=0 detail_only=0
diagnosis.nodes samples=2 min=12 avg=12 max=12
diagnosis.identity comparisons=1 retained=10 created=2 retired=2
diagnosis.queue queued=0 timeout=0 rejected=0 wait_ms=0
diagnosis.performance_ms p50=1200 p95=8124 max=8124
performance v1 unit=ms
perf tool=all count=2 avg=4662 p50=1200 p95=8124 max=8124
perf tool=start count=1 avg=1200 p50=1200 p95=1200 max=1200
perf tool=wait_for count=1 avg=8124 p50=8124 p95=8124 max=8124
end performance
stages v1 unit=ms
stage name=capture count=2 calls=5 avg=500 p50=200 p95=800 max=800
stage name=projection count=2 calls=5 avg=50 p50=20 p95=80 max=80
stage name=wait count=1 calls=1 avg=8026 p50=8026 p95=8026 max=8026
end stages
slowest v1 entries=2
slow op=P3439_223 tool=wait_for operation_ms=8124 retained=true wait_ms=8026
slow op=P3439_222 tool=start operation_ms=1200 retained=true
end slowest
events v1 entries=1
event op=P3439_223 tool=wait_for wait=timeout condition=unmet elapsed_ms=8026 retained=true at=2026-12-30T20:40:54.124+08:00
end events
timeline v2 events=2
event {"seq":1,"at":"2026-12-30T20:40:45.2+08:00","operation_id":"P3439_222","tool":"start","phase":"finished","observation_status":"complete","retained":true}
event {"seq":2,"at":"2026-12-30T20:40:54.124+08:00","operation_id":"P3439_223","tool":"wait_for","phase":"finished","wait_trigger":"timeout","condition":"unmet","observation_status":"complete","retained":true}
end timeline
end result
```

这里的 capture 平均值分母为 2 个 P，calls=5 只表达实际完成五次采集。正常 start 没有代表异常，但仍在严格时间线。按需专项组无请求时省略，不能认为每个会话都使用过 text、watch 或 app。

## 3. 操作 {"reference":"P3439_285"}

```text
result v4 ok
diagnosis summary="等待超时，目标条件未满足" coverage=original_record truncated=false op=P3439_285
diagnosis.operation tool=wait_for state=finished phase=finished origin=P3439_222
diagnosis.references input=O8467_236 output=O8467_237
diagnosis.timing_ms={"operation":8124,"wait":8026}
diagnosis.wait until=absent trigger=timeout condition=unmet total=1 elapsed_ms=8026
diagnosis.observation O=O8467_237 status=complete
diagnosis.quality state=unstable samples=4 stop_reason=timeout
diagnosis.tree tree_change=unchanged
diagnosis.issues=[]
end result
```

## 4. 操作 {"reference":"P3439_285","detail":true}

```text
result v4 ok
diagnosis summary="等待超时，目标条件未满足" coverage=original_record truncated=false op=P3439_285
diagnosis.operation tool=wait_for state=finished phase=finished origin=P3439_222
diagnosis.session state=active mode=virtual origin=P3439_222
diagnosis.references input=O8467_236 output=O8467_237
diagnosis.lifecycle created_at=2026-12-30T20:48:38.816+08:00 finished_at=2026-12-30T20:48:46.940+08:00
diagnosis.timing_ms={"operation":8124,"service_uptime":3184300,"session_elapsed":674000,"session_offset":474816,"wait":8026}
diagnosis.wait_plan until=absent stable=false timeout_ms=8000
diagnosis.wait until=absent trigger=timeout condition=unmet total=1 elapsed_ms=8026 observation_id=O8467_237 matches=[n1634]
diagnosis.observation O=O8467_237 status=complete retained=false
diagnosis.quality state=unstable samples=4 stop_reason=timeout
diagnosis.tree format=delta base=O8467_230 previous=O8467_236 nodes=214 tree_change=unchanged
diagnosis.comparison previous_nodes=214 node_delta=0
diagnosis.identity retained=210 created=4 retired=4
stages v1 unit=ms
stage name=capture calls=4 elapsed=800
stage name=projection calls=4 elapsed=80
stage name=wait calls=1 elapsed=8026
end stages
diagnosis.issues=[]
timeline v2 events=3
event {"at":"2026-12-30T20:40:44+08:00","phase":"session","code":"active"}
event {"at":"2026-12-30T20:48:38.816+08:00","phase":"operation","code":"running","operation_id":"P3439_285"}
event {"at":"2026-12-30T20:48:46.940+08:00","phase":"operation","code":"finished","operation_id":"P3439_285"}
end timeline
end result
```

此时对 O8467_237 单查必须仍为 record_unavailable。不得为这份摘要扩容 O 或增加续租入口。等待结局在 wait 行，时间线的 finished 不表示条件满足。

## 5. 观察 {"reference":"O8467_353"}

```text
result v4 ok
diagnosis summary="观察已被认领并退休" coverage=original_record truncated=false
diagnosis.observation O=O8467_353 origin=P3439_222 revision=170 status=complete
diagnosis.source op=P3439_410 tool=act.tap
diagnosis.capture age_ms=10120
diagnosis.quality state=stable samples=2 stop_reason=stable
diagnosis.tree format=full nodes=179
diagnosis.visual change=minor
diagnosis.lifecycle state=retired claimed_by=P3439_411 claimed_by_retained=true
diagnosis.issues=[]
end result
```

## 6. 观察 {"reference":"O8467_353","detail":true}

```text
result v4 ok
diagnosis summary="观察已被认领并退休" coverage=original_record truncated=false
diagnosis.session state=active mode=virtual origin=P3439_222
diagnosis.timing_ms={"service_uptime":3860000,"session_elapsed":1355420}
diagnosis.observation O=O8467_353 origin=P3439_222 revision=170 status=complete retained=true
diagnosis.source op=P3439_410 tool=act.tap retained=true
diagnosis.capture age_ms=10120 captured_at=2026-12-30T21:03:09.320+08:00
diagnosis.screen width=1264 height=2780 rotation=0 display=1258
diagnosis.quality state=stable samples=2 stop_reason=stable
diagnosis.tree format=full previous=O8467_352 nodes=179
diagnosis.comparison previous_nodes=179 node_delta=0
diagnosis.identity retained=170 created=9 retired=9
diagnosis.visual change=minor
diagnosis.lifecycle state=retired claimed_by=P3439_411 claimed_by_retained=true retired_at=2026-12-30T21:03:14.620+08:00 actionable_until=2026-12-30T21:04:09.320+08:00
diagnosis.issues=[]
timeline v2 events=3
event {"at":"2026-12-30T20:40:44+08:00","phase":"session","code":"active"}
event {"at":"2026-12-30T21:03:09.320+08:00","phase":"observation","code":"captured"}
event {"at":"2026-12-30T21:03:14.620+08:00","phase":"observation","code":"retired"}
end timeline
end result
```

## 7. 必测差异片段

以下只展示发生变化的行，不代替完整回执。

```text
diagnosis summary="主动作执行结果不确定，后置观察成功" coverage=original_record truncated=false op=P3439_729 outcome=uncertain
diagnosis.input claimed=true
diagnosis.warning code=action_completion_unknown
diagnosis.observation O=O8467_526 status=complete
diagnosis.visual change=major
```

```text
diagnosis.text_input write=executed submit=executed method=enter_key
diagnosis.warning code=text_enter_newline stage=submit reason=newline_inserted
```

```text
diagnosis summary="最近会话已正常结束" coverage=last_session truncated=false
diagnosis.session origin=P3439_222 state=ended mode=virtual elapsed_ms=1469000 reason=client_end
diagnosis.stats coverage=full_session
diagnosis.operations total=526 retained=255 finished=526 running=0 errors=4 uncertain=0 partial=0
diagnosis.retention operations_evicted=271 observations_retained=28
```

```text
result v4 ok
diagnosis summary="未找到可用的原记录" coverage=record_unavailable truncated=false
diagnosis.issues=[]
end result
```
