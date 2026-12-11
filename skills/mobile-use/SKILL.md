---
name: mobile-use
description: Operate an Android phone reliably through mobile-use-vnext MCP tools—virtual display workflows, app lifecycle, on-demand screenshots, delta tree reading, local inspect, proactive keepalive, and human-in-the-loop handoff.
---

# Mobile Use Playbook (`mobile-use-vnext`)

Use this guide whenever you control an Android device through the 14 `mobile-use-vnext` MCP tools. It complements the MCP tool descriptions with task-oriented workflows, tool-selection rules, and anti-patterns.

## 1. Mental Model & Tool Map

`mobile-use-vnext` runs by default in **virtual display mode** (`mode=virtual`): an isolated off-screen display so you do not disturb the phone user's primary screen (`display 0`). In **primary mode** (`mode=primary`), you share display 0 directly.

The 14 tools fall into 4 groups:

| Group | Tools | Role |
| :--- | :--- | :--- |
| **Lifecycle & Lease** | `start`, `keepalive`, `end` | Open a session, proactively extend lease across pauses, and tear down cleanly |
| **Observe & Wait** | `observe`, `wait_for`, `snap`, `watch`, `inspect` | Read UI trees, wait for changes, inspect static/motion visuals, and look up local node details |
| **Act & System** | `act`, `app`, `shell` | Drive UI interactions (`act`), manage app windows (`app`), and run non-UI system commands (`shell`) |
| **Notify & Diagnostics** | `notify`, `status`, `diagnose` | Alert the phone user, check live state/readiness, and investigate repeated failures |

**Strict JSON & Reference Rules:**
- **Never send explicit `null`** for optional fields, and **never include fields from another `act` `operation.type`**. Omit unused fields completely.
- `O...` (first token on `obs`, ~15 min input window) is consumed one-way by `act` and mutating `app` calls (`open`, `claim`, `handoff`, `close`, `kill`). Pre-claim rejections keep `O` valid.
- `P...` (`op=...` or `session.origin`) identifies an operation/session. Pass an active `O` or `P` to `observe`, `wait_for`, `snap`, `watch`, `keepalive`, `shell`, `end`, `app(list)`, `status`, and `diagnose`.

---

## 2. Core Workflows (Playbooks)

### Playbook A: Cold Start & Launch an App
1. Call `start({})` directly (call `status({})` first only if readiness is unclear; never call `start` when `can_start=false`).
2. **Expect a blank/black screen (`fg=none`) in virtual mode.** A newly created virtual display has no app running yet—this is normal, NOT a display error. Do not waste calls on `snap`, `observe(full=true)`, `diagnose`, or restarting the session.
3. Discover the exact package name with `app({"kind": "find", "query": "<name>"})` (no session/reference needed, does not consume `O`).
4. Launch it with `app({"kind": "open", "reference": "<ready O>", "target": {"app": "<package>"}})`.
   - Put the package in `target.app` (top-level `app` only filters `kind="list"`).
   - If `open` returns `open_refused_primary_foreground`, the user is actively using that app on the primary screen (`O` stays valid)—ask the user or wait instead of forcing it.
   - To borrow an existing primary-display task into the virtual display instead of launching fresh, list with `app({"kind": "list", "reference": "<O or P>", "scope": "primary"})` and call `app({"kind": "claim", "reference": "<ready O>", "target": {"task_id": <id>}})`.

### Playbook B: Fast, Reliable UI Interaction (`act`)
- **Prefer `{ref}` over `{x,y}`** (e.g. `{"ref": "n4"}`): ref targets benefit from automatic bubbling, safe point selection, and zero-dispatch revalidation recovery.
- **Tap / Long Press**: `bubble=true` is the default for `{ref}` and resolves nearby clickable containers automatically. Omit `bubble` for `{x,y}`.
- **Text Input (One-Shot)**:
  - `act(text)` **auto-focuses** the field, writes the full string, verifies readback, and submits via `ENTER` by default (`auto_submit=true`, `submit_ref="enter_key"`).
  - Do **not** tap the input first, and do **not** send a separate `key(ENTER)` afterward.
  - For multi-field forms, drafts, multi-line text, or **clearing a field (`text=""`)**, explicitly pass `"auto_submit": false`.
  - To submit by tapping a button, pass `"submit_ref": "n<ref>"` (no ENTER fallback if that tap fails).
- **Coordinate Gestures** (`double_tap`, `pinch`):
  - `double_tap`: `{"type":"double_tap","target":{"x":<x>,"y":<y>}}` taps one pixel twice in one call (e.g. zoom a photo at its center).
  - `pinch`: `{"type":"pinch","target":{"x":<x>,"y":<y>},"direction":"expand"|"contract"[,"amount":"small"|"normal"]}` holds the midpoint and moves both contacts symmetrically; omit `amount` for `normal`.
  - Coordinates are **`O.screen` pixels**, not JPEG pixels; convert with the image's `screen.width/height` and pixel size, never contact-sheet cells.
  - One call consumes one `O`. `outcome=executed` only proves the sequence reached the app; verify the zoom with the returned `O` or `snap`. Static 422 keeps `O` valid; retry with another pixel/tier and a new `P`.
  - Do not pass `ref`, `bubble`, `duration_ms`, `from`/`to`, `key`, `text`, `modifiers`, `container`, `auto_submit`, or `submit_ref`; cross-branch members are rejected.
- **Scrolling**:
  - Always use `scroll` (not raw `swipe`) for lists and feeds.
  - `direction` is the **content/viewport direction**: `down` reveals content further down (swipes upward); `right` reveals content further right (swipes left).
  - You can pass any ref inside the scrollable area as `container.ref`—it auto-resolves to a compatible scrollable container.
  - Use `amount`: `step` (~15%), `half` (~30%), `page` (~60%, default), or `full` (~85%). Do not pass `duration_ms` on `scroll`.
  - Read `effect=observed` (content moved) or `effect=not_observed` (hit end/stuck); if no `effect` line appears, check tree changes or call `snap`.
- **Post-action burst (`act(..., watch={fps,frames})`)**: When the interesting motion starts immediately after the action (first seconds of a video, a transition, an animation that a later `watch` would miss), add `watch` to the same `act`. Sampling starts right after the action is confirmed and ends before the post-action tree; the one response returns a numbered contact sheet plus the final `O`, with `act_watch=complete/failed/not_started` reported independently. `watch` and `image=true` are mutually exclusive. Read `capture_start_after_action_ms`/`capture_to_observation_ms` and `summary.frame_offsets_ms` to anchor events in time.
- **On `act` rejections**:
  - `outcome=not_executed` (pre-claim static rejection): `O` is still valid—retry with the **same `O`** using the first `executable=true` ref in `candidates`, `target_center` as `{x,y}` (omitting `bubble`) if provided, or `inspect(reference=same O, node=ref)`.
  - `target_changed`: `O` was consumed—retry using the newly returned `O`.
  - `act(text)` returning `partial` (`text_submit_not_executed`) or `uncertain`: text may already be written—inspect the returned `O` or call `observe(active session P)` before deciding next steps; never blindly resend text.

### Playbook C: On-Demand Visuals (Trees First, Images Only When Needed)
Choose the lightest visual mode that answers your question:

| Situation | Right Tool & Setting | Why |
| :--- | :--- | :--- |
| Routine menus, settings, forms, text lists | `act` / `wait_for` with `image=false` (default) | UI trees are fast, compact, and carry exact refs |
| You **already expect** the next screen to require visual inspection (photo, map, chart, WebView/canvas, visual verification) | `act(..., image=true)` or `wait_for(..., image=true)` | One round-trip returns both new `O` and screenshot; avoids an extra `snap` |
| **Post-hoc** static check after an action (`hint=snap`, sparse/unchanged tree, or verifying current state) | `snap({"reference": "<O or P>"})` | Read-only, skips tree capture, does not consume `O` or replace it |
| Observing **motion** (video playback, animation, countdown, loading progress) | `watch({"reference": "<O or P>", "fps": 1, "frames": 6})` | Returns a single numbered contact sheet without touching `O` |
| Motion that starts **right after an action** (press play, open a page with an entrance animation) | `act(..., watch={"fps": 1, "frames": 12})` | Sampling begins at action confirmation—before the post-action tree—so the first scene is not missed |

Never turn `image=true` on for every `act` by habit, and never pair `act` + `snap` when you already knew before acting that you needed the resulting screenshot.

### Playbook D: Waiting, Deltas, and Local `inspect`
- **Waiting**: Use `wait_for` (`query`, `absent_query`, and/or `stable=true`, `timeout_s` 1–40s) instead of polling with repeated `observe` calls. `wait_for` returns a usable new `O` even on `trigger=timeout`. For dynamic text (page numbers, counters, either-of states), set `query_mode="regex"` to use case-insensitive RE2 patterns (per-field, no lookaround/backreferences).
- **Keep `full=false` by default**: Delta trees carry every UI change, and the server automatically falls back to `full` whenever a baseline is missing or delta is not smaller. `full=true` is **not** fresher or more detailed—set `full=true` only once if the referenced `base` full tree was evicted from your context.
- **Avoid redundant `observe`**: `start`, `act`, mutating `app` calls, and `wait_for` already return the latest `O`. Call `observe` only when you need a new tree without acting or waiting.
- **Always narrow `inspect`**: When a label shows `truncated=true`, or you need exact `[l,t,r,b]` bounds or hidden details, call `inspect` with `"node": "n<ref>"` or `"query": "<substring>"`. Avoid calling `inspect` with only `reference`, which dumps the entire detailed tree (up to 128 KiB).

### Playbook E: Human-in-the-Loop Escape (Login, CAPTCHA, Biometrics, Payments)
Never brute-force login credentials, `protected=true` password fields, CAPTCHAs/anti-bot challenges, 2FA, biometric prompts, or payment confirmations. Hand the screen to the user cleanly:

1. **Extend the lease first**: Call `keepalive({"reference": "<O or P>", "duration_minutes": 30})` (or more) so the session does not expire while waiting on the user.
2. **Move the app to the primary display (virtual mode only)**:
   - Call `app({"kind": "handoff", "reference": "<ready O>", "target": {"app": "<package>"}, "restore_foreground": true})` (or `{"task_id": <id>}`).
   - `restore_foreground=true` best-effort brings the handed-off task to the primary foreground unless the user is already in another app.
   - *(In `mode=primary`, the app is already on display 0—skip `handoff`.)*
3. **Alert the user**: Call `notify({"text": "<clear action needed on phone>"})` and/or explain in chat what needs manual completion.
4. **Resume once the user confirms**: In virtual mode, call `app({"kind": "list", "reference": "<O or P>", "scope": "primary"})` and `app({"kind": "claim", ...})` to bring the task back, or call `observe` in primary mode.

### Playbook F: Proactive Lease Management & Clean Teardown
- **Lease mechanics**: `start` grants 30 min. Accepted device work, plus a read-only call whose explicit `O`/`P` locates the active session, extends the lease to `>=20 min`: `status`/`diagnose` at reference resolution, `snap`/`watch`/`app list` after work admission, `inspect` after the tree read succeeds. Rejected admission, a failed `inspect` read, or a reference that does not locate the active session does NOT renew. **`app find`, `notify`, `status({})`, `diagnose({})` and thinking/tool pauses do NOT renew the lease.**
- Call `keepalive(reference, duration_minutes=30..60)` (supports 5–120 min) **before** long reasoning, multi-step read-only analysis, cross-tool work, or waiting on the user if you will not make an explicit `O`/`P` read.
- Note that `keepalive` **overwrites** the deadline from now (calling it with default `30` can shorten an existing longer lease) and does not extend `O`'s ~15 min input window.
- **Teardown**: Call `end({"reference": "<O or P>"})` when finished. If virtual mode has unreturned `borrowed` tasks, `end` refuses with `end_refused_borrowed`—prefer returning them with `app(handoff)` first, or explicitly pass `"allow_borrowed": true` if discarding them is intended.

### Playbook G: Proper Boundary for `shell` & Diagnostics
- **`shell` is a non-UI system escape hatch** (files, system properties, package metadata/diagnostics not exposed by `app`; Android `cmd clipboard` is unimplemented—use `act` `key` for UI copy/paste).
- **Never** use `shell` to run `am start`, `monkey`, `am force-stop`, `pm list`, or routine `input` taps/swipes/text—use `app` and `act` so virtual-display isolation, task ownership, and cleanup stay intact.
- `shell` does **not** consume or publish `O`, and commands default to display 0.
- Use `status` for routine readiness/`O`/`P` checks; use `diagnose` only when troubleshooting repeated errors or session failures (`error_counts` and short `timeline`).

---

## 3. Reading Compact Output (`obs` & Trees)

```text
result v4 ok op=P7391_12
obs O4821_72 fg=com.android.settings#177 at=22:05:11 screen=1080x2400@115

tree v5 full nodes=6

n1 root 0,0,1080,2400
 n2 input 606,120 "Search" value="" hint="Type keywords"
 n3 scroll 0,300,1080,2400 axis=y
  n4 button 540,420 "Network"
  n5 "Connected"
  n6 switch 966,540 "Wi-Fi" tap checked=true
end tree
end result
```

- **Omitted roles**: A node starting with `"..."` defaults to `text` (`n5`); otherwise omitted role defaults to `view`.
- **Geometry**: `root` and `scroll` show `l,t,r,b`; other nodes show center `x,y`; `@` matches nearest ancestor geometry; `-` means unknown.
- **Implied actions**: `button` implies `tap`, `input` implies `text`, `scroll` implies `swipe`; `!tap`/`!text`/`!swipe` means that capability is absent.
- **Deltas**: `~` updates fields, `+` adds nodes, `-` removes refs, `children` reorders children, `=` replaces a subtree. Always apply each delta independently to the full tree named by `base` (never stack deltas). Shorthand `base=_72` is for reading only—always pass a full `O...` in requests.
- **Signals**: `hint=snap` -> `snap(O)`; `hint=wait_for` -> `wait_for`; `change=matched_base` -> screen returned to a prior baseline (not a no-op); follow `recovery entry=... ref=...` with the exact ID shown.

---

## 4. Anti-Pattern Quick Reference

| Anti-Pattern | Better Approach |
| :--- | :--- |
| Panicking over blank/black screen (`fg=none`) right after `start({})` | Normal virtual-display initial state—immediately call `app(find)` + `app(open)` |
| Repeating `act` + `snap` on every step, or setting `act(image=true)` on every step | Default `image=false`; use `act(image=true)` only when expecting visual inspection; use `snap` post-hoc |
| Pressing play/opening a page, then calling `watch` only after `act` returns and missing the first scene | Add `watch={fps,frames}` to the triggering `act` so sampling starts at action confirmation |
| Calling `inspect({"reference": O})` with no `node` or `query` | Always narrow with `node="n<ref>"` or `query="..."` |
| Passing `full=true` repeatedly on `observe` / `wait_for` | Keep `full=false`; only pass `full=true` once if the `base` full tree is missing from context |
| Polling with repeated `observe` calls | Use one `wait_for` with `query`, `absent_query`, and/or `stable=true` |
| Running `am start`, `am force-stop`, `pm list`, or `input` via `shell` | Use `app` for app lifecycle and `act` for UI actions |
| Tapping an input box, calling `act(text)`, then sending `key(ENTER)` | One `act(text)` auto-focuses, writes, verifies, and submits by default |
| Brute-forcing login, CAPTCHA, or `protected=true` fields | `keepalive` -> `app(handoff, restore_foreground=true)` -> `notify` -> `app(claim)` after user finishes |
| Letting a session expire during long thinking or read-only checks | Proactively call `keepalive(reference, duration_minutes=30..60)` beforehand |
| Sending `"query": null` or mixing `scroll`/`swipe`/`text` fields in `act` | Omit all unused optional and non-branch fields |
