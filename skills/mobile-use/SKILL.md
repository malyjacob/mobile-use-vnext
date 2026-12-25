---
name: mobile-use
description: Operate an Android phone via mobile-use-vnext MCP. Use it to inspect live apps, perform or resume phone tasks with the user, or take a screenshot of the full screen, a UI node or a specific region.
---

# Mobile Use

1. **What would prove the task is done?** Read the latest result first. It might already contain the answer.
2. **What did the user authorize?** Preparing a message for review and sending it once call for different actions on the same screen.
3. **What must stay available?** A reference number can outlive its window. An unsaved draft might disappear with it.

Use the relevant branch below. Replace example packages, coordinates and references with current values. **O** identifies an observation. **P** identifies an operation. Pass the entire ID in `reference`.

| Evidence | What to do next |
| --- | --- |
| `snap` reports `target_changed` or `stale_screen` | Refresh with `observe`. Check the display, position and object again. Even a ready O can point to the wrong place. |
| `foreground_changed` | Read any new O in the error first. Otherwise get a fresh tree. Identify the task and prompt before continuing. Never replay across windows by label. |
| `not_executed` | Check for a new O, a claim and `recovery`. Correct the cause. Only reuse an O that still authorizes input. |
| `executed` with missing tree, still or burst | Recover just the missing evidence. Report any missed moment. Never repeat the action to get a picture. |
| `partial` or `uncertain` | Complete only a known missing, authorized step. If submission is unclear, check `status(P)` and the current receipt. Stop if a repeat could duplicate it. |
| Field readback warning | Check the entire visible text and destination before a search. Never strip a prefix or rewrite on a guess. Important submissions need independent evidence (§5). |
| Timeout, no matches or unchanged tree | Read the final frame, prompts and unknown candidates. Continue if the proof is there. If still loading, wait for a better signal (§4). |
| Cancellation, revocation or incomplete handback | Check the returned session and `recovery`. Stop on revocation. A dispatched command may still take effect after cancellation. An end refusal for borrowed tasks leaves control active. Pending cleanup after revocation grants no input (§8). |

## 1. Pick the window you intend to leave behind

Continue in the active session when possible. If unsure, check `status({})`. Use `start({})` only when a new session is needed and allowed. If start opened a session but lost the first tree, use `observe` with its P while active. A blank virtual screen with `fg=none` is normal.

**Find an answer in a new window.** If you know the package, go straight to open. Otherwise look up possible names with `app`.

```json
{"kind":"find","query":["Mail","com.example.mail"]}
```

`app(find)` is shorthand. Send `kind` for app operations. The array means OR. If `truncated` is true, narrow the search before judging whether an app is installed. Open the chosen package with `target.app` using `app({"kind":"open","reference":"O1","target":{"app":"com.example.mail"}})`. Check the task ID and ownership. Open can reuse a window or bring in a borrowed one.

**Prepare a draft.** Identify the account and conversation even if the app just opened. Plan how the user will keep editing before writing anything (§8).

**Continue in the user's window.** In virtual mode, check `app({"kind":"list","reference":"O1","scope":"primary"})`. Two windows of one app may contain different drafts. Respect `open_refused_primary_foreground`. Coordinate before moving an active window, then use `app(claim)` with the intended `target.task_id`. A claimed task is `borrowed`. In primary mode you share the user's screen directly. Only find, list and open are available there.

Use `status(O)` if input rights are unclear. Only the current ready O permits `act` or an app change. Once an operation claims O, it is consumed even if execution later fails. An old O can remain readable. A P never grants input. Serialize dependent calls. On a cache miss `app(find)` can join the same bounded FIFO as `app(list)`, `snap` and `watch`. Each reads after admission.

## 2. Decide what to touch

Suppose the user wants to star the “City Walk” card. A tap on the title opens the article. The star is a separate child.

- **Clear star on the current ready O.** Use its ref directly. Check the star state and any count change afterward. These local signs alone cannot prove the server saved it.
- **Ambiguous icon or clipped name.** Use `inspect({"reference":"O1","ref":"n2"})` for the stored subtree and bounds. A ref seen only in the detailed view works too. To search compact objects, try `inspect({"reference":"O1","target":{"text":"City Walk","action":"tap"}})`. Omit both `ref` and `target` for the entire detailed tree (up to 128 KiB).
- **A dialog took focus.** Read the new window first. If you lack a current tree, use `observe`. A stored card tells you nothing about who would receive the touch now.

In `match n2 hit n9`, n2 is the matching object and n9 supplied the text. A promoted label can match a card even when the source has no tap. A nested object's own match appears on its line. Several matching labels on one object count once. If `total` is ten but you see five separate blocks, check `truncated`. Expansion favors matches over unknowns and stops at five blocks or 32 KiB. Narrow the query or inspect by ref. One visible row in a screenshot cannot resolve all ten identities.

**Check the base before choosing a ref.** Full O1 shows Ava. A dialog has its own full O2. A later delta against O1 changes Ava to Ben. The next delta also names O1 and changes only the title. Ava returns. Apply deltas independently, even across a dialog. An empty delta shows the named full. If the base is missing, request `observe(full=true)`. Check `end tree` and `end result`.

Rows in `updates` replace all own fields. Children persist unless `children` supplies the final ordered list. `[]` clears it. New rows add nodes and `refs` can move existing nodes. `rest` keeps unlisted children in order, excluding direct refs anywhere in that list. `rest - n12` also drops n12.

**Check the touch.** Only a node with tap has `tap_confidence`. Omission means `native` (reported clickable). `declared` means the app advertises the action. `inferred` comes from layout. All three can receive bubbled taps. For `no_safe_point`, `no_safe_trajectory` or `blocking_refs`, inspect, scroll or resolve the overlay. Never tap through a blocker.

Prefer a ref. A fully enclosing layer in the same window may yield silently. Limited overlap or coordinate competition can produce warnings. Warning refs belong to the request O. Do not use coordinates to bypass a protected, disabled or cross-window boundary. An `ambiguous_point` near an editor calls for checking which input gained focus in the new O. Silence cannot prove the touch landed either. Coordinates alone cannot reliably detect a page change in the same window.

For a list, `scroll` in the intended container and compare an edge item with `effect`. A missing effect means movement is unknown. Check direction, container and list end before repeating. Coordinate scroll still checks its container and path. Use `swipe` for a particular finger path.

## 3. Choose the right moment to look

For a chart, use a value already in the tree if that's all the user needs. For line colors, get a still. To see which line flashed first, plan a burst before triggering it.

**One still.** `snap({"reference":"O1","node":"n2"})` captures what's now at the original location. `snap({"reference":"O1","node":"n2","strict":true})` checks identity and position once, then captures the original area. If strict capture reports `target_changed` or `stale_screen`, get a fresh observation and locate the object again. A plain crop of the old spot cannot confirm identity. A failed snap provides no new O.

Use `snap({"reference":"P1","region":"middle"})` for an overlapping full-width band (`top`, `middle` or `bottom`). O and P both work for bands or the whole screen. For the latter, pass only `reference`. Only O supports a node or a rectangle. Choose one. Even `strict=false` requires a node.

For `snap({"reference":"O1","region":[120,200,960,2248]})`, check the returned `image.crop`. Suppose the JPEG is 420 by 1024 and `crop=[120,200,960,2248]` on a 1080 by 2400 screen. The right and bottom edges are exclusive. Pixel (10, 20) maps to (141, 241). Scale each pixel center by the crop size divided by the JPEG size on that axis, add the origin and round down. Use the whole screen when uncropped. Do not rotate again. Use a current ready O for input. A contact sheet has separate offsets and scales for each frame.

**Final appearance.** Skip `watch`. Use `image=true` on the page-opening action when you need its post-action view. For a chart that renders later, include a completion signal (§4) and verify it in the returned tree. For a page already loading, use `wait_for(image=true)`. After user edits, `observe(image=true)` refreshes both tree and picture.

**Fleeting event.** To sample about two seconds from action confirmation, attach `watch` alongside `operation` in `act`.

```json
{"reference":"O1","operation":{"type":"tap","target":{"ref":"n8"}},"watch":{"fps":2,"frames":5}}
```

Omit `wait_for` and `image=true` with a burst. The final tree comes afterward. Use standalone `watch` only for motion still ahead. The planned span is `(frames - 1) / fps`. Read numbered frames and their offsets. Account for start delay, dropped frames and multiple frames showing the same event. A later still cannot recover a missed flash.

**After a pinch**, the chart can look larger despite `tree_change=unchanged`. `matched_base` means a return to an earlier full. Animation alone can give `visual_change=major`, while fine lines may change too little to register. Never repeat a gesture based only on these signals. Check the scale or a recognizable landmark.

## 4. Wait for evidence of the result

Use a plain `act` to explore an unfamiliar page. For a known destination, choose the strongest available signal. Prefer direct evidence of the requested change, then a control unique to the page, an actual result or empty state, or disappearance of an observed loading indicator. Use stability or a delay only when a better signal is unavailable. Pick one check that fits the task.

**Opening Search.** The word “Search” already appears on the launching button. Wait for the editable field instead. If you also need its appearance, keep `image` and `reference` at the top level of `act`.

```json
{
  "reference": "O1",
  "operation": {"type": "tap", "target": {"ref": "n6"}},
  "wait_for": {
    "target": {"text": "Search", "role": "input", "action": "text"},
    "until": "unique"
  },
  "image": true
}
```

Check `outcome` for execution (a successful act can omit `outcome=executed` in text) and `wait.trigger` for why waiting ended. If the new ready O2 shows the right field, use its ref with O2. If still loading, use standalone `wait_for({"reference":"O2","target":{"text":"Search","role":"input","action":"text"},"until":"unique","timeout_s":5})` without tapping Search again.

Inline waiting starts after confirmed execution and defaults to 5 seconds. Standalone `wait_for` needs both `reference` and `timeout_s`. Use 1–40 seconds, at least 2 for `stable=true`. Allow extra time for the action and final capture. Both forms read fresh compact trees and can return on the first match. A matching label may predate the action. Neither tracks a ref across frames.

**Results still loading.** A “Replies” title can appear while the list is empty. Look for a real reply or an explicit empty state. If the “Popular” tab matches but its selected state does not, inspect the object and its text source, unknown states, visual styling and actual list. The label alone cannot establish the sort order. For a periodical, look for the current issue number on the page instead of the library entry's title.

**Match the actual label.** In `inspect` and both waits, combine `text`, `role` and `action` as needed on one compact object. Text matches a substring of each displayed label, value or hint separately. `match="exact"` requires a whole segment. Both ignore case. Hidden text, resource names and clipped suffixes are outside the search. If the observed regional spellings are “Color” and “Colour”, try `wait_for({"reference":"O2","target":{"text":"^Colou?r$","match":"regex"},"timeout_s":5})`. RE2 ignores case by default and searches anywhere unless anchored.

Add `state` beside `target` for known `checked`, `selected`, `enabled`, `focused` or exact input `value` (including case and spaces). Any definite mismatch rules the object out. Otherwise missing evidence is `unknown`, distinct from false.

- `until="exists"` is the default with a target.
- `until="unique"` requires exactly one target before checking its state. `wait_for({"reference":"O2","target":{"text":"Sync","role":"switch"},"state":{"checked":false},"until":"unique","timeout_s":5})` keeps waiting if two switches match the name, even when only one is off. A unique switch could still be a replacement.
- `until="absent"` needs a readable compact tree with no matches or unresolved candidates. Absence of a spinner cannot prove loading ever started.

**Two requirements.** An export needs “Download” visible and “Preparing” gone. Wait for the likely later signal with `wait_for({"reference":"O2","target":{"text":"Download"},"timeout_s":8})`. Check both on the same returned O. If “Preparing” persists, try `wait_for({"reference":"O3","target":{"text":"Preparing"},"until":"absent","timeout_s":5})` on that new O and recheck both. A stable error needs attention immediately.

**Timeout.** Only a target wait with a published O has `wait.condition`, describing just that frame. `trigger=timeout` can coexist with `condition=met`. On a readable frame, `matches` and `unknown` list up to 20 refs each from the new O, even for an empty delta. Check totals for larger sets.

`stable=true` needs three consecutive equal content summaries. Only the last sample must meet the target. A sparse or stable tree alone cannot prove readiness or rule out animation. After a short stability timeout, read the final frame before deciding whether anything is still missing. With neither target nor stability, `wait_for({"reference":"O2","timeout_s":3})` delays once and captures (`trigger=elapsed`). In `act`, `"wait_for":{}` delays five seconds. Omit it for ordinary exploration.

## 5. Decide whether to submit before writing

Prefer the field's ref. `act(text)` focuses and replaces the field. The same text can call for three different choices.

- **Draft for review.** Keep `auto_submit=false` (default). Check the value and conversation. Keep drafts unsent and the editor available (§8).
- **Authorized search.** If you need to review the field first, write with `image=true` and check the result before tapping Search. For a known safe submission, `auto_submit=true` uses one ENTER by default. `submit_ref` requires explicit `auto_submit=true` and selects a button instead. Button failure never falls back to ENTER. Never submit again after a successful automatic submission.
- **Message or purchase.** Require authorization and independent evidence of the full content and destination. Verify a receipt or sent item specific to this request. An old receipt can look convincing. A visible draft or missing receipt alone cannot prove nothing was sent.

**Check the two stages.** Write-only calls omit `text_input`. For a claimed automatic submission, read `text_input.write` and `text_input.submit` separately. The app can reformat even a verified value later.

| Evidence | Decision |
| --- | --- |
| `focus_unconfirmed`, `outcome=uncertain` | The focus tap was dispatched without writing. If the response includes a fresh ready O, use that page directly. Otherwise follow recovery. |
| `text_focus_conflict` | Another editor also reported focus. Verify the intended field. Do not infer a failed write or a sent ENTER. |
| Write accepted, `text_readback_mismatch` or `text_readback_unavailable` | An accepted write-only action stays `executed`. Check the field in the resulting observation. Unavailable readback gives no text to compare. |
| Write executed, submit not executed, `outcome=partial` | No submit was sent. Confirm content, destination and authority on the latest ready O before completing only the missing step. |
| Submit uncertain | Check P and the app for a matching receipt. Stop if duplication is still possible. |

**When a search field echoes its hint.** At `stage=verify`, `reason=suspected_decorated_prefix` means the readback exactly equals the text shown in the hint state just before writing followed by the whole request. The prefix may be real. Overwriting a nonempty field may instead give `length_changed`. Neither `expected_len` nor `actual_len` can identify a prefix. An exact `state.value` check sees the reported value including any prefix.

If a partial response lacks an image, use the current field node with `strict=true` on `snap`. For an authorized, clearly unsent search, verify the entire visible query and destination, then tap Search once with the current ref and check the results. Stop if the text is clipped, the target changed or submission is uncertain.

## 6. Change course when progress stalls

- **One unclear outcome.** Query `status(P)`. An unknown P cannot rule out dispatch. An active session can supply a fresh tree via `observe` with a valid session reference. A later observation cannot settle an uncertain past action by itself.
- **Repeated contention.** `state=running` in text or `operation_state=running` in structured results with `phase=queued` can mean the call is still waiting for admission. For recurring issues use `diagnose`. Check `schedule`, `coverage` and `truncated`. Missing records call for a specific status check.
- **Repeated UI failure.** Identify what a different route would add. A saved copy may answer a historical question. It cannot establish a live balance. If the next attempt adds no evidence, stop and explain the blocker.
- **A system check is necessary.** Use `shell` only for authorized non-UI diagnostics or file work. It is not automatically scoped to the virtual display. Check exit status, timeout and truncation separately. Refresh if the screen may have changed. Keep window management in `app` and UI input in `act`.

## 7. Ask for a decision or offer the phone

A preference question needs only a conversation. A protected login, personal confirmation or unreliable control may need the user's hands. Keep credentials on the device.

**Before a pause**, use `keepalive` if needed. It sets the lease from now and can shorten it. It cannot extend the roughly 15-minute input window of an O. Thinking and phone notifications do not renew the lease.

**Offer the right window.** In virtual mode, use `app(handoff)` with the intended task ID. `restore_foreground=true` is best effort. Verify the move before telling the user where the window is. In primary mode they can act directly.

**Choose one channel.** If the user is following chat, ask there even after handoff. If they may be away and need to act, proactively send one concise `notify` with a clear `title` and `message`. Also use it for a requested alert or time-sensitive update. Respect their preference and omit sensitive details.

> Please finish the identity check on your phone. Leave the result open and tell me here when you're done.

`queued` means saved and queued only. Delivery, reading and consent remain unconfirmed. Do not resend or poll `status` just because it is queued.

**Resume from evidence.** Virtual observations cannot show progress on the primary display. Wait for confirmation or reliable evidence. If the user cannot find the window, check its location first. Claim it again only if more automation is needed and read the new O. After primary-screen interaction, refresh with `observe` before acting. A completed login may only unlock the next step.

## 8. Protect the work before ending

Use `app(list)` if ownership or location is unclear. Check each window separately.

- **Only a number was requested.** After verifying it in an `owned` virtual window, you can usually end without handing that window over.
- **The user still needs to edit.** Cleanup can remove even an `owned` virtual draft without warning. Verify the fields, hand off the form and confirm the move before ending. In primary mode leave it open. Avoid saving elsewhere or submitting for convenience.
- **You handed a document to the user and claimed it back.** It is now `borrowed` even if you originally opened it. Return it by task ID with the latest ready O. Verify each move. If already on the primary display, leave it there. Avoid closing a whole package to tidy one window.

If a handoff is unclear, check the location and protect the session while resolving any risk to unsaved work. Explain unresolved blockers. Call `end` once the task is complete and required windows are safe.

**Refused or ended?** On `end_refused_borrowed` the session stays active. Resolve the remaining task IDs, hand them back and retry end. A `retry_parameter` grants no permission. Use `allow_borrowed=true` only if the user authorized removal of **all** remaining borrowed tasks. After revocation with cleanup `pending`, stop issuing input. Check the end P only if cleanup matters. `can_start=true` cannot confirm old cleanup.

Give the verified result in the requested format. Mention any material uncertainty about the result or the return of a window.
