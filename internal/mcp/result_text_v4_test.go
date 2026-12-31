package mcp

import (
	jsonv2 "encoding/json/v2"
	"strings"
	"testing"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func TestResultV4GoldenActSuccess(t *testing.T) {
	raw := []byte(`{"operation_id":"P7391_12","outcome":"executed",` +
		`"observation":{"status":"complete","id":"O4821_85","origin":"P7391_1","revision":85,` +
		`"captured_at":"2026-11-21T22:08:55.867164298Z","actionable_until":"2026-11-21T22:09:55.867164298Z",` +
		`"quality":{"state":"stable","samples":1,"stop_reason":"stable"},` +
		`"screen":{"width":1080,"height":2400,"rotation":0,"display_id":148},` +
		`"foreground":{"state":"present","package":"tv.danmaku.bili","task_id":177},` +
		`"tree_change":"unchanged","visual_change":"major",` +
		`"tree":{"format":"full","scope":"reported_visible_with_context","view":"compact",` +
		`"root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400]}}}}`)
	text := assertResultTextParity(t, raw, false)
	want := "result v4 ok op=P7391_12\n" +
		"obs O4821_85 fg=tv.danmaku.bili#177 at=22:08:55 tree_change=unchanged visual_change=major\n" +
		"\ntree v8 full\n\nn1 root 0,0,1080,2400\nend tree\nend result\n"
	if text != want {
		t.Fatalf("golden mismatch\n got:\n%s\nwant:\n%s", text, want)
	}
}

func TestResultV4HeaderRules(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		isError bool
		want    string
	}{
		{
			name:    "error keeps executed outcome",
			raw:     `{"operation_id":"P1","outcome":"executed","error":{"code":"e","message":"m"}}`,
			isError: true,
			want:    "result v4 err op=P1 outcome=executed\n",
		},
		{
			name: "status summary keeps state and outcome",
			raw:  `{"operation_id":"P2","operation_state":"finished","outcome":"executed"}`,
			want: "result v4 ok op=P2 state=finished outcome=executed\n",
		},
		{
			name: "not executed keeps outcome",
			raw:  `{"operation_id":"P3","outcome":"not_executed"}`,
			want: "result v4 ok op=P3 outcome=not_executed\n",
		},
		{
			name: "uncertain keeps outcome",
			raw:  `{"operation_id":"P4","outcome":"uncertain"}`,
			want: "result v4 ok op=P4 outcome=uncertain\n",
		},
		{
			name: "partial keeps outcome",
			raw:  `{"operation_id":"P6","outcome":"partial"}`,
			want: "result v4 ok op=P6 outcome=partial\n",
		},
		{
			name: "phase retained",
			raw:  `{"operation_id":"P5","outcome":"executed","phase":"completed"}`,
			want: "result v4 ok op=P5 phase=completed\n",
		},
		{
			name: "bare ok",
			raw:  `{}`,
			want: "result v4 ok\n",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			text := assertResultTextParity(t, []byte(testCase.raw), testCase.isError)
			if !strings.HasPrefix(text, testCase.want) {
				t.Fatalf("header = %q, want prefix %q", strings.Split(text, "\n")[0], testCase.want)
			}
		})
	}
}

func TestResultV4TextInputRetiredFieldFallback(t *testing.T) {
	raw := []byte(`{"operation_id":"P6","outcome":"uncertain",
        "text_input":{"write":"executed","submit":"not_executed","selection_restore":"uncertain"}}`)
	text, err := encodeResultText(raw, true, "O1")
	if err != nil {
		t.Fatal(err)
	}
	requireTestContains(t, text, `json v1 path="/text_input" value={"write":"executed","submit":"not_executed","selection_restore":"uncertain"}`)
	requireTestNotContains(t, text, "selection_restore=uncertain")
}

func TestResultV4WarningExtendedLines(t *testing.T) {
	raw := []byte(`{"operation_id":"P6","outcome":"executed","warnings":[` +
		`{"code":"text_focus_conflict","stage":"focus","reason":"multiple_focused_editors","refs":["n3708"]},` +
		`{"code":"text_readback_mismatch","stage":"verify","reason":"cleared_non_empty","expected_len":0,"actual_len":1},` +
		`{"code":"text_readback_unavailable","stage":"verify","reason":"node_stale"}]}`)
	text, err := encodeResultText(raw, false, "O1")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"warning code=text_focus_conflict stage=focus reason=multiple_focused_editors refs=n3708\n",
		"warning code=text_readback_mismatch stage=verify reason=cleared_non_empty expected_len=0 actual_len=1\n",
		"warning code=text_readback_unavailable stage=verify reason=node_stale\n",
	} {
		requireTestContains(t, text, line)
	}
	requireTestNotContains(t, text, `json v1 path="/warnings"`)
}

func TestResultV4TextInputSubmitLine(t *testing.T) {
	// The partial text act carries the renamed write/submit snapshot and its
	// durable observe(P) recovery; the exact P is this operation's own id.
	text := assertResultTextProjection(t, []byte(`{"operation_id":"P6","outcome":"partial",`+
		`"text_input":{"write":"executed","submit":"not_executed"},`+
		`"error":{"code":"text_submit_not_executed","message":"写入已确认，提交未派发"},`+
		`"recovery":{"action":"check","call":{"tool":"observe","arguments":{"reference":"P6"}},`+
		`"message":"Check the current screen without repeating the action."}}`), true, "O1")
	requireTestContains(t, text, "text_input write=executed submit=not_executed\n")
	requireTestContains(t, text, `recovery check observe({"reference":"P6"}) "Check the current screen without repeating the action."`+"\n")
	requireTestNotContains(t, text, "enter=")
}

// TestResultV4AutoRecoveryLine pins the explicit zero-dispatch recovery marker.
// It is the last control scalar (after input_state, before notify and the obs
// line), keeps the fixed strategy/original_ref/recovered_ref/attempts column
// order, and omits both refs only for a coordinate-only transient retry. An
// unknown strategy, one-sided refs, a rebind without a replacement ref, a
// transient retry that changes its ref, an invalid attempts value and every
// unknown member fall back through json v1 instead of dropping a fact.
func TestResultV4AutoRecoveryLine(t *testing.T) {
	text := assertResultTextParity(t, []byte(`{"operation_id":"P1","outcome":"executed",`+
		`"text_input":{"write":"executed","submit":"executed"},`+
		`"input_state":"effective",`+
		`"auto_recovery":{"strategy":"transient_retry","original_ref":"n7","recovered_ref":"n7","attempts":2},`+
		`"notification":{"state":"queued"},`+
		`"observation":{"status":"complete","id":"O1"}}`), false)
	requireTestContains(t, text, "text_input write=executed submit=executed\n"+
		"input_state=effective\n"+
		"auto_recovery strategy=transient_retry original_ref=n7 recovered_ref=n7 attempts=2\n"+
		"notify state=queued\nobs O1\n")

	rebind := assertResultTextParity(t, []byte(`{"operation_id":"P2","outcome":"executed",`+
		`"auto_recovery":{"strategy":"container_rebind","original_ref":"n3","recovered_ref":"n8","attempts":2}}`), false)
	requireTestContains(t, rebind, "auto_recovery strategy=container_rebind original_ref=n3 recovered_ref=n8 attempts=2\n")
	requireTestNotContains(t, rebind, "original_ref=n3 recovered_ref=n3")

	// A coordinate-only request carries neither ref: the two columns disappear
	// instead of publishing an empty placeholder.
	coordinate := assertResultTextParity(t, []byte(`{"operation_id":"P3","outcome":"executed",`+
		`"auto_recovery":{"strategy":"transient_retry","attempts":2}}`), false)
	requireTestContains(t, coordinate, "\nauto_recovery strategy=transient_retry attempts=2\n")
	requireTestNotContains(t, coordinate, "original_ref=")
	requireTestNotContains(t, coordinate, "recovered_ref=")

	// A single rebind attempt stays representable even though the state machine
	// currently publishes 2.
	oneAttempt := assertResultTextParity(t, []byte(`{"operation_id":"P4","outcome":"executed",`+
		`"auto_recovery":{"strategy":"text_rebind","original_ref":"n12","recovered_ref":"n31","attempts":1}}`), false)
	requireTestContains(t, oneAttempt, "auto_recovery strategy=text_rebind original_ref=n12 recovered_ref=n31 attempts=1\n")

	scrollRebind := assertResultTextParity(t, []byte(`{"operation_id":"P4","outcome":"executed",`+
		`"auto_recovery":{"strategy":"scroll_rebind","original_ref":"n40","recovered_ref":"n41","attempts":1}}`), false)
	requireTestContains(t, scrollRebind, "auto_recovery strategy=scroll_rebind original_ref=n40 recovered_ref=n41 attempts=1\n")

	// Every member outside the documented shape keeps its complete fact through
	// the json v1 fallback; no partial auto_recovery line is emitted. The shape
	// is closed: an unknown strategy, one-sided refs, a rebind without a
	// replacement ref, and a transient retry that changes its ref all fail.
	invalid := []struct {
		name string
		raw  string
	}{
		{"explicit null", `null`},
		{"empty object", `{}`},
		{"missing strategy", `{"attempts":2}`},
		{"empty strategy", `{"strategy":"","attempts":2}`},
		{"non-token strategy", `{"strategy":"transient retry","attempts":2}`},
		{"unknown strategy", `{"strategy":"future_retry","attempts":2}`},
		{"unknown rebind strategy", `{"strategy":"region_rebind","original_ref":"n3","recovered_ref":"n8","attempts":2}`},
		{"missing attempts", `{"strategy":"transient_retry"}`},
		{"zero attempts", `{"strategy":"transient_retry","attempts":0}`},
		{"negative attempts", `{"strategy":"transient_retry","attempts":-1}`},
		{"fractional attempts", `{"strategy":"transient_retry","attempts":2.5}`},
		{"string attempts", `{"strategy":"transient_retry","attempts":"2"}`},
		{"null original ref", `{"strategy":"text_rebind","original_ref":null,"attempts":2}`},
		{"numeric recovered ref", `{"strategy":"text_rebind","original_ref":"n12","recovered_ref":7,"attempts":2}`},
		{"non-token recovered ref", `{"strategy":"text_rebind","original_ref":"n12","recovered_ref":"n 8","attempts":2}`},
		{"original ref only", `{"strategy":"text_rebind","original_ref":"n12","attempts":2}`},
		{"recovered ref only", `{"strategy":"container_rebind","recovered_ref":"n8","attempts":2}`},
		{"text rebind without refs", `{"strategy":"text_rebind","attempts":2}`},
		{"container rebind without refs", `{"strategy":"container_rebind","attempts":2}`},
		{"scroll rebind original ref only", `{"strategy":"scroll_rebind","original_ref":"n40","attempts":1}`},
		{"scroll rebind recovered ref only", `{"strategy":"scroll_rebind","recovered_ref":"n41","attempts":1}`},
		{"scroll rebind without refs", `{"strategy":"scroll_rebind","attempts":1}`},
		{"scroll rebind zero attempts", `{"strategy":"scroll_rebind","original_ref":"n40","recovered_ref":"n41","attempts":0}`},
		{"scroll rebind extra token", `{"strategy":"scroll_rebind","original_ref":"n40","recovered_ref":"n41","attempts":1,"extra":"x"}`},
		{"transient retry changes the ref", `{"strategy":"transient_retry","original_ref":"n7","recovered_ref":"n8","attempts":2}`},
		{"unknown member", `{"strategy":"transient_retry","attempts":2,"future":true}`},
	}
	for _, testCase := range invalid {
		t.Run("fallback/"+testCase.name, func(t *testing.T) {
			raw := []byte(`{"operation_id":"P5","outcome":"executed","auto_recovery":` + testCase.raw + `}`)
			text := assertResultTextParity(t, raw, false)
			requireTestContains(t, text, `json v1 path="/auto_recovery" value=`)
			requireTestNotContains(t, text, "auto_recovery strategy=")
		})
	}
}

// TestAutoRecoveryProjectionMatchesProtocolValidity keeps the v4 renderer's
// closed shape tied to the one shared protocol rule: every object the protocol
// accepts renders exactly one line, and every object it rejects falls back as a
// whole. Token safety is the renderer's additional constraint and every legal
// ref here is a public node token.
func TestAutoRecoveryProjectionMatchesProtocolValidity(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"transient same ref repeated", `{"strategy":"transient_retry","original_ref":"n7","recovered_ref":"n7","attempts":2}`},
		{"transient coordinate omits refs", `{"strategy":"transient_retry","attempts":2}`},
		{"text rebind publishes the replacement", `{"strategy":"text_rebind","original_ref":"n12","recovered_ref":"n31","attempts":2}`},
		{"container rebind one attempt", `{"strategy":"container_rebind","original_ref":"n3","recovered_ref":"n8","attempts":1}`},
		{"scroll rebind publishes the replacement", `{"strategy":"scroll_rebind","original_ref":"n40","recovered_ref":"n41","attempts":1}`},
		{"unknown strategy", `{"strategy":"future_retry","attempts":2}`},
		{"transient changes the ref", `{"strategy":"transient_retry","original_ref":"n7","recovered_ref":"n8","attempts":2}`},
		{"single original ref", `{"strategy":"text_rebind","original_ref":"n12","attempts":2}`},
		{"single recovered ref", `{"strategy":"container_rebind","recovered_ref":"n8","attempts":2}`},
		{"scroll single original ref", `{"strategy":"scroll_rebind","original_ref":"n40","attempts":1}`},
		{"scroll single recovered ref", `{"strategy":"scroll_rebind","recovered_ref":"n41","attempts":1}`},
		{"text rebind without refs", `{"strategy":"text_rebind","attempts":2}`},
		{"container rebind without refs", `{"strategy":"container_rebind","attempts":2}`},
		{"scroll rebind without refs", `{"strategy":"scroll_rebind","attempts":1}`},
		{"zero attempts", `{"strategy":"transient_retry","attempts":0}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			var view protocol.AutoRecoveryView
			decodeErr := jsonv2.Unmarshal([]byte(testCase.raw), &view)
			protocolValid := decodeErr == nil && protocol.ValidAutoRecovery(&view)
			_, rendered := renderAutoRecoveryV4([]byte(testCase.raw))
			if rendered != protocolValid {
				t.Fatalf("renderAutoRecoveryV4 accepted=%t, protocol valid=%t (%v)",
					rendered, protocolValid, decodeErr)
			}
		})
	}
}

func TestResultV4ObservationStatusOmission(t *testing.T) {
	text := assertResultTextParity(t, []byte(`{"observation":{"status":"complete","id":"O1"}}`), false)
	requireTestContains(t, text, "\nobs O1\n")
	requireTestNotContains(t, text, "status=complete")
	for _, status := range []string{"partial", "failed", "unexpected"} {
		text := assertResultTextParity(t, []byte(`{"observation":{"status":"`+status+`","id":"O1"}}`), true)
		requireTestContains(t, text, "obs O1 status="+status+"\n")
	}
	// A complete observation with no id and no other member must never become a
	// bare "obs" line.
	text = assertResultTextParity(t, []byte(`{"observation":{"status":"complete"}}`), false)
	requireTestContains(t, text, "\nobs status=complete\n")
}

func TestResultV4QualityEffectOmissionBoundaries(t *testing.T) {
	stable := assertResultTextParity(t, []byte(`{"observation":{"status":"complete","id":"O1",`+
		`"quality":{"state":"stable","samples":3,"stop_reason":"stable"}}}`), false)
	requireTestNotContains(t, stable, "quality=")
	requireTestNotContains(t, stable, "samples=")
	notSampled := assertResultTextParity(t, []byte(`{"observation":{"status":"complete","id":"O1",`+
		`"quality":{"state":"unknown","samples":0,"stop_reason":"not_sampled"}}}`), false)
	requireTestNotContains(t, notSampled, "quality=")
	unstable := assertResultTextParity(t, []byte(`{"observation":{"status":"partial","id":"O1",`+
		`"quality":{"state":"unstable","samples":4,"stop_reason":"max_samples"}}}`), true)
	requireTestNotContains(t, unstable, "quality=")
	requireTestNotContains(t, unstable, "samples=")
	unknown := assertResultTextParity(t, []byte(`{"observation":{"status":"partial","id":"O1",`+
		`"quality":{"state":"unknown","samples":1,"stop_reason":"unreadable"}}}`), true)
	requireTestNotContains(t, unknown, "quality=")

	observed := assertResultTextParity(t, []byte(`{"outcome":"executed","effect":{"state":"observed"}}`), false)
	requireTestContains(t, observed, "\neffect=observed\n")
	notObserved := assertResultTextParity(t, []byte(`{"outcome":"executed","effect":{"state":"not_observed"}}`), false)
	requireTestContains(t, notObserved, "\neffect=not_observed\n")
	unknownEffect := assertResultTextParity(t, []byte(`{"outcome":"uncertain","effect":{"state":"unknown"}}`), false)
	requireTestContains(t, unknownEffect, "\neffect=unknown\n")
	// A future legal state token stays representable instead of being dropped.
	future := assertResultTextParity(t, []byte(`{"outcome":"executed","effect":{"state":"future_state"}}`), false)
	requireTestContains(t, future, "\neffect=future_state\n")
	// Every shape outside the closed single-state-token object falls back as a
	// whole through json v1; no effect= line is emitted and /effect/state is
	// never split.
	for _, rawEffect := range []string{
		`null`,
		`{}`,
		`[]`,
		`{"state":1}`,
		`{"state":""}`,
		`{"state":"not a token"}`,
		`{"state":"observed","x":1}`,
		`{"State":"observed"}`,
	} {
		t.Run("fallback/"+rawEffect, func(t *testing.T) {
			text := assertResultTextParity(t, []byte(`{"operation_id":"P1","outcome":"executed","effect":`+rawEffect+`}`), false)
			requireTestContains(t, text, `json v1 path="/effect" value=`)
			requireTestNotContains(t, text, "effect=")
			requireTestNotContains(t, text, `path="/effect/state"`)
		})
	}
	// A repeated state member is invalid at the renderer boundary even though the
	// outer decoder rejects duplicate names before reaching it.
	if line, ok := renderEffectV4([]byte(`{"state":"observed","state":"observed"}`)); ok || line != "" {
		t.Fatalf("repeated state rendered as %q, want whole-object rejection", line)
	}
}

func TestResultV4ScreenAndRotationRules(t *testing.T) {
	// A start first frame with a session always carries the screen, including a
	// missing display id rendered without "@".
	text := assertResultTextParity(t, []byte(`{"operation_id":"P1","outcome":"executed",`+
		`"session":{"origin":"P1","state":"active","mode":"virtual"},`+
		`"observation":{"status":"complete","id":"O1","captured_at":"2026-11-21T00:00:00Z",`+
		`"screen":{"width":1080,"height":2400,"rotation":0}}}`), false)
	requireTestContains(t, text, "screen=1080x2400\n")
	// A normal tree frame without a session omits width/height but never a
	// non-zero rotation.
	text = assertResultTextParity(t, []byte(`{"observation":{"status":"complete","id":"O1",`+
		`"screen":{"width":1080,"height":2400,"rotation":2,"display_id":12},`+
		`"tree":{"format":"full","scope":"reported_visible_with_context","view":"compact",`+
		`"root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400]}}}}`), false)
	requireTestNotContains(t, text, "screen=1080x2400")
	requireTestContains(t, text, "rot=2")
	requireTestNotContains(t, text, "@12")
}

func TestResultV4TimestampsAndImages(t *testing.T) {
	text := assertResultTextParity(t, []byte(`{"operation_id":"P1",`+
		`"image":{"captured_at":"2026-11-18T09:08:07.123456789+08:00","width":461,"height":1024,`+
		`"media_type":"image/jpeg","read_only":true,`+
		`"screen":{"width":1080,"height":2400,"rotation":0,"display_id":115}}}`), false)
	requireTestContains(t, text, "image 461x1024 read_only screen=1080x2400@115 at=09:08:07\n")
	requireTestNotContains(t, text, "media=")
	png := assertResultTextParity(t, []byte(`{"image":{"width":2,"height":3,"media_type":"image/png"}}`), false)
	requireTestContains(t, png, "image 2x3 media=image/png\n")
	// An unparseable timestamp is preserved verbatim when it is a safe token
	// and otherwise falls back to JSON.
	odd := assertResultTextParity(t, []byte(`{"observation":{"status":"complete","id":"O1","captured_at":"not-a-time"}}`), false)
	requireTestContains(t, odd, "at=not-a-time")
	fallback := assertResultTextParity(t, []byte(`{"observation":{"status":"complete","id":"O1","captured_at":"not a time"}}`), false)
	requireTestContains(t, fallback, `json v1 path="/observation/captured_at"`)
}

func TestResultV4ObservationChanges(t *testing.T) {
	text := assertResultTextParity(t, []byte(`{"observation":{"status":"complete","id":"O1",`+
		`"captured_at":"2026-11-21T22:08:55Z","visual_change":"minor","tree_change":"detail_only",`+
		`"screen":{"width":1080,"height":2400,"rotation":2},"tree":`+testFullTreeJSON+`}}`), false)
	requireTestContains(t, text, "obs O1 at=22:08:55 tree_change=detail_only visual_change=minor rot=2\n")
	absent := assertResultTextParity(t, []byte(`{"observation":{"status":"complete","id":"O1"}}`), false)
	requireTestContains(t, absent, "obs O1\n")

	for _, member := range []struct{ key, value string }{
		{"tree_change", "unchanged"},
		{"tree_change", "matched_base"},
		{"visual_change", "unchanged"},
		{"visual_change", "major"},
		{"visual_change", "unknown"},
	} {
		t.Run(member.key+"/"+member.value, func(t *testing.T) {
			prefix := `{"observation":{"status":"complete","id":"O2","` + member.key + `":`
			text := assertResultTextParity(t, []byte(prefix+`"`+member.value+`","tree":{"format":"delta","base":"O1","view":"compact"}}}`), false)
			requireTestContains(t, text, "obs O2 "+member.key+"="+member.value+"\n")
		})
	}
	for _, key := range []string{"tree_change", "visual_change"} {
		for _, raw := range []string{`"not a token"`, `"loading"`, `""`, `null`, `42`} {
			body := `{"observation":{"status":"complete","id":"O1","` + key + `":` + raw + `}}`
			text := assertResultTextParity(t, []byte(body), false)
			requireTestContains(t, text, `json v1 path="/observation/`+key+`" value=`+raw+"\n")
			requireTestNotContains(t, text, key+"=")
		}
	}
}

func TestResultV4NotifyAggregate(t *testing.T) {
	text := assertResultTextParity(t, []byte(`{"outcome":"executed","message_id":"M1","saved":true,`+
		`"notification":{"state":"queued","error":{"code":"notification_unavailable","message":"通知不可用",`+
		`"details":{"phase":"delivery"}}}}`), false)
	requireTestContains(t, text, "notify id=M1 saved=true state=queued\n")
	requireTestContains(t, text, `notify.error notification_unavailable "通知不可用"`+"\n")
	requireTestContains(t, text, `notify.error.details={"phase":"delivery"}`+"\n")
	only := assertResultTextParity(t, []byte(`{"notification":{"state":"saved"}}`), false)
	requireTestContains(t, only, "\nnotify state=saved\n")
}

func TestResultV4SessionLines(t *testing.T) {
	text := assertResultTextParity(t, []byte(`{"session":null}`), false)
	requireTestContains(t, text, "\nsession=null\n")
	text = assertResultTextParity(t, []byte(`{"session":{"origin":"P1","state":"active","mode":"virtual","agent":"local-agent",`+
		`"started_at":"2026-11-21T22:05:10.123Z","expires_at":"2026-11-21T22:10:10Z"}}`), false)
	requireTestContains(t, text, "session active mode=virtual origin=P1 started=22:05:10 expires=22:10:10\n")
	requireTestNotContains(t, text, "agent=")
}

func TestResultV4AppTriStateAndCollections(t *testing.T) {
	// Tri-state: absent members stay absent, explicit null stays null, false
	// stays false, and empty PID arrays remain distinct from absence.
	raw := []byte(`{"operation_id":"P1","outcome":"executed","app":{"kind":"kill","package":"p",` +
		`"android_user_id":0,"source_task_id":42,"target_task_ids":[42,43],` +
		`"display_id":12,"remaining_task_ids":[],"target_pids":[1234,1235],"killed_pids":[],` +
		`"remaining_pids":[],"restarted":null,"package_state":"stopped_at_check"}}`)
	text := assertResultTextParity(t, raw, false)
	requireTestContains(t, text, "app kill pkg=p user=0 src_task=42 target_tasks=[42,43] display=12 remaining_tasks=[] target_pids=[1234,1235] killed_pids=[] remaining_pids=[] restarted=null package_state=stopped_at_check\n")

	open := assertResultTextParity(t, []byte(`{"operation_id":"P2","outcome":"executed","app":{"kind":"open",`+
		`"package":"p","task_id":42,"display_id":12,"ownership":"owned","reused":false,"state_preserved":false}}`), false)
	requireTestContains(t, open, "app open pkg=p task=42 display=12 ownership=owned reused=false state_preserved=false\n")

	// Empty collections still emit count=0 blocks.
	find := assertResultTextParity(t, []byte(`{"operation_id":"P3","app":{"kind":"find","items":[],"total":0,"truncated":false,"captured_at":"2026-11-21T22:05:20Z"}}`), false)
	requireTestContains(t, find, "\napp find total=0 truncated=false at=22:05:20\n\napp_items v1 kind=find count=0\nend app_items\n")

	findNames := assertResultTextParity(t, []byte(`{"operation_id":"P4","app":{"kind":"find","items":[`+
		`{"name":"哔哩哔哩","package":"tv.danmaku.bili"},{"name":"知乎","package":"com.zhihu.android"}],`+
		`"total":2,"truncated":false}}`), false)
	requireTestContains(t, findNames, "app_items v1 kind=find count=2\ntv.danmaku.bili \"哔哩哔哩\"\ncom.zhihu.android \"知乎\"\nend app_items\n")

	list := assertResultTextParity(t, []byte(`{"operation_id":"P5","app":{"kind":"list","display_id":12,`+
		`"items":[{"task_id":42,"package":"p","ownership":"owned"},`+
		`{"task_id":43,"package":"q","ownership":"borrowed","origin_display":0}],`+
		`"total":2,"truncated":false,"foreground":{"state":"present","package":"p","task_id":42}}}`), false)
	requireTestContains(t, list, "app list display=12 total=2 truncated=false fg=p#42\n")
	requireTestContains(t, list, "app_items v1 kind=list count=2\n#42 p owned\n#43 q borrowed origin_display=0\nend app_items\n")

	closeText := assertResultTextParity(t, []byte(`{"operation_id":"P6","outcome":"uncertain","app":{"kind":"close",`+
		`"display_id":12,"tasks":[{"task_id":42,"outcome":"executed","recents_cleaned":true},`+
		`{"task_id":43,"outcome":"uncertain","recents_cleaned":null,`+
		`"error":{"code":"task_remove_unconfirmed","message":"关闭未确认","details":{"phase":"close"}}}],"complete":false}}`), true)
	requireTestContains(t, closeText, "app close display=12 complete=false\n")
	requireTestContains(t, closeText, "app_tasks v1 count=2\n#42 executed recents_cleaned=true\n#43 uncertain recents_cleaned=null error=task_remove_unconfirmed \"关闭未确认\" details={\"phase\":\"close\"}\nend app_tasks\n")
	closeEmpty := assertResultTextParity(t, []byte(`{"operation_id":"P7","outcome":"executed","app":{"kind":"close","tasks":[],"complete":true}}`), false)
	requireTestContains(t, closeEmpty, "\napp_tasks v1 count=0\nend app_tasks\n")
}

// TestResultV4AppNewMembersAndFallback pins the kill projection members added
// by contract 31 and proves an unknown app member still falls back at
// /app/<name>, while an unrecognized package_state falls back for the whole
// object instead of publishing an uncontrolled conclusion.
func TestResultV4AppNewMembersAndFallback(t *testing.T) {
	text := assertResultTextParity(t, []byte(`{"operation_id":"P1","app":{"kind":"kill","package":"p",`+
		`"android_user_id":0,"target_task_ids":[],"remaining_task_ids":[],`+
		`"package_state":"unknown","future":1}}`), false)
	requireTestContains(t, text, "app kill pkg=p user=0 target_tasks=[] remaining_tasks=[] package_state=unknown\n")
	requireTestContains(t, text, `json v1 path="/app/future" value=1`)

	invalid := assertResultTextParity(t, []byte(`{"operation_id":"P2","app":{"kind":"kill","package":"p",`+
		`"package_state":"done"}}`), false)
	requireTestContains(t, invalid, `json v1 path="/app" value={"kind":"kill","package":"p","package_state":"done"}`)
	requireTestNotContains(t, invalid, "package_state=done")
}

func TestResultV4WaitDiagnosisCleanupError(t *testing.T) {
	wait := assertResultTextParity(t, []byte(`{"wait":{"trigger":"timeout","observation_id":"O7","condition":"unmet","matches":["n4","n7"],"total":2,"target_total":4,"unknown":["n9","n10"],"unknown_total":2,"elapsed_ms":1200}}`), false)
	requireTestContains(t, wait, "wait trigger=timeout observation=O7 condition=unmet matches=[n4 n7] total=2 target_total=4 unknown=[n9 n10] unknown_total=2 elapsed_ms=1200\n")

	diagnosis := assertResultTextParity(t, []byte(`{"diagnosis":{"summary":"诊断","issues":[],`+
		`"error_counts":{"no_safe_point":2,"uncertain":1},"timing_ms":{"capture":7},`+
		`"coverage":"request","truncated":false,"operation":"P1","outcome":"executed"}}`), false)
	requireTestContains(t, diagnosis, `diagnosis summary="诊断" coverage=request truncated=false op=P1 outcome=executed`+"\n")
	requireTestContains(t, diagnosis, `diagnosis.timing_ms={"capture":7}`+"\ndiagnosis.issues=[]\n"+`diagnosis.error_counts={"no_safe_point":2,"uncertain":1}`+"\n")

	// An unexpected null still keeps its fact through the documented fallback.
	nullCounts := assertResultTextParity(t, []byte(`{"diagnosis":{"summary":"诊断","error_counts":null,`+
		`"coverage":"request","truncated":false}}`), false)
	requireTestContains(t, nullCounts, `json v1 path="/diagnosis/error_counts" value=null`+"\n")

	cleanup := assertResultTextParity(t, []byte(`{"cleanup":{"state":"pending","execution":"confirmed","tasks":"pending",`+
		`"error":{"code":"cleanup_unconfirmed","message":"收尾未确认"}}}`), false)
	requireTestContains(t, cleanup, "cleanup pending exec=confirmed tasks=pending\n")
	requireTestContains(t, cleanup, `cleanup.error cleanup_unconfirmed "收尾未确认"`+"\n")

	errorText := assertResultTextParity(t, []byte(`{"error":{"code":"target_changed","message":"a=b\n\"quoted\"",`+
		`"details":{"candidate_count":0}}}`), true)
	requireTestContains(t, errorText, `error target_changed "a=b\n\"quoted\""`+"\n")
	requireTestContains(t, errorText, `error.details={"candidate_count":0}`+"\n")
}

func TestResultV4WaitProofAndFallback(t *testing.T) {
	for _, tc := range []struct{ raw, line string }{
		{`{"wait":{"trigger":"elapsed","elapsed_ms":3010}}`, "wait trigger=elapsed elapsed_ms=3010"},
		{`{"wait":{"trigger":"absent","observation_id":"O2","condition":"met","matches":[],"total":0,"elapsed_ms":1010}}`, "wait trigger=absent observation=O2 condition=met matches=[] total=0 elapsed_ms=1010"},
		{`{"wait":{"trigger":"timeout","observation_id":"O3","condition":"unknown","elapsed_ms":1200}}`, "wait trigger=timeout observation=O3 condition=unknown elapsed_ms=1200"},
		{`{"wait":{"trigger":"unique","elapsed_ms":1200}}`, "wait trigger=unique elapsed_ms=1200"},
	} {
		text := assertResultTextParity(t, []byte(tc.raw), false)
		requireTestContains(t, text, "\n"+tc.line+"\n")
	}
	for _, raw := range []string{
		`{"observation":{"status":"complete","id":"O1"},"wait":{"trigger":"exists","observation_id":"O2","condition":"met","matches":["n2"],"total":1,"elapsed_ms":200}}`,
		`{"wait":{"trigger":"elapsed","matched":["timeout"],"elapsed_ms":1010}}`,
		`{"wait":{"trigger":"timeout","observation_id":"O3","condition":"unknown","matches":[],"total":0,"unknown":["n1 n2"],"unknown_total":1,"target_total":1,"elapsed_ms":1010}}`,
	} {
		text := assertResultTextParity(t, []byte(raw), false)
		requireTestContains(t, text, `json v1 path="/wait"`)
		requireTestNotContains(t, text, "wait trigger=")
	}
}

func TestResultV4UnknownAndInvalidTokensFallback(t *testing.T) {
	text := assertResultTextParity(t, []byte(`{"future/~key":{"x":[null,false,0,"",[]]},`+
		`"observation":{"status":"complete","id":"O1","future":{"nested":true}}}`), false)
	requireTestContains(t, text, `json v1 path="/future~1~0key" value={"x":[null,false,0,"",[]]}`)
	requireTestContains(t, text, `json v1 path="/observation/future" value={"nested":true}`)

	invalid := assertResultTextParity(t, []byte(`{"operation_id":"bad op","error":{"code":"bad = token","message":"m"}}`), true)
	requireTestContains(t, invalid, `json v1 path="/operation_id" value="bad op"`)
	requireTestContains(t, invalid, `json v1 path="/error"`)

	// An unexpected null for a non-nullable object falls back instead of being
	// silently folded into absence.
	nullObservation := assertResultTextParity(t, []byte(`{"observation":null}`), true)
	requireTestContains(t, nullObservation, `json v1 path="/observation" value=null`)
}

func TestResultV4NestedUnknownFieldsFallback(t *testing.T) {
	// A future tree member cannot enter the unchanged tree v8 block, so the
	// whole tree keeps its facts through json v1.
	tree := assertResultTextParity(t, []byte(`{"observation":{"status":"complete","id":"O1",`+
		`"tree":{"format":"full","scope":"reported_visible_with_context","view":"compact",`+
		`"root":{"ref":"n1","role":"root","bounds":[0,0,10,10],"future":true}}}}`), false)
	requireTestContains(t, tree, `json v1 path="/observation/tree"`)
	// Unknown app members also fall back in place.
	app := assertResultTextParity(t, []byte(`{"app":{"kind":"find","items":[],"total":0,"future":[]}}`), false)
	requireTestContains(t, app, `json v1 path="/app/future" value=[]`)
	// Unknown notification members fall back in place.
	notify := assertResultTextParity(t, []byte(`{"notification":{"state":"saved","future":1}}`), false)
	requireTestContains(t, notify, `json v1 path="/notification/future" value=1`)
	// Future app item/task members are preserved through json v1 even inside
	// the compact collection blocks.
	appItem, err := encodeResultText([]byte(`{"app":{"kind":"find","items":[{"name":"n","package":"p","future":1}],"total":1}}`), false, "")
	if err != nil {
		t.Fatal(err)
	}
	requireTestContains(t, appItem, `json v1 path="/app/items/0/future" value=1`)
	appTask, err := encodeResultText([]byte(`{"app":{"kind":"close","tasks":[{"task_id":1,"outcome":"executed","future":1}],"complete":true}}`), false, "")
	if err != nil {
		t.Fatal(err)
	}
	requireTestContains(t, appTask, `json v1 path="/app/tasks/0/future" value=1`)
}

func TestResultV4DecoderRejectsMalformed(t *testing.T) {
	cases := []string{
		"result v3 is_error=false\nend result\n",
		"result v4 ok\r\nend result\r\n",
		"result v4 ok\nend result",
		"result v4 ok\nend result\n\n",
		"result v4 maybe\nend result\n",
		"result v4 ok\nbare line\nend result\n",
		"result v4 ok\nobs\nend result\n",
		"result v4 ok\njson v1 path=\"bad~2\" value=1\nend result\n",
	}
	for _, text := range cases {
		if _, _, err := decodeResultTextV4(t, text); err == nil {
			t.Fatalf("malformed v4 text was accepted:\n%s", text)
		}
	}
}

func TestResultV4EmptyAndMinimalFrames(t *testing.T) {
	if text := assertResultTextParity(t, []byte(`{}`), false); text != "result v4 ok\nend result\n" {
		t.Fatalf("empty result = %q", text)
	}
	text := assertResultTextParity(t, []byte(`{"request_closed":true,"can_start":false}`), false)
	requireTestContains(t, text, "request_closed=true\n")
	requireTestContains(t, text, "can_start=false\n")
}

func TestResultV4DefensiveFallbackNoDropAndNoBareObs(t *testing.T) {
	// Malformed list item origin_display must fall back via json v1 rather than
	// being dropped silently.
	listText, err := encodeResultText([]byte(`{"app":{"kind":"list","items":[{"task_id":7,"package":"com.example","ownership":"owned","origin_display":"bad"}]}}`), false, "")
	if err != nil {
		t.Fatal(err)
	}
	requireTestContains(t, listText, `json v1 path="/app/items/0" value={"task_id":7,"package":"com.example","ownership":"owned","origin_display":"bad"}`)

	// Invalid synthetic observation status emits member-level fallback and never
	// outputs a bare "obs" line.
	obsText, err := encodeResultText([]byte(`{"observation":{"status":123}}`), false, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(obsText, "\nobs\n") {
		t.Fatalf("synthetic invalid observation emitted bare obs line:\n%s", obsText)
	}
	requireTestContains(t, obsText, `json v1 path="/observation/status" value=123`)
	if _, _, err := decodeResultTextV4(t, obsText); err != nil {
		t.Fatalf("synthetic fallback observation did not decode: %v\n%s", err, obsText)
	}
}

// TestResultV4KeepsOffsetInFullBlocks proves full inspection headers and
// diagnosis timeline events keep the whole RFC 3339 instant, including the
// phone offset, while compact lines keep only the local clock face.
func TestResultV4KeepsOffsetInFullBlocks(t *testing.T) {
	const stamp = "2026-11-18T09:08:07+08:00"
	inspection := assertResultTextParity(t, []byte(`{"inspection":{"observation_id":"O1","origin":"P1",`+
		`"revision":1,"captured_at":"`+stamp+`","scope":"tree","tree":`+testDetailedTreeJSON+`}}`), false)
	requireTestContains(t, inspection, "captured_at="+stamp)
	diagnosis := assertResultTextParity(t, []byte(`{"diagnosis":{"coverage":"original_record",`+
		`"timeline":[{"at":"`+stamp+`","phase":"session","code":"active"}]}}`), false)
	requireTestContains(t, diagnosis, `"at":"`+stamp+`"`)
	// A compact image line uses only the local clock face of the same instant.
	image := assertResultTextParity(t, []byte(`{"image":{"captured_at":"`+stamp+`","width":1,"height":1,`+
		`"media_type":"image/jpeg","read_only":true}}`), false)
	requireTestContains(t, image, "at=09:08:07")
	requireTestNotContains(t, image, "+08:00")
}

const (
	resultV4TestWatchSummary = `{"fps":1,"requested_frames":2,"captured_frames":2,"dropped_frames":0,"cols":2,"rows":1,"elapsed_ms":1000,"frame_offsets_ms":[0,500]}`
	resultV4TestFullImage    = `{"width":100,"height":200,"read_only":true,"screen":{"width":100,"height":200,"rotation":0}}`
	resultV4TestCropImage    = `{"captured_at":"2026-12-24T09:08:13+08:00","width":20,"height":40,"media_type":"image/jpeg","read_only":true,"screen":{"width":20,"height":100,"rotation":1,"display_id":115},"crop":[0,30,20,70]}`
)

func expectedResultV4NoteLine(kind string) string {
	return "note " + kind + " " + quoteResult(resultV4NoteKindTexts[kind])
}

// assertResultV4NoteTail checks the exact ordered note tail (0..3 kinds), the
// end result trailer, and that decoding never invents a note key in the facts.
func assertResultV4NoteTail(t *testing.T, raw []byte, isError bool, kinds ...string) string {
	t.Helper()
	text := assertResultTextParity(t, raw, isError)
	var want strings.Builder
	for _, kind := range kinds {
		want.WriteString(expectedResultV4NoteLine(kind))
		want.WriteByte('\n')
	}
	want.WriteString("end result\n")
	if !strings.HasSuffix(text, want.String()) {
		t.Fatalf("note tail mismatch\n got:\n%s\nwant suffix:\n%s", text, want.String())
	}
	if got := strings.Count(text, "\nnote "); got != len(kinds) {
		t.Fatalf("note line count = %d, want %d in:\n%s", got, len(kinds), text)
	}
	decoded, _, err := decodeResultText(t, text)
	if err != nil {
		t.Fatalf("decode derived notes: %v\n%s", err, text)
	}
	if _, present := decoded["note"]; present {
		t.Fatalf("decoded facts gained a note key:\n%s", text)
	}
	return text
}

func TestResultV4DerivedNotesCropAndContactSheet(t *testing.T) {
	// crop_map only: a canonical top-level image with geometry and a valid crop.
	cropText := assertResultV4NoteTail(t, []byte(`{"operation_id":"P10","image":`+resultV4TestCropImage+`}`), false, "crop_map")
	requireTestContains(t, cropText, "image 20x40 read_only screen=20x100@115 rot=1 crop=[0,30,20,70] at=09:08:13\n")

	// contact_sheet from a canonical top-level watch line plus a full-screen image.
	watchRaw := `{"operation_id":"P11","image":` + resultV4TestFullImage + `,"watch":` + resultV4TestWatchSummary + `}`
	watchText := assertResultV4NoteTail(t, []byte(watchRaw), false, "contact_sheet")
	requireTestContains(t, watchText, "watch fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms\n")
	requireTestNotContains(t, watchText, "note crop_map")

	// A first complete act_watch delivery also implies a contact sheet.
	actWatchRaw := `{"operation_id":"P12","image":` + resultV4TestFullImage +
		`,"act_watch":{"status":"complete","capture_start_after_action_ms":10,"capture_to_observation_ms":20,"summary":` + resultV4TestWatchSummary + `}}`
	assertResultV4NoteTail(t, []byte(actWatchRaw), false, "contact_sheet")

	// failed and not_started act_watch facts never imply a contact sheet.
	failedRaw := `{"operation_id":"P13","image":` + resultV4TestFullImage +
		`,"act_watch":{"status":"failed","error":{"code":"image_capture","message":"nope"}}}`
	assertResultV4NoteTail(t, []byte(failedRaw), false)
	notStartedRaw := `{"operation_id":"P14","image":` + resultV4TestFullImage +
		`,"act_watch":{"status":"not_started"}}`
	assertResultV4NoteTail(t, []byte(notStartedRaw), false)

	// A crop plus a watch line keeps both notes in table order: crop_map first.
	bothRaw := `{"operation_id":"P15","image":` + resultV4TestCropImage + `,"watch":` + resultV4TestWatchSummary + `}`
	bothText := assertResultV4NoteTail(t, []byte(bothRaw), false, "crop_map", "contact_sheet")
	if strings.Index(bothText, "note crop_map ") > strings.Index(bothText, "note contact_sheet ") {
		t.Fatalf("crop_map must precede contact_sheet:\n%s", bothText)
	}

	// A canonical image.error or its /image/error fallback suppresses both notes.
	imageErrorRaw := `{"operation_id":"P16","image":{"width":100,"height":200,"read_only":true,` +
		`"screen":{"width":100,"height":200,"rotation":0},"captured_at":"2026-12-24T09:08:13+08:00",` +
		`"error":{"code":"image_capture"}},"watch":` + resultV4TestWatchSummary + `}`
	imageErrorText := assertResultV4NoteTail(t, []byte(imageErrorRaw), false)
	requireTestContains(t, imageErrorText, `json v1 path="/image/error" value={"code":"image_capture"}`+"\n")
	forged := strings.Replace(imageErrorText, "end result\n", expectedResultV4NoteLine("contact_sheet")+"\nend result\n", 1)
	if _, _, err := decodeResultTextV4(t, forged); err == nil {
		t.Fatalf("decoder accepted a contact_sheet note despite /image/error fallback:\n%s", forged)
	}

	// crop plus error rejects the whole image object, so neither note appears.
	cropErrorRaw := `{"operation_id":"P17","image":{"width":20,"height":40,"crop":[0,30,20,70],` +
		`"error":{"code":"image_capture","message":"failed"}}}`
	cropErrorText := assertResultV4NoteTail(t, []byte(cropErrorRaw), false)
	requireTestContains(t, cropErrorText, `json v1 path="/image"`)
	requireTestNotContains(t, cropErrorText, "crop=[")
	// The decoder oracle also suppresses crop_map when error and crop are mixed
	// by a hand-written projection.
	suppressed := "result v4 ok\n" +
		"image 20x40 read_only screen=20x100@115 crop=[0,30,20,70] at=09:08:13\n" +
		"image.error image_capture \"failed\"\nend result\n"
	if _, _, err := decodeResultTextV4(t, suppressed); err != nil {
		t.Fatalf("suppressed crop/error projection rejected: %v", err)
	}
	forgedCrop := strings.Replace(suppressed, "end result\n", expectedResultV4NoteLine("crop_map")+"\nend result\n", 1)
	if _, _, err := decodeResultTextV4(t, forgedCrop); err == nil {
		t.Fatalf("decoder accepted crop_map despite image.error:\n%s", forgedCrop)
	}
	// The independent oracle itself records the suppression on both paths.
	if notes := expectedCanonicalResultV4Notes(canonicalResultV4NoteFacts{
		hasCanonicalImage: true, hasImageSize: true, hasImageCrop: true, hasImageError: true,
		hasWatchLine: true, actWatchComplete: true,
	}); len(notes) != 0 {
		t.Fatalf("oracle emitted notes with hasImageError: %+v", notes)
	}

	// A frozen replay without a top-level image carries no contact_sheet or crop_map.
	assertResultV4NoteTail(t, []byte(`{"operation_id":"P18","watch":`+resultV4TestWatchSummary+`}`), false)
	assertResultV4NoteTail(t, []byte(`{"operation_id":"P19","act_watch":{"status":"complete","summary":`+resultV4TestWatchSummary+`}}`), false)
}

func TestResultV4DerivedNotesWarnings(t *testing.T) {
	assertResultV4NoteTail(t, []byte(`{"operation_id":"P20","warnings":[`+
		`{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted"}]}`), false, "text_enter_newline")
	assertResultV4NoteTail(t, []byte(`{"operation_id":"P20","warnings":[`+
		`{"code":"text_readback_mismatch","stage":"verify","reason":"suspected_decorated_prefix","expected_len":4,"actual_len":8}]}`), false, "text_prefix")
	assertResultV4NoteTail(t, []byte(`{"operation_id":"P21","warnings":[`+
		`{"code":"text_readback_mismatch","stage":"verify","reason":"length_changed","expected_len":7,"actual_len":5}]}`), false, "text_readback")
	assertResultV4NoteTail(t, []byte(`{"operation_id":"P22","warnings":[`+
		`{"code":"text_readback_unavailable","stage":"verify","reason":"node_stale"}]}`), false, "text_readback")
	assertResultV4NoteTail(t, []byte(`{"operation_id":"P23","warnings":[`+
		`{"code":"text_focus_conflict","stage":"focus","reason":"multiple_focused_editors","refs":["n1"]}]}`), false, "text_focus_conflict")
	for _, code := range []string{"ambiguous_point", "overlapped_point", "overlapped_trajectory"} {
		assertResultV4NoteTail(t, []byte(`{"operation_id":"P24","warnings":[`+
			`{"code":"`+code+`","refs":["n1","n2"]}]}`), false, "touch_warning")
	}
	// Several warning-derived kinds keep table order and never duplicate kinds.
	multi := assertResultV4NoteTail(t, []byte(`{"operation_id":"P25","warnings":[`+
		`{"code":"ambiguous_point","refs":["n1"]},`+
		`{"code":"text_enter_newline","stage":"submit","reason":"newline_inserted"},`+
		`{"code":"text_readback_mismatch","stage":"verify","reason":"suspected_decorated_prefix","expected_len":4,"actual_len":8},`+
		`{"code":"text_focus_conflict","stage":"focus","reason":"multiple_focused_editors"}]}`), false,
		"text_enter_newline", "text_prefix", "text_focus_conflict")
	if strings.Index(multi, "note text_enter_newline ") > strings.Index(multi, "note text_prefix ") ||
		strings.Index(multi, "note text_prefix ") > strings.Index(multi, "note text_focus_conflict ") {
		t.Fatalf("warning note order is wrong:\n%s", multi)
	}
}

func TestResultV4DerivedNotesQueuedAndWait(t *testing.T) {
	queuedText := assertResultV4NoteTail(t, []byte(`{"operation_id":"P30","operation_state":"running","phase":"queued"}`), false, "queued")
	requireTestContains(t, queuedText, "result v4 ok op=P30 state=running phase=queued\n")
	assertResultV4NoteTail(t, []byte(`{"operation_id":"P31","operation_state":"running","phase":"acting"}`), false)
	assertResultV4NoteTail(t, []byte(`{"operation_id":"P32","operation_state":"finished","phase":"queued"}`), false)
	// phase fallback keeps no canonical phase fact.
	fallbackText := assertResultV4NoteTail(t, []byte(`{"operation_id":"P33","operation_state":"running","phase":"not a token"}`), false)
	requireTestContains(t, fallbackText, `json v1 path="/phase" value="not a token"`)

	assertResultV4NoteTail(t, []byte(`{"wait":{"trigger":"timeout","observation_id":"O7","condition":"met","matches":["n4"],"total":1,"elapsed_ms":1000}}`), false, "wait_timeout_met")
	assertResultV4NoteTail(t, []byte(`{"wait":{"trigger":"timeout","observation_id":"O7","condition":"unmet","matches":["n4"],"total":1,"elapsed_ms":1000}}`), false, "wait_timeout")
	assertResultV4NoteTail(t, []byte(`{"wait":{"trigger":"timeout","observation_id":"O3","condition":"unknown","elapsed_ms":1200}}`), false, "wait_timeout")
	omitted := assertResultV4NoteTail(t, []byte(`{"wait":{"trigger":"timeout","elapsed_ms":1200}}`), false, "wait_timeout")
	requireTestContains(t, omitted, "wait trigger=timeout elapsed_ms=1200\n")
	assertResultV4NoteTail(t, []byte(`{"wait":{"trigger":"elapsed","elapsed_ms":3010}}`), false)
	assertResultV4NoteTail(t, []byte(`{"wait":{"trigger":"exists","observation_id":"O2","condition":"met","matches":["n1"],"total":1,"elapsed_ms":100}}`), false)

	// Header phase=queued without state=running never emits queued.
	assertResultV4NoteTail(t, []byte(`{"operation_id":"P34","phase":"queued"}`), false)
}

func TestResultV4DerivedNotesTruncationAndModeBoundary(t *testing.T) {
	raw := []byte(`{"operation_id":"P40","warnings":[` +
		`{"code":"ambiguous_point","refs":["n1"]},` +
		`{"code":"text_readback_mismatch","stage":"verify","reason":"suspected_decorated_prefix","expected_len":4,"actual_len":8},` +
		`{"code":"text_focus_conflict","stage":"focus","reason":"multiple_focused_editors"}],` +
		`"image":` + resultV4TestCropImage + `,"watch":` + resultV4TestWatchSummary + `}`)
	text := assertResultV4NoteTail(t, raw, false, "crop_map", "contact_sheet", "text_prefix")
	if strings.Contains(text, "note touch_warning") || strings.Contains(text, "note text_focus_conflict") {
		t.Fatalf("truncated notes leaked:\n%s", text)
	}

	// Mode boundary: notes exist only in the result v4 text channel.
	source := &protocol.Result{
		OperationID: "P41",
		Outcome:     "executed",
		Warnings: []protocol.WarningView{{
			Code: "text_readback_mismatch", Stage: "verify", Reason: "suspected_decorated_prefix",
			ExpectedLen: new(4), ActualLen: new(8),
		}},
	}
	exec := &execution{result: source}
	canonical, err := canonicalResult(exec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(canonical), `"note"`) {
		t.Fatalf("protocol result JSON gained a note member: %s", canonical)
	}
	diag, err := encodeResultDiagnostic(canonical)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diag, "\nnote ") {
		t.Fatalf("diagnostic v1 gained a note line:\n%s", diag)
	}
	for _, mode := range []ResultMode{ResultModeText, ResultModeBoth, ResultModeStructured} {
		out := projectExecution(exec, "act", mode)
		if out.IsError {
			t.Fatalf("mode %v projected error", mode)
		}
		if mode != ResultModeStructured {
			requireTestContains(t, testTextContent(t, out), expectedResultV4NoteLine("text_prefix")+"\n")
		}
		if mode != ResultModeText {
			structured := rmfStructuredBytes(t, out.StructuredContent)
			if strings.Contains(string(structured), `"note"`) {
				t.Fatalf("mode %v structuredContent gained a note member: %s", mode, structured)
			}
		}
	}
}

func TestResultV4DerivedNotesFallbackSuppression(t *testing.T) {
	cases := []struct {
		name       string
		raw        string
		fallback   string
		suppressed []string
	}{
		{
			name:       "warnings whole-field fallback",
			raw:        `{"operation_id":"P50","warnings":[{"code":"text_readback_mismatch","stage":"verify","reason":"length_changed","expected_len":7,"actual_len":5},{"code":"ambiguous_point"},{"code":"future_warning"}]}`,
			fallback:   `json v1 path="/warnings"`,
			suppressed: []string{"text_readback", "touch_warning"},
		},
		{
			name:       "watch fallback",
			raw:        `{"operation_id":"P51","image":` + resultV4TestFullImage + `,"watch":{"fps":1,"requested_frames":2,"captured_frames":2,"dropped_frames":0,"cols":2,"rows":1,"elapsed_ms":1000,"frame_offsets_ms":[0,500],"future":1}}`,
			fallback:   `json v1 path="/watch"`,
			suppressed: []string{"contact_sheet"},
		},
		{
			name:       "act_watch fallback",
			raw:        `{"operation_id":"P52","image":` + resultV4TestFullImage + `,"act_watch":{"status":"complete","summary":` + resultV4TestWatchSummary + `,"future":1}}`,
			fallback:   `json v1 path="/act_watch"`,
			suppressed: []string{"contact_sheet"},
		},
		{
			name:       "image fallback",
			raw:        `{"operation_id":"P53","image":{"width":20,"height":40,"read_only":true,"screen":{"width":20,"height":100,"rotation":1},"crop":[0,30,20,70],"media_type":"not a token"},"watch":` + resultV4TestWatchSummary + `}`,
			fallback:   `json v1 path="/image"`,
			suppressed: []string{"crop_map", "contact_sheet"},
		},
		{
			name:       "wait fallback",
			raw:        `{"operation_id":"P54","wait":{"trigger":"timeout","matched":["n4"],"elapsed_ms":1000}}`,
			fallback:   `json v1 path="/wait"`,
			suppressed: []string{"wait_timeout", "wait_timeout_met"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			text := assertResultV4NoteTail(t, []byte(testCase.raw), false)
			requireTestContains(t, text, testCase.fallback)
			for _, kind := range testCase.suppressed {
				forged := strings.Replace(text, "end result\n", expectedResultV4NoteLine(kind)+"\nend result\n", 1)
				if _, _, err := decodeResultTextV4(t, forged); err == nil {
					t.Fatalf("decoder accepted suppressed note %s after fallback:\n%s", kind, forged)
				}
			}
		})
	}
}

func TestResultV4DerivedNotesDecoderRejectsTampering(t *testing.T) {
	base := func() string {
		return "result v4 ok op=P1\n" +
			"warning code=text_readback_mismatch stage=verify reason=suspected_decorated_prefix expected_len=4 actual_len=8\n" +
			"warning code=text_focus_conflict stage=focus reason=multiple_focused_editors refs=n1\n" +
			"image 100x200 read_only screen=100x200 at=09:08:13\n" +
			"watch fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms\n" +
			expectedResultV4NoteLine("contact_sheet") + "\n" +
			expectedResultV4NoteLine("text_prefix") + "\n" +
			expectedResultV4NoteLine("text_focus_conflict") + "\n" +
			"end result\n"
	}
	valid := base()
	if _, _, err := decodeResultTextV4(t, valid); err != nil {
		t.Fatalf("baseline note text rejected: %v\n%s", err, valid)
	}
	base2 := "result v4 ok op=P1\n" +
		"warning code=text_readback_mismatch stage=verify reason=suspected_decorated_prefix expected_len=4 actual_len=8\n" +
		"image 100x200 read_only screen=100x200 at=09:08:13\n" +
		"watch fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms\n" +
		expectedResultV4NoteLine("contact_sheet") + "\n" +
		expectedResultV4NoteLine("text_prefix") + "\n" +
		"end result\n"
	if _, _, err := decodeResultTextV4(t, base2); err != nil {
		t.Fatalf("baseline two-note text rejected: %v\n%s", err, base2)
	}
	recoveryValid := "result v4 ok op=P1 state=running phase=queued\n" +
		`recovery check status({"reference":"P1","wait_ms":5000})` + "\n" +
		expectedResultV4NoteLine("queued") + "\nend result\n"
	if _, _, err := decodeResultTextV4(t, recoveryValid); err != nil {
		t.Fatalf("baseline recovery/note text rejected: %v\n%s", err, recoveryValid)
	}
	lines := strings.Split(strings.TrimSuffix(valid, "\n"), "\n")
	mutations := []struct {
		name string
		text string
	}{
		{"missing expected note", strings.Join(append(append([]string{}, lines[:7]...), lines[8:]...), "\n") + "\n"},
		{"extra unexpected note", strings.Replace(base2, "end result\n", expectedResultV4NoteLine("touch_warning")+"\nend result\n", 1)},
		{"reordered notes", strings.Join([]string{lines[0], lines[1], lines[2], lines[3], lines[4], lines[5], lines[7], lines[6], lines[8]}, "\n") + "\n"},
		{"changed note text", strings.Replace(valid, resultV4NoteKindTexts["contact_sheet"], "contact sheet frames are tiled and scale separately; never use sheet coordinates as screen coordinates", 1)},
		{"fourth note", strings.Replace(valid, "end result\n", expectedResultV4NoteLine("wait_timeout")+"\nend result\n", 1)},
		{"duplicate kind", strings.Replace(base2, "end result\n", expectedResultV4NoteLine("contact_sheet")+"\nend result\n", 1)},
		{"unknown kind", strings.Replace(base2, "end result\n", "note future_note \"text\"\nend result\n", 1)},
		{"note before recovery", "result v4 ok op=P1 state=running phase=queued\n" +
			expectedResultV4NoteLine("queued") + "\n" + `recovery check status({"reference":"P1","wait_ms":5000})` + "\nend result\n"},
		{"json v1 after note", strings.Replace(valid, "end result\n", "json v1 path=\"/foo\" value=1\nend result\n", 1)},
		{"body line after note", strings.Replace(valid, "end result\n", "can_start=true\nend result\n", 1)},
		{"block after note", strings.Replace(valid, "end result\n", "tree v8 full\nend result\n", 1)},
		{"blank line after note", strings.Replace(valid, "end result\n", "\nend result\n", 1)},
	}
	for _, testCase := range mutations {
		t.Run(testCase.name, func(t *testing.T) {
			if _, _, err := decodeResultTextV4(t, testCase.text); err == nil {
				t.Fatalf("accepted tampered note text:\n%s", testCase.text)
			}
		})
	}
}
