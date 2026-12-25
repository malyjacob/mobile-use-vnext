---
name: mobile-use
description: Operate an Android phone via mobile-use-vnext MCP. Use it to inspect live apps, perform or resume phone tasks with the user, or take a screenshot of the full screen, a UI node or a specific region.
---

# Mobile Use

Start from the user's requested result. Identify what would prove it, which actions they authorized, and what must be left intact. Use the sections below when a decision arises. Tool names with a choice in parentheses, such as `app(claim)`, are shorthand; use the connected tool's schema for the actual request.

**Example.** “Prepare this message for me to review” is complete when the right conversation holds the draft and the user can still edit it. “Send this message once” needs evidence of one send to the right recipient. The same screen calls for different input, verification, and cleanup.

## 1. Continue from the right window

- **Already in a session?** Read the latest result for display, foreground task, and usable observation; use `status({})` if unclear and `start({})` when a new session is needed and allowed.
- **Opening an app?** An empty virtual display (`fg=none`) is normal. Use `app(open)` with a known `target.app`, or `app(find)` with an array of OR terms (localized name, English name, package fragment) when unsure. Check which task opened and whether it is borrowed.
- **Continuing the user's existing work?** A package may match several windows. In virtual mode, use `app(list)` with `scope="primary"` to identify the task, coordinate before taking an active window, respect `open_refused_primary_foreground`, and claim by ID. In primary mode you share the screen directly.

Track task IDs, ownership, the latest ready `O` and relevant `P`. Serialize dependent or mutating calls. Independent `app(find)`, `app(list)`, `snap` and `watch` calls share a bounded FIFO and read after admission.

## 2. Resolve the target before acting

With tap, omitted `tap_confidence` means `native` (reported clickable). `declared` is app-advertised, `inferred` layout-based. No tap means no grade. All three grades allow bubbling. Check the effect before retrying.

Card and child can act separately. Names may be omitted. Check ambiguous refs with `inspect` on that O. For `no_safe_point`, `no_safe_trajectory` or `blocking_refs`, clear the overlay, scroll or inspect. Never tap through a blocker.

Apply each delta independently to its named full. If one renames Ava to Ben and the next on that base only changes the title, Ava returns. Missing base? Use `observe(full=true)`. Act on the latest ready `O`.

`updates` rows replace all own fields. Keep children unless `children` gives a final list. `[]` clears it. New rows there add nodes. `refs` reuses nodes even under new parents. `rest` keeps unlisted children in order. `rest - n12` also excludes n12.

- Use `scroll` to reveal content in the intended container and track an edge item to confirm movement; check container, direction, or list end before repeating. Use `swipe` for a specific finger path.
- Map gestures from the current single frame as below. Contact-sheet cells have separate scales and positions.
- If the target changed, relocate it from the returned or fresh observation instead of reusing an old node number or pixel.

## 3. Plan the evidence before the action

Use `inspect` for stored detail and `observe` for fresh state. Check the returned tree first. If a ref is clear, use it directly. For bounds, a truncated label or an ambiguous object, use `inspect({"reference":"O1","ref":"n2"})`. You can expand a ref seen only in that O's detailed tree. Omit the ref for the whole detailed tree (up to 128 KiB). Inspect leaves input rights unchanged.

Use the same `target` in `inspect` and `wait_for` to find an object in the **compact** tree. For example, `inspect({"reference":"O1","target":{"text":"City Walk","role":"button","action":"tap"}})` finds buttons showing that text with their own tap action. Supply any combination of text, role and action on one object. Text searches each displayed label, value and hint separately. It ignores case and defaults to a substring. Add `"match":"exact"` inside target for an entire segment or `"match":"regex"` for RE2. Hidden text, truncated suffixes and resource names are outside this search.

If a card displays several labels, a match on any one can return the card. In `match n2 hit n9`, n2 is the matching object and n9 supplied the text. Inspect shows the original detailed subtree, plus short parent and nearby text context when available. Another match inside that subtree appears at the end of its own line. Multiple text sources still count as one object. Choose a tap target based on the intended action. A text source need not be clickable.

Inspect can expand up to five separate blocks within 32 KiB. It prioritizes matches, then unknown candidates. Check `total` and `truncated`. On truncation or `inspection_too_large`, narrow the target or use a known ref on that O.

Explore an unfamiliar page with a plain `act`. If you know what should appear, include `wait_for` in that action. If the page is already loading, call standalone `wait_for`.

After `act`, assess `tree_change` and `visual_change` separately. Animation can cause `major` after a miss. `unchanged` may hide a fine line. `matched_base` means an earlier full baseline. Never repeat an action based only on these signals. A sparse or stable tree alone cannot prove readiness.

Use `snap` for visual detail. `{"reference":"O1"}` reads the full screen. Add `"node":"n2"` (including `inspect` refs) for its original area, plus `"strict":true` to recheck identity and position once. Alternatively use `"region":[120,360,960,1080]` in screen pixels or `"top"`, `"middle"`, `"bottom"` for overlapping bands. Full and band reads also accept `P`. Refresh after `target_changed` or `stale_screen`.

`image 461x1024 read_only screen=1080x2400` spans the screen. For `image 840x720 read_only screen=1080x2400 crop=[120,360,960,1080]`, map JPEG pixel centers through `image.crop`. Scale each axis, add the origin and round down without rotating. Input still requires a valid ready `O`.

| What the user needs | How to get it |
| --- | --- |
| Read a reference number shown as text | Use the returned tree; skip the image. |
| Check a diagram as soon as a panel opens | Set `image=true` on the opening `act`. |
| Read a chart only after rendering finishes | On the opening `act`, set `wait_for` to a completion signal and add top-level `image=true`. Verify the chart is ready. |
| Check layout after the user made a change | Use `observe(image=true)` for both tree and image, or `snap` for the image alone. |
| Check the final indicator after an animation | Skip `watch`. Use the available image or one `snap` if complete; otherwise `wait_for(image=true)` with a completion signal. |
| Determine which indicator flashed first | Attach `watch` to the triggering `act`; use standalone `watch` when the relevant motion is still ahead. |

A progress animation can keep moving while the tree stays stable; verify completion before treating a still as final.

To catch the start of a transition, put `watch` alongside `operation`. Omit `wait_for` and `image=true` when using `watch`. To answer “Which indicator flashed first?”, sample about two seconds from action confirmation. Substitute the current observation and target.

```json
{"reference":"O4821_76","operation":{"type":"tap","target":{"ref":"n8"}},"watch":{"fps":2,"frames":5}}
```

At fixed frame count, raising `fps` shortens `(frames - 1) / fps`. Read returned frame numbers and offsets (allowing for start delay, dropped frames, and multiple frames per event). The final tree comes after the burst, and a later still cannot recover the start. Stop once the requested moments are covered.

## 4. Wait for the condition that still matters

Suppose `n6` opens Search and you need both the editable field and its appearance. If the field itself displays “Search”, tap `n6` and wait for one such input. Put `wait_for` alongside `operation`. Keep `reference` and `image` at the top level.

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

Check `outcome` for execution and `wait.trigger` for why waiting ended. A successful `act` can omit `outcome=executed` in text. If the new ready `O2` shows the intended field and you are authorized to type, use its ref with `O2`.

On timeout, check for a prompt or error. If still loading, call standalone `wait_for({"reference":"O2","target":{"text":"Search","role":"input","action":"text"},"until":"unique","timeout_s":5})` without tapping Search again. If there is no new O, follow the recovery guidance.

In `act`, waiting starts only after confirmed execution. Nested `timeout_s` defaults to 5 seconds. Standalone `wait_for` requires both `reference` and `timeout_s`. Use 1–40 seconds, at least 2 with `stable=true`. The budget covers waiting only. Allow additional time for the action and final capture.

Both forms check fresh compact trees and return on the first match by default. A match may predate the action. Neither form follows a node ref across observations.

- `until="exists"` (default with a target) needs any match.
- `until="absent"` needs a readable compact tree with no match and no unresolved candidate. An absent loading indicator does not prove loading ever started.
- `until="unique"` needs exactly one target before checking its state. For example, `wait_for({"reference":"O1","target":{"text":"Sync","role":"switch"},"state":{"checked":false},"until":"unique","timeout_s":5})` will keep waiting if two switches match the name, even if just one is off. A unique match cannot prove it is the original switch.

In `inspect` and both forms of `wait_for`, add `state` beside `target` to require known `checked`, `selected`, `enabled`, `focused` or an exact input `value`. Any definite mismatch rules an object out. Otherwise, missing evidence for a requested state means `unknown`. Treat unknown separately from false.

**Example.** The user wants an export opened only after “Preparing” disappears **and** “Download” appears. Wait for the likely last signal with `wait_for({"reference":"O1","target":{"text":"Download"},"timeout_s":8})`. Check both requirements on the same returned O. If “Preparing” remains, use that new O to wait for `"target":{"text":"Preparing"},"until":"absent"` and recheck both.

| Returned evidence | Decision |
| --- | --- |
| “Preparing” gone, “Download” missing | Check for an error; if still progressing, wait for “Download”. |
| “Download” visible, “Preparing” still present | Wait for “Preparing” to disappear. |
| Both requirements satisfied for the intended export | Proceed if authorized. |
| A stable error or personal verification request | Address the blocker; more stability will not resolve it. |

Only a target wait with a published O includes `wait.condition`, which describes that frame alone. `trigger=timeout` can coexist with `condition=met` when stability was still pending. On a readable frame, `matches` and `unknown` list up to 20 refs each from that O, even for an empty delta. Use the counts for larger sets.

`stable=true` requires three consecutive equal content summaries. Only the last sample must also satisfy any target condition. For stability alone, omit the target. With neither target nor stability, `wait_for({"reference":"O1","timeout_s":3})` delays once, then captures (`trigger=elapsed`). In `act`, `"wait_for":{}` delays five seconds. Omit the member for an ordinary action.

## 5. Separate writing, submitting, and verifying

Check destination and submit authority first. `act(text)` focuses and replaces without submitting by default (`auto_submit=false`), for drafts, clearing and forms. Pass `auto_submit=true` (optionally with `submit_ref` for a submit button) or tap submit separately after checking. Avoid a second submit after a successful automatic submission.

Prefer the field’s ref. Confirmation holds at verification time only. The app may later reformat or truncate text. Write-only calls omit `text_input`. Calls with `auto_submit=true` report `text_input.write` and `text_input.submit`. Look for `text_focus_conflict` (extra focused editor), `text_readback_mismatch` (different content at `stage=verify` with `expected_len` and `actual_len`) and `text_readback_unavailable` (no usable readback).

**Search fields with extra text.** A mismatch with `reason=suspected_decorated_prefix` means the readback equals the text shown in the hint state just before this write followed by the entire request. The prefix may be real content. A nonempty field can still give `length_changed` on overwrite. Never infer a prefix from length alone, strip it, or retry automatically. Both `inspect` and `wait_for` compare `state.value` to the reported value, which may include the prefix.

For an authorized search in such a field, prefer `auto_submit=false` with `image=true`. If a partial response lacks an image, use the latest ready O and `snap` with the field's node and `strict=true`, or follow recovery if needed. Check the entire visible query and destination. If they are clear and the requested search is still unsent, tap Search once using its current ref and verify the results. Stop if text is clipped, the target changed, or submission is uncertain. Keep drafts unsent. For messages, purchases and other consequential actions, require independent evidence of the content and destination.

**When a result is incomplete**, read outcome, `text_input`, warnings, and UI independently.

| Evidence | Next decision |
| --- | --- |
| Write-only `text_readback_mismatch` or `text_readback_unavailable` | Still `outcome=executed` with a post observation. Check warning and field; do not retry blindly. |
| Write executed, submit not executed (`outcome=partial`) | No submit was sent. Use the fresh ready `O`, verify field and destination, and complete only a missing requested submit. For a draft, do not submit; keep the editable window (§8). |
| `focus_unconfirmed` with a fresh ready `O` | The focus tap opened a new page without writing. `outcome=uncertain`, recovery omitted; continue from that `O` rather than observing again. |
| Submit uncertain | Check via `status(P)` and look for the matching sent item or receipt. A draft still on screen or a missing receipt alone does not prove failure. |
| Action executed, post-action tree or image failed | Recover missing evidence without replaying the action; a failed burst never justifies replay. |
| Action not executed | Fix the cause. Reuse `O` only if it stays ready (such as after pre-claim rejection) and follow returned recovery guidance. |

For consequential actions, match evidence to this request (older receipts can mislead). If outcome stays uncertain and retrying could duplicate the effect, stop and explain what is known.

## 6. Change course when progress stalls

Before another attempt, identify what changed or what new evidence it could provide.

- **Screen still progressing.** Wait for a relevant change; an automatic check may finish without the user.
- **Same step keeps failing.** Try another route that still satisfies the request (a saved copy may work for a historical document, not a live balance). Use `diagnose` for recurring service issues or queue contention (`schedule`) and `status` for a specific operation or session.
- **Choice or authorization missing.** Ask the smallest question that resolves it; leave the window alone if no device interaction is needed.
- **User must act.** For protected credentials, personal verification, user-only confirmation, or an unreliable control, explain the obstacle and offer the window; keep private input on the device.
- **System check genuinely required.** Use `shell` only for authorized non-UI work (not auto-scoped to the virtual display). Keep app management in `app` and UI input in `act`.

## 7. Coordinate with the user

**Prepare the window.** Ask for help before moving it if helpful. In virtual mode, use `app(handoff)` for the intended task (`restore_foreground=true` when helpful, best effort) and verify the move before saying where it is. In primary mode the user can act directly.

**Choose a channel.** Respect the user's preference. If they are following chat, ask there even after handoff. If they may be away and need to act, proactively send one concise `notify`—or use it for an explicitly requested phone alert or time-sensitive update. Skip routine alerts and duplicates.

> Please finish the identity check in the app on your phone. Leave the result open and tell me here when you're done.

Adapt to the step and user's language, keeping sensitive details out. A queued notification proves neither delivery nor consent; do not resend just because it is pending.

**Give the user time.** If a pause could outlast the lease, call `keepalive` beforehand (it resets from now, can shorten a longer lease, and does not renew `O`; thinking or `notify` does not renew the lease).

**Resume from evidence.** After handoff, virtual-display reads cannot show primary-display progress. Yield or use the host's user-reply mechanism instead of polling or reclaiming. If the user cannot find the window, check its location first. Once confirmed, claim the task only if more automation is needed (in primary mode, refresh with `observe`). Completing a check may unlock the next step rather than finish the request.

## 8. Leave the right state behind

**Example.** You opened a document, handed it to the user for verification, then claimed it to read a reference number. That claim made the window `borrowed`, even though you opened it originally. Return it before ending; if it is already on the primary display and no further work is needed, leave it there.

**Does the user need the window itself?** Suppose you opened a new form and filled it for review. Because `act(text)` leaves fields unsubmitted by default (`auto_submit=false`), the data may exist only in that window, and virtual cleanup can remove an `owned` task without a borrowed-task warning. Check the fields; in virtual mode hand off the form and verify the move before ending (in primary mode, leave it open). Avoid submitting or saving elsewhere just to simplify cleanup.

If the user only wanted a number from an owned window, the verified answer usually suffices—skip that handoff, while still preserving borrowed windows by default.

- Use `app(list)` when ownership or location is unclear.
- Return each intended task with `app(handoff)` using its task ID and the latest ready `O`, verifying each move; avoid closing a whole package to clean up one window.
- If a required handoff is unconfirmed, check where it is, keep the session active while resolving any risk to unsaved work, and explain any blocker. Call `end` once work is complete and required windows are safe. On `end_refused_borrowed`, the session stays active—resolve the remaining task IDs and retry after handback. A suggested `retry_parameter` grants no permission; use `allow_borrowed=true` on `end` only if the user authorized removing **all** remaining borrowed tasks.
- Report verified facts in the requested format (if only a value or sequence was asked and evidence is complete, return just that; note briefly if any material fact or handback remains unconfirmed).

### Overlap warnings and coordinates

Prefer ref targeting. The engine first avoids overlap, then silently yields fully enclosing same-window layers (L2), then may accept minimal local overlap outside permanent exclusions (L3). L3 and coordinate competition can return warnings. Warning refs belong to the request observation, not the new response observation. No warning does not prove the intended target received touch, and executed does not prove business success: check the post-observation.

Coordinates are a visual fallback with display, foreground/task and window checks; same-window competition can be accepted with ambiguous_point warnings. They cannot reliably detect same-window page changes. Coordinate scroll still revalidates its selected container and trajectory. Text still requires a unique safe focused editor before writing. Never treat warnings as permission to cross protected, disabled or cross-window boundaries.
