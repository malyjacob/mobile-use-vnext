package protocol

import (
	"encoding/json/jsontext"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	QueryMatchContains = "contains"
	QueryMatchExact    = "exact"
	QueryMatchRegex    = "regex"

	QueryRefLimit          = 20
	InspectionBlockLimit   = 5
	InspectionContextRunes = 48
)

// QueryTarget filters a single compact node. This shape is independent of
// action targets and conveys no authority to operate on a match.
type QueryTarget struct {
	Text   string `json:"text,omitzero"`
	Role   Role   `json:"role,omitzero"`
	Action Action `json:"action,omitzero"`
	Match  string `json:"match,omitzero"`
}

// QueryState compares properties of an already identified node. A nil
// pointer omits the requirement; false and the empty string are requirements.
type QueryState struct {
	Checked  *bool   `json:"checked,omitzero"`
	Selected *bool   `json:"selected,omitzero"`
	Enabled  *bool   `json:"enabled,omitzero"`
	Focused  *bool   `json:"focused,omitzero"`
	Value    *string `json:"value,omitzero"`
}

// ValidateQuery admits shared selectors and returns the compiled pattern for
// a regex query. The matcher can reuse it across all frames of one wait.
func ValidateQuery(target *QueryTarget, state *QueryState) (*regexp.Regexp, *APIError) {
	if target == nil {
		if state != nil {
			return nil, Invalid("state 需要 target")
		}
		return nil, nil
	}
	if target.Text == "" && target.Role == "" && target.Action == "" {
		return nil, Invalid("target 至少需要 text、role 或 action 之一")
	}
	if target.Role != "" && (target.Role == RoleRoot || !target.Role.Valid()) {
		return nil, Invalid("target.role 无效")
	}
	if target.Action != "" && !target.Action.Valid() {
		return nil, Invalid("target.action 无效")
	}
	if target.Text != "" {
		if !utf8.ValidString(target.Text) || strings.TrimSpace(target.Text) == "" {
			return nil, Invalid("target.text 必须是非空白字符串")
		}
		if utf8.RuneCountInString(target.Text) > MaxQueryRunes {
			return nil, Invalid("target.text 超过长度上限").WithDetail("limit", MaxQueryRunes)
		}
	} else if target.Match != "" {
		return nil, Invalid("target.match 需要 target.text")
	}
	if state != nil {
		if *state == (QueryState{}) {
			return nil, Invalid("state 不能为空对象")
		}
		if state.Value != nil && (!utf8.ValidString(*state.Value) || utf8.RuneCountInString(*state.Value) > MaxQueryRunes) {
			return nil, Invalid("state.value 无效或超过长度上限").WithDetail("limit", MaxQueryRunes)
		}
	}
	switch target.Match {
	case "", QueryMatchContains, QueryMatchExact:
		return nil, nil
	case QueryMatchRegex:
		return CompileWaitQuery("target.text", target.Text)
	default:
		return nil, Invalid("target.match 必须是 contains、exact 或 regex").WithDetail("field", "target.match")
	}
}

// Validate checks historical lookup and compact query alternatives before
// reading an observation. Ref always addresses the full public tree.
func (r *InspectRequest) Validate() *APIError {
	if err := r.ValidateOptions(); err != nil {
		return err
	}
	_, err := ValidateQuery(r.Target, r.State)
	return err
}

// ValidateOptions checks the tool envelope. The engine separately compiles
// and validates target/state together for reuse throughout the call.
func (r *InspectRequest) ValidateOptions() *APIError {
	if r == nil || checkReference(r.Reference) != nil || r.Reference[0] != 'O' || !utf8.ValidString(r.Reference) {
		return Invalid("inspect 需要 O 编号")
	}
	if r.Ref != "" {
		if r.Target != nil {
			return Invalid("ref 与 target 不能同时出现")
		}
		if len(r.Ref) > MaxReferenceLen || !ValidPublicRef(r.Ref) {
			return Invalid("ref 必须是合法节点编号").WithDetail("limit", MaxReferenceLen)
		}
	}
	return nil
}

// EffectiveUntil applies the existence default only to a target wait.
func (r *WaitForRequest) EffectiveUntil() string {
	if r.Target != nil && r.Until == "" {
		return WaitTriggerExists
	}
	return r.Until
}

// Validate checks wait parameters without accessing device or session state.
func (r *WaitForRequest) Validate() *APIError {
	if err := r.ValidateOptions(); err != nil {
		return err
	}
	_, err := ValidateQuery(r.Target, r.State)
	return err
}

// ValidateOptions checks the tool envelope. The engine separately compiles
// and validates target/state together for reuse throughout the call.
func (r *WaitForRequest) ValidateOptions() *APIError {
	if r == nil || !utf8.ValidString(r.Reference) {
		return Invalid("wait_for 需要 reference")
	}
	if err := checkReference(r.Reference); err != nil {
		return err
	}
	return validateWaitOptions(r.Target, r.Until, r.TimeoutSeconds, r.Stable)
}

// EffectiveTimeoutSeconds applies the act-only default to an omitted timeout.
func (o *ActWaitOptions) EffectiveTimeoutSeconds() int {
	if o.TimeoutSeconds == nil {
		return DefaultActWaitTimeoutSeconds
	}
	return *o.TimeoutSeconds
}

// ValidateOptions checks the post-action wait before the engine compiles its query.
func (o *ActWaitOptions) ValidateOptions() *APIError {
	if o == nil {
		return Invalid("wait_for 需要对象")
	}
	return validateWaitOptions(o.Target, o.Until, o.EffectiveTimeoutSeconds(), o.Stable)
}

// Validate includes query validation for wire and typed callers.
func (o *ActWaitOptions) Validate() *APIError {
	if err := o.ValidateOptions(); err != nil {
		return err
	}
	_, err := ValidateQuery(o.Target, o.State)
	return err
}

func validateWaitOptions(target *QueryTarget, until string, timeoutSeconds int, stable bool) *APIError {
	if timeoutSeconds < MinWaitTimeoutSeconds || timeoutSeconds > MaxWaitTimeoutSeconds {
		return Invalid("timeout_s 超出允许范围").WithDetail("limit_s", MaxWaitTimeoutSeconds)
	}
	if stable && timeoutSeconds < MinStableWaitTimeoutSeconds {
		return Invalid("stable=true 时 timeout_s 不能小于 2 秒").WithDetail("limit_s", MinStableWaitTimeoutSeconds)
	}
	switch until {
	case "":
	case WaitTriggerExists, WaitTriggerAbsent, WaitTriggerUnique:
		if target == nil {
			return Invalid("until 需要 target")
		}
	default:
		return Invalid("until 必须是 exists、absent 或 unique")
	}
	return nil
}

// member rejects null and records presence even for a zero value. Decode
// each nested object strictly so unknown selectors cannot widen a request.
func decodeQuery(targetRaw, stateRaw jsontext.Value) (*QueryTarget, *QueryState, *APIError) {
	var target *QueryTarget
	var state *QueryState
	if len(targetRaw) > 0 {
		var w struct {
			Text   member[string] `json:"text"`
			Role   member[Role]   `json:"role"`
			Action member[Action] `json:"action"`
			Match  member[string] `json:"match"`
		}
		if err := Decode(targetRaw, &w); err != nil {
			return nil, nil, invalidDecode(err)
		}
		if w.Text.Present && w.Text.Value == "" || w.Role.Present && w.Role.Value == "" ||
			w.Action.Present && w.Action.Value == "" || w.Match.Present && w.Match.Value == "" {
			return nil, nil, Invalid("target 字段不接受空字符串")
		}
		target = &QueryTarget{Text: w.Text.Value, Role: w.Role.Value, Action: w.Action.Value, Match: w.Match.Value}
	}
	if len(stateRaw) > 0 {
		var w struct {
			Checked  member[bool]   `json:"checked"`
			Selected member[bool]   `json:"selected"`
			Enabled  member[bool]   `json:"enabled"`
			Focused  member[bool]   `json:"focused"`
			Value    member[string] `json:"value"`
		}
		if err := Decode(stateRaw, &w); err != nil {
			return nil, nil, invalidDecode(err)
		}
		state = &QueryState{Checked: w.Checked.pointer(), Selected: w.Selected.pointer(), Enabled: w.Enabled.pointer(), Focused: w.Focused.pointer(), Value: w.Value.pointer()}
	}
	return target, state, nil
}

// DecodeInspect admits only the tree, ref, and target request forms.
func DecodeInspect(body []byte) (*InspectRequest, *APIError) {
	return decodeArguments("inspect", body, decodeInspect)
}

func decodeInspect(body []byte) (*InspectRequest, *APIError) {
	var w struct {
		Reference member[string] `json:"reference"`
		Ref       member[string] `json:"ref"`
		Target    jsontext.Value `json:"target"`
		State     jsontext.Value `json:"state"`
	}
	if err := Decode(body, &w); err != nil {
		return nil, invalidDecode(err)
	}
	if w.Ref.Present && w.Ref.Value == "" {
		return nil, Invalid("ref 不能为空")
	}
	target, state, err := decodeQuery(w.Target, w.State)
	if err != nil {
		return nil, err
	}
	r := &InspectRequest{Reference: w.Reference.Value, Ref: w.Ref.Value, Target: target, State: state}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return r, nil
}

// rawWaitOptions is the exact closed object accepted by act.wait_for. The
// standalone request adds reference and image and requires timeout_s.
type rawWaitOptions struct {
	Target         jsontext.Value `json:"target"`
	State          jsontext.Value `json:"state"`
	Until          member[string] `json:"until"`
	TimeoutSeconds member[int]    `json:"timeout_s"`
	Stable         member[bool]   `json:"stable"`
	Full           member[bool]   `json:"full"`
}

func (w *rawWaitOptions) options() (*ActWaitOptions, *APIError) {
	if w.Until.Present && w.Until.Value == "" {
		return nil, Invalid("until 不能为空")
	}
	target, state, err := decodeQuery(w.Target, w.State)
	if err != nil {
		return nil, err
	}
	return &ActWaitOptions{Target: target, State: state, Until: w.Until.Value,
		TimeoutSeconds: w.TimeoutSeconds.pointer(), Stable: w.Stable.Value, Full: w.Full.Value}, nil
}

// DecodeWaitFor admits a target wait, a stability-only wait or a timed wait.
func DecodeWaitFor(body []byte) (*WaitForRequest, *APIError) {
	return decodeArguments("wait_for", body, decodeWaitFor)
}

func decodeWaitFor(body []byte) (*WaitForRequest, *APIError) {
	var w struct {
		rawWaitOptions
		Reference member[string] `json:"reference"`
		Image     member[bool]   `json:"image"`
	}
	if err := Decode(body, &w); err != nil {
		return nil, invalidDecode(err)
	}
	if !w.TimeoutSeconds.Present {
		return nil, Invalid("wait_for 需要 timeout_s 参数")
	}
	options, err := w.options()
	if err != nil {
		return nil, err
	}
	r := &WaitForRequest{Reference: w.Reference.Value, Target: options.Target, State: options.State, Until: options.Until,
		TimeoutSeconds: w.TimeoutSeconds.Value, Stable: options.Stable, Full: options.Full, Image: w.Image.Value}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return r, nil
}
