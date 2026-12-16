# Tool Descriptions V4

Each code block contains the full description of one tool. The headings and code fences are excluded from the snapshots.

## start

```text
Open a new 30-minute session with {}. Continue an existing active session using its references. If unsure, check status({}) first. When can_start=false, check the blocking_code before trying to start.

Read mode, origin P, and the initial full observation O. Use the ready O for one act or app change. The origin P can locate the session for observe or end.
- virtual uses a separate display. A blank screen (fg=none) is normal. Use app find if you need the package, then open it. To continue existing work, use app list with scope="primary" and claim the task.
- primary shares the user's screen. App operations are limited to find, list, and open.

If creation succeeded but the first tree failed, check session state and follow recovery. For an active session use observe with its P instead of starting again. Before end, return borrowed windows and preserve any live work the user needs.
```

## status

```text
Check session readiness, input authorization, or a recorded operation. Choose the request that answers your question and substitute the actual full ID.

- {} checks can_start and any blocking_code. Check session state before reusing a returned session, which may already have ended.
- {"reference":"O1"} checks observation_state and input_state. Only a current ready O with effective input authorizes an action.
- {"reference":"P1"} checks operation progress, outcome, recovery, or cleanup. A finished operation may still have an uncertain outcome. An unknown P does not prove the action was never dispatched.

This read preserves O. Only an explicit reference to the active session renews its lease. For a current tree or image use observe or snap. For recurring errors use diagnose.
```

## observe

```text
Capture a fresh UI tree without acting, for example after user interaction, an expired input window, or a failed post-action capture. Pass an active-session O or P. A new ready O replaces the old one.

Check the result of start, act, app changes, or wait_for first. Reuse a sufficient observation. For details of that same snapshot use inspect. For just a current screenshot use snap.

Set image=true when you need both the new tree and its appearance. wait_ms delays this one capture. For a condition or stability use wait_for. Apply each delta to its named full base, never to another delta. Keep full=false unless the base is missing from context. A P reference forces a full tree.
```

## snap

```text
Capture one current screenshot for a visual question the tree leaves open, such as a color or icon. Consider this on hint=snap. A retained O or P from the active session selects the display. Even with an older reference, the image shows the screen now.

If you already plan to call act, wait_for, or observe and need the resulting appearance, set image=true on that call. Skip extra captures when the evidence suffices. Use watch only when the sequence or a fleeting event matters.

This read renews the lease on admission and leaves O unchanged. Map scaled JPEG coordinates to the reported screen dimensions before acting. If the UI has changed, refresh the tree. Replay and status(P) omit the image.
```

## wait_for

```text
Wait for a UI tree condition or stability instead of polling with observe. Pass an active-session O or P and timeout_s (1–40 seconds, at least 2 with stable=true). Final verification may take up to 35 additional seconds.

Evaluate the supplied conditions on each sample. A query condition can be true on the first sample.
- query alone matches content present in the visible tree.
- absent_query alone matches a readable tree with no match.
- Both queries without stability use query OR absent_query.
- stable=true alone requires three consecutive equal content summaries. Animations and passive text may still change.
- With one query condition and stable=true, require that condition AND stable.
- With both queries and stable=true, require (query OR absent_query) AND stable.
- With neither query and stable=false, wait the specified duration and capture once. For a short delayed capture, observe also accepts wait_ms.

If the task needs "Loading" gone AND "Ready" present, verify both in the returned tree. Wait for whichever is missing and recheck both before acting. A stable intermediate screen can satisfy the wait.

Matching defaults to case-insensitive substring search. query_mode="regex" applies RE2 to both conditions, one field at a time.

trigger explains why waiting stopped. matched lists applicable conditions on the final frame and may include timeout. Stability is reported separately. Even on timeout, a new ready O may show the desired result. Check the final evidence. A P reference forces a full tree. Set image=true if you also need the final appearance. For a final visual result after an animation, wait for a completion signal if needed and skip watch.
```

## act

```text
Perform one UI action with the current ready O as reference. Once claimed, O is consumed even if the action is not executed or its outcome is uncertain. Use the new ready O when returned. Choose one operation.type and omit unrelated fields and nulls.

The returned tree usually suffices. For a visual detail expected in the post-action state, add image=true alongside operation. If only the final result of an animation matters, omit watch. Check readiness, then use snap if needed or wait_for with image=true if still in progress.

Choose top-level watch={fps,frames} only when you need the timing, order or a fleeting detail from the start. Sampling begins at action confirmation before the final tree. Omit image=true when using watch. Match numbered frames to the requested moments using their offsets. Later snap or watch calls capture only what happens from then on.

Prefer node refs where supported. In compact trees button, input, and scroll imply tap, text, and swipe respectively. A ! prefix marks a missing capability on that node.
- tap and long_press can resolve a passive label to a related interactive target with the default bubble behavior.
- text focuses the field, replaces its contents, and submits by default. Use auto_submit=false for drafts, multi-field forms, or clearing. For work the user will edit, preserve the window before end. Do not send a second ENTER. A submit_ref button replaces ENTER with no fallback.
- Use scroll to reveal content ("down" reveals lower content). Use swipe for an exact finger path or duration. A missing scroll effect means movement is unknown.
- Use key for navigation, editing, and shortcuts. HOME, APP_SWITCH, and META shortcuts require primary mode.
- Use double_tap at one screen position or pinch for two-finger expansion or contraction. Use screen pixels from O.

Check execution separately from the tree, image, and act_watch status. If only capture failed, recover the evidence without repeating the action.
- A pre-claim rejection leaves O usable. Verify any suggested target against the user's goal. Use inspect for ambiguity. After target_changed, reassess using the returned O or obtain a fresh one.
- For partial or uncertain text input, check text_input.write and text_input.submit plus the current field or receipt. Complete a missing submission only when requested and known not to have occurred.
- For uncertain effects follow recovery and check status(P) or current UI evidence before retrying. For protected input or a personal check, involve the user via app handoff in virtual mode or directly in primary mode.
```

## inspect

```text
Expand an existing observation O without a new capture. Use this for truncated labels, full bounds, or an ambiguous target. A retained O may still be readable after its input rights expire. Reading it preserves O and cannot restore those rights.

Choose node for one subtree or query for a case-insensitive substring search over label, value, hint, and resource. Omit both only if you need the entire detailed tree (up to 128 KiB).

Narrow the lookup on inspection_too_large or truncated results. On content_unavailable, observe can give you the current UI of an active session, but the old screen cannot be reconstructed. A successful read renews the lease only for the current active session.
```

## keepalive

```text
Reset the active session's lease using its O or P. Before a long pause or handoff, choose duration_minutes to cover the expected wait if the remaining time is short. The new deadline runs from now (default 30 minutes) and can shorten the lease.

Accepted work and qualifying reads with an explicit active-session reference already renew to at least 20 minutes. Skip routine renewals between steps. Thinking, notify, app find, status({}), and diagnose({}) do not renew.

The O input window stays about 15 minutes. Refresh with observe after user interaction or input expiry. On reference_has_no_session check status. An ended or expired session cannot be revived.
```

## end

```text
Release control with a session O or P once the work is complete and any required windows are safe. In virtual mode, cleanup can remove owned tasks without a borrowed-task warning. For a draft or form that must remain editable, verify the contents and confirm app handoff to the primary display before ending, even for an owned task. An owned lookup window normally needs no handoff. In primary mode leave the work in place.

If you need to resume after the user's help, keep the session active and use app handoff in virtual mode when they need the window.

Preserve borrowed tasks by default, including any you claimed after user assistance. If ownership is unclear, check app list. Return each borrowed task with app handoff using its task_id and the latest ready O, then call end without allow_borrowed.

On end_refused_borrowed the session stays active. Return the remaining tasks identified by task_ids, then retry end. The suggested retry_parameter grants no permission. Set allow_borrowed=true only if the user authorized removal of all remaining borrowed tasks.

Acceptance revokes control immediately. Already dispatched actions may still take effect. If cleanup is pending, follow recovery with status when confirmation matters. Avoid endless polling on unconfirmed cleanup.
```

## app

```text
Use app for application discovery, switching, and task management. Send one JSON object with kind and the relevant fields. In the signatures below, ? marks an optional field. Primary mode supports only find, list, and open.

Lookups leave O unchanged.
- find(query?) searches installed apps for a package name. Requires no session and does not renew a lease.
- list(reference, scope?, app?) shows live tasks and ownership. Use a ready O or active-session P. Admission renews the lease. scope="session" is the default. Use "primary" to locate a task to borrow. Top-level app filters this list only.

Changes require a ready O as reference and consume it once claimed. Expect a fresh tree of the session display without an image. If capture fails, check execution before retrying.
- open(reference, target.app) launches or reuses a package. For example, {"kind":"open","reference":"O1","target":{"app":"com.example.app"}}. Substitute the real O and package. On open_refused_primary_foreground, respect the user's current activity.
- claim(reference, target) moves a primary task to your virtual display as borrowed, even after a previous handoff. Return it with handoff before ending unless the user authorized its removal.
- handoff(reference, target, restore_foreground?) moves a task to the primary display for personal interaction or to preserve work before end. Include owned windows with drafts or forms the user needs to keep editing. Verify the move before end. Foreground placement is best effort even with restore_foreground=true.
- close(reference, target, allow_borrowed?) removes matching virtual-display tasks. Prefer task_id for one window. A package can match several. Check per-task results before retrying.
- kill(reference, target, allow_stop_playback?) force-stops the entire package even when selected by task_id. All live tasks must be owned on this display, with none elsewhere.

For changes other than open, supply exactly one of target.task_id or target.app. A package must identify a unique task for claim or handoff. A retry_parameter offers a choice. Use allow_borrowed only for authorized removal of affected borrowed tasks, or allow_stop_playback only when interrupting playback or a foreground service is acceptable.

For assistance, explain the next step in chat if the user is present. If they may miss it, alert the phone with notify. A successful handoff confirms only the move. Virtual observations cannot track work on the primary display. Wait for confirmation or reliable evidence of completion and reclaim only if work remains. In primary mode ask directly and refresh with observe.
```

## notify

```text
Queue a one-way message now in the phone control app. Send text alone, without a session or reference. This does not renew a lease or schedule a future alert.

Send a requested phone alert. Proactively alert once if the user may be away and needs to act, or could miss a time-sensitive update. State what needs attention and the next step. Avoid unnecessary sensitive details.

If the user is following chat, ask there, including after handoff. Skip duplicate prompts and routine progress or completion alerts. Respect any channel preference.

saved=true with state=pending confirms queuing only. Do not resend solely because it is pending. Delivery and reading are unconfirmed. For a decision or approval, wait for the user's reply. For a device step, wait for confirmation or check reliable evidence of completion.
```

## shell

```text
Run an authorized Android shell command for diagnostics, properties, or file operations using an active-session O or P. Use app for discovery and lifecycle, act for UI input, and act key for clipboard shortcuts. Do not bypass them with am start, monkey, am force-stop, pm list, input, or cmd clipboard.

The command runs outside a chroot and is not automatically bound to your virtual display. For a display-specific diagnostic, check the command's display option and the display ID in screen=WxH@id. root=true requires an available root execution context.

Set timeout_s for commands that may exceed the default 60 seconds. Check termination, exit_code, and output truncation. An executed command may time out or exit nonzero. On uncertain, shell_pending, or device_busy, follow recovery or check the blocking operation. Verify effects before retrying.

This call neither consumes nor publishes O. If the screen may have changed, use observe before acting.
```

## diagnose

```text
Investigate recurring errors or session failures when status alone is insufficient. Use {} for a summary, timeline, and available error counts for the current session or recent activity when idle. Pass an O or P to focus on one record. Only an explicit reference to the active session renews the lease.

Check coverage and truncated. This bounded report excludes UI trees, raw logs, inputs, commands, and output. On coverage=record_unavailable try status. Missing records leave the outcome unresolved.

Use the findings to change the next attempt. If direct user interaction can resolve the blocker, ask for help and consider app handoff in virtual mode.
```

## watch

```text
Capture a short sequence starting now when motion, timing, order or a fleeting detail matters. An active-session O or P selects the session. Earlier frames cannot be recovered. To catch the start of an action-triggered event, attach watch alongside operation in act.

For the final appearance alone, skip watch even if the screen animates. Use snap if the result is ready or wait_for with image=true if a completion signal is still pending.

Choose fps and frames for the event. The planned span is (frames - 1) / fps seconds. Higher fps gives finer timing but covers less time for the same frame count. Use offsets and frame numbers to identify what happened at the requested times. Allow for dropped frames and multiple samples of one event. A later capture cannot fill an earlier gap. Once covered, report the requested result in the user's format and skip extra captures.

This read renews the lease on admission and leaves O unchanged. It captures no tree. Replay and status(P) omit the image.
```
