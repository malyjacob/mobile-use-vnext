package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// Recovery action values. Exactly one action names the caller's first step.
const (
	RecoveryActionRetry  = "retry"
	RecoveryActionRevise = "revise"
	RecoveryActionCheck  = "check"
	RecoveryActionUser   = "user"
	RecoveryActionStop   = "stop"
)

// InputState values describe the independent status(O) top-level input_state
// fact. They do not belong to Recovery.
const (
	InputStateEffective = "effective"
	InputStateExpired   = "expired"
	InputStateRevoked   = "revoked"
	InputStateClaimed   = "claimed"
	InputStateRetired   = "retired"
)

// MaxRecoveryMessageBytes bounds the controlled single-line ASCII message on
// Recovery objects.
const MaxRecoveryMessageBytes = 192

// Recovery is the single "what to do next" projection of one tool result. It
// never changes the action outcome, the observation status, the session state
// or the cleanup facts.
type Recovery struct {
	Action  string
	Call    *RecoveryCall
	Message string
}

// RecoveryCall names one closed read-only/information tool invocation attached
// to a check recovery.
type RecoveryCall struct {
	Tool      string
	Arguments RecoveryCallArgs
}

// RecoveryCallArgs holds the canonical closed subset of arguments allowed in a
// RecoveryCall.
type RecoveryCallArgs struct {
	Kind      string
	Reference string
	Scope     string
	WaitMS    *int
}

func validReferenceTail(s string) bool {
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// ValidOperationReference reports whether ref is a concrete P-prefixed
// operation ID (length 2..MaxReferenceLen, remaining bytes [a-zA-Z0-9_-]).
func ValidOperationReference(ref string) bool {
	return len(ref) >= 2 && len(ref) <= MaxReferenceLen && ref[0] == 'P' && validReferenceTail(ref)
}

// ValidObservationReference reports whether ref is a concrete O-prefixed
// observation ID (length 2..MaxReferenceLen, remaining bytes [a-zA-Z0-9_-]).
func ValidObservationReference(ref string) bool {
	return len(ref) >= 2 && len(ref) <= MaxReferenceLen && ref[0] == 'O' && validReferenceTail(ref)
}

// ValidReferenceID reports whether ref is a concrete P- or O-prefixed ID.
func ValidReferenceID(ref string) bool {
	return ValidOperationReference(ref) || ValidObservationReference(ref)
}

// ValidRecoveryMessage reports whether msg is a non-empty single-line printable
// ASCII string (0x20..0x7e) of at most MaxRecoveryMessageBytes bytes without
// leading or trailing spaces.
func ValidRecoveryMessage(msg string) bool {
	if len(msg) == 0 || len(msg) > MaxRecoveryMessageBytes {
		return false
	}
	if msg[0] == ' ' || msg[len(msg)-1] == ' ' {
		return false
	}
	for i := 0; i < len(msg); i++ {
		c := msg[i]
		if c < 0x20 || c > 0x7e {
			return false
		}
	}
	return true
}

// ValidRecoveryCall reports whether c belongs to the closed RecoveryCall subset.
func ValidRecoveryCall(c *RecoveryCall) bool {
	if c == nil {
		return false
	}
	a := c.Arguments
	switch c.Tool {
	case "status":
		if a.Kind != "" || a.Scope != "" {
			return false
		}
		if a.Reference == "" {
			return a.WaitMS == nil || *a.WaitMS == RecommendedSelfStatusWaitMS
		}
		if !ValidOperationReference(a.Reference) {
			return false
		}
		return a.WaitMS == nil || *a.WaitMS == RecommendedOpStatusWaitMS
	case "observe":
		return a.Kind == "" && a.Scope == "" && a.WaitMS == nil && ValidOperationReference(a.Reference)
	case "snap":
		return a.Kind == "" && a.Scope == "" && a.WaitMS == nil && ValidReferenceID(a.Reference)
	case "app":
		if a.WaitMS != nil {
			return false
		}
		switch a.Kind {
		case AppKindFind:
			return a.Reference == "" && a.Scope == ""
		case AppKindList:
			return ValidOperationReference(a.Reference) && (a.Scope == AppScopeSession || a.Scope == AppScopePrimary)
		default:
			return false
		}
	default:
		return false
	}
}

// ValidRecovery reports whether r satisfies the closed Recovery schema and
// cross-field constraints.
func ValidRecovery(r *Recovery) bool {
	if r == nil {
		return false
	}
	switch r.Action {
	case RecoveryActionRetry:
		return r.Call == nil && r.Message == ""
	case RecoveryActionRevise:
		return r.Call == nil && ValidRecoveryMessage(r.Message)
	case RecoveryActionCheck:
		if r.Call == nil {
			return ValidRecoveryMessage(r.Message)
		}
		if !ValidRecoveryCall(r.Call) {
			return false
		}
		return r.Message == "" || ValidRecoveryMessage(r.Message)
	case RecoveryActionUser:
		return r.Call == nil && ValidRecoveryMessage(r.Message)
	case RecoveryActionStop:
		return r.Call == nil && (r.Message == "" || ValidRecoveryMessage(r.Message))
	default:
		return false
	}
}

// RecoveryRetry builds a retry recovery without call or message.
func RecoveryRetry() *Recovery {
	return &Recovery{Action: RecoveryActionRetry}
}

// RecoveryRevise builds a revise recovery carrying msg.
func RecoveryRevise(msg string) *Recovery {
	return &Recovery{Action: RecoveryActionRevise, Message: msg}
}

// RecoveryCheckMessage builds a message-only check recovery.
func RecoveryCheckMessage(msg string) *Recovery {
	return &Recovery{Action: RecoveryActionCheck, Message: msg}
}

// RecoveryCheckCall builds a check recovery carrying call and optional msg.
func RecoveryCheckCall(call *RecoveryCall, msg string) *Recovery {
	return &Recovery{Action: RecoveryActionCheck, Call: cloneRecoveryCall(call), Message: msg}
}

// RecoveryUser builds a user recovery carrying msg.
func RecoveryUser(msg string) *Recovery {
	return &Recovery{Action: RecoveryActionUser, Message: msg}
}

// RecoveryStop builds a stop recovery carrying an optional msg.
func RecoveryStop(msg string) *Recovery {
	return &Recovery{Action: RecoveryActionStop, Message: msg}
}

// RecoveryCallStatusSelf builds status({}).
func RecoveryCallStatusSelf() *RecoveryCall {
	return &RecoveryCall{Tool: "status"}
}

// RecoveryCallStatusWait builds status({"wait_ms":3000}).
func RecoveryCallStatusWait() *RecoveryCall {
	w := RecommendedSelfStatusWaitMS
	return &RecoveryCall{Tool: "status", Arguments: RecoveryCallArgs{WaitMS: &w}}
}

// RecoveryCallStatusOp builds status({"reference":opID}).
func RecoveryCallStatusOp(opID string) *RecoveryCall {
	return &RecoveryCall{Tool: "status", Arguments: RecoveryCallArgs{Reference: opID}}
}

// RecoveryCallStatusOpWait builds status({"reference":opID,"wait_ms":5000}).
func RecoveryCallStatusOpWait(opID string) *RecoveryCall {
	w := RecommendedOpStatusWaitMS
	return &RecoveryCall{Tool: "status", Arguments: RecoveryCallArgs{Reference: opID, WaitMS: &w}}
}

// RecoveryCallObserve builds observe({"reference":opID}).
func RecoveryCallObserve(opID string) *RecoveryCall {
	return &RecoveryCall{Tool: "observe", Arguments: RecoveryCallArgs{Reference: opID}}
}

// RecoveryCallSnap builds snap({"reference":ref}).
func RecoveryCallSnap(ref string) *RecoveryCall {
	return &RecoveryCall{Tool: "snap", Arguments: RecoveryCallArgs{Reference: ref}}
}

// RecoveryCallAppList builds app({"kind":"list","reference":opID,"scope":scope}).
func RecoveryCallAppList(opID, scope string) *RecoveryCall {
	return &RecoveryCall{Tool: "app", Arguments: RecoveryCallArgs{Kind: AppKindList, Reference: opID, Scope: scope}}
}

// RecoveryCallAppFind builds app({"kind":"find"}).
func RecoveryCallAppFind() *RecoveryCall {
	return &RecoveryCall{Tool: "app", Arguments: RecoveryCallArgs{Kind: AppKindFind}}
}

func cloneRecoveryCall(c *RecoveryCall) *RecoveryCall {
	if c == nil {
		return nil
	}
	cp := *c
	if c.Arguments.WaitMS != nil {
		w := *c.Arguments.WaitMS
		cp.Arguments.WaitMS = &w
	}
	return &cp
}

// CloneRecovery returns an independent deep copy of r.
func CloneRecovery(r *Recovery) *Recovery {
	if r == nil {
		return nil
	}
	return &Recovery{
		Action:  r.Action,
		Call:    cloneRecoveryCall(r.Call),
		Message: r.Message,
	}
}

// parseExactDecimalInt parses a strict JSON base-10 integer literal (0,
// [1-9][0-9]*, or -[1-9][0-9]*). It rejects floats, exponents, leading zeros,
// -0, + signs, strings, booleans and null.
func parseExactDecimalInt(raw []byte) (int, error) {
	b := bytes.TrimSpace(raw)
	if len(b) == 0 {
		return 0, errors.New("integer literal is empty")
	}
	start := 0
	if b[0] == '-' {
		start = 1
		if len(b) == 1 || b[1] == '0' {
			return 0, errors.New("invalid decimal integer literal")
		}
	} else if b[0] == '0' {
		if len(b) != 1 {
			return 0, errors.New("invalid decimal integer literal")
		}
		return 0, nil
	}
	for i := start; i < len(b); i++ {
		if b[i] < '0' || b[i] > '9' {
			return 0, errors.New("invalid decimal integer literal")
		}
	}
	n, err := strconv.Atoi(string(b))
	if err != nil {
		return 0, errors.New("integer literal out of range")
	}
	return n, nil
}

// readStrictObjectMember loops over one JSON object in dec, rejecting
// non-objects, duplicate keys (before constructing any target value), and
// unexpected tokens. fn is called for each member with its exact name and raw
// value.
func readStrictObjectMembers(dec *jsontext.Decoder, what string, fn func(key string, dec *jsontext.Decoder) error) error {
	tok, err := dec.ReadToken()
	if err != nil {
		return fmt.Errorf("%s must be a JSON object: %w", what, err)
	}
	if tok.Kind() != '{' {
		return fmt.Errorf("%s must be a JSON object", what)
	}
	seen := make(map[string]struct{}, 4)
	for dec.PeekKind() != '}' {
		if dec.PeekKind() == 0 {
			return fmt.Errorf("unexpected EOF inside %s", what)
		}
		keyTok, err := dec.ReadToken()
		if err != nil {
			return fmt.Errorf("invalid key in %s: %w", what, err)
		}
		if keyTok.Kind() != '"' {
			return fmt.Errorf("object key in %s must be a string", what)
		}
		key := keyTok.String()
		if _, dup := seen[key]; dup {
			return fmt.Errorf("duplicate member %q in %s", key, what)
		}
		seen[key] = struct{}{}
		if err := fn(key, dec); err != nil {
			return err
		}
	}
	if _, err := dec.ReadToken(); err != nil {
		return fmt.Errorf("invalid end of %s: %w", what, err)
	}
	return nil
}

func readNonNullStringToken(dec *jsontext.Decoder, what string) (string, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return "", fmt.Errorf("invalid %s: %w", what, err)
	}
	if tok.Kind() != '"' {
		return "", fmt.Errorf("%s must be a string", what)
	}
	return tok.String(), nil
}

func readNonEmptyStringToken(dec *jsontext.Decoder, what string) (string, error) {
	v, err := readNonNullStringToken(dec, what)
	if err != nil {
		return "", err
	}
	if v == "" {
		return "", fmt.Errorf("%s must not be empty", what)
	}
	return v, nil
}

// MarshalRecoveryCallArgs encodes args in canonical key order (kind, reference,
// scope, wait_ms), omitting absent fields, as compact single-line JSON.
func MarshalRecoveryCallArgs(args RecoveryCallArgs) ([]byte, error) {
	return encodeRequest(func(enc *jsontext.Encoder) error {
		return args.MarshalJSONTo(enc)
	})
}

// DecodeRecoveryCallArgs strictly decodes one canonical RecoveryCallArgs JSON
// object. It rejects duplicate keys, unknown keys, case variants, explicit
// null, non-decimal-integer wait_ms, and trailing JSON values.
func DecodeRecoveryCallArgs(raw []byte) (RecoveryCallArgs, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	var args RecoveryCallArgs
	if err := args.UnmarshalJSONFrom(dec); err != nil {
		return RecoveryCallArgs{}, err
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return RecoveryCallArgs{}, errors.New("trailing data after recovery call arguments")
	}
	return args, nil
}

// MarshalJSONTo writes RecoveryCallArgs in canonical key order: kind,
// reference, scope, wait_ms (skipping absent members).
func (a RecoveryCallArgs) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, field := range []struct{ name, value string }{
		{"kind", a.Kind},
		{"reference", a.Reference},
		{"scope", a.Scope},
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
	if a.WaitMS != nil {
		if err := writeName(enc, "wait_ms"); err != nil {
			return err
		}
		if err := writeInt(enc, *a.WaitMS); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// UnmarshalJSONFrom strictly decodes RecoveryCallArgs from dec.
func (a *RecoveryCallArgs) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var parsed RecoveryCallArgs
	err := readStrictObjectMembers(dec, "recovery.call.arguments", func(key string, d *jsontext.Decoder) error {
		switch key {
		case "kind":
			v, err := readNonEmptyStringToken(d, "recovery.call.arguments.kind")
			if err != nil {
				return err
			}
			parsed.Kind = v
		case "reference":
			v, err := readNonEmptyStringToken(d, "recovery.call.arguments.reference")
			if err != nil {
				return err
			}
			parsed.Reference = v
		case "scope":
			v, err := readNonEmptyStringToken(d, "recovery.call.arguments.scope")
			if err != nil {
				return err
			}
			parsed.Scope = v
		case "wait_ms":
			raw, err := d.ReadValue()
			if err != nil {
				return fmt.Errorf("invalid recovery.call.arguments.wait_ms: %w", err)
			}
			n, err := parseExactDecimalInt(raw)
			if err != nil {
				return fmt.Errorf("recovery.call.arguments.wait_ms must be a decimal integer: %w", err)
			}
			parsed.WaitMS = &n
		default:
			return fmt.Errorf("unknown member %q in recovery.call.arguments", key)
		}
		return nil
	})
	if err != nil {
		return err
	}
	*a = parsed
	return nil
}

// MarshalJSONTo writes RecoveryCall in fixed member order (tool, arguments)
// after validating it against ValidRecoveryCall.
func (c *RecoveryCall) MarshalJSONTo(enc *jsontext.Encoder) error {
	if c == nil {
		return writeNull(enc)
	}
	if !ValidRecoveryCall(c) {
		return errors.New("invalid recovery call")
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "tool"); err != nil {
		return err
	}
	if err := writeString(enc, c.Tool); err != nil {
		return err
	}
	if err := writeName(enc, "arguments"); err != nil {
		return err
	}
	if err := c.Arguments.MarshalJSONTo(enc); err != nil {
		return err
	}
	return enc.WriteToken(jsontext.EndObject)
}

// UnmarshalJSONFrom strictly decodes RecoveryCall from dec and validates it.
func (c *RecoveryCall) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var parsed RecoveryCall
	var hasTool, hasArgs bool
	err := readStrictObjectMembers(dec, "recovery.call", func(key string, d *jsontext.Decoder) error {
		switch key {
		case "tool":
			v, err := readNonNullStringToken(d, "recovery.call.tool")
			if err != nil {
				return err
			}
			parsed.Tool = v
			hasTool = true
		case "arguments":
			if err := parsed.Arguments.UnmarshalJSONFrom(d); err != nil {
				return err
			}
			hasArgs = true
		default:
			return fmt.Errorf("unknown member %q in recovery.call", key)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !hasTool || !hasArgs {
		return errors.New("recovery.call requires both tool and arguments")
	}
	if !ValidRecoveryCall(&parsed) {
		return errors.New("invalid recovery call")
	}
	*c = parsed
	return nil
}

// MarshalJSONTo writes Recovery in fixed member order (action, call, message)
// after validating it against ValidRecovery.
func (r *Recovery) MarshalJSONTo(enc *jsontext.Encoder) error {
	if r == nil {
		return writeNull(enc)
	}
	if !ValidRecovery(r) {
		return errors.New("invalid recovery object")
	}
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	if err := writeName(enc, "action"); err != nil {
		return err
	}
	if err := writeString(enc, r.Action); err != nil {
		return err
	}
	if r.Call != nil {
		if err := writeName(enc, "call"); err != nil {
			return err
		}
		if err := r.Call.MarshalJSONTo(enc); err != nil {
			return err
		}
	}
	if r.Message != "" {
		if err := writeName(enc, "message"); err != nil {
			return err
		}
		if err := writeString(enc, r.Message); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// UnmarshalJSONFrom strictly decodes Recovery from dec and validates it.
func (r *Recovery) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var parsed Recovery
	var hasAction bool
	err := readStrictObjectMembers(dec, "recovery", func(key string, d *jsontext.Decoder) error {
		switch key {
		case "action":
			v, err := readNonNullStringToken(d, "recovery.action")
			if err != nil {
				return err
			}
			parsed.Action = v
			hasAction = true
		case "call":
			var call RecoveryCall
			if err := call.UnmarshalJSONFrom(d); err != nil {
				return err
			}
			parsed.Call = &call
		case "message":
			v, err := readNonEmptyStringToken(d, "recovery.message")
			if err != nil {
				return err
			}
			parsed.Message = v
		default:
			return fmt.Errorf("unknown member %q in recovery", key)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !hasAction {
		return errors.New("recovery requires action")
	}
	if !ValidRecovery(&parsed) {
		return errors.New("invalid recovery object")
	}
	*r = parsed
	return nil
}
