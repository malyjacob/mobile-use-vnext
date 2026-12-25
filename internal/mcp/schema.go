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
const callerGuide = `# 1. Operating model

You control an Android device through a stateful session. Each UI observation is a snapshot of the device, not a live view.

Work toward the user's goal by repeating this decision process:
- Read the latest available evidence.
- Decide what action or additional information is actually needed.
- Choose a tool and request the evidence you expect to need afterward.
- Check the result before continuing.

There is no mandatory sequence of tools. Many calls already return enough information for the next decision. Avoid unnecessary observations, screenshots, waits, and repeated actions.

Distinguish three questions throughout the task:
- Was the action executed?
- What does the UI show now?
- Has the user's goal actually been achieved?

These can have different answers. Verify important outcomes using relevant evidence, especially before repeating an action that may have side effects.


# 2. Sessions & displays

Call start({}) to open a 30-minute session, or continue an existing active session. Use status({}) when session state is unclear. Do not call start when can_start=false.

Check the session mode:
- virtual: You operate a separate display. A fresh blank/black screen (fg=none) is normal. Use app(find) (one term or an array of OR terms) and app(open) to launch an app, or app(list, scope="primary") and app(claim) to borrow an existing task from the user's primary display.
- primary: You operate the user's primary display directly. The user may also interact with it. App management is limited to find, list, and open.

Track task IDs and ownership from app results. A successful claim makes the task borrowed, even if you originally opened it and handed it to the user. An open can also return borrowed. Preserve borrowed work by default. An owned virtual task can also hold work the user needs. Session cleanup can remove it.

Session lifetime:
- Accepted device work and qualifying read-only calls with an explicit active-session O/P extend the remaining lease to at least 20 minutes.
- app(find), notify, status({}), diagnose({}), and time spent thinking do not renew the lease.
- Before a long pause, extended reasoning, or waiting for the user, proactively call keepalive(reference, duration_minutes=30..60) when needed.
- keepalive sets a new deadline from now (5–120 minutes) and can shorten an existing lease. It does not extend an observation's input window.


# 3. References & inputs

Keep track of two kinds of references:

O... = observation
- Found on the obs line. Identifies a particular UI snapshot.
- Only the current ready O authorizes act and mutating app operations.
- A ready O has an input window of approximately 15 minutes and can be consumed only once.
- When a new O is published, use that O for subsequent input. Do not reuse an older O for another action.
- A retained historical O can still be inspected even when it no longer authorizes input.

P... = operation
- Found in op=... or session.origin.
- Identifies an operation and can also locate its associated session.
- Use status(P) to check an operation's recorded outcome.
- A P does not authorize UI input.

Use an active-session O or P where accepted by observe, wait_for, snap, watch, keepalive, shell, end, status, and diagnose. app(list) accepts a ready O or active-session P.

Use the complete O... or P... value in the reference field. Node references such as n4 identify UI elements within an observation and are not observation IDs.

Send strict JSON. Omit unused optional fields, never send explicit null, and include only fields applicable to the selected operation.


# 4. Choosing the next action

Choose according to what you need to accomplish:

- Find, launch, switch, borrow, return, close, or stop applications: app.
- Interact with the UI: act. Prefer a node ref over coordinates when the operation supports it.
- Read additional details from an existing observation: inspect, preferably narrowed by ref or target.
- Obtain a fresh UI tree without performing an action: observe.
- For a known condition after an action, include wait_for in act. For a change already in progress, call standalone wait_for.
- Examine the current screen visually: snap for a single frame, watch for a sequence.
- Check session or operation state: status.
- Investigate recurring errors or session problems: diagnose.
- Extend the session before a pause: keepalive.
- Alert the user on the phone: notify.
- Run authorized system-level diagnostics or file operations: shell.

Reserve shell for tasks that genuinely require it. Use app for application management and act for UI input. Never bypass them with am start, monkey, am force-stop, pm list, or input commands. Shell commands are not automatically scoped to the virtual display.

Only one ordinary device work runs at a time. app(find) (on cache miss), app(list), snap, and watch wait in a bounded FIFO (6 items, 45s each) behind active work; other device calls return device_busy immediately.

Before making another observation call, check the result you already have:
- start, act, mutating app operations, and wait_for normally provide a fresh observation. If it still shows loading, use standalone wait_for without repeating the action.
- inspect reads stored observation details without capturing a new screen.
- snap and watch capture current visual evidence without replacing the ready O.

For text entry, decide whether submission is intended before acting. act(text) auto-focuses and replaces the field without submitting by default (auto_submit=false). Pass auto_submit=true when you want to submit after writing (optionally with submit_ref for a submit button, which requires auto_submit=true), or submit separately after reviewing the draft. Do not submit a second time after a successful automatic submission. If the user wants to continue editing, verify the contents and keep the editor available through handback.


# 5. Finding a target and waiting for change

If you already have a clear ref on the current ready O, use it directly. For details, inspect({"reference":"O1","ref":"n2"}) reads that O, including a node seen only in its detailed tree. Omit ref for the whole detailed tree.

You can give inspect and wait_for the same target. For example, inspect({"reference":"O1","target":{"text":"Download","role":"button","action":"tap"}}) finds compact buttons with their own tap action and a matching label, value or hint. Text matches a substring of any single displayed segment by default. Use match="exact" for a whole segment or match="regex" for RE2. A label displayed on a card belongs to that compact object. Resource names, hidden text and truncated suffixes are outside this search.

Inspect expands complete detailed subtrees. In "match n2 hit n9", n2 is the object and n9 supplied the text. An indented line ending in "| match ..." is another match in that subtree. Use the object appropriate to the user's goal. A text source alone does not establish where to tap.

Use a plain act to explore an unfamiliar page. If you know what to look for, put wait_for alongside operation. For example, act({"reference":"O1","operation":{"type":"tap","target":{"ref":"n6"}},"wait_for":{"target":{"role":"input","action":"text"},"until":"unique"}}) waits for a single editable field after the action is confirmed. The nested timeout_s defaults to 5 seconds. Standalone wait_for requires both reference and timeout_s. The timeout covers waiting only. Allow additional time for the action and final capture.

Both forms check fresh compact trees and return on the first match by default. A match may predate the action. Neither form follows a ref across observations.
- Given a new O2, wait_for({"reference":"O2","target":{"text":"Ready"},"timeout_s":5}) waits for any matching object (until="exists").
- until="absent" requires a readable tree with no matches and no unresolved candidates. Absence covers the compact tree only.
- until="unique" requires exactly one target before checking state. For example, two switches with the same name still prevent uniqueness when only one is off.
- Optional state filters the targets for inspect and both forms of wait_for. For instance, state={"checked":false} requires a known off state. Unknown is distinct from false. Waiting for an enabled button to be absent can succeed if the button disappears.
- stable=true requires three consecutive equal content summaries. Only the last sample must meet any target condition. Stability alone cannot prove visual stillness or task success.
- Without target or stability, wait_for delays for timeout_s and captures once (trigger=elapsed). In act, wait_for={} delays five seconds. Omit it for a plain action.

Check outcome for execution and wait.trigger for why waiting ended. A successful act can omit outcome=executed in text. Only a target wait with a published O has wait.condition. It describes that frame alone. Even trigger=timeout can return condition=met if stability was still pending. Check the page before proceeding. Never repeat an action solely because the wait timed out. The matches and unknown lists refer to that O, even for an empty delta. For multiple requirements, wait for one and check all on that same observation.


# 6. Choosing visual evidence

UI trees and images provide different evidence. Choose based on the information needed for your next decision.

Use the UI tree alone when it already answers the question, such as reading labels, locating controls, checking form values, or confirming a textual result.

Use a screenshot when the answer depends on visual appearance, such as colors, icons, layout, images, canvas content, or a screen poorly represented by the UI tree.

If only the final appearance matters, skip watch even when the action starts an animation. For a known completion signal, use act with wait_for and top-level image=true. Check for completion in the returned tree. Tree stability alone cannot prove an animation has finished.

Use a burst only when the answer depends on a fleeting event or changes over time, such as which item appeared first. Choose a frame rate and count that sample the relevant moments. The planned span is (frames - 1) / fps seconds. Read the numbered frames in time order using their reported offsets. Several frames can show the same event. Check for gaps and dropped frames before drawing conclusions.

Plan visual evidence before calling a tool:

If you already expect to need visual evidence:
- act(image=true): capture a screenshot with the post-action observation.
- act(watch={fps,frames}): begin burst capture at action confirmation, before the final UI tree. Useful when the beginning of a transition matters. Omit wait_for and image=true.
- wait_for(image=true): capture a screenshot with the final observation after waiting.
- observe(image=true): obtain a fresh UI tree and screenshot together.

If the need becomes apparent afterward:
- snap(reference) captures one live frame once admitted without replacing O. Use O or P alone for the full screen.
- watch(reference,...) captures a sequence once admitted without replacing O. Earlier frames cannot be recovered.

For a closer look, choose either node or region. Substitute actual references and coordinates. Nodes and rectangles require O.
- snap({"reference":"O1","node":"n2"}) shows what is now at the node's original position. A ref from inspect on that O works too. The crop may include folded content.
- snap({"reference":"O1","node":"n2","strict":true}) checks identity and position once. On success it captures the original area, even if the node moved slightly. Only node accepts strict.
- snap({"reference":"O1","region":[120,360,960,1080]}) uses [left,top,right,bottom] in O.screen pixels. Right and bottom are exclusive.
- snap({"reference":"P1","region":"middle"}) captures one of three overlapping full-width bands. Use top, middle or bottom with O or P.

After target_changed or stale_screen, refresh the observation and locate the target again. For a cropped image, scale JPEG pixel centers to the width and height of image.crop, add its left and top offsets and round down. Without a crop, use the full screen. Do not rotate again. Input still requires a ready O for the same screen.

Keep image=false by default. Do not attach images to every action or use bursts for ordinary static checks. If the existing evidence is sufficient, continue without another capture.

Answer for the moments the user asked about. A later still can clarify the current state but cannot fill a gap in an earlier sequence. Once the requested evidence is complete, stop capturing. If a moment is missing, report the uncertainty. Never repeat an executed action just to recover its image or burst.


# 7. Working with the user

The user can participate in the task. Consider involving them whenever their input, judgment, authorization, or direct interaction would resolve a blocker more reliably.

Choose the appropriate form of assistance:

Ask in conversation when:
- The user's preference or decision is needed.
- Essential information is missing.
- The intended action or authorization is unclear.

Ask the user to interact with the device when:
- A login, protected password field, CAPTCHA, biometric check, or personal confirmation requires them.
- A device interaction cannot be completed reliably through the available tools.
- Continued automated attempts would risk unwanted actions or repeatedly encounter the same obstacle.

For direct user interaction in virtual mode:
- Arrange help in the order that fits the situation. You can ask first. For the user to act, move the relevant task to the primary display with app(handoff, restore_foreground=true). Check the result before saying the window is available. Extend the lease beforehand if needed.
- Explain what to do and how to signal completion. Give the user time to act. A virtual-display observation cannot show their progress on the primary display. Leave the task there until the user confirms completion or you have reliable evidence.
- If more automation is needed, claim the task and read the returned observation. When finished, hand the borrowed task back. If the user can finish on the primary display, leave it there.

In primary mode the user can interact directly. Skip handoff and claim. Refresh the observation after their interaction before continuing.

Choose how to reach the user:
- If they are following the conversation, ask here, even when they need to act on the phone. A handoff alone is no reason to send a second prompt.
- If they may be away and need to act, proactively send one concise notify with the next step. Also use it for a requested phone alert or a time-sensitive update they could miss in chat.
- Respect the user's channel preference. Skip routine status and completion alerts. Avoid unnecessary sensitive details. If circumstances change, reassess whether another message adds useful information.

notify works without a session. Success means saved and queued. Delivery, reading, authorization and completion remain unconfirmed. Do not resend just because the message is pending.

When blocked, reassess the situation before retrying. A different tool, better evidence, or a small amount of user assistance may resolve the problem. Do not keep repeating an ineffective approach without new information.


# 8. Reading UI observations

The obs line identifies the observation and its context:
- fg=<package#task> identifies the foreground application and task.
- screen=WxH@<display_id> identifies the screen dimensions and display.

Reading nodes:
- n<ref> identifies a node. Use it as the target ref where supported.
- An omitted role defaults to text when the first item after the ref is a quoted string, otherwise to view.
- Only root and scroll show bounds l,t,r,b.
- @ matches the nearest ancestor with bounds. - means unknown geometry.
- button, input, and scroll imply tap, text, and swipe respectively.
- !tap, !text, and !swipe indicate missing capabilities.
- tap_confidence grades a node's own tap. On every row with tap, omission means native (reported clickable). declared means the app advertises a click. inferred means the layout suggests a tap. Nodes without tap have no grade. All three can receive bubbled taps.
- Use inspect(ref="n<ref>") or inspect(target={"text":"..."}) on the same O for detailed bounds, ambiguous positions, or truncated text.

Reading tree v8 updates:
- Read each delta independently against the full O named by base. Never stack deltas. Keep full=false by default. If that full is missing, request observe(full=true). Use the latest ready O for input.
- Each row under updates replaces all own fields of an existing node using full-node defaults. Omitted selected means false and omitted enabled means true. Keep its children unless a children block changes them.
- A children block gives the final ordered list. [] clears it. Ordinary rows there define new nodes. Use refs to reuse existing nodes, even under a new parent. @ can only refer to an ancestor within the same definition.
- rest inserts the remaining original children in order, excluding direct refs anywhere in this list. rest - n12 n13 also excludes n12 and n13. Without rest, keep only the listed children. Read all blocks together before deciding which nodes disappeared.
- An empty delta matches its named full. Check end tree and end result before acting.
- A card and its child can be separate targets. The title does not explain an unlabeled child. Resource names may be omitted. Check the target with inspect on that O.

Read changes after act:
- tree_change describes accessibility content: unchanged (both trees match input O), detail_only (only compact tree matches), matched_base (screen returned to an earlier named full baseline, not unchanged from the last O). The screen may still look different.
- visual_change compares samples around eligible low-tree-change actions (omitted for normal tree changes, write-only text, matched_base, or displays with no rendered frame): unchanged (no significant difference), minor and major (extent of change), unknown (unreliable comparison), or omitted (no comparison).
- Scroll effect=observed or effect=not_observed describes detected content movement. A missing effect means the tree could not determine it.

Playback and animations can change the screen independently. Neither change signal proves success or failure. Never repeat an action based only on these signals. Use snap if your next decision needs visual detail you lack. If expected content is missing or loading, use wait_for with a meaningful readiness condition. A sparse or stable tree alone cannot establish readiness.


# 9. Verifying results & recovering

Read execution outcome, observation status, and task progress separately.

- executed: The action was executed. Check its effect when relevant. A failed post-action observation does not undo the action.
- not_executed: The action was not dispatched. Correct the cause before retrying. Pre-claim rejections leave O usable, but other failures may consume it.
- uncertain: Execution could not be confirmed. Check the operation and current UI before deciding whether another action is safe.
- partial: A compound operation completed only in part. Check which stages succeeded and continue from there.

For act(text), confirmation holds only at verification time. The app may later change the text. Write-only calls omit text_input. Auto-submit calls report text_input.write and text_input.submit. Check text_focus_conflict (another focused editor), text_readback_mismatch (different content at stage=verify with expected_len and actual_len) and text_readback_unavailable (no usable readback). An accepted write alone stays outcome=executed with a readback warning. With auto_submit=true, a readback failure or an unconfirmed submit context yields outcome=partial with write=executed submit=not_executed. No submit was sent. Use the new ready O if delivered or follow recovery. A dispatched focus tap ending in focus_unconfirmed may also return a fresh ready O with recovery omitted.

A suspected_decorated_prefix mismatch means the readback equals the pre-write hint display followed by the requested text. That prefix may be real content. An overwrite can still report length_changed. Never strip a prefix or blindly rewrite or resubmit. For a search, check the full visible query and destination on the latest O. Use snap with strict=true on the input if the error lacks an image. Tap only a missing, authorized Search action. Keep drafts unsent. For consequential submissions, require independent confirmation of content and destination.

Follow recovery entry=... ref=... using the supplied reference. If the reference is a placeholder O or P, substitute an appropriate current observation or active-session operation reference.

Common recovery choices:
- A new usable O is returned: examine it before requesting another observation.
- The previous O was consumed or expired: obtain a fresh observation before further input.
- An operation is uncertain: usually check status(P), or follow an explicit recovery entry=observe.
- device_busy: check error.details.reason (queue_full or queue_timeout for queued reads) and blocking_operation_id when present, and let current work finish. Queued reads report operation_state=running and phase=queued in status(P).
- Repeated unexplained failures: use diagnose and reconsider your approach.
- The session ended or control was revoked: stop using its references for further device work.

Avoid restarting sessions, repeating submissions, or escalating to destructive operations simply to clear an error. A suggested retry flag explains how an operation can proceed; first consider whether its consequences are appropriate for the user's goal.

Before calling end, ask what the user still needs after the session.
- In virtual mode, return borrowed tasks by default. Also hand off any owned window the user needs to keep editing, such as a draft or an unsubmitted form. Verify the contents before moving it and check that app(handoff) succeeded before ending. If the move is uncertain, check the task location with app(list). Avoid ending while required work is still at risk.
- An owned window used only to look up an answer normally needs no handoff. In primary mode, leave requested work in place.
- Once the work is complete and any necessary windows are safe, call end.

On end_refused_borrowed the session is still active. Return the listed tasks using the latest ready O for each move, then retry end. A retry_parameter only describes an available option. Use allow_borrowed=true only if the user authorized removal of all affected borrowed tasks.

Report the verified result in the user's requested format. If they asked for only a value or sequence, give just that result, without labels, frame-by-frame commentary or a recap of tool calls. If the evidence is insufficient, state what remains uncertain instead of guessing.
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
          "description": "Nonblank text or pattern. Test each displayed label, value and hint independently, including labels promoted onto this object. Excludes resource names and hidden text."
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
      "description": "Only with target. All supplied states must be known and equal. Any contrary state rules out a match. Unresolved candidates are reported as unknown.",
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
		description: `Open a new 30-minute session with {}. Continue an existing active session using its references. If unsure, check status({}) first. When can_start=false, check the blocking_code before trying to start.

Read mode, origin P, and the initial full observation O. Use the ready O for one act or app change. The origin P can locate the session for observe or end.
- virtual uses a separate display. A blank screen (fg=none) is normal. Use app find if you need the package, then open it. To continue existing work, use app list with scope="primary" and claim the task.
- primary shares the user's screen. App operations are limited to find, list, and open.

If creation succeeded but the first tree failed, check session state and follow recovery. For an active session use observe with its P instead of starting again. Before end, return borrowed windows and preserve any live work the user needs.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {},
  "required": [],
  "additionalProperties": false
}`),
	},
	{
		name: "status",
		description: `Check session readiness, input authorization, or a recorded operation. Choose the request that answers your question and substitute the actual full ID.

- {} checks can_start and any blocking_code. Check session state before reusing a returned session, which may already have ended.
- {"reference":"O1"} checks observation_state and input_state. Only a current ready O with effective input authorizes an action.
- {"reference":"P1"} checks operation progress, outcome, recovery, or cleanup. Queued read-only calls report operation_state=running and phase=queued. A finished operation may still have an uncertain outcome. An unknown P does not prove the action was never dispatched.

This read preserves O. Only an explicit reference to the active session renews its lease. For a current tree or image use observe or snap. For recurring errors use diagnose.`,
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
		description: `Capture a fresh UI tree without acting, for example after user interaction, an expired input window, or a failed post-action capture. Pass an active-session O or P. A new ready O replaces the old one.

Check the result of start, act, app changes, or wait_for first. Reuse a sufficient observation. For details of that same snapshot use inspect. For just a current screenshot use snap.

Set image=true when you need both the new tree and its appearance. wait_ms delays this one capture. For a condition or stability use wait_for. Apply each delta to its named full base, never to another delta. Keep full=false unless the base is missing from context. A P reference forces a full tree.`,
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
		description: `Capture one screenshot for a visual question the tree leaves open, such as a color or icon. Even visual_change=unchanged can miss fine details. Skip the capture if you already have the evidence you need. A retained O or P from the active session selects the display. Even with an older reference, the image shows the screen once admitted to the work slot.

Omit node and region for the full screen. With O, choose a node at its original position or a rectangle in original screen pixels. With O or P, choose a vertical band. A node may include folded content. strict=true checks identity and position once before capture and can reject a changed target. It never follows movement.

If you already plan to call act, wait_for, or observe and need the resulting appearance, set image=true on that call. On act it can accompany wait_for. Use watch only when the sequence or a fleeting event matters.

If device work is active, snap waits in the read-only FIFO (6 items, 45s; queue_full/queue_timeout returns device_busy). Renews the lease on admission (not while queued) and leaves O unchanged. Map JPEG coordinates through image.crop (full screen if absent) before acting. If the UI has changed, refresh the tree. Replay and status(P) omit the image.`,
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
      "description": "Node ref from the referenced O. Excludes region."
    },
    "strict": {
      "type": "boolean",
      "description": "Only with node. Verify against one live tree before capture. Defaults to false."
    },
    "region": {
      "description": "Full-width 40% band with overlap, or [left,top,right,bottom) in O screen pixels. Excludes node.",
      "oneOf": [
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
		description: `Wait without performing an action, for example when the latest page is still loading. This standalone call requires an active-session O or P and timeout_s (1–40 seconds, at least 2 with stable=true). Final verification may take up to 35 additional seconds. For a known condition after a planned action, include wait_for in act. Never repeat an action just to wait.

Use the same target and optional state as inspect. Each sample checks the compact tree, and the first sample can already satisfy the condition. For example, {"reference":"O1","target":{"text":"Sync","role":"switch"},"state":{"checked":false},"until":"unique","timeout_s":5} waits for exactly one named switch, checked off. Two named switches prevent uniqueness even if only one is off. A target describes the current frame and does not follow an earlier ref.

stable=true requires three consecutive equal content summaries. Only the current sample must also satisfy the target condition. A sparse or stable tree alone cannot establish readiness. Without target or stability, wait the specified duration and capture once (trigger=elapsed).

Read trigger for the exit reason and condition for the final frame (met, unmet or unknown). A timeout can still publish a new ready O with condition=met. For a readable frame, matches lists up to 20 refs satisfying target and state. Unknown lists up to 20 refs whose state could not be established. Read total, target_total and unknown_total for full counts when present. Refs belong to the new O, even for an empty delta. If you need "Loading" gone and "Ready" present, wait for one and check both on that same O.

A P reference forces a full tree. Set image=true if you also need the final appearance. For a final visual result after an animation, wait for a completion signal if needed and skip watch.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Full O or P of the active session. Use the new O if published, including on timeout."
    },` + waitProperties + `,
    "timeout_s": {
      "type": "integer",
      "minimum": 1,
      "maximum": 40,
      "description": "Required wait budget in seconds. Minimum 2 when stable=true. Final verification may add up to 35 seconds. Without target or stability, delay this long then capture once."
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
		description: `Perform one UI action with the current ready O as reference. Once claimed, O is consumed even if the action is not executed or its outcome is uncertain. Use the new ready O when returned. Choose one operation.type and omit unrelated fields and nulls.

Prefer ref targets; coordinates are a visual fallback. Warnings describe planning degradation, not action success. Their refs belong to the request observation, not the returned observation. No warning does not prove touch delivery; check the post-action state.

The returned tree usually suffices. tree_change describes accessibility content. visual_change compares samples around the action and can reflect unrelated motion. Neither proves success or failure. Never repeat an action based only on these signals.

Use plain act to explore an unfamiliar page. If you know what should appear, include wait_for alongside operation. For example, wait_for={"target":{"text":"Search","role":"input","action":"text"},"until":"unique"} waits for one editable Search field. Waiting starts only after confirmed execution. By default the first matching page ends the wait. timeout_s defaults to 5 seconds for waiting alone. Allow additional time for the action and final capture.

Check outcome for execution and wait.trigger for why waiting ended. Only target waits with a published observation include wait.condition. A timeout can still return a matching page, and a match may predate the action. Check the returned page. If still loading, use standalone wait_for without repeating the action.

For a single screenshot, add image=true alongside operation, including when you use wait_for. If only the final result of an animation matters, omit watch and verify completion.

Choose top-level watch={fps,frames} only when you need the timing, order or a fleeting detail from the start. Sampling begins at action confirmation before the final tree. Omit wait_for and image=true when using watch. Match numbered frames to the requested moments using their offsets. Later snap or watch calls capture only what happens from then on.

Prefer node refs where supported. In compact trees button, input, and scroll imply tap, text, and swipe respectively. A ! prefix marks a missing capability on that node.
- A declared or inferred tap can miss. Choose the intended control and check the result before retrying, especially for submissions. A grade describes the evidence for tap only.
- tap and long_press can resolve a passive label to a related interactive target with the default bubble behavior. On no_safe_point, no_safe_trajectory, or blocking_refs (even a scroll container or non-button), clear the overlay, scroll into view, or inspect rather than blindly tapping coordinates through the blocker.
- text focuses the field and replaces its contents without submitting by default (auto_submit=false). Pass auto_submit=true to submit after an independent full-text check (omit submit_ref for one ENTER, or pass submit_ref to tap a button with no fallback to ENTER; submit_ref requires auto_submit=true). Do not submit again after a successful automatic submission. For work the user will edit, preserve the window before end.
- Use scroll to reveal content ("down" reveals lower content). Use swipe for an exact finger path or duration. A missing scroll effect means movement is unknown.
- Use key for navigation, editing, and shortcuts. HOME, APP_SWITCH, and META shortcuts require primary mode.
- Use double_tap at one screen position or pinch for two-finger expansion or contraction. Use screen pixels from O.

Check execution separately from the tree, image, and act_watch status. If only capture failed, recover the evidence without repeating the action.
- A pre-claim rejection leaves O usable. Verify any suggested target against the user's goal. Use inspect for ambiguity. After target_changed, reassess using the returned O or obtain a fresh one.
- Text confirmation holds only at verification time. Write-only calls omit text_input. Auto-submit reports text_input.write and text_input.submit. Check text_focus_conflict, text_readback_mismatch and text_readback_unavailable. Accepted writes with a readback warning stay executed for write-only calls. With auto-submit they return partial without sending ENTER or tapping submit. Use the fresh ready O when delivered, including after a dispatched tap with focus_unconfirmed, or follow recovery.
- A suspected_decorated_prefix warning cannot confirm the actual text. Never strip a prefix or retry blindly. An overwrite may show length_changed. For a search, verify the full query and destination with image=true or a strict input snap before a separate authorized tap.
- For partial or uncertain text input, check text_input.write and text_input.submit plus the current field or receipt. Complete a missing submission only when requested and known not to have occurred.
- For uncertain effects follow recovery and check status(P) or current UI evidence before retrying. For protected input or a personal check, involve the user via app handoff in virtual mode or directly in primary mode.`,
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
              "description": "Prefer {ref} for a known editable field; otherwise use {x,y}. No separate focus tap needed. Involve the user for protected input.",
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
              "description": "False by default (write only, suitable for drafts, clearing, and multi-field forms). Set true to allow one submission after rechecking the full text and submit context. Required whenever submit_ref is supplied.",
              "default": false
            },
            "submit_ref": {
              "type": "string",
              "minLength": 1,
              "maxLength": 64,
              "pattern": "^(enter_key|n[1-9][0-9]*)$",
              "description": "Only allowed when auto_submit=true (rejected otherwise). Omit for enter_key (one ENTER) or give a button ref such as n8 to tap instead. No fallback to ENTER."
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
      "description": "Choose exactly one action by type and send only its fields. Put wait_for, image or watch alongside operation. Omit unused fields and nulls."
    },
    "wait_for": {
      "type": "object",
      "description": "After confirmed execution, wait for a condition on the resulting page. The first match ends the wait by default. Without a target, use stable=true for stable content or timeout_s alone to delay and capture once. An empty object {} delays five seconds. Omit this member for a plain action. Keep reference and image at the top level. Mutually exclusive with watch.",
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
      "description": "Optional burst after action confirmation, before the final tree. Use for motion whose start matters. Mutually exclusive with wait_for or image=true."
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
		description: `Expand an existing observation O without a new capture. Use this for truncated labels, full bounds, or an ambiguous target. A retained O may still be readable after its input rights expire. Reading it preserves O and cannot restore those rights.

Use ref for a known node in this O, including a ref seen only in detailed output. Or use target with optional state to find objects in the compact tree, just as in wait_for. For example, {"reference":"O1","target":{"text":"Download","match":"exact"}} matches any entire displayed segment. Omit both ref and target only if you need the whole detailed tree (up to 128 KiB).

Each block expands a complete detailed subtree, with short parent and nearby passive text context when available. "match n2 hit n9" identifies object n2 and text source n9. Nested matches appear on their own node lines. Unknown means the requested state could not be established. Up to five independent blocks share 32 KiB, with matches first in allocation. Compare matches with total and check truncated. Use ref for a specific omitted object.

Narrow the lookup on inspection_too_large or truncated results. On content_unavailable, observe can give you the current UI of an active session, but the old screen cannot be reconstructed. A successful read renews the lease only for the current active session.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^O",
      "description": "Full retained observation O, including historical observations. Reads stored details without refreshing the UI or granting input."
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
		description: `Reset the active session's lease using its O or P. Before a long pause or handoff, choose duration_minutes to cover the expected wait if the remaining time is short. The new deadline runs from now (default 30 minutes) and can shorten the lease.

Accepted work and qualifying reads with an explicit active-session reference already renew to at least 20 minutes. Skip routine renewals between steps. Thinking, notify, app find, status({}), and diagnose({}) do not renew.

The O input window stays about 15 minutes. Refresh with observe after user interaction or input expiry. On reference_has_no_session check status. An ended or expired session cannot be revived.`,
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
		description: `Release control with a session O or P once the work is complete and any required windows are safe. In virtual mode, cleanup can remove owned tasks without a borrowed-task warning. For a draft or form that must remain editable, verify the contents and confirm app handoff to the primary display before ending, even for an owned task. An owned lookup window normally needs no handoff. In primary mode leave the work in place.

If you need to resume after the user's help, keep the session active and use app handoff in virtual mode when they need the window.

Preserve borrowed tasks by default, including any you claimed after user assistance. If ownership is unclear, check app list. Return each borrowed task with app handoff using its task_id and the latest ready O, then call end without allow_borrowed.

On end_refused_borrowed the session stays active. Return the remaining tasks identified by task_ids, then retry end. The suggested retry_parameter grants no permission. Set allow_borrowed=true only if the user authorized removal of all remaining borrowed tasks.

Acceptance revokes control immediately. Already dispatched actions may still take effect. If cleanup is pending, follow recovery with status when confirmation matters. Avoid endless polling on unconfirmed cleanup.`,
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
		description: `Use app for application discovery, switching, and task management. Send one JSON object with kind and the relevant fields. In the signatures below, ? marks an optional field. Primary mode supports only find, list, and open.

Lookups leave O unchanged. A cache-miss find or list waits in the read-only FIFO (6 items, 45s; queue_full/queue_timeout returns device_busy) if device work is active.
- find(query?) searches app names and packages. For multiple terms, use {"kind":"find","query":["Mail","Email","com.example.mail"]}. Any term can match. Array results include each package once in inventory order. If truncated=true, only a prefix was returned, so an omitted app may still be installed. Requires no session and does not renew a lease.
- list(reference, scope?, app?) shows live tasks and ownership. Use a ready O or active-session P. Admission renews the lease. scope="session" is the default. Use "primary" to locate a task to borrow. Top-level app filters this list only.

Changes require a ready O as reference and consume it once claimed. Expect a fresh tree of the session display without an image. If capture fails, check execution before retrying.
- open(reference, target.app) launches or reuses a package. For example, {"kind":"open","reference":"O1","target":{"app":"com.example.app"}}. Substitute the real O and package. On open_refused_primary_foreground, respect the user's current activity.
- claim(reference, target) moves a primary task to your virtual display as borrowed, even after a previous handoff. Return it with handoff before ending unless the user authorized its removal.
- handoff(reference, target, restore_foreground?) moves a task to the primary display for personal interaction or to preserve work before end. Include owned windows with drafts or forms the user needs to keep editing. Verify the move before end. Foreground placement is best effort even with restore_foreground=true.
- close(reference, target, allow_borrowed?) removes matching virtual-display tasks. Prefer task_id for one window. A package can match several. Check per-task results before retrying.
- kill(reference, target, allow_stop_playback?) force-stops the entire package even when selected by task_id. All live tasks must be owned on this display, with none elsewhere.

For changes other than open, supply exactly one of target.task_id or target.app. A package must identify a unique task for claim or handoff. A retry_parameter offers a choice. Use allow_borrowed only for authorized removal of affected borrowed tasks, or allow_stop_playback only when interrupting playback or a foreground service is acceptable.

For assistance, explain the next step in chat if the user is present. If they may miss it, alert the phone with notify. A successful handoff confirms only the move. Virtual observations cannot track work on the primary display. Wait for confirmation or reliable evidence of completion and reclaim only if work remains. In primary mode ask directly and refresh with observe.`,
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
      "description": "find only. Case-insensitive literal substring of the app name or package, or 1–16 nonblank substrings (OR). Spaces are preserved. Omit or use an empty string to list available apps. The app request must fit in 8 KiB."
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
		description: `Queue a one-way message now in the phone control app. Send text alone, without a session or reference. This does not renew a lease or schedule a future alert.

Send a requested phone alert. Proactively alert once if the user may be away and needs to act, or could miss a time-sensitive update. State what needs attention and the next step. Avoid unnecessary sensitive details.

If the user is following chat, ask there, including after handoff. Skip duplicate prompts and routine progress or completion alerts. Respect any channel preference.

saved=true with state=pending confirms queuing only. Do not resend solely because it is pending. Delivery and reading are unconfirmed. For a decision or approval, wait for the user's reply. For a device step, wait for confirmation or check reliable evidence of completion.`,
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "text": {
      "type": "string",
      "minLength": 1,
      "maxLength": 4096,
      "description": "A concise message for the phone control app. State what needs attention and any next step. Queued immediately, without a delivery or read receipt. Do not resend solely because it is pending."
    }
  },
  "required": [
    "text"
  ],
  "additionalProperties": false
}`),
	},
	{
		name: "shell",
		description: `Run an authorized Android shell command for diagnostics, properties, or file operations using an active-session O or P. Use app for discovery and lifecycle, act for UI input, and act key for clipboard shortcuts. Do not bypass them with am start, monkey, am force-stop, pm list, input, or cmd clipboard.

The command runs outside a chroot and is not automatically bound to your virtual display. For a display-specific diagnostic, check the command's display option and the display ID in screen=WxH@id. root=true requires an available root execution context.

Set timeout_s for commands that may exceed the default 60 seconds. Check termination, exit_code, and output truncation. An executed command may time out or exit nonzero. On uncertain, shell_pending, or device_busy, follow recovery or check the blocking operation. Verify effects before retrying.

This call neither consumes nor publishes O. If the screen may have changed, use observe before acting.`,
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
      "description": "Supervised execution budget in seconds (default 60). Increase for long commands. Check termination and exit_code even when executed."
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
		description: `Investigate recurring errors, queueing, or session failures when status alone is insufficient. Use {} for summary, timeline, error counts for the current session (or recent activity when idle), and schedule (up to 8 recent scheduled operations). Pass an O or P to focus on one record (with schedule for P). Only an explicit reference to the active session renews the lease.

Check coverage and truncated (schedule trims first under the size limit). This bounded report excludes UI trees, raw logs, inputs, commands, and output. On coverage=record_unavailable try status. Missing records leave the outcome unresolved.

Use the findings to change the next attempt. If direct user interaction can resolve the blocker, ask for help and consider app handoff in virtual mode.`,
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
		description: `Capture a short sequence once admitted to the work slot when motion, timing, order or a fleeting detail matters. An active-session O or P selects the session. Earlier frames cannot be recovered. To catch the start of an action-triggered event, attach watch alongside operation in act.

For the final appearance alone, skip watch even if the screen animates. If you know the completion signal before acting, use act with wait_for and top-level image=true. Afterward use snap if ready or standalone wait_for with image=true if still loading.

Choose fps and frames for the event. The planned span is (frames - 1) / fps seconds. Higher fps gives finer timing but covers less time for the same frame count. Use offsets and frame numbers to identify what happened at the requested times. Allow for dropped frames and multiple samples of one event. A later capture cannot fill an earlier gap. Once covered, report the requested result in the user's format and skip extra captures.

If device work is active, watch waits in the read-only FIFO (6 items, 45s; queue_full/queue_timeout returns device_busy) and begins sampling only on admission. Renews the lease on admission (not while queued) and leaves O unchanged. It captures no tree. Replay and status(P) omit the image.`,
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
