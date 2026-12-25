package mcp

import "encoding/json"

// toolDefinition is one registered MCP tool. The input schema is explicit and
// is never inferred from a Go type: the protocol decoders, not the SDK, decide
// admission. readOnly tools never allocate or send an operation ID and never
// issue an end when their caller disappears.
type toolDefinition struct {
	name        string
	description string
	schema      json.RawMessage
	readOnly    bool
	// snap marks the one-frame image read that still receives a pre-allocated
	// operation ID, never issues an end on cancellation and publishes the
	// public read-only annotation.
	snap bool
	// watch marks the read-only burst image tool. It also receives a
	// pre-allocated operation ID (so status(P) can replay the frozen summary),
	// never issues an end on cancellation, publishes the public read-only
	// annotation and drops the whole image/summary payload when cancelled.
	watch bool
}

func (d toolDefinition) readOnlyHint() bool {
	return d.readOnly || d.snap || d.watch
}

// callerGuide is shared by server/discover and compatibility initialize.
const callerGuide = `# Decide what would finish the task

What does the latest result already prove? What has the user authorized? What evidence would prove completion, and which windows must the user keep?

Use the answer you have, act on a clear target, or fetch only the missing evidence. There is no required sequence of calls. Expect a fresh observation from start, app changes, act and wait_for. Read it first, even on error. If the goal is met, protect the user's work and finish.

# Enter or resume

Use status({}) when session state is unclear. Continue an active session with its references. To open a new 30-minute session, use start({}). If can_start=false, check blocking_code first. If the session opened but its first tree failed, follow recovery and use observe with the active session's origin P.

Choose the right display and task before looking for a control.
- In virtual mode a fresh blank/black screen (fg=none) is normal. Use app with kind="open" for a known package or kind="find" to look one up. To continue existing work, list primary tasks and claim the right task_id. Check ownership after every move. Open can return borrowed. Claim always makes a task borrowed, even after a previous handoff.
- In primary mode you share the user's screen. Only find, list and open are available in app. Refresh after the user interacts.
- Use shell only for authorized diagnostics or file work. Use app for task management and act for UI input. Never bypass them with launch, stop, clipboard or input commands. Shell has no automatic virtual display binding.

Use full IDs in reference. Replace O1, P1, node refs, packages and coordinates in examples with actual values. Send strict JSON, omit unused fields, never send explicit null. Select app operations with kind, UI actions with operation.type and query capabilities with target.action.

Reference | What it tells you | What it allows
--- | --- | ---
O... on the obs line | Snapshot of one display at capture time | Only the current ready O with effective input permits act or an app change. The window lasts about 15 minutes. Once claimed, O is consumed even on failure. Static rejection before claim does not consume it. Do not reuse an older O when a new one arrives.
P... in op= or session.origin | Operation to check with status(P) | Can locate an associated session. Never grants input.
n<ref> such as n4 | Node within one O | Use only with that O. A retained tree may stay readable after input expires.

Accepted work and qualifying reads with an explicit active-session reference renew the lease to at least 20 minutes. Thinking, app find, notify, status({}) and diagnose({}) do not. Before a long pause, use keepalive if needed. It sets a new deadline from now and can shorten the lease. The O input window is independent.

Only one ordinary device operation runs at a time. Only app find on a cache miss, app list, snap and watch can wait for that slot in a FIFO (6 items, 45s each). They read once admitted. Other competing work returns device_busy immediately. The readOnlyHint annotation does not determine queue eligibility.

# Locate the target in the right observation

Read fg=package#task and screen=WxH@display_id. If a dialog or another task took over, understand it first. Do not hunt for the old label across windows.
- Clear target and current ready O? Use the intended node directly. A card and its child can be separate targets.
- Missing detail on this O? inspect({"reference":"O1","ref":"n2"}) expands a subtree, including detailed-only nodes. For ambiguous positions or truncated labels, narrow by ref or target. Omit both ref and target for the whole detailed tree.
- Need the live UI? Use observe for a fresh tree, or standalone wait_for for a change in progress. A new O replaces previous input rights. Both accept an active-session O or P. A P forces a full tree for either call. For a visual question alone, use snap.

## Read the compact tree
- If role is omitted, a quoted first item after the ref implies text, otherwise view. Only root and scroll show bounds l,t,r,b. @ matches the nearest bounded ancestor within this definition. A dash (-) means unknown geometry.
- button, input and scroll imply tap, text and swipe. !tap, !text and !swipe remove those actions. Only a node with its own tap has tap_confidence. Omission then means native (reported clickable), declared means an advertised click and inferred means a layout clue. Check the result even for native taps.
- inspect({"reference":"O1","target":{"text":"Download","role":"button","action":"tap"}}) selects one kind of compact object. All filters apply to the same object. Match each visible segment of label, value or hint, including promoted labels. Resource names, hidden text and truncated suffixes are outside the search. In "match n2 hit n9", n2 is the object, n9 its text source. Confirm which control does the job before tapping.

Read tree v8 deltas independently against the full O named by base. Never stack deltas. Keep full=false by default. If that full is missing, request observe(full=true) with a valid reference.
- Each row in updates replaces all of that node's own fields with full-node defaults for omissions (selected=false, enabled=true). Children stay unless changed separately.
- A children block specifies the final list. [] clears it. Ordinary rows define new nodes. Use refs to reuse existing nodes under the same or a different parent. Only an existing parent can use rest. It keeps the original order, excluding direct refs anywhere in this list and any explicit exclusions. Without rest keep only the listed children.
- In this example full O1 originally had n11 n12 n13 n14 under n10.

tree v8 delta base=O1

updates
 n11 button "Morning" selected=true

children n10
 rest - n12 n13
 n20 group "Favorites"
  refs n12
end tree

Now n10 has n11 n14 n20. The new group contains n12. Only after reading all blocks can you tell that n13 is gone. A later empty delta against O1 restores the original four children and original selection. Check end tree, end inspect where applicable and end result before using text output.

# Choose evidence before acting

For an unfamiliar destination, use a plain act and read its tree. Prefer a ref to coordinates. Resolve blockers before touching the screen. For text, decide first whether to leave a draft (auto_submit=false) or authorize one submission (auto_submit=true). Never submit again after automatic success.

For a known signal, put wait_for alongside operation. For example, act({"reference":"O1","operation":{"type":"tap","target":{"ref":"n6"}},"wait_for":{"target":{"role":"input","action":"text"},"until":"unique"}}) looks for a single editable field after confirmed execution. The nested timeout_s defaults to 5 seconds. Standalone wait_for requires reference and timeout_s. Both budgets cover waiting alone. Allow time for the action and final verification.

Choose a signal that distinguishes the result from the previous screen. The first match can end the wait and may predate the action. A title may appear before results. Prefer the actual result, a specific empty state or a control unique to the destination. For multiple requirements, wait for the later signal and verify all on that same O.
- Both waits and inspect use the same target and optional state. Targets are evaluated afresh, never tracked by ref. A checked=false filter needs a known off state. Unknown differs from false. A label match alone cannot prove selection.
- With target, until="exists" is the default. Each match must meet any supplied state. until="unique" counts target objects before state. Two switches with the same label prevent uniqueness even if only one is off. until="absent" needs a readable compact tree with no matches and no unresolved candidates. Disappearance can satisfy absence of a particular state.
- Use stable=true only when repeated content helps. It requires three consecutive equal content summaries, with any target condition met on the last sample. A sparse or stable tree cannot prove visual stillness or readiness. With neither target nor stability, the tool delays and captures once (trigger=elapsed). Even act's wait_for={} delays five seconds.

## Choose the moment to see
- Keep image=false by default. For final appearance alone, skip watch. Use act(image=true), wait_for(image=true) or observe(image=true) to get a still with the tree. An act can combine a known completion signal and top-level image=true.
- For a fleeting event starting at action confirmation, use act(watch={fps,frames}) before the final tree, without wait_for or image=true. Standalone watch samples only from admission onward. Read numbered frames by offset and check gaps and drops. Several frames can show one event. A later still cannot fill a gap.
- For a live still alone, snap accepts an active-session O or P. Like watch it leaves O unchanged. Omit selectors for full screen. For one area choose either node or region. Nodes and rectangles require O.

snap({"reference":"O1","node":"n2"}) shows the original area now, possibly including folded content.
snap({"reference":"O1","node":"n2","strict":true}) first checks identity and position once. It still captures the original area.
snap({"reference":"O1","region":[120,360,960,1080]}) uses O.screen pixels with exclusive right and bottom edges.
snap({"reference":"P1","region":"middle"}) takes a full-width band. Choose top, middle or bottom with O or P.

For a still JPEG of size W by H use image.crop=[l,t,r,b], or the full screen when absent. Map pixel (x,y) by its center to (floor(l+(x+0.5)*(r-l)/W), floor(t+(y+0.5)*(b-t)/H)). Do not rotate again. A numbered burst sheet lays out several frames. Never use sheet coordinates as screen coordinates. Input needs a ready O for that same screen.

# Separate execution, capture and the user's goal

The text header uses op and state for the structured fields operation_id and operation_state. A successful act can omit outcome=executed in text when the header has no state. Read session state separately. Check the observation, requested image or act_watch and the business result independently.
- Warning refs belong to the request O. Even a touch without warnings can miss. The refs in wait matches and unknown belong to the new O, even with an empty delta. Read wait.trigger for why waiting stopped and wait.condition for the published target frame when present. Even trigger=timeout can show condition=met while stability was pending. Read that frame. If it still shows loading, wait for a better signal without repeating the action.
- tree_change compares accessibility content. unchanged means both trees match the input, detail_only means only compact matches, matched_base means a return to an earlier named full baseline. visual_change compares samples around eligible actions. unchanged means no significant difference, minor and major indicate extent, unknown means unreliable, omitted means no comparison. Playback and animations can change pixels independently. Never repeat an action based only on these signals.
- Check what matters to the user, such as a changed count beside the intended item or an independent receipt. A successful dispatch or later successful capture alone cannot establish that result.

# Recover only what is missing

Read any new O first. Follow recovery entry=... ref=... using an exact ID when supplied. Structured recovery.reference gives a kind. Replace O or P placeholders with the relevant full observation or operation ID, never a guessed ID. none needs no reference. For entry=status check the recorded facts. Use observe for a fresh tree, retry only after resolving the cause and end to release control. For entry=user seek help. For entry=update align client and service versions.

- not_executed means no dispatch. Check claim, input_state and any replacement O before correcting the cause. Obtain a new observation for consumed or expired input.
- On target_changed or stale_screen, refresh the observation and locate the target again. For foreground_changed read a returned O first or obtain a fresh one. Recheck the task and any prompt. A failed snap publishes no O. A still-ready O cannot prove the target stayed in place.
- executed stands even when a later capture failed. Recover only missing evidence. Never repeat an executed action for an image or a missed moment.
- For partial or uncertain check stages, status(P) and current evidence. An unknown P cannot rule out dispatch. Complete only a known missing and authorized step. If a submission could have gone through and you cannot verify it, stop.
- On device_busy check error.details.reason for queue_full or queue_timeout. Check blocking_operation_id if supplied. It can be absent. Allow existing work to finish. In status(P), text state=running or structured operation_state=running with phase=queued means still waiting for admission. Use diagnose for recurring failures and change approach.
- On cancellation check the returned session and operation facts. After STOP, expiry or revocation, stop using those references for device work. Already dispatched commands may still take effect.

For text, verify the field and the submission separately. Write-only calls omit text_input. With auto-submit read text_input.write and text_input.submit. A focus tap with focus_unconfirmed can return a new O with recovery omitted and no write attempted. text_focus_conflict flags another focused editor. text_readback_unavailable gives no usable value. text_readback_mismatch compares content at verification time (expected_len and actual_len). An accepted write with either readback warning stays executed for write-only. Auto-submit blocked at verification returns outcome=partial with write=executed and submit=not_executed.

suspected_decorated_prefix means the readback equals the pre-write hint display followed by the entire requested text. The prefix could be real. An overwrite may show length_changed. Never strip it or rewrite blindly. For search, verify the entire visible query and destination on the latest O, using a strict=true input snap if needed. Tap only a missing, authorized Search action. For consequential submissions require independent confirmation of content and destination. Keep drafts unsent.

# Involve the user and return control

Ask in conversation for a decision, missing information or authorization. For login, protected input, CAPTCHA, biometrics or a personal check, let the user act directly. Never ask them to send credentials. If they are following the conversation, use chat even after a handoff. Otherwise respect their channel preference and proactively send one concise notify for a needed action, requested phone alert or time-sensitive update. Skip routine alerts. state=queued means saved and queued only; do not resend or poll status. Wait for a reply or reliable evidence of completion.

In virtual mode use app(handoff, restore_foreground=true) for direct help. Verify the move and foreground result before saying the window is ready. Explain the next step and how to signal completion. Virtual observations cannot show progress on the primary screen. Leave the task there until completion is confirmed. Claim it only if automation must continue. In primary mode skip the move and refresh with observe after user interaction.

Before end, return borrowed tasks by default. Protect any owned window the user still needs to edit. Verify its contents, hand it off and confirm location with app list if uncertain. An owned lookup window can normally close. In primary mode leave the requested work in place. Once required windows are safe and the task is done, call end.
- end_refused_borrowed leaves the session active. Return each listed task using its task_id and the latest ready O for each handoff, then retry end. A retry_parameter grants no permission. Use allow_borrowed=true only with authorization to remove all remaining borrowed tasks.
- Accepted end revokes control immediately. New admission and old cleanup are independent. Check pending cleanup with status on the end P only if confirmation matters.

Report only the verified result in the requested format. If the user asked for a value or sequence, give it directly. If the evidence falls short, say what remains uncertain.
`

const serverInstructions = callerGuide

// ServerInstructions returns the deterministic server instructions published by
// server/discover and the compatibility initialize handshake. It is a pure
// source accessor: probes and tests compare live discovery against it instead of
// duplicating the text.
func ServerInstructions() string {
	return serverInstructions
}

// queryProperties is shared by inspect and both wait forms. Describe conditional
// defaults in prose so callers never insert match or until without its filter.
const queryProperties = `
    "target": {
      "type": "object",
      "description": "Find an object in the compact tree. All supplied filters apply to that same object. Give at least one of text, role or action.",
      "minProperties": 1,
      "properties": {
        "text": {
          "type": "string",
          "minLength": 1,
          "maxLength": 256,
          "description": "Nonblank text or pattern. Test each displayed label, value and hint independently, including labels promoted onto this object. Excludes resource names, hidden text and truncated suffixes."
        },
        "role": {
          "type": "string",
          "enum": ["group", "text", "button", "input", "checkbox", "radio", "switch", "toggle", "scroll", "image", "view"],
          "description": "The role in the compact tree. Root and context wrappers are excluded."
        },
        "action": {
          "type": "string",
          "enum": ["tap", "long_press", "text", "swipe"],
          "description": "Require this action on the object itself, including a default action. An ancestor's action does not count."
        },
        "match": {
          "type": "string",
          "enum": ["contains", "exact", "regex"],
          "description": "Only with text. Use contains (default) for a substring or exact for a whole displayed segment. Both ignore case. Use regex for unanchored RE2, case-insensitive by default. No lookaround, backreferences or patterns that can match empty text. Limit 4096 compiled instructions."
        }
      },
      "if": {"required": ["match"]},
      "then": {"required": ["text"]},
      "additionalProperties": false
    },
    "state": {
      "type": "object",
      "description": "Only with target. Provide at least one state. Each supplied state must be known and match the requested value. Any contrary state rules out a match. Unresolved candidates are reported as unknown.",
      "minProperties": 1,
      "properties": {
        "checked": {"type": "boolean"},
        "selected": {"type": "boolean"},
        "enabled": {"type": "boolean"},
        "focused": {"type": "boolean"},
        "value": {
          "type": "string",
          "maxLength": 256,
          "description": "Require this exact public input value, including case, spaces and empty strings. Missing or protected input values are unknown."
        }
      },
      "additionalProperties": false
    }`

// Keep reference, timeout defaults and full-tree advice local to each caller.
const waitProperties = queryProperties + `,
    "until": {
      "type": "string",
      "enum": ["exists", "absent", "unique"],
      "description": "Only with target. Default exists needs at least one match. Absent requires a readable compact tree with neither matches nor unresolved candidates. Unique needs exactly one target before checking its state, and that state must match."
    },
    "stable": {
      "type": "boolean",
      "default": false,
      "description": "Require three consecutive equal content summaries. With a target, only the last sample must also meet the target condition. Does not imply visual stillness or task success."
    }`

const waitDependencies = `
    "if": {"anyOf": [{"required": ["state"]}, {"required": ["until"]}]},
    "then": {"required": ["target"]}`

// toolCatalog is the complete public tool surface. Order is stable for tests
// and for clients that display tools in registration order.
var toolCatalog = []toolDefinition{
	{
		name: "start",
		description: `Open a new 30-minute session with {} only when you need one. Reuse active session references. If unsure, check status({}) first. When can_start=false, resolve the blocking_code before starting.

Read mode, origin P and the initial full observation. A blank virtual display with fg=none is normal. Open a package or borrow the intended primary task with app. On the primary display you share the user's screen.

If creation succeeded but the first capture failed, check session state. Use observe with the active session's origin P to get a tree. Starting again risks losing track of the session.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {},
  "required": [],
  "additionalProperties": false
}`),
	},
	{
		name: "status",
		description: `Check readiness, input rights or one operation without reading the screen. Substitute the full ID.

- {} checks can_start and blocking_code without renewing the lease. A returned session may already have ended.
- {"reference":"O1"} checks observation_state and input_state. For input you need the current ready O and effective rights.
- {"reference":"P1"} checks execution, recovery and cleanup. With phase=queued, text state=running and structured operation_state=running mean waiting for admission. Device work may not have started. A finished operation can be uncertain. An unknown P cannot rule out dispatch.

This read preserves O. Only an explicit active-session reference renews the lease. Use observe for a fresh tree and diagnose for recurring trouble.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "O checks observation and input state. P checks an operation. Omit for session readiness (can_start). Use the full ID."
    }
  },
  "required": [],
  "additionalProperties": false
}`),
		readOnly: true,
	},
	{
		name: "observe",
		description: `Get a fresh tree without acting when the screen may have changed, input expired or a capture failed. For detail on the same O use inspect. For a live image alone use snap. Read any observation already returned before adding a call.

Supply an active-session O or P. A new ready O replaces the previous one. A P forces a full tree. Keep full=false for deltas against their named full base unless that base is missing. Use image=true for a still with the new tree. wait_ms delays one capture. Use wait_for to check a condition.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Full O or P identifying the active session. The new observation replaces any previous ready O."
    },
    "full": {
      "type": "boolean",
      "default": false,
      "description": "Default false allows deltas against the named full tree. Use true when that base is missing from context. A P reference forces full."
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach one screenshot to this new tree if the next decision also needs visual detail. For an image alone use snap."
    },
    "wait_ms": {
      "type": "integer",
      "minimum": 0,
      "maximum": 10000,
      "default": 0,
      "description": "Delay this single capture by the specified milliseconds. Use wait_for to check a condition over time."
    }
  },
  "required": [
    "reference"
  ],
  "additionalProperties": false
}`),
	},
	{
		name: "snap",
		description: `Take one screenshot of the live display once admitted, even with an older O or P from the active session. Use it for missing visual evidence such as fine details that visual_change=unchanged can miss. For a planned act, observe or wait_for, consider image=true on that call.

Omit selectors for full screen or pass region as top, middle or bottom. Only O allows a rectangle of four integer screen coordinates or a node from that O. Choose node or region, never both. Only node allows strict, even when false. A node shows its original position now and can include folded content. strict=true checks identity and position once before capture. It never follows movement.

After target_changed or stale_screen, use observe and locate the target again. On foreground_changed, use observe to identify the live task and any dialog before choosing a new target. Never use a weaker crop or an old ref as proof of identity. A failed snap gives no replacement O.

Admission renews the lease and leaves O unchanged. Use image.crop to map pixels. Replay and status(P) omit the image.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Full O or P of the active session. Captures the screen once admitted, even with an older reference. Leaves the ready O unchanged."
    },
    "node": {
      "type": "string",
      "pattern": "^n[1-9][0-9]*$",
      "description": "Only with O. Use a node ref from that observation for its original bounds. Omit region."
    },
    "strict": {
      "type": "boolean",
      "description": "Only with node, even if false (the default). True checks identity and position once before capturing the original area."
    },
    "region": {
      "description": "Choose top, middle or bottom for an overlapping full-width 40% band with O or P. For O only, pass four integers [left,top,right,bottom) in screen pixels. Right and bottom are exclusive. Omit node and strict.",
      "anyOf": [
        {"type":"string","enum":["top","middle","bottom"]},
        {"type":"array","items":{"type":"integer"},"minItems":4,"maxItems":4}
      ]
    }
  },
  "required": [
    "reference"
  ],
  "additionalProperties": false
}`),
		snap: true,
	},
	{
		name: "wait_for",
		description: `Wait for a change already in progress without repeating the action. For a planned action with a known signal, include wait_for in act. This standalone call requires an active-session O or P and timeout_s (1–40 seconds, at least 2 with stable=true). A P forces a full tree. Final verification may add up to 35 seconds.

Choose a signal that distinguishes the new page. The first sample may already match. Use the same compact target and optional state as inspect. For example, {"reference":"O1","target":{"text":"Sync","role":"switch"},"state":{"checked":false},"until":"unique","timeout_s":5} needs just one named switch and it must be off. A second named switch prevents uniqueness.

stable=true needs three consecutive equal content summaries. Only the last sample must satisfy any target condition. Stability cannot prove readiness. With neither target nor stability, delay then capture once (trigger=elapsed). Use image=true for the final appearance.

Read trigger and the final page, even on timeout. A published target frame can have condition=met while stability was pending. On a readable tree, matches and unknown each list up to 20 refs from the new O even for an empty delta. Check total, target_total before state filtering and unknown_total when present. If you need both results and the end of loading, verify both on that O.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Full O or P of the active session. Use the new O if published, including on timeout. P forces a full tree."
    },` + waitProperties + `,
    "timeout_s": {
      "type": "integer",
      "minimum": 1,
      "maximum": 40,
      "description": "Required standalone budget in seconds. Minimum 2 when stable=true. Final verification may add up to 35 seconds. Without target or stability, delay this long then capture once."
    },
    "full": {
      "type": "boolean",
      "default": false,
      "description": "Default false allows deltas against the named full tree. Use true when that base is missing from context. A P reference forces full."
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Add one screenshot to the final observation when appearance matters. This does not record motion during the wait."
    }
  },
  "required": [
    "reference",
    "timeout_s"
  ],` + waitDependencies + `,
  "additionalProperties": false
}`),
	},
	{
		name: "act",
		description: `Perform one UI action using the current ready O as reference. Choose one operation.type. A pre-claim rejection leaves O usable if input is still effective. Once claimed, O is consumed even on failure. Use any new ready O.

Plan evidence before input
- Use plain act to explore. For a known condition put wait_for alongside operation. Waiting starts after confirmed execution. The first match may predate the action. timeout_s defaults to 5 seconds for waiting alone. Even {} delays five seconds. Put full inside wait_for, reference and image at the top level. Use a nonempty target for state or until, text for match and at least 2 seconds for stable=true.
- For the final appearance use image=true, optionally with wait_for. For timing from action confirmation use top-level watch={fps,frames} before the final tree. Omit wait_for and image=true with watch. An explicit image=false is allowed. A later watch cannot recover the start.

Choose one action
- tap or long_press targets either {ref} or {x,y}. Only a ref accepts bubble (default true) to resolve a related control. Prefer the intended node's own action. Check declared and inferred taps. On blocking_refs, no_safe_point or no_safe_trajectory, inspect, clear the obstruction or scroll into view. Never force coordinates through a blocker.
- text focuses and replaces the field at target. Supply text, even an empty string to clear. Leave drafts unsent (auto_submit=false). For one authorized submission set auto_submit=true. Omit submit_ref for one ENTER or specify a button ref with no fallback to ENTER. submit_ref requires explicit auto_submit=true. Never submit again after a successful automatic submission.
- swipe specifies a finger path with from, to and optional duration_ms (50–2000, default 300). scroll takes a container and the direction of content to reveal, with amount defaulting to page. Compare edge items and effect=observed or not_observed. Missing effect means movement is unknown.
- key takes a key name. Omit modifiers for plain keys or choose one to four distinct modifiers for a shortcut. HOME and APP_SWITCH forbid modifiers. Both keys and META shortcuts require primary mode.
- double_tap and pinch take screen coordinates only. For pinch give the midpoint and expand or contract (amount defaults to normal). Check the app's zoom visually.

Read the result before another action
- Check execution separately from observation, image and act_watch. Warning refs belong to the request O. Check the intended effect even without warnings. Neither tree_change nor visual_change proves success or failure. Compare wait.trigger with wait.condition and the new O even on timeout. Recover missing evidence without repeating the action. On target_changed or foreground_changed read a returned O first or refresh, then locate the target again.
- Write-only calls omit text_input. For auto-submit check text_input.write and text_input.submit. focus_unconfirmed can return a fresh O after a focus tap without a write. text_focus_conflict flags a competing editor. With text_readback_mismatch or text_readback_unavailable an accepted write alone stays executed. With auto-submit a failed verification gives partial and submit=not_executed.
- Never strip a prefix or blindly rewrite after suspected_decorated_prefix or length_changed. For search check the complete query and destination on the latest O, with a strict input snap if needed. Complete only a known missing, authorized submission. If uncertain, check status(P) and the current receipt. Stop if a duplicate is possible. Involve the user for protected input.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^O",
      "description": "Current ready observation O from the obs line. Once claimed it is consumed, even if execution fails. Use the new O when returned."
    },
    "operation": {
      "type": "object",
      "anyOf": [
        {
          "type": "object",
          "properties": {
            "type": {
              "type": "string",
              "enum": [
                "tap"
              ],
              "description": "Tap once on the target."
            },
            "target": {
              "type": "object",
              "description": "Prefer {ref} for a known node. Otherwise use {x,y} and omit bubble.",
              "anyOf": [
                {
                  "type": "object",
                  "properties": {
                    "ref": {
                      "type": "string",
                      "minLength": 1,
                      "maxLength": 64,
                      "description": "Node ref from the supplied O, e.g. n4."
                    }
                  },
                  "required": [
                    "ref"
                  ],
                  "additionalProperties": false
                },
                {
                  "type": "object",
                  "properties": {
                    "x": {
                      "type": "integer",
                      "minimum": 0,
                      "description": "Horizontal screen pixel from the left edge."
                    },
                    "y": {
                      "type": "integer",
                      "minimum": 0,
                      "description": "Vertical screen pixel from the top edge."
                    }
                  },
                  "required": [
                    "x",
                    "y"
                  ],
                  "additionalProperties": false,
                  "description": "Use both coordinates in O.screen pixels. Omit ref."
                }
              ]
            },
            "bubble": {
              "type": "boolean",
              "description": "For a ref only. Default true allows resolving a related interactive target. False restricts the action to the node itself. Always omit for coordinates."
            }
          },
          "required": [
            "type",
            "target"
          ],
          "additionalProperties": false,
          "not": {
            "required": [
              "bubble",
              "target"
            ],
            "properties": {
              "target": {
                "required": [
                  "x",
                  "y"
                ]
              }
            }
          }
        },
        {
          "type": "object",
          "properties": {
            "type": {
              "type": "string",
              "enum": [
                "long_press"
              ],
              "description": "Press and hold the target."
            },
            "target": {
              "type": "object",
              "description": "Prefer {ref} for a known node. Otherwise use {x,y} and omit bubble.",
              "anyOf": [
                {
                  "type": "object",
                  "properties": {
                    "ref": {
                      "type": "string",
                      "minLength": 1,
                      "maxLength": 64,
                      "description": "Node ref from the supplied O, e.g. n4."
                    }
                  },
                  "required": [
                    "ref"
                  ],
                  "additionalProperties": false
                },
                {
                  "type": "object",
                  "properties": {
                    "x": {
                      "type": "integer",
                      "minimum": 0,
                      "description": "Horizontal screen pixel from the left edge."
                    },
                    "y": {
                      "type": "integer",
                      "minimum": 0,
                      "description": "Vertical screen pixel from the top edge."
                    }
                  },
                  "required": [
                    "x",
                    "y"
                  ],
                  "additionalProperties": false,
                  "description": "Use both coordinates in O.screen pixels. Omit ref."
                }
              ]
            },
            "bubble": {
              "type": "boolean",
              "description": "For a ref only. Default true allows resolving a related interactive target. False restricts the action to the node itself. Always omit for coordinates."
            }
          },
          "required": [
            "type",
            "target"
          ],
          "additionalProperties": false,
          "not": {
            "required": [
              "bubble",
              "target"
            ],
            "properties": {
              "target": {
                "required": [
                  "x",
                  "y"
                ]
              }
            }
          }
        },
        {
          "type": "object",
          "properties": {
            "type": {
              "type": "string",
              "enum": [
                "text"
              ],
              "description": "Focus an editable field and replace its full contents. Submission is off by default."
            },
            "target": {
              "type": "object",
              "description": "Prefer {ref} for a known editable field. Otherwise use {x,y}. No separate focus tap needed. Involve the user for protected input.",
              "anyOf": [
                {
                  "type": "object",
                  "properties": {
                    "ref": {
                      "type": "string",
                      "minLength": 1,
                      "maxLength": 64,
                      "description": "Node ref from the supplied O, e.g. n4."
                    }
                  },
                  "required": [
                    "ref"
                  ],
                  "additionalProperties": false
                },
                {
                  "type": "object",
                  "properties": {
                    "x": {
                      "type": "integer",
                      "minimum": 0,
                      "description": "Horizontal screen pixel from the left edge."
                    },
                    "y": {
                      "type": "integer",
                      "minimum": 0,
                      "description": "Vertical screen pixel from the top edge."
                    }
                  },
                  "required": [
                    "x",
                    "y"
                  ],
                  "additionalProperties": false,
                  "description": "Use both coordinates in O.screen pixels. Omit ref."
                }
              ]
            },
            "text": {
              "type": "string",
              "maxLength": 4096,
              "description": "Full replacement text. Supply an empty string to clear the field."
            },
            "auto_submit": {
              "type": "boolean",
              "description": "False by default (write only, suitable for drafts, clearing, and multi-field forms). Set true to allow one submission after rechecking the full text and submit context. With submit_ref, set auto_submit=true explicitly.",
              "default": false
            },
            "submit_ref": {
              "type": "string",
              "minLength": 1,
              "maxLength": 64,
              "pattern": "^(enter_key|n[1-9][0-9]*)$",
              "description": "Requires explicit auto_submit=true. With automatic submission, omit for enter_key (one ENTER) or give a button ref such as n8 to tap instead. No fallback to ENTER."
            }
          },
          "required": [
            "type",
            "target",
            "text"
          ],
          "additionalProperties": false,
          "if": {
            "required": [
              "submit_ref"
            ]
          },
          "then": {
            "required": [
              "auto_submit"
            ],
            "properties": {
              "auto_submit": {
                "enum": [
                  true
                ]
              }
            }
          }
        },
        {
          "type": "object",
          "properties": {
            "type": {
              "type": "string",
              "enum": [
                "swipe"
              ],
              "description": "Move a finger along a specific screen path. Use scroll to reveal content by direction."
            },
            "from": {
              "type": "object",
              "properties": {
                "x": {
                  "type": "integer",
                  "minimum": 0,
                  "description": "Horizontal screen pixel from the left edge."
                },
                "y": {
                  "type": "integer",
                  "minimum": 0,
                  "description": "Vertical screen pixel from the top edge."
                }
              },
              "required": [
                "x",
                "y"
              ],
              "additionalProperties": false,
              "description": "Start of the finger path in O.screen pixels."
            },
            "to": {
              "type": "object",
              "properties": {
                "x": {
                  "type": "integer",
                  "minimum": 0,
                  "description": "Horizontal screen pixel from the left edge."
                },
                "y": {
                  "type": "integer",
                  "minimum": 0,
                  "description": "Vertical screen pixel from the top edge."
                }
              },
              "required": [
                "x",
                "y"
              ],
              "additionalProperties": false,
              "description": "End of the finger path in O.screen pixels. Choose a point distinct from the start."
            },
            "duration_ms": {
              "type": "integer",
              "minimum": 50,
              "maximum": 2000,
              "description": "Swipe duration in milliseconds (default 300).",
              "default": 300
            }
          },
          "required": [
            "type",
            "from",
            "to"
          ],
          "additionalProperties": false
        },
        {
          "type": "object",
          "properties": {
            "type": {
              "type": "string",
              "enum": [
                "scroll"
              ],
              "description": "Reveal more content in a scrollable container."
            },
            "container": {
              "type": "object",
              "description": "Container by {ref} or {x,y}. A ref can resolve to a related scrollable container on the requested axis.",
              "anyOf": [
                {
                  "type": "object",
                  "properties": {
                    "ref": {
                      "type": "string",
                      "minLength": 1,
                      "maxLength": 64,
                      "description": "Node ref from the supplied O, e.g. n4."
                    }
                  },
                  "required": [
                    "ref"
                  ],
                  "additionalProperties": false
                },
                {
                  "type": "object",
                  "properties": {
                    "x": {
                      "type": "integer",
                      "minimum": 0,
                      "description": "Horizontal screen pixel from the left edge."
                    },
                    "y": {
                      "type": "integer",
                      "minimum": 0,
                      "description": "Vertical screen pixel from the top edge."
                    }
                  },
                  "required": [
                    "x",
                    "y"
                  ],
                  "additionalProperties": false,
                  "description": "Use both coordinates in O.screen pixels. Omit ref."
                }
              ]
            },
            "direction": {
              "type": "string",
              "enum": [
                "up",
                "down",
                "left",
                "right"
              ],
              "description": "Direction of the content to reveal. down reveals lower content, regardless of finger motion."
            },
            "amount": {
              "type": "string",
              "enum": [
                "step",
                "half",
                "page",
                "full"
              ],
              "description": "Approximate proportion of usable span. step 15%, half 30%, page 60% (default), full 85%.",
              "default": "page"
            }
          },
          "required": [
            "type",
            "container",
            "direction"
          ],
          "additionalProperties": false
        },
        {
          "type": "object",
          "properties": {
            "type": {
              "type": "string",
              "enum": [
                "key"
              ],
              "description": "Send one key or keyboard shortcut."
            },
            "key": {
              "type": "string",
              "enum": [
                "BACK",
                "ENTER",
                "DEL",
                "TAB",
                "ESCAPE",
                "DPAD_UP",
                "DPAD_DOWN",
                "DPAD_LEFT",
                "DPAD_RIGHT",
                "DPAD_CENTER",
                "FORWARD_DEL",
                "MOVE_HOME",
                "MOVE_END",
                "PAGE_UP",
                "PAGE_DOWN",
                "SPACE",
                "MENU",
                "SEARCH",
                "COPY",
                "CUT",
                "PASTE",
                "HOME",
                "APP_SWITCH",
                "A",
                "B",
                "C",
                "D",
                "E",
                "F",
                "G",
                "H",
                "I",
                "J",
                "K",
                "L",
                "M",
                "N",
                "O",
                "P",
                "Q",
                "R",
                "S",
                "T",
                "U",
                "V",
                "W",
                "X",
                "Y",
                "Z",
                "0",
                "1",
                "2",
                "3",
                "4",
                "5",
                "6",
                "7",
                "8",
                "9"
              ],
              "description": "Key name. HOME and APP_SWITCH require primary mode and reject modifiers. Avoid an extra ENTER after a successful automatic text submission."
            },
            "modifiers": {
              "type": "array",
              "items": {
                "type": "string",
                "enum": [
                  "CTRL",
                  "ALT",
                  "SHIFT",
                  "META"
                ]
              },
              "minItems": 1,
              "maxItems": 4,
              "uniqueItems": true,
              "description": "One to four distinct modifiers. Omit for a plain key, HOME, or APP_SWITCH. META requires primary mode."
            }
          },
          "required": [
            "type",
            "key"
          ],
          "additionalProperties": false,
          "not": {
            "required": [
              "modifiers",
              "key"
            ],
            "properties": {
              "key": {
                "enum": [
                  "HOME",
                  "APP_SWITCH"
                ]
              }
            }
          }
        },
        {
          "type": "object",
          "properties": {
            "type": {
              "type": "string",
              "enum": [
                "double_tap"
              ],
              "description": "Tap the same pixel twice."
            },
            "target": {
              "type": "object",
              "properties": {
                "x": {
                  "type": "integer",
                  "minimum": 0,
                  "description": "Horizontal screen pixel from the left edge."
                },
                "y": {
                  "type": "integer",
                  "minimum": 0,
                  "description": "Vertical screen pixel from the top edge."
                }
              },
              "required": [
                "x",
                "y"
              ],
              "additionalProperties": false,
              "description": "Fixed screen position in O.screen pixels. Coordinates only."
            }
          },
          "required": [
            "type",
            "target"
          ],
          "additionalProperties": false
        },
        {
          "type": "object",
          "properties": {
            "type": {
              "type": "string",
              "enum": [
                "pinch"
              ],
              "description": "Move two fingers symmetrically around a fixed midpoint."
            },
            "target": {
              "type": "object",
              "properties": {
                "x": {
                  "type": "integer",
                  "minimum": 0,
                  "description": "Horizontal screen pixel from the left edge."
                },
                "y": {
                  "type": "integer",
                  "minimum": 0,
                  "description": "Vertical screen pixel from the top edge."
                }
              },
              "required": [
                "x",
                "y"
              ],
              "additionalProperties": false,
              "description": "Midpoint in O.screen pixels. Coordinates only."
            },
            "direction": {
              "type": "string",
              "enum": [
                "expand",
                "contract"
              ],
              "description": "expand moves the fingers apart. contract brings them together. The app decides the zoom effect."
            },
            "amount": {
              "type": "string",
              "enum": [
                "small",
                "normal"
              ],
              "description": "Change in finger separation. Choose small for a shorter gesture. Defaults to normal.",
              "default": "normal"
            }
          },
          "required": [
            "type",
            "target",
            "direction"
          ],
          "additionalProperties": false
        }
      ],
      "description": "Choose exactly one of the eight actions by type and send only its fields. Put wait_for, image or watch alongside operation. Omit unused fields and nulls."
    },
    "wait_for": {
      "type": "object",
      "description": "After confirmed execution, check the resulting page. Put full here when needed. The first match ends the wait by default. Without a target, use stable=true for stable content or timeout_s alone to delay and capture once. An empty object {} delays five seconds. Omit this member for a plain action. Keep reference and image at the top level. Mutually exclusive with watch.",
      "properties": {` + waitProperties + `,
        "timeout_s": {
          "type": "integer",
          "minimum": 1,
          "maximum": 40,
          "default": 5,
          "description": "Waiting window in seconds (1–40, default 5). Minimum 2 with stable=true. The action and final capture take additional time."
        },
        "full": {
          "type": "boolean",
          "default": false,
          "description": "Request a full tree if the named full base is missing from context. Default false allows deltas."
        }
      },` + waitDependencies + `,
      "not": {
        "required": ["stable", "timeout_s"],
        "properties": {"stable": {"enum": [true]}, "timeout_s": {"enum": [1]}}
      },
      "additionalProperties": false
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach one screenshot to the final observation, including after wait_for. Omit for tree-only checks. True is incompatible with watch."
    },
    "watch": {
      "type": "object",
      "properties": {
        "fps": {
          "type": "number",
          "enum": [
            0.5,
            1,
            2
          ],
          "default": 1,
          "description": "Sampling rate in frames per second (default 1). A higher rate covers less time for the same frame count."
        },
        "frames": {
          "type": "integer",
          "minimum": 2,
          "maximum": 12,
          "default": 6,
          "description": "Number of requested frames (default 6). Planned span in seconds is (frames - 1) / fps. Check actual offsets and dropped frames."
        }
      },
      "required": [],
      "additionalProperties": false,
      "description": "Capture from action confirmation before the final tree. Omit wait_for. Mutually exclusive with image=true. An explicit image=false is allowed."
    }
  },
  "required": [
    "reference",
    "operation"
  ],
  "additionalProperties": false,
  "not": {
    "required": ["watch"],
    "anyOf": [
      {"required": ["wait_for"]},
      {"required": ["image"], "properties": {"image": {"enum": [true]}}}
    ]
  }
}`),
	},
	{
		name: "inspect",
		description: `Read details already stored for a retained O. Use observe for a live tree. Reading preserves O and cannot restore expired input. A successful read renews the lease only for the active session.

Choose ref for one known node, even if seen only in detailed output. Or search the compact tree by target with optional state. Omit both ref and target to request the whole detailed tree (128 KiB limit).

Each block expands a complete detailed subtree with brief surrounding context when available. In "match n2 hit n9" the object is n2 and the text source is n9. Nested matches appear on their own lines. Unknown means the requested state could not be established.

Up to five independent blocks share 32 KiB, with matches allocated first. Compare matches with total and check truncated. Narrow by target or ref on truncation or inspection_too_large. On content_unavailable, a fresh observation cannot reconstruct the old screen.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^O",
      "description": "Full retained observation O, including historical observations. Omit both ref and target for the whole tree. Reads stored details without refreshing the UI or granting input."
    },
    "ref": {
      "type": "string",
      "pattern": "^n[1-9][0-9]*$",
      "maxLength": 64,
      "description": "Expand one detailed subtree by ref on this O. Omit target and state when using ref."
    },` + queryProperties + `
  },
  "required": ["reference"],
  "additionalProperties": false,
  "not": {"required": ["ref", "target"]},
  "if": {"required": ["state"]},
  "then": {"required": ["target"]}
}`),
		readOnly: true,
	},
	{
		name: "keepalive",
		description: `Set the active session's deadline before a long pause or user interaction if time is short. To check readiness alone use status({}). With an active-session O or P, duration_minutes sets 5–120 minutes from now (default 30) and can shorten the current lease.

Ordinary accepted work and qualifying reads already renew to at least 20 minutes. The O input window remains about 15 minutes. Refresh after user interaction or input expiry. An ended session cannot be revived. On reference_has_no_session check status.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Full O or P of the active session. Renewing the session does not extend the input lifetime of O."
    },
    "duration_minutes": {
      "type": "integer",
      "minimum": 5,
      "maximum": 120,
      "default": 30,
      "description": "New lease in minutes from now (default 30). Replaces the current deadline and may shorten it. Allow enough time for the expected pause."
    }
  },
  "required": [
    "reference"
  ],
  "additionalProperties": false
}`),
	},
	{
		name: "end",
		description: `Release control with a session O or P after protecting the user's work. If more automation is needed after user help, keep the session open.

In virtual mode check app list when ownership is unclear. Return borrowed tasks and any owned window that must stay editable. Verify drafts and confirm each handoff to the primary display. Cleanup can remove owned tasks without warning. A lookup window usually needs no handoff. In primary mode leave requested work in place.

On end_refused_borrowed the session stays active. Use the listed task_ids and a fresh ready O for each handoff, then retry end. A retry_parameter grants no authority. Set allow_borrowed=true only for authorized removal of all remaining borrowed tasks.

Acceptance revokes control immediately. Dispatched actions may still take effect. For pending cleanup check status on the end P only when needed. Unconfirmed cleanup can outlast the session.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Full O or P identifying the session to end. For a temporary handoff, keep the session active."
    },
    "allow_borrowed": {
      "type": "boolean",
      "default": false,
      "description": "Default false protects unreturned borrowed tasks. True allows cleanup to remove them. To preserve the work, return those tasks with app handoff first."
    }
  },
  "required": [
    "reference"
  ],
  "additionalProperties": false
}`),
	},
	{
		name: "app",
		description: `Find apps or manage tasks. Choose kind. Use these JSON examples with the real package and O.
{"kind":"find","query":["Mail","com.example.mail"]}
{"kind":"open","reference":"O1","target":{"app":"com.example.mail"}}

The signatures below show what to send (? marks optional fields). Omit unrelated fields. Even unused fields undergo type checks. An array query is accepted only for find. Primary mode supports only find, list and open.

Lookups preserve O. On a cache miss, find reads once admitted. The same timing applies to list.
- find(query?) searches names and packages without a session, reference or lease renewal. Omit query or use an empty string to request the full inventory. Spaces count. An array of 1–16 nonblank terms matches any term, keeping one result per package in inventory order. With truncated=true you have only a prefix. A missing app may still be installed.
- list(reference, scope?, app?) shows tasks and ownership. Use a ready O or active-session P. Admission renews the lease. scope defaults to session. Choose primary to locate work to borrow. Top-level app filters this list only.

Changes consume the ready O once claimed. Expect a fresh tree without an image. Check execution before recovering a failed capture. Except for open, choose exactly one of target.task_id (preferred) or target.app. Claim and handoff require one unique task.
- open(reference, target.app) launches or reuses a package. Check whether it is borrowed. Respect open_refused_primary_foreground.
- claim(reference, target) moves a primary task to the virtual display as borrowed, even if previously handed off.
- handoff(reference, target, restore_foreground?) returns a task to the primary display. Preserve borrowed tasks and owned windows with unfinished work. Foreground placement is best effort. Verify the move before end or asking the user to interact.
- close(reference, target, allow_borrowed?) removes matching virtual tasks. A package can match several. Check each result. Removing borrowed work needs explicit authorization.
- kill(reference, target, allow_stop_playback?) stops the entire package even by task_id. Every live task must be owned on this display. Only permit interruption of playback or a foreground service with explicit authorization.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "kind": {
      "type": "string",
      "enum": [
        "find",
        "list",
        "open",
        "claim",
        "handoff",
        "close",
        "kill"
      ],
      "description": "find searches installed apps. list shows live tasks. open launches or reuses a package. In virtual mode claim borrows, handoff returns, close removes tasks, and kill stops a package. Supply only the selected kind’s fields."
    },
    "query": {
      "anyOf": [
        {
          "type": "string",
          "maxLength": 256
        },
        {
          "type": "array",
          "minItems": 1,
          "maxItems": 16,
          "items": {
            "type": "string",
            "minLength": 1,
            "maxLength": 256
          }
        }
      ],
      "description": "For find, supply a case-insensitive literal substring of the app name or package, or 1–16 nonblank substrings (OR). Spaces are preserved. Omit or use an empty string to list available apps. Array query is rejected for other kinds. The app request must fit in 8 KiB."
    },
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Omit for find. Required for list (ready O or active-session P, no consumption). For open, claim, handoff, close, and kill, supply the current ready O, consumed once claimed."
    },
    "scope": {
      "type": "string",
      "enum": [
        "session",
        "primary"
      ],
      "default": "session",
      "description": "list only. session (default) lists tasks on the session display. primary lists the user’s main display, including potential claim targets."
    },
    "app": {
      "type": "string",
      "minLength": 1,
      "maxLength": 255,
      "pattern": "^[A-Za-z0-9_]+(\\.[A-Za-z0-9_]+)*$",
      "description": "list only. Exact package filter. For open and other mutations put the package in target.app."
    },
    "target": {
      "type": "object",
      "properties": {
        "task_id": {
          "type": "integer",
          "minimum": 1,
          "description": "For claim, handoff, close, or kill, select a task by ID from list or a task result. Omit app inside target. Even with a task ID, kill affects the whole package."
        },
        "app": {
          "type": "string",
          "minLength": 1,
          "maxLength": 255,
          "pattern": "^[A-Za-z0-9_]+(\\.[A-Za-z0-9_]+)*$",
          "description": "Exact package name. Required for open. For claim or handoff the package must identify a unique task. close may affect multiple tasks. Omit task_id."
        }
      },
      "additionalProperties": false,
      "description": "Required for open, claim, handoff, close, and kill. For open provide app only. Otherwise choose exactly one of task_id or app. Omit for find and list."
    },
    "restore_foreground": {
      "type": "boolean",
      "default": false,
      "description": "handoff only. True requests best-effort foreground placement on the primary display if no unrelated app is in front. Check the result before directing the user."
    },
    "allow_borrowed": {
      "type": "boolean",
      "default": false,
      "description": "close only. True explicitly allows removing borrowed tasks, including existing work. Leave false to protect them. To return a task use handoff."
    },
    "allow_stop_playback": {
      "type": "boolean",
      "default": false,
      "description": "kill only. True permits interrupting known playback or a foreground service during a package-wide stop. Leave false unless that interruption is intended."
    }
  },
  "required": [
    "kind"
  ],
  "additionalProperties": false
}`),
	},
	{
		name: "notify",
		description: `Queue one immediate, one-way phone message. If the user is following chat, ask there first. Alert once for a requested phone reminder, a needed action they might miss or a time-sensitive update. Respect channel preferences. Never request credentials.

Supply both title and message. No session is needed and no lease is renewed. saved=true with state=queued confirms queuing only. Delivery, reading, authorization and completion remain unconfirmed. Do not resend or poll status just because it is queued.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "title": {
      "type": "string",
      "minLength": 1,
      "maxLength": 128,
      "description": "A concise, non-blank heading shown in the phone notification, banner and message list. Avoid sensitive details and requests for credentials."
    },
    "message": {
      "type": "string",
      "minLength": 1,
      "maxLength": 4096,
      "description": "A concise, non-blank body for the phone control app. State what needs attention and any next step. Avoid sensitive details and requests for credentials. No delivery or read receipt."
    }
  },
  "required": [
    "title",
    "message"
  ],
  "additionalProperties": false
}`),
	},
	{
		name: "shell",
		description: `Run an authorized Android shell command for non-UI diagnostics or files with an active-session O or P. Use app for lifecycle and act for input. Never bypass them with am start, monkey, am force-stop, pm list, input or cmd clipboard.

Commands run outside a chroot with no automatic binding to the virtual display. Check display options and the display ID for display-specific diagnostics. root=true requires an available root context.

Set timeout_s for work exceeding the default 60 seconds. Check termination, exit_code and truncation independently. An executed command can time out or exit nonzero. For uncertain, shell_pending or device_busy follow recovery and verify effects before retrying. This call neither consumes nor publishes O. Use observe if the screen may have changed.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Full O or P of the active session. The command does not automatically target the session display."
    },
    "command": {
      "type": "string",
      "minLength": 1,
      "maxLength": 4096,
      "description": "Android shell command for authorized diagnostics or files. No NUL bytes. Use app for lifecycle operations and act for UI input."
    },
    "root": {
      "type": "boolean",
      "default": false,
      "description": "Request root execution only when required. The current execution context must already support root."
    },
    "timeout_s": {
      "type": "integer",
      "minimum": 1,
      "maximum": 900,
      "default": 60,
      "description": "Supervised execution budget in seconds (default 60). Increase for long commands. Inspect termination, exit_code and truncation even when executed."
    }
  },
  "required": [
    "reference",
    "command"
  ],
  "additionalProperties": false
}`),
	},
	{
		name: "diagnose",
		description: `Investigate recurring failures or queue delays after status leaves a question open. Use {} for a summary, timeline, error counts and schedule with up to 8 recent operations. Pass an O or P for one record (schedule with P). Only an explicit active-session reference renews the lease.

Check coverage and truncated. The schedule is trimmed first. The report excludes UI trees, raw logs, inputs, commands and output. On coverage=record_unavailable try status. Missing records cannot rule out execution. Change approach or seek user help if the blocker persists.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Optional full O or P for one record. Omit for a bounded summary of the active session or recent activity when idle. Only a reference to the current active session renews the lease."
    }
  },
  "required": [],
  "additionalProperties": false
}`),
		readOnly: true,
	},
	{
		name: "watch",
		description: `Sample a future sequence once admitted to the work slot. For the start of an action-triggered event attach watch to act. For final appearance alone skip watch and use snap, or wait_for with image=true if still loading.

Choose fps and frames to cover the moment. The planned span is (frames - 1) / fps seconds. Check frame numbers, offsets and dropped frames. Several samples can show one event. Earlier moments cannot be recovered.

Supply an active-session O or P. Admission renews the lease and leaves O unchanged. This call reads no tree. Replay and status(P) omit the image.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Full O or P of the active session. Sampling starts once admitted to the work slot. For the start of an action-triggered event, attach watch to act."
    },
    "fps": {
      "type": "number",
      "enum": [
        0.5,
        1,
        2
      ],
      "default": 1,
      "description": "Sampling rate in frames per second (default 1). A higher rate covers less time for the same frame count."
    },
    "frames": {
      "type": "integer",
      "minimum": 2,
      "maximum": 12,
      "default": 6,
      "description": "Number of requested frames (default 6). Planned span in seconds is (frames - 1) / fps. Check actual offsets and dropped frames."
    }
  },
  "required": [
    "reference"
  ],
  "additionalProperties": false
}`),
		watch: true,
	},
}
