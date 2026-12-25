// Package android is the authenticated Shizuku bridge transport, fixed
// uiautomator RPC client and artifact manager for one explicitly selected phone.
// It holds no session or action authority: callers decide what to observe and
// act on, this package only performs bounded device I/O and reports controlled
// facts.
package android

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/device"
	"github.com/malyjacob/mobile-use-vnext/internal/eventlog"
	"github.com/malyjacob/mobile-use-vnext/internal/imaging"
)

const (
	defaultControlPackage = "com.mobileuse.vnext"
	defaultTimeout        = 8 * time.Second
	defaultMaxOutput      = 8 << 20
	// U2JarSHA256 is the pinned patched server artifact. Any other local bytes
	// are refused before the device is touched.
	U2JarSHA256 = "28361193de3d13303543c13bdc7268c22edecabfa4e68e6fbdfc35fffe1406a3"
)

// Config selects the fixed local artifacts and the command budget.
type Config struct {
	LocalJarPath   string        // artifact to verify and push
	AppListDexPath string        // fixed app discovery helper to verify and push
	ControlPackage string        // default "com.mobileuse.vnext"
	Timeout        time.Duration // per-command timeout
}

// ShellResult is one bounded device shell outcome. The payload is device data
// and must never be copied into logs or error text.
type ShellResult struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Device is one configured phone transport. It performs no automatic display
// selection and no retries.
type Device struct {
	localJarPath      string
	remoteJarPath     string
	appListPath       string
	remoteAppListPath string
	controlPackage    string
	timeout           time.Duration
	maxOutput         int

	log    *eventlog.Logger
	client *http.Client
	// testBase overrides the RPC base URL for httptest fixtures only.
	testBase string
	// The preview reader never waits for another reader or shares the RPC pool.
	previewMu    sync.Mutex
	previewClock func() int64 // injected boot clock in host tests

	// shizukuMu publishes the one authenticated Shizuku connection. It is only
	// held for bounded memory work: never across Bind, RPC or process I/O.
	shizukuMu sync.RWMutex
	shizuku   *shizukuSession
	// shizukuLifecycle serializes preparation and clean-up of the current
	// generation. RPC and binding never take it, and its acquisition is
	// cancellation-aware so a stop request stays bounded.
	shizukuLifecycle chan struct{}
	// exec is the short-command boundary. NewShizuku installs the bridge
	// implementation; tests replace it to observe routing without a device.
	exec shortCommandExecutor
	// transport copies fixed local artifacts to their device paths. NewShizuku
	// installs the bridge implementation.
	transport artifactTransport
	// u2 owns the long-lived uiautomator process. NewShizuku installs the bridge
	// implementation; tests replace it to check the lifecycle boundary.
	u2 u2Launcher
	// gestures is the managed multi-touch boundary. NewShizuku installs the
	// bridge implementation; tests replace it to observe routing.
	gestures gestureExecutor
}

func validateConfig(cfg Config) error {
	if cfg.Timeout < 0 {
		return newErr(CodeInvalidArgs, "invalid timeout", nil)
	}
	return nil
}

func validPackageName(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_':
		default:
			return false
		}
	}
	return true
}

// logEvent records one whitelisted event without a context. Callers pass only safe fields.
func (d *Device) logEvent(level eventlog.Level, name string, fields ...eventlog.Field) {
	if d == nil || d.log == nil {
		return
	}
	d.log.Event(level, name, fields...)
}

// logEventCtx records one whitelisted event inheriting TraceContext fields from ctx.
// Callers pass only safe fields.
func (d *Device) logEventCtx(ctx context.Context, level eventlog.Level, name string, fields ...eventlog.Field) {
	if d == nil || d.log == nil {
		return
	}
	d.log.EventCtx(ctx, level, name, fields...)
}

// Shell runs one device shell command with a bounded timeout and returns its
// result. The command is passed as exactly one request body element; the
// bridge performs it with the trusted shell identity.
func (d *Device) Shell(ctx context.Context, command string) (ShellResult, error) {
	return d.shellWith(ctx, d.timeout, command)
}

// shellWith delegates one plain short command to the configured executor. The
// nil check stays here so a nil receiver reports the same controlled error it
// always did.
func (d *Device) shellWith(ctx context.Context, timeout time.Duration, command string) (ShellResult, error) {
	if d == nil {
		return ShellResult{}, errNilDevice
	}
	return d.executor().RunShell(ctx, timeout, command)
}

// shellChecked runs one shell command and reports a non-zero device status as a
// controlled exit error.
func (d *Device) shellChecked(ctx context.Context, command string) (ShellResult, error) {
	result, err := d.Shell(ctx, command)
	if err != nil {
		return result, err
	}
	if result.ExitCode != 0 {
		return result, exitDetail(result.ExitCode)
	}
	return result, nil
}

// Prepare verifies the authenticated transport and reads static identity. It
// does not start the u2 server.
func (d *Device) Prepare(ctx context.Context) error {
	if d == nil {
		return errNilDevice
	}
	return d.prepareShizuku(ctx)
}

// Identity returns model/Android version/SDK and effective main display metrics.
func (d *Device) Identity(ctx context.Context) (model string, androidVersion string, sdk int, width, height, density int, err error) {
	if d == nil {
		return "", "", 0, 0, 0, 0, errNilDevice
	}
	var props [3]string
	for index, prop := range []string{"ro.product.model", "ro.build.version.release", "ro.build.version.sdk"} {
		result, runErr := d.shellChecked(ctx, "getprop "+prop)
		if runErr != nil {
			return "", "", 0, 0, 0, 0, runErr
		}
		props[index] = strings.TrimSpace(string(result.Stdout))
	}
	sdk, ok := parseIntStrict(props[2])
	if !ok || sdk <= 0 {
		return "", "", 0, 0, 0, 0, newErr(CodeAvailability, "the device SDK level is unreadable", nil)
	}
	if props[0] == "" || props[1] == "" {
		return "", "", 0, 0, 0, 0, newErr(CodeAvailability, "the device identity is unreadable", nil)
	}
	width, height, density, err = d.LogicalSize(ctx)
	if err != nil {
		return "", "", 0, 0, 0, 0, err
	}
	return props[0], props[1], sdk, width, height, density, nil
}

// LogicalSize reads the effective logical size and density used by input.
func (d *Device) LogicalSize(ctx context.Context) (width, height, density int, err error) {
	if d == nil {
		return 0, 0, 0, errNilDevice
	}
	sizeResult, err := d.shellChecked(ctx, "wm size")
	if err != nil {
		return 0, 0, 0, err
	}
	densityResult, err := d.shellChecked(ctx, "wm density")
	if err != nil {
		return 0, 0, 0, err
	}
	size, ok := parseWMSize(string(sizeResult.Stdout))
	if !ok {
		return 0, 0, 0, newErr(CodeAvailability, "the display size is unreadable", nil)
	}
	dpi, ok := parseWMDensity(string(densityResult.Stdout))
	if !ok {
		return 0, 0, 0, newErr(CodeAvailability, "the display density is unreadable", nil)
	}
	return size.width, size.height, dpi, nil
}

type size struct{ width, height int }

// parseWMSize prefers the last Override line and falls back to the last
// Physical line, which is the coordinate space input commands use.
func parseWMSize(output string) (size, bool) {
	var override, physical []size
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		var rest string
		switch {
		case strings.HasPrefix(line, "Override size:"):
			rest = strings.TrimSpace(strings.TrimPrefix(line, "Override size:"))
		case strings.HasPrefix(line, "Physical size:"):
			rest = strings.TrimSpace(strings.TrimPrefix(line, "Physical size:"))
		default:
			continue
		}
		w, h, ok := parseWxH(rest)
		if !ok {
			continue
		}
		if strings.HasPrefix(line, "Override") {
			override = append(override, size{w, h})
		} else {
			physical = append(physical, size{w, h})
		}
	}
	if len(override) > 0 {
		return override[len(override)-1], true
	}
	if len(physical) > 0 {
		return physical[len(physical)-1], true
	}
	return size{}, false
}

// parseWMDensity prefers the last Override density over Physical density.
func parseWMDensity(output string) (int, bool) {
	var override, physical int
	hasOverride, hasPhysical := false, false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "Override density:"):
			rest := strings.TrimSpace(strings.TrimPrefix(line, "Override density:"))
			if value, ok := parseIntStrict(rest); ok && value > 0 {
				override, hasOverride = value, true
			}
		case strings.HasPrefix(line, "Physical density:"):
			rest := strings.TrimSpace(strings.TrimPrefix(line, "Physical density:"))
			if value, ok := parseIntStrict(rest); ok && value > 0 {
				physical, hasPhysical = value, true
			}
		}
	}
	if hasOverride {
		return override, true
	}
	if hasPhysical {
		return physical, true
	}
	return 0, false
}

func parseWxH(text string) (int, int, bool) {
	parts := strings.SplitN(text, "x", 2)
	if len(parts) != 2 {
		return 0, 0, false
	}
	w, okW := parseIntStrict(strings.TrimSpace(parts[0]))
	h, okH := parseIntStrict(strings.TrimSpace(parts[1]))
	if !okW || !okH || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

// CaptureImage reads one source for an unsigned SurfaceFlinger display ID.
// CapturedAt is the start of the device read. Encoding takes place separately.
func (d *Device) CaptureImage(ctx context.Context, sfid uint64) (device.ImageSource, error) {
	if d == nil {
		return device.ImageSource{}, errNilDevice
	}
	if sfid == 0 {
		return device.ImageSource{}, newErr(CodeInvalidArgs, "invalid display surface id", nil)
	}
	started := time.Now()
	raw, err := d.captureShizukuImage(ctx, sfid)
	if err != nil {
		d.logEventCtx(ctx, eventlog.Warn, "android.screenshot",
			eventlog.Str("code", CodeOf(err)),
			eventlog.Duration("ms", time.Since(started)))
		return device.ImageSource{}, err
	}
	src, err := d.finishScreenshot(raw, started)
	if err != nil {
		d.logEventCtx(ctx, eventlog.Warn, "android.screenshot",
			eventlog.Str("code", CodeOf(err)),
			eventlog.Duration("ms", time.Since(started)))
		return device.ImageSource{}, err
	}
	w, h := screenshotDimensions(raw)
	d.logEventCtx(ctx, eventlog.Debug, "android.screenshot",
		eventlog.Int("bytes", len(raw)),
		eventlog.Int("width", w),
		eventlog.Int("height", h),
		eventlog.Duration("ms", time.Since(started)))
	return src, nil
}

// screenshotDimensions extracts image width and height from a PNG IHDR or raw
// screencap header without decoding pixel data. Returns (0, 0) if unrecognized.
func screenshotDimensions(raw []byte) (int, int) {
	// PNG signature (8 bytes) + length (4) + "IHDR" (4) + width (4) + height (4).
	if len(raw) >= 24 &&
		raw[0] == 0x89 && raw[1] == 'P' && raw[2] == 'N' && raw[3] == 'G' &&
		raw[4] == '\r' && raw[5] == '\n' && raw[6] == 0x1a && raw[7] == '\n' &&
		raw[12] == 'I' && raw[13] == 'H' && raw[14] == 'D' && raw[15] == 'R' {
		w := int(binary.BigEndian.Uint32(raw[16:20]))
		h := int(binary.BigEndian.Uint32(raw[20:24]))
		if w > 0 && h > 0 {
			return w, h
		}
		return 0, 0
	}
	// Raw screencap header: little-endian uint32 width, height, format.
	if len(raw) >= 12 {
		w := int(binary.LittleEndian.Uint32(raw[0:4]))
		h := int(binary.LittleEndian.Uint32(raw[4:8]))
		if w > 0 && h > 0 {
			return w, h
		}
	}
	return 0, 0
}

// finishScreenshot applies the shared source bounds and format contract to the
// bytes from one transport read. It leaves full decoding to the encoder.
func (d *Device) finishScreenshot(raw []byte, started time.Time) (device.ImageSource, error) {
	if err := imaging.ValidateSource(raw); err != nil {
		if errors.Is(err, imaging.ErrTooLarge) {
			return device.ImageSource{}, newErr(CodeOutputTooBig, "the screenshot exceeds the source limit", nil)
		}
		return device.ImageSource{}, newErr(CodeAvailability, "the screenshot format is invalid", nil)
	}
	return device.ImageSource{Data: raw, CapturedAt: started}, nil
}

func (d *Device) screenshotTimeout() time.Duration {
	if d.timeout < 10*time.Second {
		return 10 * time.Second
	}
	return d.timeout
}

// ProbeDisplay resolves the original display, its SurfaceFlinger layer and any
// explicit logical geometry carried by the same display read.
func (d *Device) ProbeDisplay(ctx context.Context, target device.DisplayTarget) (state device.DisplayState, err error) {
	if d == nil {
		return device.DisplayState{}, errNilDevice
	}
	started := time.Now()
	defer func() {
		if err != nil {
			d.logEventCtx(ctx, eventlog.Warn, "android.probe_display",
				eventlog.Int("display_id", target.ID),
				eventlog.Str("code", CodeOf(err)),
				eventlog.Duration("ms", time.Since(started)))
			return
		}
		presence := "absent"
		if state.Exists {
			presence = "present"
		}
		d.logEventCtx(ctx, eventlog.Debug, "android.probe_display",
			eventlog.Int("display_id", target.ID),
			eventlog.Str("state", presence),
			eventlog.Int("width", state.Width),
			eventlog.Int("height", state.Height),
			eventlog.Int("rotation", state.Rotation),
			eventlog.Duration("ms", time.Since(started)))
	}()
	if target.Primary() {
		return d.probePrimaryDisplay(ctx)
	}
	if !target.Virtual() || target.ID < 0 {
		return device.DisplayState{}, newErr(CodeInvalidArgs, "invalid display target", nil)
	}
	if !uuidPattern.MatchString(target.Generation) {
		return device.DisplayState{}, newErr(CodeInvalidArgs, "display generation must be a UUID", nil)
	}
	expected := "MobileUseAgent-" + target.Generation
	var logical logicalDisplay
	if target.ID > 0 {
		var err error
		logical, err = d.probeLogicalDisplay(ctx, target.ID)
		if err != nil || !logical.present {
			return device.DisplayState{}, err
		}
	}
	listing, err := d.shellChecked(ctx, "dumpsys SurfaceFlinger --display-id")
	if err != nil {
		return device.DisplayState{}, newErr(CodeDisplayUnknown, "the display surface listing is unreadable", nil)
	}
	records, readable := parseDisplayRecords(string(listing.Stdout))
	if !readable {
		return device.DisplayState{}, newErr(CodeDisplayUnknown, "the display surface listing is unreadable", nil)
	}
	var matches []uint64
	for _, record := range records {
		if record.name == expected {
			matches = append(matches, record.sfid)
		}
	}
	switch len(matches) {
	case 0:
		if target.ID == 0 {
			return device.DisplayState{}, nil
		}
	case 1:
		if logical.name == "" || logical.name == expected {
			state := device.DisplayState{Exists: true, SFID: matches[0]}
			// Only a record that belongs to this exact generation can supply
			// geometry: the displayId token and the managed name are both
			// verified against the requested target.
			if target.ID > 0 && logical.hasInfo && logical.name == expected &&
				logical.info.hasName && logical.info.name == expected {
				if width, height, rotation, ok := logical.info.geometry(); ok {
					state.Width, state.Height, state.Rotation, state.HasGeometry =
						width, height, rotation, true
				}
			}
			return state, nil
		}
		return device.DisplayState{}, newErr(CodeDisplayUnknown, "the display identifiers disagree", nil)
	default:
		return device.DisplayState{}, newErr(CodeDisplayUnknown, "more than one managed display surface is present", nil)
	}
	// The listings may change independently. Re-read DisplayManager before
	// deciding whether the logical ID is absent, reused, or still registering.
	recheck, err := d.probeLogicalDisplay(ctx, target.ID)
	if err != nil || !recheck.present {
		return device.DisplayState{}, err
	}
	if recheck.name != "" && recheck.name != expected {
		return device.DisplayState{}, nil
	}
	return device.DisplayState{}, newErr(CodeDisplayUnknown, "the managed display surface is not listed yet", nil)
}

func (d *Device) probePrimaryDisplay(ctx context.Context) (device.DisplayState, error) {
	listing, err := d.shellChecked(ctx, "dumpsys SurfaceFlinger --display-id")
	if err != nil {
		return device.DisplayState{}, err
	}
	sfid, ok := parseDisplayIDs(string(listing.Stdout)).primaryID()
	if !ok {
		return device.DisplayState{}, nil
	}
	logical, err := d.shellChecked(ctx, "dumpsys display")
	if err != nil {
		return device.DisplayState{}, err
	}
	info, ok := parsePrimaryDisplayInfo(string(logical.Stdout))
	if !ok {
		return device.DisplayState{}, nil
	}
	state := device.DisplayState{Exists: true, SFID: sfid}
	if width, height, rotation, ok := info.geometry(); ok {
		state.Width, state.Height, state.Rotation, state.HasGeometry = width, height, rotation, true
	}
	return state, nil
}

// logicalDisplay is the logical identity and effective DisplayInfo read from
// one `dumpsys display` payload.
type logicalDisplay struct {
	present bool
	name    string
	info    displayInfoRecord
	hasInfo bool
}

func (d *Device) probeLogicalDisplay(ctx context.Context, displayID int) (logicalDisplay, error) {
	logical, err := d.shellChecked(ctx, "dumpsys display")
	if err != nil || !displayIDMentioned(string(logical.Stdout)) {
		return logicalDisplay{}, newErr(CodeDisplayUnknown, "the logical display listing is unreadable", nil)
	}
	text := string(logical.Stdout)
	state := logicalDisplay{
		present: displayIDPresent(text, displayID),
		name:    logicalDisplayName(text, displayID),
	}
	state.info, state.hasInfo = parseDisplayInfo(text, displayID)
	return state, nil
}

// displayIDs holds the SurfaceFlinger ids grouped by display kind.
type displayIDs struct {
	primary []uint64
	virtual []uint64
}

// primaryID returns the single primary SurfaceFlinger id, if unambiguous.
func (ids displayIDs) primaryID() (uint64, bool) { return single(ids.primary) }

// virtualID returns the single virtual SurfaceFlinger id, if unambiguous.
func (ids displayIDs) virtualID() (uint64, bool) { return single(ids.virtual) }

func single(values []uint64) (uint64, bool) {
	if len(values) != 1 {
		return 0, false
	}
	return values[0], true
}

// parseDisplayIDs groups the primary and legacy managed surfaces.
func parseDisplayIDs(output string) displayIDs {
	var ids displayIDs
	records, _ := parseDisplayRecords(output)
	for _, record := range records {
		if record.primary {
			ids.primary = append(ids.primary, record.sfid)
		} else if record.name == "MobileUseAgent" {
			ids.virtual = append(ids.virtual, record.sfid)
		}
	}
	return ids
}

type displayRecord struct {
	sfid    uint64
	primary bool
	name    string
}

// parseDisplayRecords reads `dumpsys SurfaceFlinger --display-id` and reports
// whether the listing has enough structure to certify a missing name.
func parseDisplayRecords(output string) ([]displayRecord, bool) {
	var records []displayRecord
	complete := true
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Display ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			complete = false
			continue
		}
		sfid, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			complete = false
			continue
		}
		descriptor := strings.TrimSpace(strings.TrimPrefix(line, "Display "+fields[1]))
		record := displayRecord{sfid: sfid, primary: strings.HasPrefix(descriptor, "(HWC display 0)")}
		if _, value, found := strings.Cut(descriptor, `displayName="`); found {
			var closed bool
			record.name, _, closed = strings.Cut(value, `"`)
			complete = complete && closed
		} else if strings.HasPrefix(descriptor, "(Virtual display)") {
			complete = false
		}
		records = append(records, record)
	}
	return records, complete && len(records) > 0
}

// displayInfoRecord is one parsed DisplayInfo record from `dumpsys display`.
// The numeric fields stay raw even when incomplete so callers can distinguish
// a missing rotation from an explicit zero.
type displayInfoRecord struct {
	name        string
	hasName     bool
	width       int
	height      int
	rotation    int
	awake       bool
	hasRotation bool
}

// geometry returns the complete legal logical geometry of the record. A
// missing, malformed or out-of-range rotation never becomes rotation zero.
func (r displayInfoRecord) geometry() (width, height, rotation int, ok bool) {
	if r.width <= 0 || r.height <= 0 || !r.hasRotation || r.rotation < 0 || r.rotation > 3 {
		return 0, 0, 0, false
	}
	return r.width, r.height, r.rotation, true
}

// parseDisplayInfo reads the mOverrideDisplayInfo line of one logical display,
// falling back to mBaseDisplayInfo when the override record is absent.
func parseDisplayInfo(output string, displayID int) (displayInfoRecord, bool) {
	token := fmt.Sprintf("displayId %d,", displayID)
	line := ""
	for _, candidate := range strings.Split(output, "\n") {
		if strings.Contains(candidate, "mOverrideDisplayInfo=DisplayInfo{") &&
			strings.Contains(candidate, token) {
			line = candidate
			break
		}
	}
	if line == "" {
		for _, candidate := range strings.Split(output, "\n") {
			if strings.Contains(candidate, "mBaseDisplayInfo=DisplayInfo{") &&
				strings.Contains(candidate, token) {
				line = candidate
				break
			}
		}
	}
	if line == "" {
		return displayInfoRecord{}, false
	}
	index := strings.Index(line, token)
	if index < 0 {
		return displayInfoRecord{}, false
	}
	var record displayInfoRecord
	if _, rest, ok := strings.Cut(line, `DisplayInfo{"`); ok {
		if name, _, closed := strings.Cut(rest, `",`); closed {
			record.name, record.hasName = name, true
		}
	}
	record.width, record.height, record.rotation, record.awake, record.hasRotation =
		parseDisplayInfoFields(line[index:])
	return record, true
}

// parsePrimaryDisplayInfo reads the effective logical display info of display
// 0, preferring mOverrideDisplayInfo over mBaseDisplayInfo. A display that is
// not ON is treated as unavailable.
func parsePrimaryDisplayInfo(output string) (displayInfoRecord, bool) {
	record, ok := parseDisplayInfo(output, 0)
	if !ok || record.width <= 0 || record.height <= 0 || !record.awake {
		return displayInfoRecord{}, false
	}
	return record, true
}

// parseDisplayInfoFields extracts real size, rotation and state ON. hasRotation
// is true only when an explicit legal rotation field was present; a missing or
// malformed field is never reported as rotation zero.
func parseDisplayInfoFields(text string) (width, height, rotation int, awake, hasRotation bool) {
	for _, match := range realSizePattern.FindAllStringSubmatch(text, -1) {
		w, okW := parseIntStrict(match[1])
		h, okH := parseIntStrict(match[2])
		if okW && okH && w > 0 && h > 0 {
			width, height = w, h
			break
		}
	}
	if match := rotationPattern.FindStringSubmatch(text); match != nil {
		if value, ok := parseIntStrict(match[1]); ok && value >= 0 && value <= 3 {
			rotation, hasRotation = value, true
		}
	}
	awake = strings.Contains(text, "state ON,") || strings.Contains(text, "state ON}")
	return width, height, rotation, awake, hasRotation
}

// logicalDisplayName reads the name of the same logical ID from a complete
// DisplayInfo record. Conflicting names leave its identity unknown.
func logicalDisplayName(output string, displayID int) string {
	id := fmt.Sprintf("displayId %d,", displayID)
	var name string
	for _, line := range strings.Split(output, "\n") {
		_, info, ok := strings.Cut(line, `DisplayInfo{"`)
		if !ok {
			continue
		}
		candidate, fields, ok := strings.Cut(info, `",`)
		if !ok || candidate == "" || !strings.HasSuffix(strings.TrimSpace(fields), "}") || !strings.Contains(fields, id) {
			continue
		}
		if name != "" && name != candidate {
			return ""
		}
		name = candidate
	}
	return name
}

// displayIDPresent reports whether the logical dump names the display id.
func displayIDPresent(output string, displayID int) bool {
	needles := []string{
		fmt.Sprintf("mDisplayId=%d\n", displayID),
		fmt.Sprintf("mDisplayId=%d\r\n", displayID),
		fmt.Sprintf("mDisplayId=%d ", displayID),
		fmt.Sprintf("displayId %d,", displayID),
		fmt.Sprintf("mDisplayId %d,", displayID),
	}
	for _, needle := range needles {
		if strings.Contains(output, needle) {
			return true
		}
	}
	return false
}

// displayIDMentioned reports whether the display dump contains at least one
// display record, so "target absent" can be distinguished from an unreadable
// or truncated dump.
func displayIDMentioned(output string) bool {
	return strings.Contains(output, "mDisplayId=") || strings.Contains(output, "displayId ")
}

// Capture reads one target display's hierarchy, foreground and tasks and
// returns an immutable capture. It never publishes or modifies state.
func (d *Device) Capture(ctx context.Context, display device.Display) (device.Capture, error) {
	c, _, err := d.capture(ctx, display, false)
	return c, err
}

func (d *Device) CaptureWithEvidence(ctx context.Context, display device.Display) (device.Capture, device.CaptureEvidence, error) {
	return d.capture(ctx, display, true)
}

func (d *Device) capture(ctx context.Context, display device.Display, evidence bool) (device.Capture, device.CaptureEvidence, error) {
	var sidecar device.CaptureEvidence
	if d == nil {
		return device.Capture{}, sidecar, errNilDevice
	}
	if display.ID < 0 || display.Width <= 0 || display.Height <= 0 {
		return device.Capture{}, sidecar, newErr(CodeInvalidArgs, "invalid target display", nil)
	}
	if ctx == nil {
		return device.Capture{}, sidecar, errContextEnded
	}
	started := time.Now()
	var previewStart, previewEnd int64
	if display.ID > 0 {
		previewStart = d.PreviewBootMS()
	}
	fgCtx, fgCancel := context.WithCancel(ctx)
	defer fgCancel()
	type fgResult struct {
		value device.Foreground
		err   error
	}
	fgCh := make(chan fgResult, 1)
	go func() {
		value, ferr := d.Foreground(fgCtx, display.ID)
		fgCh <- fgResult{value, ferr}
	}()
	// Retain the original view structure. Compact is a reading projection.
	const compressed = false
	xmlBytes, source, err := d.fetchHierarchySource(ctx, display.ID, compressed, maxHierarchyDepth,
		d.captureTimeout())
	if err != nil {
		return device.Capture{}, sidecar, err
	}
	frame, err := parseHierarchyFrame(xmlBytes, display)
	if err != nil {
		d.logEventCtx(ctx, eventlog.Warn, "android.capture.failed",
			eventlog.Int("display_id", display.ID),
			eventlog.Str("reason", "hierarchy"),
			eventlog.Duration("ms", time.Since(started)))
		return device.Capture{}, sidecar, err
	}
	resolved := display
	if confirmed, ok := resolveDisplayGeometry(frame.evidence, display); ok {
		resolved = confirmed
	}
	nodes, root := frame.nodes, frame.root
	syntheticRoot := len(nodes) == 0
	if syntheticRoot {
		// A valid dump with no window on the target display is a legal empty
		// screen. Publish one synthetic display root; never invent descendants.
		node := displayRootNode(display.ID, resolved.Width, resolved.Height)
		node.Index = 0
		nodes = []device.RawNode{node}
		root = 0
	} else {
		nodes, root = connectDisplayWindows(nodes, root, display.ID, resolved.Width, resolved.Height)
	}
	if display.ID != 0 && containsPackage(nodes, d.controlPackage) {
		// The control App must never be reachable through a virtual display tree;
		// an isolation violation fails the capture instead of being filtered.
		d.logEventCtx(ctx, eventlog.Warn, "android.capture.failed",
			eventlog.Int("display_id", display.ID),
			eventlog.Str("reason", "control_ui"))
		return device.Capture{}, sidecar, newErr(CodeDisplayAbsent, "the control UI was captured on the virtual display", nil)
	}
	fg := <-fgCh
	if display.ID > 0 {
		previewEnd = d.PreviewBootMS()
	}
	foreground, ferr := fg.value, fg.err
	if ferr != nil {
		// Foreground is descriptive evidence; an unreadable source is unknown, not
		// a failed capture.
		foreground = unknownForeground("foreground_unreadable")
	}
	capture := device.Capture{
		PreviewStartMS:       previewStart,
		PreviewEndMS:         previewEnd,
		PreviewSyntheticRoot: syntheticRoot,
		Display:              resolved,
		Nodes:                stampCapture(nodes),
		Root:                 root,
		Foreground:           foreground,
		DisplayEvidence:      frame.evidence,
		Windows:              frame.windows,
		WindowListKnown:      frame.windowKnown,
		WindowListOverflow:   frame.windowFull,
		WindowListMalformed:  frame.windowMalformed,
		// CapturedAt is the start of the hierarchy read (T), not the end of
		// the dumpsys/foreground work, so freshness and image pairing use the
		// earliest actual source time.
		CapturedAt: started,
	}
	d.logEventCtx(ctx, eventlog.Debug, "android.capture.done",
		eventlog.Int("display_id", display.ID),
		eventlog.Str("source", source),
		eventlog.Int("count", len(nodes)),
		eventlog.Int("bytes", len(xmlBytes)),
		eventlog.Duration("ms", time.Since(started)))
	if evidence {
		sidecar.Source, sidecar.Compressed, sidecar.MaxDepth = source, compressed, maxHierarchyDepth
		if len(xmlBytes) > device.EvidenceXMLLimit {
			sidecar.XMLOverLimit = true
		} else {
			sidecar.XML = xmlBytes
		}
	}
	return capture, sidecar, nil
}

// stampCapture replaces every child slice with a copy so later callers cannot
// mutate the source node records through aliasing.
func stampCapture(nodes []device.RawNode) []device.RawNode {
	if len(nodes) == 0 {
		return nodes
	}
	for index := range nodes {
		if len(nodes[index].Children) > 0 {
			children := make([]int, len(nodes[index].Children))
			copy(children, nodes[index].Children)
			nodes[index].Children = children
		}
	}
	return nodes
}

// containsPackage reports whether any node belongs to the package.
func containsPackage(nodes []device.RawNode, pkg string) bool {
	for index := range nodes {
		if nodes[index].Package == pkg {
			return true
		}
	}
	return false
}

// captureTimeout allows a slow first hierarchy dump after server start.
func (d *Device) captureTimeout() time.Duration {
	if d.timeout < 15*time.Second {
		return 15 * time.Second
	}
	return d.timeout
}

// hashFile returns the lowercase hex SHA-256 of one local file.
func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", newErr(CodeArtifact, "the local artifact could not be read", err)
	}
	defer func() { _ = file.Close() }()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", newErr(CodeArtifact, "the local artifact could not be read", err)
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// artifactDigestUnderTest lets unit tests substitute a known digest; it is empty
// in production, where U2JarSHA256 is always the expected value.
var artifactDigestUnderTest string

// expectedArtifactDigest returns the digest a local artifact must carry.
func expectedArtifactDigest() string {
	if artifactDigestUnderTest != "" {
		return artifactDigestUnderTest
	}
	return U2JarSHA256
}

// sha256Hex returns the lowercase hex SHA-256 of data.
func sha256Hex(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// verifyLocalJar checks the local artifact against the pinned hash.
func verifyLocalJar(path string) (string, error) {
	if path == "" {
		return "", newErr(CodeArtifact, "no local u2 artifact is configured", nil)
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", newErr(CodeArtifact, "the local u2 artifact is missing", err)
	}
	sum, err := hashFile(path)
	if err != nil {
		return "", err
	}
	if sum != expectedArtifactDigest() {
		return "", newErr(CodeArtifact, "the local u2 artifact has an unexpected SHA-256", nil)
	}
	return sum, nil
}

// uuidPattern is the RFC 4122 textual form accepted for display identities.
var uuidPattern = regexp.MustCompile(
	`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func isHex64(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// firstField returns the first whitespace-separated token of the bytes.
func firstField(data []byte) string {
	for _, field := range bytes.Fields(data) {
		return string(field)
	}
	return ""
}
