---
name: mobile-use
description: Operate an Android phone through mobile-use-vnext MCP. Use when the user wants you to inspect a live app, perform an on-device task, or resume a phone workflow with their help.
---

# Mobile Use

Start from the user's requested result. Identify what would prove it, which actions they authorized, and what must be left intact. Use the sections below when a decision arises. Tool names with a choice in parentheses, such as `app(claim)`, are shorthand. Use the connected tool's schema for the actual request.

**Example.** “Prepare this message for me to review” is complete when the right conversation contains the draft and the user can still edit it. “Send this message once” needs evidence of one send to the right recipient. The same screen calls for different input, verification, and cleanup.

## 1. Continue from the right window

- **Already in a session?** Read the latest result for the display, foreground task, and usable observation. Continue from there. Use `status({})` if the session is unclear and `start({})` when a new session is needed and allowed.
- **Opening an app?** An empty new virtual display (`fg=none`) is normal. Use `app(open)` with the known package in `target.app`. Resolve an unknown package with `app(find)`. Check which task actually opened and whether it is borrowed.
- **Continuing the user's existing work?** A package name alone may match several windows. In virtual mode, use `app(list)` with `scope="primary"` when you need to identify the task. Coordinate before taking a window the user is using. Respect `open_refused_primary_foreground`. Claim the intended task by ID when appropriate. In primary mode you share the user's screen directly.

Keep the task ID and ownership for the eventual handback. Keep the latest ready `O` for input and the relevant `P` for checking an operation. A new observation replaces the old input reference. A claimed `O` is spent even if execution later fails. Send dependent actions one at a time so the second can use the first result.

## 2. Resolve the target before acting

Read the relevant row, its parent, and nearby labels. Two buttons named “Remove” may act on different items. Prefer a supported node ref. For an ambiguous label, use a focused `inspect` on the same observation to check the containing row. A suggested executable candidate or clickable ancestor still needs to match the intended item.

**Reading a changing list.** Suppose full observation `O4821_72` shows “Ava” in row `n4`. A later delta based on `_72` changes the row to “Ben”. The next delta also names `_72` but changes only the page title. That last observation shows “Ava” again. Apply each delta to its named full tree. Use the latest complete `O` ID for input. If the base is missing from your context, obtain a fresh full tree with `observe(full=true)`.

- Use `scroll` to reveal more content in the intended container. Track a visible item near the edge so you can tell whether the list advanced. If the same items remain, check the container, direction, or end of the list before repeating. Use `swipe` for a specific finger path.
- For a canvas or coordinate gesture, map the current screenshot to the screen dimensions in the observation. A contact-sheet cell has its own scale and position. Get a current single frame if you need precise coordinates.
- If the target changed, locate it again from the returned observation or a fresh one. Reusing a familiar node number or pixel on a changed screen can hit the wrong item.

## 3. Plan the evidence before the action

Ask which fact will still be missing after the normal result. A launch, tap, app change, or wait often returns enough in the tree. Use `inspect` for more detail from that snapshot and `observe` for a fresh state.

After `act`, read the two comparisons separately.

- `tree_change` describes accessibility content. `unchanged` means the compact and detailed trees match the input observation. With `detail_only`, only the compact tree matches. `matched_base` means an empty delta matches its named full base. The screen may still look different.
- `visual_change` compares two samples around the action. `unchanged` means no significant difference was detected. `minor` and `major` describe the extent of the differences. `unknown` means comparison was unreliable. An omitted field gives no comparison.

Playback or animation can cause a large difference even if a tap missed. Neither signal proves success or failure. Never repeat an action based only on these signals. Use `snap` when your next decision needs visual detail you lack. A fine line on a chart can move even with `visual_change=unchanged`. If expected content is missing or loading, use `wait_for` with a meaningful readiness condition. A sparse or stable tree alone cannot establish readiness.

| What the user needs | How to get it |
| --- | --- |
| Read a reference number shown as text | Use the returned tree. Skip the image. |
| Check a diagram as soon as a panel opens | Include `image=true` on the opening `act`. |
| Read a chart only after rendering finishes | Wait for a meaningful ready signal with `wait_for(image=true)`. Verify readiness before using that image. |
| Check layout after the user made a change | Use `observe(image=true)` if you need both the current tree and image. Use `snap` for the image alone. |
| Check the final indicator after an animation | Skip `watch`. If the returned tree shows completion, use the available image or take one `snap` if needed. If still running, use `wait_for(image=true)` with a completion signal when available. |
| Determine which indicator flashed first | Attach `watch` to the triggering `act`. Use standalone `watch` when the relevant motion is still ahead. |

A progress animation can keep moving while the tree stays stable. Look for evidence that the process finished before treating a still as final.

On `act`, put `image` or `watch` alongside `operation` and choose at most one. To answer “Which indicator flashed first?”, this example samples about two seconds from action confirmation. Substitute the current observation and target.

```json
{"reference":"O4821_76","operation":{"type":"tap","target":{"ref":"n8"}},"watch":{"fps":2,"frames":5}}
```

The planned span is `(frames - 1) / fps`. At fixed frame count, raising fps shortens the span. Use the returned frame numbers and actual offsets, allowing for the start delay and dropped frames. The final tree comes after the burst. Several frames may cover one event. A later still cannot establish what happened at the start. Stop collecting once the requested moments are covered.

## 4. Wait for the condition that still matters

**Example.** The user wants an export opened only after “Preparing” disappears **and** “Download” appears. A wait with `query="Download"` and `absent_query="Preparing"` can return on the first sample that satisfies **either** condition. Adding `stable=true` requires stability as well. It leaves the two queries joined by OR.

| Returned evidence | Decision |
| --- | --- |
| “Preparing” gone, “Download” missing | Check for an error. If still progressing, wait for “Download”. |
| “Download” visible, “Preparing” still present | Wait for “Preparing” to disappear. |
| Both requirements satisfied for the intended export | Proceed if the action is authorized. |
| A stable error or a request for personal verification | Address the blocker. More stability will not resolve it. |

You can also wait for just the likely last signal and check both facts in the final tree. Recheck both after any follow-up wait. Reusing the original pair can return immediately on the condition that already holds.

Read `trigger`, `matched` and the observation together. A timeout can leave usable evidence. A stable screen can still be an intermediate state. If the user set a deadline, account for elapsed time before waiting again. A single check after a short delay can use `observe(wait_ms=...)`.

## 5. Separate writing, submitting, and verifying

Before entering text, check the recipient or destination and decide whether submission is authorized. `act(text)` focuses and replaces the field without submitting by default (`auto_submit=false`), which fits drafts, clearing, multi-field entry, and review steps. Pass `auto_submit=true` to submit after writing—optionally with `submit_ref` for a submit button (only allowed with `auto_submit=true`)—or tap the submit button separately after checking the draft. Avoid a second submit after `auto_submit=true`.

The service can distinguish fields with the same resource name by their Android node identity. Use the intended field’s ref. An exact read can confirm the write immediately. Confirmation applies at that instant, and the app may change the text later. Automatic submission checks the field again. When evidence is insufficient, verification may move the cursor once and try to restore it.

**When a result is incomplete**, read the execution outcome, any `text_input` stages, and the available UI independently.

| Evidence | Next decision |
| --- | --- |
| `text_input.selection_restore=uncertain` | The cursor may have moved, even on a write-only call. Automatic submission was blocked. Preserve any confirmed write. Honor STOP or loss of control. If still authorized, check the field and cursor before continuing. |
| Write executed, submit not executed | If sending was requested, verify the existing field and destination. Complete only the missing submit step. For a draft, verify the text and preserve the editable window as described in §8. |
| Submit uncertain | Check the operation via `status(P)` as appropriate and look for the matching sent item or receipt. A draft still on screen or a missing receipt alone does not establish failure. |
| Action executed, post-action tree or image failed | Recover the missing evidence if possible. Preserve the execution fact. A failed burst gives no reason to replay an action. |
| Action not executed | Correct the cause. Reuse the same `O` only if it remains ready, such as after a pre-claim rejection. Follow the returned recovery guidance. |

For a send, booking, or other consequential action, match the result to this request. An older receipt in the same conversation can look convincing. If the outcome remains uncertain and retrying could duplicate the effect, stop and explain what is known.

## 6. Change course when progress stalls

Before another attempt, identify what has changed or what new evidence it could provide.

- **The screen is still progressing.** Wait for a relevant change. An automatic check may finish without the user.
- **The same step keeps failing.** Look for a different route that still satisfies the request. A saved copy may work for a historical document but cannot establish a live balance. Use `diagnose` for recurring service problems and `status` for a specific operation or session.
- **A choice or authorization is missing.** Ask the smallest question that resolves it in conversation. Leave the window where it is if no device interaction is needed.
- **The user must act.** For protected credentials, personal verification, a confirmation reserved for the user, or a control you cannot operate reliably, explain the obstacle and offer the relevant window. Keep private input on the device.
- **A system check is genuinely required.** Use `shell` only for authorized non-UI work. It is not automatically scoped to the virtual display. Keep app management in `app` and UI input in `act`.

## 7. Coordinate with the user

**Prepare the window.** You can ask for help before moving it. In virtual mode, use `app(handoff)` for the intended task when the user needs it on the phone. Request `restore_foreground=true` when helpful. Foreground placement is best effort. Check the move before saying where the window is. In primary mode the user can act directly.

**Choose a channel.** Respect the user's stated preference. If they are following chat, ask there even after a handoff. If they may be away and need to act, proactively send one concise `notify`. Use it for an explicitly requested phone alert or a time-sensitive update they could miss. Skip routine progress alerts and duplicate prompts.

> Please finish the identity check in the app on your phone. Leave the result open and tell me here when you're done.

Adapt the request to the actual step and the user's language. Keep sensitive details out of the alert. A queued notification confirms neither delivery nor consent. A pending message alone is no reason to send it again.

**Give the user time.** If a pause could outlast the remaining lease, use `keepalive` beforehand. It resets the deadline from now and can shorten a longer lease. It does not renew the observation's input window. Neither thinking nor sending a notification renews the lease.

**Resume from evidence.** After handoff, virtual-display reads cannot show the user's progress on the primary display. Yield the conversation or use the host's user-reply mechanism. Avoid polling the empty display or reclaiming to see whether the user is done. If the user cannot find the window, check its location before asking them to repeat anything.

Once the user confirms completion or reliable evidence establishes it, claim the task only if more automation is needed. Read the returned state. In primary mode, refresh with `observe` after the user acts. A completed identity check may unlock the next step without completing the original request.

## 8. Leave the right state behind

**Example.** You opened a document, handed it to the user for verification, then claimed it to read a reference number. That successful claim made the window `borrowed`, even though you opened it originally. Once you have the number, return the window before ending. If it is already on the primary display and no further work is needed, leave it there.

**Does the user need the window itself?** Suppose you opened a new form and the user asked you to fill it for review. Without submitting (`auto_submit=false`), the filled fields may exist only in that window. Virtual session cleanup can remove an `owned` task without a borrowed-task warning. Check the fields. In virtual mode, hand off the form and verify the move before ending. In primary mode, leave it open. Avoid submitting or saving elsewhere just to make cleanup easier.

If the user only wanted a number from an owned window, the verified answer usually suffices. Skip that handoff. Preserve borrowed windows by default in either case.

- Use `app(list)` when ownership or location is unclear.
- Return each intended task with `app(handoff)` using its task ID and the latest ready `O` for each move. Check each result. Avoid closing a whole package to clean up one window.
- If a required handoff is unconfirmed, check where the task is. Keep the session active while resolving any risk to unsaved work and explain the blocker if needed. Call `end` once the work is complete and the required windows are safe. On `end_refused_borrowed` the session remains active. Resolve the remaining task IDs and retry after handback. A suggested `retry_parameter` grants no permission. Use `allow_borrowed=true` on `end` only when the user authorized removing **all** remaining borrowed tasks.
- Report what you verified in the requested format. If the user asked for just a value or sequence and the evidence is complete, give just that result. If a material fact or handback remains unconfirmed, say so briefly.
