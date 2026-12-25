// Package device holds internal device facts shared by the android adapter and
// the engine. It holds no runtime state and performs no I/O.
package device

import "time"

// CaptureEvidence is request-local diagnostic material, never part of Capture.
// XML is the exact parser input; an over-limit input is not retained here.
type CaptureEvidence struct {
	XML          []byte
	XMLOverLimit bool
	Source       string
	Compressed   bool
	MaxDepth     int
}

const EvidenceXMLLimit = 8 << 20

// Rect is a half-open rectangle in target-display logical pixels.
type Rect struct {
	Left, Top, Right, Bottom int
}

// Width returns the rectangle width.
func (r Rect) Width() int { return r.Right - r.Left }

// Height returns the rectangle height.
func (r Rect) Height() int { return r.Bottom - r.Top }

// Empty reports whether the rectangle has no area.
func (r Rect) Empty() bool { return r.Right <= r.Left || r.Bottom <= r.Top }

// Intersect returns the intersection with other.
func (r Rect) Intersect(other Rect) Rect {
	out := Rect{
		Left:   max(r.Left, other.Left),
		Top:    max(r.Top, other.Top),
		Right:  min(r.Right, other.Right),
		Bottom: min(r.Bottom, other.Bottom),
	}
	if out.Empty() {
		return Rect{}
	}
	return out
}

// Contains reports whether the point lies in the half-open rectangle.
func (r Rect) Contains(x, y int) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

// Center returns the integer center point.
func (r Rect) Center() (int, int) { return (r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2 }

// Display is one dynamic display identity. ID is the Android logical display
// id; SFID is the SurfaceFlinger layer id used by screencap. They are not
// interchangeable and are never treated as constants.
type Display struct {
	ID         int
	SFID       uint64
	Width      int
	Height     int
	Rotation   int
	Density    int
	Generation string
}

// Bounds returns the display rectangle.
func (d Display) Bounds() Rect {
	return Rect{Left: 0, Top: 0, Right: d.Width, Bottom: d.Height}
}

// Foreground states.
const (
	ForegroundPresent = "present"
	ForegroundNone    = "none"
	ForegroundUnknown = "unknown"
)

// Foreground is the target display foreground record.
type Foreground struct {
	State   string
	Package string
	TaskID  *int
	Reason  string
}

// RawNode is one source node with enough evidence for public projection. The
// Has* flags record whether the source actually provided the attribute; the
// projection must not turn a missing attribute into a known default.
type RawNode struct {
	Index       int
	Parent      int // -1 for the traversal root
	Children    []int
	Depth       int
	DisplayID   int
	RawBounds   Rect
	Bounds      Rect // clipped to the display; zero when fully off-screen
	Visible     bool // visible-to-user attribute and intersects the display
	Text        string
	TextSource  string // private connection and node identity
	Description string
	ResourceID  string
	ClassName   string
	Package     string

	TextSet      bool
	DescSet      bool
	ResourceSet  bool
	HasEnabled   bool
	Enabled      bool
	HasChecked   bool
	Checked      bool
	HasSelected  bool
	Selected     bool
	HasFocused   bool
	Focused      bool
	HasClickable bool
	Clickable    bool
	TapEvidence  TapEvidence `json:",omitzero"`
	// Points into this capture's private table, never decoded from the wire.
	tapProof      *TapProof
	HasLongClick  bool
	LongClickable bool
	HasScrollable bool
	Scrollable    bool
	HasCheckable  bool
	Checkable     bool
	HasPassword   bool
	Password      bool

	// Editable comes from the hierarchy's editable attribute, or the EditText
	// class suffix if the attribute is absent. Text input revalidates editability
	// through live device RPCs.
	Editable bool

	// ScreenBounds is the source node's bounds before the display and window
	// clipping of the public hierarchy. Gesture planning uses this rectangle;
	// HasScreenBounds distinguishes it from the clipped Bounds.
	ScreenBounds    Rect
	HasScreenBounds bool
	// WindowID is the source window of the node. HasWindowID is false when the
	// dump did not name one.
	// Drawing order is comparable only between raw siblings of one window.
	DrawingOrder    int
	HasDrawingOrder bool
	WindowID        int
	HasWindowID     bool
	// Truncated marks a source node whose children were cut by the dump depth
	// budget. EvidenceInvalid marks an explicit window id or a bounds value
	// that could not be trusted. Gesture evidence is incomplete for either.
	Truncated       bool
	EvidenceInvalid bool
}

// Capture is one immutable read-only acquisition of a target display.
type Capture struct {
	Display    Display
	Nodes      []RawNode
	Root       int
	Foreground Foreground
	CapturedAt time.Time
	// Internal virtual-preview evidence only. These boot-clock readings bracket
	// the original acquisition, including when a waiting operation reuses it.
	PreviewStartMS       int64 `json:"-"`
	PreviewEndMS         int64 `json:"-"`
	PreviewSyntheticRoot bool  `json:"-"`
	// DisplayEvidence carries the two IDisplayManager readings taken around
	// the window and node collection. It is empty on captures that did not
	// request the extra evidence (the legacy RPC fallback).
	DisplayEvidence DisplayEvidence
	// Windows is the target-display window list read from the same frame as
	// the nodes. WindowListKnown distinguishes an empty list from an
	// unavailable one; WindowListOverflow records a list past the fixed bound.
	Windows             []WindowFact
	WindowListKnown     bool
	WindowListOverflow  bool
	WindowListMalformed bool
	TapProofs           []TapProof `json:",omitzero"`
	preparedNodes       *RawNode
}

// DisplayFact is one IDisplayManager reading of the target display.
type DisplayFact struct {
	Present   bool
	LogicalID int
	UniqueID  string
	Name      string
	Width     int
	Height    int
	Rotation  int
}

// SameAs compares every recorded display identity member.
func (d DisplayFact) SameAs(other DisplayFact) bool {
	return d.Present && other.Present &&
		d.LogicalID == other.LogicalID && d.UniqueID == other.UniqueID &&
		d.Name == other.Name && d.Width == other.Width &&
		d.Height == other.Height && d.Rotation == other.Rotation
}

// DisplayEvidence is the pair of system readings around one capture. Conflict
// is set when both readings exist but disagree; a missing reading is not a
// conflict, it is unavailable evidence.
type DisplayEvidence struct {
	Before   DisplayFact
	After    DisplayFact
	Conflict bool
}

// Complete reports whether both readings are present and agree.
func (e DisplayEvidence) Complete() bool {
	return e.Before.Present && e.After.Present && !e.Conflict &&
		e.Before.SameAs(e.After)
}

// WindowFact is one source window of the target display in the same frame as
// the node tree. Touchable is the window's touchable region bounds; SingleRect
// records whether that region was one rectangle. Package is the package of the
// window's accessible root and stays empty when the root is unreachable.
type WindowFact struct {
	ID         int
	Type       int
	Layer      int
	Package    string
	Bounds     Rect
	Touchable  Rect
	SingleRect bool
	// RegionVerified excludes the two legacy bounds fallbacks. It is only
	// evidence for structural inference, not a new window identity field.
	RegionVerified bool `json:",omitzero"`
}

// GestureReceipt is the managed gesture path's fact about what may have been
// injected. The zero value is unknown.
type GestureReceipt uint8

const (
	GestureReceiptUnknown GestureReceipt = iota
	GestureReceiptNotDispatched
	GestureReceiptCompleted
)

// GestureRequest is one finite gesture plan handed to the device adapter. It
// never carries a second execution authority: the engine already claimed the
// observation and revalidated the plan.
type GestureRequest struct {
	DisplayID         int
	Mode              string
	AppInstance       string
	DisplayGeneration string
	InputGeneration   string
	// Display is the verified system identity the device must keep seeing.
	Display DisplayFact
	// Window is the application window that must be the unique highest window
	// covering every checked point.
	Window    WindowFact
	TargetUID int
	Deadline  time.Time
	Kind      string // double_tap or pinch
	X, Y      int
	Direction string // pinch only: expand or contract
	Near      int
	Far       int
	Axis      string // pinch only: horizontal or vertical
}

// TextTarget is the display-bound structural identity used by the patched
// uiautomator text RPCs.
type TextTarget struct {
	Source      string
	WindowID    int
	DisplayID   int
	Package     string
	ResourceID  string
	ClassName   string
	Description string
	Bounds      Rect
	Width       int
	Height      int
}

// TextResult is one patched display-bound text RPC result.
type TextResult struct {
	CandidateCount  int
	Value           *string
	HintMatchesText bool
	Focused         bool
	Issued          bool
	Accepted        bool
	Receipt         DispatchReceipt

	// A private snapshot from this source write only. Never part of a public node.
	TextBeforeWhenShowingHint *string `json:"-"`
}

// DisplayState is the read-only display existence fact. SurfaceFlinger layer
// ids exceed int64 on this device, so they are carried as unsigned 64-bit.
//
// Width, Height and Rotation are optional effective logical geometry parsed
// from the display's own DisplayInfo. HasGeometry is true only when all three
// were explicitly read and legal (positive size and a rotation in [0, 3]); the
// zero value keeps the original existence-only behavior, so a caller must
// check HasGeometry before using the geometry fields. A missing rotation is
// never turned into a known zero rotation.
type DisplayState struct {
	Exists      bool
	SFID        uint64
	Width       int
	Height      int
	Rotation    int
	HasGeometry bool
}

// ImageSource is one raw screenshot read bound to a SurfaceFlinger display id.
// CapturedAt is the start of the device read, not the encode or delivery time;
// the bytes are the source image and are never published as a second fact set.
type ImageSource struct {
	Data       []byte
	CapturedAt time.Time
}

// InputKind is one dispatched input primitive.
type InputKind string

const (
	InputTap       InputKind = "tap"
	InputLongPress InputKind = "long_press"
	InputSwipe     InputKind = "swipe"
	InputKey       InputKind = "key"
)

// DispatchReceipt is the adapter's fact about whether one mutating call may
// still be in flight. The zero value is unknown.
type DispatchReceipt uint8

const (
	DispatchUnknown DispatchReceipt = iota
	DispatchNotDispatched
	DispatchTerminated
)

// BootIdentity binds one private stable device identity to one Android boot.
// ExecutionIdentity returns it only after the input transport is verified.
type BootIdentity struct {
	DeviceID string
	BootID   string
}

// Input is one device input primitive. It is dispatched only after the engine
// has claimed the observation and revalidated the live target.
type Input struct {
	Kind      InputKind
	DisplayID int
	X, Y      int
	ToX, ToY  int
	Key       string
}

// Task is one live leaf task fact from the activity container listing. RootID is
// the containing root task id; zero means the source did not report it and the
// task must not be moved.
//
// UserID is the Android user the task belongs to; user 0 is a valid user, so
// HasUserID records whether the listing actually named one trustworthy user.
// When a leaf and its root segment disagree, the task is kept but HasUserID is
// false: the value is then unproven evidence, never a command argument.
type Task struct {
	TaskID    int
	RootID    int
	DisplayID int
	Package   string
	Component string
	Visible   bool
	UserID    int
	HasUserID bool
}

// TaskSnapshot is one activity-container inventory plus its completeness fact.
// Complete is true only when every task line and every containing root segment
// was structurally parsed. A caller must not treat an incomplete snapshot as a
// full enumeration: a task that could not be read is missing from Tasks rather
// than guessed. Unknown leaves are retained here with an empty Package so the
// engine can keep their task identity without matching a package.
type TaskSnapshot struct {
	Tasks    []Task
	Complete bool
}

// TaskMoveResult is one `am display move-stack` dispatch fact. The adapter
// reports only what the command boundary proves; the engine confirms the leaf's
// actual landing point with a separate live read.
type TaskMoveResult struct {
	Receipt         DispatchReceipt
	RootID          int
	LeafTaskID      int
	SourceDisplayID int
	TargetDisplayID int
}

// TaskRemoveResult is one exact task removal dispatch fact.
type TaskRemoveResult struct {
	Receipt DispatchReceipt
	TaskID  int
}

// ProcessInstance is one process identity of a package: the external PID plus
// the private instance evidence used to avoid PID reuse. It is never published
// except as a PID.
type ProcessInstance struct {
	PID        int
	StartTicks uint64
	Name       string
}

// PackageProcesses is one bounded process inventory of one package for one
// Android user. Known is false when the read could not be completed; an empty
// known inventory is a proven absence, not a failed read.
//
// AppUID is the application id (a full Linux UID modulo the per-user range), not
// the full uid and never a command user argument; AndroidUserID is the user the
// listing was filtered by. The two are deliberately separate fields: the same
// package has a different full uid per user, so a caller must never reuse one as
// the other.
type PackageProcesses struct {
	Known         bool
	AppUID        int
	AndroidUserID int
	BootID        string
	Instances     []ProcessInstance
	ReadFailed    bool
}

// PackageIdentity is the installed-package identity of one package for one
// Android user, read from the package manager and cross-checked against the
// per-user UID list. Known is false for every unreadable or ambiguous source;
// an identity is never assembled from partial evidence.
//
// AppID is the application id (for example 10317); AppUID is the full Linux uid
// (AndroidUserID*100000 + AppID, for example 10317 for user 0 or 1010317 for
// user 10). FirstInstallTime is the device string with surrounding whitespace
// removed, and SignatureHash is the first hash token of the current signature
// list. All four are compared as opaque evidence: the adapter never interprets
// them.
type PackageIdentity struct {
	Known            bool
	Package          string
	AndroidUserID    int
	AppID            int
	AppUID           int
	FirstInstallTime string
	SignatureHash    string
}

// ForceStopResult is one package-level force-stop dispatch fact. Receipt is the
// command boundary; ExitCode is only meaningful when HasExitCode is set, which
// happens only when the command completed (terminated) and its device exit
// status is therefore the command's own.
type ForceStopResult struct {
	Receipt     DispatchReceipt
	ExitCode    int
	HasExitCode bool
}

// MediaState is the device-wide media playback fact used by the kill guard.
type MediaState struct {
	Known   bool
	Playing bool
}

// ServiceState is the foreground-service fact of one package.
type ServiceState struct {
	Known      bool
	Foreground bool
}

// AppEntry is one launchable application discovered through the fixed
// app_process helper. Name is user-facing content and must never be logged.
type AppEntry struct {
	Name    string
	Package string
}

// Managed shell workspace scopes. The empty string is not a scope: it is the
// historical ledger default that means the shell domain. A root-scoped run is
// physically separate from a shell-scoped run even when the caller did not ask
// for root privileges.
const (
	ShellScopeShell = "shell"
	ShellScopeRoot  = "root"
)

// ShellStart is the managed runner's start evidence: the user command's
// process identity and the boot/session facts used to avoid PID reuse.
type ShellStart struct {
	HasIdentity bool
	PID         int
	PGID        int
	StartTicks  uint64
	BootID      string
}

// ShellDone is the runner's natural-exit metadata. ExitCode is nil when the
// command did not produce a reliable natural exit code (for example after a
// supervisor timeout that killed the process group). Truncated is nil when the
// byte count could not be established.
type ShellDone struct {
	ExitCode  *int
	Reason    string
	Bytes     int
	HasBytes  bool
	Truncated *bool
}

// ShellLiveness is the tri-state liveness evidence of a managed shell
// process group.
type ShellLiveness string

const (
	ShellLivenessUnknown ShellLiveness = "unknown"
	ShellLivenessAlive   ShellLiveness = "alive"
	ShellLivenessGone    ShellLiveness = "gone"
)

// ShellSnapshot is one bounded read of a managed runner directory. Has* flags
// distinguish a missing fact from a zero value.
type ShellSnapshot struct {
	HasStart bool
	Start    ShellStart
	HasDone  bool
	Done     ShellDone
	Output   []byte
	// OutputTruncated reports that the device kept more than the retained
	// prefix (the runner file is bounded to one extra block).
	OutputTruncated bool
	Alive           bool
	Liveness        ShellLiveness
}

// EffectiveLiveness returns Liveness when explicitly populated with one of the
// three valid states, or falls back to Alive for legacy callers.
func (s ShellSnapshot) EffectiveLiveness() ShellLiveness {
	switch s.Liveness {
	case ShellLivenessUnknown, ShellLivenessAlive, ShellLivenessGone:
		return s.Liveness
	}
	if s.Alive {
		return ShellLivenessAlive
	}
	return ShellLivenessGone
}

// ShellTermination is the result of an exact termination attempt. Confirmed is
// true only when the recorded process identity is gone; identity_mismatch and
// unknown are never treated as confirmed.
type ShellTermination struct {
	Confirmed     bool
	IdentityMatch bool
	AlreadyGone   bool
	Signal        string
	ExitCode      *int
	Unknown       bool
}

// LaunchState is the controlled outcome of one app launch dispatch.
type LaunchState string

const (
	// LaunchAccepted means am reported a successful start; a live task still
	// has to be correlated by the engine.
	LaunchAccepted LaunchState = "accepted"
	// LaunchRejected means the device explicitly refused the start.
	LaunchRejected LaunchState = "rejected"
	// LaunchUnknown means the dispatch may have reached the device but no
	// trusted completion was observed.
	LaunchUnknown LaunchState = "unknown"
	// LaunchNotStarted means the command was confirmed not to have started.
	LaunchNotStarted LaunchState = "not_started"
)

// LaunchResult is one launch dispatch fact.
type LaunchResult struct {
	State    LaunchState
	ExitCode int
	Receipt  DispatchReceipt
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
