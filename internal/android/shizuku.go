package android

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/android/shizuku"
	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
)

// The Shizuku backend keeps every artifact under one project-private directory.
// The remote path is fixed and is never derived from configuration or caller
// input; the App copies it into its own temporary file before the atomic move.
// The root-scoped paths are a separate domain so a UID 0 process never shares
// files with the UID 2000 shell identity.
const (
	shizukuRemoteJar         = "/data/local/tmp/mobile-use-vnext-shizuku/u2.jar"
	shizukuRemoteAppListDex  = "/data/local/tmp/mobile-use-vnext-shizuku/applist.dex"
	shizukuRemoteJarRoot     = "/data/local/tmp/mobile-use-vnext-shizuku-root/u2.jar"
	shizukuRemoteAppListRoot = "/data/local/tmp/mobile-use-vnext-shizuku-root/applist.dex"
)

// The only trusted Shizuku execution identities: the platform shell user and
// the root user. Every other UID, and every missing identity, is refused.
const (
	shizukuShellUID = 2000
	shizukuRootUID  = 0
)

// Request kinds of the authenticated Go <-> App bridge. They are the bridge
// package's frozen tokens so the adapter cannot drift from the wire contract.
const (
	shizukuKindVerify          = shizuku.KindVerify
	shizukuKindCheckPermission = shizuku.KindCheckPermission
	shizukuKindCheckForceStop  = shizuku.KindCheckForceStop
	shizukuKindCommand         = shizuku.KindCommand
	shizukuKindScreenshot      = shizuku.KindScreenshot
	shizukuKindPushU2          = shizuku.KindPushU2
	shizukuKindPushArtifact    = shizuku.KindPushArtifact
	shizukuKindStartU2         = shizuku.KindStartU2
	shizukuKindStopU2          = shizuku.KindStopU2
	shizukuKindShellPrepare    = shizuku.KindShellPrepare
	shizukuKindShellStart      = shizuku.KindShellStart
	shizukuKindShellInspect    = shizuku.KindShellInspect
	shizukuKindShellReadOutput = shizuku.KindShellReadOutput
	shizukuKindShellTerminate  = shizuku.KindShellTerminate
	shizukuKindShellRemove     = shizuku.KindShellRemove
	shizukuKindGesture         = shizuku.KindGesture
)

// Reply statuses.
const (
	shizukuStatusOK       = shizuku.StatusOK
	shizukuStatusRejected = shizuku.StatusRejected
	shizukuStatusUnknown  = shizuku.StatusUnknown
	shizukuStatusOverflow = shizuku.StatusOverflow
)

const (
	// shizukuArtifactLimit bounds the fixed JAR copy before it is streamed.
	shizukuArtifactLimit = 32 << 20
	// shizukuShellRunnerLimit bounds the fixed shell runner upload.
	shizukuShellRunnerLimit = 64 << 10
	// shizukuStartTimeout bounds the wrapper start request. It is the startup
	// budget, not a per-command budget.
	shizukuStartTimeout = 30 * time.Second
	// shizukuStopTimeout bounds one same-generation stop request.
	shizukuStopTimeout = 3 * time.Second
	// The bridge accepts a bounded per-kind budget. Clamping here keeps an
	// unusually large caller configuration from turning a valid device request
	// into a framing rejection.
	shizukuCommandTimeoutMS = 30_000
	shizukuStartTimeoutMS   = 30_000
	shizukuUploadTimeoutMS  = 60_000
)

// isTrustedShizukuUID reports whether one process identity belongs to the
// symmetric trusted set {0, 2000}.
func isTrustedShizukuUID(uid int) bool {
	return uid == shizukuRootUID || uid == shizukuShellUID
}

// shizukuModeName maps one trusted identity to the closed mode enumeration used
// by the event log and UI projection.
func shizukuModeName(uid int) string {
	switch uid {
	case shizukuRootUID:
		return "root"
	case shizukuShellUID:
		return "shell"
	default:
		return "unknown"
	}
}

// shizukuBridge is the subset of one authenticated control channel the adapter
// consumes. The concrete *shizuku.Channel is wrapped in shizukuChannelBridge so
// tests can inject a scripted transport without constructing the real channel.
type shizukuBridge interface {
	Generation() device.TransportGeneration
	Done() <-chan struct{}
	Call(ctx context.Context, req shizuku.Request, payload io.Reader) (shizuku.Reply, bool, error)
}

// shizukuChannelBridge adapts the bridge package's concrete channel. It is the
// only production reference to shizuku.Channel in this package.
type shizukuChannelBridge struct {
	channel *shizuku.Channel
}

func (b shizukuChannelBridge) Generation() device.TransportGeneration {
	return b.channel.Generation()
}

func (b shizukuChannelBridge) Done() <-chan struct{} {
	return b.channel.Done()
}

func (b shizukuChannelBridge) Call(ctx context.Context, req shizuku.Request, payload io.Reader) (shizuku.Reply, bool, error) {
	return b.channel.Call(ctx, req, payload)
}

// shizukuSession is the state of exactly one authenticated generation. The
// capability, endpoint and started process belong to that generation alone; a
// newer binding never reads or mutates them.
type shizukuSession struct {
	generation device.TransportGeneration
	bridge     shizukuBridge

	mu       sync.Mutex
	verified bool
	// capEpoch increments on every capability invalidation. A verification
	// result is only committed when the epoch it started under is unchanged.
	capEpoch uint64
	hasUID   bool
	uid      int
	base     string
	bearer   string
	server   *shizukuU2Process
}

// endpoint returns the generation's JSON-RPC base URL and bearer.
func (s *shizukuSession) endpoint() (string, string) {
	if s == nil {
		return "", ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.base, s.bearer
}

// setEndpoint publishes the dynamic loopback endpoint of this generation only.
func (s *shizukuSession) setEndpoint(base, bearer string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.base, s.bearer = base, bearer
	s.mu.Unlock()
}

// capability reports whether this generation proved both remote exit statuses.
func (s *shizukuSession) capability() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.verified
}

// setCapability records or drops the generation-local receipt capability. A
// drop always advances the epoch, so a verification that started before this
// invalidation can never commit its stale success.
func (s *shizukuSession) setCapability(verified bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if verified {
		s.verified = true
	} else {
		s.invalidateCapabilityLocked()
	}
	s.mu.Unlock()
}

// invalidateCapabilityLocked closes both the verified flag and the epoch of
// every verification currently in flight. The caller holds s.mu.
func (s *shizukuSession) invalidateCapabilityLocked() {
	s.verified = false
	s.capEpoch++
}

// invalidateCapability is the unlocked form used by rejection paths.
func (s *shizukuSession) invalidateCapability() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.invalidateCapabilityLocked()
	s.mu.Unlock()
}

// capabilityEpoch snapshots the current capability epoch.
func (s *shizukuSession) capabilityEpoch() uint64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.capEpoch
}

// lockedUID returns the identity this generation proved, when one was proved.
func (s *shizukuSession) lockedUID() (int, bool) {
	if s == nil {
		return -1, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.uid, s.hasUID
}

// lockOrMatchUID binds the first trusted identity of this generation and
// refuses any later missing or drifting identity. A refusal also clears the
// receipt capability so no later command can run on an unverified identity.
func (s *shizukuSession) lockOrMatchUID(reply shizuku.Reply) error {
	if s == nil {
		return errNilDevice
	}
	if !reply.HasUID || !isTrustedShizukuUID(reply.UID) {
		s.invalidateCapability()
		return newErr(CodeAvailability, "the Shizuku execution identity is untrusted", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.hasUID {
		s.hasUID = true
		s.uid = reply.UID
		return nil
	}
	if s.uid != reply.UID {
		s.invalidateCapabilityLocked()
		return newErr(CodeAvailability, "the Shizuku execution identity changed", nil)
	}
	return nil
}

// handle returns the started wrapper process of this generation.
func (s *shizukuSession) handle() *shizukuU2Process {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.server
}

// setHandle publishes one started process for this generation.
func (s *shizukuSession) setHandle(handle *shizukuU2Process) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.server == nil {
		s.server = handle
	}
	s.mu.Unlock()
}

// clearHandle drops only the handle that is still recorded.
func (s *shizukuSession) clearHandle(handle *shizukuU2Process) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.server == handle {
		s.server = nil
	}
	s.mu.Unlock()
}

// NewShizuku returns a Shizuku-backed Device. It performs no device, App or
// filesystem I/O and does not require an adb serial: the authenticated channel
// is bound later, after the App has completed its private handshake.
//
// The remote artifact path is fixed by this package. The caller still supplies
// the local pinned JAR, whose SHA-256 is checked before any device contact.
func NewShizuku(cfg Config, log *eventlog.Logger) (*Device, error) {
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}
	control := cfg.ControlPackage
	if control == "" {
		control = defaultControlPackage
	}
	if !validPackageName(control) {
		return nil, newErr(CodeInvalidArgs, "invalid control package name", nil)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	d := &Device{
		localJarPath:      cfg.LocalJarPath,
		remoteJarPath:     shizukuRemoteJar,
		appListPath:       cfg.AppListDexPath,
		remoteAppListPath: shizukuRemoteAppListDex,
		controlPackage:    control,
		timeout:           timeout,
		maxOutput:         defaultMaxOutput,
		log:               log,
		shizukuLifecycle:  make(chan struct{}, 1),
	}
	// The wrapper is loopback-only: pin a transport with no proxy and no
	// redirect instead of inheriting http.DefaultTransport or a host profile.
	// The requests already set Accept-Encoding. Avoid adding a second field.
	transport := &http.Transport{
		Proxy:              nil,
		DialContext:        (&net.Dialer{Timeout: timeout}).DialContext,
		DisableCompression: true,
	}
	d.client = &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	d.exec = &shizukuExecutor{device: d}
	d.transport = &shizukuArtifactTransport{device: d}
	d.u2 = &shizukuU2Launcher{device: d}
	d.gestures = &shizukuExecutor{device: d}
	return d, nil
}

// BindShizukuChannel publishes one freshly authenticated control connection.
//
// The coordinator calls this only after the private handshake succeeded and
// before preparing a candidate generation. Binding is a bounded in-memory
// operation: it never closes the previous channel (the App owns that link) and
// never performs I/O. A late Done of the old channel cannot clear the new one.
func (d *Device) BindShizukuChannel(channel *shizuku.Channel) error {
	if d == nil {
		return errNilDevice
	}
	if channel == nil {
		return newErr(CodeInvalidArgs, "no Shizuku channel was supplied", nil)
	}
	return d.bindShizukuBridge(shizukuChannelBridge{channel: channel})
}

// bindShizukuBridge is the testable binding entry.
func (d *Device) bindShizukuBridge(bridge shizukuBridge) error {
	if d == nil {
		return errNilDevice
	}
	if bridge == nil {
		return newErr(CodeInvalidArgs, "no Shizuku channel was supplied", nil)
	}
	generation := bridge.Generation()
	if generation == 0 {
		return newErr(CodeInvalidArgs, "the Shizuku channel has no generation", nil)
	}
	select {
	case <-bridge.Done():
		return newErr(CodeAvailability, "the Shizuku channel is already closed", nil)
	default:
	}

	d.shizukuMu.Lock()
	previous := d.shizuku
	if previous != nil && generation < previous.generation {
		d.shizukuMu.Unlock()
		return newErr(CodeAvailability, "the Shizuku generation is older than the current one", nil)
	}
	if previous != nil && generation > previous.generation {
		select {
		case <-previous.bridge.Done():
		default:
			d.shizukuMu.Unlock()
			return newErr(CodeAvailability, "the previous Shizuku generation is still open", nil)
		}
	}
	if previous != nil && previous.generation == generation {
		same := previous.bridge == bridge
		d.shizukuMu.Unlock()
		if same {
			return nil
		}
		return newErr(CodeAvailability, "the Shizuku generation is already bound", nil)
	}
	session := &shizukuSession{generation: generation, bridge: bridge}
	d.shizuku = session
	d.shizukuMu.Unlock()

	go d.watchShizukuSession(session)
	d.logEvent(eventlog.Info, "android.shizuku.bound",
		eventlog.Str("state", "ready"),
		eventlog.Str("generation", strconv.FormatUint(uint64(generation), 10)),
		eventlog.Int("count", 1))
	return nil
}

// watchShizukuSession clears only the session it was started for. A Done from a
// superseded generation therefore cannot change the current generation.
func (d *Device) watchShizukuSession(session *shizukuSession) {
	if d == nil || session == nil || session.bridge == nil {
		return
	}
	done := session.bridge.Done()
	if done == nil {
		return
	}
	<-done
	d.shizukuMu.Lock()
	current := d.shizuku == session
	if current {
		d.shizuku = nil
	}
	d.shizukuMu.Unlock()
	d.logEvent(eventlog.Info, "android.shizuku.disconnected",
		eventlog.Str("state", "closed"),
		eventlog.Str("generation", strconv.FormatUint(uint64(session.generation), 10)),
		eventlog.Int("count", 1))
}

// shizukuSessionFor resolves the generation carried by ctx and requires it to be
// the current binding. Missing, stale or superseded generations are refused
// before any App or device I/O.
func (d *Device) shizukuSessionFor(ctx context.Context) (*shizukuSession, error) {
	if d == nil {
		return nil, errNilDevice
	}
	generation := device.TransportGenerationOf(ctx)
	if generation == 0 {
		return nil, newErr(CodeAvailability, "the device transport generation is not bound", nil)
	}
	d.shizukuMu.RLock()
	session := d.shizuku
	d.shizukuMu.RUnlock()
	if session == nil || session.generation != generation {
		return nil, newErr(CodeAvailability, "the device transport generation is not current", nil)
	}
	return session, nil
}

// sessionIsCurrent reports whether session is still the published binding.
func (d *Device) sessionIsCurrent(session *shizukuSession) bool {
	if d == nil || session == nil {
		return false
	}
	d.shizukuMu.RLock()
	current := d.shizuku == session
	d.shizukuMu.RUnlock()
	return current
}

// RootAvailable reports whether the generation carried by ctx proved the root
// identity. It is a pure in-memory read: no device work is performed.
func (d *Device) RootAvailable(ctx context.Context) bool {
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return false
	}
	uid, ok := session.lockedUID()
	return ok && uid == shizukuRootUID
}

// remoteJarPathFor selects the fixed JAR path of the generation carried by ctx.
// A test context without a bound generation keeps the configured path, and a
// non-default configured path is never rewritten.
func (d *Device) remoteJarPathFor(ctx context.Context) string {
	if d.remoteJarPath != shizukuRemoteJar {
		return d.remoteJarPath
	}
	if session, err := d.shizukuSessionFor(ctx); err == nil {
		if uid, ok := session.lockedUID(); ok && uid == shizukuRootUID {
			return shizukuRemoteJarRoot
		}
	}
	return d.remoteJarPath
}

// remoteAppListPathFor selects the fixed app-list helper path of the
// generation carried by ctx.
func (d *Device) remoteAppListPathFor(ctx context.Context) string {
	if d.remoteAppListPath != shizukuRemoteAppListDex {
		return d.remoteAppListPath
	}
	if session, err := d.shizukuSessionFor(ctx); err == nil {
		if uid, ok := session.lockedUID(); ok && uid == shizukuRootUID {
			return shizukuRemoteAppListRoot
		}
	}
	return d.remoteAppListPath
}

// callShizuku forwards one request on the session's own channel. No device
// mutex is held across the call.
func (d *Device) callShizuku(ctx context.Context, session *shizukuSession,
	req shizuku.Request, payload io.Reader,
) (shizuku.Reply, bool, error) {
	if err := contextError(ctx); err != nil {
		return shizuku.Reply{}, false, err
	}
	if session == nil || session.bridge == nil {
		return shizuku.Reply{}, false, errNilDevice
	}
	if !d.sessionIsCurrent(session) {
		d.logEventCtx(ctx, eventlog.Warn, "android.shizuku.call_failed",
			eventlog.Str("kind", string(req.Kind)),
			eventlog.Str("generation", strconv.FormatUint(uint64(session.generation), 10)),
			eventlog.Str("code", CodeAvailability),
			eventlog.Duration("ms", 0))
		return shizuku.Reply{}, false,
			newErr(CodeAvailability, "the Shizuku generation closed before dispatch", nil)
	}
	if req.Kind == shizukuKindCommand || req.Kind == shizukuKindScreenshot || req.Kind == shizuku.KindVisualSample {
		req.AppInstance = device.AppInstanceOf(ctx)
		req.CreateCommand = device.DisplayGenerationOf(ctx)
	}
	if req.TimeoutMS <= 0 {
		req.TimeoutMS = durationMillisecondsWithin(d.timeout, shizukuCommandTimeoutMS)
	}
	started := time.Now()
	reply, delivered, err := session.bridge.Call(ctx, req, payload)
	if err != nil {
		_, mapped := shizukuCallError(ctx, delivered, err)
		d.logEventCtx(ctx, eventlog.Warn, "android.shizuku.call_failed",
			eventlog.Str("kind", string(req.Kind)),
			eventlog.Str("generation", strconv.FormatUint(uint64(session.generation), 10)),
			eventlog.Str("code", CodeOf(mapped)),
			eventlog.Duration("ms", time.Since(started)))
		return reply, delivered, err
	}
	if reply.Status != shizukuStatusOK {
		d.logEventCtx(ctx, eventlog.Warn, "android.shizuku.call_failed",
			eventlog.Str("kind", string(req.Kind)),
			eventlog.Str("generation", strconv.FormatUint(uint64(session.generation), 10)),
			eventlog.Str("code", string(reply.Status)),
			eventlog.Duration("ms", time.Since(started)))
	}
	return reply, delivered, nil
}

// PrepareShizukuDisplay binds one create command to its control App instance
// on the current authenticated Shizuku connection.
func (d *Device) PrepareShizukuDisplay(ctx context.Context, commandID, appInstanceID string) error {
	if !uuidPattern.MatchString(commandID) || !uuidPattern.MatchString(appInstanceID) {
		return newErr(CodeInvalidArgs, "display preparation identities must be UUIDs", nil)
	}
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return err
	}
	reply, delivered, callErr := d.callShizuku(ctx, session, shizuku.Request{
		Kind: shizuku.KindPrepareDisplay, CreateCommand: commandID, AppInstance: appInstanceID, TimeoutMS: 8000,
	}, nil)
	if callErr != nil || !delivered || !d.sessionIsCurrent(session) {
		return newErr(CodeAvailability, "the Shizuku display preparation result is unknown", nil)
	}
	if reply.Status != shizukuStatusOK {
		return newErr(CodeHelper, "the Shizuku display preparation was not confirmed", nil)
	}
	if err := session.lockOrMatchUID(reply); err != nil {
		return newErr(CodeHelper, "the Shizuku display preparation was not confirmed", nil)
	}
	return nil
}

// durationMilliseconds converts one budget to the bridge's integer millisecond
// field. Zero or negative values are one millisecond, never "unlimited".
func durationMilliseconds(value time.Duration) int {
	if value <= 0 {
		return 1
	}
	milliseconds := value.Milliseconds()
	if milliseconds <= 0 {
		return 1
	}
	return int(milliseconds)
}

// durationMillisecondsWithin applies the bridge kind limit as well as the
// millisecond conversion, so a valid request is never rejected for a budget
// that the framing already bounds.
func durationMillisecondsWithin(value time.Duration, maximum int) int {
	milliseconds := durationMilliseconds(value)
	if milliseconds > maximum {
		return maximum
	}
	return milliseconds
}

// prepareShizuku verifies the local generation, the live permission, the two
// exact remote exit capabilities and the stable device/boot identity. It uses
// only the bound channel and never contacts an adb executable.
func (d *Device) prepareShizuku(ctx context.Context) error {
	if err := contextError(ctx); err != nil {
		return err
	}
	started := time.Now()
	if _, err := d.shizukuSessionFor(ctx); err != nil {
		return err
	}
	if err := d.CheckShizukuPermission(ctx); err != nil {
		d.logEventCtx(ctx, eventlog.Warn, "android.transport.prepare_failed",
			eventlog.Str("state", "shizuku"),
			eventlog.Str("code", CodeOf(err)),
			eventlog.Duration("ms", time.Since(started)))
		return err
	}
	if _, err := d.ExecutionIdentity(ctx); err != nil {
		return err
	}
	if _, _, _, _, _, _, err := d.Identity(ctx); err != nil {
		return err
	}
	fields := []eventlog.Field{
		eventlog.Str("state", "shizuku"),
	}
	if session, err := d.shizukuSessionFor(ctx); err == nil {
		if uid, ok := session.lockedUID(); ok {
			fields = append(fields, eventlog.Str("mode", shizukuModeName(uid)))
		}
	}
	fields = append(fields, eventlog.Duration("ms", time.Since(started)))
	d.logEventCtx(ctx, eventlog.Info, "android.transport.prepared", fields...)
	return nil
}

// CheckShizukuPermission asks the App's trusted UserService for the live
// permission of this binding. Only status=ok with a trusted identity is a
// permit; a rejection, an unknown reply or a missing/untrusted identity is a
// controlled availability failure. The first trusted identity locks this
// generation.
func (d *Device) CheckShizukuPermission(ctx context.Context) error {
	if d == nil {
		return errNilDevice
	}
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return err
	}
	reply, delivered, callErr := d.callShizuku(ctx, session,
		shizuku.Request{Kind: shizukuKindCheckPermission,
			TimeoutMS: durationMillisecondsWithin(d.timeout, shizukuCommandTimeoutMS)}, nil)
	if callErr != nil {
		_, err := shizukuCallError(ctx, delivered, callErr)
		return err
	}
	switch reply.Status {
	case shizukuStatusOK:
		if err := session.lockOrMatchUID(reply); err != nil {
			return err
		}
		return nil
	case shizukuStatusRejected:
		return newErr(CodeAvailability, "the Shizuku permission is not granted", nil)
	default:
		return newErr(CodeAvailability, "the Shizuku permission is unknown", nil)
	}
}

// beforeShizukuTextWrite rechecks the live permission for one state-changing
// text request.
func (d *Device) beforeShizukuTextWrite(ctx context.Context) error {
	if d == nil {
		return errNilDevice
	}
	return d.CheckShizukuPermission(ctx)
}

// shizukuCallError maps a failed Call to the existing dispatch receipt and
// controlled error vocabulary. Only an explicit not-delivered result is
// provably undispatched; everything after a possible frame write is unknown.
func shizukuCallError(ctx context.Context, delivered bool, callErr error) (device.DispatchReceipt, error) {
	if ctx != nil && ctx.Err() != nil {
		if delivered {
			return device.DispatchUnknown, contextError(ctx)
		}
		return device.DispatchNotDispatched, contextError(ctx)
	}
	if !delivered {
		return device.DispatchNotDispatched,
			newErr(CodeAvailability, "the Shizuku request was not dispatched", nil)
	}
	return device.DispatchUnknown,
		newErr(CodeTransport, "the Shizuku request result is unknown", nil)
}

// shizukuExecutor implements the short-command boundary over the authenticated
// bridge. It never signs in, retries or falls back to ADB.
type shizukuExecutor struct {
	device *Device
}

// VerifyReceiptCapability proves the UserService identity and both exact remote
// exits on this generation before any receipted command may run. A result is
// committed only when the capability epoch it started under is unchanged and
// the generation is still current; a concurrent invalidation (UID rejection,
// unknown receipt or a newer generation) leaves the capability unverified.
func (x *shizukuExecutor) VerifyReceiptCapability(ctx context.Context) error {
	if x == nil || x.device == nil {
		return errNilDevice
	}
	session, err := x.device.shizukuSessionFor(ctx)
	if err != nil {
		return err
	}
	startEpoch := session.capabilityEpoch()
	reply, delivered, callErr := x.device.callShizuku(ctx, session,
		shizuku.Request{Kind: shizukuKindVerify,
			TimeoutMS: durationMillisecondsWithin(x.device.timeout, shizukuCommandTimeoutMS)}, nil)
	if callErr != nil {
		session.invalidateCapability()
		_, err := shizukuCallError(ctx, delivered, callErr)
		return err
	}
	if reply.Status != shizukuStatusOK {
		session.invalidateCapability()
		return newErr(CodeAvailability, "the Shizuku receipt capability is unverified", nil)
	}
	if err := session.lockOrMatchUID(reply); err != nil {
		return err
	}
	if reply.ExitZero == nil || *reply.ExitZero != 0 ||
		reply.ExitSeven == nil || *reply.ExitSeven != 7 {
		session.invalidateCapability()
		return newErr(CodeAvailability, "the Shizuku receipt capability is unverified", nil)
	}
	session.mu.Lock()
	if !x.device.sessionIsCurrent(session) || session.capEpoch != startEpoch {
		session.mu.Unlock()
		return newErr(CodeAvailability, "the Shizuku receipt capability is unverified", nil)
	}
	session.verified = true
	session.mu.Unlock()
	return nil
}

// EnsureReceiptCapability reuses the capability already proved for the current
// generation. A dropped capability still forces the full explicit check.
func (x *shizukuExecutor) EnsureReceiptCapability(ctx context.Context) error {
	if x == nil || x.device == nil {
		return errNilDevice
	}
	session, err := x.device.shizukuSessionFor(ctx)
	if err != nil {
		return err
	}
	if session.capability() {
		return nil
	}
	return x.VerifyReceiptCapability(ctx)
}

// InvalidateReceiptCapability clears only the capability of the generation in
// ctx. A late failure from superseded work therefore cannot clear a newer one.
func (x *shizukuExecutor) InvalidateReceiptCapability(ctx context.Context) {
	if x == nil || x.device == nil {
		return
	}
	session, err := x.device.shizukuSessionFor(ctx)
	if err != nil {
		return
	}
	session.setCapability(false)
}

// RunShell executes one plain short command through the bridge and returns its
// completed status. It does not require the receipt capability because it never
// claims a mutating receipt.
func (x *shizukuExecutor) RunShell(ctx context.Context, timeout time.Duration, command string) (ShellResult, error) {
	if x == nil || x.device == nil {
		return ShellResult{}, errNilDevice
	}
	if command == "" {
		return ShellResult{}, newErr(CodeInvalidArgs, "empty shell command", nil)
	}
	session, err := x.device.shizukuSessionFor(ctx)
	if err != nil {
		return ShellResult{}, err
	}
	req := shizuku.Request{Kind: shizukuKindCommand, Command: command,
		TimeoutMS: durationMillisecondsWithin(timeout, shizukuCommandTimeoutMS)}
	if device.IsVisualProbe(ctx) {
		until, ms := visualBudget(ctx)
		if ms < 1 {
			return ShellResult{}, context.DeadlineExceeded
		}
		req.VisualUntil, req.TimeoutMS = until, ms
	}
	reply, delivered, callErr := x.device.callShizuku(ctx, session, req, nil)
	result, _, err := x.classifyCommand(ctx, reply, delivered, callErr)
	return result, err
}

// RunReceipted executes one command after this generation proved a completed
// remote exit is readable. A possible delivery followed by a disconnect is
// unknown and is never replayed.
func (x *shizukuExecutor) RunReceipted(ctx context.Context, timeout time.Duration, command string) (
	ShellResult, device.DispatchReceipt, error,
) {
	if x == nil || x.device == nil {
		return ShellResult{}, device.DispatchNotDispatched, errNilDevice
	}
	if command == "" {
		return ShellResult{}, device.DispatchNotDispatched,
			newErr(CodeInvalidArgs, "empty shell command", nil)
	}
	if err := contextError(ctx); err != nil {
		return ShellResult{}, device.DispatchNotDispatched, err
	}
	session, err := x.device.shizukuSessionFor(ctx)
	if err != nil {
		return ShellResult{}, device.DispatchNotDispatched, err
	}
	if !session.capability() {
		return ShellResult{}, device.DispatchNotDispatched,
			newErr(CodeAvailability, "the Shizuku command transport is not verified", nil)
	}
	reply, delivered, callErr := x.device.callShizuku(ctx, session, shizuku.Request{
		Kind: shizukuKindCommand, Command: command,
		TimeoutMS: durationMillisecondsWithin(timeout, shizukuCommandTimeoutMS),
	}, nil)
	result, receipt, err := x.classifyCommand(ctx, reply, delivered, callErr)
	if err != nil && (receipt == device.DispatchUnknown || reply.Status == shizukuStatusUnknown) {
		// A reply whose completion cannot be proven invalidates the capability
		// for this generation; identity is re-verified before further actions.
		session.setCapability(false)
	}
	return result, receipt, err
}

// classifyCommand maps one bridge reply to the existing shell result and
// dispatch boundaries. Status ok is a completed process even when the remote
// exit is non-zero. Overflow with a readable exit is terminated but the output
// is refused; without an exit it remains unknown.
func (x *shizukuExecutor) classifyCommand(ctx context.Context,
	reply shizuku.Reply, delivered bool, callErr error,
) (ShellResult, device.DispatchReceipt, error) {
	var result ShellResult
	if callErr != nil {
		receipt, err := shizukuCallError(ctx, delivered, callErr)
		return result, receipt, err
	}
	switch reply.Status {
	case shizukuStatusOK:
		return x.copyCommandResult(reply)
	case shizukuStatusOverflow:
		if reply.ExitCode != nil {
			result.ExitCode = *reply.ExitCode
			return result, device.DispatchTerminated,
				newErr(CodeOutputTooBig, "the Shizuku command output exceeds the limit", nil)
		}
		return result, device.DispatchUnknown,
			newErr(CodeOutputTooBig, "the Shizuku command output exceeds the limit", nil)
	case shizukuStatusRejected:
		return result, device.DispatchNotDispatched,
			newErr(CodeAvailability, "the Shizuku command was rejected", nil)
	case shizukuStatusUnknown:
		return result, device.DispatchUnknown,
			newErr(CodeTransport, "the Shizuku command result is unknown", nil)
	default:
		return result, device.DispatchUnknown,
			newErr(CodeRPC, "the Shizuku command reply is invalid", nil)
	}
}

// copyCommandResult validates one successful command result. The bytes are
// copied out of the reply and bounded before any caller can observe them.
func (x *shizukuExecutor) copyCommandResult(reply shizuku.Reply) (ShellResult, device.DispatchReceipt, error) {
	var result ShellResult
	if reply.ExitCode == nil {
		return result, device.DispatchUnknown,
			newErr(CodeTransport, "the Shizuku command exit is unknown", nil)
	}
	result.ExitCode = *reply.ExitCode
	if len(reply.Stdout) > x.device.maxOutput || len(reply.Stderr) > 64<<10 {
		return result, device.DispatchTerminated,
			newErr(CodeOutputTooBig, "the Shizuku command output exceeds the limit", nil)
	}
	result.Stdout = append([]byte(nil), reply.Stdout...)
	result.Stderr = append([]byte(nil), reply.Stderr...)
	return result, device.DispatchTerminated, nil
}

// shizukuArtifactTransport streams fixed artifacts over the authenticated bridge.
// It never chooses a path and never retries a copy.
type shizukuArtifactTransport struct {
	device *Device
}

func (t *shizukuArtifactTransport) PushFile(ctx context.Context, localPath, remotePath string) error {
	if t == nil || t.device == nil {
		return errNilDevice
	}
	if localPath == "" || remotePath == "" {
		return newErr(CodeInvalidArgs, "the artifact path is not configured", nil)
	}
	var kind, target string
	var maxBytes int64
	switch remotePath {
	case shizukuRemoteJar, shizukuRemoteJarRoot:
		kind, maxBytes = shizukuKindPushU2, shizukuArtifactLimit
	case shizukuRemoteAppListDex, shizukuRemoteAppListRoot:
		kind, target, maxBytes = shizukuKindPushArtifact, "applist_dex", shizukuArtifactLimit
	case defaultShellRunnerPath, rootShellRunnerPath:
		kind, target, maxBytes = shizukuKindPushArtifact, "shell_runner", shizukuShellRunnerLimit
	default:
		return newErr(CodeInvalidArgs, "the Shizuku artifact path is not fixed", nil)
	}
	session, err := t.device.shizukuSessionFor(ctx)
	if err != nil {
		return err
	}
	file, err := os.Open(localPath)
	if err != nil {
		return newErr(CodeArtifact, "the local artifact could not be read", err)
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxBytes {
		return newErr(CodeArtifact, "the local artifact is invalid", err)
	}
	return t.device.pushShizukuUpload(ctx, session, shizuku.Request{
		Kind:      kind,
		Command:   target,
		Size:      int(info.Size()),
		TimeoutMS: durationMillisecondsWithin(artifactPushTimeout, shizukuUploadTimeoutMS),
	}, file)
}

// pushShizukuArtifactBytes streams an embedded or in-memory fixed artifact
// (such as shellrunner.sh) over the authenticated bridge.
func (d *Device) pushShizukuArtifactBytes(ctx context.Context, target string, data []byte) error {
	if d == nil {
		return errNilDevice
	}
	if (target != "applist_dex" && target != "shell_runner") || len(data) == 0 || len(data) > shizukuShellRunnerLimit {
		return newErr(CodeInvalidArgs, "the Shizuku artifact upload is invalid", nil)
	}
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return err
	}
	return d.pushShizukuUpload(ctx, session, shizuku.Request{
		Kind:      shizukuKindPushArtifact,
		Command:   target,
		Size:      len(data),
		TimeoutMS: durationMillisecondsWithin(artifactPushTimeout, shizukuUploadTimeoutMS),
	}, bytes.NewReader(data))
}

func (d *Device) pushShizukuUpload(ctx context.Context, session *shizukuSession, req shizuku.Request, payload io.Reader) error {
	reply, delivered, callErr := d.callShizuku(ctx, session, req, payload)
	if callErr != nil {
		if ctx != nil && ctx.Err() != nil {
			_, err := shizukuCallError(ctx, delivered, callErr)
			return err
		}
		return errArtifactCopy
	}
	if reply.Status == shizukuStatusOK {
		return nil
	}
	return errArtifactCopy
}

// shizukuU2Launcher starts and stops the wrapper process of the caller's
// generation. The remote path is fixed and the bearer is generated here.
type shizukuU2Launcher struct {
	device *Device
}

func (l *shizukuU2Launcher) Start(ctx context.Context, remoteJarPath string) (u2Handle, error) {
	if l == nil || l.device == nil {
		return nil, errNilDevice
	}
	if remoteJarPath != l.device.remoteJarPathFor(ctx) {
		return nil, newErr(CodeInvalidArgs, "the Shizuku artifact path is not fixed", nil)
	}
	return l.device.startShizukuU2(ctx)
}

func (l *shizukuU2Launcher) StopRemote(ctx context.Context, timeout time.Duration) error {
	if l == nil || l.device == nil {
		return errNilDevice
	}
	return l.device.stopShizukuProcess(ctx, timeout)
}

// startShizukuU2 manufactures the per-generation bearer, asks the App to start
// the wrapper once and publishes the returned dynamic loopback endpoint. The
// live permission is checked under the same generation before the request.
func (d *Device) startShizukuU2(ctx context.Context) (*shizukuU2Process, error) {
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return nil, err
	}
	if err := d.CheckShizukuPermission(ctx); err != nil {
		return nil, err
	}
	bearer, err := newShizukuBearer()
	if err != nil {
		return nil, newErr(CodeAvailability, "the Shizuku bearer could not be generated", err)
	}
	timeout := shizukuStartTimeout
	if d.timeout > timeout {
		timeout = d.timeout
	}
	reply, delivered, callErr := d.callShizuku(ctx, session, shizuku.Request{
		Kind: shizukuKindStartU2, Bearer: bearer,
		TimeoutMS: durationMillisecondsWithin(timeout, shizukuStartTimeoutMS),
	}, nil)
	if callErr != nil {
		_, err := shizukuCallError(ctx, delivered, callErr)
		return nil, err
	}
	switch reply.Status {
	case shizukuStatusOK:
		if reply.Port < 1 || reply.Port > 65535 {
			return nil, newErr(CodeServerStart, "the u2 server published no usable port", nil)
		}
		base := fmt.Sprintf("http://127.0.0.1:%d", reply.Port)
		session.setEndpoint(base, bearer)
		if !d.sessionIsCurrent(session) {
			return nil, newErr(CodeAvailability, "the Shizuku generation closed during startup", nil)
		}
		return &shizukuU2Process{
			device: d, session: session, generation: session.generation,
			bridge: session.bridge, base: base, bearer: bearer,
		}, nil
	case shizukuStatusRejected:
		return nil, newErr(CodeServerStart, "the u2 server start was rejected", nil)
	case shizukuStatusOverflow:
		return nil, newErr(CodeOutputTooBig, "the u2 server start response exceeds the limit", nil)
	default:
		return nil, newErr(CodeServerStart, "the u2 server start result is unknown", nil)
	}
}

// newShizukuBearer returns 32 random bytes as 64 lowercase hex characters. The
// token is handed to the wrapper through the authenticated bridge only.
func newShizukuBearer() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

// shizukuU2Process is the wrapper process of exactly one generation. Its Stop
// only ever talks on its own channel; after a newer binding exists it does
// nothing, because the App closes the old control link itself.
type shizukuU2Process struct {
	device     *Device
	session    *shizukuSession
	generation device.TransportGeneration
	bridge     shizukuBridge
	base       string
	bearer     string

	stopOnce sync.Once
}

func (p *shizukuU2Process) Endpoint() (string, string) {
	if p == nil {
		return "", ""
	}
	return p.base, p.bearer
}

// ExitStatus maps the control link closing to the process-exit fact. The App
// owns the actual process; its link Done is the only local observable.
func (p *shizukuU2Process) ExitStatus() (exited, failedFast bool, err error) {
	if p == nil {
		return true, false, nil
	}
	if p.bridge == nil {
		return true, false, nil
	}
	select {
	case <-p.bridge.Done():
		return true, false, nil
	default:
		return false, false, nil
	}
}

// Stop requests the same-generation process stop once and waits (bounded) for
// its endpoint to stop answering. A superseded handle is a no-op.
func (p *shizukuU2Process) Stop(killAfter time.Duration) {
	if p == nil || p.device == nil || !p.device.sessionIsCurrent(p.session) {
		return
	}
	timeout := killAfter
	if timeout <= 0 {
		timeout = shizukuStopTimeout
	}
	ctx, cancel := context.WithTimeout(
		device.WithTransportGeneration(context.Background(), p.generation), timeout)
	defer cancel()
	_ = p.stopNow(ctx, timeout)
}

// stopNow is the reporting form of Stop. It performs at most one stop request
// for this handle; the caller can inspect a transport failure instead of only
// releasing the local handle.
func (p *shizukuU2Process) stopNow(ctx context.Context, timeout time.Duration) error {
	if p == nil || p.device == nil {
		return errNilDevice
	}
	if !p.device.sessionIsCurrent(p.session) {
		return newErr(CodeAvailability, "the Shizuku generation is not current", nil)
	}
	var stopErr error
	p.stopOnce.Do(func() {
		stopErr = p.device.stopShizukuProcess(ctx, timeout)
		if stopErr == nil {
			p.device.waitShizukuEndpointDown(ctx, p.base, p.bearer, timeout)
		}
	})
	return stopErr
}

// stopShizukuProcess asks the App to stop only the current process of this
// generation. A rejected reply is the idempotent "nothing of this generation is
// running" case; an unknown reply is not treated as proof of clean-up.
func (d *Device) stopShizukuProcess(ctx context.Context, timeout time.Duration) error {
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return err
	}
	reply, delivered, callErr := d.callShizuku(ctx, session, shizuku.Request{
		Kind:      shizukuKindStopU2,
		TimeoutMS: durationMillisecondsWithin(timeout, shizukuCommandTimeoutMS),
	}, nil)
	if callErr != nil {
		_, err := shizukuCallError(ctx, delivered, callErr)
		return err
	}
	switch reply.Status {
	case shizukuStatusOK, shizukuStatusRejected:
		return nil
	case shizukuStatusOverflow:
		return newErr(CodeOutputTooBig, "the u2 server stop response exceeds the limit", nil)
	default:
		return newErr(CodeTransport, "the u2 server stop result is unknown", nil)
	}
}

// waitShizukuEndpointDown waits bounded for the stopped endpoint to disappear.
// It only reads the loopback endpoint and never touches the App bridge.
func (d *Device) waitShizukuEndpointDown(ctx context.Context, base, bearer string, timeout time.Duration) {
	if base == "" {
		return
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !d.ping(ctx, d.client, base, bearer) {
			return
		}
		timer := time.NewTimer(100 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// acquireShizukuLifecycle serializes preparation and clean-up without ever
// waiting past the caller's context. RPC and Bind do not take this lane.
func (d *Device) acquireShizukuLifecycle(ctx context.Context) (func(), error) {
	if d == nil {
		return nil, errNilDevice
	}
	if d.shizukuLifecycle == nil {
		return func() {}, nil
	}
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	select {
	case d.shizukuLifecycle <- struct{}{}:
		return func() { <-d.shizukuLifecycle }, nil
	case <-ctx.Done():
		return nil, contextError(ctx)
	}
}

// ensureShizukuU2 prepares the fixed JAR and exactly one wrapper process for the
// caller's generation. Long device I/O runs under the lifecycle lock only; RPC
// endpoint reads and Bind never wait on it.
func (d *Device) ensureShizukuU2(ctx context.Context) error {
	if d == nil {
		return errNilDevice
	}
	if err := contextError(ctx); err != nil {
		return err
	}
	started := time.Now()
	if _, err := verifyLocalJar(d.localJarPath); err != nil {
		d.logEventCtx(ctx, eventlog.Warn, "android.u2.artifact_rejected", eventlog.Str("code", CodeOf(err)))
		return err
	}
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return err
	}

	release, err := d.acquireShizukuLifecycle(ctx)
	if err != nil {
		return err
	}
	defer release()

	if !d.sessionIsCurrent(session) {
		return newErr(CodeAvailability, "the Shizuku generation closed before preparation", nil)
	}

	// Reuse a healthy wrapper of this generation. A process whose control link
	// closed is gone even if the endpoint still answers briefly.
	if handle := session.handle(); handle != nil {
		if exited, _, _ := handle.ExitStatus(); !exited {
			if base, bearer := handle.Endpoint(); base != "" &&
				d.ping(ctx, d.client, base, bearer) {
				d.logEventCtx(ctx, eventlog.Debug, "android.u2.ready",
					eventlog.Duration("ms", time.Since(started)))
				return nil
			}
			if err := handle.stopNow(ctx, 2*time.Second); err != nil {
				return err
			}
		}
		session.clearHandle(handle)
	} else if err := d.stopShizukuProcess(ctx, shizukuStopTimeout); err != nil {
		// A process of this generation may already be gone; one same-generation
		// stop is still the clean-up fact the preparation can rely on.
		return err
	}

	if err := d.ensurePinnedArtifact(ctx, u2Artifact(d.localJarPath, d.remoteJarPathFor(ctx))); err != nil {
		return err
	}

	handle, err := d.startShizukuU2(ctx)
	if err != nil {
		return err
	}
	session.setHandle(handle)
	readyDeadline := 30 * time.Second
	if d.timeout > readyDeadline {
		readyDeadline = d.timeout
	}
	if err := d.waitShizukuReady(ctx, session, handle, readyDeadline); err != nil {
		_ = handle.stopNow(ctx, 2*time.Second)
		session.clearHandle(handle)
		d.logEventCtx(ctx, eventlog.Warn, "android.u2.start_failed",
			eventlog.Str("code", CodeOf(err)),
			eventlog.Duration("ms", time.Since(started)))
		return err
	}
	d.logEventCtx(ctx, eventlog.Info, "android.u2.started",
		eventlog.Int("count", 1),
		eventlog.Duration("ms", time.Since(started)))
	return nil
}

// waitShizukuReady polls only this generation's dynamic endpoint and bearer.
// It rejects a generation that closed while the wrapper was starting.
func (d *Device) waitShizukuReady(ctx context.Context, session *shizukuSession,
	handle *shizukuU2Process, deadline time.Duration,
) error {
	end := time.Now().Add(deadline)
	for {
		if !d.sessionIsCurrent(session) {
			return newErr(CodeAvailability, "the Shizuku generation closed during startup", nil)
		}
		if exited, _, _ := handle.ExitStatus(); exited {
			return newErr(CodeServerStart, "the u2 server exited during startup", nil)
		}
		base, bearer := handle.Endpoint()
		if base == "" {
			return newErr(CodeServerStart, "the u2 server published no endpoint", nil)
		}
		if d.ping(ctx, d.client, base, bearer) {
			return nil
		}
		if time.Now().After(end) {
			return newErr(CodeServerStart, "the u2 server did not become ready in time", nil)
		}
		select {
		case <-ctx.Done():
			return contextError(ctx)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// stopShizukuU2 stops and releases the wrapper of the ctx generation. The
// coordinator binds the original generation before this call; a missing or
// stale generation is refused instead of falling back to ADB.
func (d *Device) stopShizukuU2(ctx context.Context) error {
	if d == nil {
		return errNilDevice
	}
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return err
	}
	release, err := d.acquireShizukuLifecycle(ctx)
	if err != nil {
		return err
	}
	defer release()
	if !d.sessionIsCurrent(session) {
		return newErr(CodeAvailability, "the Shizuku generation is not current", nil)
	}
	handle := session.handle()
	if handle == nil {
		// A tracked process may already be gone; one same-generation stop is
		// still the clean-up fact the caller can rely on.
		stopCtx, cancel := context.WithTimeout(ctx, shizukuStopTimeout)
		err := d.stopShizukuProcess(stopCtx, shizukuStopTimeout)
		cancel()
		if err != nil {
			return err
		}
		d.logEventCtx(ctx, eventlog.Info, "android.u2.stopped", eventlog.Int("count", 1))
		return nil
	}
	stopCtx, cancel := context.WithTimeout(ctx, shizukuStopTimeout)
	stopErr := handle.stopNow(stopCtx, shizukuStopTimeout)
	cancel()
	session.clearHandle(handle)
	if stopErr != nil {
		return stopErr
	}
	d.logEventCtx(ctx, eventlog.Info, "android.u2.stopped", eventlog.Int("count", 1))
	return nil
}

// captureShizukuImage reads one raw screenshot for an unsigned SFID. The
// transport only returns bytes; CaptureImage checks the format and source bounds.
func (d *Device) captureShizukuImage(ctx context.Context, sfid uint64) ([]byte, error) {
	session, err := d.shizukuSessionFor(ctx)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, contextError(ctx)
	}
	timeout := d.screenshotTimeout()
	if deadline, ok := ctx.Deadline(); ok {
		timeout = min(timeout, time.Until(deadline))
		if timeout <= 0 {
			return nil, newErr(CodeTimeout, "the screenshot deadline elapsed before dispatch", context.DeadlineExceeded)
		}
	}
	reply, delivered, callErr := d.callShizuku(ctx, session, shizuku.Request{
		Kind: shizukuKindScreenshot, SFID: strconv.FormatUint(sfid, 10),
		TimeoutMS: durationMillisecondsWithin(timeout, shizukuCommandTimeoutMS),
	}, nil)
	if callErr != nil {
		if shizuku.CodeOf(callErr) == shizuku.CodeTimeout || errors.Is(callErr, context.DeadlineExceeded) {
			return nil, newErr(CodeTimeout, "the screenshot bridge timed out", context.DeadlineExceeded)
		}
		_, err := shizukuCallError(ctx, delivered, callErr)
		return nil, err
	}
	switch reply.Status {
	case shizukuStatusOK:
		return reply.Stdout, nil
	case shizukuStatusRejected:
		return nil, newErr(CodeAvailability, "the Shizuku screenshot was rejected", nil)
	case shizukuStatusOverflow:
		return nil, newErr(CodeOutputTooBig, "the Shizuku screenshot exceeds the limit", nil)
	case shizuku.StatusTimeout:
		return nil, newErr(CodeTimeout, "the Shizuku screenshot timed out", context.DeadlineExceeded)
	default:
		return nil, newErr(CodeTransport, "the Shizuku screenshot result is unknown", nil)
	}
}
