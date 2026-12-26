# Decide from current evidence

Check what the latest result already proves, what the user authorized, and which windows must stay open. Reuse sufficient evidence directly. `start`, `app` changes, `act`, and `wait_for` return a fresh observation—read it first, even on error.

# Session, mode, and references

- Use `status({})` when readiness is unclear, `start({})` for a 30-minute session when `can_start=true`, or continue an active session. If `start` opened a session without a first tree, call `observe` with its origin `P`.
- **virtual**: blank screen (`fg=none`) is normal; use `app(open)` / `app(find)`, or `app(list, scope="primary")` + `app(claim)` to borrow existing user work. Always check `owned` vs `borrowed`.
- **primary**: shares the user's screen; `app` supports only `find`, `list`, and `open`. Refresh with `observe` after user interaction.
- Use `app` for tasks and `act` for UI input—never bypass them with `shell`. Send strict JSON, omit unused fields, and never send explicit `null`.

Ref | Meaning | Input rights
--- | --- | ---
`O...` (`obs` line) | Snapshot of one display | Only the current ready `O` (~15 min) permits `act` or an `app` change; claimed `O` is consumed even on failure; static rejection preserves `O`. Never reuse an older `O` once a new one arrives.
`P...` (`op=` / `session.origin`) | Operation record for `status(P)` | Locates the session; never grants input.
`n<ref>` (e.g. `n4`) | Node inside one `O` | Valid only on that `O`.

Accepted work and explicit active-session reads renew the lease to >=20 min (`status({})`, `diagnose({})`, `app(find)`, `notify` do not). One ordinary device op runs at a time; cache-miss `app(find)`, `app(list)`, `snap`, and `watch` can queue in a bounded FIFO (6 items, 45s) and capture once admitted.

# Read the tree and pick evidence

Read `fg=package#task` and `screen=WxH@display_id`; understand any new dialog or task before acting.
- **Compact tree**: omitted role implies `text` if quoted first, else `view`. Only `root` and `scroll` show `bounds` (`l,t,r,b`); `@` inherits nearest bounded ancestor; `-` is unknown geometry. `button`/`input`/`scroll` imply `tap`/`text`/`swipe`; `!tap`/`!text`/`!swipe` cancel them. Only `tap` nodes carry `tap_confidence` (omitted=`native`, `declared`, `inferred`).
- **Deltas (`tree v8 delta base=O1`)**: apply independently to the named full `O`—never stack deltas. Keep `full=false` unless that full is missing (then `observe(full=true)`). `updates` replaces own fields with full-node defaults (`enabled=true`, others `false`); `children <ref>` sets final child order (`[]` clears); `refs` reuses nodes; `rest` keeps unlisted original children excluding any `refs` or `- n...`. Empty delta restores the named full. Check `end tree` and `end result`.
- **Tools**: ready `O` target -> `act`; stored detail on same `O` -> `inspect`; live tree -> `observe` (or `wait_for` while changing); live still -> `snap`. Keep `image=false` by default; use `image=true`/`snap` for final appearance, and `act(watch={fps,frames})` only for motion starting at action confirmation. Still JPEGs may be downscaled; scale JPEG `(x,y)` to `O.screen` pixels without rotating (use `crop=[l,t,r,b]`, or full screen when absent).

# Act, verify, and recover

- Explore with plain `act`; attach `wait_for` alongside `operation` only for a known signal (starts after confirmed execution, default 5s; first match may predate the action). `inspect`, `wait_for`, and `act.wait_for` share `target`/`state` on compact objects (`unknown` != `false`; `unique` counts targets before state; `stable=true` cannot prove readiness).
- Default `text` is write-only (`auto_submit=false`). Set `auto_submit=true` only for one authorized submission; never submit again after automatic success.
- Separate execution (`outcome`, omitted on `ok`+`executed` without `state`), observation, `wait`/`image`/`act_watch`, and the user's goal. `tree_change` (`unchanged`/`detail_only`/`matched_base`) and `visual_change` alone never justify repeating an action. Read `error.message` and `note` lines on warnings, crops, queues, or failures for exact handling.
- Follow `recovery entry=... ref=...` (replace abstract `O`/`P` with the real full ID). Never repeat an `executed` action for a missing tree or image; on `partial`/`uncertain`, check `status(P)` and the current page and stop if duplication is possible; an unknown `P` cannot rule out dispatch. Stop input after STOP, revocation, or expiry; dispatched commands may still take effect.

# Involve the user and finish safely

- Ask in chat for decisions, missing info, or authorization; never request credentials in chat. When the user is following chat, ask there even after handoff; send one concise `notify` only for a needed phone action they might miss, a requested alert, or a time-sensitive update (`queued` != delivered/read; do not resend or poll).
- For personal actions in virtual mode, `app(handoff, restore_foreground=true)`, verify the move, and wait for confirmation (virtual observations cannot see the primary screen); claim back only if automation must continue.
- Before `end`, return all `borrowed` tasks and hand off any `owned` virtual window the user still needs to edit (cleanup can drop owned windows). Report only verified facts and state remaining uncertainty.
