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
const callerGuide = `# Decide from current evidence

Check what the latest result already proves, what the user authorized, and which windows must stay open. Reuse sufficient evidence directly. ` + "`" + `start` + "`" + `, ` + "`" + `app` + "`" + ` changes, ` + "`" + `act` + "`" + `, and ` + "`" + `wait_for` + "`" + ` return a fresh observation—read it first, even on error.

# Session, mode, and references

- Use ` + "`" + `status({})` + "`" + ` when readiness is unclear, ` + "`" + `start({})` + "`" + ` for a 30-minute session when ` + "`" + `can_start=true` + "`" + `, or continue an active session. If ` + "`" + `start` + "`" + ` opened a session without a first tree, call ` + "`" + `observe` + "`" + ` with its origin ` + "`" + `P` + "`" + `.
- **virtual**: blank screen (` + "`" + `fg=none` + "`" + `) is normal; use ` + "`" + `app(open)` + "`" + ` / ` + "`" + `app(find)` + "`" + `, or ` + "`" + `app(list, scope="primary")` + "`" + ` + ` + "`" + `app(claim)` + "`" + ` to borrow existing user work. Always check ` + "`" + `owned` + "`" + ` vs ` + "`" + `borrowed` + "`" + `.
- **primary**: shares the user's screen; ` + "`" + `app` + "`" + ` supports only ` + "`" + `find` + "`" + `, ` + "`" + `list` + "`" + `, and ` + "`" + `open` + "`" + `. Refresh with ` + "`" + `observe` + "`" + ` after user interaction.
- Use ` + "`" + `app` + "`" + ` for tasks and ` + "`" + `act` + "`" + ` for UI input—never bypass them with ` + "`" + `shell` + "`" + `. Send strict JSON, omit unused fields, and never send explicit ` + "`" + `null` + "`" + `.

Ref | Meaning | Input rights
--- | --- | ---
` + "`" + `O...` + "`" + ` (` + "`" + `obs` + "`" + ` line) | Snapshot of one display | Only the current ready ` + "`" + `O` + "`" + ` (~15 min) permits ` + "`" + `act` + "`" + ` or an ` + "`" + `app` + "`" + ` change; claimed ` + "`" + `O` + "`" + ` is consumed even on failure; static rejection preserves ` + "`" + `O` + "`" + `. Never reuse an older ` + "`" + `O` + "`" + ` once a new one arrives.
` + "`" + `P...` + "`" + ` (` + "`" + `op=` + "`" + ` / ` + "`" + `session.origin` + "`" + `) | Operation record for ` + "`" + `status(P)` + "`" + ` | Locates the session; never grants input.
` + "`" + `n<ref>` + "`" + ` (e.g. ` + "`" + `n4` + "`" + `) | Node inside one ` + "`" + `O` + "`" + ` | Valid only on that ` + "`" + `O` + "`" + `.

Accepted work and explicit active-session reads renew the lease to >=20 min (` + "`" + `status({})` + "`" + `, ` + "`" + `diagnose({})` + "`" + `, ` + "`" + `app(find)` + "`" + `, ` + "`" + `notify` + "`" + ` do not). One ordinary device op runs at a time; cache-miss ` + "`" + `app(find)` + "`" + `, ` + "`" + `app(list)` + "`" + `, ` + "`" + `snap` + "`" + `, and ` + "`" + `watch` + "`" + ` can queue in a bounded FIFO (6 items, 45s) and capture once admitted.

# Read the tree and pick evidence

Read ` + "`" + `fg=package#task` + "`" + ` and ` + "`" + `screen=WxH@display_id` + "`" + `; understand any new dialog or task before acting.
- **Compact tree**: omitted role implies ` + "`" + `text` + "`" + ` if quoted first, else ` + "`" + `view` + "`" + `. Only ` + "`" + `root` + "`" + ` and ` + "`" + `scroll` + "`" + ` show ` + "`" + `bounds` + "`" + ` (` + "`" + `l,t,r,b` + "`" + `); ` + "`" + `@` + "`" + ` inherits nearest bounded ancestor; ` + "`" + `-` + "`" + ` is unknown geometry. ` + "`" + `button` + "`" + `/` + "`" + `input` + "`" + `/` + "`" + `scroll` + "`" + ` imply ` + "`" + `tap` + "`" + `/` + "`" + `text` + "`" + `/` + "`" + `swipe` + "`" + `; ` + "`" + `!tap` + "`" + `/` + "`" + `!text` + "`" + `/` + "`" + `!swipe` + "`" + ` cancel them. Only ` + "`" + `tap` + "`" + ` nodes carry ` + "`" + `tap_confidence` + "`" + ` (omitted=` + "`" + `native` + "`" + `, ` + "`" + `declared` + "`" + `, ` + "`" + `inferred` + "`" + `).
- **Deltas (` + "`" + `tree v8 delta base=O1` + "`" + `)**: apply independently to the named full ` + "`" + `O` + "`" + `—never stack deltas. Keep ` + "`" + `full=false` + "`" + ` unless that full is missing (then ` + "`" + `observe(full=true)` + "`" + `). ` + "`" + `updates` + "`" + ` replaces own fields with full-node defaults (` + "`" + `enabled=true` + "`" + `, others ` + "`" + `false` + "`" + `); ` + "`" + `children <ref>` + "`" + ` sets final child order (` + "`" + `[]` + "`" + ` clears); ` + "`" + `refs` + "`" + ` reuses nodes; ` + "`" + `rest` + "`" + ` keeps unlisted original children excluding any ` + "`" + `refs` + "`" + ` or ` + "`" + `- n...` + "`" + `. Empty delta restores the named full. Check ` + "`" + `end tree` + "`" + ` and ` + "`" + `end result` + "`" + `.
- **Tools**: ready ` + "`" + `O` + "`" + ` target -> ` + "`" + `act` + "`" + `; stored detail on same ` + "`" + `O` + "`" + ` -> ` + "`" + `inspect` + "`" + `; live tree -> ` + "`" + `observe` + "`" + ` (or ` + "`" + `wait_for` + "`" + ` while changing); live still -> ` + "`" + `snap` + "`" + `. Keep ` + "`" + `image=false` + "`" + ` by default; use ` + "`" + `image=true` + "`" + `/` + "`" + `snap` + "`" + ` for final appearance, and ` + "`" + `act(watch={fps,frames})` + "`" + ` only for motion starting at action confirmation. Still JPEGs may be downscaled; scale JPEG ` + "`" + `(x,y)` + "`" + ` to ` + "`" + `O.screen` + "`" + ` pixels without rotating (use ` + "`" + `crop=[l,t,r,b]` + "`" + `, or full screen when absent).

# Act, verify, and recover

- Explore with plain ` + "`" + `act` + "`" + `; attach ` + "`" + `wait_for` + "`" + ` alongside ` + "`" + `operation` + "`" + ` only for a known signal (starts after confirmed execution, default 5s; first match may predate the action). ` + "`" + `inspect` + "`" + `, ` + "`" + `wait_for` + "`" + `, and ` + "`" + `act.wait_for` + "`" + ` share ` + "`" + `target` + "`" + `/` + "`" + `state` + "`" + ` on compact objects (` + "`" + `unknown` + "`" + ` != ` + "`" + `false` + "`" + `; ` + "`" + `unique` + "`" + ` counts targets before state; ` + "`" + `stable=true` + "`" + ` cannot prove readiness).
- Default ` + "`" + `text` + "`" + ` is write-only (` + "`" + `auto_submit=false` + "`" + `). Set ` + "`" + `auto_submit=true` + "`" + ` only for one authorized submission; never submit again after automatic success.
- Separate execution (` + "`" + `outcome` + "`" + `, omitted on ` + "`" + `ok` + "`" + `+` + "`" + `executed` + "`" + ` without ` + "`" + `state` + "`" + `), observation, ` + "`" + `wait` + "`" + `/` + "`" + `image` + "`" + `/` + "`" + `act_watch` + "`" + `, and the user's goal. ` + "`" + `tree_change` + "`" + ` (` + "`" + `unchanged` + "`" + `/` + "`" + `detail_only` + "`" + `/` + "`" + `matched_base` + "`" + `) and ` + "`" + `visual_change` + "`" + ` alone never justify repeating an action. Read ` + "`" + `error.message` + "`" + ` and ` + "`" + `note` + "`" + ` lines on warnings, crops, queues, or failures for exact handling.
- Follow ` + "`" + `recovery entry=... ref=...` + "`" + ` (replace abstract ` + "`" + `O` + "`" + `/` + "`" + `P` + "`" + ` with the real full ID). Never repeat an ` + "`" + `executed` + "`" + ` action for a missing tree or image; on ` + "`" + `partial` + "`" + `/` + "`" + `uncertain` + "`" + `, check ` + "`" + `status(P)` + "`" + ` and the current page and stop if duplication is possible; an unknown ` + "`" + `P` + "`" + ` cannot rule out dispatch. Stop input after STOP, revocation, or expiry; dispatched commands may still take effect.

# Involve the user and finish safely

- Ask in chat for decisions, missing info, or authorization; never request credentials in chat. When the user is following chat, ask there even after handoff; send one concise ` + "`" + `notify` + "`" + ` only for a needed phone action they might miss, a requested alert, or a time-sensitive update (` + "`" + `queued` + "`" + ` != delivered/read; do not resend or poll).
- For personal actions in virtual mode, ` + "`" + `app(handoff, restore_foreground=true)` + "`" + `, verify the move, and wait for confirmation (virtual observations cannot see the primary screen); claim back only if automation must continue.
- Before ` + "`" + `end` + "`" + `, return all ` + "`" + `borrowed` + "`" + ` tasks and hand off any ` + "`" + `owned` + "`" + ` virtual window the user still needs to edit (cleanup can drop owned windows). Report only verified facts and state remaining uncertainty.
`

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
		description: "Open a 30-minute session with {} when needed (check status({}) if unsure; resolve blocking_code first). Blank virtual screen (fg=none) is normal—open or claim a task via app. If start succeeded without a first tree, call observe with its origin P instead of restarting.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {},
  "required": [],
  "additionalProperties": false
}`),
	},
	{
		name: "status",
		description: "Check readiness, input rights, or one operation without reading the screen (preserves O).\n" +
			"- {}: can_start and blocking_code (no lease renewal; returned session may already have ended).\n" +
			"- {\"reference\":\"O1\"}: observation_state and input_state.\n" +
			"- {\"reference\":\"P1\"}: execution, phase, recovery, and cleanup (finished op can be uncertain; unknown P cannot rule out dispatch).\n" +
			"Active-session O/P renews the lease. Use observe for a live tree or diagnose for recurring trouble.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Full O or P; omit for can_start."
    }
  },
  "required": [],
  "additionalProperties": false
}`),
		readOnly: true,
	},
	{
		name:        "observe",
		description: "Capture a fresh UI tree when the screen may have changed, input expired, or a capture failed (use inspect for same-O detail, snap for image alone). Supply an active-session O or P (P forces full); the new ready O replaces the old one. Keep full=false unless the full base is missing. wait_ms delays one capture.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active-session O or P (P forces full)."
    },
    "full": {
      "type": "boolean",
      "default": false,
      "description": "True only if full base is missing."
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach one screenshot."
    },
    "wait_ms": {
      "type": "integer",
      "minimum": 0,
      "maximum": 10000,
      "default": 0,
      "description": "Delay single capture (ms)."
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
		description: "Take one live screenshot once admitted (renews lease, preserves O; replay/status omits image). Prefer image=true on a planned act, observe, or wait_for.\n" +
			"Omit selectors for full screen, or use region=\"top\"|\"middle\"|\"bottom\" (O or P). With O only, use 4-integer region [l,t,r,b) or a node ref (mutually exclusive). Only node accepts strict (even false); strict=true checks identity/position once before capturing the original spot. Failed snap publishes no O; on target_changed, stale_screen, or foreground_changed, refresh with observe.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active-session O or P (preserves O)."
    },
    "node": {
      "type": "string",
      "pattern": "^n[1-9][0-9]*$",
      "description": "O only: node ref for original bounds. Omit region."
    },
    "strict": {
      "type": "boolean",
      "description": "Only with node (even false). True checks identity/position once."
    },
    "region": {
      "description": "Band top, middle or bottom (O or P), or four integers [left,top,right,bottom) (O only, exclusive right/bottom). Omit node and strict.",
      "anyOf": [
        {
          "type": "string",
          "enum": [
            "top",
            "middle",
            "bottom"
          ]
        },
        {
          "type": "array",
          "items": {
            "type": "integer"
          },
          "minItems": 4,
          "maxItems": 4
        }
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
		description: "Wait for an in-progress change (requires active-session O/P and timeout_s 1-40, >=2 with stable=true; P forces full; final check adds up to 35s). For a planned action, attach wait_for to act.\n" +
			"Uses the same compact target/state as inspect, e.g. {\"reference\":\"O1\",\"target\":{\"text\":\"Sync\",\"role\":\"switch\"},\"state\":{\"checked\":false},\"until\":\"unique\",\"timeout_s\":5}. First match ends the wait; stable=true needs 3 equal content summaries; neither delays once (trigger=elapsed). Read trigger, condition, matches/unknown (up to 20 refs each from the new O; check totals), and the final tree even on timeout.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active-session O or P (P forces full)."
    },
    "target": {
      "type": "object",
      "description": "Compact object filter; at least one of text, role or action.",
      "minProperties": 1,
      "properties": {
        "text": {
          "type": "string",
          "minLength": 1,
          "maxLength": 256,
          "description": "Visible label/value/hint segment (no resource names)."
        },
        "role": {
          "type": "string",
          "enum": [
            "group",
            "text",
            "button",
            "input",
            "checkbox",
            "radio",
            "switch",
            "toggle",
            "scroll",
            "image",
            "view"
          ]
        },
        "action": {
          "type": "string",
          "enum": [
            "tap",
            "long_press",
            "text",
            "swipe"
          ],
          "description": "Node's own action."
        },
        "match": {
          "type": "string",
          "enum": [
            "contains",
            "exact",
            "regex"
          ],
          "description": "Only with text (default contains; RE2)."
        }
      },
      "if": {
        "required": [
          "match"
        ]
      },
      "then": {
        "required": [
          "text"
        ]
      },
      "additionalProperties": false
    },
    "state": {
      "type": "object",
      "description": "Only with target; at least one state (unknown != false).",
      "minProperties": 1,
      "properties": {
        "checked": {
          "type": "boolean"
        },
        "selected": {
          "type": "boolean"
        },
        "enabled": {
          "type": "boolean"
        },
        "focused": {
          "type": "boolean"
        },
        "value": {
          "type": "string",
          "maxLength": 256,
          "description": "Exact public input value."
        }
      },
      "additionalProperties": false
    },
    "until": {
      "type": "string",
      "enum": [
        "exists",
        "absent",
        "unique"
      ],
      "description": "Only with target (default exists; absent fails on unknown)."
    },
    "stable": {
      "type": "boolean",
      "default": false,
      "description": "Require 3 equal content summaries."
    },
    "timeout_s": {
      "type": "integer",
      "minimum": 1,
      "maximum": 40,
      "description": "Wait budget in seconds (Minimum 2 with stable=true)."
    },
    "full": {
      "type": "boolean",
      "default": false,
      "description": "True only if full base is missing."
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach final screenshot."
    }
  },
  "required": [
    "reference",
    "timeout_s"
  ],
  "if": {
    "anyOf": [
      {
        "required": [
          "state"
        ]
      },
      {
        "required": [
          "until"
        ]
      }
    ]
  },
  "then": {
    "required": [
      "target"
    ]
  },
  "additionalProperties": false
}`),
	},
	{
		name: "act",
		description: "Run one UI action on the current ready O (static refusal preserves O; claimed O is consumed even on failure).\n" +
			"- Evidence: plain act to explore; attach wait_for alongside operation for a known signal (default 5s; {} delays 5s; full inside wait_for, image at top level). Use image=true for final look, or watch={fps,frames} for motion from action confirmation (omit wait_for and image=true; image=false allowed).\n" +
			"- Actions (one operation.type):\n" +
			"  - tap / long_press: target {ref} or {x,y}; bubble (default true) is ref-only. Prefer the node's own action; check declared/inferred taps and never force coordinates through blockers.\n" +
			"  - text: focuses and replaces field (\"\" clears). auto_submit=false (default) leaves drafts unsent; auto_submit=true allows one authorized submit (omit submit_ref for ENTER, or pass button ref with no ENTER fallback; submit_ref requires explicit auto_submit=true). Write-only omits text_input; never re-submit after automatic success. Involve the user for protected input.\n" +
			"  - swipe: from/to pixels, optional duration_ms (50-2000, default 300).\n" +
			"  - scroll: container ({ref} or {x,y}), content direction to reveal, optional amount (default page). Compare edge items with effect (missing = unknown).\n" +
			"  - key: 59-key name, optional 1-4 distinct modifiers (HOME/APP_SWITCH forbid modifiers; HOME/APP_SWITCH/META require primary mode).\n" +
			"  - double_tap / pinch: screen pixels only; pinch takes midpoint, expand/contract, optional amount (default normal).\n" +
			"- Results: judge execution separately from observation, image, act_watch, and warnings; follow error.message and note lines.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^O",
      "description": "Current ready O (consumed on claim)."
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
                "tap",
                "long_press"
              ],
              "description": "Tap once or press and hold."
            },
            "target": {
              "type": "object",
              "description": "{ref} (preferred) or {x,y}; never mix.",
              "minProperties": 1,
              "properties": {
                "ref": {
                  "type": "string",
                  "minLength": 1,
                  "maxLength": 64
                },
                "x": {
                  "type": "integer",
                  "minimum": 0
                },
                "y": {
                  "type": "integer",
                  "minimum": 0
                }
              },
              "additionalProperties": false
            },
            "bubble": {
              "type": "boolean",
              "description": "For a ref only (default true); omit for coordinates."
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
              "description": "Focus and replace editable field text."
            },
            "target": {
              "type": "object",
              "description": "{ref} (preferred) or {x,y}; never mix.",
              "minProperties": 1,
              "properties": {
                "ref": {
                  "type": "string",
                  "minLength": 1,
                  "maxLength": 64
                },
                "x": {
                  "type": "integer",
                  "minimum": 0
                },
                "y": {
                  "type": "integer",
                  "minimum": 0
                }
              },
              "additionalProperties": false
            },
            "text": {
              "type": "string",
              "maxLength": 4096,
              "description": "Replacement text (\"\" clears)."
            },
            "auto_submit": {
              "type": "boolean",
              "default": false,
              "description": "False (default) writes only; true allows one submit."
            },
            "submit_ref": {
              "type": "string",
              "minLength": 1,
              "maxLength": 64,
              "pattern": "^(enter_key|n[1-9][0-9]*)$",
              "description": "Requires explicit auto_submit=true. Omit for ENTER or give button ref (no ENTER fallback)."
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
              "description": "Drag finger from pixel to pixel."
            },
            "from": {
              "type": "object",
              "description": "Start pixels (O.screen).",
              "properties": {
                "x": {
                  "type": "integer",
                  "minimum": 0
                },
                "y": {
                  "type": "integer",
                  "minimum": 0
                }
              },
              "required": [
                "x",
                "y"
              ],
              "additionalProperties": false
            },
            "to": {
              "type": "object",
              "description": "End pixels distinct from start.",
              "properties": {
                "x": {
                  "type": "integer",
                  "minimum": 0
                },
                "y": {
                  "type": "integer",
                  "minimum": 0
                }
              },
              "required": [
                "x",
                "y"
              ],
              "additionalProperties": false
            },
            "duration_ms": {
              "type": "integer",
              "minimum": 50,
              "maximum": 2000,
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
              "description": "Reveal content in a scrollable container."
            },
            "container": {
              "type": "object",
              "description": "{ref} (preferred) or {x,y}; never mix.",
              "minProperties": 1,
              "properties": {
                "ref": {
                  "type": "string",
                  "minLength": 1,
                  "maxLength": 64
                },
                "x": {
                  "type": "integer",
                  "minimum": 0
                },
                "y": {
                  "type": "integer",
                  "minimum": 0
                }
              },
              "additionalProperties": false
            },
            "direction": {
              "type": "string",
              "enum": [
                "up",
                "down",
                "left",
                "right"
              ],
              "description": "Content direction to reveal (down reveals lower content)."
            },
            "amount": {
              "type": "string",
              "enum": [
                "step",
                "half",
                "page",
                "full"
              ],
              "default": "page",
              "description": "step 15%, half 30%, page 60% (default), full 85%."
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
              "description": "Send key or shortcut."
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
              "description": "HOME/APP_SWITCH: primary mode only, no modifiers."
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
              "description": "One to four distinct modifiers; omit for plain key, HOME, or APP_SWITCH (META: primary only)."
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
              "description": "Tap fixed pixel twice."
            },
            "target": {
              "type": "object",
              "description": "O.screen pixels only.",
              "properties": {
                "x": {
                  "type": "integer",
                  "minimum": 0
                },
                "y": {
                  "type": "integer",
                  "minimum": 0
                }
              },
              "required": [
                "x",
                "y"
              ],
              "additionalProperties": false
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
              "description": "Two-finger zoom around midpoint."
            },
            "target": {
              "type": "object",
              "description": "Midpoint in O.screen pixels only.",
              "properties": {
                "x": {
                  "type": "integer",
                  "minimum": 0
                },
                "y": {
                  "type": "integer",
                  "minimum": 0
                }
              },
              "required": [
                "x",
                "y"
              ],
              "additionalProperties": false
            },
            "direction": {
              "type": "string",
              "enum": [
                "expand",
                "contract"
              ]
            },
            "amount": {
              "type": "string",
              "enum": [
                "small",
                "normal"
              ],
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
      "description": "One action object selected by type. Omit unused fields and nulls."
    },
    "wait_for": {
      "type": "object",
      "description": "Post-execution wait (default 5s; {} delays 5s). Keep reference and image at the top level. Mutually exclusive with watch.",
      "properties": {
        "target": {
          "type": "object",
          "description": "Compact object filter; at least one of text, role or action.",
          "minProperties": 1,
          "properties": {
            "text": {
              "type": "string",
              "minLength": 1,
              "maxLength": 256,
              "description": "Visible label/value/hint segment (no resource names)."
            },
            "role": {
              "type": "string",
              "enum": [
                "group",
                "text",
                "button",
                "input",
                "checkbox",
                "radio",
                "switch",
                "toggle",
                "scroll",
                "image",
                "view"
              ]
            },
            "action": {
              "type": "string",
              "enum": [
                "tap",
                "long_press",
                "text",
                "swipe"
              ],
              "description": "Node's own action."
            },
            "match": {
              "type": "string",
              "enum": [
                "contains",
                "exact",
                "regex"
              ],
              "description": "Only with text (default contains; RE2)."
            }
          },
          "if": {
            "required": [
              "match"
            ]
          },
          "then": {
            "required": [
              "text"
            ]
          },
          "additionalProperties": false
        },
        "state": {
          "type": "object",
          "description": "Only with target; at least one state (unknown != false).",
          "minProperties": 1,
          "properties": {
            "checked": {
              "type": "boolean"
            },
            "selected": {
              "type": "boolean"
            },
            "enabled": {
              "type": "boolean"
            },
            "focused": {
              "type": "boolean"
            },
            "value": {
              "type": "string",
              "maxLength": 256,
              "description": "Exact public input value."
            }
          },
          "additionalProperties": false
        },
        "until": {
          "type": "string",
          "enum": [
            "exists",
            "absent",
            "unique"
          ],
          "description": "Only with target (default exists; absent fails on unknown)."
        },
        "stable": {
          "type": "boolean",
          "default": false,
          "description": "Require 3 equal content summaries."
        },
        "timeout_s": {
          "type": "integer",
          "minimum": 1,
          "maximum": 40,
          "default": 5,
          "description": "Wait budget in seconds (default 5; Minimum 2 with stable=true)."
        },
        "full": {
          "type": "boolean",
          "default": false,
          "description": "True only if full base is missing."
        }
      },
      "if": {
        "anyOf": [
          {
            "required": [
              "state"
            ]
          },
          {
            "required": [
              "until"
            ]
          }
        ]
      },
      "then": {
        "required": [
          "target"
        ]
      },
      "not": {
        "required": [
          "stable",
          "timeout_s"
        ],
        "properties": {
          "stable": {
            "enum": [
              true
            ]
          },
          "timeout_s": {
            "enum": [
              1
            ]
          }
        }
      },
      "additionalProperties": false
    },
    "image": {
      "type": "boolean",
      "default": false,
      "description": "Attach final screenshot (incompatible with watch)."
    },
    "watch": {
      "type": "object",
      "description": "Burst from action confirmation before final tree. Omit wait_for and image=true (image=false allowed).",
      "properties": {
        "fps": {
          "type": "number",
          "enum": [
            0.5,
            1,
            2
          ],
          "default": 1
        },
        "frames": {
          "type": "integer",
          "minimum": 2,
          "maximum": 12,
          "default": 6
        }
      },
      "required": [],
      "additionalProperties": false
    }
  },
  "required": [
    "reference",
    "operation"
  ],
  "additionalProperties": false,
  "not": {
    "required": [
      "watch"
    ],
    "anyOf": [
      {
        "required": [
          "wait_for"
        ]
      },
      {
        "required": [
          "image"
        ],
        "properties": {
          "image": {
            "enum": [
              true
            ]
          }
        }
      }
    ]
  }
}`),
	},
	{
		name:        "inspect",
		description: "Read stored details of a retained O without refreshing the screen or restoring input (preserves O; active-session read renews lease). Pass ref for one subtree (including detailed-only nodes), target (with optional state) to search compact objects, or omit both for the whole detailed tree (128 KiB limit). In \"match n2 hit n9\", n2 is the object and n9 supplied the text. Up to 5 blocks share 32 KiB; check matches vs total and truncated.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^O",
      "description": "Retained O; omit ref and target for whole detailed tree."
    },
    "ref": {
      "type": "string",
      "pattern": "^n[1-9][0-9]*$",
      "maxLength": 64,
      "description": "One node subtree. Omit target and state."
    },
    "target": {
      "type": "object",
      "description": "Compact object filter; at least one of text, role or action.",
      "minProperties": 1,
      "properties": {
        "text": {
          "type": "string",
          "minLength": 1,
          "maxLength": 256,
          "description": "Visible label/value/hint segment (no resource names)."
        },
        "role": {
          "type": "string",
          "enum": [
            "group",
            "text",
            "button",
            "input",
            "checkbox",
            "radio",
            "switch",
            "toggle",
            "scroll",
            "image",
            "view"
          ]
        },
        "action": {
          "type": "string",
          "enum": [
            "tap",
            "long_press",
            "text",
            "swipe"
          ],
          "description": "Node's own action."
        },
        "match": {
          "type": "string",
          "enum": [
            "contains",
            "exact",
            "regex"
          ],
          "description": "Only with text (default contains; RE2)."
        }
      },
      "if": {
        "required": [
          "match"
        ]
      },
      "then": {
        "required": [
          "text"
        ]
      },
      "additionalProperties": false
    },
    "state": {
      "type": "object",
      "description": "Only with target; at least one state (unknown != false).",
      "minProperties": 1,
      "properties": {
        "checked": {
          "type": "boolean"
        },
        "selected": {
          "type": "boolean"
        },
        "enabled": {
          "type": "boolean"
        },
        "focused": {
          "type": "boolean"
        },
        "value": {
          "type": "string",
          "maxLength": 256,
          "description": "Exact public input value."
        }
      },
      "additionalProperties": false
    }
  },
  "required": [
    "reference"
  ],
  "additionalProperties": false,
  "not": {
    "required": [
      "ref",
      "target"
    ]
  },
  "if": {
    "required": [
      "state"
    ]
  },
  "then": {
    "required": [
      "target"
    ]
  }
}`),
		readOnly: true,
	},
	{
		name:        "keepalive",
		description: "Reset the active session deadline before a long pause (duration_minutes 5-120 from now, default 30; may shorten lease). Does not extend O's ~15-min input window or revive an ended session. Ordinary work/reads already renew to >=20 min.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active-session O or P."
    },
    "duration_minutes": {
      "type": "integer",
      "minimum": 5,
      "maximum": 120,
      "default": 30,
      "description": "Minutes from now (may shorten lease)."
    }
  },
  "required": [
    "reference"
  ],
  "additionalProperties": false
}`),
	},
	{
		name:        "end",
		description: "End the active session (O or P) after protecting user work; keep it open if automation must resume after user help. In virtual mode return borrowed tasks and hand off any owned window still needed for editing (cleanup can drop owned tasks). allow_borrowed=false protects borrowed tasks; set true only with explicit authorization to remove all remaining borrowed tasks. Acceptance revokes control immediately.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Session O or P to end."
    },
    "allow_borrowed": {
      "type": "boolean",
      "default": false,
      "description": "True only with authorization to remove remaining borrowed tasks."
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
		description: "Find apps or manage tasks by kind. Examples (replace package and O):\n" +
			"{\"kind\":\"find\",\"query\":[\"Mail\",\"com.example.mail\"]}\n" +
			"{\"kind\":\"open\",\"reference\":\"O1\",\"target\":{\"app\":\"com.example.mail\"}}\n" +
			"Omit unrelated fields (unused declared fields still undergo type checks; array query is find-only). Primary mode allows only find, list, and open.\n" +
			"- find(query?): no session/renewal; substring or 1-16 nonblank OR terms (empty/omitted lists all); truncated=true is a prefix only.\n" +
			"- list(reference, scope?, app?): active O/P (preserves O, renews lease); scope=session|primary; top-level app filters list only.\n" +
			"- Mutations (consume ready O, return fresh tree; pick target.task_id preferred or target.app except open):\n" +
			"  - open(reference, target.app): launch or reuse; check ownership (can be borrowed).\n" +
			"  - claim(reference, target): move unique primary task to virtual display as borrowed.\n" +
			"  - handoff(reference, target, restore_foreground?): return unique virtual task to primary; verify move before end or user action.\n" +
			"  - close(reference, target, allow_borrowed?): close matching virtual tasks; removing borrowed tasks needs explicit authorization.\n" +
			"  - kill(reference, target, allow_stop_playback?): force-stop whole package (all live tasks must be owned here; interrupting playback/FGS needs explicit authorization).",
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
      "description": "Operation kind; send only its fields."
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
      "description": "find only: substring or 1–16 nonblank OR terms (omit/empty lists all). Array rejected for other kinds."
    },
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Omit for find; active O/P for list; ready O for mutations."
    },
    "scope": {
      "type": "string",
      "enum": [
        "session",
        "primary"
      ],
      "default": "session",
      "description": "list only."
    },
    "app": {
      "type": "string",
      "minLength": 1,
      "maxLength": 255,
      "pattern": "^[A-Za-z0-9_]+(\\.[A-Za-z0-9_]+)*$",
      "description": "list only: package filter (use target.app for mutations)."
    },
    "target": {
      "type": "object",
      "properties": {
        "task_id": {
          "type": "integer",
          "minimum": 1,
          "description": "Preferred for claim/handoff/close/kill (omit app)."
        },
        "app": {
          "type": "string",
          "minLength": 1,
          "maxLength": 255,
          "pattern": "^[A-Za-z0-9_]+(\\.[A-Za-z0-9_]+)*$",
          "description": "Required for open; alternative to task_id for other mutations."
        }
      },
      "additionalProperties": false,
      "description": "Mutations only: app for open, else task_id or app."
    },
    "restore_foreground": {
      "type": "boolean",
      "default": false,
      "description": "handoff only: best-effort primary foreground."
    },
    "allow_borrowed": {
      "type": "boolean",
      "default": false,
      "description": "close only: permit removing borrowed tasks."
    },
    "allow_stop_playback": {
      "type": "boolean",
      "default": false,
      "description": "kill only: permit interrupting playback/FGS."
    }
  },
  "required": [
    "kind"
  ],
  "additionalProperties": false
}`),
	},
	{
		name:        "notify",
		description: "Queue one one-way phone alert (title + message; no session/renewal). Prefer chat if the user is active there; alert once for a needed action they might miss, a requested reminder, or a time-sensitive update. Never request credentials. state=queued confirms queuing only—do not resend or poll.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "title": {
      "type": "string",
      "minLength": 1,
      "maxLength": 128,
      "description": "Concise heading (no credentials)."
    },
    "message": {
      "type": "string",
      "minLength": 1,
      "maxLength": 4096,
      "description": "Concise body with next step (no credentials)."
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
		name:        "shell",
		description: "Run an authorized non-UI shell command (diagnostics/files) with active-session O or P (no O consumption/publication; observe if screen may change). Never bypass app or act. Not bound to virtual display by default. Increase timeout_s beyond 60s for long work; check termination, exit_code, and truncation.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active-session O or P (no virtual display binding)."
    },
    "command": {
      "type": "string",
      "minLength": 1,
      "maxLength": 4096,
      "description": "Non-UI diagnostic/file command."
    },
    "root": {
      "type": "boolean",
      "default": false
    },
    "timeout_s": {
      "type": "integer",
      "minimum": 1,
      "maximum": 900,
      "default": 60,
      "description": "Budget in seconds (default 60)."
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
		name:        "diagnose",
		description: "Inspect recurring failures or queue delays when status is not enough. {} summarizes recent activity, error counts, and up to 8 schedule items; explicit O/P inspects one record (only active-session O/P renews lease). Check coverage and truncated; missing records cannot rule out execution.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Optional O/P for one record; omit for summary."
    }
  },
  "required": [],
  "additionalProperties": false
}`),
		readOnly: true,
	},
	{
		name:        "watch",
		description: "Sample future frames once admitted (active-session O/P; renews lease, preserves O, no tree; replay/status omits image). For motion starting at action confirmation attach watch to act; for final appearance use snap or image=true. Span is (frames-1)/fps.",
		schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "reference": {
      "type": "string",
      "minLength": 1,
      "maxLength": 64,
      "pattern": "^[OP]",
      "description": "Active-session O or P (samples once admitted)."
    },
    "fps": {
      "type": "number",
      "enum": [
        0.5,
        1,
        2
      ],
      "default": 1
    },
    "frames": {
      "type": "integer",
      "minimum": 2,
      "maximum": 12,
      "default": 6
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
