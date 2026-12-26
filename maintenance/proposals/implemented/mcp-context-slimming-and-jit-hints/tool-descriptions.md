# Tool Descriptions V5

Each code block contains the full description of one tool. The headings and code fences are excluded from the snapshots.

## start

```text
Open a 30-minute session with {} when needed (check status({}) if unsure; resolve blocking_code first). Blank virtual screen (fg=none) is normal—open or claim a task via app. If start succeeded without a first tree, call observe with its origin P instead of restarting.
```

## status

```text
Check readiness, input rights, or one operation without reading the screen (preserves O).
- {}: can_start and blocking_code (no lease renewal; returned session may already have ended).
- {"reference":"O1"}: observation_state and input_state.
- {"reference":"P1"}: execution, phase, recovery, and cleanup (finished op can be uncertain; unknown P cannot rule out dispatch).
Active-session O/P renews the lease. Use observe for a live tree or diagnose for recurring trouble.
```

## observe

```text
Capture a fresh UI tree when the screen may have changed, input expired, or a capture failed (use inspect for same-O detail, snap for image alone). Supply an active-session O or P (P forces full); the new ready O replaces the old one. Keep full=false unless the full base is missing. wait_ms delays one capture.
```

## snap

```text
Take one live screenshot once admitted (renews lease, preserves O; replay/status omits image). Prefer image=true on a planned act, observe, or wait_for.
Omit selectors for full screen, or use region="top"|"middle"|"bottom" (O or P). With O only, use 4-integer region [l,t,r,b) or a node ref (mutually exclusive). Only node accepts strict (even false); strict=true checks identity/position once before capturing the original spot. Failed snap publishes no O; on target_changed, stale_screen, or foreground_changed, refresh with observe.
```

## wait_for

```text
Wait for an in-progress change (requires active-session O/P and timeout_s 1-40, >=2 with stable=true; P forces full; final check adds up to 35s). For a planned action, attach wait_for to act.
Uses the same compact target/state as inspect, e.g. {"reference":"O1","target":{"text":"Sync","role":"switch"},"state":{"checked":false},"until":"unique","timeout_s":5}. First match ends the wait; stable=true needs 3 equal content summaries; neither delays once (trigger=elapsed). Read trigger, condition, matches/unknown (up to 20 refs each from the new O; check totals), and the final tree even on timeout.
```

## act

```text
Run one UI action on the current ready O (static refusal preserves O; claimed O is consumed even on failure).
- Evidence: plain act to explore; attach wait_for alongside operation for a known signal (default 5s; {} delays 5s; full inside wait_for, image at top level). Use image=true for final look, or watch={fps,frames} for motion from action confirmation (omit wait_for and image=true; image=false allowed).
- Actions (one operation.type):
  - tap / long_press: target {ref} or {x,y}; bubble (default true) is ref-only. Prefer the node's own action; check declared/inferred taps and never force coordinates through blockers.
  - text: focuses and replaces field ("" clears). auto_submit=false (default) leaves drafts unsent; auto_submit=true allows one authorized submit (omit submit_ref for ENTER, or pass button ref with no ENTER fallback; submit_ref requires explicit auto_submit=true). Write-only omits text_input; never re-submit after automatic success. Involve the user for protected input.
  - swipe: from/to pixels, optional duration_ms (50-2000, default 300).
  - scroll: container ({ref} or {x,y}), content direction to reveal, optional amount (default page). Compare edge items with effect (missing = unknown).
  - key: 59-key name, optional 1-4 distinct modifiers (HOME/APP_SWITCH forbid modifiers; HOME/APP_SWITCH/META require primary mode).
  - double_tap / pinch: screen pixels only; pinch takes midpoint, expand/contract, optional amount (default normal).
- Results: judge execution separately from observation, image, act_watch, and warnings; follow error.message and note lines.
```

## inspect

```text
Read stored details of a retained O without refreshing the screen or restoring input (preserves O; active-session read renews lease). Pass ref for one subtree (including detailed-only nodes), target (with optional state) to search compact objects, or omit both for the whole detailed tree (128 KiB limit). In "match n2 hit n9", n2 is the object and n9 supplied the text. Up to 5 blocks share 32 KiB; check matches vs total and truncated.
```

## keepalive

```text
Reset the active session deadline before a long pause (duration_minutes 5-120 from now, default 30; may shorten lease). Does not extend O's ~15-min input window or revive an ended session. Ordinary work/reads already renew to >=20 min.
```

## end

```text
End the active session (O or P) after protecting user work; keep it open if automation must resume after user help. In virtual mode return borrowed tasks and hand off any owned window still needed for editing (cleanup can drop owned tasks). allow_borrowed=false protects borrowed tasks; set true only with explicit authorization to remove all remaining borrowed tasks. Acceptance revokes control immediately.
```

## app

```text
Find apps or manage tasks by kind. Examples (replace package and O):
{"kind":"find","query":["Mail","com.example.mail"]}
{"kind":"open","reference":"O1","target":{"app":"com.example.mail"}}
Omit unrelated fields (unused declared fields still undergo type checks; array query is find-only). Primary mode allows only find, list, and open.
- find(query?): no session/renewal; substring or 1-16 nonblank OR terms (empty/omitted lists all); truncated=true is a prefix only.
- list(reference, scope?, app?): active O/P (preserves O, renews lease); scope=session|primary; top-level app filters list only.
- Mutations (consume ready O, return fresh tree; pick target.task_id preferred or target.app except open):
  - open(reference, target.app): launch or reuse; check ownership (can be borrowed).
  - claim(reference, target): move unique primary task to virtual display as borrowed.
  - handoff(reference, target, restore_foreground?): return unique virtual task to primary; verify move before end or user action.
  - close(reference, target, allow_borrowed?): close matching virtual tasks; removing borrowed tasks needs explicit authorization.
  - kill(reference, target, allow_stop_playback?): force-stop whole package (all live tasks must be owned here; interrupting playback/FGS needs explicit authorization).
```

## notify

```text
Queue one one-way phone alert (title + message; no session/renewal). Prefer chat if the user is active there; alert once for a needed action they might miss, a requested reminder, or a time-sensitive update. Never request credentials. state=queued confirms queuing only—do not resend or poll.
```

## shell

```text
Run an authorized non-UI shell command (diagnostics/files) with active-session O or P (no O consumption/publication; observe if screen may change). Never bypass app or act. Not bound to virtual display by default. Increase timeout_s beyond 60s for long work; check termination, exit_code, and truncation.
```

## diagnose

```text
Inspect recurring failures or queue delays when status is not enough. {} summarizes recent activity, error counts, and up to 8 schedule items; explicit O/P inspects one record (only active-session O/P renews lease). Check coverage and truncated; missing records cannot rule out execution.
```

## watch

```text
Sample future frames once admitted (active-session O/P; renews lease, preserves O, no tree; replay/status omits image). For motion starting at action confirmation attach watch to act; for final appearance use snap or image=true. Span is (frames-1)/fps.
```
