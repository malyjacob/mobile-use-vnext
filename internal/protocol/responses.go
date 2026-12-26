package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
)

// Screen is the target display identity, size and Android rotation.
//
// DisplayID is omitted only by producers that predate the member; the service
// always sets it. Callers must treat a nil DisplayID as "not reported" rather
// than as display 0, because 0 is the real primary display and addressing it
// from a managed shell would drive the phone itself.
type Screen struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Rotation  int  `json:"rotation"`
	DisplayID *int `json:"display_id,omitempty"`
}

// Foreground is the observed foreground record for the target display.
type Foreground struct {
	State   string
	Package string
	TaskID  *int
	HasTask bool
	Reason  string
}

// MarshalJSONTo writes the foreground branch.
func (f Foreground) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "state"); err != nil {
		return err
	}
	if err := writeString(enc, f.State); err != nil {
		return err
	}
	switch f.State {
	case "present":
		if f.Package != "" {
			if err := writeName(enc, "package"); err != nil {
				return err
			}
			if err := writeString(enc, f.Package); err != nil {
				return err
			}
		}
		if err := writeName(enc, "task_id"); err != nil {
			return err
		}
		if f.TaskID == nil {
			if err := writeNull(enc); err != nil {
				return err
			}
		} else if err := writeInt(enc, *f.TaskID); err != nil {
			return err
		}
	case "unknown":
		if err := writeName(enc, "reason"); err != nil {
			return err
		}
		if err := writeString(enc, f.Reason); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// ImageMeta is the observation image metadata. The bytes travel in the
// transport (the HTTP/SDK base64 carrier / MCP ImageContent), never inside the
// tree text. Base64 is set only by the HTTP boundary and is removed by the MCP
// adapter before it renders text or structured content.
type ImageMeta struct {
	CapturedAt string
	Width      int
	Height     int
	MediaType  string
	ReadOnly   bool
	Screen     *Screen
	Crop       *Bounds // Only on a local snap, in the original screen coordinates.
	Error      *Error
	Base64     string
}

// MarshalJSONTo writes image metadata.
func (m ImageMeta) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if m.CapturedAt != "" {
		if err := writeName(enc, "captured_at"); err != nil {
			return err
		}
		if err := writeString(enc, m.CapturedAt); err != nil {
			return err
		}
	}
	if m.Width > 0 && m.Height > 0 {
		if err := writeName(enc, "width"); err != nil {
			return err
		}
		if err := writeInt(enc, m.Width); err != nil {
			return err
		}
		if err := writeName(enc, "height"); err != nil {
			return err
		}
		if err := writeInt(enc, m.Height); err != nil {
			return err
		}
	}
	if m.MediaType != "" {
		if err := writeName(enc, "media_type"); err != nil {
			return err
		}
		if err := writeString(enc, m.MediaType); err != nil {
			return err
		}
	}
	if m.ReadOnly {
		if err := writeName(enc, "read_only"); err != nil {
			return err
		}
		if err := writeBool(enc, true); err != nil {
			return err
		}
	}
	if m.Screen != nil {
		if err := writeName(enc, "screen"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, m.Screen); err != nil {
			return err
		}
	}
	if m.Crop != nil {
		if err := writeName(enc, "crop"); err != nil {
			return err
		}
		if err := m.Crop.MarshalJSONTo(enc); err != nil {
			return err
		}
	}
	if m.Error != nil {
		if err := writeName(enc, "error"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, m.Error); err != nil {
			return err
		}
	}
	if m.Base64 != "" {
		// Transport carrier only: the encoded image bytes with the MIME type
		// above. MCP projects them into an ImageContent instead.
		if err := writeName(enc, "base64"); err != nil {
			return err
		}
		if err := writeString(enc, m.Base64); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Quality state values describe whether the published tree converged. They are
// observation material, never input authorization.
const (
	QualityStable   = "stable"
	QualityUnstable = "unstable"
	QualityUnknown  = "unknown"
)

// Quality stop reasons name why settle ended.
const (
	QualityStopStable     = "stable"
	QualityStopMaxSamples = "max_samples"
	QualityStopBudget     = "budget"
	QualityStopUnreadable = "unreadable"
	QualityStopNotSampled = "not_sampled"
	// QualityStopCondition and QualityStopTimeout close the vocabulary for a
	// condition wait: the published frame satisfied a literal condition, or the
	// wait ran out of its own deadline. They are reasons of the same quality
	// object and never contradict its state.
	QualityStopCondition = "condition"
	QualityStopTimeout   = "timeout"
)

// Quality is the settle quality of one published observation. All three members
// are explicit facts: samples=0 and stop_reason=not_sampled must be encoded.
type Quality struct {
	State      string
	Samples    int
	StopReason string
}

// MarshalJSONTo writes the quality object in its fixed member order.
func (q *Quality) MarshalJSONTo(enc *jsontext.Encoder) error {
	if q == nil {
		return writeNull(enc)
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "state"); err != nil {
		return err
	}
	if err := writeString(enc, q.State); err != nil {
		return err
	}
	if err := writeName(enc, "samples"); err != nil {
		return err
	}
	if err := writeInt(enc, q.Samples); err != nil {
		return err
	}
	if err := writeName(enc, "stop_reason"); err != nil {
		return err
	}
	if err := writeString(enc, q.StopReason); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Wait triggers describe why sampling ended. Condition describes only the
// target predicate on the published frame and may differ from the trigger.
const (
	WaitTriggerExists  = "exists"
	WaitTriggerAbsent  = "absent"
	WaitTriggerUnique  = "unique"
	WaitTriggerStable  = "stable"
	WaitTriggerElapsed = "elapsed"
	WaitTriggerTimeout = "timeout"

	WaitConditionMet     = "met"
	WaitConditionUnmet   = "unmet"
	WaitConditionUnknown = "unknown"
)

// WaitResult preserves the original observation binding when replayed.
// A nil Matches means no readable target result, an empty slice means zero.
type WaitResult struct {
	Trigger       string   `json:"trigger"`
	ObservationID string   `json:"observation_id,omitzero"`
	Condition     string   `json:"condition,omitzero"`
	Matches       []string `json:"matches,omitzero"`
	Total         *int     `json:"total,omitzero"`
	TargetTotal   *int     `json:"target_total,omitzero"`
	Unknown       []string `json:"unknown,omitzero"`
	UnknownTotal  *int     `json:"unknown_total,omitzero"`
	Truncated     bool     `json:"truncated,omitzero"`
	ElapsedMS     int64    `json:"elapsed_ms"`
}

// MarshalJSONTo checks the same bounded facts that the client decodes.
func (w *WaitResult) MarshalJSONTo(enc *jsontext.Encoder) error {
	if w == nil {
		return writeNull(enc)
	}
	if err := w.Validate(); err != nil {
		return err
	}
	type wire WaitResult
	return MarshalJSONTo(enc, (*wire)(w))
}

// WatchResult is the bounded multi-frame sampling fact of one watch result. It
// reports what was actually sampled: the admitted frame rate, the requested and
// captured frame counts, the beats that were dropped, the contact-sheet grid,
// the admission-to-commit elapsed time, and each captured frame's offset from
// the sampling origin. FrameOffsetsMS always carries exactly CapturedFrames
// non-decreasing entries and is never null.
type WatchResult struct {
	FPS             float64
	RequestedFrames int
	CapturedFrames  int
	DroppedFrames   int
	Cols            int
	Rows            int
	ElapsedMS       int64
	FrameOffsetsMS  []int64
}

// ValidWatchResult reports whether the sampling facts are one publishable wire
// object. The frame rate is a member of the closed set, the frame counts stay
// inside the admitted plan, every planned beat is either captured or dropped,
// the grid covers the captured frames without an entirely empty trailing row or
// column, and the offsets array has exactly one non-decreasing entry per
// captured frame. Encoding and decoding share this single validity rule.
func ValidWatchResult(v *WatchResult) bool {
	if v == nil {
		return false
	}
	if !ValidWatchFPS(v.FPS) {
		return false
	}
	if v.RequestedFrames < MinWatchFrames || v.RequestedFrames > MaxWatchFrames {
		return false
	}
	if v.CapturedFrames < MinWatchFrames || v.CapturedFrames > v.RequestedFrames {
		return false
	}
	if v.DroppedFrames != v.RequestedFrames-v.CapturedFrames {
		return false
	}
	if v.Cols < 1 || v.Cols > v.CapturedFrames || v.Rows < 1 || v.Rows > v.CapturedFrames ||
		v.Cols*v.Rows < v.CapturedFrames ||
		(v.Rows-1)*v.Cols >= v.CapturedFrames ||
		(v.Cols-1)*v.Rows >= v.CapturedFrames {
		return false
	}
	if v.ElapsedMS < 0 || len(v.FrameOffsetsMS) != v.CapturedFrames {
		return false
	}
	var previous int64
	for index, offset := range v.FrameOffsetsMS {
		if offset < 0 || (index > 0 && offset < previous) {
			return false
		}
		previous = offset
	}
	return true
}

// MarshalJSONTo writes the watch object in its fixed member order. An invalid
// summary is refused instead of being published.
func (w *WatchResult) MarshalJSONTo(enc *jsontext.Encoder) error {
	if w == nil {
		return writeNull(enc)
	}
	if !ValidWatchResult(w) {
		return errors.New("invalid watch result")
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "fps"); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.Float(w.FPS)); err != nil {
		return err
	}
	for _, field := range []struct {
		name  string
		value int
	}{
		{"requested_frames", w.RequestedFrames},
		{"captured_frames", w.CapturedFrames},
		{"dropped_frames", w.DroppedFrames},
		{"cols", w.Cols},
		{"rows", w.Rows},
	} {
		if err := writeName(enc, field.name); err != nil {
			return err
		}
		if err := writeInt(enc, field.value); err != nil {
			return err
		}
	}
	if err := writeName(enc, "elapsed_ms"); err != nil {
		return err
	}
	if err := writeInt64(enc, w.ElapsedMS); err != nil {
		return err
	}
	if err := writeName(enc, "frame_offsets_ms"); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, offset := range w.FrameOffsetsMS {
		if err := writeInt64(enc, offset); err != nil {
			return err
		}
	}
	if err := enc.WriteToken(jsontext.EndArray); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Act watch status values. They state the burst phase of one act that asked
// for watch, independently of the action outcome, the post observation and the
// session terminal state.
const (
	ActWatchComplete   = "complete"
	ActWatchFailed     = "failed"
	ActWatchNotStarted = "not_started"
)

// ActWatchResult is the bounded burst fact of one act that requested watch.
// status is the only required member. complete carries the same summary shape
// as the watch tool and, on the first delivery only, the top-level read-only
// image. failed carries one bounded error. not_started is explained by the
// action's own result. The two timing members are present only when their
// interval actually happened: capture_start_after_action_ms is the monotonic
// offset from the action confirmation to the first planned beat, and
// capture_to_observation_ms runs from the sampling loop exit to the final tree
// publication or tree failure decision.
type ActWatchResult struct {
	Status string
	// CaptureStartAfterActionMS is nil when the sampling origin never formed.
	CaptureStartAfterActionMS *int64
	// CaptureToObservationMS is nil when no sampling loop ran or the tree phase
	// did not conclude in this call.
	CaptureToObservationMS *int64
	Summary                *WatchResult
	Error                  *Error
}

// ValidActWatchResult reports whether the burst fact is one publishable wire
// object. complete requires a valid summary and no error; failed requires an
// error and no summary; not_started carries neither. Timing members are
// non-negative and never appear on not_started.
func ValidActWatchResult(v *ActWatchResult) bool {
	if v == nil {
		return false
	}
	if v.CaptureStartAfterActionMS != nil && *v.CaptureStartAfterActionMS < 0 {
		return false
	}
	if v.CaptureToObservationMS != nil && *v.CaptureToObservationMS < 0 {
		return false
	}
	switch v.Status {
	case ActWatchComplete:
		return v.Summary != nil && ValidWatchResult(v.Summary) && v.Error == nil
	case ActWatchFailed:
		return v.Error != nil && v.Summary == nil
	case ActWatchNotStarted:
		return v.Summary == nil && v.Error == nil &&
			v.CaptureStartAfterActionMS == nil && v.CaptureToObservationMS == nil
	default:
		return false
	}
}

// MarshalJSONTo writes the act_watch object in its fixed member order. An
// invalid fact is refused instead of being published.
func (v *ActWatchResult) MarshalJSONTo(enc *jsontext.Encoder) error {
	if v == nil {
		return writeNull(enc)
	}
	if !ValidActWatchResult(v) {
		return errors.New("invalid act_watch result")
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "status"); err != nil {
		return err
	}
	if err := writeString(enc, v.Status); err != nil {
		return err
	}
	if v.CaptureStartAfterActionMS != nil {
		if err := writeName(enc, "capture_start_after_action_ms"); err != nil {
			return err
		}
		if err := writeInt64(enc, *v.CaptureStartAfterActionMS); err != nil {
			return err
		}
	}
	if v.CaptureToObservationMS != nil {
		if err := writeName(enc, "capture_to_observation_ms"); err != nil {
			return err
		}
		if err := writeInt64(enc, *v.CaptureToObservationMS); err != nil {
			return err
		}
	}
	if v.Summary != nil {
		if err := writeName(enc, "summary"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, v.Summary); err != nil {
			return err
		}
	}
	if v.Error != nil {
		if err := writeName(enc, "error"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, v.Error); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// CloneActWatchResult returns an independent copy of one bounded burst fact.
// The image bytes never live in this object.
func CloneActWatchResult(v *ActWatchResult) *ActWatchResult {
	if v == nil {
		return nil
	}
	copy := *v
	if v.CaptureStartAfterActionMS != nil {
		value := *v.CaptureStartAfterActionMS
		copy.CaptureStartAfterActionMS = &value
	}
	if v.CaptureToObservationMS != nil {
		value := *v.CaptureToObservationMS
		copy.CaptureToObservationMS = &value
	}
	if v.Summary != nil {
		copy.Summary = CloneWatchResult(v.Summary)
	}
	if v.Error != nil {
		err := *v.Error
		err.Details = CloneErrorDetails(v.Error.Details)
		copy.Error = &err
	}
	return &copy
}

// CloneWatchResult returns an independent copy of one watch summary.
func CloneWatchResult(v *WatchResult) *WatchResult {
	if v == nil {
		return nil
	}
	copy := *v
	copy.FrameOffsetsMS = append([]int64(nil), v.FrameOffsetsMS...)
	return &copy
}

// Effect state values report whether content displacement was observed. They
// never restate the action outcome and never claim direction or causality.
const (
	EffectObserved    = "observed"
	EffectNotObserved = "not_observed"
	EffectUnknown     = "unknown"
)

// Effect is the bounded scroll-effect fact of one result. It carries one
// member only; coverage, anchors and reasons stay in controlled logs.
type Effect struct {
	State string
}

// MarshalJSONTo writes the effect object.
func (e *Effect) MarshalJSONTo(enc *jsontext.Encoder) error {
	if e == nil {
		return writeNull(enc)
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "state"); err != nil {
		return err
	}
	if err := writeString(enc, e.State); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Tree change values form a closed set shared by protocol, engine and client tests.
const (
	TreeChangeUnchanged   = "unchanged"
	TreeChangeDetailOnly  = "detail_only"
	TreeChangeMatchedBase = "matched_base"
)

// Visual changes describe the difference between two samples around an action.
const (
	VisualChangeUnchanged = "unchanged"
	VisualChangeMinor     = "minor"
	VisualChangeMajor     = "major"
	VisualChangeUnknown   = "unknown"
)

// ValidTreeChange reports whether value is a defined observation tree change.
func ValidTreeChange(value string) bool {
	switch value {
	case TreeChangeUnchanged, TreeChangeDetailOnly, TreeChangeMatchedBase:
		return true
	default:
		return false
	}
}

// ValidVisualChange reports whether value is a defined visual change.
func ValidVisualChange(value string) bool {
	switch value {
	case VisualChangeUnchanged, VisualChangeMinor, VisualChangeMajor, VisualChangeUnknown:
		return true
	default:
		return false
	}
}

// Observation is the single observation shape for all valid/missing branches.
type Observation struct {
	Status          string
	ID              string
	Origin          string
	Revision        int
	CapturedAt      string
	ActionableUntil string
	Quality         *Quality
	Screen          *Screen
	Foreground      *Foreground
	TreeChange      string
	VisualChange    string
	Tree            *ReadTreeValue
	Missing         []string
	Image           *ImageMeta
	Error           *Error
}

func (o *Observation) validateChanges() error {
	if o.TreeChange == "" && o.VisualChange == "" {
		return nil
	}
	if o.Tree == nil || (o.Tree.Full == nil && o.Tree.Delta == nil) {
		return errors.New("observation changes require a tree")
	}
	if o.TreeChange != "" && !ValidTreeChange(o.TreeChange) {
		return errors.New("invalid observation.tree_change")
	}
	if o.VisualChange != "" && (!ValidVisualChange(o.VisualChange) || o.TreeChange == TreeChangeMatchedBase) {
		return errors.New("invalid observation.visual_change")
	}
	return nil
}

// MarshalJSONTo writes only the fields valid for the observation status.
func (o *Observation) MarshalJSONTo(enc *jsontext.Encoder) error {
	if o == nil {
		return writeNull(enc)
	}
	if err := o.validateChanges(); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "status"); err != nil {
		return err
	}
	if err := writeString(enc, o.Status); err != nil {
		return err
	}
	if o.ID != "" {
		if err := writeName(enc, "id"); err != nil {
			return err
		}
		if err := writeString(enc, o.ID); err != nil {
			return err
		}
	}
	if o.Origin != "" {
		if err := writeName(enc, "origin"); err != nil {
			return err
		}
		if err := writeString(enc, o.Origin); err != nil {
			return err
		}
	}
	if o.Revision > 0 {
		if err := writeName(enc, "revision"); err != nil {
			return err
		}
		if err := writeInt(enc, o.Revision); err != nil {
			return err
		}
	}
	if o.CapturedAt != "" {
		if err := writeName(enc, "captured_at"); err != nil {
			return err
		}
		if err := writeString(enc, o.CapturedAt); err != nil {
			return err
		}
	}
	if o.ActionableUntil != "" {
		if err := writeName(enc, "actionable_until"); err != nil {
			return err
		}
		if err := writeString(enc, o.ActionableUntil); err != nil {
			return err
		}
	}
	if o.Quality != nil {
		if err := writeName(enc, "quality"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, o.Quality); err != nil {
			return err
		}
	}
	if o.Screen != nil {
		if err := writeName(enc, "screen"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, o.Screen); err != nil {
			return err
		}
	}
	if o.Foreground != nil {
		if err := writeName(enc, "foreground"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, o.Foreground); err != nil {
			return err
		}
	}
	if o.TreeChange != "" {
		if err := writeName(enc, "tree_change"); err != nil {
			return err
		}
		if err := writeString(enc, o.TreeChange); err != nil {
			return err
		}
	}
	if o.VisualChange != "" {
		if err := writeName(enc, "visual_change"); err != nil {
			return err
		}
		if err := writeString(enc, o.VisualChange); err != nil {
			return err
		}
	}
	if o.Tree != nil {
		if err := writeName(enc, "tree"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, o.Tree); err != nil {
			return err
		}
	}
	if len(o.Missing) > 0 {
		if err := writeName(enc, "missing"); err != nil {
			return err
		}
		if err := enc.WriteToken(jsontext.BeginArray); err != nil {
			return err
		}
		for _, missing := range o.Missing {
			if err := writeString(enc, missing); err != nil {
				return err
			}
		}
		if err := enc.WriteToken(jsontext.EndArray); err != nil {
			return err
		}
	}
	if o.Image != nil {
		if err := writeName(enc, "image"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, o.Image); err != nil {
			return err
		}
	}
	if o.Error != nil {
		if err := writeName(enc, "error"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, o.Error); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Session is the public session projection.
type Session struct {
	Origin    string
	State     string // starting / active / ended
	Mode      string // virtual / primary
	Agent     string
	StartedAt string
	ExpiresAt string
	EndedAt   string
	Reason    string
}

// MarshalJSONTo writes session fields appropriate to its state.
func (s *Session) MarshalJSONTo(enc *jsontext.Encoder) error {
	if s == nil {
		return writeNull(enc)
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "origin"); err != nil {
		return err
	}
	if err := writeString(enc, s.Origin); err != nil {
		return err
	}
	if err := writeName(enc, "state"); err != nil {
		return err
	}
	if err := writeString(enc, s.State); err != nil {
		return err
	}
	if err := writeName(enc, "mode"); err != nil {
		return err
	}
	if err := writeString(enc, s.Mode); err != nil {
		return err
	}
	if s.Agent != "" {
		if err := writeName(enc, "agent"); err != nil {
			return err
		}
		if err := writeString(enc, s.Agent); err != nil {
			return err
		}
	}
	if s.StartedAt != "" {
		if err := writeName(enc, "started_at"); err != nil {
			return err
		}
		if err := writeString(enc, s.StartedAt); err != nil {
			return err
		}
	}
	switch s.State {
	case "starting", "active":
		if s.ExpiresAt != "" {
			if err := writeName(enc, "expires_at"); err != nil {
				return err
			}
			if err := writeString(enc, s.ExpiresAt); err != nil {
				return err
			}
		}
	case "ended":
		if s.EndedAt != "" {
			if err := writeName(enc, "ended_at"); err != nil {
				return err
			}
			if err := writeString(enc, s.EndedAt); err != nil {
				return err
			}
		}
		if s.Reason != "" {
			if err := writeName(enc, "reason"); err != nil {
				return err
			}
			if err := writeString(enc, s.Reason); err != nil {
				return err
			}
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Cleanup values.
const (
	CleanupPending       = "pending"
	CleanupComplete      = "complete"
	CleanupUnconfirmed   = "unconfirmed"
	CleanupConfirmed     = "confirmed"
	CleanupNotApplicable = "not_applicable"
	CleanupNone          = "none"
)

// Cleanup is the physical-resource closure report.
type Cleanup struct {
	State     string
	Execution string
	Tasks     string
	Recents   string
	Display   string
	Error     *Error
}

// MarshalJSONTo writes the cleanup report.
func (c *Cleanup) MarshalJSONTo(enc *jsontext.Encoder) error {
	if c == nil {
		return writeNull(enc)
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, field := range []struct{ name, value string }{
		{"state", c.State}, {"execution", c.Execution}, {"tasks", c.Tasks},
		{"recents", c.Recents}, {"display", c.Display},
	} {
		if field.value == "" {
			continue
		}
		if err := writeName(enc, field.name); err != nil {
			return err
		}
		if err := writeString(enc, field.value); err != nil {
			return err
		}
	}
	if c.Error != nil {
		if err := writeName(enc, "error"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, c.Error); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Recovery is the single "what to do next" projection of one tool result. It
// never changes the action outcome, the observation status, the session state
// or the cleanup facts; it only names the next entry, the reference kind that
// entry takes, the usability of the observation this request already
// referenced, and — only when the result carries no error — why an apparently
// successful or running result still needs recovery.
type Recovery struct {
	Entry      string
	Reference  string
	InputState string
	Cause      string
}

// Entry values. Exactly one names the next request to make.
const (
	RecoveryEntryRetry   = "retry"
	RecoveryEntryObserve = "observe"
	RecoveryEntryStatus  = "status"
	RecoveryEntryEnd     = "end"
	RecoveryEntryUser    = "user"
	RecoveryEntryUpdate  = "update"
)

// Reference values. They name the kind of reference, never an ID.
const (
	RecoveryReferenceP    = "P"
	RecoveryReferenceO    = "O"
	RecoveryReferenceNone = "none"
)

// Input-state values reuse the status(O) vocabulary exactly.
const (
	RecoveryInputEffective = "effective"
	RecoveryInputExpired   = "expired"
	RecoveryInputRevoked   = "revoked"
	RecoveryInputClaimed   = "claimed"
	RecoveryInputRetired   = "retired"
)

// Cause values explain a degraded success or a running result. A cause never
// appears together with an error.
const (
	RecoveryCausePostObservationFailed = "post_observation_failed"
	RecoveryCauseExecutedRevoked       = "executed_revoked"
	RecoveryCauseCleanupPending        = "cleanup_pending"
	RecoveryCauseRunning               = "running"
)

// MarshalJSONTo writes the recovery object in its fixed member order. Entry and
// reference are always present when the object is present; input_state and cause
// only when they name a fact.
func (r *Recovery) MarshalJSONTo(enc *jsontext.Encoder) error {
	if r == nil {
		return writeNull(enc)
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, field := range []struct{ name, value string }{
		{"entry", r.Entry}, {"reference", r.Reference},
		{"input_state", r.InputState}, {"cause", r.Cause},
	} {
		if field.value == "" {
			continue
		}
		if err := writeName(enc, field.name); err != nil {
			return err
		}
		if err := writeString(enc, field.value); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// OutcomePartial is the fourth closed global action outcome value. The producer
// set is not_executed, uncertain, executed and partial; only the composite text
// action produces partial, which states that the write is confirmed executed
// while the submission is certainly not executed, with no unknown physical side
// effect. It is not a degraded executed: a caller that only inspects executed
// must treat partial as an unfinished action. The response decoder stays
// forward-compatible and does not enforce the closed set on a decoded value.
const OutcomePartial = "partial"

// Text-input primitive states use a closed wire enum.
const (
	TextInputNotExecuted = "not_executed"
	TextInputUncertain   = "uncertain"
	TextInputExecuted    = "executed"
)

// TextInputView always reports exactly write and submit. It is published only
// for auto_submit=true requests; write-only actions omit it entirely.
type TextInputView struct {
	Write  string
	Submit string
}

// ValidTextInput checks the closed primitive states and their ordering.
func ValidTextInput(v *TextInputView) bool {
	if v == nil {
		return false
	}
	switch v.Write {
	case TextInputNotExecuted, TextInputUncertain, TextInputExecuted:
	default:
		return false
	}
	switch v.Submit {
	case TextInputNotExecuted, TextInputUncertain, TextInputExecuted:
	default:
		return false
	}
	return v.Write == TextInputExecuted || v.Submit == TextInputNotExecuted
}

// MarshalJSONTo writes the fixed two-member text snapshot.
func (v *TextInputView) MarshalJSONTo(enc *jsontext.Encoder) error {
	if v == nil {
		return writeNull(enc)
	}
	if !ValidTextInput(v) {
		return errors.New("invalid text_input state")
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, field := range []struct{ name, value string }{
		{"write", v.Write}, {"submit", v.Submit},
	} {
		if err := writeName(enc, field.name); err != nil {
			return err
		}
		if err := writeString(enc, field.value); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Auto-recovery strategy names. The four values are the closed set published
// on the wire: transient_retry revalidated the original binding after the
// bounded wait, text_rebind rebound one text target, container_rebind rebound
// one tappable container and scroll_rebind rebound one scrollable container,
// all from the revalidation frame without an extra capture.
const (
	AutoRecoveryTransientRetry  = "transient_retry"
	AutoRecoveryTextRebind      = "text_rebind"
	AutoRecoveryContainerRebind = "container_rebind"
	AutoRecoveryScrollRebind    = "scroll_rebind"
)

// AutoRecoveryView states that one accepted action reached dispatch only after
// a zero-dispatch revalidation recovery. Strategy is required and must be one
// of the four closed names; Attempts is required and at least 1. OriginalRef
// and RecoveredRef appear together or not at all. A coordinate-only request
// omits both. A transient retry on a ref request repeats that ref in
// RecoveredRef, while a rebind always names both refs because it only happens
// for a ref request.
type AutoRecoveryView struct {
	Strategy     string
	OriginalRef  string
	RecoveredRef string
	Attempts     int
}

// ValidAutoRecovery reports whether the view is one publishable wire object. It
// is the single validity rule shared by encoding and decoding: strategy is in
// the closed strategy set, attempts is at least 1, the two ref members appear
// together or not at all, a transient retry repeats the original ref, and a
// rebind always carries both refs.
func ValidAutoRecovery(v *AutoRecoveryView) bool {
	if v == nil || v.Attempts < 1 {
		return false
	}
	hasOriginal := v.OriginalRef != ""
	hasRecovered := v.RecoveredRef != ""
	if hasOriginal != hasRecovered {
		return false
	}
	switch v.Strategy {
	case AutoRecoveryTransientRetry:
		return !hasOriginal || v.RecoveredRef == v.OriginalRef
	case AutoRecoveryTextRebind, AutoRecoveryContainerRebind, AutoRecoveryScrollRebind:
		return hasOriginal
	default:
		return false
	}
}

// MarshalJSONTo writes the fixed strategy/refs/attempts object.
func (v *AutoRecoveryView) MarshalJSONTo(enc *jsontext.Encoder) error {
	if v == nil {
		return writeNull(enc)
	}
	if !ValidAutoRecovery(v) {
		return errors.New("invalid auto_recovery view")
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "strategy"); err != nil {
		return err
	}
	if err := writeString(enc, v.Strategy); err != nil {
		return err
	}
	for _, field := range []struct{ name, value string }{
		{"original_ref", v.OriginalRef}, {"recovered_ref", v.RecoveredRef},
	} {
		if field.value == "" {
			continue
		}
		if err := writeName(enc, field.name); err != nil {
			return err
		}
		if err := writeString(enc, field.value); err != nil {
			return err
		}
	}
	if err := writeName(enc, "attempts"); err != nil {
		return err
	}
	if err := writeInt(enc, v.Attempts); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Result is the operation/tool report. Only fields known for this call appear.
type Result struct {
	OperationID    string
	OperationState string
	Outcome        string
	Phase          string
	Effect         *Effect
	// TextInput reports auto-submit stages. Write-only actions omit it.
	TextInput *TextInputView
	// AutoRecovery is the explicit zero-dispatch recovery marker of an action
	// that reached dispatch anyway. It is nil unless a transient retry or one
	// rebind actually happened; it sits between text_input and
	// warnings and target_reference on the wire.
	AutoRecovery *AutoRecoveryView
	// Warnings follow auto_recovery and precede target_reference.
	Warnings    []WarningView
	Observation *Observation
	Inspection  *InspectionView
	App         *AppView
	Shell       *ShellView
	// Wait records a standalone wait or a confirmed action's post-action wait.
	Wait *WaitResult
	// Watch is the bounded sampling summary of a successful watch. It sits
	// between wait and notification. The first success also carries an image;
	// duplicate P and status(P) replay only the summary.
	Watch *WatchResult
	// ActWatch is the bounded post-action burst fact of an act that requested
	// watch. It sits between watch and notification. The first valid delivery
	// may also carry the top-level read-only storyboard image; duplicate P and
	// status(P) replay only this object.
	ActWatch            *ActWatchResult
	Notification        *NotificationView
	Diagnosis           *DiagnosisView
	Session             *Session
	IncludeSession      bool
	Cleanup             *Cleanup
	Error               *Error
	Recovery            *Recovery
	TargetReference     string
	RequestClosed       *bool
	BlockingOperationID string
	CanStart            *bool
	BlockingCode        string
	StartOperation      string
	ObservationState    string
	InputState          string
	MessageID           string
	Saved               *bool
	// Image is the one top-level image of a snap success. It carries the same
	// metadata shape as an observation image, with the HTTP-only base64 carrier,
	// and is never present on a failure, a duplicate P summary or status(P).
	Image *ImageMeta
	// HTTPStatus is a transport-only hint for a controlled tool error whose
	// HTTP status depends on the phase rather than the code alone (for example
	// a pre-claim text target rejection is 422 while the same code after claim
	// is 409). It is never serialized and never changes the wire error.
	HTTPStatus int
}

// MarshalJSONTo writes the result fields in the fixed public order.
func (r *Result) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := validateWaitBinding(r.Wait, r.Observation, r.ActWatch); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if r.OperationID != "" {
		if err := writeName(enc, "operation_id"); err != nil {
			return err
		}
		if err := writeString(enc, r.OperationID); err != nil {
			return err
		}
	}
	if r.OperationState != "" {
		if err := writeName(enc, "operation_state"); err != nil {
			return err
		}
		if err := writeString(enc, r.OperationState); err != nil {
			return err
		}
	}
	if r.Outcome != "" {
		if err := writeName(enc, "outcome"); err != nil {
			return err
		}
		if err := writeString(enc, r.Outcome); err != nil {
			return err
		}
	}
	if r.Phase != "" {
		if err := writeName(enc, "phase"); err != nil {
			return err
		}
		if err := writeString(enc, r.Phase); err != nil {
			return err
		}
	}
	if r.Effect != nil {
		if err := writeName(enc, "effect"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Effect); err != nil {
			return err
		}
	}
	if r.TextInput != nil {
		if err := writeName(enc, "text_input"); err != nil {
			return err
		}
		if err := r.TextInput.MarshalJSONTo(enc); err != nil {
			return err
		}
	}
	if r.AutoRecovery != nil {
		if err := writeName(enc, "auto_recovery"); err != nil {
			return err
		}
		if err := r.AutoRecovery.MarshalJSONTo(enc); err != nil {
			return err
		}
	}
	if len(r.Warnings) > 0 {
		if !ValidWarnings(r.Warnings) {
			return fmt.Errorf("invalid warnings")
		}
		if err := writeName(enc, "warnings"); err != nil {
			return err
		}
		if err := json.MarshalEncode(enc, r.Warnings); err != nil {
			return err
		}
	}
	if r.TargetReference != "" {
		if err := writeName(enc, "target_reference"); err != nil {
			return err
		}
		if err := writeString(enc, r.TargetReference); err != nil {
			return err
		}
	}
	if r.RequestClosed != nil {
		if err := writeName(enc, "request_closed"); err != nil {
			return err
		}
		if err := writeBool(enc, *r.RequestClosed); err != nil {
			return err
		}
	}
	if r.BlockingOperationID != "" {
		if err := writeName(enc, "blocking_operation_id"); err != nil {
			return err
		}
		if err := writeString(enc, r.BlockingOperationID); err != nil {
			return err
		}
	}
	if r.CanStart != nil {
		if err := writeName(enc, "can_start"); err != nil {
			return err
		}
		if err := writeBool(enc, *r.CanStart); err != nil {
			return err
		}
	}
	if r.BlockingCode != "" {
		if err := writeName(enc, "blocking_code"); err != nil {
			return err
		}
		if err := writeString(enc, r.BlockingCode); err != nil {
			return err
		}
	}
	if r.StartOperation != "" {
		if err := writeName(enc, "start_operation_id"); err != nil {
			return err
		}
		if err := writeString(enc, r.StartOperation); err != nil {
			return err
		}
	}
	if r.ObservationState != "" {
		if err := writeName(enc, "observation_state"); err != nil {
			return err
		}
		if err := writeString(enc, r.ObservationState); err != nil {
			return err
		}
	}
	if r.InputState != "" {
		if err := writeName(enc, "input_state"); err != nil {
			return err
		}
		if err := writeString(enc, r.InputState); err != nil {
			return err
		}
	}
	if r.MessageID != "" {
		if err := writeName(enc, "message_id"); err != nil {
			return err
		}
		if err := writeString(enc, r.MessageID); err != nil {
			return err
		}
	}
	if r.Saved != nil {
		if err := writeName(enc, "saved"); err != nil {
			return err
		}
		if err := writeBool(enc, *r.Saved); err != nil {
			return err
		}
	}
	if r.Image != nil {
		if err := writeName(enc, "image"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Image); err != nil {
			return err
		}
	}
	if r.IncludeSession {
		if err := writeName(enc, "session"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Session); err != nil {
			return err
		}
	}
	if r.Observation != nil {
		if err := writeName(enc, "observation"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Observation); err != nil {
			return err
		}
	}
	if r.Inspection != nil {
		if err := writeName(enc, "inspection"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Inspection); err != nil {
			return err
		}
	}
	if r.App != nil {
		if err := writeName(enc, "app"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.App); err != nil {
			return err
		}
	}
	if r.Shell != nil {
		if err := writeName(enc, "shell"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Shell); err != nil {
			return err
		}
	}
	if r.Wait != nil {
		if err := writeName(enc, "wait"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Wait); err != nil {
			return err
		}
	}
	if r.Watch != nil {
		if err := writeName(enc, "watch"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Watch); err != nil {
			return err
		}
	}
	if r.ActWatch != nil {
		if err := writeName(enc, "act_watch"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.ActWatch); err != nil {
			return err
		}
	}
	if r.Notification != nil {
		if err := writeName(enc, "notification"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Notification); err != nil {
			return err
		}
	}
	if r.Diagnosis != nil {
		if err := writeName(enc, "diagnosis"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Diagnosis); err != nil {
			return err
		}
	}
	if r.Cleanup != nil {
		if err := writeName(enc, "cleanup"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Cleanup); err != nil {
			return err
		}
	}
	if r.Error != nil {
		if err := writeName(enc, "error"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Error); err != nil {
			return err
		}
	}
	if r.Recovery != nil {
		if err := writeName(enc, "recovery"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Recovery); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// ErrorEnvelope is the HTTP error body.
type ErrorEnvelope struct {
	Error *Result `json:"error"`
}

// Health is the unauthenticated process discovery shape. status=ok only means
// the process answers; it is not device cleanliness or readiness.
type Health struct {
	Status            string `json:"status"`
	ContractVersion   string `json:"contract_version"`
	ServiceInstanceID string `json:"service_instance_id"`
	ReleaseVersion    string `json:"release_version"`
}

// AppDisplay is the control App's report of one physical/logical display.
// The density member uses the same `density_dpi` name as display commands so
// the App's existing descriptor serialization stays a single schema.
type AppDisplay struct {
	DisplayID  int    `json:"display_id"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Density    int    `json:"density_dpi"`
	Rotation   int    `json:"rotation"`
	Generation string `json:"generation"`
	IMEHide    bool   `json:"ime_hide"`
}

// Validate checks a reported display identity.
func (d AppDisplay) Validate() error {
	if d.DisplayID < 0 || d.Width <= 0 || d.Height <= 0 || d.Density <= 0 {
		return fmt.Errorf("invalid display descriptor")
	}
	if d.Rotation < 0 || d.Rotation > 3 {
		return fmt.Errorf("invalid display rotation")
	}
	if d.Generation == "" {
		return fmt.Errorf("display generation is required")
	}
	return nil
}

// AppCommandResult acknowledges one delivered display command.
type AppCommandResult struct {
	CommandID  string  `json:"command_id"`
	OK         bool    `json:"ok"`
	ErrorCode  *string `json:"error_code"`
	Dispatched *bool   `json:"dispatched,omitempty"`
}

func (r *AppCommandResult) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var wire struct {
		CommandID  member[string] `json:"command_id"`
		OK         member[bool]   `json:"ok"`
		ErrorCode  *string        `json:"error_code"`
		Dispatched member[bool]   `json:"dispatched"`
	}
	if err := decodeControlObject(dec, "command result", &wire); err != nil {
		return err
	}
	if !wire.CommandID.Present || !wire.OK.Present {
		return errors.New("command result identity and status are required")
	}
	*r = AppCommandResult{CommandID: wire.CommandID.Value, OK: wire.OK.Value, ErrorCode: wire.ErrorCode}
	if wire.Dispatched.Present {
		r.Dispatched = &wire.Dispatched.Value
	}
	return nil
}

// AppDisplayLost reports the original display identity after its release.
type AppDisplayLost struct {
	CreateCommandID string `json:"create_command_id"`
	DisplayID       int    `json:"display_id"`
	Generation      string `json:"generation"`
}

func (l *AppDisplayLost) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var wire struct {
		CreateCommandID member[string] `json:"create_command_id"`
		DisplayID       member[int]    `json:"display_id"`
		Generation      member[string] `json:"generation"`
	}
	if err := decodeControlObject(dec, "display loss", &wire); err != nil {
		return err
	}
	if !wire.CreateCommandID.Present || !wire.DisplayID.Present || !wire.Generation.Present {
		return errors.New("display loss identity is required")
	}
	*l = AppDisplayLost{
		CreateCommandID: wire.CreateCommandID.Value,
		DisplayID:       wire.DisplayID.Value,
		Generation:      wire.Generation.Value,
	}
	return nil
}

func decodeControlObject(dec *jsontext.Decoder, what string, dst any) error {
	raw, err := readObjectValue(dec, what)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst, json.RejectUnknownMembers(true))
}

// AppStopPending is the local stop intent awaiting service acceptance.
type AppStopPending struct {
	Seq    int64  `json:"seq"`
	Reason string `json:"reason"`
}

// AppMessage is one saved Agent message delivered through the control sync.
// The body travels only on this channel: it is never logged, written to the
// recovery ledger or placed in an error.
type AppMessage struct {
	ID        string `json:"id"`
	Seq       int64  `json:"seq"`
	Title     string `json:"title"`
	Message   string `json:"message"`
	CreatedAt string `json:"created_at"`
}

// AppSyncRequest is the control App heartbeat.
type AppSyncRequest struct {
	ContractVersion       string             `json:"contract_version"`
	AppInstanceID         string             `json:"app_instance_id"`
	AppVersion            string             `json:"app_version"`
	SelectedMode          string             `json:"selected_mode"`
	ModeGeneration        string             `json:"mode_generation"`
	ModeReady             bool               `json:"mode_ready"`
	StopReady             bool               `json:"stop_ready"`
	NotificationsEnabled  bool               `json:"notifications_enabled"`
	BackgroundRunning     bool               `json:"background_running"`
	PowerInteractive      *bool              `json:"power_interactive"`
	KeyguardLocked        *bool              `json:"keyguard_locked"`
	PrimaryDisplay        *AppDisplay        `json:"primary_display"`
	Display               *AppDisplay        `json:"display"`
	PreviewVisibleSinceMS int64              `json:"preview_visible_since_ms,omitzero"`
	PreviewFrameMS        int64              `json:"preview_frame_ms,omitzero"`
	DisplayLost           *AppDisplayLost    `json:"display_lost,omitempty"`
	CommandResults        []AppCommandResult `json:"command_results"`
	StopPending           *AppStopPending    `json:"stop_pending"`
	Install               *AppInstallRequest `json:"install,omitempty"`
	// MessageAcks releases messages the App has durably stored. Unknown or
	// already released ids are ignored.
	MessageAcks []string `json:"message_acks"`
	// UTCOffsetMinutes is one optional idle calibration sample of the phone's
	// current UTC offset in whole minutes. HasUTCOffset distinguishes an
	// omitted member from an explicit zero (UTC); explicit null is rejected by
	// the strict decoder. The value is accepted only on an idle, handshaked
	// beat and never affects session authority.
	UTCOffsetMinutes int  `json:"utc_offset_minutes"`
	HasUTCOffset     bool `json:"-"`
	// InputGeneration is the optional gesture input generation reported by the
	// App instance. HasInputGeneration distinguishes an omitted member from a
	// supplied value; the strict decoder rejects explicit null, an empty value
	// and non-string values. The value is bound to device gesture evidence and
	// never grants session authority by itself.
	InputGeneration    string `json:"input_generation"`
	HasInputGeneration bool   `json:"-"`
}

// AppCommand is one display lifecycle command delivered in a sync response.
type AppCommand struct {
	ID                    string
	Kind                  string // create_display / close_display / cancel_create
	Width                 int
	Height                int
	DensityDPI            int
	TargetAppInstanceID   string
	TargetDisplayID       *int
	TargetGeneration      string
	TargetCreateCommandID string `json:"target_create_command_id,omitempty"`
}

// MarshalJSONTo writes only the fields belonging to the command kind.
func (c AppCommand) MarshalJSONTo(enc *jsontext.Encoder) error {
	if c.Kind != "cancel_create" && c.TargetCreateCommandID != "" {
		return fmt.Errorf("target_create_command_id is only valid for cancel_create")
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "id"); err != nil {
		return err
	}
	if err := writeString(enc, c.ID); err != nil {
		return err
	}
	if err := writeName(enc, "kind"); err != nil {
		return err
	}
	if err := writeString(enc, c.Kind); err != nil {
		return err
	}
	switch c.Kind {
	case "create_display":
		for _, field := range []struct {
			name  string
			value int
		}{{"width", c.Width}, {"height", c.Height}, {"density_dpi", c.DensityDPI}} {
			if err := writeName(enc, field.name); err != nil {
				return err
			}
			if err := writeInt(enc, field.value); err != nil {
				return err
			}
		}
	case "close_display":
		if err := writeName(enc, "target_app_instance_id"); err != nil {
			return err
		}
		if err := writeString(enc, c.TargetAppInstanceID); err != nil {
			return err
		}
		if err := writeName(enc, "target_display_id"); err != nil {
			return err
		}
		if c.TargetDisplayID == nil {
			if err := writeNull(enc); err != nil {
				return err
			}
		} else if err := writeInt(enc, *c.TargetDisplayID); err != nil {
			return err
		}
		if err := writeName(enc, "target_generation"); err != nil {
			return err
		}
		if err := writeString(enc, c.TargetGeneration); err != nil {
			return err
		}
	case "cancel_create":
		if c.TargetAppInstanceID == "" || c.TargetCreateCommandID == "" {
			return fmt.Errorf("cancel_create requires target_app_instance_id and target_create_command_id")
		}
		if err := writeName(enc, "target_app_instance_id"); err != nil {
			return err
		}
		if err := writeString(enc, c.TargetAppInstanceID); err != nil {
			return err
		}
		if err := writeName(enc, "target_create_command_id"); err != nil {
			return err
		}
		if err := writeString(enc, c.TargetCreateCommandID); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Availability is the control-view readiness projection.
type Availability struct {
	State  string `json:"state"` // ready / recovering / blocked
	Reason string `json:"reason,omitempty"`
}

// ControlSession is the short control-view session projection.
type ControlSession struct {
	Origin    string `json:"origin"`
	Agent     string `json:"agent,omitempty"`
	Mode      string `json:"mode"`
	State     string `json:"state"`
	StartedAt string `json:"started_at,omitempty"`
	ExpiresAt string `json:"expires_at,omitempty"`
	EndedAt   string `json:"ended_at,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// Control target budgets. Both the service projection and the control App use
// these fixed rune limits; the App enforces the same bounds again on receipt.
const (
	MaxControlTargetRunes       = 24
	MaxControlSubmitTargetRunes = 16
)

// ControlWork is the current ordinary device work projection. AppKind names the
// app-tool branch when Kind is "app"; it never carries device facts. The
// semantic members describe one user-facing action: a closed action kind, a
// non-sensitive short target, a role, a direction/amount, a key, input and
// command lengths (never their text), a submit intent and a wait bound.
type ControlWork struct {
	OperationID string `json:"operation_id"`
	Kind        string `json:"kind"`
	AppKind     string `json:"app_kind,omitempty"`
	Phase       string `json:"phase"`
	Action      string `json:"action,omitempty"`
	Target      string `json:"target,omitempty"`
	TargetRole  Role   `json:"target_role,omitempty"`
	Direction   string `json:"direction,omitempty"`
	Amount      string `json:"amount,omitempty"`
	Key         string `json:"key,omitempty"`
	// TextLen is the rune count of one act(text) payload. Zero is an explicit
	// clear and must stay on the wire; the pointer carries that presence.
	TextLen    *int  `json:"-"`
	AutoSubmit *bool `json:"-"`
	// SubmitTarget is the safe short label of the submit tap target.
	SubmitTarget string `json:"submit_target,omitempty"`
	// CommandLen is the rune count of one shell payload; the command text never
	// leaves the engine.
	CommandLen *int  `json:"-"`
	TimeoutSec *int  `json:"-"`
	Count      *int  `json:"-"`
	WithImage  *bool `json:"-"`
}

// ControlLastWork is the most recently finished ordinary operation of the
// current session. Status and Detail are closed vocabulary; FinishedAt is the
// service clock and is shown only in the diagnostics drawer.
type ControlLastWork struct {
	ControlWork
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
	ExitCode   *int   `json:"-"`
	FinishedAt string `json:"finished_at,omitempty"`
}

// MarshalJSONTo writes the explicit control work projection. Every optional
// numeric/boolean member is emitted only when present, so an explicit 0/false
// is never mistaken for an omitted value.
func (w *ControlWork) MarshalJSONTo(enc *jsontext.Encoder) error {
	if w == nil {
		return writeNull(enc)
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := w.writeMembers(enc); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.EndObject)
}

// writeMembers writes the shared work members into an open object.
func (w *ControlWork) writeMembers(enc *jsontext.Encoder) error {
	if err := writeStringMember(enc, "operation_id", w.OperationID); err != nil {
		return err
	}
	if err := writeStringMember(enc, "kind", w.Kind); err != nil {
		return err
	}
	if w.AppKind != "" {
		if err := writeStringMember(enc, "app_kind", w.AppKind); err != nil {
			return err
		}
	}
	if err := writeStringMember(enc, "phase", w.Phase); err != nil {
		return err
	}
	for _, member := range []struct{ name, value string }{
		{"action", w.Action}, {"target", w.Target},
	} {
		if member.value != "" {
			if err := writeStringMember(enc, member.name, member.value); err != nil {
				return err
			}
		}
	}
	if w.TargetRole != "" {
		if err := writeStringMember(enc, "target_role", string(w.TargetRole)); err != nil {
			return err
		}
	}
	for _, member := range []struct{ name, value string }{
		{"direction", w.Direction}, {"amount", w.Amount}, {"key", w.Key},
	} {
		if member.value != "" {
			if err := writeStringMember(enc, member.name, member.value); err != nil {
				return err
			}
		}
	}
	if err := writeOptionalInt(enc, "text_len", w.TextLen); err != nil {
		return err
	}
	if err := writeOptionalBool(enc, "auto_submit", w.AutoSubmit); err != nil {
		return err
	}
	if w.SubmitTarget != "" {
		if err := writeStringMember(enc, "submit_target", w.SubmitTarget); err != nil {
			return err
		}
	}
	if err := writeOptionalInt(enc, "command_len", w.CommandLen); err != nil {
		return err
	}
	if err := writeOptionalInt(enc, "timeout_sec", w.TimeoutSec); err != nil {
		return err
	}
	if err := writeOptionalInt(enc, "count", w.Count); err != nil {
		return err
	}
	return writeOptionalBool(enc, "with_image", w.WithImage)
}

// MarshalJSONTo writes the last-work projection with its result members.
func (l *ControlLastWork) MarshalJSONTo(enc *jsontext.Encoder) error {
	if l == nil {
		return writeNull(enc)
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := l.ControlWork.writeMembers(enc); err != nil {
		return err
	}
	if err := writeStringMember(enc, "status", l.Status); err != nil {
		return err
	}
	if l.Detail != "" {
		if err := writeStringMember(enc, "detail", l.Detail); err != nil {
			return err
		}
	}
	if err := writeOptionalInt(enc, "exit_code", l.ExitCode); err != nil {
		return err
	}
	if l.FinishedAt != "" {
		if err := writeStringMember(enc, "finished_at", l.FinishedAt); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// writeStringMember writes one string member.
func writeStringMember(enc *jsontext.Encoder, name, value string) error {
	if err := writeName(enc, name); err != nil {
		return err
	}
	return writeString(enc, value)
}

// writeOptionalInt writes one present int member.
func writeOptionalInt(enc *jsontext.Encoder, name string, value *int) error {
	if value == nil {
		return nil
	}
	if err := writeName(enc, name); err != nil {
		return err
	}
	return writeInt(enc, *value)
}

// writeOptionalBool writes one present bool member.
func writeOptionalBool(enc *jsontext.Encoder, name string, value *bool) error {
	if value == nil {
		return nil
	}
	if err := writeName(enc, name); err != nil {
		return err
	}
	return writeBool(enc, *value)
}

// ControlCleanup is the minimal cleanup summary.
type ControlCleanup struct {
	State     string `json:"state"`
	Execution string `json:"execution,omitempty"`
	Tasks     string `json:"tasks,omitempty"`
	Recents   string `json:"recents,omitempty"`
	Display   string `json:"display,omitempty"`
}

// ControlView is the single immutable control projection consumed by the App.
type ControlView struct {
	Revision     int64            `json:"revision"`
	Availability Availability     `json:"availability"`
	Session      *ControlSession  `json:"session"`
	Work         *ControlWork     `json:"work"`
	LastWork     *ControlLastWork `json:"last_work"`
	Cleanup      *ControlCleanup  `json:"cleanup"`
}

// AppStopAck is the minimal stop confirmation for the App.
type AppStopAck struct {
	Seq   int64  `json:"seq"`
	State string `json:"state"` // accepted / duplicate
}

// PreviewContent is a display-scoped snapshot. Both times use Android boot
// milliseconds. EmptyAtMS survives a later present or unknown snapshot.
type PreviewContent struct {
	DisplayID         int    `json:"display_id"`
	DisplayGeneration string `json:"display_generation"`
	Seq               int64  `json:"seq"`
	State             string `json:"state"`
	SampledAtMS       int64  `json:"sampled_at_ms"`
	EmptyAtMS         int64  `json:"empty_at_ms"`
}

func (p PreviewContent) MarshalJSONTo(enc *jsontext.Encoder) error {
	if p.DisplayID <= 0 || p.DisplayID > 1<<31-1 || !validControlUUID(p.DisplayGeneration) ||
		p.Seq <= 0 || p.SampledAtMS < 0 || p.EmptyAtMS < 0 ||
		(p.State != "unknown" && p.State != "present" && p.State != "empty") ||
		(p.State != "unknown" && p.SampledAtMS == 0) ||
		(p.State == "empty" && p.SampledAtMS > p.EmptyAtMS) {
		return errors.New("invalid preview_content")
	}
	type wire PreviewContent
	return MarshalJSONTo(enc, wire(p))
}

// AppInstallAck reports only this service's admission decision. It does not
// report whether an Android installation has started or finished.
type AppInstallAck struct {
	Seq   int64  `json:"seq"`
	State string `json:"state"` // held / refused / released
}

// AppSyncResponse is the control heartbeat response.
type AppSyncResponse struct {
	ContractVersion   string            `json:"contract_version"`
	ServiceInstanceID string            `json:"service_instance_id"`
	Control           ControlView       `json:"control"`
	Commands          []AppCommand      `json:"commands"`
	Messages          []AppMessage      `json:"messages"`
	PreviewHUD        []PreviewHudEvent `json:"preview_hud"`
	PreviewContent    *PreviewContent   `json:"preview_content,omitempty"`
	Stop              *AppStopAck       `json:"stop,omitempty"`
	Install           *AppInstallAck    `json:"install,omitempty"`
}

// MarshalJSONTo writes the control sync response in fixed member order,
// encoding empty/nil commands, messages and preview_hud slices as [] rather
// than null and refusing oversized or invalid preview_hud payloads.
func (r AppSyncResponse) MarshalJSONTo(enc *jsontext.Encoder) error {
	if len(r.PreviewHUD) > MaxPreviewHudEvents {
		return errors.New("preview_hud exceeds maximum length")
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeStringMember(enc, "contract_version", r.ContractVersion); err != nil {
		return err
	}
	if err := writeStringMember(enc, "service_instance_id", r.ServiceInstanceID); err != nil {
		return err
	}
	if err := writeName(enc, "control"); err != nil {
		return err
	}
	if err := MarshalJSONTo(enc, r.Control); err != nil {
		return err
	}
	if err := writeName(enc, "commands"); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, cmd := range r.Commands {
		if err := cmd.MarshalJSONTo(enc); err != nil {
			return err
		}
	}
	if err := enc.WriteToken(jsontext.EndArray); err != nil {
		return err
	}
	if err := writeName(enc, "messages"); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, msg := range r.Messages {
		if err := MarshalJSONTo(enc, msg); err != nil {
			return err
		}
	}
	if err := enc.WriteToken(jsontext.EndArray); err != nil {
		return err
	}
	if err := writeName(enc, "preview_hud"); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.BeginArray); err != nil {
		return err
	}
	for _, ev := range r.PreviewHUD {
		if err := ev.MarshalJSONTo(enc); err != nil {
			return err
		}
	}
	if err := enc.WriteToken(jsontext.EndArray); err != nil {
		return err
	}
	if r.PreviewContent != nil {
		if err := writeName(enc, "preview_content"); err != nil {
			return err
		}
		if err := r.PreviewContent.MarshalJSONTo(enc); err != nil {
			return err
		}
	}
	if r.Stop != nil {
		if err := writeName(enc, "stop"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, r.Stop); err != nil {
			return err
		}
	}
	if ack := r.Install; ack != nil {
		if ack.Seq <= 0 || (ack.State != "held" && ack.State != "refused" && ack.State != "released") {
			return errors.New("invalid install acknowledgement")
		}
		if err := writeName(enc, "install"); err != nil {
			return err
		}
		if err := MarshalJSONTo(enc, ack); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// ControlStopRequest is the stable minimal stop carrier.
type ControlStopRequest struct {
	ContractVersion string `json:"contract_version"`
	AppInstanceID   string `json:"app_instance_id"`
	StopSeq         int64  `json:"stop_seq"`
	Reason          string `json:"reason"`
}

// ControlStopResponse confirms the service bound the stop boundary. It does
// not claim physical resource release and carries no ordinary device state.
type ControlStopResponse struct {
	ContractVersion   string `json:"contract_version"`
	ServiceInstanceID string `json:"service_instance_id"`
	Accepted          bool   `json:"accepted"`
	StopSeq           int64  `json:"stop_seq"`
	State             string `json:"state"` // revoked / recorded / duplicate
}
