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
// MCP server instructions. It covers workflow, O/P references, non-obvious tree
// notations, and cross-tool recovery without repeating encoder/decoder rules or
// self-explanatory output field names.
const callerGuide = "Workflow: Call start({}) to open a 5-min session (or reuse an active one; call status({}) only if state is unclear; never call start when can_start=false). Device work extends the lease to >=2 min; read-only calls (status, inspect, diagnose, snap, watch, app find/list) do not. Call end when finished.\n\n" +
	"References:\n" +
	"- O... (from the obs line) identifies a UI snapshot (~60s input window). Pass a ready O to act or mutating app kinds; pass any retained O to inspect.\n" +
	"- P... identifies an operation (op=... or session.origin). Pass an active session O or P to observe, snap, watch, wait_for, keepalive, shell, end, app(list), or status/diagnose.\n\n" +
	"Reading trees and obs cues:\n" +
	"- Nodes: n<ref> is the target ref. root/scroll show bounds l,t,r,b; others show center x,y; @ matches nearest ancestor geometry; - is unknown.\n" +
	"- Actions: button/input/scroll imply tap/text/swipe; !tap/!text/!swipe means that capability is missing and cannot be forced.\n" +
	"- Deltas: each delta applies independently to the full tree named by base (never stack deltas). base=_72 is display shorthand only—pass a full O... in requests. Call observe(full=true) if a base tree is missing.\n" +
	"- Cues: hint=snap -> call snap with that O (read-only screenshot check, does not consume O). hint=wait_for -> wait with wait_for. change=matched_base -> screen changed to match a prior baseline (not a no-op). scroll reports effect=observed or effect=not_observed when the tree shows content movement or none; no effect line means the tree cannot tell—decide from the tree change or hint=snap.\n\n" +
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
		description: "Start a session with {}. Returns the initial UI tree, screen size, and observation ID O... (in obs) for act/app calls. Replaying the same request does not reset the 5-min lease. Subsequent delta trees apply independently to the full tree named by base.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {},
  "required": [],
  "additionalProperties": false
}`),
	},
	{
		name:        "status",
		description: "Read-only check (no device I/O, no lease renewal, does not consume O). Pass {} to check start readiness (can_start), O... to check snapshot usability, or P... to check operation progress, result summary, or cleanup.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]"
    }
  },
  "required": [],
  "additionalProperties": false
}`),
		readOnly: true,
	},
	{
		name:        "observe",
		description: "Capture a fresh UI observation O... for the active session (reference accepts active O or P). Use full=true if a delta base is missing. wait_ms only delays this single capture; use wait_for to wait for UI content or stability.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]"
    },
    "full": {
      "type": "boolean",
      "default": false
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach a screenshot."
    },
    "wait_ms": {
      "type": "integer",
      "minimum": 0,
      "maximum": 10000,
      "default": 0
    }
  },
  "required": ["reference"],
  "additionalProperties": false
}`),
	},
	{
		name:        "snap",
		description: "Take a read-only screenshot (use when obs shows hint=snap). Pass an active session O or P. Does not read the UI tree, consume O, publish a new O, or renew the lease. Replaying P or calling status(P) omits the image.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]"
    }
  },
  "required": ["reference"],
  "additionalProperties": false
}`),
		snap: true,
	},
	{
		name:        "wait_for",
		description: "Wait for the UI tree of an active session (O/P) to match a condition or settle. timeout is 1-40s (min 2s if stable=true; final verification may add up to ~35s). query (appears) or absent_query (disappears) matches text case-insensitively and triggers if either holds; stable=true requires 3 consecutive content-steady frames (combined with queries when both are given). Succeeds whenever a new O is published, including trigger=timeout.",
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
      "description": "Non-blank text to wait for; must differ from absent_query."
    },
    "absent_query": {
      "type": "string",
      "minLength": 1,
      "maxLength": 256,
      "description": "Non-blank text to wait to disappear."
    },
    "timeout": {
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
      "description": "Force a full tree instead of delta."
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach a screenshot on the final frame."
    }
  },
  "required": ["reference", "timeout"],
  "additionalProperties": false
}`),
	},
	{
		name: "act",
		description: "Execute one UI action on the current ready O (reference). Pre-claim rejections do not consume O; once claimed, O is consumed.\n" +
			"Tree cues: button/input/scroll imply tap/text/swipe; !action means missing capability; @ inherits parent geometry; change=matched_base means the screen changed back to a prior baseline.\n" +
			"Operation branches (pass only fields for operation.type):\n" +
			"- tap / long_press: target ({ref} or {x,y}). For {ref}, bubble=true (default) tries a nearby clickable ancestor/overlay when the target lacks the action; bubble=false hits only the target. Omit bubble for {x,y} (overlapping targets fail with ambiguous_point).\n" +
			"- text: target + text (auto-focuses; no prior tap needed, works without tap capability). Defaults to auto_submit=true, submit_ref=\"enter_key\" (writes full text and submits once—do not send a separate ENTER). Set auto_submit=false for drafts/multi-line/clearing; set submit_ref=\"n<ref>\" to tap a submit button (no ENTER fallback if that tap fails).\n" +
			"- scroll: container + direction (optional amount; no duration_ms). Non-scroll or nested container.ref auto-resolves to a compatible scrollable container (axis_mismatch if none). Tree swipe only indicates capability; use scroll for controlled scrolling. Result text carries effect=observed or effect=not_observed when the tree shows content movement or none; no effect line means undecidable—combine the tree change with hint=snap.\n" +
			"- swipe: from/to (optional duration_ms). key: allowed key enum (HOME/APP_SWITCH require primary mode).\n" +
			"Recovery:\n" +
			"- Pre-claim rejections (outcome=not_executed: invalid_target, unsupported_node_action, ambiguous_point, no_safe_point, no_safe_trajectory, text_target_uncertain): O stays valid—retry with the same O using the first executable=true entry in candidates, target_center {x,y} (omit bubble) if given, or inspect(reference=same O, node=ref).\n" +
			"- target_changed: O was consumed; retry with the newly returned O.\n" +
			"- text returning partial (text_submit_not_executed) or uncertain: write or focus may have run—use any new O returned, or follow recovery to observe(active session P) and verify the field instead of resending.",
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
          "enum": ["tap", "long_press", "text", "swipe", "scroll", "key"]
        },
        "target": {
          "oneOf": [
            {
              "type": "object",
              "properties": {
                "ref": {"type": "string", "minLength": 1, "maxLength": 64}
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
          "description": "Ref tap/long_press only: true (default) allows nearby clickable resolution; omit for {x,y}."
        },
        "auto_submit": {
          "type": "boolean",
          "description": "text only: true (default) submits after writing; false writes only."
        },
        "submit_ref": {
          "type": "string",
          "minLength": 1,
          "maxLength": 64,
          "pattern": "^(enter_key|n[1-9][0-9]*)$",
          "description": "text with auto_submit=true only: \"enter_key\" (default) or \"n<ref>\"."
        },
        "container": {
          "description": "Target container (non-scroll refs auto-resolve to a compatible scrollable container).",
          "oneOf": [
            {
              "type": "object",
              "properties": {
                "ref": {"type": "string", "minLength": 1, "maxLength": 64}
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
          "enum": ["up", "down", "left", "right"],
          "description": "Viewport scroll direction."
        },
        "amount": {
          "type": "string",
          "enum": ["step", "half", "page", "full"],
          "default": "page",
          "description": "Scroll distance: step (~15%), half (~30%), page (~60%, default), full (~85%)."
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
          "enum": ["BACK", "ENTER", "DEL", "TAB", "ESCAPE", "DPAD_UP", "DPAD_DOWN", "HOME", "APP_SWITCH"]
        },
        "text": {
          "type": "string",
          "maxLength": 4096,
          "description": "Full text to write (\"\" clears the field)."
        }
      },
      "required": ["type"],
      "additionalProperties": false
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach a post-action screenshot."
    }
  },
  "required": ["reference", "operation"],
  "additionalProperties": false
}`),
	},
	{
		name:        "inspect",
		description: "Read-only lookup of a retained historical O (no capture, no lease renewal; often still readable after O expires). Returns full bounds and untruncated text to expand truncated labels or diagnose rejected refs. node and query are mutually exclusive. On content_unavailable call observe; on inspection_too_large narrow via node or query.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^O"
    },
    "node": {
      "type": "string",
      "minLength": 1
    },
    "query": {
      "type": "string",
      "minLength": 1,
      "maxLength": 256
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
		description: "Reset the active session lease to duration_minutes (1-120, default 2) from now using its O or P. Overwrites the deadline (may shorten it) and does not extend O's 60s input window. Do not retry on session_ended/session_expired; call status on reference_has_no_session.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]"
    },
    "duration_minutes": {
      "type": "integer",
      "minimum": 1,
      "maximum": 120,
      "default": 2
    }
  },
  "required": ["reference"],
  "additionalProperties": false
}`),
	},
	{
		name:        "end",
		description: "End the session identified by O or P. Revokes control immediately and starts cleanup (often pending at first; follow recovery to poll). By default a virtual session with unreturned borrowed windows is refused with end_refused_borrowed (handoff them first or pass allow_borrowed=true). Already-dispatched device commands are not guaranteed to be undone.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]"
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
		description: "Discover apps, list tasks, or manage app lifecycle.\n" +
			"Branch matrix (kind | required (plus kind) | optional | consumes ready O):\n" +
			"find | - | query | No (no session needed)\n" +
			"list | reference (active O/P) | scope, app | No\n" +
			"open | reference, target.app | - | Yes\n" +
			"claim | reference, target | - | Yes\n" +
			"handoff | reference, target | restore_foreground | Yes\n" +
			"close | reference, target | allow_borrowed | Yes\n" +
			"kill | reference, target | allow_stop_playback | Yes\n" +
			"Primary-display sessions only allow find/list/open. On a virtual session any non-control live window on the session display is managed; windows on the primary display stay shared. open refuses with open_refused_primary_foreground when the user is using the same app on the primary foreground. target takes either task_id or app (open takes app only; claim/handoff require unique app). kill force-stops the whole package: every live task of that package on the session display must be softly owned and none may exist on another display. On refusal with retry_parameter (allow_borrowed or allow_stop_playback), retry with that flag set to true.",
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
      "description": "Filter by exact package name."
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
      "description": "Best-effort restore previous foreground app."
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
		description: "Queue a message to the control app (no session or reference needed). Success means saved and queued only—display and read status are not reported; do not resend when pending.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "text": {
      "type": "string",
      "minLength": 1,
      "maxLength": 4096
    }
  },
  "required": ["text"],
  "additionalProperties": false
}`),
	},
	{
		name:        "shell",
		description: "Run a managed Android shell command (non-chroot) for the active session (O/P). timeout is the supervised budget in seconds (1-900, default 60); set it for long commands. Commands are NOT bound to the virtual display: tools like input default to display 0, so pass -d <display_id> (from obs screen=@<id> or app list) and verify UI changes via observe. Non-zero exit codes still count as completed. On uncertain or shell_pending/device_busy, back off briefly and observe.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]"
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
    "timeout": {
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
		description: "Read-only bounded diagnostics (never alters state or returns trees, logs, inputs, commands, or output). Pass O/P to inspect that record, or {} for the current active session (or recent records when idle). If coverage=record_unavailable, use status instead.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]"
    }
  },
  "required": [],
  "additionalProperties": false
}`),
		readOnly: true,
	},
	{
		name:        "watch",
		description: "Read-only burst: 2-12 frames at 0.5, 1, or 2 fps. Use an active session O or P. Returns one numbered contact sheet. No tree read, O consumption/publication, or lease renewal. Defaults: 1 fps, 6 frames. Replay/status(P) omits the image.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]"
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
