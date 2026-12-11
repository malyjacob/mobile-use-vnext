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

// callerGuide is the concise caller-oriented quick reference published as the
// MCP server instructions. It establishes the global mental model, cross-tool
// selection rules, shared syntax, and recovery boundaries without repeating
// per-tool parameter details or internal implementation rules.
const callerGuide = "Session & virtual display model:\n" +
	"- Call start({}) to open a 30-min session (or reuse an active one; call status({}) only if state is unclear; never call start when can_start=false).\n" +
	"- A new virtual session starts on a blank/black screen (fg=none). That is normal, not a fault—next call app(find) + app(open) to launch an app, or app(list, scope=\"primary\") + app(claim) to borrow a primary-display task.\n" +
	"- Lease: accepted device work and a read-only call that passes an explicit O/P for the active session (status, inspect, diagnose, snap, watch, app list) extend the lease to >=20 min; app find, notify, status({}), diagnose({}) and thinking pauses do not. An idle session expires after its lease. Before long reasoning, multi-step read-only checks, or waiting on the user, call keepalive(reference, duration_minutes=30..60) (5-120 min, overwrites deadline).\n" +
	"- Call end when finished. Return borrowed tasks with app(handoff) first or pass allow_borrowed=true.\n\n" +
	"Tool map & best practices:\n" +
	"- Core loop: start -> app -> act -> wait_for -> end. Support tools: observe, snap, watch, inspect, keepalive, notify, shell, status, diagnose.\n" +
	"- Strict boundaries: always use app to find/open/switch/close/kill apps and act for UI input. Never use shell to run am start, monkey, am force-stop, pm list, or input to bypass app/act.\n" +
	"- Prefer {ref} (e.g. \"n4\") over {x,y} in act for automatic bubbling, safe targeting, and revalidation recovery.\n" +
	"- Images on demand: leave image=false by default (UI trees suffice for most screens). Set image=true on act or wait_for only when you already expect to need visual confirmation of the next screen (do not enable on every act). For a static check after an action (or on hint=snap), call read-only snap(O). For motion/video/animations, use watch; right after an action, act(watch={fps,frames}) samples before the tree.\n" +
	"- Waiting & observations: use wait_for to wait for text or stability instead of polling with observe. Keep full=false by default (deltas are complete and the server falls back to full automatically); pass full=true only once if a base full tree was dropped from context. act, mutating app calls, and wait_for already return a new O—skip redundant observe calls.\n" +
	"- Local inspection: pass node=\"n<ref>\" or query=\"...\" to inspect (for truncated=true text or full bounds); avoid dumping the whole tree with no filter.\n" +
	"- Human-in-the-loop escape: on login, protected=true passwords, CAPTCHA/anti-bot checks, biometrics, or payment confirmations, do not brute-force. In virtual mode: keepalive -> app(handoff, restore_foreground=true) -> notify (or tell the user) -> app(claim) back once done. (In primary mode, skip handoff.)\n\n" +
	"References, strict JSON & trees:\n" +
	"- Strict JSON: omit unused optional fields—never send explicit null or fields belonging to another act operation.type.\n" +
	"- O... (from the obs line) identifies a UI snapshot (~15 min input window). Pass a ready O to act or mutating app kinds; pass any retained O to inspect.\n" +
	"- P... identifies an operation (op=... or session.origin). Pass an active session O or P to observe, snap, watch, wait_for, keepalive, shell, end, app(list), or status/diagnose.\n" +
	"- Nodes: n<ref> is the target ref; omitted role defaults to text when starting with a quote or view otherwise. root/scroll show bounds l,t,r,b; others show center x,y; @ matches nearest ancestor geometry; - is unknown.\n" +
	"- Actions: button/input/scroll imply tap/text/swipe; !tap/!text/!swipe means that capability is missing and cannot be forced.\n" +
	"- Deltas (~ set, + add, - remove, children, = replace): each delta applies independently to the full tree named by base (never stack deltas). base=_72 is display shorthand only—pass a full O... in requests. Call observe(full=true) only if a base tree is missing.\n" +
	"- Cues: obs carries fg=<pkg#task> and screen=WxH@<display_id>. hint=snap -> call snap with that O (read-only screenshot check, does not consume O). hint=wait_for -> wait with wait_for. change=matched_base -> screen changed to match a prior baseline (not a no-op). scroll reports effect=observed or effect=not_observed when the tree shows content movement or none; no effect line means the tree cannot tell—decide from the tree change or hint=snap.\n\n" +
	"Recovery:\n" +
	"- Follow recovery entry=... ref=... with the exact ID given (replace literal O or P with your current O or active session P).\n" +
	"- not_executed means nothing was dispatched (pre-claim act rejections keep O valid). uncertain usually calls for status(P), except when act(text) returns partial or uncertain with recovery entry=observe: use any new O returned, or call observe with the active session P to check the field—do not blindly resend or end/restart. On device_busy, check blocking_operation_id first."

// serverInstructions is the single source both the SDK server options and the
// discovery checks read.
const serverInstructions = callerGuide

// ServerInstructions returns the deterministic server instructions published by
// server/discover and the compatibility initialize handshake. It is a pure
// source accessor: probes and tests compare live discovery against it instead of
// duplicating the text.
func ServerInstructions() string {
	return serverInstructions
}

// toolCatalog is the complete public tool surface. Order is stable for tests
// and for clients that display tools in registration order.
var toolCatalog = []toolDefinition{
	{
		name:        "start",
		description: "Open a 30-min session with {} (or reuse an active one) and return the initial UI tree, screen size, and observation ID O... (in obs) for act/app calls. A fresh virtual session normally starts on a blank/black screen (fg=none)—this is normal, not a fault; launch an app next with app(find) + app(open) or borrow a primary-display task via app(list, scope=\"primary\") + app(claim). Replaying the same request does not reset the 30-min lease. Apply subsequent delta trees independently to the full tree named by base. Call end when finished.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {},
  "required": [],
  "additionalProperties": false
}`),
	},
	{
		name:        "status",
		description: "Read-only live state check (no device I/O, does not consume O). Pass {} to check start readiness (can_start) without renewing any lease; an explicit O... or P... that still belongs to the active session also renews that session lease. Use diagnose instead when troubleshooting repeated failures.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Optional O... or P... to check; omit for start readiness."
    }
  },
  "required": [],
  "additionalProperties": false
}`),
		readOnly: true,
	},
	{
		name:        "observe",
		description: "Capture a fresh UI observation O... for the active session (reference accepts active O or P). Use only when you need a fresh tree without acting—act, mutating app calls, and wait_for already return a new O. Keep full=false by default: deltas are complete and fall back to full automatically; set full=true only once if a delta base tree is missing from context. wait_ms only delays this single capture; use wait_for to wait for UI content or stability and snap for a screenshot without replacing O.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active session O... or P...."
    },
    "full": {
      "type": "boolean",
      "default": false,
      "description": "Default false (delta is complete); set true only if the base full tree is missing from context."
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach a screenshot (default false; enable only when visual check is needed)."
    },
    "wait_ms": {
      "type": "integer",
      "minimum": 0,
      "maximum": 10000,
      "default": 0,
      "description": "Single pre-capture delay in ms (use wait_for to wait for UI changes)."
    }
  },
  "required": ["reference"],
  "additionalProperties": false
}`),
	},
	{
		name:        "snap",
		description: "Take a read-only screenshot for post-hoc static verification (use on hint=snap, sparse/unchanged trees, or visual confirmation). Pass an active session O or P. Does not read the UI tree, consume O or publish a new O; the reference renews the active session lease. Prefer act(image=true) when you already expect to need a post-action screenshot, and watch for motion/animations. Replaying P or calling status(P) omits the image.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active session O... or P...."
    }
  },
  "required": ["reference"],
  "additionalProperties": false
}`),
		snap: true,
	},
	{
		name:        "wait_for",
		description: "Wait server-side for the UI tree of an active session (O/P) to match a condition or settle—use this instead of polling with observe. timeout_s is 1-40s (min 2s if stable=true; final verification may add up to ~35s). query (appears) or absent_query (disappears) matches text case-insensitively and triggers if either holds; query_mode=regex treats both as RE2 patterns (per-field search; no lookaround/backreferences). stable=true requires 3 consecutive content-steady frames (combined with queries when both are given). Keep full=false by default. Succeeds whenever a new O is published, including trigger=timeout.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active session O or P."
    },
    "query": {
      "type": "string",
      "minLength": 1,
      "maxLength": 256,
      "description": "Non-blank text or RE2 pattern to wait for; must differ from absent_query."
    },
    "absent_query": {
      "type": "string",
      "minLength": 1,
      "maxLength": 256,
      "description": "Non-blank text or RE2 pattern to wait to disappear."
    },
    "query_mode": {
      "type": "string",
      "enum": ["literal", "regex"],
      "default": "literal",
      "description": "Match mode for query/absent_query. regex uses RE2 (case-insensitive by default, per-field, no lookaround/backreferences; zero-width and oversized programs are rejected)."
    },
    "timeout_s": {
      "type": "integer",
      "minimum": 1,
      "maximum": 40
    },
    "stable": {
      "type": "boolean",
      "default": false
    },
    "full": {
      "type": "boolean",
      "default": false,
      "description": "Default false; set true only if the delta base full tree is missing from context."
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach a screenshot on the final frame (default false; enable only when visual check is needed)."
    }
  },
  "required": ["reference", "timeout_s"],
  "additionalProperties": false
}`),
	},
	{
		name: "act",
		description: "Execute one UI action on the current ready O and return a new O. Prefer {ref} over {x,y}. Leave image=false by default and do not enable on every act (use snap for post-hoc checks). Pre-claim rejections do not consume O; once claimed, O is consumed.\n" +
			"Post-action burst: watch={fps,frames} samples right after the action, before the post-action tree (numbered contact sheet + final tree; act_watch=complete/failed/not_started; not with image=true).\n" +
			"Tree cues: button/input/scroll imply tap/text/swipe; !action means missing capability; @ inherits parent geometry; change=matched_base=back to a prior baseline.\n" +
			"Operation branches (branch fields only; never send null):\n" +
			"- tap / long_press: target ({ref} or {x,y}); {ref} defaults to bubble=true (nearby clickable ancestor/overlay), bubble=false hits only the target. Omit bubble for {x,y} (overlaps fail with ambiguous_point).\n" +
			"- text: target + text (auto-focuses, no prior tap). Defaults auto_submit=true, submit_ref=\"enter_key\" (writes full text, submits once—do not send a separate ENTER); auto_submit=false for drafts/multi-line/clearing (text=\"\"), submit_ref=\"n<ref>\" taps a submit button (no ENTER fallback).\n" +
			"- scroll: container + direction (optional amount; no duration_ms); direction is content/viewport (down reveals lower content). Non-scroll container.ref auto-resolves (axis_mismatch if none). Result effect=observed or effect=not_observed; no effect line means undecidable—use hint=snap.\n" +
			"- swipe: from/to (optional duration_ms). key: fixed enum (HOME/APP_SWITCH require primary mode). modifiers: key-only CTRL/ALT/SHIFT/META; META requires primary mode; HOME/APP_SWITCH accept none.\n" +
			"- double_tap / pinch: target {x,y} only, in O.screen pixels. double_tap taps the same pixel twice (no direction/amount). pinch holds a fixed midpoint with direction=expand|contract and optional amount=small|normal (default normal).\n" +
			"Recovery:\n" +
			"- Pre-claim rejections (invalid_target/ambiguous_point, outcome=not_executed): O stays valid—retry the same O with the first executable=true candidate, target_center {x,y}, or inspect(reference=same O, node=ref).\n" +
			"- target_changed: O was consumed; retry with the newly returned O.\n" +
			"- text partial (text_submit_not_executed) or uncertain: write/focus may have run—use any new O or observe(active session P) to verify instead of resending.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^O",
      "description": "Current ready O (not consumed on pre-claim rejections)."
    },
    "operation": {
      "type": "object",
      "properties": {
        "type": {
          "type": "string",
          "enum": ["tap", "long_press", "text", "swipe", "scroll", "key", "double_tap", "pinch"]
        },
        "target": {
          "oneOf": [
            {
              "type": "object",
              "properties": {
                "ref": {"type": "string", "minLength": 1, "maxLength": 64, "description": "Node ref, e.g. n4."}
              },
              "required": ["ref"],
              "additionalProperties": false
            },
            {
              "type": "object",
              "properties": {
                "x": {"type": "integer", "minimum": 0},
                "y": {"type": "integer", "minimum": 0}
              },
              "required": ["x", "y"],
              "additionalProperties": false
            }
          ]
        },
        "bubble": {
          "type": "boolean",
          "description": "tap/long_press ref only: true (default); omit for {x,y}."
        },
        "auto_submit": {
          "type": "boolean",
          "description": "text only: true (default) submits; false writes only."
        },
        "submit_ref": {
          "type": "string",
          "minLength": 1,
          "maxLength": 64,
          "pattern": "^(enter_key|n[1-9][0-9]*)$",
          "description": "text, auto_submit=true: \"enter_key\" (default) or \"n<ref>\"."
        },
        "container": {
          "description": "Target container (refs auto-resolve; axis_mismatch if none).",
          "oneOf": [
            {
              "type": "object",
              "properties": {
                "ref": {"type": "string", "minLength": 1, "maxLength": 64, "description": "Node ref, e.g. n4."}
              },
              "required": ["ref"],
              "additionalProperties": false
            },
            {
              "type": "object",
              "properties": {
                "x": {"type": "integer", "minimum": 0},
                "y": {"type": "integer", "minimum": 0}
              },
              "required": ["x", "y"],
              "additionalProperties": false
            }
          ]
        },
        "direction": {
          "type": "string",
          "enum": ["up", "down", "left", "right", "expand", "contract"],
          "description": "scroll: content/viewport direction; pinch: expand|contract contact-gap change."
        },
        "amount": {
          "type": "string",
          "enum": ["step", "half", "page", "full", "small", "normal"],
          "description": "scroll: step (~15%), half (~30%), page (~60%, default), full (~85%); pinch: small|normal (default normal)."
        },
        "from": {
          "type": "object",
          "properties": {
            "x": {"type": "integer", "minimum": 0},
            "y": {"type": "integer", "minimum": 0}
          },
          "required": ["x", "y"],
          "additionalProperties": false
        },
        "to": {
          "type": "object",
          "properties": {
            "x": {"type": "integer", "minimum": 0},
            "y": {"type": "integer", "minimum": 0}
          },
          "required": ["x", "y"],
          "additionalProperties": false,
          "description": "End point (must differ from from)."
        },
        "duration_ms": {
          "type": "integer",
          "minimum": 50,
          "maximum": 2000,
          "description": "swipe only: duration in ms (default 300)."
        },
        "key": {
          "type": "string",
          "enum": ["BACK", "ENTER", "DEL", "TAB", "ESCAPE",
                   "DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT", "DPAD_CENTER",
                   "FORWARD_DEL", "MOVE_HOME", "MOVE_END", "PAGE_UP", "PAGE_DOWN",
                   "SPACE", "MENU", "SEARCH", "COPY", "CUT", "PASTE", "HOME", "APP_SWITCH",
                   "A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L", "M",
                   "N", "O", "P", "Q", "R", "S", "T", "U", "V", "W", "X", "Y", "Z",
                   "0", "1", "2", "3", "4", "5", "6", "7", "8", "9"]
        },
        "modifiers": {
          "type": "array",
          "items": {"type": "string", "enum": ["CTRL", "ALT", "SHIFT", "META"]},
          "minItems": 1,
          "maxItems": 4,
          "uniqueItems": true
        },
        "text": {
          "type": "string",
          "maxLength": 4096,
          "description": "Full text; \"\" clears the field (use auto_submit=false)."
        }
      },
      "required": ["type"],
      "additionalProperties": false,
      "allOf": [
        {
          "if": {"properties": {"type": {"const": "scroll"}}},
          "then": {
            "properties": {
              "direction": {"enum": ["up", "down", "left", "right"]},
              "amount": {"enum": ["step", "half", "page", "full"], "default": "page"}
            }
          }
        },
        {
          "if": {"properties": {"type": {"const": "pinch"}}},
          "then": {
            "required": ["target", "direction"],
            "properties": {
              "target": {"required": ["x", "y"], "not": {"required": ["ref"]}},
              "direction": {"enum": ["expand", "contract"]},
              "amount": {"enum": ["small", "normal"], "default": "normal"}
            }
          }
        },
        {
          "if": {"properties": {"type": {"const": "double_tap"}}},
          "then": {
            "required": ["target"],
            "properties": {
              "target": {"required": ["x", "y"], "not": {"required": ["ref"]}},
              "direction": false,
              "amount": false
            }
          }
        }
      ]
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach a post-action screenshot (default false; enable only when visual verification of the next screen is expected)."
    },
    "watch": {
      "type": "object",
      "properties": {
        "fps": {"type": "number", "enum": [0.5, 1, 2]},
        "frames": {"type": "integer", "minimum": 2, "maximum": 12}
      },
      "additionalProperties": false
    }
  },
  "required": ["reference", "operation"],
  "additionalProperties": false
}`),
	},
	{
		name:        "inspect",
		description: "Read-only local lookup of a retained historical O (no capture, does not consume O; a successful read renews the lease only when the O still belongs to the active session; often still readable after O expires). Always prefer narrowing with node=\"n<ref>\" or query=\"...\"—avoid calling without filters, which dumps the entire detailed tree (up to 128 KiB). Returns full bounds and untruncated text to expand truncated=true labels or diagnose rejected refs. node and query are mutually exclusive. On content_unavailable call observe; on inspection_too_large narrow via node or query.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^O",
      "description": "Retained O... to inspect."
    },
    "node": {
      "type": "string",
      "minLength": 1,
      "description": "Tree node ref to inspect with its subtree, e.g. \"n4\" (mutually exclusive with query)."
    },
    "query": {
      "type": "string",
      "minLength": 1,
      "maxLength": 256,
      "description": "Case-insensitive substring search across labels, values, hints, and resources (mutually exclusive with node)."
    }
  },
  "required": ["reference"],
  "additionalProperties": false,
  "not": {"required": ["node", "query"]}
}`),
		readOnly: true,
	},
	{
		name:        "keepalive",
		description: "Reset the active session lease to duration_minutes (5-120, default 30) from now using its O or P. Call proactively (e.g. duration_minutes=30..60) before long reasoning, multi-step read-only checks, or handoff/waiting on the user—accepted work and read-only calls with an explicit active O/P already extend it to >=20 min. Overwrites the deadline (may shorten it) and does not extend O's 15 min input window. Do not retry on session_ended/session_expired; call status on reference_has_no_session.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active session O... or P...."
    },
    "duration_minutes": {
      "type": "integer",
      "minimum": 5,
      "maximum": 120,
      "default": 30,
      "description": "New lease duration in minutes from now (5-120, default 30; overwrites current deadline)."
    }
  },
  "required": ["reference"],
  "additionalProperties": false
}`),
	},
	{
		name:        "end",
		description: "End the session identified by O or P. Revokes control immediately and starts cleanup (often pending at first; follow recovery to poll). By default a virtual session with unreturned borrowed windows is refused with end_refused_borrowed—handoff them first or pass allow_borrowed=true. Already-dispatched device commands are not guaranteed to be undone.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active session O... or P...."
    },
    "allow_borrowed": {
      "type": "boolean",
      "default": false,
      "description": "End even when borrowed tasks would be destroyed."
    }
  },
  "required": ["reference"],
  "additionalProperties": false
}`),
	},
	{
		name: "app",
		description: "Discover apps, list tasks, or manage app lifecycle—always use app instead of shell for finding, opening, switching, closing, or force-stopping apps.\n" +
			"Branch matrix (kind | required (plus kind) | optional | consumes ready O):\n" +
			"find | - | query | No (no session needed; no lease renewal)\n" +
			"list | reference (active O/P) | scope, app | No (renews the referenced active session lease)\n" +
			"open | reference, target.app | - | Yes\n" +
			"claim | reference, target | - | Yes\n" +
			"handoff | reference, target | restore_foreground | Yes\n" +
			"close | reference, target | allow_borrowed | Yes\n" +
			"kill | reference, target | allow_stop_playback | Yes\n" +
			"Primary-display sessions only allow find/list/open. For open, put the package in target.app (not top-level app, which only filters list). On a virtual session any non-control live window on the session display is managed; windows on the primary display stay shared. Use handoff (with restore_foreground=true + keepalive/notify) to move login, CAPTCHA, biometric, or payment screens to the user's primary display, then claim back once done. open refuses with open_refused_primary_foreground when the user is using the same app on the primary foreground. target takes either task_id or app (open takes app only; claim/handoff require unique app). kill force-stops the whole package: every live task of that package on the session display must be softly owned and none may exist on another display. On refusal with retry_parameter (allow_borrowed or allow_stop_playback), retry with that flag set to true.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "kind": {
      "type": "string",
      "enum": ["find", "list", "open", "claim", "handoff", "close", "kill"]
    },
    "query": {
      "type": "string",
      "maxLength": 256,
      "description": "Substring filter on app name or package (omit to list all)."
    },
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]"
    },
    "scope": {
      "type": "string",
      "enum": ["session", "primary"],
      "default": "session",
      "description": "session for session tasks; primary for main-display candidates."
    },
    "app": {
      "type": "string",
      "minLength": 1,
      "maxLength": 255,
      "pattern": "^[A-Za-z0-9_]+(\\.[A-Za-z0-9_]+)*$",
      "description": "Exact package filter for kind=list only (open requires target.app)."
    },
    "target": {
      "type": "object",
      "properties": {
        "task_id": {
          "type": "integer",
          "minimum": 1,
          "description": "Task ID."
        },
        "app": {
          "type": "string",
          "minLength": 1,
          "maxLength": 255,
          "pattern": "^[A-Za-z0-9_]+(\\.[A-Za-z0-9_]+)*$",
          "description": "Exact package name (must be unique for claim/handoff)."
        }
      },
      "additionalProperties": false
    },
    "restore_foreground": {
      "type": "boolean",
      "default": false,
      "description": "handoff only: best-effort bring the handed-off task to primary foreground if no unrelated app is in front."
    },
    "allow_borrowed": {
      "type": "boolean",
      "default": false,
      "description": "Allow closing borrowed tasks."
    },
    "allow_stop_playback": {
      "type": "boolean",
      "default": false,
      "description": "Allow force-stopping known playback or foreground service."
    }
  },
  "required": ["kind"],
  "additionalProperties": false
}`),
	},
	{
		name:        "notify",
		description: "Queue a one-way message to the phone control app (no session or reference needed). Use to alert the user after app(handoff) (e.g. login, CAPTCHA, or manual confirmation on the primary display) or report key progress. Success means saved and queued only—display and read status are not reported; do not resend when pending.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "text": {
      "type": "string",
      "minLength": 1,
      "maxLength": 4096,
      "description": "Message text to deliver to the phone control app."
    }
  },
  "required": ["text"],
  "additionalProperties": false
}`),
	},
	{
		name:        "shell",
		description: "Run a managed Android shell command (non-chroot) for the active session (O/P) for diagnostics, files, or properties (no cmd clipboard; use act key). Do NOT use shell to bypass app or act (never run am start, monkey, am force-stop, pm list, or routine input commands). Does not consume or publish O. timeout_s is the supervised budget in seconds (1-900, default 60); set it for long commands. Commands are NOT bound to the virtual display (default to display 0; any explicit display-targeted command requires -d <display_id> from obs screen=@<id> and verification via observe). Non-zero exit codes still count as completed. On uncertain or shell_pending/device_busy, back off briefly and observe.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active session O... or P...."
    },
    "command": {
      "type": "string",
      "minLength": 1,
      "maxLength": 4096,
      "description": "Shell command (no NUL bytes)."
    },
    "root": {
      "type": "boolean",
      "default": false
    },
    "timeout_s": {
      "type": "integer",
      "minimum": 1,
      "maximum": 900,
      "default": 60
    }
  },
  "required": ["reference", "command"],
  "additionalProperties": false
}`),
	},
	{
		name:        "diagnose",
		description: "Read-only bounded failure diagnostics (never alters state or returns trees, logs, inputs, commands, or output). Use when troubleshooting repeated errors or session failures—use status for routine checks. Pass O/P to inspect that record (an explicit O/P that still belongs to the active session renews its lease), or {} for the current active session's error_counts and timeline (or recent records when idle; no renewal). If coverage=record_unavailable, use status instead.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Optional O... or P...; omit for current active session summary."
    }
  },
  "required": [],
  "additionalProperties": false
}`),
		readOnly: true,
	},
	{
		name:        "watch",
		description: "Read-only burst capture (video, animations, countdowns, loading): 2-12 frames at 0.5, 1, or 2 fps as one numbered contact sheet. Use an active session O or P. No tree read or O consumption/publication; the reference renews the active session lease. Defaults: 1 fps, 6 frames. Use snap for a single static frame; for motion right after an action prefer act(watch={fps,frames}). Replay/status(P) omits the image.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active session O... or P...."
    },
    "fps": {
      "type": "number",
      "enum": [0.5, 1, 2],
      "default": 1,
      "description": "Frames per second."
    },
    "frames": {
      "type": "integer",
      "minimum": 2,
      "maximum": 12,
      "default": 6
    }
  },
  "required": ["reference"],
  "additionalProperties": false
}`),
		watch: true,
	},
}
