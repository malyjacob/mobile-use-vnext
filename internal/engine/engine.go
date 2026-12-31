// Package engine is the single business authority for sessions, observations,
// operations, the ordinary device work position, STOP and cleanup. It holds no
// device I/O implementation: the small interfaces below are supplied by cmd.
package engine

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// Session and observation states.
const (
	SessionStarting = "starting"
	SessionActive   = "active"
	SessionEnded    = "ended"

	ObservationReady   = "ready"
	ObservationClaimed = "claimed"
	ObservationRetired = "retired"
	ObservationExpired = "expired"

	OperationRunning  = "running"
	OperationFinished = "finished"
)

// Availability states.
const (
	AvailabilityReady      = "ready"
	AvailabilityRecovering = "recovering"
	AvailabilityBlocked    = "blocked"
)

// Work kinds.
const (
	WorkStart     = "start"
	WorkObserve   = "observe"
	WorkAct       = "act"
	WorkAppQuery  = "app_query"
	WorkAppAction = "app_action"
	WorkShell     = "shell"
	WorkWaitFor   = "wait_for"
	WorkSnap      = "snap"
	WorkWatch     = "watch"
)

// appTool is the single public tool name of every app lifecycle kind. The kind
// is carried by the operation record, never by a second tool name.
const appTool = "app"

// Outcome values.
const (
	OutcomeExecuted    = "executed"
	OutcomeNotExecuted = "not_executed"
	OutcomeUncertain   = "uncertain"
	// OutcomePartial is the confirmed-partial fact of the composite text action:
	// the write is confirmed executed while the submission is certainly not
	// executed, with no unknown physical side effect. It is not a degraded
	// executed and only the text branch may produce it.
	OutcomePartial = protocol.OutcomePartial
)

// Config is the fixed internal policy for the first writable loop. These are
// service policy, not per-call options.
type Config struct {
	MaintenanceEvidence bool
	SourceCommit        string
	// ServiceInstanceID is the durable 36-character UUID identity of this
	// service process. The control App parses it as a UUID on control sync and
	// on the minimal STOP carrier, so it is never shortened; the short O/P
	// prefix is derived from it inside the engine instead.
	ServiceInstanceID string
	AgentName         string
	// StartLeaseDuration covers session initialization, activation and the
	// first observation. ActivityLeaseDuration is the monotonic ordinary
	// activity window; an explicit keepalive may replace either deadline.
	StartLeaseDuration    time.Duration
	ActivityLeaseDuration time.Duration
	ObservationLifetime   time.Duration // O input lifetime from its earliest read
	StartTimeout          time.Duration // 20s create phase
	WorkTimeout           time.Duration // 20s per capture/action phase
	CaptureMaxAge         time.Duration // 15s publish age
	AppFreshness          time.Duration // 6s control heartbeat freshness
	CleanupTimeout        time.Duration // 12s physical cleanup wait
	LedgerTimeout         time.Duration // 3s durable write wait
	MaxFullTreeBytes      int           // 128 KiB canonical compact/full read tree
	// MaxInspectionUnitBytes bounds one detailed inspect subtree or one query
	// hit. MaxSnapshotCostBytes bounds one internal candidate snapshot and
	// MaxRetainedSnapshotCostBytes bounds the unique retained snapshots.
	MaxInspectionUnitBytes       int
	MaxSnapshotCostBytes         int
	MaxRetainedSnapshotCostBytes int
	MaxObservations              int           // bounded retained observations
	MaxOperations                int           // bounded P records
	MaxAcceptanceAge             time.Duration // 5min P acceptance window
	ControlPackage               string        // paired control App package
	MaxAppsBytes                 int           // 32 KiB apps result budget
	AppListTTL                   time.Duration // 60s trusted app-list cache
	ShellTimeout                 time.Duration // default managed shell execution budget
	ShellWorkMargin              time.Duration // dispatch/confirmation margin above one shell budget
	ShellConfirmTimeout          time.Duration // 5s termination/confirmation budget
	ShellStartTimeout            time.Duration // 3s managed start evidence budget
	ShellOutputBytes             int           // 64 KiB retained output prefix

	// App lifecycle policy. These are service budgets, never per-call options.
	MaxCloseTasks     int           // 16 frozen close targets
	MaxAppTransfers   int           // 16 root-level transfer/exclusion records
	MaxLedgerBytes    int           // complete serialized ledger bound
	MaxRetiredRecords int           // bounded retired wrapper count
	ForegroundRestore time.Duration // bounded best-effort handoff foreground restore

	// Image policy. The image is additional material of one acquisition, so
	// these are fixed service budgets, never per-call options.
	ImageMaxLongSide int           // longest output edge in pixels (never upscaled)
	ImageQuality     int           // JPEG quality for the single output encode
	MaxImageBytes    int           // encoded image byte budget
	ImageMaxSpan     time.Duration // allowed image-read start to tree-read start span

	// SnapTimeout bounds one complete snap read: display probe, source read,
	// target re-probe, encode and commit. It is service policy, never a per-call
	// option.
	SnapTimeout time.Duration

	// Watch bounds the contact sheet and the overhead beyond the planned beats.
	WatchMaxLongSide int
	WatchQuality     int
	WatchMaxBytes    int
	WatchWorkReserve time.Duration

	// Settle policy. A post observation waits for a converged tree before it
	// is published; the per-phase values are service policy, never per-call
	// options.
	Settle SettlePolicies

	// Wait policy. One condition wait samples the target display until a
	// literal condition holds (optionally over a fixed number of consecutive
	// equal frames) or its own deadline expires. Every value is service policy:
	// no request field carries it.
	Wait WaitPolicy
}

// WaitPolicy is the fixed sampling policy of the condition-wait tool. MinDwell
// is the required distance between two sample starts, StableFrames is the
// number of consecutive identical frames a stability gate needs, MaxSamples is
// a defensive guard on valid readable frames only, ProbeOnFailStreak bounds how
// many consecutive failed reads are tolerated before the target display is
// re-probed, and FrameTimeout caps one single read so a slow dump stays a
// transient failure instead of consuming the whole wait.
type WaitPolicy struct {
	MinDwell          time.Duration
	StableFrames      int
	MaxSamples        int
	ProbeOnFailStreak int
	FrameTimeout      time.Duration
}

// DefaultWaitPolicy returns the initial condition-wait values. They are sized
// against the bounded 40s wait and the fixed 90s HTTP ceiling.
func DefaultWaitPolicy() WaitPolicy {
	return WaitPolicy{
		MinDwell:          600 * time.Millisecond,
		StableFrames:      3,
		MaxSamples:        80,
		ProbeOnFailStreak: 3,
		FrameTimeout:      16 * time.Second,
	}
}

// Validate rejects a wait policy that cannot behave as documented. It is checked
// once when the process builds its configuration, never per call.
func (p WaitPolicy) Validate() error {
	if p.MinDwell < 0 {
		return errors.New("wait.min_dwell must not be negative")
	}
	if p.StableFrames < 2 {
		return errors.New("wait.stable_frames must be at least 2")
	}
	if p.MaxSamples < p.StableFrames {
		return errors.New("wait.max_samples must be at least wait.stable_frames")
	}
	if p.ProbeOnFailStreak < 1 {
		return errors.New("wait.probe_on_fail_streak must be at least 1")
	}
	if p.FrameTimeout <= 0 {
		return errors.New("wait.frame_timeout must be positive")
	}
	return nil
}

// waitWorkTimeout is the work-position window of one condition wait: the
// caller's own wait plus the fixed verification acquisition reserve. The result
// stays strictly inside the 90s synchronous HTTP ceiling.
const waitWorkReserve = 40 * time.Second

// Default time policy, expressed in minutes so every duration is derived from
// one named value. A new session and its first observation keep the start
// lease; ordinary accepted activity fills the shorter activity window; one O
// stays actionable for the observation lifetime counted from its earliest
// material read.
const (
	defaultStartLeaseMinutes          = 30
	defaultActivityLeaseMinutes       = 20
	defaultObservationLifetimeMinutes = 15
)

// calibrationInterval bounds how often one service process accepts a UTC
// offset sample from the control App.
const calibrationInterval = 5 * time.Minute

// DefaultConfig returns the first-version policy values.
func DefaultConfig(instanceID, agentName string) Config {
	return Config{
		ServiceInstanceID:            instanceID,
		AgentName:                    agentName,
		StartLeaseDuration:           defaultStartLeaseMinutes * time.Minute,
		ActivityLeaseDuration:        defaultActivityLeaseMinutes * time.Minute,
		ObservationLifetime:          defaultObservationLifetimeMinutes * time.Minute,
		StartTimeout:                 20 * time.Second,
		WorkTimeout:                  20 * time.Second,
		CaptureMaxAge:                15 * time.Second,
		AppFreshness:                 6 * time.Second,
		CleanupTimeout:               12 * time.Second,
		LedgerTimeout:                3 * time.Second,
		MaxFullTreeBytes:             128 * 1024,
		MaxInspectionUnitBytes:       32 * 1024,
		MaxSnapshotCostBytes:         4 * 1024 * 1024,
		MaxRetainedSnapshotCostBytes: 32 * 1024 * 1024,
		MaxObservations:              32,
		MaxOperations:                256,
		MaxAcceptanceAge:             5 * time.Minute,
		ControlPackage:               "com.mobileuse.vnext",
		MaxAppsBytes:                 32 * 1024,
		AppListTTL:                   60 * time.Second,
		ShellTimeout:                 60 * time.Second,
		ShellWorkMargin:              90 * time.Second,
		ShellConfirmTimeout:          5 * time.Second,
		ShellStartTimeout:            3 * time.Second,
		ShellOutputBytes:             65536,
		MaxCloseTasks:                16,
		MaxAppTransfers:              16,
		MaxLedgerBytes:               65536,
		MaxRetiredRecords:            8,
		ForegroundRestore:            2 * time.Second,
		ImageMaxLongSide:             1024,
		ImageQuality:                 80,
		MaxImageBytes:                512 * 1024,
		ImageMaxSpan:                 3 * time.Second,
		SnapTimeout:                  25 * time.Second,
		WatchMaxLongSide:             2048,
		WatchQuality:                 75,
		WatchMaxBytes:                2 << 20,
		WatchWorkReserve:             defaultWatchReserve,
		Settle:                       DefaultSettlePolicies(),
		Wait:                         DefaultWaitPolicy(),
	}
}

// Device is the Android adapter capability consumed by the engine. The
// concrete implementation lives in internal/android.
type Device interface {
	Prepare(ctx context.Context) error
	EnsureU2(ctx context.Context) error
	StopU2(ctx context.Context) error
	LogicalSize(ctx context.Context) (width, height, density int, err error)
	ProbeDisplay(ctx context.Context, target device.DisplayTarget) (device.DisplayState, error)
	Capture(ctx context.Context, display device.Display) (device.Capture, error)
	// CaptureImage reads one raw source image bound to the current target
	// display surface. The engine decides whether to attach, discard or report
	// it; the adapter never encodes or publishes it.
	CaptureImage(ctx context.Context, sfid uint64) (device.ImageSource, error)
	Foreground(ctx context.Context, displayID int) (device.Foreground, error)
	TaskList(ctx context.Context) ([]device.Task, error)
	ExecutionIdentity(ctx context.Context) (device.BootIdentity, error)
	Tap(ctx context.Context, displayID, x, y int) (device.DispatchReceipt, error)
	LongPress(ctx context.Context, displayID, x, y int) (device.DispatchReceipt, error)
	Swipe(ctx context.Context, displayID, x1, y1, x2, y2, durationMS int) (device.DispatchReceipt, error)
	Gesture(ctx context.Context, request device.GestureRequest) (device.GestureReceipt, error)
	Key(ctx context.Context, displayID int, key string, modifiers []string) (device.DispatchReceipt, error)
	GetTextOnDisplay(ctx context.Context, target device.TextTarget) (device.TextResult, error)
	SetTextOnDisplay(ctx context.Context, target device.TextTarget, text string) (device.TextResult, error)
	PrepareShizukuDisplay(ctx context.Context, commandID, appInstanceID string) error
	AppList(ctx context.Context) ([]device.AppEntry, error)
	ResolveLauncher(ctx context.Context, pkg string) (string, bool, error)
	LaunchApp(ctx context.Context, displayID int, component string) (device.LaunchResult, error)
	FocusTask(ctx context.Context, taskID int) (device.DispatchReceipt, error)
	RecentTaskIDs(ctx context.Context) (map[int]bool, bool)
	TasksOnDisplay(ctx context.Context, displayID int) ([]device.Task, bool)
	// Managed shell runner. The concrete adapter writes the exact command
	// bytes, starts the detached runner and reports bounded evidence; the
	// engine owns admission, ownership persistence and the outcome mapping.
	// The explicit scope selects the physical device workspace and must match
	// the identity locked by the current transport generation.
	PrepareManagedShell(ctx context.Context, runID string, command []byte, scope string) error
	StartManagedShell(ctx context.Context, runID, scope string, deadline time.Duration) (device.ShellStart, error)
	InspectManagedShell(ctx context.Context, runID, scope string) (device.ShellSnapshot, error)
	ReadManagedShellOutput(ctx context.Context, runID, scope string) ([]byte, error)
	TerminateManagedShell(ctx context.Context, runID, scope string, reason string) (device.ShellTermination, error)
	RemoveManagedShell(ctx context.Context, runID, scope string) error

	// App lifecycle primitives. They report bounded dispatch facts only; the
	// engine decides ownership, guards, outcome and every exclusion.
	MoveTask(ctx context.Context, rootID, leafTaskID, targetDisplayID int) (device.TaskMoveResult, error)
	RemoveTask(ctx context.Context, taskID int) (device.TaskRemoveResult, error)
	TaskSnapshot(ctx context.Context) (device.TaskSnapshot, error)
	PackageIdentity(ctx context.Context, pkg string, androidUserID int) (device.PackageIdentity, error)
	PackageProcesses(ctx context.Context, pkg string, androidUserID int) (device.PackageProcesses, error)
	ForceStopAvailable(ctx context.Context, androidUserID int) (bool, error)
	ForceStopPackage(ctx context.Context, pkg string, androidUserID int) (device.ForceStopResult, error)
	MediaPlayback(ctx context.Context) (device.MediaState, error)
	ForegroundService(ctx context.Context, pkg string) (device.ServiceState, error)
}

// Store is the recovery ledger capability.
type Store interface {
	Load() (*Ledger, error)
	Save(ctx context.Context, record *Ledger) (int64, error)
}

// Projection is one public tree plus its immutable source capture mapping.
type Projection struct {
	Tree    *protocol.Tree
	Capture *device.Capture
	Source  map[string]int
	// ContextSource maps a context ref to its raw index. Context nodes are not
	// actionable, so they stay out of Source; continuity and target
	// revalidation still need their raw evidence to keep the reading ancestry
	// stable.
	ContextSource map[string]int
	// DecorationSource holds member indices, never a single action target.
	DecorationSource map[string][]int
	// Crops contains only expanded compact leaves of this exact candidate.
	Crops map[string]protocol.Bounds
}

// Projector builds the public tree and keeps conservative ref continuity.
type Projector interface {
	Build(capture *device.Capture) (*Projection, error)
	// Candidate projects one capture without publishing it as the new
	// continuity state. The returned commit function publishes exactly that
	// candidate; a discarded candidate leaves ref numbering untouched, so a
	// rejected acquisition never shifts the refs of a later published tree.
	Candidate(ctx context.Context, capture *device.Capture, history []*Projection) (*Projection, func(), error)
	// Preview projects a candidate frame without advancing ref continuity, so
	// a settle sample never shifts the refs of already published observations.
	Preview(capture *device.Capture) (*Projection, error)
	Reset()
}

// Differ computes the fixed-baseline delta of the public read representation.
type Differ interface {
	Diff(baseID string, base, current *protocol.ReadTree) (*protocol.ReadDelta, error)
}

// ImageEncoder turns one source image into the single bounded output image.
// It is a pure algorithm: it performs no device I/O and publishes nothing. The
// returned metadata carries the actual output size, MIME type and source read
// start; the engine alone decides whether the image belongs to an observation.
type ImageEncoder interface {
	Encode(source device.ImageSource, display device.Display, maxLongSide, quality, maxBytes int) (*protocol.ImageMeta, []byte, error)
}

// CropEncoder is an optional capability. A local request must never fall back
// to the full-screen encoder.
type CropEncoder interface {
	EncodeCrop(source device.ImageSource, display device.Display, crop protocol.Bounds, maxLongSide, quality, maxBytes int) (*protocol.ImageMeta, []byte, error)
}

// Option customizes engine capabilities that are not part of every test.
type Option func(*Engine)

// WithImageEncoder supplies the pure image encoder used by observe/act when
// the caller asked for an image.
func WithImageEncoder(enc ImageEncoder) Option {
	return func(e *Engine) { e.imaging = enc }
}

// Engine is the single authority. All exported methods are safe for concurrent
// use; device I/O always happens outside the state lock.
type Engine struct {
	registration       uint64
	evidence           *evidenceSlot
	evidenceGeneration uint64
	scheduleSeq        uint64
	readFIFO           readQueue
	preview            previewState
	previewProbe       *previewProbe
	cfg                Config
	log                *eventlog.Logger
	dev                Device
	store              Store
	projector          Projector
	projectorFactory   func() Projector
	differ             Differ
	imaging            ImageEncoder
	visualSampler      VisualSampler
	watchEncoder       WatchEncoder
	// actWatchEncode is the single bounded in-flight encode slot of act burst
	// contact sheets. A busy slot fails the new burst instead of queueing.
	actWatchEncode   chan struct{}
	actWatchSlotOnce sync.Once

	mu                sync.Mutex
	persistScheduleMu sync.Mutex
	persistMu         sync.Mutex // serializes snapshot + Save, never held with state I/O
	messagePersistMu  sync.Mutex // serializes message-box snapshot + Save
	messageStore      MessageStore

	startedAt                 time.Time
	blockedReason             string // permanent blocker (corrupt ledger)
	recovering                bool
	recovery                  *Ledger // original ledger evidence being resolved
	recoveryReason            string
	recoveryLoading           bool
	recoveryRunning           bool
	deviceReady               bool
	deviceRootAvailable       bool
	deviceGeneration          device.TransportGeneration
	deviceGenerationDone      <-chan struct{}
	deviceLinkLost            bool
	deviceIdentityRevision    uint64
	ui                        *uiDispatchState
	legacyUI                  *LedgerUICheckpoint
	uiCheckpointReady         bool
	executionEvidenceRevision uint64
	uiReconciling             bool

	app           appState
	appNotify     chan struct{}
	statusWaiters map[chan struct{}]struct{}
	stopEventSeq  uint64
	install      installAttempt

	commands           []*appCommand
	closeAttempted     map[displayOwner]bool
	stopBoundary       *stopBoundaryState
	stopSeqByApp       map[string]int64
	closed             map[string]time.Time
	closedOrder        []string
	closedKnown        map[string]bool
	retired            []*retiredState
	droppedUnconfirmed uint64
	persistRunning     bool
	persistRequested   bool
	maintenanceCancel  context.CancelFunc
	maintenanceOwner   *cleanupState

	session     *sessionState
	lastSession *sessionState
	// baselines is the bounded pool of confirmed full observations a delta may
	// be expressed against. Every entry stays retained in observations, so a
	// published delta base can always be read back with inspect. Entries are
	// immutable and ordered by Revision descending (newest first).
	baselines []*baselineState
	// activeBaselineID controls span and tie-breaking only. It is set when the current full observation is
	// confirmed or a delta is published against it, cleared when a full is
	// published or the session is rebuilt.
	activeBaselineID string
	current          *observationState
	observations     map[string]*observationState
	operations       map[string]*operationState
	work             *workState
	cleanup          *cleanupState
	// shell is the current managed runner ownership. It keeps ordinary
	// admission closed only until its bounded confirmation deadline.
	shell        *shellState
	shellProbing bool // shellOrphan is the single slot holding a chain that was closed out as
	// unconfirmed. It no longer blocks admission; it keeps the identity so the
	// closure chain may try one more exact termination and so no physical fact
	// is reported as confirmed. A newer closed-out chain replaces it.
	shellOrphan *shellState

	nextObservation int64
	nextOperation   int64
	nextCommand     int64
	nextSession     int64
	nextMessage     int64
	nextHudID       int64
	nextHudSeq      int64

	// shortInstanceTag is the 4-digit decimal prefix of every visible O/P
	// identity of this process (for example "4821"). It is derived from
	// cfg.ServiceInstanceID, which itself stays the full 36-character UUID the
	// control App validates, and it is fixed for the lifetime of the process:
	// only the startup recovery, before the first identity is allocated, may
	// move it off a tag an older generation already used.
	shortInstanceTag string

	// messages is the bounded message queue behind notify. It never reaches the
	// ledger and holds no execution authority.
	messages           []messageState
	messageBytes       int
	messageSaveFailing bool
	appsCache          *appListCache
	// transfers is the root-level task transfer protection pool. Every cleanup
	// candidate, live-scan adoption and late recheck consults it before a delete.
	transfers []*transferState
	// lastBootID is the last proven device boot identity. It lets the short
	// state lock recycle transfers of an older boot without device I/O.
	lastBootID string

	lastControl        *protocol.ControlView
	lastFingerprint    *controlComparable
	controlRev         int64
	controlStaleLogged bool
	ledgerUnsafe       bool

	// The cached UTC offset of the phone's most recently accepted idle
	// calibration. It only formats public timestamps: expiry, duration and
	// monotonic decisions never read it. It is memory only, so a restarted
	// service falls back to UTC until the App sends a new sample.
	utcOffsetMinutes    int
	utcOffsetValid      bool
	utcOffsetAcceptedAt time.Time

	shuttingDown bool
	shutdownOnce sync.Once
	tickerDone   chan struct{}
	wg           sync.WaitGroup
}

type appState struct {
	InstanceID      string
	Version         string
	Mode            string
	ModeGeneration  string
	ModeReady       bool
	StopReady       bool
	Notifications   bool
	Background      bool
	Power           *bool
	Keyguard        *bool
	Primary         *device.Display
	Display         *device.Display
	DisplayRaw      *protocol.AppDisplay
	LastSync        time.Time
	StopPending     *protocol.AppStopPending
	ContractMatched bool
	// InputGeneration is the App's local input-authority generation. It is
	// frozen into each work slot; a missing value disables coordinate
	// gestures for that App instance.
	InputGeneration string
}

type sessionState struct {
	diagnostics *diagLedger
	Projector   Projector
	Origin      string
	Agent       string
	Mode        string
	State       string
	StartedAt   time.Time
	ExpiresAt   time.Time
	EndedAt       time.Time
	Reason        string
	StoppedByUser bool
	Display       device.Display
	// lastAppGeometry is the geometry the control App last reported during the
	// active session. Only a real change against it is allowed to write
	// pendingAppGeometry, so a stale in-flight heartbeat can never roll a
	// freshly published frame geometry back.
	lastAppGeometry device.Display
	// pendingAppGeometry holds an App-reported geometry waiting for the current
	// work position to be released. It is memory only and is cleared when a
	// frame publishes its own authority.
	pendingAppGeometry *device.Display
	AppInstanceID      string
	ModeGeneration     string
	Epoch              int64
	Revision           int
	CreateCommand      string
	CreateResult       *bool
	CreateDispatched   *bool
	CreateDelivered    bool
	DisplayLost        bool
	CreateError        string
	ExpireTimer        *time.Timer
	CleanupStarted     bool
	ExecutionUnknown   bool // diagnostic projection; the input window and shell own the barriers
	InputIdentity      device.BootIdentity
	// UIAnchorDurable records that this active session already wrote a valid
	// may-dispatch UI anchor to the recovery ledger. While the anchor matches
	// the current display generation and execution identity, a later ordinary
	// UI dispatch reuses it instead of writing the ledger again. The fields are
	// memory only: they are never serialized and a restarted process rebuilds
	// them from the recovered ledger facts.
	UIAnchorDurable    bool
	UIAnchorDisplayGen string
	UIAnchorIdentity   device.BootIdentity
	// Tasks is the virtual-session window registry. It is a cache rebuilt from
	// live task reads, keyed by task id; primary sessions never populate it.
	Tasks []taskEntry
	// CloseEligibilities grants short-lived package authorization after close.
	// It is local to this session and never written to the recovery ledger.
	CloseEligibilities []closeEligibility
	recentClosures     []recentClosure
	// LastWork is the most recently finished ordinary operation of this
	// session. It is in-memory only and cleared together with the session.
	LastWork *controlLastWork
	// hudEvents is the bounded in-memory preview HUD ring buffer of this
	// virtual session. It never enters ControlView, eventlog or the ledger.
	hudEvents []protocol.PreviewHudEvent
}

type baselineState struct {
	ObservationID string
	Origin        string
	Revision      int
	CapturedAt    time.Time
	// DisplayID and DisplayGeneration bind the entry to the target display its
	// public ref continuity belongs to. A baseline captured for a different
	// display (for example after a display generation change) must never take
	// part in historical recovery or delta selection.
	DisplayID         int
	DisplayGeneration string
	// Screen is the public geometry of the confirmed full observation. A delta
	// may only be expressed against a baseline with the same screen geometry.
	Screen device.Display
	// Tree is the confirmed compact public read tree that a delta of this
	// baseline is expressed against. The complete internal snapshot stays with
	// its retained observation.
	Tree *protocol.ReadTree
}

type observationState struct {
	frame               *diagFrame
	source              protocol.DiagnosisSource
	sourceSeq, claimSeq uint64
	// Set only on the request-local admission copy, never on a published O.
	planningStopped   func() bool
	SessionSnapshot   *protocol.Session
	CleanupSnapshot   *protocol.Cleanup
	ID                string
	Origin            string
	Revision          int
	Agent             string
	SessionEpoch      int64
	DisplayID         int
	DisplayGeneration string
	CapturedAt        time.Time
	ActionableUntil   time.Time
	Quality           *protocol.Quality
	Screen            device.Display
	Foreground        device.Foreground
	Projection        *Projection
	// Compact is the published compact read tree of this observation and Cost
	// is the internal accounting size of its snapshot. Both are immutable.
	Compact   *protocol.ReadTree
	Cost      int
	Status    string
	ClaimedBy string
	RetiredAt time.Time
	Full      bool
	Error     *protocol.Error
}

type operationState struct {
	diag diagOperation
	// RequestID and ObservationID are in-memory correlation identifiers for
	// structured event logging. Neither appears on the wire or in the ledger.
	RequestID          string
	ObservationID      string
	evidenceGeneration uint64
	evidenceReference  string
	schedule           scheduleState
	readEpoch          uint64
	readInstance       string
	SessionSnapshot    *protocol.Session
	CleanupSnapshot    *protocol.Cleanup
	KnownOutcome       string
	ID                 string
	Agent              string
	Kind               string
	// AppKind identifies the app branch even when no terminal summary exists.
	AppKind string
	// App is the in-memory snapshot committed with a mutating app terminal.
	App     *protocol.AppView
	State   string
	Phase   string
	Outcome string
	Error   *protocol.Error
	// HTTPStatus is the phase-specific transport status hint for this
	// operation error; it never appears on the wire.
	HTTPStatus    int
	SessionOrigin string
	CreatedAt     time.Time
	FinishedAt    time.Time
	// Reference is the kind of reference the request already used ("O"/"P").
	// It is a planning fact only: it never grants authority.
	Reference string
	// ActAction is the semantic act branch recorded before the work position
	// is taken ("scroll"). It is the only extra fact status(P) needs to know
	// that a retained P was a controlled-scroll attempt. It is never overwritten.
	ActAction string
	// SettleAction is the fixed post-observation convergence classification of
	// this act (settleActionAct/Gesture/TextWrite/KeyEdit). It is copied onto the
	// work position at admission and never appears on the wire.
	SettleAction string
	// Effect is the bounded scroll-effect fact committed before the operation
	// finishes. A frozen/finished operation never accepts a later value; the
	// view projects unknown for a retained scroll fact without one.
	Effect *protocol.Effect
	// Claimed records the one-way ready->claimed transition of this operation.
	// It outlives the work position so status(P) can replay the same plan.
	Claimed bool
	// Delivered records that this operation published the frame its rejected
	// revalidation had already read. Nothing was dispatched; the delivered
	// observation is what makes the next step retry instead of observe. It is a
	// planning fact only and never grants authority.
	Delivered bool
	// InputState is the explicit observation usability a path knows but cannot
	// derive from code and claim alone (start's first observation). It is
	// consumed once, when the operation finishes.
	InputState string
	// rec holds bounded scalar, enum and validated-ID recovery facts. First
	// responses, duplicate P replays, status(P) and frozen terminals always
	// derive recovery dynamically from rec plus live engine state.
	rec opRecoveryRecord
	// Wait is the bounded condition-wait outcome of this operation. It is
	// written once, before the operation finishes, and a duplicate P or
	// status(P) republishes it without an observation.
	Wait *protocol.WaitResult
	// Watch holds the committed summary. The image belongs to the first reply.
	Watch *protocol.WatchResult
	// ActWatchRequested and its plan record an act that asked for the
	// post-action burst. They are fixed at admission.
	ActWatchRequested bool
	ActWaitRequested  bool
	ActWatchFPS       float64
	ActWatchFrames    int
	// ActWatchAccepted records the separate sampling-phase admission after the
	// complete action was confirmed. It decides not_started versus failed when
	// the burst phase is closed by STOP, end or the work deadline.
	ActWatchAccepted bool
	// ActWatch is the frozen bounded burst fact. The image belongs to the first
	// valid delivery only; duplicate P and status(P) replay this object.
	ActWatch *protocol.ActWatchResult
	// Shell is the frozen managed-shell view of an operation that ended at the
	// work deadline. A normal shell finish returns its view directly and does
	// not persist it here; a frozen view is replayed by status(P) without
	// guessing a later physical fact.
	Shell *protocol.ShellView
	// TextStage is the private cumulative primitive evidence of one claimed
	// text action (both auto_submit branches). TextInput is its public immutable
	// snapshot for auto-submit requests.
	TextStageAutoSubmit bool
	TextStage           *textStage
	TextInput           *protocol.TextInputView
	// AutoRecovery records the recovery that reached the act dispatch gate.
	AutoRecovery    *protocol.AutoRecoveryView
	Warnings        []protocol.WarningView
	PendingWarnings []protocol.WarningView
	// Activity is the bounded user-facing projection of this operation. It is
	// built from safe facts only, before the work position is taken.
	Activity controlActivity
	// EnteredWork records that this operation actually held a work position.
	// It lets a session-ended terminal still report its own confirmed summary
	// while rejecting late static rejections that never entered.
	EnteredWork bool
	// LastWorkRecorded makes the terminal summary write idempotent.
	LastWorkRecorded bool
}

type workState struct {
	dispatchWarnings []protocol.WarningView
	// Only accessed by the action goroutine. Never copied into an O or P.
	visual *actVisual
	// SettleAnchor is the non-persisted dispatch-confirmation time that
	// settleCapture deducts from InitialDelay.
	SettleAnchor time.Time
	transition   appTransition
	// Only the owning act goroutine switches stages, under mu. The old
	// dispatch context keeps its own deadline. STOP cancels both children.
	actRoot      context.Context
	actReadOnly  bool
	Projector    Projector
	Deadline     time.Time
	RevokedAt    time.Time
	OperationID  string
	Agent        string
	Kind         string
	Phase        string
	SessionEpoch int64
	// SessionOrigin is the original session identity of this work. A settle
	// decision compares it with the live session before any renewal.
	SessionOrigin string
	Start         time.Time
	Revoked       bool
	Ctx           context.Context
	Cancel        context.CancelFunc
	// Dispatched marks the one-way admission-to-dispatch transition. Only work
	// that crossed this boundary may renew the ordinary session lease on
	// settlement; a pre-dispatch rejection never extends the lease.
	Dispatched bool
	// ProtectionUntil is the temporary effective session expiry of a managed
	// shell work slot. It is cleared exactly once at settlement.
	ProtectionUntil time.Time
	Settled         bool
	// Parent is the caller's request context for work that stays bound to its
	// request (snap and watch). It is nil for work whose context is internal.
	Parent context.Context
	// Display is the session-bound display snapshot for snap and watch. It
	// supplies the image geometry and the commit-time binding check.
	Display  device.Display
	ClaimedO string
	// DispatchUnknown records input that may have reached Android without a
	// confirmed completion. Session cleanup stays unconfirmed while set.
	DispatchUnknown   bool
	inputReturnedAt   time.Time
	completionUnknown bool
	uncertain         *uncertainDelivery
	UIStep            uint64
	UI                *uiDispatchState
	// Activity is the request-local control projection copied at admission.
	Activity controlActivity
	// SettleAction selects the act post-observation settle tier. Empty means the
	// phase alone decides.
	SettleAction string
	// GestureSettle is the dispatch-time evidence of a confirmed scroll or
	// swipe. It is written once after the dispatch receipt and cleared when
	// the post observation is taken; a settle comparison never grants input.
	GestureSettle *gestureSettleClue
	// InputGeneration is the App input generation frozen at admission. A
	// coordinate gesture is dispatched only with this exact value.
	InputGeneration string
}

type displayOwner struct {
	appInstance string
	displayID   int
	generation  string
}

type appCommand struct {
	Command     protocol.AppCommand
	RequestedAt time.Time
	DeliveredAt time.Time
	Result      *bool
	ErrorCode   string
	Kind        string
	AppInstance string
	// Ready is false between the durable intent and the successful root helper
	// bootstrap; the command is never delivered before it is true.
	Ready bool
}

type stopBoundaryState struct {
	AppInstanceID string
	Seq           int64
	AcceptedAt    time.Time
	State         string // revoked / recorded
}

type cleanupState struct {
	State     string
	Execution string
	Tasks     string
	Recents   string
	Display   string
	Reason    string
	// ExecReason attributes uncertainty without allowing one source to clear
	// another. Checked task IDs carry only original physical closure evidence.
	ExecReason            string
	StartedAt             time.Time
	Error                 *protocol.Error
	done                  chan struct{}
	checkedTaskIDs        []int
	evidenceRevision      uint64
	needsExecutionRecheck bool
}

// New constructs an engine with the real monotonic clock.
func New(cfg Config, log *eventlog.Logger, dev Device, st Store, projector Projector, differ Differ, opts ...Option) *Engine {
	e := &Engine{
		cfg:              cfg,
		log:              log,
		dev:              dev,
		store:            st,
		projector:        projector,
		differ:           differ,
		startedAt:        time.Now(),
		shortInstanceTag: strconv.Itoa(deriveShortInstanceTag(cfg.ServiceInstanceID)),
		appNotify:        make(chan struct{}),
		closeAttempted:   map[displayOwner]bool{},
		stopSeqByApp:     map[string]int64{},
		closed:           map[string]time.Time{},
		closedKnown:      map[string]bool{},
		observations:     map[string]*observationState{},
		operations:       map[string]*operationState{},
		tickerDone:       make(chan struct{}),
		actWatchEncode:   make(chan struct{}, 1),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}
	return e
}

// InstanceID returns this service instance identity.
func (e *Engine) InstanceID() string { return e.cfg.ServiceInstanceID }

// Availability returns the current control availability projection.
func (e *Engine) Availability() (string, string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	state, reason := e.availabilityLocked(time.Now())
	return state, reason
}

func (e *Engine) availabilityLocked(now time.Time) (string, string) {
	if e.blockedReason != "" {
		return AvailabilityBlocked, e.blockedReason
	}
	if e.ledgerUnsafe {
		return AvailabilityBlocked, "ledger_unavailable"
	}
	if e.deviceDisconnectedLocked() {
		return AvailabilityRecovering, protocol.CodeDeviceUnavailable
	}
	if e.recovering || e.recovery != nil {
		if e.recoveryReason != "" {
			return AvailabilityRecovering, e.recoveryReason
		}
		return AvailabilityRecovering, "recovery_pending"
	}
	if e.session != nil && e.session.State != SessionEnded {
		if e.shellBarrierLocked(e.shell, now) {
			return AvailabilityRecovering, "shell_pending"
		}
	}
	if !e.deviceReady {
		return AvailabilityRecovering, protocol.CodeDeviceUnavailable
	}
	// The control foundation also requires the paired App's local stop/mode
	// facts. This is not device idleness: an active session can coexist.
	if e.app.LastSync.IsZero() {
		return AvailabilityRecovering, "control_sync_pending"
	}
	if !e.app.Background || !e.app.Notifications || !e.app.StopReady {
		return AvailabilityBlocked, protocol.CodeStopUnavailable
	}
	if !e.app.ModeReady {
		return AvailabilityBlocked, protocol.CodeModeNotSelected
	}
	if e.app.Power != nil && !*e.app.Power {
		return AvailabilityBlocked, protocol.CodeDeviceNotAwake
	}
	if e.app.Keyguard != nil && *e.app.Keyguard {
		return AvailabilityBlocked, protocol.CodeDeviceLocked
	}
	return AvailabilityReady, ""
}

// setDeviceReadyForTest records the reversible readiness state of an already
// active test session. Production readiness changes only through
// SetDeviceGenerationReady and HandleDeviceDisconnected.
func (e *Engine) setDeviceReadyForTest(ready bool) {
	e.mu.Lock()
	if e.deviceReady != ready {
		e.deviceIdentityRevision++
	}
	e.deviceReady = ready
	if !ready && e.session != nil {
		e.session.InputIdentity = device.BootIdentity{}
	}
	e.broadcastAppLocked()
	e.mu.Unlock()
}

func (e *Engine) appFreshLocked(now time.Time) bool {
	return !e.app.LastSync.IsZero() && now.Sub(e.app.LastSync) <= e.cfg.AppFreshness
}

func (e *Engine) appReadyLocked(now time.Time) (bool, string) {
	if !e.appFreshLocked(now) {
		return false, protocol.CodeControlUnavailable
	}
	if !e.app.Background || !e.app.Notifications || !e.app.StopReady {
		return false, protocol.CodeStopUnavailable
	}
	if !e.app.ModeReady {
		return false, protocol.CodeModeNotSelected
	}
	if e.app.Power != nil && !*e.app.Power {
		return false, protocol.CodeDeviceNotAwake
	}
	if e.app.Keyguard != nil && *e.app.Keyguard {
		return false, protocol.CodeDeviceLocked
	}
	switch e.app.Mode {
	case "virtual":
		return true, ""
	case "primary":
		if e.app.Primary == nil || e.app.Primary.ID != 0 {
			return false, protocol.CodeDisplayUnavailable
		}
		if e.app.ModeGeneration == "" || e.app.Primary.Generation != e.app.ModeGeneration {
			return false, protocol.CodeModeNotSelected
		}
		return true, ""
	default:
		return false, protocol.CodeModeNotSelected
	}
}

// canStartLocked is the full start admission gate including the work position.
func (e *Engine) canStartLocked(now time.Time) (bool, string) {
	if e.install.held {
		return false, protocol.CodeDeviceBusy
	}
	if e.deviceDisconnectedLocked() {
		_, reason := e.availabilityLocked(now)
		return false, reason
	}
	if e.readFIFO.busy() || e.work != nil && !(e.work.Revoked && !e.work.RevokedAt.IsZero() && !now.Before(e.work.RevokedAt.Add(retirementHandover))) {
		return false, protocol.CodeDeviceBusy
	}
	return e.canStartStateLocked(now)
}

// canStartStateLocked checks everything except the caller's own work position.
// Start holds the position while creating the session, so its second admission
// check must use this variant.
func (e *Engine) canStartStateLocked(now time.Time) (bool, string) {
	if e.install.held {
		return false, protocol.CodeDeviceBusy
	}
	state, reason := e.availabilityLocked(now)
	if state != AvailabilityReady {
		return false, reason
	}
	if e.session != nil {
		if e.session.State != SessionEnded {
			return false, protocol.CodeSessionExists
		}
	}
	ready, why := e.appReadyLocked(now)
	if !ready {
		return false, why
	}
	if e.app.StopPending != nil || e.stopPendingLocked() {
		return false, protocol.CodeStopped
	}
	if e.app.InstanceID == "" {
		return false, protocol.CodeControlUnavailable
	}
	return true, ""
}

func (e *Engine) stopPendingLocked() bool {
	if e.stopBoundary == nil {
		return false
	}
	// A new start requires a sync from the current App instance after the stop
	// boundary was accepted and no pending intent remains.
	if !e.app.LastSync.After(e.stopBoundary.AcceptedAt) {
		return true
	}
	return e.stopSeqByApp[e.app.InstanceID] > 0 && e.app.StopPending != nil
}

// broadcastAppLocked wakes everyone waiting for a control-App change, and also
// wakes status waiters since control/app/work changes affect status readiness.
func (e *Engine) broadcastAppLocked() {
	close(e.appNotify)
	e.appNotify = make(chan struct{})
	e.broadcastStatusLocked()
}

func (e *Engine) appChangeLocked() <-chan struct{} { return e.appNotify }

// broadcastStatusLocked wakes every goroutine waiting inside status(wait_ms>0).
// Each waiter owns a buffered per-waiter channel so idle engines never allocate
// or close shared channels across synctest bubbles. The caller holds e.mu.
func (e *Engine) broadcastStatusLocked() {
	for ch := range e.statusWaiters {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// registerStatusWaiterLocked registers one per-waiter notification channel for
// status(wait_ms>0). The caller holds e.mu.
func (e *Engine) registerStatusWaiterLocked(ch chan struct{}) {
	if e.statusWaiters == nil {
		e.statusWaiters = make(map[chan struct{}]struct{})
	}
	e.statusWaiters[ch] = struct{}{}
}

// unregisterStatusWaiterLocked removes one status waiter channel. The caller
// holds e.mu.
func (e *Engine) unregisterStatusWaiterLocked(ch chan struct{}) {
	delete(e.statusWaiters, ch)
}

// StartClock starts the bounded housekeeping ticker. It expires sessions and
// observations and drives recovery checks without holding any device lock.
func (e *Engine) StartClock() {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				e.housekeeping(context.Background())
			case <-e.tickerDone:
				return
			}
		}
	}()
}

func (e *Engine) housekeeping(ctx context.Context) {
	now := time.Now()
	e.mu.Lock()
	prune := e.pruneTransfersLocked(now, e.lastBootID)
	var expired *sessionState
	var expiredCleanup *cleanupState
	// A work deadline freezes only its own operation and releases the work
	// position. It is not a session fact: the session, every observation and
	// the closure stay untouched.
	if e.work != nil && !e.work.Deadline.IsZero() && !now.Before(e.work.Deadline) {
		work := e.work
		e.detachWorkLocked(work)
		e.log.Event(eventlog.Info, "work.detached",
			eventlog.Str("operation_id", work.OperationID), eventlog.Str("phase", "work_deadline"))
	}
	e.detachRetiredLocked(now)
	if !e.app.LastSync.IsZero() && !e.appFreshLocked(now) && !e.controlStaleLogged {
		e.controlStaleLogged = true
		if e.log != nil {
			fields := []eventlog.Field{
				eventlog.Str("app_instance", e.app.InstanceID),
				eventlog.Str("mode", e.app.Mode),
				eventlog.Bool("stop_ready", e.app.StopReady),
				eventlog.Str("reason", "stale_timeout"),
			}
			if e.app.Keyguard != nil {
				fields = append(fields, eventlog.Bool("locked", *e.app.Keyguard))
			}
			if e.app.Power != nil {
				fields = append(fields, eventlog.Bool("interactive", *e.app.Power))
			}
			e.log.Event(eventlog.Warn, "control.app.changed", fields...)
		}
	}
	if e.session != nil && e.session.State != SessionEnded && !now.Before(e.effectiveSessionExpiryLocked()) {
		expired = e.revokeSessionLocked("lease_expired", now)
		// Retire in the same transition so an unrelated snapshot taken between
		// the clock decision and the closure chain cannot drop the session.
		expiredCleanup = e.beginCleanupLocked(expired, "lease_expired")
	}
	for _, obs := range e.observations {
		if obs.Status == ObservationReady && now.After(obs.ActionableUntil) {
			obs.Status = ObservationExpired
		}
	}
	e.pruneClosedLocked(now)
	needsRecovery := e.recovery != nil
	// An unresolved managed chain is re-probed from the bounded clock, never
	// from the request path, so a natural end does not keep admission closed.
	// Once its confirmation budget is spent the chain is closed out as
	// unconfirmed: the barrier opens and the identity moves to the orphan slot.
	var closeShell *shellState
	if run := e.shell; run != nil && !run.settled() &&
		!now.Before(e.shellBarrierLimit(run)) {
		closeShell = run
	}
	probeShell := closeShell == nil && e.shell != nil && !e.shell.settled() && e.work == nil &&
		!e.shellProbing && !e.shuttingDown
	if probeShell {
		e.wg.Add(1)
	}
	e.mu.Unlock()
	e.logTransferPrune(prune)
	if expired != nil {
		e.launchPreparedCleanup(expired, expired.Reason, expiredCleanup)
	}
	if closeShell != nil {
		e.closeOutUnresolvedShell(closeShell)
	}
	if probeShell {
		go func() { defer e.wg.Done(); e.confirmUnresolvedShell(ctx) }()
	}
	if needsRecovery {
		e.driveRecovery(ctx)
	}
	e.mu.Lock()
	token := e.ui
	retryUI := token != nil && token.record.State != uiStateMayDispatch && !token.durable && !token.saving && e.work == nil && !e.shuttingDown
	if retryUI {
		e.wg.Add(1)
	}
	e.mu.Unlock()
	if retryUI {
		go func() { defer e.wg.Done(); e.persistUIReceipt(token) }()
	}
	e.launchExecutionCleanupRecheck()
	e.retryLedgerSave()
}

// Shutdown closes ordinary admission, revokes the original session, starts the
// independent bounded closure and waits for accepted background work. It never
// reports cleanup=complete merely because the process exits.
func (e *Engine) Shutdown(ctx context.Context) {
	e.shutdownOnce.Do(func() { close(e.tickerDone) })
	e.mu.Lock()
	e.shuttingDown = true
	if e.evidence != nil {
		e.removeEvidenceLocked(e.evidence)
	}
	e.stopReadsLocked(time.Now())
	var session *sessionState
	var cleanup *cleanupState
	if e.session != nil && e.session.State != SessionEnded {
		session = e.revokeSessionLocked("service_shutdown", time.Now())
		cleanup = e.beginCleanupLocked(session, "service_shutdown")
	}
	e.broadcastAppLocked()
	e.mu.Unlock()
	if session != nil && cleanup != nil {
		e.launchPreparedCleanup(session, "service_shutdown", cleanup)
	}
	done := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
	saveCtx, cancel := context.WithTimeout(context.Background(), e.cfg.LedgerTimeout)
	defer cancel()
	_ = e.persistSync(saveCtx)
}

// revokeSessionLocked ends the session, retires the ready observation and
// cancels any work. It must not perform I/O or wait.
func (e *Engine) revokeSessionLocked(reason string, now time.Time) *sessionState {
	session := e.session
	if session == nil || session.State == SessionEnded {
		return session
	}
	e.preemptPreviewLocked()
	e.preview = previewState{}
	session.State = SessionEnded
	session.hudEvents = nil
	e.cancelReadsLocked(session, nil)
	session.CloseEligibilities = nil
	session.recentClosures = nil
	session.EndedAt = now
	session.Reason = reason
	if e.log != nil {
		level := eventlog.Warn
		if reason == "client_end" {
			level = eventlog.Info
		}
		e.log.Event(level, "session.end",
			eventlog.Str("origin", session.Origin),
			eventlog.Str("reason", reason),
			eventlog.Str("mode", session.Mode),
			eventlog.Int("display_id", session.Display.ID))
	}
	if session.ExpireTimer != nil {
		session.ExpireTimer.Stop()
	}
	if e.current != nil && e.current.Status == ObservationReady {
		e.current.Status = ObservationRetired
		e.current.RetiredAt = now
	}
	if session.CreateCommand != "" && session.CreateResult == nil {
		e.enqueueCancelCreateCommandLocked(session.CreateCommand, session.AppInstanceID, now)
	}
	e.removeCommandLocked(session.CreateCommand)
	if e.work != nil {
		e.work.Revoked = true
		e.work.RevokedAt = now
		if e.work.Cancel != nil {
			e.work.Cancel()
		}
	}
	if isUserStopReason(reason) {
		session.StoppedByUser = true
	}
	e.broadcastStatusLocked()
	return session
}

// touchSessionLocked preserves an existing long lease while filling ordinary
// activity's shorter window. Explicit keepalive instead replaces the expiry.
func (e *Engine) touchSessionLocked(now time.Time) {
	e.extendSessionLocked(now, e.cfg.ActivityLeaseDuration)
}

// extendSessionLocked renews only valid accepted activity, never queries,
// rejections or expired sessions. The ordinary expiry is monotonic: another
// window only raises a shorter remaining lease and never shortens a longer one.
func (e *Engine) extendSessionLocked(now time.Time, ttl time.Duration) {
	if e.session == nil || e.session.State != SessionActive || !e.liveSessionBeforeDeadlineLocked(e.session, now) {
		return
	}
	if next := now.Add(ttl); next.After(e.session.ExpiresAt) {
		e.session.ExpiresAt = next
		e.broadcastStatusLocked()
	}
}

// renewAdmittedActivityLocked fills the ordinary activity window for one
// already admitted request. The caller holds e.mu, and the expected session and
// work ownership are re-proved at this instant so a reference that stopped
// naming the caller's current live session during admission never renews it.
func (e *Engine) renewAdmittedActivityLocked(expected *sessionState, work *workState, now time.Time) *protocol.APIError {
	if work == nil || work.Revoked || e.work != work {
		return protocol.NewError(409, protocol.CodeStopped, "原会话已撤销")
	}
	if expected == nil || e.session != expected || expected.State != SessionActive {
		return protocol.NewError(409, protocol.CodeSessionEnded, "原会话已结束")
	}
	if !e.liveSessionBeforeDeadlineLocked(expected, now) {
		return protocol.NewError(409, protocol.CodeSessionExpired, "原会话已过期")
	}
	e.extendSessionLocked(now, e.cfg.ActivityLeaseDuration)
	return nil
}

// renewCurrentSessionLocked renews only a reference that resolved to this
// engine's current, active and still live session. A query on a retired,
// expired or foreign record is a normal read and never extends a lease.
func (e *Engine) renewCurrentSessionLocked(session *sessionState, now time.Time) bool {
	if session == nil || session != e.session || session.State != SessionActive ||
		!e.liveSessionBeforeDeadlineLocked(session, now) {
		return false
	}
	e.extendSessionLocked(now, e.cfg.ActivityLeaseDuration)
	return true
}

// Short instance tag policy. A visible observation identity is
// "O" + tag + "_" + sequence and a visible operation identity is
// "P" + tag + "_" + sequence, so the tag stays a fixed 4-digit decimal number
// without leading zeros while the durable service identity remains a full
// UUID. "O4821_85" therefore stays short without losing restart distinction.
const (
	shortInstanceTagMin  = 1000
	shortInstanceTagMax  = 9999
	shortInstanceTagSpan = shortInstanceTagMax - shortInstanceTagMin + 1
)

// deriveShortInstanceTag maps one service instance identity to its 4-digit O/P
// tag. A non-empty identity is hashed, so one instance keeps one tag for its
// whole lifetime and two different instances almost always differ. An empty
// identity draws a uniform random tag in [1000, 9999], falling back to
// wall-clock entropy when the random source is unavailable.
func deriveShortInstanceTag(instanceID string) int {
	if instanceID != "" {
		sum := sha256.Sum256([]byte(instanceID))
		return int(binary.BigEndian.Uint32(sum[0:4])%shortInstanceTagSpan) + shortInstanceTagMin
	}
	var entropy [8]byte
	if _, err := rand.Read(entropy[:]); err == nil {
		return int(binary.BigEndian.Uint64(entropy[:])%shortInstanceTagSpan) + shortInstanceTagMin
	}
	return int(uint64(time.Now().UnixNano())%shortInstanceTagSpan) + shortInstanceTagMin
}

// instanceTagLocked returns the 4-digit O/P tag of this engine. It is fixed at
// construction and is only ever replaced by the startup recovery, before any
// identity has been allocated.
func (e *Engine) instanceTagLocked() string {
	if e.shortInstanceTag == "" {
		e.shortInstanceTag = strconv.Itoa(deriveShortInstanceTag(e.cfg.ServiceInstanceID))
	}
	return e.shortInstanceTag
}

// ObservationID allocation.
func (e *Engine) nextObservationIDLocked() string {
	e.nextObservation++
	return e.observationIDForSequenceLocked(e.nextObservation)
}

// previewObservationIDLocked returns the observation identity the next
// successful commit would allocate without consuming it. Tree-text byte
// measurements use this exact identity so their short delta base matches the
// published result.
func (e *Engine) previewObservationIDLocked() string {
	return e.observationIDForSequenceLocked(e.nextObservation + 1)
}

func (e *Engine) observationIDForSequenceLocked(sequence int64) string {
	return "O" + e.instanceTagLocked() + "_" + strconv.FormatInt(sequence, 10)
}

// Operation IDs generated by the service when the SDK did not supply one.
func (e *Engine) nextOperationIDLocked() string {
	e.nextOperation++
	return "P" + e.instanceTagLocked() + "_" + strconv.FormatInt(e.nextOperation, 10)
}

func (e *Engine) nextCommandIDLocked() string {
	// Display commands cross the App's Binder nonce boundary, so their identity
	// must be a UUID rather than a visible counter.
	return NewUUID()
}

// NewUUID returns a random RFC 4122 version 4 UUID string.
func NewUUID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	encoded := hex.EncodeToString(raw[:])
	return encoded[0:8] + "-" + encoded[8:12] + "-" + encoded[12:16] + "-" +
		encoded[16:20] + "-" + encoded[20:32]
}

// ValidateUUID reports whether value is a canonical lowercase UUID.
func ValidateUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, r := range value {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
				return false
			}
		}
	}
	return true
}

func (e *Engine) sessionViewLocked(session *sessionState) *protocol.Session {
	if session == nil {
		return nil
	}
	view := &protocol.Session{
		Origin:    session.Origin,
		State:     session.State,
		Mode:      session.Mode,
		Agent:     session.Agent,
		StartedAt: e.publicTimeLocked(session.StartedAt),
	}
	switch session.State {
	case SessionStarting, SessionActive:
		if session == e.session {
			view.ExpiresAt = e.publicTimeLocked(e.effectiveSessionExpiryLocked())
		} else {
			view.ExpiresAt = e.publicTimeLocked(session.ExpiresAt)
		}
	case SessionEnded:
		view.EndedAt = e.publicTimeLocked(session.EndedAt)
		view.Reason = session.Reason
	}
	return view
}

// effectiveSessionExpiryLocked returns the instant by which the live session is
// judged. A managed shell work slot holds a temporary protection until its
// single settlement; every other session keeps its ordinary lease.
func (e *Engine) effectiveSessionExpiryLocked() time.Time {
	if e.session == nil {
		return time.Time{}
	}
	expiry := e.session.ExpiresAt
	if e.work != nil && e.work.Kind == WorkShell && !e.work.Settled &&
		e.work.ProtectionUntil.After(expiry) {
		expiry = e.work.ProtectionUntil
	}
	return expiry
}

// liveSessionBeforeDeadlineLocked reports whether the given session is live at
// now. Only the current session can carry the temporary shell protection; a
// retired or snapshotted session keeps its own ordinary expiry.
func (e *Engine) liveSessionBeforeDeadlineLocked(session *sessionState, now time.Time) bool {
	if session == nil {
		return false
	}
	if session == e.session {
		return now.Before(e.effectiveSessionExpiryLocked())
	}
	return now.Before(session.ExpiresAt)
}

// publicTimeFormatter is one immutable offset snapshot for a projection built
// outside the state lock. Every timestamp of that projection uses the same
// value, while a later live view reads the then-current cache again.
type publicTimeFormatter struct {
	offsetMinutes int
	valid         bool
}

// publicTimeFormatter snapshots the cached phone offset.
func (e *Engine) publicTimeFormatterSnapshot() publicTimeFormatter {
	e.mu.Lock()
	defer e.mu.Unlock()
	return publicTimeFormatter{offsetMinutes: e.utcOffsetMinutes, valid: e.utcOffsetValid}
}

// format keeps the absolute instant and renders it with the cached phone
// offset. Without a calibration it falls back to UTC.
func (f publicTimeFormatter) format(t time.Time) string {
	return formatPublicTime(t, f.offsetMinutes, f.valid)
}

// publicTimeLocked formats one public timestamp with the current cached offset.
// The caller holds e.mu.
func (e *Engine) publicTimeLocked(t time.Time) string {
	return formatPublicTime(t, e.utcOffsetMinutes, e.utcOffsetValid)
}

// formatSeconds keeps the image metadata's existing whole-second precision
// while still rendering the cached phone offset.
func (f publicTimeFormatter) formatSeconds(t time.Time) string {
	return formatPublicTimeSeconds(t, f.offsetMinutes, f.valid)
}

// publicTimeSecondsLocked is formatSeconds with the current cache. The caller
// holds e.mu.
func (e *Engine) publicTimeSecondsLocked(t time.Time) string {
	return formatPublicTimeSeconds(t, e.utcOffsetMinutes, e.utcOffsetValid)
}

// formatPublicTimeSeconds renders one RFC 3339 instant with whole-second
// precision. Image metadata has always used this precision, so a calibration
// changes its offset without changing its fractional digits.
func formatPublicTimeSeconds(t time.Time, offsetMinutes int, valid bool) string {
	if t.IsZero() {
		return ""
	}
	if !valid {
		return t.UTC().Format(time.RFC3339)
	}
	return t.In(time.FixedZone("", offsetMinutes*60)).Format(time.RFC3339)
}

// formatPublicTime renders one RFC 3339 instant with a fixed-minute offset. The
// zero time keeps its empty projection.
func formatPublicTime(t time.Time, offsetMinutes int, valid bool) string {
	if t.IsZero() {
		return ""
	}
	if !valid {
		return t.UTC().Format(time.RFC3339Nano)
	}
	return t.In(time.FixedZone("", offsetMinutes*60)).Format(time.RFC3339Nano)
}

// formatTimeUTC is the private control projection convention: control sync,
// messages and the recovery ledger stay in UTC.
func formatTimeUTC(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func (e *Engine) cleanupViewLocked() *protocol.Cleanup {
	if e.cleanup == nil {
		return nil
	}
	return &protocol.Cleanup{
		State:     e.cleanup.State,
		Execution: e.cleanup.Execution,
		Tasks:     e.cleanup.Tasks,
		Recents:   e.cleanup.Recents,
		Display:   e.cleanup.Display,
		Error:     e.cleanup.Error,
	}
}

func (e *Engine) currentSessionViewLocked() *protocol.Session {
	if e.session == nil {
		return nil
	}
	return e.sessionViewLocked(e.session)
}

// findReferenceLocked classifies an O/P reference without side effects.
func (e *Engine) findReferenceLocked(ref string) (kind string, obs *observationState, op *operationState) {
	switch {
	case strings.HasPrefix(ref, "O"):
		return "O", e.observations[ref], nil
	case strings.HasPrefix(ref, "P"):
		return "P", nil, e.operations[ref]
	default:
		return "", nil, nil
	}
}

// observationTree returns the current committed tree of an observation.
func (o *observationState) tree() *protocol.Tree {
	if o == nil || o.Projection == nil {
		return nil
	}
	return o.Projection.Tree
}

// sessionByOriginLocked finds the current or most recently ended session.
func (e *Engine) sessionByOriginLocked(origin string) *sessionState {
	if origin == "" {
		return nil
	}
	if e.session != nil && e.session.Origin == origin {
		return e.session
	}
	for _, retired := range e.retired {
		if retired.session.Origin == origin {
			return retired.session
		}
	}
	if e.lastSession != nil && e.lastSession.Origin == origin {
		return e.lastSession
	}
	for _, op := range e.operations {
		if op.SessionOrigin == origin && op.SessionSnapshot != nil {
			return sessionFromSnapshot(op.SessionSnapshot, 0)
		}
	}
	return nil
}

// sessionByEpochLocked finds the session that owned an observation epoch.
func (e *Engine) sessionByEpochLocked(epoch int64) *sessionState {
	if e.session != nil && e.session.Epoch == epoch {
		return e.session
	}
	for _, retired := range e.retired {
		if retired.session.Epoch == epoch {
			return retired.session
		}
	}
	if e.lastSession != nil && e.lastSession.Epoch == epoch {
		return e.lastSession
	}
	for _, obs := range e.observations {
		if obs.SessionEpoch == epoch && obs.SessionSnapshot != nil {
			return sessionFromSnapshot(obs.SessionSnapshot, epoch)
		}
	}
	return nil
}

// addClosedLocked records one atomic closed-before-admission marker.
func (e *Engine) addClosedLocked(ref string, now time.Time) {
	if ref == "" {
		return
	}
	if _, exists := e.closed[ref]; !exists {
		e.closedOrder = append(e.closedOrder, ref)
	}
	e.closed[ref] = now
	for len(e.closedOrder) > 512 {
		oldest := e.closedOrder[0]
		e.closedOrder = e.closedOrder[1:]
		delete(e.closed, oldest)
		delete(e.closedKnown, oldest)
	}
	e.broadcastStatusLocked()
}

func (e *Engine) pruneClosedLocked(now time.Time) {
	keep := e.closedOrder[:0]
	for _, ref := range e.closedOrder {
		at, ok := e.closed[ref]
		if !ok || now.Sub(at) > e.cfg.MaxAcceptanceAge {
			delete(e.closed, ref)
			delete(e.closedKnown, ref)
			continue
		}
		keep = append(keep, ref)
	}
	if len(keep) != len(e.closedOrder) {
		e.closedOrder = keep
		e.broadcastStatusLocked()
		return
	}
	e.closedOrder = keep
}

// operationView builds the status(P) projection without new side effects.
func (e *Engine) operationViewLocked(op *operationState) *protocol.Result {
	result := newResult(op)
	result.OperationState = op.State
	if op.State == OperationRunning && op.Phase == "queued" {
		result.Phase = op.Phase
	}
	if op.State == OperationFinished {
		result.Outcome = op.Outcome
		result.Phase = op.Phase
	}
	if op.State == OperationFinished && op.App != nil {
		result.App = cloneAppSummary(op.App)
	} else if op.AppKind != "" {
		result.App = &protocol.AppView{Kind: op.AppKind}
	}
	if op.Error != nil {
		cloned := *op.Error
		cloned.Details = protocol.CloneErrorDetails(op.Error.Details)
		result.Error = &cloned
		result.HTTPStatus = op.HTTPStatus
	}
	if op.Shell != nil {
		shell := *op.Shell
		result.Shell = &shell
	}
	// The wait fact is one saved bounded outcome: a duplicate P or status(P)
	// copies it and never recomputes a trigger, a match list or an elapsed time.
	if op.Wait != nil && (!op.ActWaitRequested || op.State == OperationFinished) {
		result.Wait = cloneWaitResult(op.Wait)
	}
	if op.Watch != nil {
		result.Watch = cloneWatchResult(op.Watch)
	}
	// The act burst fact is one frozen bounded object: a duplicate P or
	// status(P) copies it and never attaches the storyboard image.
	if op.ActWatch != nil {
		result.ActWatch = protocol.CloneActWatchResult(op.ActWatch)
	}
	// The effect is one saved bounded fact: a duplicate P or status(P) copies
	// it and never recomputes or attaches an observation. A retained scroll
	// P that finished executed/uncertain without a committed effect projects
	// unknown; not_executed never projects an effect.
	switch {
	case op.Effect != nil:
		effect := *op.Effect
		result.Effect = &effect
	case op.ActAction == "scroll" && op.State == OperationFinished &&
		(op.Outcome == OutcomeExecuted || op.Outcome == OutcomeUncertain):
		result.Effect = &protocol.Effect{State: protocol.EffectUnknown}
	}
	now := time.Now()
	if session := e.sessionByOriginLocked(op.SessionOrigin); session != nil {
		result.Session = e.sessionViewLocked(session)
		result.IncludeSession = true
	} else if op.SessionSnapshot != nil {
		copy := *op.SessionSnapshot
		result.Session = &copy
		result.IncludeSession = true
		result.Cleanup = cloneCleanupSnapshot(op.CleanupSnapshot)
	}
	if op.Kind == "end" || (op.SessionOrigin != "" && result.Session != nil &&
		result.Session.State == SessionEnded) {
		refusedBorrowed := op.Error != nil && op.Error.Code == protocol.CodeEndBorrowed
		if !refusedBorrowed {
			if cleanup := e.cleanupForOriginLocked(op.SessionOrigin); cleanup != nil {
				result.Cleanup = cleanupViewOf(cleanup)
			}
		}
	}
	// Apply live text/uncertain blocking metadata overlay before planning
	// replay recovery against live state; never replay a cached first-response
	// recovery call.
	if op.Kind == "act" && op.State == OperationFinished && op.Claimed {
		e.applyLiveTextRecoveryLocked(op, result, now)
	}
	result.Recovery = e.projectReplayRecoveryLocked(op, result, now, false, statusWaitMeta{})
	return result
}

// IsBusy reports whether the ordinary device work position is occupied.
func (e *Engine) IsBusy() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.work != nil
}

var errNotFound = errors.New("not found")
