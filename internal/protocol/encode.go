package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"strings"
	"unicode/utf8"
)

// The request types in this package are the single public model shared by the
// HTTP client and the MCP adapter. Their encoders write exactly the members
// that tool admits, so a caller cannot accidentally send a private field, an
// explicit null or an alias the service would reject. Decoding stays with the
// strict Decode* functions; these encoders only canonicalize an already
// admitted request before it is sent.

// encodeRequest runs one object encoder and returns its bytes.
func encodeRequest(write func(enc *jsontext.Encoder) error) ([]byte, error) {
	var buffer bytes.Buffer
	enc := jsontext.NewEncoder(&buffer)
	if err := write(enc); err != nil {
		return nil, err
	}
	// The encoder terminates a top-level value with a newline; the request
	// body is the value alone.
	return bytes.TrimRight(buffer.Bytes(), "\n"), nil
}

// Encode writes the canonical start() body.
func (r *StartRequest) Encode() ([]byte, error) {
	return []byte("{}"), nil
}

// Encode writes the canonical status(reference=None, wait_ms=0) body.
func (r *StatusRequest) Encode() ([]byte, error) {
	if r.HasRef {
		if err := checkReference(r.Reference); err != nil {
			return nil, errors.New("status reference is invalid")
		}
	}
	if r.WaitMS < 0 || r.WaitMS > MaxStatusWaitMS {
		return nil, errors.New("status wait_ms out of range")
	}
	if r.HasRef && strings.HasPrefix(r.Reference, "O") && r.WaitMS > 0 {
		return nil, errors.New("status does not accept positive wait_ms with an O reference")
	}
	return encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if r.HasRef {
			if err := writeName(enc, "reference"); err != nil {
				return err
			}
			if err := writeString(enc, r.Reference); err != nil {
				return err
			}
		}
		if r.HasWaitMS || r.WaitMS > 0 {
			if err := writeName(enc, "wait_ms"); err != nil {
				return err
			}
			if err := writeInt(enc, r.WaitMS); err != nil {
				return err
			}
		}
		return enc.WriteToken(jsontext.EndObject)
	})
}

// Encode writes the canonical observe(reference, full, image, wait_ms) body.
func (r *ObserveRequest) Encode() ([]byte, error) {
	if r.Reference == "" {
		return nil, errors.New("observe requires a reference")
	}
	return encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if err := writeName(enc, "reference"); err != nil {
			return err
		}
		if err := writeString(enc, r.Reference); err != nil {
			return err
		}
		if err := writeName(enc, "full"); err != nil {
			return err
		}
		if err := writeBool(enc, r.Full); err != nil {
			return err
		}
		if err := writeName(enc, "image"); err != nil {
			return err
		}
		if err := writeBool(enc, r.Image); err != nil {
			return err
		}
		if err := writeName(enc, "wait_ms"); err != nil {
			return err
		}
		if err := writeInt(enc, r.WaitMS); err != nil {
			return err
		}
		return enc.WriteToken(jsontext.EndObject)
	})
}

// Encode preserves omitted selectors and explicit false and empty state values.
func (r *WaitForRequest) Encode() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return JSON(r)
}

// Encode writes a canonical snap request without filling optional defaults.
func (r *SnapRequest) Encode() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if err := writeName(enc, "reference"); err != nil {
			return err
		}
		if err := writeString(enc, r.Reference); err != nil {
			return err
		}
		if r.Node != nil {
			if err := writeName(enc, "node"); err != nil {
				return err
			}
			if err := writeString(enc, *r.Node); err != nil {
				return err
			}
		}
		if r.Region != nil {
			if err := writeName(enc, "region"); err != nil {
				return err
			}
			if r.Region.Rect != nil {
				if err := r.Region.Rect.MarshalJSONTo(enc); err != nil {
					return err
				}
			} else if err := writeString(enc, r.Region.Preset); err != nil {
				return err
			}
		}
		if r.Strict != nil {
			if err := writeName(enc, "strict"); err != nil {
				return err
			}
			if err := writeBool(enc, *r.Strict); err != nil {
				return err
			}
		}
		return enc.WriteToken(jsontext.EndObject)
	})
}

// Encode writes the canonical watch(reference, fps?, frames?) body. An omitted
// member stays absent so the service applies its own default; a present member
// is always written, including a present default, and an out-of-set value is
// refused before encoding.
func (r *WatchRequest) Encode() ([]byte, error) {
	if r.Reference == "" {
		return nil, errors.New("watch requires a reference")
	}
	if _, apiErr := r.EffectiveFPS(); apiErr != nil {
		return nil, apiErr
	}
	if _, apiErr := r.EffectiveFrames(); apiErr != nil {
		return nil, apiErr
	}
	return encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if err := writeName(enc, "reference"); err != nil {
			return err
		}
		if err := writeString(enc, r.Reference); err != nil {
			return err
		}
		if r.HasFPS {
			if err := writeName(enc, "fps"); err != nil {
				return err
			}
			if err := enc.WriteToken(jsontext.Float(r.FPS)); err != nil {
				return err
			}
		}
		if r.HasFrames {
			if err := writeName(enc, "frames"); err != nil {
				return err
			}
			if err := writeInt(enc, r.Frames); err != nil {
				return err
			}
		}
		return enc.WriteToken(jsontext.EndObject)
	})
}

// Encode writes the canonical end(reference, allow_borrowed?) body. The
// optional flag is omitted when false so the default request shape is stable.
func (r *EndRequest) Encode() ([]byte, error) {
	if r.Reference == "" {
		return nil, errors.New("end requires a reference")
	}
	return encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if err := writeName(enc, "reference"); err != nil {
			return err
		}
		if err := writeString(enc, r.Reference); err != nil {
			return err
		}
		if r.AllowBorrowed {
			if err := writeName(enc, "allow_borrowed"); err != nil {
				return err
			}
			if err := writeBool(enc, true); err != nil {
				return err
			}
		}
		return enc.WriteToken(jsontext.EndObject)
	})
}

// Encode validates the selected post-action plan before writing the act body.
func (r *ActRequest) Encode() ([]byte, error) {
	if r.Reference == "" {
		return nil, errors.New("act requires a reference")
	}
	if err := r.Operation.ValidateEffectiveDefaults(); err != nil {
		return nil, errors.New("act operation has an invalid branch member")
	}
	if r.WaitFor != nil {
		if r.Watch != nil {
			return nil, errors.New("act watch and wait_for are mutually exclusive")
		}
		if apiErr := r.WaitFor.Validate(); apiErr != nil {
			return nil, errors.New("act wait_for options are invalid")
		}
	}
	if r.Watch != nil {
		if r.Image {
			return nil, errors.New("act watch and image=true are mutually exclusive")
		}
		if _, apiErr := r.Watch.EffectiveFPS(); apiErr != nil {
			return nil, errors.New("act watch fps is not admitted")
		}
		if _, apiErr := r.Watch.EffectiveFrames(); apiErr != nil {
			return nil, errors.New("act watch frames are not admitted")
		}
	}
	return encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if err := writeName(enc, "reference"); err != nil {
			return err
		}
		if err := writeString(enc, r.Reference); err != nil {
			return err
		}
		if err := encodeOperation(enc, &r.Operation); err != nil {
			return err
		}
		if err := writeName(enc, "image"); err != nil {
			return err
		}
		if err := writeBool(enc, r.Image); err != nil {
			return err
		}
		if r.WaitFor != nil {
			if err := writeName(enc, "wait_for"); err != nil {
				return err
			}
			if err := MarshalJSONTo(enc, r.WaitFor); err != nil {
				return err
			}
		}
		if r.Watch != nil {
			if err := writeName(enc, "watch"); err != nil {
				return err
			}
			if err := enc.WriteToken(jsontext.BeginObject); err != nil {
				return err
			}
			if r.Watch.HasFPS {
				if err := writeName(enc, "fps"); err != nil {
					return err
				}
				if err := enc.WriteToken(jsontext.Float(r.Watch.FPS)); err != nil {
					return err
				}
			}
			if r.Watch.HasFrames {
				if err := writeName(enc, "frames"); err != nil {
					return err
				}
				if err := writeInt(enc, r.Watch.Frames); err != nil {
					return err
				}
			}
			if err := enc.WriteToken(jsontext.EndObject); err != nil {
				return err
			}
		}
		return enc.WriteToken(jsontext.EndObject)
	})
}

// encodeOperation writes one strict action branch.
func encodeOperation(enc *jsontext.Encoder, op *Operation) error {
	if op == nil {
		return errors.New("act requires an operation")
	}
	if err := writeName(enc, "kind"); err != nil {
		return err
	}
	if err := writeString(enc, op.Type); err != nil {
		return err
	}
	switch op.Type {
	case "tap", "long_press":
		if err := rejectScrollMembers(op); err != nil {
			return err
		}
		if err := rejectSwipeDuration(op); err != nil {
			return err
		}
		if err := rejectKeyMembers(op); err != nil {
			return err
		}
		if op.hasSubmit() {
			return errors.New("submit is only valid for text")
		}
		if op.HasBubble && (op.Target == nil || !op.Target.UseRef) {
			return errors.New("bubble is only valid for a ref target")
		}
		if err := writeTargetOrPoint(enc, "target", op.Target, nil); err != nil {
			return err
		}
		if op.HasAssumeAction {
			if err := writeName(enc, "assume_action"); err != nil {
				return err
			}
			if err := writeBool(enc, op.AssumeAction); err != nil {
				return err
			}
		}
		if op.HasBubble {
			if err := writeName(enc, "bubble"); err != nil {
				return err
			}
			if err := writeBool(enc, op.Bubble); err != nil {
				return err
			}
		}
	case "text":
		if err := rejectScrollMembers(op); err != nil {
			return err
		}
		if err := rejectSwipeDuration(op); err != nil {
			return err
		}
		if err := rejectKeyMembers(op); err != nil {
			return err
		}
		if op.HasBubble {
			return errors.New("bubble is only valid for tap or long_press")
		}
		if err := writeTargetOrPoint(enc, "target", op.Target, nil); err != nil {
			return err
		}
		if err := writeName(enc, "text"); err != nil {
			return err
		}
		if err := writeString(enc, op.Text); err != nil {
			return err
		}
		if op.hasSubmit() {
			if err := writeName(enc, "submit"); err != nil {
				return err
			}
			if err := writeString(enc, op.Submit); err != nil {
				return err
			}
		}
	case "swipe":
		if op.Target != nil || op.Direction != "" || op.Amount != "" {
			return errors.New("swipe accepts only from, to and duration_ms")
		}
		if err := rejectKeyMembers(op); err != nil {
			return err
		}
		if op.Text != "" || op.HasBubble || op.hasSubmit() {
			return errors.New("swipe accepts only from, to and duration_ms")
		}
		if op.From == nil || op.To == nil {
			return errors.New("swipe requires from and to")
		}
		if *op.From == *op.To {
			return errors.New("swipe from and to must differ")
		}
		if op.DurationMS < 0 ||
			(op.DurationMS > 0 && (op.DurationMS < MinSwipeDurationMS || op.DurationMS > MaxSwipeDurationMS)) {
			return errors.New("swipe duration_ms is out of range")
		}
		if err := writePointField(enc, "from", op.From); err != nil {
			return err
		}
		if err := writePointField(enc, "to", op.To); err != nil {
			return err
		}
		if op.DurationMS > 0 {
			if err := writeName(enc, "duration_ms"); err != nil {
				return err
			}
			if err := writeInt(enc, op.DurationMS); err != nil {
				return err
			}
		}
	case "scroll":
		if op.From != nil || op.To != nil || op.Key != "" || op.Text != "" {
			return errors.New("scroll accepts only target, direction and amount")
		}
		if err := rejectKeyMembers(op); err != nil {
			return err
		}
		if op.HasBubble || op.HasAssumeAction || op.hasSubmit() {
			return errors.New("scroll accepts only target, direction and amount")
		}
		if err := rejectSwipeDuration(op); err != nil {
			return err
		}
		if op.Target == nil {
			return errors.New("scroll requires a target")
		}
		if err := validateScrollTarget(op.Target); err != nil {
			return err
		}
		if !validScrollDirection(op.Direction) {
			return errors.New("scroll requires a valid direction")
		}
		if op.Amount != "" && !validScrollAmount(op.Amount) {
			return errors.New("scroll amount must be step, half, page or full")
		}
		if err := writeTargetOrPoint(enc, "target", op.Target, nil); err != nil {
			return err
		}
		if err := writeName(enc, "direction"); err != nil {
			return err
		}
		if err := writeString(enc, op.Direction); err != nil {
			return err
		}
		if op.Amount != "" {
			if err := writeName(enc, "amount"); err != nil {
				return err
			}
			if err := writeString(enc, op.Amount); err != nil {
				return err
			}
		}
	case "double_tap":
		if err := rejectGestureForeignMembers(op); err != nil {
			return err
		}
		if op.Direction != "" || op.Amount != "" {
			return errors.New("double_tap does not accept direction or amount")
		}
		if err := writeGestureTarget(enc, op.Target); err != nil {
			return err
		}
	case "pinch":
		if err := rejectGestureForeignMembers(op); err != nil {
			return err
		}
		if !validGestureDirection(op.Direction) {
			return errors.New("pinch direction must be expand or contract")
		}
		// An omitted amount normalizes to normal; the wire always carries the
		// amount member so the canonical pinch shape is unambiguous.
		amount := op.Amount
		if amount == "" {
			amount = PinchAmountNormal
		} else if !validPinchAmount(amount) {
			return errors.New("pinch amount must be small or normal")
		}
		if err := writeGestureTarget(enc, op.Target); err != nil {
			return err
		}
		if err := writeName(enc, "direction"); err != nil {
			return err
		}
		if err := writeString(enc, op.Direction); err != nil {
			return err
		}
		if err := writeName(enc, "amount"); err != nil {
			return err
		}
		if err := writeString(enc, amount); err != nil {
			return err
		}
	case "key":
		if err := rejectScrollMembers(op); err != nil {
			return err
		}
		if err := rejectSwipeDuration(op); err != nil {
			return err
		}
		if op.Target != nil || op.From != nil || op.To != nil || op.Text != "" ||
			op.HasBubble || op.hasSubmit() {
			return errors.New("key accepts only key and modifiers")
		}
		if !Keys[op.Key] {
			return errors.New("key is not in the fixed whitelist")
		}
		canonical, apiErr := validateKeyModifiers(op.Key, op.Modifiers,
			op.HasModifiers || op.Modifiers != nil)
		if apiErr != nil {
			return errors.New("key modifiers are not admitted")
		}
		if err := writeName(enc, "key"); err != nil {
			return err
		}
		if err := writeString(enc, op.Key); err != nil {
			return err
		}
		if len(canonical) > 0 {
			if err := writeName(enc, "modifiers"); err != nil {
				return err
			}
			if err := enc.WriteToken(jsontext.BeginArray); err != nil {
				return err
			}
			for _, modifier := range canonical {
				if err := writeString(enc, modifier); err != nil {
					return err
				}
			}
			if err := enc.WriteToken(jsontext.EndArray); err != nil {
				return err
			}
		}
	default:
		return errors.New("unsupported operation type")
	}
	return nil
}

// rejectKeyMembers refuses the key-only members on another branch.
func rejectKeyMembers(op *Operation) error {
	if op.Key != "" {
		return errors.New("key is only valid for key")
	}
	if op.HasModifiers || op.Modifiers != nil {
		return errors.New("modifiers are only valid for key")
	}
	return nil
}

// rejectScrollMembers refuses the scroll-only members on another branch.
func rejectScrollMembers(op *Operation) error {
	if op.Direction != "" {
		return errors.New("direction is only valid for scroll")
	}
	if op.Amount != "" {
		return errors.New("amount is only valid for scroll")
	}
	return nil
}

// rejectSwipeDuration refuses duration_ms on a non-swipe branch.
func rejectSwipeDuration(op *Operation) error {
	if op.DurationMS != 0 {
		return errors.New("duration_ms is only valid for swipe")
	}
	return nil
}

// validateScrollTarget checks the caller-supplied scroll target selector.
func validateScrollTarget(target *Target) error {
	if target.UseRef {
		if target.Ref == "" {
			return errors.New("scroll target ref must not be empty")
		}
		return nil
	}
	if target.X < 0 || target.Y < 0 {
		return errors.New("scroll target coordinates must not be negative")
	}
	return nil
}

// validScrollDirection reports whether direction is one of the four values.
func validScrollDirection(direction string) bool {
	switch direction {
	case ScrollDirectionUp, ScrollDirectionDown, ScrollDirectionLeft, ScrollDirectionRight:
		return true
	}
	return false
}

// rejectGestureForeignMembers refuses the members that neither pixel gesture
// admits. Direction and amount stay branch-checked because pinch shares them
// with scroll.
func rejectGestureForeignMembers(op *Operation) error {
	if op.From != nil || op.To != nil || op.DurationMS != 0 {
		return errors.New("gesture operations accept only a coordinate target")
	}
	if err := rejectKeyMembers(op); err != nil {
		return err
	}
	if op.Text != "" || op.HasBubble || op.hasSubmit() {
		return errors.New("gesture operations accept only a coordinate target")
	}
	return nil
}

// writeGestureTarget writes one coordinate-only gesture target. Both x and y
// are always written, including an explicit zero.
func writeGestureTarget(enc *jsontext.Encoder, target *Target) error {
	if target == nil || target.UseRef {
		return errors.New("gesture target must be {x,y} coordinates")
	}
	if target.X < 0 || target.Y < 0 {
		return errors.New("gesture target coordinates must not be negative")
	}
	return writeTargetOrPoint(enc, "target", target, nil)
}

// writeTargetOrPoint writes the strict reference-or-coordinate target.
func writeTargetOrPoint(enc *jsontext.Encoder, name string, target *Target, point *Point) error {
	if target == nil && point == nil {
		return errors.New("operation target is missing")
	}
	if err := writeName(enc, name); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if target != nil && target.UseRef {
		if err := writeName(enc, "ref"); err != nil {
			return err
		}
		if err := writeString(enc, target.Ref); err != nil {
			return err
		}
	} else {
		var x, y int
		if target != nil {
			x, y = target.X, target.Y
		} else {
			x, y = point.X, point.Y
		}
		if err := writeName(enc, "x"); err != nil {
			return err
		}
		if err := writeInt(enc, x); err != nil {
			return err
		}
		if err := writeName(enc, "y"); err != nil {
			return err
		}
		if err := writeInt(enc, y); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// writePointField writes one coordinate object.
func writePointField(enc *jsontext.Encoder, name string, point *Point) error {
	if err := writeName(enc, name); err != nil {
		return err
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "x"); err != nil {
		return err
	}
	if err := writeInt(enc, point.X); err != nil {
		return err
	}
	if err := writeName(enc, "y"); err != nil {
		return err
	}
	if err := writeInt(enc, point.Y); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.EndObject)
}

// Encode writes a single historical inspection request.
func (r *InspectRequest) Encode() ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return JSON(r)
}

// Encode writes the canonical keepalive(reference, duration_minutes) body.
func (r *KeepaliveRequest) Encode() ([]byte, error) {
	if r.Reference == "" {
		return nil, errors.New("keepalive requires a reference")
	}
	if _, apiErr := r.EffectiveDurationMinutes(); apiErr != nil {
		return nil, apiErr
	}
	return encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if err := writeName(enc, "reference"); err != nil {
			return err
		}
		if err := writeString(enc, r.Reference); err != nil {
			return err
		}
		if r.HasDurationMinutes {
			if err := writeName(enc, "duration_minutes"); err != nil {
				return err
			}
			if err := writeInt(enc, r.DurationMinutes); err != nil {
				return err
			}
		}
		return enc.WriteToken(jsontext.EndObject)
	})
}

// Encode writes the canonical diagnose(reference=None, detail=false) body.
func (r *DiagnoseRequest) Encode() ([]byte, error) {
	return encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if r.HasRef {
			if err := writeName(enc, "reference"); err != nil {
				return err
			}
			if err := writeString(enc, r.Reference); err != nil {
				return err
			}
		}
		if r.Detail {
			if err := writeName(enc, "detail"); err != nil {
				return err
			}
			if err := writeBool(enc, true); err != nil {
				return err
			}
		}
		return enc.WriteToken(jsontext.EndObject)
	})
}

// validateAppRequest checks the effective members before encoding.
func validateAppRequest(r *AppRequest) error {
	if r == nil {
		return errors.New("app request is required")
	}
	effective := appEffectiveMembers(r.Kind)
	if effective == nil {
		return errors.New("unsupported app kind")
	}
	if r.QueryTerms != nil {
		if !effective["query"] || r.HasQuery || r.Query != "" {
			return errors.New("app.query array requires find without a scalar query")
		}
		if err := checkAppQueryTerms(r.QueryTerms); err != nil {
			return errors.New(err.Message)
		}
	} else if effective["query"] {
		if r.Query != "" && !r.HasQuery {
			return errors.New("app.query is set without HasQuery")
		}
		if utf8.RuneCountInString(r.Query) > MaxQueryRunes {
			return errors.New("app.query exceeds the length limit")
		}
	}
	if effective["reference"] {
		if apiErr := checkAppReference(r.Kind, r.Reference); apiErr != nil {
			return errors.New(apiErr.Message)
		}
	}
	if effective["scope"] && r.Scope != "" && r.Scope != AppScopeSession && r.Scope != AppScopePrimary {
		return errors.New("app.scope must be session or primary")
	}
	if effective["app"] {
		if !r.HasFilter && r.FilterApp != "" {
			return errors.New("app filter is set without HasFilter")
		}
		if r.HasFilter && !ValidPackageName(r.FilterApp) {
			return errors.New("app filter must be an explicit package name")
		}
	}
	if effective["target"] {
		if r.Target == nil {
			return errors.New(r.Kind + " requires target")
		}
		if r.Target.UseTask {
			if r.Target.TaskID <= 0 || r.Target.App != "" {
				return errors.New("app task target requires one positive task_id")
			}
			if r.Kind == AppKindOpen {
				return errors.New("app.open only accepts a package target")
			}
		} else {
			if r.Target.TaskID != 0 || !ValidPackageName(r.Target.App) {
				return errors.New("app package target requires one explicit package")
			}
		}
	}
	return nil
}

// Encode writes the canonical app kind branch body.
func (r *AppRequest) Encode() ([]byte, error) {
	if err := validateAppRequest(r); err != nil {
		return nil, err
	}
	body, err := encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if err := writeName(enc, "kind"); err != nil {
			return err
		}
		if err := writeString(enc, r.Kind); err != nil {
			return err
		}
		switch r.Kind {
		case AppKindFind:
			if r.HasQuery || r.QueryTerms != nil {
				if err := writeName(enc, "query"); err != nil {
					return err
				}
				if r.QueryTerms != nil {
					if err := MarshalJSONTo(enc, r.QueryTerms); err != nil {
						return err
					}
				} else if err := writeString(enc, r.Query); err != nil {
					return err
				}
			}
		case AppKindList:
			if err := writeName(enc, "reference"); err != nil {
				return err
			}
			if err := writeString(enc, r.Reference); err != nil {
				return err
			}
			if r.Scope != "" {
				if err := writeName(enc, "scope"); err != nil {
					return err
				}
				if err := writeString(enc, r.Scope); err != nil {
					return err
				}
			}
			if r.HasFilter {
				if err := writeName(enc, "app"); err != nil {
					return err
				}
				if err := writeString(enc, r.FilterApp); err != nil {
					return err
				}
			}
		case AppKindOpen, AppKindClaim, AppKindHandoff, AppKindClose, AppKindKill:
			if err := writeName(enc, "reference"); err != nil {
				return err
			}
			if err := writeString(enc, r.Reference); err != nil {
				return err
			}
			if err := writeName(enc, "target"); err != nil {
				return err
			}
			if err := encodeAppTarget(enc, r.Target); err != nil {
				return err
			}
			if err := encodeAppOptions(enc, r); err != nil {
				return err
			}
		}
		return enc.WriteToken(jsontext.EndObject)
	})
	if len(body) > maxAppBodyBytes {
		return nil, errors.New("app request exceeds the body limit")
	}
	return body, err
}

// encodeAppTarget writes the single admitted selector object.
func encodeAppTarget(enc *jsontext.Encoder, target *AppTarget) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if target.UseTask {
		if err := writeName(enc, "task_id"); err != nil {
			return err
		}
		if err := writeInt(enc, target.TaskID); err != nil {
			return err
		}
	} else {
		if err := writeName(enc, "app"); err != nil {
			return err
		}
		if err := writeString(enc, target.App); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// encodeAppOptions writes the explicit boolean options of one branch.
func encodeAppOptions(enc *jsontext.Encoder, r *AppRequest) error {
	option := func(name string, value bool) error {
		if !value {
			return nil
		}
		if err := writeName(enc, name); err != nil {
			return err
		}
		return writeBool(enc, true)
	}
	if r.Kind == AppKindHandoff && r.RestoreForeground {
		return option("restore_foreground", true)
	}
	if r.Kind == AppKindClose {
		return option("allow_borrowed", r.AllowBorrowed)
	}
	if r.Kind == AppKindKill {
		return option("allow_stop_playback", r.AllowStopPlayback)
	}
	return nil
}

// Encode writes the canonical notify(title, message) body.
func (r *NotifyRequest) Encode() ([]byte, error) {
	if strings.TrimSpace(r.Title) == "" {
		return nil, errors.New("notify requires non-blank title")
	}
	if utf8.RuneCountInString(r.Title) > MaxNotifyTitleRunes {
		return nil, errors.New("notify title exceeds length limit")
	}
	if strings.TrimSpace(r.Message) == "" {
		return nil, errors.New("notify requires non-blank message")
	}
	if utf8.RuneCountInString(r.Message) > MaxTextRunes {
		return nil, errors.New("notify message exceeds length limit")
	}
	return encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if err := writeName(enc, "title"); err != nil {
			return err
		}
		if err := writeString(enc, r.Title); err != nil {
			return err
		}
		if err := writeName(enc, "message"); err != nil {
			return err
		}
		if err := writeString(enc, r.Message); err != nil {
			return err
		}
		return enc.WriteToken(jsontext.EndObject)
	})
}

// Encode writes the canonical shell(reference, command, root, timeout_s) body.
func (r *ShellRequest) Encode() ([]byte, error) {
	if r.Reference == "" || r.Command == "" {
		return nil, errors.New("shell requires reference and command")
	}
	if _, apiErr := r.EffectiveTimeoutSeconds(); apiErr != nil {
		return nil, apiErr
	}
	return encodeRequest(func(enc *jsontext.Encoder) error {
		if err := enc.WriteToken(jsontext.BeginObject); err != nil {
			return err
		}
		if err := writeName(enc, "reference"); err != nil {
			return err
		}
		if err := writeString(enc, r.Reference); err != nil {
			return err
		}
		if err := writeName(enc, "command"); err != nil {
			return err
		}
		if err := writeString(enc, r.Command); err != nil {
			return err
		}
		if err := writeName(enc, "root"); err != nil {
			return err
		}
		if err := writeBool(enc, r.Root); err != nil {
			return err
		}
		if r.HasTimeoutSeconds {
			if err := writeName(enc, "timeout_s"); err != nil {
				return err
			}
			if err := writeInt(enc, r.TimeoutSeconds); err != nil {
				return err
			}
		}
		return enc.WriteToken(jsontext.EndObject)
	})
}
