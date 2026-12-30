---
name: mobile-use
description: Operate an Android phone via mobile-use-vnext MCP. Use it to inspect live apps, perform or resume phone tasks with the user, or take a screenshot of the full screen, a UI node or a specific region.
---

# Mobile Use Playbook

Before every call ask: (1) What would prove the task is done? (2) What did the user authorize? (3) Which windows must stay open for the user? Read the latest result first and act on `error.message` and `note` lines directly.

## Quick Recovery Table

| Evidence | Next Step | Never Assume |
| --- | --- | --- |
| `snap` reports `target_changed` / `stale_screen` | Refresh with `observe`, then re-locate the object. | Ready `O` proves position, or plain crop proves identity. |
| `foreground_changed` | Read any new `O` first (else `observe`) and understand the dialog/task. | Old labels can be replayed across windows. |
| `not_executed` | Check claim, new `O`, and `recovery`; fix the cause. | Every refusal preserves input rights. |
| `executed` + missing tree, still, or burst | Recover only missing evidence (`observe` / `snap`); report missed moments. | Repeating an executed action to get a picture is safe. |
| `partial` or `uncertain` | Check `status(P)` and current page; complete only a proven missing, authorized step. | Visible draft or missing receipt proves nothing was sent. |
| Field readback or ENTER newline warning | Verify full visible text and submission state on latest `O` (or strict `snap`); never strip a prefix, blindly rewrite, or repeat ENTER after a newline. | Decorated hint prefix is invalid, or ENTER always submits. |
| Timeout, no match, or unchanged tree | Read the final frame, `wait.condition`, and `unknown`; wait for a better signal if still loading. | Timeout equals action failure, or empty `unknown` proves business success. |
| Revocation, cancellation, or `end_refused_borrowed` | Stop device input on revocation; hand off listed borrowed `task_ids` before retrying `end`. | Cancellation undid a dispatched command, or `retry_parameter` grants permission. |

## High-Risk Tradeoffs

### 1. Card vs Corner Child (`inspect` / `act`)
In a note card, a promoted title can match the outer card (`match n2 hit n9`) while a star icon is a separate child button. Check which control owns the action before tapping; if `inspect` returns `truncated=true`, narrow by `target` or `ref` instead of treating 5 blocks as all matches. On `no_safe_point`, `no_safe_trajectory`, or `blocking_refs`, clear the overlay or scroll—never force coordinates through a blocker.

For ref tap or long_press, prefer the declared or inferred action and normal bubbling for a card title. Use `assume_action=true` only when independent evidence, such as a screenshot of a separate custom button or known app behavior, supports that gesture on the target itself. It skips bubbling for a missing action. Matching text or `unsupported_node_action` alone is insufficient. Never enable it routinely or to bypass blockers or stale targets. Check authorization and the exact control for sensitive actions. After `action_assumed`, verify which control responded before retrying, even if the page looks unchanged.

### 2. Final Still vs Fleeting Burst (`snap` / `watch` / `act`)
Tree sufficient -> skip images. Final appearance alone -> `image=true` on the planned `act`/`wait_for`/`observe`, or `snap` for a live still (`node`, `region` band/rect). Only attach `watch` to `act` for motion starting right at action confirmation (a standalone `watch` cannot recover earlier frames). After `pinch`, check visual landmarks rather than `tree_change`/`visual_change` alone.

### 3. Waiting for Real Completion (`wait_for` / `act`)
Avoid waiting on a word already on the launching button or a title that loads before list items. Wait for a unique destination control, actual result, or empty state:

```json
{"reference":"O1","kind":"tap","target":{"ref":"n6"},"wait_for":{"target":{"text":"Search","role":"input","action":"text"},"until":"unique"},"image":true}
```

For two requirements (e.g. "Download" visible and "Preparing" gone), wait for the later signal and verify both on that same `O`.

### 4. Draft vs Search vs Consequential Submit (`act`)
Omit `submit` for drafts and multi-field forms. For one authorized submission, pass `submit="n..."` (visible button ref) or `submit="enter_key"` (single-line Enter-submit fields only; multiline editors usually insert a newline), and never submit again after automatic success. For messages, posts, or purchases, require independent evidence of the final content, destination, and receipt before acting or reporting completion.

### 5. User Handoff, Notifications, and Session Closure (`start` / `app` / `notify` / `keepalive` / `end`)
Check `status({})` before `start({})`, and open known packages directly (`app({"kind":"open","reference":"O1","target":{"app":"com.example.mail"}})`) or look them up with `app({"kind":"find","query":["Mail","com.example.mail"]})`. Use `shell` only for authorized non-UI work, `diagnose` for recurring failures or queue contention, and `keepalive` before a long pause.
- If the user is active in chat, ask there even after `app(handoff)`; send one concise `notify` only when they might miss a needed phone action or requested an alert.
- In virtual mode, confirm `app(handoff)` before telling the user a window is ready, wait for confirmation (virtual observations cannot see the primary screen), and hand off any `owned` draft window plus every `borrowed` task (including any task handed off and later reclaimed) before `end`.
