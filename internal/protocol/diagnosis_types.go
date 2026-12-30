package protocol

// DiagnosisView carries common fields and exactly one applicable typed payload.
// The wire format flattens the selected payload into the report.
type DiagnosisView struct {
	Summary           string              `json:"summary"`
	Issues            []DiagnosisIssue    `json:"issues"`
	HistoricalIssues  []DiagnosisIssue    `json:"historical_issues,omitzero"`
	Schedule          []DiagnosisSchedule `json:"schedule,omitzero"`
	ErrorCounts       map[string]uint64   `json:"error_counts,omitempty"`
	TimingMS          map[string]int64    `json:"timing_ms,omitempty"`
	Timeline          []DiagnosisEvent    `json:"timeline,omitzero"`
	Coverage          string              `json:"coverage"`
	Truncated         bool                `json:"truncated"`
	Operation         string              `json:"operation,omitzero"`
	Outcome           string              `json:"outcome,omitzero"`
	EventsLimited     bool                `json:"events_limited,omitzero"`
	ArithmeticLimited bool                `json:"arithmetic_limited,omitzero"`
	Session           *DiagnosisSession   `json:"session,omitzero"`
	Cleanup           *DiagnosisCleanup   `json:"cleanup,omitzero"`
	Stages            []DiagnosisMetric   `json:"stages,omitzero"`
	Window            *DiagnosisWindow    `json:"-"`
	Record            *DiagnosisRecord    `json:"-"`
}

type DiagnosisIssue struct {
	Phase string `json:"phase"`
	Code  string `json:"code"`
}

type DiagnosisEvent struct {
	Seq               uint64   `json:"seq,omitzero"`
	At                string   `json:"at"`
	OperationID       string   `json:"operation_id,omitzero"`
	Tool              string   `json:"tool,omitzero"`
	Action            string   `json:"action,omitzero"`
	Phase             string   `json:"phase,omitzero"`
	Code              string   `json:"code,omitzero"`
	Outcome           string   `json:"outcome,omitzero"`
	Error             string   `json:"error,omitzero"`
	WaitTrigger       string   `json:"wait_trigger,omitzero"`
	Condition         string   `json:"condition,omitzero"`
	WarningCodes      []string `json:"warning_codes,omitzero"`
	ObservationStatus string   `json:"observation_status,omitzero"`
	Retained          *bool    `json:"retained,omitzero"`
}

type DiagnosisSession struct {
	Origin    string  `json:"origin"`
	State     string  `json:"state"`
	Mode      string  `json:"mode"`
	ElapsedMS *uint64 `json:"elapsed_ms,omitzero"`
	Reason    string  `json:"reason,omitzero"`
	Started   string  `json:"started,omitzero"`
	Ended     string  `json:"ended,omitzero"`
}

type DiagnosisCleanup struct {
	State   string `json:"state"`
	Exec    string `json:"exec,omitzero"`
	Tasks   string `json:"tasks,omitzero"`
	Recents string `json:"recents,omitzero"`
	Display string `json:"display,omitzero"`
}

type DiagnosisWindow struct {
	Stats         DiagnosisStats            `json:"stats"`
	Operations    DiagnosisOperations       `json:"operations"`
	Retention     *DiagnosisRetention       `json:"retention,omitzero"`
	Tools         map[string]uint64         `json:"tools"`
	Actions       map[string]uint64         `json:"actions,omitempty"`
	AppActions    map[string]uint64         `json:"app_actions,omitempty"`
	WarningCounts map[string]uint64         `json:"warning_counts,omitempty"`
	Wait          *DiagnosisWaitCounts      `json:"wait,omitzero"`
	WaitBreakdown *DiagnosisBreakdown       `json:"wait_breakdown,omitzero"`
	WaitMS        *DiagnosisWaitMS          `json:"wait_ms,omitzero"`
	Observation   DiagnosisPublished        `json:"observation"`
	Quality       *DiagnosisQualityCounts   `json:"quality,omitzero"`
	QualityStop   map[string]uint64         `json:"quality_stop,omitempty"`
	Tree          *DiagnosisTreeCounts      `json:"tree,omitzero"`
	Visual        *DiagnosisVisualCounts    `json:"visual,omitzero"`
	Nodes         *DiagnosisNodes           `json:"nodes,omitzero"`
	Identity      *DiagnosisIdentityCounts  `json:"identity,omitzero"`
	Scroll        *DiagnosisScrollCounts    `json:"scroll,omitzero"`
	Text          *DiagnosisTextCounts      `json:"text,omitzero"`
	AutoRecovery  *DiagnosisRecoveryCounts  `json:"auto_recovery,omitzero"`
	Watch         *DiagnosisWatchCounts     `json:"watch,omitzero"`
	Queue         *DiagnosisQueue           `json:"queue,omitzero"`
	Cache         *DiagnosisCache           `json:"cache,omitzero"`
	PerformanceMS *DiagnosisMetric          `json:"performance_ms,omitzero"`
	Performance   []DiagnosisMetric         `json:"performance,omitzero"`
	Slowest       []DiagnosisSlow           `json:"slowest,omitzero"`
	Events        []DiagnosisRepresentative `json:"events,omitzero"`
}

type DiagnosisStats struct {
	Coverage string `json:"coverage"`
}

type DiagnosisOperations struct {
	Total     uint64 `json:"total"`
	Retained  uint64 `json:"retained"`
	Finished  uint64 `json:"finished"`
	Running   uint64 `json:"running"`
	Errors    uint64 `json:"errors"`
	Uncertain uint64 `json:"uncertain"`
	Partial   uint64 `json:"partial"`
}

type DiagnosisRetention struct {
	OperationsEvicted    *uint64 `json:"operations_evicted,omitzero"`
	ObservationsRetained uint64  `json:"observations_retained"`
}

type DiagnosisWaitCounts struct {
	Total              uint64 `json:"total"`
	Timeout            uint64 `json:"timeout"`
	TimeoutMet         uint64 `json:"timeout_met"`
	TimeoutUnmet       uint64 `json:"timeout_unmet"`
	TimeoutUnknown     uint64 `json:"timeout_unknown"`
	TimeoutUnspecified uint64 `json:"timeout_unspecified"`
}

type DiagnosisBreakdown struct {
	Standalone uint64 `json:"standalone"`
	Attached   uint64 `json:"attached"`
	Exists     uint64 `json:"exists"`
	Absent     uint64 `json:"absent"`
	Unique     uint64 `json:"unique"`
	Stable     uint64 `json:"stable"`
	Elapsed    uint64 `json:"elapsed"`
	Timeout    uint64 `json:"timeout"`
}

type DiagnosisWaitMS struct {
	Total uint64 `json:"total"`
	Max   uint64 `json:"max"`
}

type DiagnosisPublished struct {
	Published uint64 `json:"published"`
	Complete  uint64 `json:"complete"`
	Partial   uint64 `json:"partial"`
	Failed    uint64 `json:"failed"`
}

type DiagnosisQualityCounts struct {
	Stable   uint64 `json:"stable"`
	Unstable uint64 `json:"unstable"`
	Unknown  uint64 `json:"unknown"`
}

type DiagnosisTreeCounts struct {
	Full        uint64 `json:"full"`
	Delta       uint64 `json:"delta"`
	Unchanged   uint64 `json:"unchanged"`
	MatchedBase uint64 `json:"matched_base"`
	DetailOnly  uint64 `json:"detail_only"`
}

type DiagnosisVisualCounts struct {
	Major     uint64 `json:"major"`
	Minor     uint64 `json:"minor"`
	Unchanged uint64 `json:"unchanged"`
	Unknown   uint64 `json:"unknown"`
}

type DiagnosisNodes struct {
	Samples uint64 `json:"samples"`
	Min     uint64 `json:"min"`
	Avg     uint64 `json:"avg"`
	Max     uint64 `json:"max"`
}

type DiagnosisIdentityCounts struct {
	Comparisons uint64 `json:"comparisons"`
	Retained    uint64 `json:"retained"`
	Created     uint64 `json:"created"`
	Retired     uint64 `json:"retired"`
}

type DiagnosisScrollCounts struct {
	Total       uint64 `json:"total"`
	Observed    uint64 `json:"observed"`
	NotObserved uint64 `json:"not_observed"`
	Unknown     uint64 `json:"unknown"`
	NotExecuted uint64 `json:"not_executed"`
}

type DiagnosisTextCounts struct {
	Total            uint64 `json:"total"`
	SubmitRequested  uint64 `json:"submit_requested"`
	SubmitExecuted   uint64 `json:"submit_executed"`
	ReadbackMismatch uint64 `json:"readback_mismatch"`
	EnterNewline     uint64 `json:"enter_newline"`
}

type DiagnosisRecoveryCounts struct {
	Total           uint64 `json:"total"`
	TransientRetry  uint64 `json:"transient_retry"`
	TextRebind      uint64 `json:"text_rebind"`
	ContainerRebind uint64 `json:"container_rebind"`
	ScrollRebind    uint64 `json:"scroll_rebind"`
}

type DiagnosisWatchCounts struct {
	Standalone uint64 `json:"standalone"`
	Attached   uint64 `json:"attached"`
	Complete   uint64 `json:"complete"`
	Failed     uint64 `json:"failed"`
	NotStarted uint64 `json:"not_started"`
	Dropped    uint64 `json:"dropped"`
}

type DiagnosisQueue struct {
	Queued   uint64 `json:"queued"`
	Timeout  uint64 `json:"timeout"`
	Rejected uint64 `json:"rejected"`
	WaitMS   uint64 `json:"wait_ms"`
}

type DiagnosisCache struct {
	AppFindHits   uint64 `json:"app_find_hits"`
	AppFindMisses uint64 `json:"app_find_misses"`
}

type DiagnosisMetric struct {
	Tool          string  `json:"tool,omitzero"`
	Name          string  `json:"name,omitzero"`
	Count         uint64  `json:"count,omitzero"`
	Calls         uint64  `json:"calls,omitzero"`
	Elapsed       *uint64 `json:"elapsed,omitzero"`
	Avg           *uint64 `json:"avg,omitzero"`
	P50           *uint64 `json:"p50,omitzero"`
	P95           *uint64 `json:"p95,omitzero"`
	Max           *uint64 `json:"max,omitzero"`
	MetricLimited bool    `json:"metric_limited,omitzero"`
	OverflowCount uint64  `json:"overflow_count,omitzero"`
	P50LowerMS    *uint64 `json:"p50_lower_ms,omitzero"`
	P50UpperMS    *uint64 `json:"p50_upper_ms,omitzero"`
	P95LowerMS    *uint64 `json:"p95_lower_ms,omitzero"`
	P95UpperMS    *uint64 `json:"p95_upper_ms,omitzero"`
}

type DiagnosisSlow struct {
	OperationID string  `json:"operation_id"`
	Tool        string  `json:"tool"`
	Action      string  `json:"action,omitzero"`
	OperationMS uint64  `json:"operation_ms"`
	Retained    bool    `json:"retained"`
	QueueWaitMS *uint64 `json:"queue_wait_ms,omitzero"`
	WaitMS      *uint64 `json:"wait_ms,omitzero"`
	SettleMS    *uint64 `json:"settle_ms,omitzero"`
}

type DiagnosisRepresentative struct {
	OperationID string  `json:"operation_id"`
	Tool        string  `json:"tool"`
	Action      string  `json:"action,omitzero"`
	Kind        string  `json:"kind"`
	Code        string  `json:"code"`
	Reason      string  `json:"reason,omitzero"`
	Condition   string  `json:"condition,omitzero"`
	ElapsedMS   *uint64 `json:"elapsed_ms,omitzero"`
	Count       uint64  `json:"count,omitzero"`
	Retained    bool    `json:"retained"`
	At          string  `json:"at,omitzero"`
}

type DiagnosisRecord struct {
	OperationInfo *DiagnosisOperation   `json:"operation_info,omitzero"`
	References    *DiagnosisReferences  `json:"references,omitzero"`
	Input         *DiagnosisInput       `json:"input,omitzero"`
	Lifecycle     *DiagnosisLifecycle   `json:"lifecycle,omitzero"`
	TextInput     *DiagnosisText        `json:"text_input,omitzero"`
	Scroll        *DiagnosisScroll      `json:"scroll,omitzero"`
	AutoRecovery  *AutoRecoveryView     `json:"auto_recovery,omitzero"`
	WaitPlan      *DiagnosisPlan        `json:"wait_plan,omitzero"`
	Wait          *DiagnosisWait        `json:"wait,omitzero"`
	Watch         *WatchResult          `json:"watch,omitzero"`
	ActWatch      *DiagnosisBurst       `json:"act_watch,omitzero"`
	Warnings      []WarningView         `json:"warnings,omitzero"`
	Error         *DiagnosisError       `json:"error,omitzero"`
	Observation   *DiagnosisObservation `json:"observation,omitzero"`
	Source        *DiagnosisSource      `json:"source,omitzero"`
	Capture       *DiagnosisCapture     `json:"capture,omitzero"`
	Screen        *DiagnosisScreen      `json:"screen,omitzero"`
	Quality       *Quality              `json:"quality,omitzero"`
	Tree          *DiagnosisTree        `json:"tree,omitzero"`
	Comparison    *DiagnosisComparison  `json:"comparison,omitzero"`
	Identity      *DiagnosisIdentity    `json:"identity,omitzero"`
	Visual        *DiagnosisVisual      `json:"visual,omitzero"`
}

type DiagnosisOperation struct {
	Tool          string `json:"tool"`
	Action        string `json:"action,omitzero"`
	State         string `json:"state"`
	Phase         string `json:"phase,omitzero"`
	Origin        string `json:"origin,omitzero"`
	StagesPartial bool   `json:"stages_partial,omitzero"`
}

type DiagnosisReferences struct {
	Input         string `json:"input,omitzero"`
	InputRetained *bool  `json:"input_retained,omitzero"`
	Output        string `json:"output,omitzero"`
}

type DiagnosisInput struct {
	Claimed bool `json:"claimed"`
}

type DiagnosisLifecycle struct {
	CreatedAt         string `json:"created_at,omitzero"`
	FinishedAt        string `json:"finished_at,omitzero"`
	State             string `json:"state,omitzero"`
	ClaimedBy         string `json:"claimed_by,omitzero"`
	ClaimedByRetained *bool  `json:"claimed_by_retained,omitzero"`
	RetiredAt         string `json:"retired_at,omitzero"`
	ActionableUntil   string `json:"actionable_until,omitzero"`
}

type DiagnosisText struct {
	Write  string `json:"write"`
	Submit string `json:"submit,omitzero"`
	Method string `json:"method,omitzero"`
}

type DiagnosisScroll struct {
	Direction string `json:"direction"`
	Amount    string `json:"amount,omitzero"`
	Effect    string `json:"effect,omitzero"`
}

type DiagnosisPlan struct {
	Until     string `json:"until,omitzero"`
	Stable    bool   `json:"stable"`
	TimeoutMS uint64 `json:"timeout_ms"`
}

type DiagnosisWait struct {
	Until         string   `json:"until,omitzero"`
	Trigger       string   `json:"trigger"`
	Condition     string   `json:"condition,omitzero"`
	Total         *int     `json:"total,omitzero"`
	ElapsedMS     int64    `json:"elapsed_ms"`
	ObservationID string   `json:"observation_id,omitzero"`
	Matches       []string `json:"matches,omitzero"`
	TargetTotal   *int     `json:"target_total,omitzero"`
	Unknown       []string `json:"unknown,omitzero"`
	UnknownTotal  *int     `json:"unknown_total,omitzero"`
	Truncated     bool     `json:"truncated,omitzero"`
}

type DiagnosisBurst struct {
	Status                    string       `json:"status"`
	CaptureStartAfterActionMS *int64       `json:"capture_start_after_action_ms,omitzero"`
	CaptureToObservationMS    *int64       `json:"capture_to_observation_ms,omitzero"`
	Summary                   *WatchResult `json:"summary,omitzero"`
	Error                     string       `json:"error,omitzero"`
}

type DiagnosisError struct {
	Phase          string `json:"phase"`
	Code           string `json:"code"`
	Reason         string `json:"reason,omitzero"`
	Scope          string `json:"scope,omitzero"`
	Stage          string `json:"stage,omitzero"`
	RetryParameter string `json:"retry_parameter,omitzero"`
}

type DiagnosisObservation struct {
	ID           string  `json:"id,omitzero"`
	Origin       string  `json:"origin,omitzero"`
	Revision     *uint64 `json:"revision,omitzero"`
	Status       string  `json:"status"`
	Error        string  `json:"error,omitzero"`
	Retained     *bool   `json:"retained,omitzero"`
	ImageMissing *bool   `json:"image_missing,omitzero"`
	ImageError   string  `json:"image_error,omitzero"`
}

type DiagnosisSource struct {
	OperationID string `json:"operation_id"`
	Tool        string `json:"tool"`
	Action      string `json:"action,omitzero"`
	Retained    *bool  `json:"retained,omitzero"`
}

type DiagnosisCapture struct {
	AgeMS      uint64 `json:"age_ms"`
	CapturedAt string `json:"captured_at,omitzero"`
}

type DiagnosisScreen struct {
	Width    uint64 `json:"width"`
	Height   uint64 `json:"height"`
	Rotation uint64 `json:"rotation"`
	Display  uint64 `json:"display"`
}

type DiagnosisTree struct {
	Format     string  `json:"format,omitzero"`
	Base       string  `json:"base,omitzero"`
	Previous   string  `json:"previous,omitzero"`
	Nodes      *uint64 `json:"nodes,omitzero"`
	TreeChange string  `json:"tree_change,omitzero"`
}

type DiagnosisComparison struct {
	PreviousNodes uint64 `json:"previous_nodes"`
	NodeDelta     int64  `json:"node_delta"`
}

type DiagnosisIdentity struct {
	Retained uint64 `json:"retained"`
	Created  uint64 `json:"created"`
	Retired  uint64 `json:"retired"`
}

type DiagnosisVisual struct {
	Change string `json:"change"`
}
