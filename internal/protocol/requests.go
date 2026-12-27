package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"regexp"
	"regexp/syntax"
	"unicode/utf8"
)

// The maximum sizes are fixed internal policy; callers set no timeout/TTL.
const (
	MaxTextRunes        = 4096
	MaxNotifyTitleRunes = 128
	MaxQueryRunes       = 256
	MaxCommandRunes     = 4096
	MaxWaitMS           = 10000
	MaxReferenceLen     = 64
	// MaxQueryRegexProgram bounds the compiled RE2 program of one compact
	// regex condition. It keeps one frame's worst-case match work and the
	// retained matcher memory inside a fixed budget; patterns that expand past
	// it are rejected at admission.
	MaxQueryRegexProgram = 4096
	// MaxSubmitRefLen bounds the text-only submit_ref member on its own; the
	// value shares no budget with a session reference or any other member.
	MaxSubmitRefLen = 64

	// Wait timeout bounds in seconds. The upper bound keeps one synchronous
	// wait inside the fixed 90s HTTP ceiling once the bounded verification
	// acquisition of phase C is added; the lower bound is the shortest useful
	// wait and is raised to 2s when a three-frame stability gate is required.
	MinWaitTimeoutSeconds = 1
	MaxWaitTimeoutSeconds = 40
	// MinStableWaitTimeoutSeconds is the shortest timeout that can contain the
	// fixed three-frame stability gate.
	MinStableWaitTimeoutSeconds = 2
	// Only act.wait_for can omit timeout_s. A standalone wait requires it.
	DefaultActWaitTimeoutSeconds = 5

	// Watch frame-rate values form a closed set of 0.5, 1 and 2 frames per
	// second. No interpolated, negative or larger value is admitted, so the
	// beat interval is always one of 2000ms, 1000ms and 500ms.
	WatchFPSHalf   = 0.5
	WatchFPSNormal = 1
	WatchFPSFast   = 2

	// Watch defaults apply only to an omitted member; a supplied value always
	// keeps its presence. The frame-count bounds are inclusive.
	DefaultWatchFPS    = WatchFPSNormal
	MinWatchFrames     = 2
	MaxWatchFrames     = 12
	DefaultWatchFrames = 6

	// Managed shell execution budget bounds in seconds. The default is used
	// when the caller omits timeout_s; an explicit value is the supervised
	// runner budget. The engine adds its own dispatch and confirmation margin
	// outside this range.
	MinShellTimeoutSeconds     = 1
	MaxShellTimeoutSeconds     = 900
	DefaultShellTimeoutSeconds = 60

	// Explicit keepalive duration bounds in minutes. The default applies only
	// to an omitted duration; an explicit value replaces the ordinary deadline.
	DefaultKeepaliveDurationMinutes = 30
	MinKeepaliveDurationMinutes     = 5
	MaxKeepaliveDurationMinutes     = 120

	// UTC-offset calibration sample bounds in whole minutes (18 hours in either
	// direction). A legal integer outside this range is ignored by the service,
	// never rejected as a malformed beat.
	MinUTCOffsetMinutes = -1080
	MaxUTCOffsetMinutes = 1080
)

// StartRequest is start(); the object must be empty.
type StartRequest struct{}

// StatusRequest is status(reference=None).
type StatusRequest struct {
	Reference string
	HasRef    bool
}

// ObserveRequest is observe(reference, full=false, image=false, wait_ms=0).
type ObserveRequest struct {
	Reference string
	Full      bool
	Image     bool
	WaitMS    int
}

// WaitForRequest selects a compact target, a stability gate, or a timed wait.
type WaitForRequest struct {
	Reference      string       `json:"reference"`
	Target         *QueryTarget `json:"target,omitzero"`
	State          *QueryState  `json:"state,omitzero"`
	Until          string       `json:"until,omitzero"`
	TimeoutSeconds int          `json:"timeout_s"`
	Stable         bool         `json:"stable"`
	Full           bool         `json:"full"`
	Image          bool         `json:"image"`
}

// SnapRequest selects one live frame. Pointers preserve omitted fields,
// especially the distinction between an absent strict and explicit false.
type SnapRequest struct {
	Reference string
	Node      *string
	Region    *SnapRegion
	Strict    *bool
}

// SnapRegion carries exactly one of the preset name and a display-pixel rectangle.
type SnapRegion struct {
	Preset string
	Rect   *Bounds
}

// Validate checks the wire shape. Coordinate validation needs the referenced O.
func (r *SnapRequest) Validate() *APIError {
	if r == nil {
		return Invalid("snap 请求缺失")
	}
	if err := checkReference(r.Reference); err != nil {
		return err
	}
	if r.Node != nil && (!ValidPublicRef(*r.Node) || r.Reference[0] != 'O' || r.Region != nil) {
		return Invalid("node 需要 O 和有效节点编号，不能与 region 同用")
	}
	if r.Strict != nil && r.Node == nil {
		return Invalid("strict 仅可与 node 同用")
	}
	if region := r.Region; region != nil {
		if region.Rect != nil {
			if region.Preset != "" || r.Reference[0] != 'O' {
				return Invalid("矩形选区需要 O 且不能与预设同用")
			}
		} else if region.Preset != "top" && region.Preset != "middle" && region.Preset != "bottom" {
			return Invalid("region 选区无效")
		}
	}
	return nil
}

// InScreen requires a nonempty half-open crop fully inside the display.
func (b Bounds) InScreen(width, height int) bool {
	return b.Left >= 0 && b.Top >= 0 && b.Left < b.Right && b.Top < b.Bottom && b.Right <= width && b.Bottom <= height
}

// BoundsFor resolves a validated region in the current logical orientation.
func (r SnapRegion) BoundsFor(width, height int) Bounds {
	if r.Rect != nil {
		return *r.Rect
	}
	// Split quotient and remainder so even a hostile screen size cannot overflow.
	tenth := func(k, round int) int { return (height/10)*k + (height%10*k+round)/10 }
	switch r.Preset {
	case "top":
		return Bounds{0, 0, width, tenth(4, 9)}
	case "middle":
		return Bounds{0, tenth(3, 0), width, tenth(7, 9)}
	case "bottom":
		return Bounds{0, tenth(6, 0), width, height}
	}
	return Bounds{}
}

// DecodeCropBounds checks the exact integer representation before the caller
// applies the geometry rules for a request or for delivered metadata.
func DecodeCropBounds(raw []byte) (Bounds, error) {
	var v [4]*int
	if err := json.Unmarshal(raw, &v); err != nil {
		return Bounds{}, err
	}
	for _, n := range v {
		if n == nil {
			return Bounds{}, errors.New("crop requires four integers")
		}
	}
	return Bounds{*v[0], *v[1], *v[2], *v[3]}, nil
}

// WatchRequest is watch(reference, fps=1, frames=6): one read-only burst of
// display frames returned as a single contact sheet. FPS and Frames keep an
// explicit presence flag so an omitted member can never be confused with a
// supplied value, including a supplied default; EffectiveFPS and
// EffectiveFrames apply the fixed defaults without changing presence.
type WatchRequest struct {
	Reference string
	FPS       float64
	HasFPS    bool
	Frames    int
	HasFrames bool
}

// ActWatchOptions is the optional act post-action burst member. It reuses the
// closed watch frame-rate set, the frame-count bounds, the defaults and the
// presence rules of WatchRequest. It is a request plan only: the engine binds
// it to the already-admitted action, the action's display snapshot and the
// action's original work deadline.
type ActWatchOptions struct {
	FPS       float64
	HasFPS    bool
	Frames    int
	HasFrames bool
}

// effectiveWatchFPS is the single shared fps rule of the watch request and the
// act watch member.
func effectiveWatchFPS(fps float64, has bool) (float64, *APIError) {
	if !has {
		return DefaultWatchFPS, nil
	}
	if !ValidWatchFPS(fps) {
		return 0, Invalid("fps 只接受 0.5、1 或 2")
	}
	return fps, nil
}

// effectiveWatchFrames is the single shared frame-count rule of the watch
// request and the act watch member.
func effectiveWatchFrames(frames int, has bool) (int, *APIError) {
	if !has {
		return DefaultWatchFrames, nil
	}
	if frames < MinWatchFrames || frames > MaxWatchFrames {
		return 0, Invalid("frames 必须是 2～12 的整数").WithDetail("limit", MaxWatchFrames)
	}
	return frames, nil
}

// ValidWatchFPS reports whether value belongs to the closed watch frame-rate
// set. NaN and infinities match no member and are therefore rejected together
// with every interpolated, non-positive or larger value.
func ValidWatchFPS(value float64) bool {
	switch value {
	case WatchFPSHalf, WatchFPSNormal, WatchFPSFast:
		return true
	default:
		return false
	}
}

// EffectiveFPS applies the shared default and closed-set rule without changing
// presence. Direct engine calls, the strict decoder and the canonical encoder
// use the same check.
func (r *WatchRequest) EffectiveFPS() (float64, *APIError) {
	return effectiveWatchFPS(r.FPS, r.HasFPS)
}

// EffectiveFrames applies the shared default and range rule without changing
// presence. Direct engine calls, the strict decoder and the canonical encoder
// use the same check.
func (r *WatchRequest) EffectiveFrames() (int, *APIError) {
	return effectiveWatchFrames(r.Frames, r.HasFrames)
}

// EffectiveFPS applies the shared watch default and closed-set rule to the act
// burst member.
func (o *ActWatchOptions) EffectiveFPS() (float64, *APIError) {
	if o == nil {
		return DefaultWatchFPS, nil
	}
	return effectiveWatchFPS(o.FPS, o.HasFPS)
}

// EffectiveFrames applies the shared watch frame-count rule to the act burst
// member.
func (o *ActWatchOptions) EffectiveFrames() (int, *APIError) {
	if o == nil {
		return DefaultWatchFrames, nil
	}
	return effectiveWatchFrames(o.Frames, o.HasFrames)
}

// EndRequest is end(reference, allow_borrowed=false). allow_borrowed only
// widens the active virtual session's borrowed-task protection; it never
// changes an already ended session or a primary session.
type EndRequest struct {
	Reference     string
	AllowBorrowed bool
}

// Scroll direction values name the requested reading/viewport direction. They
// are case-sensitive; the service never proves a device scroll axis from them.
const (
	ScrollDirectionUp    = "up"
	ScrollDirectionDown  = "down"
	ScrollDirectionLeft  = "left"
	ScrollDirectionRight = "right"
)

// Scroll amount values bound one controlled scroll attempt. The set is closed:
// no percentage string and no number is ever accepted.
const (
	ScrollAmountStep = "step"
	ScrollAmountHalf = "half"
	ScrollAmountPage = "page"
	ScrollAmountFull = "full"
)

// validScrollAmount reports whether amount belongs to the closed travel-amount
// set. The empty string is the decode default and is not a member.
func validScrollAmount(amount string) bool {
	switch amount {
	case ScrollAmountStep, ScrollAmountHalf, ScrollAmountPage, ScrollAmountFull:
		return true
	default:
		return false
	}
}

// Pinch direction values name the contact-gap change of one two-contact
// gesture. The set is closed and case-sensitive: expand widens the gap between
// both contacts, contract narrows it. Scroll keeps its own four directions.
const (
	GestureDirectionExpand   = "expand"
	GestureDirectionContract = "contract"
)

// Pinch amount values bound one two-contact gesture. The set is closed: no
// percentage string, no number and none of the scroll travel tiers.
const (
	PinchAmountSmall  = "small"
	PinchAmountNormal = "normal"
)

// validGestureDirection reports whether direction belongs to the closed pinch
// direction set. Scroll directions are not members.
func validGestureDirection(direction string) bool {
	switch direction {
	case GestureDirectionExpand, GestureDirectionContract:
		return true
	default:
		return false
	}
}

// validPinchAmount reports whether amount belongs to the closed pinch set. The
// empty string is the decode default and is not a member.
func validPinchAmount(amount string) bool {
	switch amount {
	case PinchAmountSmall, PinchAmountNormal:
		return true
	default:
		return false
	}
}

// Swipe duration bounds in milliseconds. An omitted duration means
// DefaultSwipeDurationMS; zero is not a valid explicit duration.
const (
	DefaultSwipeDurationMS = 300
	MinSwipeDurationMS     = 50
	MaxSwipeDurationMS     = 2000
)

// SubmitRefEnterKey is the closed submit_ref literal that names the one bounded
// ENTER submission path. It is a fixed lowercase token and can never collide
// with the public node-ref grammar (ValidPublicRef).
const SubmitRefEnterKey = "enter_key"

// Target is exactly one of a public ref or absolute screen coordinates.
type Target struct {
	UseRef bool
	Ref    string
	X, Y   int
}

// Operation is one strict act branch.
type Operation struct {
	Type   string
	Target *Target
	From   *Point
	To     *Point
	Key    string
	Text   string
	// Modifiers is the key-only optional modifier list. It is stored in the
	// canonical KeyModifierOrder; HasModifiers records whether the member
	// appeared at all, so an omitted member is never confused with an empty
	// array.
	Modifiers    []string
	HasModifiers bool
	// Container is the scroll-only container selector; it has the same
	// reference-or-coordinate semantics as Target.
	Container *Target
	// Direction is shared by the scroll and pinch branches with a
	// branch-specific closed set: the ScrollDirection* values for scroll and
	// GestureDirectionExpand/GestureDirectionContract for pinch.
	Direction string
	// Amount is shared by the scroll and pinch branches with a branch-specific
	// closed set: ScrollAmountStep, ScrollAmountHalf, ScrollAmountPage (the
	// scroll decode default) or ScrollAmountFull for scroll, and
	// PinchAmountSmall or PinchAmountNormal (the pinch decode default) for
	// pinch.
	Amount string
	// DurationMS is the swipe-only gesture duration. An omitted wire duration
	// decodes to DefaultSwipeDurationMS; the encoder omits it when zero.
	DurationMS int
	// Bubble is the presence-aware tap/long_press member. It only applies to a
	// ref target: omitted means effective true, explicit false disables the one
	// nearest-interactive-ancestor lift, and an explicit member on a coordinate
	// target or any other operation type is rejected.
	Bubble    bool
	HasBubble bool
	// AssumeAction applies only to the requested ref, never to a delegate.
	AssumeAction    bool
	HasAssumeAction bool
	// AutoSubmit is the presence-aware text member. Omitted means effective
	// false (write only). Explicit true allows one bounded submission after
	// independent rechecking of the field and submit context.
	AutoSubmit    bool
	HasAutoSubmit bool
	// SubmitRef is the presence-aware text member that names the submission
	// target: SubmitRefEnterKey (the default when AutoSubmit is true) or one
	// public n-prefixed node ref. Other operation types cannot carry it, and
	// supplying SubmitRef when AutoSubmit is omitted or false is rejected.
	SubmitRef    string
	HasSubmitRef bool
}

// EffectiveBubble returns the branch-qualified value. It is meaningful only
// for a ref tap/long_press; callers use ValidateEffectiveDefaults first.
func (o *Operation) EffectiveBubble() bool {
	return o == nil || !o.HasBubble || o.Bubble
}

// EffectiveAutoSubmit returns the branch-qualified submission switch. It is
// meaningful only for text; callers use ValidateEffectiveDefaults first.
// Omitted means effective false; only explicit auto_submit=true submits.
func (o *Operation) EffectiveAutoSubmit() bool {
	return o != nil && o.HasAutoSubmit && o.AutoSubmit
}

// EffectiveSubmitRef returns the branch-qualified submission selector. An
// omitted member defaults to SubmitRefEnterKey. It is meaningful only for
// text with EffectiveAutoSubmit() == true; callers gate submission with
// EffectiveAutoSubmit and ValidateEffectiveDefaults rejects SubmitRef when
// AutoSubmit is omitted or false.
func (o *Operation) EffectiveSubmitRef() string {
	if o == nil || !o.HasSubmitRef || o.SubmitRef == "" {
		return SubmitRefEnterKey
	}
	return o.SubmitRef
}

// IsSubmitTap reports whether this operation submits by tapping a public node:
// it is a text operation, AutoSubmit is effectively true, and the effective
// submit_ref is not SubmitRefEnterKey. It never looks a node up and never
// proves the ref exists; callers use ValidateEffectiveDefaults first so a
// present value is one of the two admitted shapes.
func (o *Operation) IsSubmitTap() bool {
	if o == nil || o.Type != "text" || !o.EffectiveAutoSubmit() {
		return false
	}
	return o.EffectiveSubmitRef() != SubmitRefEnterKey
}

// ValidateEffectiveDefaults checks the closed membership rules shared by HTTP
// decode, the canonical encoder, MCP argument conversion and direct engine
// calls. It never computes a default for a branch where the member is invalid.
func (o *Operation) ValidateEffectiveDefaults() *APIError {
	if o == nil {
		return Invalid("act 缺少动作参数")
	}
	if o.HasAssumeAction && ((o.Type != "tap" && o.Type != "long_press") || o.Target == nil || !o.Target.UseRef) {
		return Invalid("assume_action 只适用于 tap 或 long_press 的 ref 目标")
	}
	switch o.Type {
	case "tap", "long_press":
		if o.HasAutoSubmit || o.HasSubmitRef {
			return Invalid("auto_submit 与 submit_ref 只适用于 text")
		}
		if o.HasModifiers || o.Modifiers != nil {
			return Invalid("modifiers 只适用于 key")
		}
		if o.HasBubble && (o.Target == nil || !o.Target.UseRef) {
			return Invalid("bubble 只适用于 ref 目标；坐标目标不接受 bubble")
		}
	case "text":
		if o.HasBubble {
			return Invalid("bubble 只适用于 tap 或 long_press 的 ref 目标")
		}
		if o.HasModifiers || o.Modifiers != nil {
			return Invalid("modifiers 只适用于 key")
		}
		// submit_ref is only admitted when auto_submit is explicitly true;
		// supplying it while auto_submit is omitted or false is rejected before
		// claiming O so callers never get a silently dropped submission target.
		if o.HasSubmitRef {
			if !o.EffectiveAutoSubmit() {
				return Invalid("submit_ref 仅在 auto_submit=true 时允许")
			}
			if apiErr := checkSubmitRef(o.SubmitRef); apiErr != nil {
				return apiErr
			}
		}
	case "key":
		if o.Target != nil || o.From != nil || o.To != nil || o.Text != "" ||
			o.Container != nil || o.Direction != "" || o.Amount != "" || o.DurationMS != 0 {
			return Invalid("key 操作只接受 key 与可选的 modifiers")
		}
		if o.HasBubble {
			return Invalid("bubble 只适用于 tap 或 long_press 的 ref 目标")
		}
		if o.HasAutoSubmit || o.HasSubmitRef {
			return Invalid("auto_submit 与 submit_ref 只适用于 text")
		}
		if !Keys[o.Key] {
			return NewError(Status(CodeInvalidKey), CodeInvalidKey, "不支持的按键")
		}
		if _, apiErr := validateKeyModifiers(o.Key, o.Modifiers,
			o.HasModifiers || o.Modifiers != nil); apiErr != nil {
			return apiErr
		}
	case "double_tap":
		// The pixel double tap accepts nothing but one coordinate target. Every
		// other member is rejected by presence, so bubble=false cannot ride
		// along as a default-looking value.
		if o.hasForeignGestureMembers() || o.Direction != "" || o.Amount != "" {
			return Invalid("double_tap 只接受 target 的 {x,y} 坐标")
		}
		return validateCoordinateTarget(o.Target)
	case "pinch":
		if o.hasForeignGestureMembers() {
			return Invalid("pinch 只接受 target 的 {x,y} 坐标、direction 与可选的 amount")
		}
		if apiErr := validateCoordinateTarget(o.Target); apiErr != nil {
			return apiErr
		}
		if !validGestureDirection(o.Direction) {
			return Invalid("pinch 的 direction 只接受 expand 或 contract")
		}
		// An omitted amount normalizes to normal; the canonical encoder then
		// writes it explicitly, so decode, encode and direct engine construction
		// all observe the same value.
		if o.Amount == "" {
			o.Amount = PinchAmountNormal
		} else if !validPinchAmount(o.Amount) {
			return Invalid("pinch 的 amount 只接受 small 或 normal")
		}
	default:
		if o.HasBubble {
			return Invalid("bubble 只适用于 tap 或 long_press 的 ref 目标")
		}
		if o.HasAutoSubmit || o.HasSubmitRef {
			return Invalid("auto_submit 与 submit_ref 只适用于 text")
		}
		if o.HasModifiers || o.Modifiers != nil {
			return Invalid("modifiers 只适用于 key")
		}
	}
	return nil
}

// hasForeignGestureMembers reports whether a gesture branch carries a member
// that belongs to another act branch. Direction and amount are deliberately
// excluded because pinch shares them; double_tap checks those separately.
func (o *Operation) hasForeignGestureMembers() bool {
	return o.From != nil || o.To != nil || o.Key != "" ||
		o.HasModifiers || o.Modifiers != nil || o.Text != "" || o.Container != nil ||
		o.DurationMS != 0 || o.HasBubble || o.HasAutoSubmit || o.HasSubmitRef
}

// validateCoordinateTarget admits exactly one non-negative pixel target. Both
// gesture branches are pixel-anchored, so a ref selector is never resolved into
// a point and no negative coordinate is accepted.
func validateCoordinateTarget(target *Target) *APIError {
	if target == nil {
		return Invalid("该操作需要 {x,y} 坐标目标")
	}
	if target.UseRef {
		return Invalid("该操作只接受 {x,y} 坐标目标")
	}
	if target.X < 0 || target.Y < 0 {
		return Invalid("坐标不能为负")
	}
	return nil
}

// checkSubmitRef admits exactly the closed ENTER literal or one public node
// ref, never an empty or over-long value.
func checkSubmitRef(ref string) *APIError {
	if ref == "" {
		return Invalid("submit_ref 不能为空")
	}
	if len(ref) > MaxSubmitRefLen {
		return Invalid("submit_ref 长度超限").WithDetail("limit", MaxSubmitRefLen)
	}
	if ref == SubmitRefEnterKey {
		return nil
	}
	if !ValidPublicRef(ref) {
		return Invalid("submit_ref 只接受 enter_key 或公开节点编号")
	}
	return nil
}

// Point is one absolute screen coordinate.
type Point struct{ X, Y int }

// ActRequest selects at most one post-action plan. Only watch excludes image.
type ActRequest struct {
	Reference string
	Operation Operation
	Image     bool
	Watch     *ActWatchOptions
	WaitFor   *ActWaitOptions
}

// ActWaitOptions reuses the page query and wait modes of WaitForRequest.
// Reference and image belong to the enclosing action. A nil TimeoutSeconds
// selects the default, while an explicit zero is invalid.
type ActWaitOptions struct {
	Target         *QueryTarget `json:"target,omitzero"`
	State          *QueryState  `json:"state,omitzero"`
	Until          string       `json:"until,omitzero"`
	TimeoutSeconds *int         `json:"timeout_s,omitzero"`
	Stable         bool         `json:"stable,omitzero"`
	Full           bool         `json:"full,omitzero"`
}

// Keys is the fixed key whitelist. It admits application-level navigation,
// editing, clipboard and alphanumeric keys; device-control keys (volume,
// media, power and similar) are deliberately absent.
var Keys = map[string]bool{
	"BACK": true, "ENTER": true, "DEL": true, "TAB": true, "ESCAPE": true,
	"DPAD_UP": true, "DPAD_DOWN": true,
	"DPAD_LEFT": true, "DPAD_RIGHT": true, "DPAD_CENTER": true,
	"FORWARD_DEL": true, "MOVE_HOME": true, "MOVE_END": true,
	"PAGE_UP": true, "PAGE_DOWN": true, "SPACE": true, "MENU": true, "SEARCH": true,
	"COPY": true, "CUT": true, "PASTE": true,
	"HOME": true, "APP_SWITCH": true,
	"A": true, "B": true, "C": true, "D": true, "E": true, "F": true, "G": true,
	"H": true, "I": true, "J": true, "K": true, "L": true, "M": true, "N": true,
	"O": true, "P": true, "Q": true, "R": true, "S": true, "T": true, "U": true,
	"V": true, "W": true, "X": true, "Y": true, "Z": true,
	"0": true, "1": true, "2": true, "3": true, "4": true,
	"5": true, "6": true, "7": true, "8": true, "9": true,
}

// Key modifier names. KeyModifierOrder is the one canonical order: every
// admitted combination is sorted by it, so the settle tier, the control
// summary and the Android command line all observe the same sequence.
const (
	KeyModifierCtrl  = "CTRL"
	KeyModifierAlt   = "ALT"
	KeyModifierShift = "SHIFT"
	KeyModifierMeta  = "META"
)

// KeyModifierOrder is the fixed modifier order from outermost to innermost.
var KeyModifierOrder = []string{
	KeyModifierCtrl, KeyModifierAlt, KeyModifierShift, KeyModifierMeta,
}

// IsKeyModifier reports whether name belongs to the closed modifier set.
func IsKeyModifier(name string) bool {
	for _, candidate := range KeyModifierOrder {
		if name == candidate {
			return true
		}
	}
	return false
}

// CanonicalizeKeyModifiers returns a new slice that holds the admitted
// modifiers in KeyModifierOrder. Unknown names are dropped; callers validate
// membership first so a malformed value never reaches here. The caller's
// slice is never modified.
func CanonicalizeKeyModifiers(modifiers []string) []string {
	if len(modifiers) == 0 {
		return nil
	}
	canonical := make([]string, 0, len(modifiers))
	for _, want := range KeyModifierOrder {
		for _, got := range modifiers {
			if got == want {
				canonical = append(canonical, want)
				break
			}
		}
	}
	return canonical
}

// HasKeyModifier reports whether the slice contains name.
func HasKeyModifier(modifiers []string, name string) bool {
	for _, modifier := range modifiers {
		if modifier == name {
			return true
		}
	}
	return false
}

// IsLetterKey reports whether key is one uppercase A-Z key.
func IsLetterKey(key string) bool {
	return len(key) == 1 && key[0] >= 'A' && key[0] <= 'Z'
}

// IsDigitKey reports whether key is one 0-9 key.
func IsDigitKey(key string) bool {
	return len(key) == 1 && key[0] >= '0' && key[0] <= '9'
}

// IsAlphanumericKey reports whether key is one uppercase letter or digit.
func IsAlphanumericKey(key string) bool {
	return IsLetterKey(key) || IsDigitKey(key)
}

// validateKeyModifiers applies the closed membership, non-empty, length,
// duplicate and HOME/APP_SWITCH rules shared by HTTP decode, direct engine
// calls and the canonical encoder. It returns the canonical order on success.
func validateKeyModifiers(key string, modifiers []string, present bool) ([]string, *APIError) {
	if !present {
		return nil, nil
	}
	if len(modifiers) == 0 {
		return nil, Invalid("modifiers 不能为空")
	}
	if len(modifiers) > len(KeyModifierOrder) {
		return nil, Invalid("modifiers 最多 4 项").WithDetail("limit", len(KeyModifierOrder))
	}
	seen := make(map[string]bool, len(modifiers))
	for _, modifier := range modifiers {
		if seen[modifier] {
			return nil, Invalid("modifiers 不能重复")
		}
		seen[modifier] = true
	}
	for _, modifier := range modifiers {
		if !IsKeyModifier(modifier) {
			return nil, NewError(Status(CodeInvalidKey), CodeInvalidKey, "不支持的修饰键")
		}
	}
	if key == "HOME" || key == "APP_SWITCH" {
		return nil, NewError(Status(CodeInvalidKey), CodeInvalidKey,
			"HOME/APP_SWITCH 不接受修饰键")
	}
	return CanonicalizeKeyModifiers(modifiers), nil
}

// parseKeyModifiers decodes the optional modifiers array. It rejects explicit
// null, non-array values, non-string elements and empty arrays; membership,
// duplicates and canonical order are checked by validateKeyModifiers.
func parseKeyModifiers(raw jsontext.Value) ([]string, bool, *APIError) {
	if len(raw) == 0 {
		return nil, false, nil
	}
	if isJSONNull(raw) {
		return nil, false, Invalid("modifiers 不接受 null")
	}
	var elements []jsontext.Value
	if err := json.Unmarshal(raw, &elements); err != nil {
		return nil, false, Invalid("modifiers 必须是字符串数组")
	}
	modifiers := make([]string, 0, len(elements))
	for _, element := range elements {
		if isJSONNull(element) {
			return nil, false, Invalid("modifiers 必须是字符串数组")
		}
		var value any
		if err := json.Unmarshal(element, &value); err != nil {
			return nil, false, Invalid("modifiers 必须是字符串数组")
		}
		text, ok := value.(string)
		if !ok {
			return nil, false, Invalid("modifiers 必须是字符串数组")
		}
		modifiers = append(modifiers, text)
	}
	return modifiers, true, nil
}

// DecodeStart admits an empty JSON object only.
func DecodeStart(body []byte) (*StartRequest, *APIError) {
	return decodeArguments("start", body, decodeStart)
}

func decodeStart(body []byte) (*StartRequest, *APIError) {
	var presence struct{}
	if err := decodeStrict(body, &presence, &presence); err != nil {
		return nil, invalidDecode(err)
	}
	return &StartRequest{}, nil
}

// DecodeStatus admits status(reference).
func DecodeStatus(body []byte) (*StatusRequest, *APIError) {
	return decodeArguments("status", body, decodeStatus)
}

func decodeStatus(body []byte) (*StatusRequest, *APIError) {
	var presence struct {
		Reference jsontext.Value `json:"reference"`
	}
	var wire struct {
		Reference string `json:"reference"`
	}
	if err := decodeStrict(body, &presence, &wire); err != nil {
		return nil, invalidDecode(err)
	}
	if len(presence.Reference) > 0 && string(presence.Reference) == "null" {
		return nil, Invalid("reference 不接受 null；省略该字段或提供编号")
	}
	req := &StatusRequest{Reference: wire.Reference, HasRef: len(presence.Reference) > 0}
	if req.HasRef {
		if err := checkReference(req.Reference); err != nil {
			return nil, err
		}
	}
	return req, nil
}

// DecodeObserve admits observe(reference, full, image, wait_ms).
func DecodeObserve(body []byte) (*ObserveRequest, *APIError) {
	return decodeArguments("observe", body, decodeObserve)
}

func decodeObserve(body []byte) (*ObserveRequest, *APIError) {
	var presence struct {
		Reference jsontext.Value `json:"reference"`
		Full      jsontext.Value `json:"full"`
		Image     jsontext.Value `json:"image"`
		WaitMS    jsontext.Value `json:"wait_ms"`
	}
	var wire struct {
		Reference string `json:"reference"`
		Full      bool   `json:"full"`
		Image     bool   `json:"image"`
		WaitMS    int    `json:"wait_ms"`
	}
	if err := decodeStrict(body, &presence, &wire); err != nil {
		return nil, invalidDecode(err)
	}
	if len(presence.Reference) == 0 {
		return nil, Invalid("observe 需要 reference 参数")
	}
	if string(presence.Reference) == "null" {
		return nil, Invalid("reference 不接受 null")
	}
	if err := checkNulls(map[string]jsontext.Value{
		"full": presence.Full, "image": presence.Image, "wait_ms": presence.WaitMS,
	}); err != nil {
		return nil, err
	}
	if err := checkReference(wire.Reference); err != nil {
		return nil, err
	}
	if wire.WaitMS < 0 || wire.WaitMS > MaxWaitMS {
		return nil, Invalid("wait_ms 超出允许范围").WithDetail("limit_ms", MaxWaitMS)
	}
	return &ObserveRequest{Reference: wire.Reference, Full: wire.Full,
		Image: wire.Image, WaitMS: wire.WaitMS}, nil
}

// CompileWaitQuery compiles a target.text regex condition with the fixed
// matching conventions: Unicode case-insensitive by default, Go RE2 syntax,
// non-zero minimum width and a bounded compiled program. The returned error is
// a controlled admission fact; it never echoes the pattern or the raw parser
// error text.
func CompileWaitQuery(name, pattern string) (*regexp.Regexp, *APIError) {
	expression := "(?i)" + pattern
	parsed, err := syntax.Parse(expression, syntax.Perl)
	if err != nil {
		var syntaxErr *syntax.Error
		if errors.As(err, &syntaxErr) && syntaxErr.Code == syntax.ErrLarge {
			return nil, argumentError("regex_too_complex", name, name+" 请简化正则以满足编译规模限制").WithDetail("limit", MaxQueryRegexProgram)
		}
		return nil, argumentError("invalid_regex", name, name+" 请提供语法有效的 RE2 正则表达式")
	}
	if regexCanMatchEmptyWidth(parsed) {
		return nil, argumentError("regex_empty_match", name, name+" 的正则必须至少匹配一个字符")
	}
	program, err := syntax.Compile(parsed.Simplify())
	if err != nil {
		return nil, argumentError("invalid_regex", name, name+" 请提供语法有效的 RE2 正则表达式")
	}
	if len(program.Inst) > MaxQueryRegexProgram {
		return nil, argumentError("regex_too_complex", name, name+" 请简化正则以满足编译规模限制").WithDetail("limit", MaxQueryRegexProgram)
	}
	compiled, err := regexp.Compile(expression)
	if err != nil {
		return nil, argumentError("invalid_regex", name, name+" 请提供语法有效的 RE2 正则表达式")
	}
	return compiled, nil
}

// regexCanMatchEmptyWidth reports whether a match can consume no text. A
// concatenation is empty only when every element is empty; an alternation is
// empty when any branch is empty. The walk needs only a boolean, so nested
// counted repetitions cannot overflow an instruction estimate.
func regexCanMatchEmptyWidth(re *syntax.Regexp) bool {
	if re == nil {
		return true
	}
	switch re.Op {
	case syntax.OpLiteral:
		return len(re.Rune) == 0
	case syntax.OpCharClass, syntax.OpAnyChar, syntax.OpAnyCharNotNL:
		return false
	case syntax.OpCapture:
		if len(re.Sub) == 0 {
			return true
		}
		return regexCanMatchEmptyWidth(re.Sub[0])
	case syntax.OpConcat:
		for _, sub := range re.Sub {
			if !regexCanMatchEmptyWidth(sub) {
				return false
			}
		}
		return true
	case syntax.OpAlternate:
		for _, sub := range re.Sub {
			if regexCanMatchEmptyWidth(sub) {
				return true
			}
		}
		return false
	case syntax.OpPlus:
		if len(re.Sub) == 0 {
			return true
		}
		return regexCanMatchEmptyWidth(re.Sub[0])
	case syntax.OpRepeat:
		if re.Min == 0 {
			return true
		}
		return len(re.Sub) > 0 && regexCanMatchEmptyWidth(re.Sub[0])
	case syntax.OpQuest, syntax.OpStar, syntax.OpEmptyMatch,
		syntax.OpBeginLine, syntax.OpEndLine, syntax.OpBeginText, syntax.OpEndText,
		syntax.OpWordBoundary, syntax.OpNoWordBoundary:
		return true
	case syntax.OpNoMatch:
		return false
	default:
		return true
	}
}

// DecodeSnap uses the same strict object and combination rules as the SDK.
func DecodeSnap(body []byte) (*SnapRequest, *APIError) {
	return decodeArguments("snap", body, decodeSnap)
}

func decodeSnap(body []byte) (*SnapRequest, *APIError) {
	var presence struct {
		Reference jsontext.Value `json:"reference"`
		Node      jsontext.Value `json:"node"`
		Region    jsontext.Value `json:"region"`
		Strict    jsontext.Value `json:"strict"`
	}
	var wire struct {
		Reference string         `json:"reference"`
		Node      *string        `json:"node"`
		Region    jsontext.Value `json:"region"`
		Strict    *bool          `json:"strict"`
	}
	if err := decodeStrict(body, &presence, &wire); err != nil {
		return nil, invalidDecode(err)
	}
	if len(presence.Reference) == 0 {
		return nil, Invalid("snap 需要 reference 参数")
	}
	if err := checkNulls(map[string]jsontext.Value{"reference": presence.Reference, "node": presence.Node, "region": presence.Region, "strict": presence.Strict}); err != nil {
		return nil, err
	}
	r := &SnapRequest{Reference: wire.Reference, Node: wire.Node, Strict: wire.Strict}
	if len(wire.Region) > 0 {
		r.Region = &SnapRegion{}
		if wire.Region.Kind() == '"' {
			if err := json.Unmarshal(wire.Region, &r.Region.Preset); err != nil {
				return nil, invalidDecode(err)
			}
		} else {
			rect, err := DecodeCropBounds(wire.Region)
			if err != nil {
				return nil, invalidDecode(err)
			}
			r.Region.Rect = &rect
		}
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return r, nil
}

// DecodeWatch admits watch(reference, fps, frames). The reference is required
// and keeps the ordinary O/P reference shape. fps and frames are optional; an
// omitted member keeps its absence so the default is applied by
// EffectiveFPS/EffectiveFrames, while an explicit null, wrong JSON type or
// value outside the closed set/range is refused before any device work.
func DecodeWatch(body []byte) (*WatchRequest, *APIError) {
	return decodeArguments("watch", body, decodeWatch)
}

func decodeWatch(body []byte) (*WatchRequest, *APIError) {
	var presence struct {
		Reference jsontext.Value `json:"reference"`
		FPS       jsontext.Value `json:"fps"`
		Frames    jsontext.Value `json:"frames"`
	}
	var wire struct {
		Reference string  `json:"reference"`
		FPS       float64 `json:"fps"`
		Frames    int     `json:"frames"`
	}
	if err := decodeStrict(body, &presence, &wire); err != nil {
		return nil, invalidDecode(err)
	}
	if len(presence.Reference) == 0 {
		return nil, Invalid("watch 需要 reference 参数")
	}
	if string(presence.Reference) == "null" {
		return nil, Invalid("reference 不接受 null")
	}
	if err := checkNulls(map[string]jsontext.Value{
		"fps": presence.FPS, "frames": presence.Frames,
	}); err != nil {
		return nil, err
	}
	if err := checkReference(wire.Reference); err != nil {
		return nil, err
	}
	req := &WatchRequest{
		Reference: wire.Reference,
		FPS:       wire.FPS, HasFPS: len(presence.FPS) > 0,
		Frames: wire.Frames, HasFrames: len(presence.Frames) > 0,
	}
	if _, apiErr := req.EffectiveFPS(); apiErr != nil {
		return nil, apiErr
	}
	if _, apiErr := req.EffectiveFrames(); apiErr != nil {
		return nil, apiErr
	}
	return req, nil
}

// DecodeEnd admits end(reference, allow_borrowed=false).
func DecodeEnd(body []byte) (*EndRequest, *APIError) {
	return decodeArguments("end", body, decodeEnd)
}

func decodeEnd(body []byte) (*EndRequest, *APIError) {
	var presence struct {
		Reference     jsontext.Value `json:"reference"`
		AllowBorrowed jsontext.Value `json:"allow_borrowed"`
	}
	var wire struct {
		Reference     string `json:"reference"`
		AllowBorrowed bool   `json:"allow_borrowed"`
	}
	if err := decodeStrict(body, &presence, &wire); err != nil {
		return nil, invalidDecode(err)
	}
	if len(presence.Reference) == 0 {
		return nil, Invalid("end 需要 reference 参数")
	}
	if string(presence.Reference) == "null" {
		return nil, Invalid("reference 不接受 null")
	}
	if err := checkNulls(map[string]jsontext.Value{
		"allow_borrowed": presence.AllowBorrowed,
	}); err != nil {
		return nil, err
	}
	if err := checkReference(wire.Reference); err != nil {
		return nil, err
	}
	return &EndRequest{Reference: wire.Reference, AllowBorrowed: wire.AllowBorrowed}, nil
}

// DecodeAct checks operation and post-action options before any claim.
func DecodeAct(body []byte) (*ActRequest, *APIError) {
	return decodeArguments("act", body, decodeAct)
}

func decodeAct(body []byte) (*ActRequest, *APIError) {
	var presence map[string]jsontext.Value
	var wire struct {
		Reference string `json:"reference"`
		rawOperation
		Image   bool            `json:"image"`
		Watch   *rawActWatch    `json:"watch"`
		WaitFor *rawWaitOptions `json:"wait_for"`
	}
	if err := decodeStrict(body, &presence, &wire); err != nil {
		return nil, invalidDecode(err)
	}
	if len(presence["reference"]) == 0 || string(presence["reference"]) == "null" {
		return nil, Invalid("act 需要 reference")
	}
	if len(presence["kind"]) == 0 || string(presence["kind"]) == "null" {
		return nil, Invalid("act 需要 kind")
	}
	if err := checkNulls(map[string]jsontext.Value{"image": presence["image"], "wait_for": presence["wait_for"]}); err != nil {
		return nil, err
	}
	if len(presence["watch"]) != 0 && len(presence["wait_for"]) != 0 {
		return nil, Invalid("watch 与 wait_for 互斥")
	}
	if err := checkReference(wire.Reference); err != nil {
		return nil, err
	}
	op, apiErr := parseOperation(&wire.rawOperation)
	if apiErr != nil {
		return nil, apiErr
	}
	req := &ActRequest{Reference: wire.Reference, Operation: *op, Image: wire.Image}
	if len(presence["watch"]) > 0 {
		if isJSONNull(presence["watch"]) {
			return nil, Invalid("watch 不接受 null；省略该字段或提供对象")
		}
		if wire.Image {
			return nil, Invalid("watch 与 image=true 互斥")
		}
		watch, apiErr := parseActWatch(presence["watch"])
		if apiErr != nil {
			return nil, apiErr
		}
		req.Watch = watch
	}
	if wire.WaitFor != nil {
		options, apiErr := wire.WaitFor.options()
		if apiErr != nil {
			return nil, apiErr
		}
		if apiErr := options.Validate(); apiErr != nil {
			return nil, apiErr
		}
		req.WaitFor = options
	}
	return req, nil
}

// rawActWatch is the strict nested watch object of act. Presence of each member
// is recorded so an omitted member is distinguishable from a supplied default.
type rawActWatch struct {
	FPS    jsontext.Value `json:"fps"`
	Frames jsontext.Value `json:"frames"`
}

// parseActWatch validates one act watch object against the shared watch rules.
// Unknown members, explicit null, wrong JSON types and out-of-set values are
// refused before any device work.
func parseActWatch(raw jsontext.Value) (*ActWatchOptions, *APIError) {
	var wire rawActWatch
	if err := json.Unmarshal(raw, &wire, json.RejectUnknownMembers(true)); err != nil {
		return nil, Invalid("watch 只接受 fps 与 frames")
	}
	if err := checkNulls(map[string]jsontext.Value{
		"fps": wire.FPS, "frames": wire.Frames,
	}); err != nil {
		return nil, err
	}
	watch := &ActWatchOptions{HasFPS: len(wire.FPS) > 0, HasFrames: len(wire.Frames) > 0}
	if watch.HasFPS {
		if err := json.Unmarshal(wire.FPS, &watch.FPS); err != nil {
			return nil, Invalid("fps 只接受 0.5、1 或 2")
		}
	}
	if watch.HasFrames {
		if err := json.Unmarshal(wire.Frames, &watch.Frames); err != nil {
			return nil, Invalid("frames 必须是 2～12 的整数").WithDetail("limit", MaxWatchFrames)
		}
	}
	if _, apiErr := watch.EffectiveFPS(); apiErr != nil {
		return nil, apiErr
	}
	if _, apiErr := watch.EffectiveFrames(); apiErr != nil {
		return nil, apiErr
	}
	return watch, nil
}

type rawOperation struct {
	Type         string         `json:"kind"`
	Target       optionalObject `json:"target"`
	From         optionalObject `json:"from"`
	To           optionalObject `json:"to"`
	Key          jsontext.Value `json:"key"`
	Modifiers    jsontext.Value `json:"modifiers"`
	Text         jsontext.Value `json:"text"`
	Container    optionalObject `json:"container"`
	Direction    jsontext.Value `json:"direction"`
	Amount       jsontext.Value `json:"amount"`
	DurationMS   jsontext.Value `json:"duration_ms"`
	AssumeAction jsontext.Value `json:"assume_action"`
	Bubble       jsontext.Value `json:"bubble"`
	AutoSubmit   jsontext.Value `json:"auto_submit"`
	SubmitRef    jsontext.Value `json:"submit_ref"`
}

type rawTarget struct {
	Ref jsontext.Value `json:"ref"`
	X   jsontext.Value `json:"x"`
	Y   jsontext.Value `json:"y"`
}

// optionalObject records whether an object-typed operation member appeared.
// Explicit null is a presence without an object so the branch mutex can reject
// it; nested unknown members are still rejected like the typed pass.
type optionalObject struct {
	Present bool
	Value   *rawTarget
}

// UnmarshalJSONFrom records member presence and decodes a non-null object.
func (o *optionalObject) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}
	o.Present = true
	if isJSONNull(raw) {
		return nil
	}
	var value rawTarget
	if err := json.Unmarshal(raw, &value, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	o.Value = &value
	return nil
}

func parseOperation(raw *rawOperation) (*Operation, *APIError) {
	if raw == nil {
		return nil, Invalid("act 缺少动作参数")
	}
	op := &Operation{Type: raw.Type}
	hasKey := len(raw.Key) > 0
	hasModifiers := len(raw.Modifiers) > 0
	hasText := len(raw.Text) > 0
	hasDirection := len(raw.Direction) > 0
	hasAmount := len(raw.Amount) > 0
	hasDuration := len(raw.DurationMS) > 0
	hasBubble := len(raw.Bubble) > 0
	hasAutoSubmit := len(raw.AutoSubmit) > 0
	hasSubmitRef := len(raw.SubmitRef) > 0
	bubble, bubblePresent, bubbleErr := parseOptionalBool("bubble", raw.Bubble)
	if bubbleErr != nil {
		return nil, bubbleErr
	}
	autoSubmit, autoSubmitPresent, autoSubmitErr := parseOptionalBool("auto_submit", raw.AutoSubmit)
	if autoSubmitErr != nil {
		return nil, autoSubmitErr
	}
	op.Bubble, op.HasBubble = bubble, bubblePresent
	assume, present, errAssume := parseOptionalBool("assume_action", raw.AssumeAction)
	if errAssume != nil {
		return nil, errAssume
	}
	op.AssumeAction, op.HasAssumeAction = assume, present
	op.AutoSubmit, op.HasAutoSubmit = autoSubmit, autoSubmitPresent
	if hasSubmitRef {
		if isJSONNull(raw.SubmitRef) {
			return nil, Invalid("submit_ref 不接受 null")
		}
		var submitRef string
		if err := json.Unmarshal(raw.SubmitRef, &submitRef); err != nil {
			return nil, Invalid("submit_ref 必须是字符串")
		}
		op.SubmitRef, op.HasSubmitRef = submitRef, true
	}
	switch raw.Type {
	case "tap", "long_press":
		if raw.Target.Value == nil {
			return nil, Invalid("该操作需要 target")
		}
		if raw.From.Present || raw.To.Present || hasKey || hasModifiers || hasText ||
			raw.Container.Present || hasDirection || hasAmount || hasDuration ||
			hasAutoSubmit || hasSubmitRef {
			return nil, Invalid("该操作只接受 target、bubble 和 assume_action")
		}
		target, err := parseTarget(raw.Target.Value)
		if err != nil {
			return nil, err
		}
		if hasBubble && !target.UseRef {
			return nil, Invalid("bubble 只适用于 ref 目标；坐标目标不接受 bubble")
		}
		op.Target = target
	case "text":
		if raw.Target.Value == nil {
			return nil, Invalid("text 操作需要 target")
		}
		if raw.From.Present || raw.To.Present || hasKey || hasModifiers ||
			raw.Container.Present || hasDirection || hasAmount || hasDuration || hasBubble {
			return nil, Invalid("text 操作只接受 target、text 与可选的 auto_submit、submit_ref")
		}
		if !hasText || string(raw.Text) == "null" {
			return nil, Invalid("text 操作需要非 null 的 text")
		}
		var text string
		if err := json.Unmarshal(raw.Text, &text); err != nil {
			return nil, Invalid("text 必须是字符串")
		}
		if utf8.RuneCountInString(text) > MaxTextRunes {
			return nil, Invalid("text 超过长度上限").WithDetail("limit", MaxTextRunes)
		}
		target, err := parseTarget(raw.Target.Value)
		if err != nil {
			return nil, err
		}
		op.Target = target
		op.Text = text
	case "swipe":
		if raw.Target.Present || raw.Container.Present || hasKey || hasModifiers || hasText ||
			hasDirection || hasAmount || hasBubble || hasAutoSubmit || hasSubmitRef {
			return nil, Invalid("swipe 只接受 from、to 与 duration_ms")
		}
		if raw.From.Value == nil || raw.To.Value == nil {
			if raw.From.Present || raw.To.Present {
				return nil, Invalid("swipe 的 from 与 to 不接受 null")
			}
			return nil, Invalid("swipe 需要 from 与 to")
		}
		from, err := parsePoint(raw.From.Value)
		if err != nil {
			return nil, err
		}
		to, err := parsePoint(raw.To.Value)
		if err != nil {
			return nil, err
		}
		if *from == *to {
			return nil, Invalid("swipe 起终点不能相同")
		}
		duration := DefaultSwipeDurationMS
		if hasDuration {
			duration, err = parseSwipeDuration(raw.DurationMS)
			if err != nil {
				return nil, err
			}
		}
		op.From, op.To, op.DurationMS = from, to, duration
	case "scroll":
		if raw.Target.Present || raw.From.Present || raw.To.Present ||
			hasKey || hasModifiers || hasText || hasDuration || hasBubble ||
			hasAutoSubmit || hasSubmitRef {
			return nil, Invalid("scroll 只接受 container、direction 与 amount")
		}
		if !raw.Container.Present {
			return nil, Invalid("scroll 操作需要 container")
		}
		if raw.Container.Value == nil {
			return nil, Invalid("container 不接受 null")
		}
		container, err := parseTarget(raw.Container.Value)
		if err != nil {
			return nil, err
		}
		if !hasDirection {
			return nil, Invalid("scroll 操作需要 direction")
		}
		direction, err := parseScrollDirection(raw.Direction)
		if err != nil {
			return nil, err
		}
		amount := ScrollAmountPage
		if hasAmount {
			amount, err = parseScrollAmount(raw.Amount)
			if err != nil {
				return nil, err
			}
		}
		op.Container, op.Direction, op.Amount = container, direction, amount
	case "double_tap":
		if raw.Target.Value == nil {
			if raw.Target.Present {
				return nil, Invalid("double_tap 的 target 不接受 null")
			}
			return nil, Invalid("double_tap 操作需要 target")
		}
		if raw.From.Present || raw.To.Present || hasKey || hasModifiers || hasText ||
			raw.Container.Present || hasDirection || hasAmount || hasDuration ||
			hasBubble || hasAutoSubmit || hasSubmitRef {
			return nil, Invalid("double_tap 只接受 target 的 {x,y} 坐标")
		}
		target, err := parseCoordinateTarget(raw.Target.Value)
		if err != nil {
			return nil, err
		}
		op.Target = target
	case "pinch":
		if raw.Target.Value == nil {
			if raw.Target.Present {
				return nil, Invalid("pinch 的 target 不接受 null")
			}
			return nil, Invalid("pinch 操作需要 target")
		}
		if raw.From.Present || raw.To.Present || hasKey || hasModifiers || hasText ||
			raw.Container.Present || hasDuration || hasBubble ||
			hasAutoSubmit || hasSubmitRef {
			return nil, Invalid("pinch 只接受 target 的 {x,y} 坐标、direction 与可选的 amount")
		}
		target, err := parseCoordinateTarget(raw.Target.Value)
		if err != nil {
			return nil, err
		}
		if !hasDirection {
			return nil, Invalid("pinch 操作需要 direction")
		}
		direction, err := parsePinchDirection(raw.Direction)
		if err != nil {
			return nil, err
		}
		amount := PinchAmountNormal
		if hasAmount {
			amount, err = parsePinchAmount(raw.Amount)
			if err != nil {
				return nil, err
			}
		}
		op.Target, op.Direction, op.Amount = target, direction, amount
	case "key":
		if raw.Target.Present || raw.From.Present || raw.To.Present || hasText ||
			raw.Container.Present || hasDirection || hasAmount || hasDuration ||
			hasBubble || hasAutoSubmit || hasSubmitRef {
			return nil, Invalid("key 操作只接受 key 与可选的 modifiers")
		}
		if !hasKey || string(raw.Key) == "null" {
			return nil, Invalid("key 操作需要 key")
		}
		var key string
		if err := json.Unmarshal(raw.Key, &key); err != nil {
			return nil, Invalid("key 必须是字符串")
		}
		if !Keys[key] {
			return nil, NewError(Status(CodeInvalidKey), CodeInvalidKey, "不支持的按键")
		}
		modifiers, modifiersPresent, modifiersErr := parseKeyModifiers(raw.Modifiers)
		if modifiersErr != nil {
			return nil, modifiersErr
		}
		canonical, modifiersErr := validateKeyModifiers(key, modifiers, modifiersPresent)
		if modifiersErr != nil {
			return nil, modifiersErr
		}
		op.Key = key
		op.Modifiers, op.HasModifiers = canonical, modifiersPresent
	default:
		return nil, Invalid("不支持的 kind")
	}
	if apiErr := op.ValidateEffectiveDefaults(); apiErr != nil {
		return nil, apiErr
	}
	return op, nil
}

// parseOptionalBool records both the decoded value and whether the member was
// present, so an omitted member can never be confused with an explicit false.
// Explicit null and non-boolean values are rejected before any branch logic.
func parseOptionalBool(name string, raw jsontext.Value) (bool, bool, *APIError) {
	if len(raw) == 0 {
		return false, false, nil
	}
	if isJSONNull(raw) {
		return false, false, Invalid(name + " 不接受 null")
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, false, Invalid(name + " 必须是布尔值")
	}
	return value, true, nil
}

// parseScrollDirection admits exactly the four declared lowercase directions.
func parseScrollDirection(raw jsontext.Value) (string, *APIError) {
	if isJSONNull(raw) {
		return "", Invalid("direction 不接受 null")
	}
	var direction string
	if err := json.Unmarshal(raw, &direction); err != nil {
		return "", Invalid("direction 必须是字符串")
	}
	switch direction {
	case ScrollDirectionUp, ScrollDirectionDown, ScrollDirectionLeft, ScrollDirectionRight:
		return direction, nil
	default:
		return "", Invalid("direction 只接受 up、down、left、right")
	}
}

// parseScrollAmount admits the closed four-tier travel amounts.
func parseScrollAmount(raw jsontext.Value) (string, *APIError) {
	if isJSONNull(raw) {
		return "", Invalid("amount 不接受 null")
	}
	var amount string
	if err := json.Unmarshal(raw, &amount); err != nil {
		return "", Invalid("amount 必须是字符串")
	}
	if !validScrollAmount(amount) {
		return "", Invalid("amount 只接受 step、half、page 或 full")
	}
	return amount, nil
}

// parsePinchDirection admits exactly the two declared gesture directions.
func parsePinchDirection(raw jsontext.Value) (string, *APIError) {
	if isJSONNull(raw) {
		return "", Invalid("direction 不接受 null")
	}
	var direction string
	if err := json.Unmarshal(raw, &direction); err != nil {
		return "", Invalid("direction 必须是字符串")
	}
	if !validGestureDirection(direction) {
		return "", Invalid("pinch 的 direction 只接受 expand 或 contract")
	}
	return direction, nil
}

// parsePinchAmount admits the closed small/normal pinch amounts. The empty
// string is not a member; an omitted amount is the decode default.
func parsePinchAmount(raw jsontext.Value) (string, *APIError) {
	if isJSONNull(raw) {
		return "", Invalid("amount 不接受 null")
	}
	var amount string
	if err := json.Unmarshal(raw, &amount); err != nil {
		return "", Invalid("amount 必须是字符串")
	}
	if !validPinchAmount(amount) {
		return "", Invalid("pinch 的 amount 只接受 small 或 normal")
	}
	return amount, nil
}

// parseSwipeDuration admits one integer duration inside the fixed bounds.
func parseSwipeDuration(raw jsontext.Value) (int, *APIError) {
	if isJSONNull(raw) {
		return 0, Invalid("duration_ms 不接受 null")
	}
	var duration int
	if err := json.Unmarshal(raw, &duration); err != nil {
		return 0, Invalid("duration_ms 必须是整数")
	}
	if duration < MinSwipeDurationMS || duration > MaxSwipeDurationMS {
		return 0, Invalid("duration_ms 超出允许范围").WithDetail("limit_ms", MaxSwipeDurationMS)
	}
	return duration, nil
}

func parseTarget(raw *rawTarget) (*Target, *APIError) {
	hasRef := len(raw.Ref) > 0
	hasX := len(raw.X) > 0
	hasY := len(raw.Y) > 0
	switch {
	case hasRef && (hasX || hasY):
		return nil, Invalid("target 的 ref 与坐标互斥")
	case hasX != hasY:
		return nil, Invalid("target 坐标需要同时提供 x 与 y")
	case hasRef:
		if string(raw.Ref) == "null" {
			return nil, Invalid("ref 不接受 null")
		}
		var ref string
		if err := json.Unmarshal(raw.Ref, &ref); err != nil {
			return nil, Invalid("target.ref 必须是字符串")
		}
		if ref == "" {
			return nil, Invalid("target.ref 不能为空")
		}
		return &Target{UseRef: true, Ref: ref}, nil
	case hasX && hasY:
		point, err := parsePoint(raw)
		if err != nil {
			return nil, err
		}
		return &Target{X: point.X, Y: point.Y}, nil
	default:
		return nil, Invalid("target 需要 ref 或 x/y")
	}
}

// parseCoordinateTarget admits exactly one non-negative integer coordinate
// object. The two gesture branches are pixel-anchored, so a ref selector is
// rejected as a different target shape instead of being resolved.
func parseCoordinateTarget(raw *rawTarget) (*Target, *APIError) {
	if len(raw.Ref) > 0 {
		return nil, Invalid("该操作只接受 {x,y} 坐标目标")
	}
	point, apiErr := parsePoint(raw)
	if apiErr != nil {
		return nil, apiErr
	}
	return &Target{X: point.X, Y: point.Y}, nil
}

func parsePoint(raw *rawTarget) (*Point, *APIError) {
	if len(raw.Ref) > 0 {
		return nil, Invalid("坐标对象不接受 ref")
	}
	if len(raw.X) == 0 || len(raw.Y) == 0 {
		return nil, Invalid("坐标需要同时提供 x 与 y")
	}
	if string(raw.X) == "null" || string(raw.Y) == "null" {
		return nil, Invalid("坐标不接受 null")
	}
	var x, y int
	if err := json.Unmarshal(raw.X, &x); err != nil {
		return nil, Invalid("坐标必须是整数")
	}
	if err := json.Unmarshal(raw.Y, &y); err != nil {
		return nil, Invalid("坐标必须是整数")
	}
	if x < 0 || y < 0 {
		return nil, Invalid("坐标不能为负")
	}
	return &Point{X: x, Y: y}, nil
}

func checkReference(ref string) *APIError {
	if ref == "" {
		return Invalid("编号不能为空")
	}
	if len(ref) > MaxReferenceLen {
		return Invalid("编号长度超限")
	}
	if ref[0] != 'O' && ref[0] != 'P' {
		return Invalid("编号类型无效")
	}
	return nil
}

func checkNulls(fields map[string]jsontext.Value) *APIError {
	for _, raw := range fields {
		if len(raw) > 0 && string(raw) == "null" {
			return Invalid("参数不接受显式 null；省略该字段使用默认值")
		}
	}
	return nil
}

// decodeStrict runs the presence pass and the typed pass. The presence type
// must list every admitted member; unknown members and duplicate names are
// rejected by the first pass.
func decodeStrict(body []byte, presence, out any) error {
	if len(body) == 0 {
		return errors.New("empty body")
	}
	for _, b := range body {
		switch b {
		case ' ', '\t', '\r', '\n':
			continue
		case '{':
		default:
			return errors.New("request body must be a JSON object")
		}
		break
	}
	if err := json.Unmarshal(body, presence, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	return json.Unmarshal(body, out, json.RejectUnknownMembers(true))
}

func invalidDecode(err error) *APIError {
	return Invalid("请求参数不符合工具契约")
}

// AppInstallRequest belongs only to the authenticated control heartbeat.
// Seq is scoped to one App instance and retained until release is confirmed.
type AppInstallRequest struct {
	ServiceInstanceID string `json:"service_instance_id"`
	Seq               int64  `json:"seq"`
	Action            string `json:"action"`
}

// Valid excludes the zero value of every required member, including fields
// omitted or explicitly null in the wire object.
func (r *AppInstallRequest) Valid() bool {
	return r != nil && validControlUUID(r.ServiceInstanceID) && r.Seq > 0 &&
		(r.Action == "prepare" || r.Action == "release")
}

// DecodeAppSync admits one control heartbeat. The optional UTC offset keeps its
// presence: an omitted member means "this beat carries no sample", an explicit
// zero is UTC, and an explicit null or a non-integer value rejects the whole
// beat before any control fact is applied. The optional input generation keeps
// its presence as well: an omitted member means "this App instance reports no
// gesture input generation", while an explicit null, an empty string or a
// non-string value rejects the beat.
func DecodeAppSync(body []byte) (*AppSyncRequest, *APIError) {
	var presence struct {
		ContractVersion       jsontext.Value `json:"contract_version"`
		AppInstanceID         jsontext.Value `json:"app_instance_id"`
		AppVersion            jsontext.Value `json:"app_version"`
		SelectedMode          jsontext.Value `json:"selected_mode"`
		ModeGeneration        jsontext.Value `json:"mode_generation"`
		ModeReady             jsontext.Value `json:"mode_ready"`
		StopReady             jsontext.Value `json:"stop_ready"`
		NotificationsEnabled  jsontext.Value `json:"notifications_enabled"`
		BackgroundRunning     jsontext.Value `json:"background_running"`
		PowerInteractive      jsontext.Value `json:"power_interactive"`
		KeyguardLocked        jsontext.Value `json:"keyguard_locked"`
		PrimaryDisplay        jsontext.Value `json:"primary_display"`
		Display               jsontext.Value `json:"display"`
		PreviewVisibleSinceMS jsontext.Value `json:"preview_visible_since_ms"`
		PreviewFrameMS        jsontext.Value `json:"preview_frame_ms"`
		DisplayLost           jsontext.Value `json:"display_lost"`
		CommandResults        jsontext.Value `json:"command_results"`
		StopPending           jsontext.Value `json:"stop_pending"`
		Install               jsontext.Value `json:"install"`
		MessageAcks           jsontext.Value `json:"message_acks"`
		UTCOffsetMinutes      jsontext.Value `json:"utc_offset_minutes"`
		InputGeneration       jsontext.Value `json:"input_generation"`
	}
	if err := json.Unmarshal(body, &presence, json.RejectUnknownMembers(true)); err != nil {
		return nil, invalidDecode(err)
	}
	req := &AppSyncRequest{}
	if raw := presence.InputGeneration; len(raw) > 0 {
		if string(raw) == "null" {
			return nil, Invalid("input_generation 不接受 null；省略该字段表示本实例不报告手势输入代次").
				WithDetail("field", "input_generation")
		}
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, Invalid("input_generation 必须是字符串").
				WithDetail("field", "input_generation")
		}
		if value == "" {
			return nil, Invalid("input_generation 不能为空；省略该字段表示本实例不报告手势输入代次").
				WithDetail("field", "input_generation")
		}
		req.HasInputGeneration, req.InputGeneration = true, value
	}
	if raw := presence.UTCOffsetMinutes; len(raw) > 0 {
		if string(raw) == "null" {
			return nil, Invalid("utc_offset_minutes 不接受 null；省略该字段表示本拍不校准").
				WithDetail("field", "utc_offset_minutes")
		}
		var value int
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, Invalid("utc_offset_minutes 必须是整数分钟").
				WithDetail("field", "utc_offset_minutes")
		}
		req.HasUTCOffset, req.UTCOffsetMinutes = true, value
	}
	if err := json.Unmarshal(body, req, json.RejectUnknownMembers(true)); err != nil {
		return nil, invalidDecode(err)
	}
	if len(presence.Install) != 0 && !req.Install.Valid() {
		return nil, Invalid("install 需要服务实例 UUID、正整数 seq 和 prepare 或 release 动作").WithDetail("field", "install")
	}
	if len(presence.PreviewVisibleSinceMS) != 0 && (req.PreviewVisibleSinceMS <= 0 ||
		req.SelectedMode != "virtual" || req.Display == nil || req.Display.DisplayID <= 0 || !validControlUUID(req.Display.Generation)) {
		return nil, Invalid("preview_visible_since_ms 需要正整数和有效的虚拟屏描述").WithDetail("field", "preview_visible_since_ms")
	}
	if len(presence.PreviewFrameMS) != 0 && (req.PreviewFrameMS <= 0 || req.PreviewVisibleSinceMS <= 0) {
		return nil, Invalid("preview_frame_ms 需要正整数和可见起点").WithDetail("field", "preview_frame_ms")
	}
	req.HasUTCOffset = len(presence.UTCOffsetMinutes) > 0
	return req, nil
}
