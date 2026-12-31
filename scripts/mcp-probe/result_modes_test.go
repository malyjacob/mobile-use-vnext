package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

// probeNoteLine formats one controlled canonical note line for fixtures.
func probeNoteLine(kind string) string {
	encoded, err := json.Marshal(resultV4NoteTexts[kind])
	if err != nil {
		panic(err)
	}
	return "note " + kind + " " + string(encoded)
}

func TestParseResultMode(t *testing.T) {
	for _, mode := range []string{resultModeBoth, resultModeText, resultModeStructured} {
		if actual, ok := parseResultMode(mode); !ok || actual != mode {
			t.Fatalf("parseResultMode(%q) = %q, %v", mode, actual, ok)
		}
	}
	for _, value := range []string{"", "BOTH", "json", " both", "text "} {
		if actual, ok := parseResultMode(value); ok || actual != "" {
			t.Fatalf("parseResultMode(%q) = %q, %v", value, actual, ok)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestHTTPResultModeHeader(t *testing.T) {
	var seenAuthorization string
	var seenMode string
	client := &http.Client{Transport: &bearerTransport{
		base: roundTripFunc(func(request *http.Request) (*http.Response, error) {
			seenAuthorization = request.Header.Get("Authorization")
			seenMode = request.Header.Get(resultModeHeader)
			return &http.Response{
				StatusCode: http.StatusNoContent,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    request,
			}, nil
		}),
		token:      "private-token",
		resultMode: resultModeStructured,
	}}
	request, err := http.NewRequest(http.MethodPost, "http://127.0.0.1/mcp", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if seenAuthorization != "Bearer private-token" {
		t.Fatalf("authorization header = %q", seenAuthorization)
	}
	if seenMode != resultModeStructured {
		t.Fatalf("result mode header = %q", seenMode)
	}
}

func TestProjectResultModes(t *testing.T) {
	payload := map[string]any{
		"operation_id": "P7391_1",
		"outcome":      outcomeExecuted,
		"session": map[string]any{
			"origin": "P7391_1", "state": sessionActive, "mode": "virtual",
		},
	}
	text := fakeResultText(payload, false)
	image := &sdk.ImageContent{Data: testJPEG(4096), MIMEType: imageJPEG}

	t.Run("both", func(t *testing.T) {
		projected, failure := project(&sdk.CallToolResult{
			Content: []sdk.Content{
				&sdk.TextContent{Text: text},
				image,
			},
			StructuredContent: payload,
		}, resultModeBoth)
		if failure != nil {
			t.Fatalf("project: %v", failure.reason)
		}
		if projected.view.OperationID != "P7391_1" || len(projected.images) != 1 {
			t.Fatalf("unexpected projection: %+v", projected.view)
		}
	})

	t.Run("text", func(t *testing.T) {
		projected, failure := project(&sdk.CallToolResult{
			Content: []sdk.Content{
				&sdk.TextContent{Text: text},
				image,
			},
		}, resultModeText)
		if failure != nil {
			t.Fatalf("project: %v", failure.reason)
		}
		if projected.view.OperationID != "P7391_1" || len(projected.structured) != 0 ||
			len(projected.images) != 1 || !projected.textOnly {
			t.Fatalf("unexpected projection: %+v", projected)
		}
	})

	t.Run("structured success", func(t *testing.T) {
		projected, failure := project(&sdk.CallToolResult{
			Content:           []sdk.Content{},
			StructuredContent: payload,
		}, resultModeStructured)
		if failure != nil {
			t.Fatalf("project: %v", failure.reason)
		}
		if projected.view.OperationID != "P7391_1" || len(projected.texts) != 0 {
			t.Fatalf("unexpected projection: %+v", projected)
		}
	})

	t.Run("structured success with image", func(t *testing.T) {
		projected, failure := project(&sdk.CallToolResult{
			Content:           []sdk.Content{image},
			StructuredContent: payload,
		}, resultModeStructured)
		if failure != nil {
			t.Fatalf("project: %v", failure.reason)
		}
		if len(projected.texts) != 0 || len(projected.images) != 1 {
			t.Fatalf("unexpected projection: %+v", projected)
		}
	})

	t.Run("structured error", func(t *testing.T) {
		errorPayload := map[string]any{
			"error": map[string]any{"code": "invalid_request"},
		}
		projected, failure := project(&sdk.CallToolResult{
			Content: []sdk.Content{
				&sdk.TextContent{Text: fakeDiagnosticText(errorPayload)},
			},
			StructuredContent: errorPayload,
			IsError:           true,
		}, resultModeStructured)
		if failure != nil {
			t.Fatalf("project: %v", failure.reason)
		}
		if projected.view.Error == nil || projected.view.Error.Code != "invalid_request" {
			t.Fatalf("unexpected projection: %+v", projected.view)
		}
	})
}

// qualityProjected builds one probe projection from a hand-written observation
// object. The expected values stay literals in each case table.
func qualityProjected(t *testing.T, observation string) *callResult {
	t.Helper()
	body := `{"observation":` + observation + `}`
	object, err := exactObject([]byte(body))
	if err != nil {
		t.Fatalf("observation fixture: %v", err)
	}
	var view resultView
	if err := json.Unmarshal([]byte(body), &view); err != nil {
		t.Fatalf("observation fixture: %v", err)
	}
	return &callResult{object: object, structured: []byte(body), view: view}
}

func TestCheckObservationQuality(t *testing.T) {
	cases := []struct {
		name        string
		observation string
		reason      string
	}{
		{
			name:        "stable sampled",
			observation: `{"status":"complete","quality":{"state":"stable","samples":2,"stop_reason":"stable"}}`,
		},
		{
			name:        "unknown not sampled zero",
			observation: `{"status":"complete","quality":{"state":"unknown","samples":0,"stop_reason":"not_sampled"}}`,
		},
		{
			name:        "unknown budget one sample",
			observation: `{"quality":{"state":"unknown","samples":1,"stop_reason":"budget"}}`,
		},
		{
			name:        "missing quality",
			observation: `{"status":"complete"}`,
			reason:      "observation_quality_missing",
		},
		{
			name:        "explicit null quality",
			observation: `{"quality":null}`,
			reason:      "observation_quality_missing",
		},
		{
			name:        "missing samples member",
			observation: `{"quality":{"state":"stable","stop_reason":"stable"}}`,
			reason:      "observation_quality_member_missing",
		},
		{
			name:        "invalid state",
			observation: `{"quality":{"state":"moving","samples":2,"stop_reason":"stable"}}`,
			reason:      "observation_quality_state_invalid",
		},
		{
			name:        "negative samples",
			observation: `{"quality":{"state":"stable","samples":-1,"stop_reason":"stable"}}`,
			reason:      "observation_quality_samples_invalid",
		},
		{
			name:        "invalid stop reason",
			observation: `{"quality":{"state":"stable","samples":2,"stop_reason":"settled"}}`,
			reason:      "observation_quality_stop_reason_invalid",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			projected := qualityProjected(t, testCase.observation)
			failure := checkObservationQuality(projected, projected.view.Observation)
			if testCase.reason == "" {
				if failure != nil {
					t.Fatalf("valid quality rejected: %s", failure.reason)
				}
				return
			}
			if failure == nil || failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
	t.Run("missing observation", func(t *testing.T) {
		projected := qualityProjected(t, `{"status":"complete"}`)
		if failure := checkObservationQuality(projected, nil); failure == nil ||
			failure.reason != "post_observation_missing" {
			t.Fatalf("failure = %v", failure)
		}
	})
	t.Run("text default omission", func(t *testing.T) {
		projected := &callResult{
			textOnly: true,
			texts:    []string{"result v4 ok\nobs O7391_1 at=22:08:55\nend result\n"},
			object: map[string]any{
				"observation": map[string]any{
					"status": observationComplete, "id": "O7391_1",
				},
			},
			view: resultView{Observation: &observationView{
				Status: observationComplete, ID: "O7391_1",
			}},
		}
		if failure := checkObservationQuality(projected, projected.view.Observation); failure != nil {
			t.Fatalf("default omission rejected: %s", failure.reason)
		}
	})
}

// TestCheckQualityTextLine proves the v4 text projection never carries a
// quality token, regardless of the structured value.
func TestCheckQualityTextLine(t *testing.T) {
	clean := &callResult{
		textOnly: true,
		texts: []string{
			"result v4 ok\nobs O7391_1 at=22:08:55\nend result\n",
		},
		object: map[string]any{
			"observation": map[string]any{"id": "O7391_1"},
		},
		view: resultView{Observation: &observationView{ID: "O7391_1"}},
	}
	if failure := checkQualityTextLine(clean); failure != nil {
		t.Fatalf("quality omission rejected: %s", failure.reason)
	}
	present := &callResult{
		textOnly: true,
		texts: []string{
			"result v4 ok\nobs O7391_1 quality=unstable(max_samples)\nend result\n",
		},
		object: map[string]any{
			"observation": map[string]any{"id": "O7391_1"},
		},
		view: resultView{Observation: &observationView{ID: "O7391_1"}},
	}
	if failure := checkQualityTextLine(present); failure == nil ||
		failure.reason != "text_line_unexpected" {
		t.Fatalf("quality token = %v, want text_line_unexpected", failure)
	}
}

func TestCheckScrollEffect(t *testing.T) {
	cases := []struct {
		name     string
		textOnly bool
		effect   *effectView
		object   map[string]any
		scroll   bool
		reason   string
	}{
		{
			name: "text omits effect", textOnly: true,
			object: map[string]any{"observation": map[string]any{"id": "O1"}},
			scroll: true, reason: "scroll_effect_missing",
		},
		{
			name: "text carries observed effect", textOnly: true,
			object: map[string]any{
				"effect":      map[string]any{"state": "observed"},
				"observation": map[string]any{"id": "O1"},
			},
			scroll: true,
		},
		{
			name: "text carries not observed effect", textOnly: true,
			object: map[string]any{
				"effect":      map[string]any{"state": "not_observed"},
				"observation": map[string]any{"id": "O1"},
			},
			scroll: true,
		},
		{
			name: "text carries unknown effect", textOnly: true,
			object: map[string]any{"effect": map[string]any{"state": "unknown"}},
			scroll: true,
		},
		{
			name: "text effect state missing", textOnly: true,
			object: map[string]any{"effect": map[string]any{}},
			scroll: true, reason: "text_effect_state_invalid",
		},
		{
			name: "text carries future state", textOnly: true,
			object: map[string]any{"effect": map[string]any{"state": "moved"}},
			scroll: true, reason: "scroll_effect_state_invalid",
		},
		{
			name: "text effect state empty", textOnly: true,
			object: map[string]any{"effect": map[string]any{"state": ""}},
			scroll: true, reason: "text_effect_state_invalid",
		},
		{
			name: "text effect is not an object", textOnly: true,
			object: map[string]any{"effect": "observed"},
			scroll: true, reason: "text_effect_state_invalid",
		},
		{
			name: "text non-scroll carries effect", textOnly: true,
			object: map[string]any{"effect": map[string]any{"state": "observed"}},
			reason: "effect_on_non_scroll",
		},
		{name: "scroll observed", effect: &effectView{State: "observed"}, scroll: true},
		{name: "scroll not observed", effect: &effectView{State: "not_observed"}, scroll: true},
		{name: "scroll unknown", effect: &effectView{State: "unknown"}, scroll: true},
		{name: "scroll missing", scroll: true, reason: "scroll_effect_missing"},
		{
			name: "scroll invalid state", effect: &effectView{State: "moved"},
			scroll: true, reason: "scroll_effect_state_invalid",
		},
		{name: "key has no effect"},
		{
			name: "key carries effect", effect: &effectView{State: "observed"},
			reason: "effect_on_non_scroll",
		},
		{
			name:   "key carries explicit null effect",
			object: map[string]any{"effect": nil},
			reason: "effect_on_non_scroll",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			failure := checkScrollEffect(&callResult{
				textOnly: testCase.textOnly,
				view:     resultView{Effect: testCase.effect},
				object:   testCase.object,
			}, testCase.scroll)
			if testCase.reason == "" {
				if failure != nil {
					t.Fatalf("valid effect rejected: %s", failure.reason)
				}
				return
			}
			if failure == nil || failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
}

func TestResultV4EffectLine(t *testing.T) {
	legal := []struct {
		name  string
		text  string
		state string
	}{
		{
			name:  "observed",
			text:  "result v4 ok\neffect=observed\nend result\n",
			state: "observed",
		},
		{
			name:  "not observed",
			text:  "result v4 ok\neffect=not_observed\nend result\n",
			state: "not_observed",
		},
		{
			name:  "json fallback observed",
			text:  "result v4 ok\njson v1 path=\"/effect\" value={\"state\":\"observed\"}\nend result\n",
			state: "observed",
		},
		{
			name: "effect leads the control scalars",
			text: "result v4 ok\neffect=observed\n" +
				"text_input write=executed submit=executed\ntarget_reference=n1\nend result\n",
			state: "observed",
		},
		{
			name:  "future legal token",
			text:  "result v4 ok\neffect=future_state\nend result\n",
			state: "future_state",
		},
		{
			name:  "unknown line",
			text:  "result v4 ok\neffect=unknown\nend result\n",
			state: "unknown",
		},
		{
			name:  "unknown fallback",
			text:  "result v4 ok\njson v1 path=\"/effect\" value={\"state\":\"unknown\"}\nend result\n",
			state: "unknown",
		},
	}
	for _, testCase := range legal {
		t.Run("legal/"+testCase.name, func(t *testing.T) {
			decoded, failure := decodeResultText(testCase.text)
			if failure != nil {
				t.Fatalf("decode: %s %v", failure.reason, failure.fields)
			}
			state, found := lookupPath(decoded.object, []string{"effect", "state"})
			if !found || state != testCase.state {
				t.Fatalf("effect state = %v/%v, want %s", state, found, testCase.state)
			}
		})
	}
	rejected := []struct {
		name   string
		text   string
		reason string
	}{
		{
			name:   "empty token",
			text:   "result v4 ok\neffect=\nend result\n",
			reason: "text_result_value_invalid",
		},
		{
			name:   "non-token value",
			text:   "result v4 ok\neffect=observed extra\nend result\n",
			reason: "text_result_value_invalid",
		},
		{
			name:   "duplicate line",
			text:   "result v4 ok\neffect=observed\neffect=not_observed\nend result\n",
			reason: "text_result_path_duplicate",
		},
		{
			name:   "duplicate fallback after line",
			text:   "result v4 ok\neffect=observed\njson v1 path=\"/effect\" value={\"state\":\"observed\"}\nend result\n",
			reason: "text_result_path_duplicate",
		},
		{
			name:   "after text input",
			text:   "result v4 ok\ntext_input write=executed submit=executed\neffect=observed\nend result\n",
			reason: "text_result_order_invalid",
		},
		{
			name:   "after target reference",
			text:   "result v4 ok\ntarget_reference=n1\neffect=observed\nend result\n",
			reason: "text_result_order_invalid",
		},
	}
	for _, testCase := range rejected {
		t.Run("rejected/"+testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(testCase.text); failure == nil ||
				failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
}

// TestResultV4RejectsQuality keeps the discovery/text quality gate independent
// of the effect projection: quality never becomes a readable token or fallback.
func TestResultV4RejectsQuality(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		reason string
	}{
		{
			name:   "quality token",
			text:   "result v4 ok\nobs O4821_85 quality=unstable(max_samples)\nend result\n",
			reason: "text_result_obs_quality_present",
		},
		{
			name: "quality fallback",
			text: "result v4 ok\n" +
				"json v1 path=\"/observation\" value={\"quality\":{\"state\":\"stable\",\"samples\":1,\"stop_reason\":\"stable\"}}\n" +
				"end result\n",
			reason: "text_result_obs_quality_present",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(testCase.text); failure == nil ||
				failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
}

func TestProjectQualityAndEffectChannels(t *testing.T) {
	observation := map[string]any{
		"status": observationComplete,
		"id":     "O4821_85",
		"quality": map[string]any{
			"state": "stable", "samples": 2, "stop_reason": "stable",
		},
		"tree": map[string]any{
			"format": treeFull, "scope": "reported_visible_with_context",
			"view": "compact",
			// A real service always sends the complete tree, so the readable block
			// can be compared with its canonical projection.
			"root": compactNode("n1", "root", []any{0, 0, 1080, 2400}, nil, nil, nil),
		},
	}
	payload := map[string]any{
		"operation_id": "P7391_12",
		"outcome":      outcomeExecuted,
		"effect":       map[string]any{"state": "observed"},
		"observation":  observation,
	}
	text := fakeResultText(payload, false)

	for _, mode := range []string{resultModeBoth, resultModeText, resultModeStructured} {
		t.Run(mode, func(t *testing.T) {
			result := &sdk.CallToolResult{}
			switch mode {
			case resultModeText:
				result.Content = []sdk.Content{&sdk.TextContent{Text: text}}
			case resultModeStructured:
				result.Content = []sdk.Content{}
				result.StructuredContent = payload
			default:
				result.Content = []sdk.Content{&sdk.TextContent{Text: text}}
				result.StructuredContent = payload
			}
			projected, failure := project(result, mode)
			if failure != nil {
				t.Fatalf("project: %s", failure.reason)
			}
			if mode == resultModeText {
				if projected.view.Effect == nil || projected.view.Effect.State != "observed" {
					t.Fatalf("text effect = %+v, want observed", projected.view.Effect)
				}
				if !textEffectLine(projected, "observed") {
					t.Fatal("text effect line missing")
				}
				if projected.view.Observation.Quality != nil {
					t.Fatalf("text quality = %+v, want omitted",
						projected.view.Observation.Quality)
				}
				if failure := checkQualityTextLine(projected); failure != nil {
					t.Fatalf("text quality line: %s", failure.reason)
				}
				return
			}
			if projected.view.Effect == nil || projected.view.Effect.State != "observed" {
				t.Fatalf("effect = %+v", projected.view.Effect)
			}
			quality := projected.view.Observation.Quality
			if quality == nil || quality.State != "stable" || quality.Samples != 2 ||
				quality.StopReason != "stable" {
				t.Fatalf("quality = %+v", quality)
			}
			if mode == resultModeBoth {
				if !textEffectLine(projected, "observed") {
					t.Fatal("both text effect line missing")
				}
				if failure := checkQualityTextLine(projected); failure != nil {
					t.Fatalf("both text quality: %s", failure.reason)
				}
			}
		})
	}

	t.Run("both mode rejects definite effect omitted from text", func(t *testing.T) {
		withoutEffect := "result v4 ok\nobs O4821_85\nend result\n"
		result := &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: withoutEffect}},
			StructuredContent: payload,
		}
		if _, failure := project(result, resultModeBoth); failure == nil ||
			failure.reason != "both_mode_effect_mismatch" {
			t.Fatalf("failure = %v, want both_mode_effect_mismatch", failure)
		}
	})

	t.Run("both mode rejects mismatched definite effect", func(t *testing.T) {
		mismatched := "result v4 ok\neffect=not_observed\nobs O4821_85\nend result\n"
		result := &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: mismatched}},
			StructuredContent: payload,
		}
		if _, failure := project(result, resultModeBoth); failure == nil ||
			failure.reason != "both_mode_object_mismatch" {
			t.Fatalf("failure = %v, want both_mode_object_mismatch", failure)
		}
	})

	t.Run("both mode rejects readable effect against unknown", func(t *testing.T) {
		unknownPayload := map[string]any{
			"operation_id": "P7391_12",
			"outcome":      outcomeExecuted,
			"effect":       map[string]any{"state": "unknown"},
			"observation":  observation,
		}
		withEffect := "result v4 ok\neffect=observed\nobs O4821_85\nend result\n"
		result := &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: withEffect}},
			StructuredContent: unknownPayload,
		}
		if _, failure := project(result, resultModeBoth); failure == nil ||
			failure.reason != "both_mode_object_mismatch" {
			t.Fatalf("value mismatch: %v", failure)
		}
		result.Content = []sdk.Content{&sdk.TextContent{Text: "result v4 ok\nobs O4821_85\nend result\n"}}
		if _, failure := project(result, resultModeBoth); failure == nil || failure.reason != "both_mode_effect_mismatch" {
			t.Fatalf("missing unknown: %v", failure)
		}
	})

	t.Run("both mode rejects readable quality", func(t *testing.T) {
		withQuality := "result v4 ok\n" +
			"obs O4821_85 quality=unstable(max_samples)\nend result\n"
		result := &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: withQuality}},
			StructuredContent: payload,
		}
		if _, failure := project(result, resultModeBoth); failure == nil ||
			failure.reason != "text_result_obs_quality_present" {
			t.Fatalf("failure = %v, want text_result_obs_quality_present", failure)
		}
	})
}

func TestProjectEffectChannels(t *testing.T) {
	for _, state := range []string{"observed", "not_observed", "unknown"} {
		t.Run(state, func(t *testing.T) {
			payload := map[string]any{
				"operation_id": "P7391_12",
				"outcome":      outcomeExecuted,
				"effect":       map[string]any{"state": state},
			}
			text := fakeResultText(payload, false)
			projected, failure := project(&sdk.CallToolResult{
				Content: []sdk.Content{&sdk.TextContent{Text: text}},
			}, resultModeText)
			if failure != nil {
				t.Fatalf("text project: %s %v", failure.reason, failure.fields)
			}
			if projected.view.Effect == nil || projected.view.Effect.State != state {
				t.Fatalf("text effect = %+v, want %s", projected.view.Effect, state)
			}
			if !textEffectLine(projected, state) {
				t.Fatalf("text effect line = missing, want effect=%s", state)
			}
			if _, present := projected.object["effect"]; !present {
				t.Fatal("text object omits definite effect")
			}
			if _, failure := project(&sdk.CallToolResult{
				Content:           []sdk.Content{&sdk.TextContent{Text: text}},
				StructuredContent: payload,
			}, resultModeBoth); failure != nil {
				t.Fatalf("both project: %s %v", failure.reason, failure.fields)
			}
		})
	}
}

func TestProjectResultModeViolations(t *testing.T) {
	payload := map[string]any{"operation_id": "P7391_1"}
	text := fakeResultText(payload, false)
	cases := []struct {
		name   string
		mode   string
		result *sdk.CallToolResult
		reason string
	}{
		{
			name: "text has structured",
			mode: resultModeText,
			result: &sdk.CallToolResult{
				Content:           []sdk.Content{&sdk.TextContent{Text: text}},
				StructuredContent: payload,
			},
			reason: "text_mode_has_structured_content",
		},
		{
			name: "text missing trailer",
			mode: resultModeText,
			result: &sdk.CallToolResult{
				Content: []sdk.Content{&sdk.TextContent{
					Text: strings.TrimSuffix(text, "end result\n"),
				}},
			},
			reason: "text_result_unterminated",
		},
		{
			name: "structured has full text",
			mode: resultModeStructured,
			result: &sdk.CallToolResult{
				Content:           []sdk.Content{&sdk.TextContent{Text: text}},
				StructuredContent: payload,
			},
			reason: "structured_mode_has_result_text",
		},
		{
			name: "structured null content",
			mode: resultModeStructured,
			result: &sdk.CallToolResult{
				StructuredContent: payload,
			},
			reason: "structured_mode_content_null",
		},
		{
			name: "structured error is not diagnostic",
			mode: resultModeStructured,
			result: &sdk.CallToolResult{
				Content:           []sdk.Content{&sdk.TextContent{Text: text}},
				StructuredContent: payload,
				IsError:           true,
			},
			reason: "diagnostic_text_header_invalid",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := project(testCase.result, testCase.mode); failure == nil ||
				failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
}

func TestProjectBothPreservesTreeMetadata(t *testing.T) {
	fullRoot := compactNode("n1", "root", []any{0, 0, 1080, 2400}, nil, nil, nil)
	fullPayload := map[string]any{
		"operation_id": "P4821_1",
		"observation": map[string]any{
			"status": observationComplete,
			"id":     "O4821_1",
			"tree": map[string]any{
				"format": treeFull,
				"scope":  "reported_visible_with_context",
				"view":   "compact",
				"root":   fullRoot,
			},
		},
	}
	fullText := "result v4 ok op=P4821_1\nobs O4821_1\n\n" +
		"tree v8 full\n\nn1 root 0,0,1080,2400\nend tree\nend result\n"
	fullResult := &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: fullText}},
		StructuredContent: fullPayload,
	}
	if _, failure := project(fullResult, resultModeBoth); failure != nil {
		t.Fatalf("matching full metadata rejected: %s %v", failure.reason, failure.fields)
	}

	extraMetadata := map[string]any{
		"operation_id": fullPayload["operation_id"],
		"observation": map[string]any{
			"status": observationComplete,
			"id":     "O4821_1",
			"tree": map[string]any{
				"format": treeFull,
				"scope":  "reported_visible_with_context",
				"view":   "compact",
				"root":   fullRoot,
				"extra":  "must-compare",
			},
		},
	}
	fullResult.StructuredContent = extraMetadata
	if _, failure := project(fullResult, resultModeBoth); failure == nil ||
		failure.reason != "both_mode_object_mismatch" {
		t.Fatalf("extra structured metadata = %v, want both_mode_object_mismatch", failure)
	}

	deltaPayload := map[string]any{
		"operation_id": "P4821_2",
		"observation": map[string]any{
			"status": observationComplete,
			"id":     "O4821_2",
			"tree": map[string]any{
				"format": treeDelta,
				"base":   "O4821_1",
				"view":   "compact",
			},
		},
	}
	deltaText := "result v4 ok op=P4821_2\nobs O4821_2\n\n" +
		"tree v8 delta base=O4821_1\n\nend tree\nend result\n"
	deltaResult := &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: deltaText}},
		StructuredContent: deltaPayload,
	}
	if _, failure := project(deltaResult, resultModeBoth); failure != nil {
		t.Fatalf("matching full base rejected: %s %v", failure.reason, failure.fields)
	}

	deltaPayload["observation"].(map[string]any)["tree"].(map[string]any)["base"] = "O4821_9"
	if _, failure := project(deltaResult, resultModeBoth); failure == nil ||
		failure.reason != "both_mode_object_mismatch" {
		t.Fatalf("base metadata mismatch = %v, want both_mode_object_mismatch", failure)
	}
}

func TestDecodeResultTextContentBlocks(t *testing.T) {
	payload := map[string]any{
		"app": map[string]any{
			"kind": "find",
			"items": []any{map[string]any{
				"name": "设置", "package": "com.android.settings", "future": true,
			}},
			"total": 1, "truncated": false, "captured_at": "2026-01-01T00:00:00Z",
			"future": "kept",
		},
		"shell": map[string]any{
			"termination": "exited",
			"exit_code":   0,
			"output":      "first\r\nsecond\n",
			"truncated":   false,
		},
		"diagnosis": map[string]any{
			"summary": "fixture",
			"issues":  []any{},
			"timeline": []any{map[string]any{
				"at": "2026-01-01T00:00:00Z", "phase": "observe", "code": "complete", "future": true,
			}},
			"coverage": "original_record", "truncated": false,
		},
	}
	decoded, failure := decodeResultText(fakeResultText(payload, false))
	if failure != nil {
		t.Fatalf("decodeResultText: %v %v", failure.reason, failure.fields)
	}
	if decoded.view.App == nil || decoded.view.App.Kind != "find" ||
		!decoded.view.App.HasItems || len(decoded.view.App.Items) != 1 ||
		decoded.view.App.Items[0].Package != "com.android.settings" {
		t.Fatalf("app projection = %+v", decoded.view.App)
	}
	if decoded.view.Shell == nil || decoded.view.Shell.Output == nil ||
		*decoded.view.Shell.Output != "first\r\nsecond\n" {
		t.Fatalf("shell projection = %+v", decoded.view.Shell)
	}
	if decoded.view.Diagnosis == nil || len(decoded.view.Diagnosis.Timeline) != 1 {
		t.Fatalf("timeline projection = %+v", decoded.view.Diagnosis)
	}
	appItem, _ := lookupPath(decoded.object, []string{"app", "items", "0"})
	appObject, _ := appItem.(map[string]any)
	eventItem, _ := lookupPath(decoded.object, []string{"diagnosis", "timeline", "0"})
	eventObject, _ := eventItem.(map[string]any)
	if appObject["future"] != true || eventObject["future"] != true {
		t.Fatal("complete item/event JSON was not preserved")
	}
	if value, ok := lookupPath(decoded.object, []string{"app", "future"}); !ok || value != "kept" {
		t.Fatalf("unknown app member = %#v, %v", value, ok)
	}
}

func TestDecodeResultTextEmptyDeltaWithWait(t *testing.T) {
	text := "result v4 ok op=P7391_3 phase=finished\n" +
		"obs O4821_9 at=22:08:55\n" +
		"\n" +
		"tree v8 delta base=O4821_8\n" +
		"\n" +
		"end tree\n" +
		"wait trigger=timeout observation=O4821_9 condition=met matches=[n3 n8] total=2 elapsed_ms=1000\n" +
		probeNoteLine("wait_timeout_met") + "\n" +
		"end result\n"
	decoded, failure := decodeResultText(text)
	if failure != nil {
		t.Fatalf("empty delta with wait rejected: %s %v", failure.reason, failure.fields)
	}
	if decoded.view.Wait == nil || decoded.view.Wait.Trigger != "timeout" || decoded.view.Wait.ObservationID != "O4821_9" ||
		len(decoded.view.Wait.Matches) != 2 ||
		decoded.view.Wait.Matches[0] != "n3" || decoded.view.Wait.Matches[1] != "n8" ||
		decoded.view.Wait.ElapsedMS != 1000 {
		t.Fatalf("wait projection = %+v", decoded.view.Wait)
	}
}

func TestDecodeResultTextEmptyInspection(t *testing.T) {
	text := "result v4 ok\n" +
		"\n" +
		"inspect v5 scope=target observation=O1 revision=1 captured_at=22:00:00 " +
		"tree_scope=reported_visible_with_context view=detailed " +
		"matches=0 total=0 truncated=false nodes=0 entries=0\n" +
		"\n" +
		"end inspect\n" +
		"end result\n"
	decoded, failure := decodeResultText(text)
	if failure != nil {
		t.Fatalf("empty inspection rejected: %s %v", failure.reason, failure.fields)
	}
	if decoded.view.Inspection == nil || decoded.view.Inspection.Scope != "target" ||
		decoded.view.Inspection.ObservationID != "O1" ||
		decoded.view.Inspection.Revision != 1 {
		t.Fatalf("inspection projection = %+v", decoded.view.Inspection)
	}
}

// TestDecodeResultTextHeaderGrammar pins the complete v4 header grammar and its
// rejection cases.
func TestDecodeResultTextHeaderGrammar(t *testing.T) {
	accepted := []struct {
		text   string
		header resultHeader
	}{
		{
			text:   "result v4 ok\nend result\n",
			header: resultHeader{Ok: true},
		},
		{
			text: "result v4 ok op=P7391_1 state=running outcome=executed phase=post_observation_failed\nend result\n",
			header: resultHeader{
				Ok: true, OperationID: "P7391_1", State: "running", Outcome: "executed",
				HasOutcome: true, Phase: "post_observation_failed",
			},
		},
		{
			text:   "result v4 err outcome=not_executed phase=admission\nend result\n",
			header: resultHeader{Outcome: "not_executed", HasOutcome: true, Phase: "admission"},
		},
		{
			// An error result always keeps its outcome explicit, even for the
			// conventionally successful value.
			text:   "result v4 err outcome=executed\nend result\n",
			header: resultHeader{Outcome: "executed", HasOutcome: true},
		},
	}
	for _, testCase := range accepted {
		decoded, failure := decodeResultText(testCase.text)
		if failure != nil {
			t.Fatalf("valid header rejected: %s %v", failure.reason, failure.fields)
		}
		if decoded.header != testCase.header {
			t.Fatalf("header = %+v, want %+v", decoded.header, testCase.header)
		}
	}
	rejected := []struct {
		name   string
		text   string
		reason string
	}{
		{"v3 header", "result v3 is_error=false\nend result\n", "text_result_header_invalid"},
		{"missing status", "result v4\nend result\n", "text_result_header_invalid"},
		{"unknown status", "result v4 maybe\nend result\n", "text_result_header_invalid"},
		{"duplicate op", "result v4 ok op=P1 op=P2\nend result\n", "text_result_header_field_invalid"},
		{"out of order", "result v4 ok outcome=uncertain op=P1\nend result\n", "text_result_header_field_invalid"},
		{"empty value", "result v4 ok op=\nend result\n", "text_result_header_field_invalid"},
		{"explicit executed", "result v4 ok outcome=executed\nend result\n", "text_result_outcome_redundant"},
		{"double space", "result v4  ok\nend result\n", "text_result_header_invalid"},
		{"bare cr", "result v4 ok\r\nend result\n", "text_result_naked_cr"},
		{"extra blank", "result v4 ok\n\n\nend result\n", "text_result_blank_invalid"},
	}
	for _, testCase := range rejected {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(testCase.text); failure == nil ||
				failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
}

// TestDecodeResultTextObsLine pins the obs line grammar, including the empty
// line ban and the conditional screen/rotation rules.
func TestDecodeResultTextObsLine(t *testing.T) {
	accepted := []struct {
		name     string
		text     string
		status   string
		id       string
		rotation int
	}{
		{
			name:   "minimal with id",
			text:   "result v4 ok\nobs O4821_85\nend result\n",
			status: observationComplete,
			id:     "O4821_85",
		},
		{
			name:   "explicit complete without id",
			text:   "result v4 ok\nobs status=complete\nend result\n",
			status: observationComplete,
		},
		{
			name:   "failed without id",
			text:   "result v4 ok\nobs status=failed missing=tree\nend result\n",
			status: "failed",
		},
		{
			name:     "rotation without screen",
			text:     "result v4 ok\nobs O4821_85 rot=2\nend result\n",
			status:   observationComplete,
			id:       "O4821_85",
			rotation: 2,
		},
		{
			name: "full fields",
			text: "result v4 ok\n" +
				"obs O4821_85 fg=tv.danmaku.bili#177 at=22:08:55 rot=1 missing=tree,image\n" +
				"end result\n",
			status:   observationComplete,
			id:       "O4821_85",
			rotation: 1,
		},
	}
	for _, testCase := range accepted {
		t.Run(testCase.name, func(t *testing.T) {
			decoded, failure := decodeResultText(testCase.text)
			if failure != nil {
				t.Fatalf("valid obs rejected: %s %v", failure.reason, failure.fields)
			}
			if decoded.view.Observation == nil || decoded.view.Observation.Status != testCase.status ||
				decoded.view.Observation.ID != testCase.id {
				t.Fatalf("observation = %+v", decoded.view.Observation)
			}
			if testCase.rotation != 0 {
				if decoded.view.Observation.Screen == nil ||
					decoded.view.Observation.Screen.Rotation != testCase.rotation {
					t.Fatalf("screen = %+v", decoded.view.Observation.Screen)
				}
			}
		})
	}
	rejected := []struct {
		name   string
		text   string
		reason string
	}{
		{"bare obs", "result v4 ok\nobs\nend result\n", "text_result_obs_empty"},
		{"complete with id", "result v4 ok\nobs O4821_85 status=complete\nend result\n", "text_result_obs_status_redundant"},
		{"default quality", "result v4 ok\nobs O4821_85 quality=stable(stable)\nend result\n", "text_result_obs_quality_present"},
		{"non-default quality", "result v4 ok\nobs O4821_85 quality=unstable(max_samples)\nend result\n", "text_result_obs_quality_present"},
		{"bad rotation", "result v4 ok\nobs O4821_85 rot=4\nend result\n", "text_result_rotation_invalid"},
		{"bad time", "result v4 ok\nobs O4821_85 at=bad=time\nend result\n", "text_result_obs_invalid"},
		{"out of order", "result v4 ok\nobs O4821_85 at=22:08:55 fg=none\nend result\n", "text_result_obs_invalid"},
		{"duplicate obs", "result v4 ok\nobs O4821_85\nobs O4821_86\nend result\n", "text_result_path_duplicate"},
		{
			name: "screen with tree but no session",
			text: "result v4 ok\nobs O4821_85 screen=1080x2400@148\n\n" +
				"tree v8 full\n\nn1 root 0,0,1080,2400\nend tree\nend result\n",
			reason: "text_result_obs_screen_redundant",
		},
	}
	for _, testCase := range rejected {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(testCase.text); failure == nil ||
				failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
}

func TestDecodeResultTextRejectsIncompleteProjection(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		reason string
	}{
		{
			name:   "missing tail",
			text:   "result v4 ok\nblocking_code=not_seen\n",
			reason: "text_result_unterminated",
		},
		{
			name: "empty delta missing tree tail",
			text: "result v4 ok\nobs O4821_2\n\n" +
				"tree v8 delta base=O4821_1\n\n" +
				"end result\n",
			reason: "text_tree_unterminated",
		},
		{
			name: "omitted tree",
			text: "result v4 ok\nobs O4821_1\n\n" +
				"tree v8 omitted reason=ref_format\nend result\n",
			reason: "text_result_block_omitted",
		},
		{
			name: "duplicate path",
			text: "result v4 ok\njson v1 path=\"/blocking_code\" value=\"a\"\n" +
				"json v1 path=\"/blocking_code\" value=\"b\"\nend result\n",
			reason: "text_result_path_duplicate",
		},
		{
			name:   "duplicate scalar",
			text:   "result v4 ok\ncan_start=true\ncan_start=false\nend result\n",
			reason: "text_result_path_duplicate",
		},
		{
			name:   "illegal boolean token",
			text:   "result v4 ok\ncan_start=1\nend result\n",
			reason: "text_result_value_invalid",
		},
		{
			name: "legacy tree defaults line",
			text: "result v4 ok\nobs O4821_1\n\n" +
				"tree v8 full\n" +
				"defaults {\"checked\":false}\n\nn1 root 0,0,1080,2400\nend tree\nend result\n",
			reason: "text_tree_separator_invalid",
		},
		{
			name: "legacy inspection defaults line",
			text: "result v4 ok\n\n" +
				"inspect v5 scope=tree observation=O1 revision=1 captured_at=22:00:00 " +
				"tree_scope=reported_visible_with_context view=detailed nodes=1 entries=1\n" +
				"defaults {\"checked\":false}\n\nn1 root [0,0,1080,2400]\nend inspect\nend result\n",
			reason: "text_inspect_separator_invalid",
		},
		{
			name: "defaults line inside tree body",
			text: "result v4 ok\nobs O4821_1\n\n" +
				"tree v8 full\n\n" +
				"defaults {\"checked\":false}\nn1 root 0,0,1080,2400\nend tree\nend result\n",
			reason: "text_tree_body_invalid",
		},
		{
			name: "full node writes checked default",
			text: "result v4 ok\nobs O4821_1\n\n" +
				"tree v8 full\n\n" +
				"n1 root 0,0,1080,2400 checked=false\nend tree\nend result\n",
			reason: "text_tree_flag_default",
		},
		{
			name: "full node writes enabled default",
			text: "result v4 ok\nobs O4821_1\n\n" +
				"tree v8 full\n\n" +
				"n1 root 0,0,1080,2400 enabled=true\nend tree\nend result\n",
			reason: "text_tree_flag_default",
		},
		{
			name: "inspection node writes checked default",
			text: "result v4 ok\n\n" +
				"inspect v5 scope=tree observation=O1 revision=1 captured_at=22:00:00 " +
				"tree_scope=reported_visible_with_context view=detailed nodes=1 entries=1\n\n" +
				"n1 root [0,0,1080,2400] checked=false\nend inspect\nend result\n",
			reason: "text_inspect_flag_default",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(testCase.text); failure == nil ||
				failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
}

func TestDecodeResultTextJSONPointer(t *testing.T) {
	text := "result v4 ok\n" +
		"json v1 path=\"/future/a~1b~0c\" value={\"value\":1}\n" +
		"end result\n"
	decoded, failure := decodeResultText(text)
	if failure != nil {
		t.Fatalf("decodeResultText: %s", failure.reason)
	}
	value, ok := lookupPath(decoded.object, []string{"future", "a/b~c", "value"})
	number, integer := valueInteger(value)
	if !ok || !integer || number != 1 {
		t.Fatalf("decoded pointer value = %#v, %v", value, ok)
	}
}

func TestDecodeResultTextJSONFallbackNumericObjectKey(t *testing.T) {
	text := "result v4 ok\n" +
		"json v1 path=\"/future/0\" value=\"unknown\"\n" +
		"json v1 path=\"/future/name\" value=\"kept\"\n" +
		"end result\n"
	decoded, failure := decodeResultText(text)
	if failure != nil {
		t.Fatalf("decodeResultText: %s %v", failure.reason, failure.fields)
	}
	future, ok := lookupPath(decoded.object, []string{"future"})
	futureObject, object := future.(map[string]any)
	if !ok || !object || futureObject["0"] != "unknown" || futureObject["name"] != "kept" {
		t.Fatalf("future object = %#v", future)
	}

	root := map[string]any{
		"values": []any{map[string]any{"seed": true}},
	}
	updated, failure := setNestedValue(root, []string{"values", "0", "next"}, int64(1))
	if failure != nil {
		t.Fatalf("setNestedValue existing array: %s %v", failure.reason, failure.fields)
	}
	next, ok := lookupPath(updated, []string{"values", "0", "next"})
	if !ok || next != int64(1) {
		t.Fatalf("existing array update = %#v, %v", next, ok)
	}
}

// TestDecodeResultTextAcceptsTriStateContract proves the body validator does
// not reject explicit unknown values, explicit non-default known values, update
// defaults, or a quoted label that merely looks like a state member.
func TestDecodeResultTextAcceptsTriStateContract(t *testing.T) {
	text := "result v4 ok\nobs O4821_1\n\n" +
		"tree v8 full\n\n" +
		"n1 root 0,0,1080,2400\n" +
		" n2 text \"checked=false is a label\" value=\"x\" enabled=false focused=true selected=null protected=null checked=null\n" +
		" n3 button enabled=null checked=true\n" +
		"end tree\nend result\n"
	if _, failure := decodeResultText(text); failure != nil {
		t.Fatalf("valid tri-state full tree rejected: %s %v", failure.reason, failure.fields)
	}

	delta := "result v4 ok\nobs O4821_2\n\n" +
		"tree v8 delta base=O4821_1\n\n" +
		"updates\n n2 focused=null\n\n" +
		"children n1\n n4 text checked=true\n" +
		"end tree\nend result\n"
	if _, failure := decodeResultText(delta); failure != nil {
		t.Fatalf("valid delta update rejected: %s %v", failure.reason, failure.fields)
	}

	inspection := "result v4 ok\n\n" +
		"inspect v5 scope=target observation=O1 revision=1 captured_at=22:00:00 " +
		"tree_scope=reported_visible_with_context view=detailed matches=1 total=1 truncated=false nodes=1 entries=1\n\n" +
		"match n3 hit n3\nsubtree\n  n3 text [0,0,10,10] checked=null\nend inspect\nend result\n"
	if _, failure := decodeResultText(inspection); failure != nil {
		t.Fatalf("valid query inspection rejected: %s %v", failure.reason, failure.fields)
	}
}

func TestDecodeResultTextV8Blocks(t *testing.T) {
	full := "tree v8 full\n\n" +
		"n1 root 0,0,1080,2400\n" +
		" n2 group \"菜单\"\n" +
		"  n3 button \"设置\"\n" +
		"  n4 text \"说明\"\n" +
		"  chain [n10 n11] group \"分组\"\n" +
		" n5 button tap long_press text swipe\n" +
		" n6 input tap text " +
		"enabled=false focused=true selected=null protected=null checked=true " +
		"axis=y resource=\"res\"\n" +
		" n7 scroll - swipe axis=both\n" +
		" n8 view \"sibling\"\n" +
		" n9 button !tap\n" +
		"end tree\n"
	delta := "tree v8 delta base=Otest_1\n\n" +
		"updates\n n2 group focused=null\n n24 checked=true\n\n" +
		"children n4\n refs n5 n6\n n20 group\n  n21 button !tap\n\n" +
		"children n24\n rest - n3\n n25 scroll 0,0,3,3\nend tree\n"
	inspectTree := "inspect v5 scope=tree observation=O1 revision=1 captured_at=22:00:00 " +
		"tree_scope=reported_visible_with_context view=detailed nodes=3 entries=3\n\n" +
		"n1 root [0,0,1080,2400]\n" +
		"  n2 text [0,0,10,10] \"Hello\" value=\"v\"\n" +
		"  n3 view [0,0,20,20] text\n" +
		"end inspect\n"
	inspectRef := "inspect v5 scope=ref observation=O1 revision=1 captured_at=22:00:00 " +
		"tree_scope=reported_visible_with_context view=detailed matches=1 total=1 truncated=false nodes=2 entries=2\n\n" +
		"match n5 hit n5\nsubtree\n  n5 group [0,0,10,10] \"sub\"\n" +
		"    n6 view [0,0,5,5] tap\n" +
		"end inspect\n"
	inspectTarget := "inspect v5 scope=target observation=O1 revision=1 captured_at=22:00:00 " +
		"tree_scope=reported_visible_with_context view=detailed " +
		"matches=2 total=2 truncated=false nodes=3 entries=3\n\n" +
		"match n2 hit n2\nsubtree\n" +
		"  n2 text [0,0,10,10] \"one\"\n" +
		"\n" +
		"match n3 hit n4\nsubtree\n" +
		"  n3 group [0,0,20,20]\n" +
		"    n4 view [0,0,5,5] checked=null\n" +
		"end inspect\n"

	cases := []struct {
		name   string
		text   string
		format string
		scope  string
	}{
		{
			name: "full",
			text: "result v4 ok\nobs Otest_1\n\n" + full + "end result\n",
		},
		{
			name: "delta",
			text: "result v4 ok\nobs Otest_2\n\n" + delta + "end result\n",
		},
		{
			name:  "inspect tree",
			text:  "result v4 ok\n\n" + inspectTree + "end result\n",
			scope: "tree",
		},
		{
			name:  "inspect ref",
			text:  "result v4 ok\n\n" + inspectRef + "end result\n",
			scope: "ref",
		},
		{
			name:  "inspect target",
			text:  "result v4 ok\n\n" + inspectTarget + "end result\n",
			scope: "target",
		},
		{
			name: "empty delta",
			text: "result v4 ok\nobs Otest_3\n\n" +
				"tree v8 delta base=Otest_1\n\n" +
				"end tree\nend result\n",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			decoded, failure := decodeResultText(testCase.text)
			if failure != nil {
				t.Fatalf("valid v8 block rejected: %s %v", failure.reason, failure.fields)
			}
			if testCase.format != "" && (decoded.view.Observation == nil ||
				decoded.view.Observation.Tree == nil ||
				decoded.view.Observation.Tree.Format != testCase.format) {
				t.Fatalf("tree projection = %+v", decoded.view.Observation)
			}
			if testCase.scope != "" && (decoded.view.Inspection == nil ||
				decoded.view.Inspection.Scope != testCase.scope) {
				t.Fatalf("inspection projection = %+v", decoded.view.Inspection)
			}
		})
	}
}

func TestTreeBasePreservesCompleteObservationID(t *testing.T) {
	text := "result v4 ok\nobs Otest_18446744073709551615\n\n" +
		"tree v8 delta base=Otest_18446744073709551615\n\n" +
		"end tree\nend result\n"
	decoded, failure := decodeResultText(text)
	if failure != nil {
		t.Fatalf("complete base rejected: %s %v", failure.reason, failure.fields)
	}
	base, ok := lookupPath(decoded.object, []string{"observation", "tree", "base"})
	if !ok || base != "Otest_18446744073709551615" {
		t.Fatalf("full base = %#v, %v", base, ok)
	}
}

func TestTreeTextOUsesV4TokenGrammar(t *testing.T) {
	maxO := "O" + strings.Repeat("a", 63)
	valid := []string{"Oabc+foo_2", maxO}
	for _, value := range valid {
		if !validTreeTextO(value) {
			t.Fatalf("valid v4 O rejected: %q", value)
		}
	}
	for _, value := range []string{"O", "Oabc=foo", "O" + strings.Repeat("a", 64), "O设置"} {
		if validTreeTextO(value) {
			t.Fatalf("invalid v4 O accepted: %q", value)
		}
	}

	full := "result v4 ok\nobs Oabc+foo_2\n\n" +
		"tree v8 full\n\nn1 root 0,0,1080,2400\nend tree\nend result\n"
	if _, failure := decodeResultText(full); failure != nil {
		t.Fatalf("full v8 O rejected: %s %v", failure.reason, failure.fields)
	}
	fullMaxO := "result v4 ok\nobs " + maxO + "\n\n" +
		"tree v8 full\n\nn1 root 0,0,1080,2400\nend tree\nend result\n"
	if _, failure := decodeResultText(fullMaxO); failure != nil {
		t.Fatalf("64-byte v8 O rejected: %s %v", failure.reason, failure.fields)
	}
	observation := &observationView{ID: maxO, Tree: &treeView{Format: treeFull}}
	if failure := checkObservationTreeBlock(&callResult{texts: []string{fullMaxO}},
		observation); failure != nil {
		t.Fatalf("64-byte tree block O rejected: %s %v", failure.reason, failure.fields)
	}
}

func TestDecodeResultTextActionReconstructionSyntax(t *testing.T) {
	valid := []string{
		"result v4 ok\nobs O4821_1\n\n" +
			"tree v8 full\n\nn1 root 0,0,1080,2400\nend tree\nend result\n",
		"result v4 ok\nobs O4821_1\n\n" +
			"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button\nend tree\nend result\n",
		"result v4 ok\nobs O4821_1\n\n" +
			"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button tap\nend tree\nend result\n",
		"result v4 ok\nobs O4821_1\n\n" +
			"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button tap long_press\nend tree\nend result\n",
		"result v4 ok\nobs O4821_1\n\n" +
			"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button tap long_press text swipe\nend tree\nend result\n",
	}
	for _, text := range valid {
		if _, failure := decodeResultText(text); failure != nil {
			t.Fatalf("valid action reconstruction rejected: %s %v", failure.reason, failure.fields)
		}
	}
	invalid := []string{
		"result v4 ok\nobs O4821_1\n\n" +
			"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button !tap tap\nend tree\nend result\n",
		"result v4 ok\nobs O4821_1\n\n" +
			"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 view !tap\nend tree\nend result\n",
		"result v4 ok\nobs O4821_1\n\n" +
			"tree v8 full\n\nn1 root 0,0,1080,2400\n n2 button tap swipe tap\nend tree\nend result\n",
	}
	for _, text := range invalid {
		if _, failure := decodeResultText(text); failure == nil {
			t.Fatalf("invalid action reconstruction accepted")
		}
	}
}

func TestDecodeResultTextRejectsLegacyAndMissingBlocks(t *testing.T) {
	legacyResult := "result v2 is_error=false\nblocking_code=complete\nend result\n"
	if _, failure := decodeResultText(legacyResult); failure == nil ||
		failure.reason != "text_result_header_invalid" {
		t.Fatalf("legacy result = %v", failure)
	}
	legacyV3 := "result v3 is_error=false\nend result\n"
	if _, failure := decodeResultText(legacyV3); failure == nil ||
		failure.reason != "text_result_header_invalid" {
		t.Fatalf("result v3 accepted: %v", failure)
	}
	legacyTree := "result v4 ok\nobs O4821_1\n\n" +
		"tree v3 full nodes=1\n\nn1 root 0,0,1080,2400\nend tree\nend result\n"
	legacyInspect := "result v4 ok\n\n" +
		"inspect v2 scope=tree observation=O1 revision=1 captured_at=22:00:00 " +
		"tree_scope=reported_visible_with_context view=detailed nodes=1 entries=1\n\n" +
		"n1 root [0,0,1080,2400]\nend inspect\nend result\n"
	legacyTreeWithoutSeparator := "result v4 ok\nblocking_code=complete\n" +
		"tree v8 full\n\nn1 root 0,0,1080,2400\nend tree\nend result\n"
	for name, text := range map[string]string{
		"legacy tree":                   legacyTree,
		"legacy inspect":                legacyInspect,
		"legacy tree without separator": legacyTreeWithoutSeparator,
	} {
		t.Run(name, func(t *testing.T) {
			if _, failure := decodeResultText(text); failure == nil ||
				failure.reason != "text_result_block_unknown" && failure.reason != "text_result_block_separator_missing" {
				t.Fatalf("failure = %v", failure)
			}
		})
	}
}

func TestV8BlockChecksRequireCompleteBlocks(t *testing.T) {
	projected := &callResult{texts: []string{
		"result v4 ok\nobs O4821_1\n\n" +
			"tree v8 full\n\nn1 root 0,0,1080,2400\nend tree\nend result\n",
	}}
	block, failure := treeBlockText(projected, "tree v8 full")
	if failure != nil {
		t.Fatalf("complete tree block rejected: %s", failure.reason)
	}
	if !strings.HasSuffix(block, "end tree\n") {
		t.Fatalf("tree block = %q", block)
	}

	missing := "result v4 ok\nobs O4821_1\n\n" +
		"tree v8 full\n\nn1 root 0,0,1080,2400\nend result\n"
	if _, failure := decodeResultText(missing); failure == nil ||
		failure.reason != "text_tree_unterminated" {
		t.Fatalf("unterminated tree = %v", failure)
	}

	projected.texts = []string{"result v4 ok\nobs O4821_1\nend result\n"}
	if _, failure := treeBlockText(projected, "tree v8 full"); failure == nil ||
		failure.reason != "text_tree_block_missing" {
		t.Fatalf("missing tree block = %v", failure)
	}
}

func v8DeltaTextWithHeader(header string) string {
	return "result v4 ok\nobs O4821_2\n\n" + header + "\n\nend tree\nend result\n"
}

func TestDecodeResultTextV8RejectsInvalidBodies(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		reason string
	}{
		{
			name: "tree full empty",
			text: "result v4 ok\nobs O4821_1\n\n" +
				"tree v8 full\n\nend tree\nend result\n",
			reason: "text_tree_body_invalid",
		},
		{
			name: "tree full count forbidden",
			text: "result v4 ok\nobs O4821_1\n\n" +
				"tree v8 full nodes=1\n\nn1 root 0,0,1080,2400\nend tree\nend result\n",
			reason: "text_tree_header_invalid",
		}, {
			name: "tree delta base invalid",
			text: "result v4 ok\nobs O4821_1\n\n" +
				"tree v8 delta base=_0\n\nend tree\nend result\n",
			reason: "text_tree_base_invalid",
		},
		{
			name: "tree missing observation id",
			text: "result v4 ok\n\n" +
				"tree v8 delta base=O4821_1\n\nend tree\nend result\n",
			reason: "text_tree_id_missing",
		},
		{
			name: "tree id outside obs line",
			text: "result v4 ok\njson v1 path=\"/observation/id\" value=\"O4821_1\"\n\n" +
				"tree v8 delta base=O4821_1\n\nend tree\nend result\n",
			reason: "text_tree_id_group_required",
		},
		{
			name:   "tree delta count forbidden",
			text:   v8DeltaTextWithHeader("tree v8 delta base=O4821_1 changes=0"),
			reason: "text_tree_base_invalid",
		},
		{
			name:   "short delta base forbidden",
			text:   v8DeltaTextWithHeader("tree v8 delta base=_1"),
			reason: "text_tree_base_invalid",
		},
		{
			name: "inspect unknown scope",
			text: "result v4 ok\n\n" +
				"inspect v5 scope=page observation=O1 revision=1 captured_at=22:00:00 " +
				"tree_scope=reported_visible_with_context view=detailed nodes=1 entries=1\n\n" +
				"n1 root [0,0,1080,2400]\nend inspect\nend result\n",
			reason: "text_inspect_scope_invalid",
		},
		{
			name: "inspect revision invalid",
			text: "result v4 ok\n\n" +
				"inspect v5 scope=tree observation=O1 revision=x captured_at=22:00:00 " +
				"tree_scope=reported_visible_with_context view=detailed nodes=1 entries=1\n\n" +
				"n1 root [0,0,1080,2400]\nend inspect\nend result\n",
			reason: "text_inspect_revision_invalid",
		},
		{
			name: "inspect nodes mismatch",
			text: "result v4 ok\n\n" +
				"inspect v5 scope=tree observation=O1 revision=1 captured_at=22:00:00 " +
				"tree_scope=reported_visible_with_context view=detailed nodes=2 entries=1\n\n" +
				"n1 root [0,0,1080,2400]\nend inspect\nend result\n",
			reason: "text_inspect_count_mismatch",
		},
		{
			name: "inspect missing observation",
			text: "result v4 ok\n\n" +
				"inspect v5 scope=tree revision=1 captured_at=22:00:00 " +
				"tree_scope=reported_visible_with_context view=detailed nodes=1 entries=1\n\n" +
				"n1 root [0,0,1080,2400]\nend inspect\nend result\n",
			reason: "text_inspect_observation_missing",
		},
		{
			name: "inspect bad view",
			text: "result v4 ok\n\n" +
				"inspect v5 scope=tree observation=O1 revision=1 captured_at=22:00:00 " +
				"tree_scope=reported_visible_with_context view=compact nodes=1 entries=1\n\n" +
				"n1 root [0,0,1080,2400]\nend inspect\nend result\n",
			reason: "text_inspect_view_invalid",
		},
		{
			name: "inspect target matches mismatch",
			text: "result v4 ok\n\n" +
				"inspect v5 scope=target observation=O1 revision=1 captured_at=22:00:00 " +
				"tree_scope=reported_visible_with_context view=detailed matches=2 total=2 truncated=false nodes=1 entries=1\n\n" +
				"match n2 hit n2\nsubtree\n  n2 text [0,0,1,1]\nend inspect\nend result\n",
			reason: "text_inspect_count_mismatch",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(testCase.text); failure == nil ||
				failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
}

// TestDecodeResultTextAppBlocks pins the two formal app collection blocks,
// including the count=0 edge that distinguishes "empty result" from "not
// obtained".
func TestDecodeResultTextAppBlocks(t *testing.T) {
	find := "result v4 ok op=P7391_3\n" +
		"app find total=0 truncated=false at=22:05:20\n" +
		"\n" +
		"app_items v1 kind=find count=0\n" +
		"end app_items\n" +
		"end result\n"
	decoded, failure := decodeResultText(find)
	if failure != nil {
		t.Fatalf("empty find rejected: %s %v", failure.reason, failure.fields)
	}
	if decoded.view.App == nil || !decoded.view.App.HasItems || len(decoded.view.App.Items) != 0 ||
		!decoded.view.App.HasTotal || decoded.view.App.Total != 0 {
		t.Fatalf("empty find facts = %+v", decoded.view.App)
	}

	list := "result v4 ok op=P7391_4\n" +
		"app list display=0 total=1 truncated=false fg=none at=22:05:21\n" +
		"\n" +
		"app_items v1 kind=list count=1\n" +
		"#42 com.example.probe owned origin_display=0\n" +
		"end app_items\n" +
		"end result\n"
	decoded, failure = decodeResultText(list)
	if failure != nil {
		t.Fatalf("list rejected: %s %v", failure.reason, failure.fields)
	}
	if decoded.view.App == nil || len(decoded.view.App.TaskItems) != 1 ||
		decoded.view.App.TaskItems[0].TaskID != 42 ||
		!decoded.view.App.TaskItems[0].HasOriginDisplay {
		t.Fatalf("list facts = %+v", decoded.view.App)
	}

	closeText := "result v4 err op=P7391_5 outcome=uncertain\n" +
		"app close display=12 complete=false\n" +
		"\n" +
		"app_tasks v1 count=0\n" +
		"end app_tasks\n" +
		"end result\n"
	decoded, failure = decodeResultText(closeText)
	if failure != nil {
		t.Fatalf("empty close rejected: %s %v", failure.reason, failure.fields)
	}
	if decoded.view.App == nil || !decoded.view.App.HasTasks || len(decoded.view.App.Tasks) != 0 {
		t.Fatalf("empty close facts = %+v", decoded.view.App)
	}

	mismatch := "result v4 ok op=P7391_6\n" +
		"app find total=1 truncated=false at=22:05:20\n" +
		"\n" +
		"app_items v1 kind=find count=2\n" +
		"com.example.probe \"Probe\"\n" +
		"end app_items\n" +
		"end result\n"
	if _, failure := decodeResultText(mismatch); failure == nil ||
		failure.reason != "text_result_app_items_count_mismatch" {
		t.Fatalf("count mismatch = %v", failure)
	}
}

// TestDecodeResultTextNotifySessionAndImages pins the notify aggregate line,
// session=null and the standalone/observation image lines including non-JPEG
// media.
func TestDecodeResultTextNotifySessionAndImages(t *testing.T) {
	notify := "result v4 ok\n" +
		"notify id=msg_1 saved=true state=queued\n" +
		"notify.error delivery_unavailable \"控制端未连接\"\n" +
		"notify.error.details={\"retryable\":true}\n" +
		"end result\n"
	decoded, failure := decodeResultText(notify)
	if failure != nil {
		t.Fatalf("notify rejected: %s %v", failure.reason, failure.fields)
	}
	if decoded.view.MessageID != "msg_1" || decoded.view.Saved == nil || !*decoded.view.Saved ||
		decoded.view.Notification == nil || decoded.view.Notification.State != "queued" ||
		decoded.view.Notification.Error == nil ||
		decoded.view.Notification.Error.Code != "delivery_unavailable" {
		t.Fatalf("notify projection = %+v", decoded.view.Notification)
	}

	sessionNull := "result v4 ok\nsession=null\nend result\n"
	decoded, failure = decodeResultText(sessionNull)
	if failure != nil {
		t.Fatalf("session null rejected: %s", failure.reason)
	}
	if decoded.view.Session != nil {
		t.Fatalf("session null = %+v", decoded.view.Session)
	}

	image := "result v4 ok\n" +
		"image 100x200 read_only media=image/png screen=1080x2400@0 rot=1 at=now\n" +
		"image.error snap_failed \"截图失败\"\n" +
		"image.error.details={\"retryable\":true}\n" +
		"obs O4821_1\n" +
		"obs.image 461x1024 media=image/webp screen=720x1280 rot=3 at=22:00:00\n" +
		"obs.image.error decode_failed \"图像解码失败\"\n" +
		"obs.image.error.details={\"width\":461}\n" +
		"end result\n"
	decoded, failure = decodeResultText(image)
	if failure != nil {
		t.Fatalf("images rejected: %s %v", failure.reason, failure.fields)
	}
	if decoded.view.Image == nil || decoded.view.Image.Width != 100 || decoded.view.Image.Height != 200 ||
		decoded.view.Image.MediaType != "image/png" || !decoded.view.Image.ReadOnly ||
		decoded.view.Image.Screen == nil || decoded.view.Image.Screen.Rotation != 1 ||
		decoded.view.Image.Error == nil || decoded.view.Image.Error.Code != "snap_failed" {
		t.Fatalf("top image = %+v", decoded.view.Image)
	}
	if decoded.view.Observation == nil || decoded.view.Observation.Image == nil ||
		decoded.view.Observation.Image.Width != 461 ||
		decoded.view.Observation.Image.Error == nil ||
		decoded.view.Observation.Image.Error.Code != "decode_failed" {
		t.Fatalf("observation image = %+v", decoded.view.Observation)
	}
}

// TestDecodeResultTextCleanupAndAppTaskError pins the two error sub-lines that
// carry command-specific failure facts.
func TestDecodeResultTextCleanupAndAppTaskError(t *testing.T) {
	cleanup := "result v4 err\n" +
		"cleanup unconfirmed exec=failed\n" +
		"cleanup.error display_release_failed \"显示释放失败\"\n" +
		"cleanup.error.details={\"display_id\":0}\n" +
		"end result\n"
	decoded, failure := decodeResultText(cleanup)
	if failure != nil {
		t.Fatalf("cleanup rejected: %s %v", failure.reason, failure.fields)
	}
	if decoded.view.Cleanup == nil || decoded.view.Cleanup.State != "unconfirmed" ||
		decoded.view.Cleanup.Execution != "failed" || decoded.view.Cleanup.Error == nil ||
		decoded.view.Cleanup.Error.Code != "display_release_failed" {
		t.Fatalf("cleanup = %+v", decoded.view.Cleanup)
	}

	tasks := "result v4 err\n" +
		"app close display=12 complete=false\n" +
		"\n" +
		"app_tasks v1 count=1\n" +
		"#42 uncertain recents_cleaned=null error=task_remove_unconfirmed \"未确认\" details={\"code\":1}\n" +
		"end app_tasks\n" +
		"end result\n"
	decoded, failure = decodeResultText(tasks)
	if failure != nil {
		t.Fatalf("app tasks rejected: %s %v", failure.reason, failure.fields)
	}
	task := decoded.view.App.Tasks[0]
	if task.Error == nil || task.Error.Code != "task_remove_unconfirmed" ||
		task.RecentsCleaned != nil || !task.HasRecentsCleaned {
		t.Fatalf("app task = %+v", task)
	}
}

// TestDecodeResultTextDiagnosis pins the diagnosis head plus its three JSON
// sub-lines and the timeline block.
func TestDecodeResultTextDiagnosis(t *testing.T) {
	text := "result v4 ok\n" +
		"diagnosis summary=\"probe diagnosis\" coverage=original_record truncated=true op=P7391_1 outcome=uncertain\n" +
		"diagnosis.issues=[{\"phase\":\"session\",\"code\":\"drift\"}]\n" +
		"diagnosis.error_counts={\"no_safe_point\":2,\"uncertain\":1}\n" +
		"diagnosis.timing_ms={\"total\":12}\n" +
		"\n" +
		"timeline v2 events=1\n" +
		"event {\"at\":\"22:00:00\",\"phase\":\"session\",\"code\":\"drift\"}\n" +
		"end timeline\n" +
		"end result\n"
	decoded, failure := decodeResultText(text)
	if failure != nil {
		t.Fatalf("diagnosis rejected: %s %v", failure.reason, failure.fields)
	}
	if decoded.view.Diagnosis == nil || len(decoded.view.Diagnosis.Timeline) != 1 {
		t.Fatalf("timeline = %+v", decoded.view.Diagnosis)
	}
	if decoded.view.Diagnosis.ErrorCounts["no_safe_point"] != 2 ||
		decoded.view.Diagnosis.ErrorCounts["uncertain"] != 1 ||
		len(decoded.view.Diagnosis.ErrorCounts) != 2 {
		t.Fatalf("error counts = %+v", decoded.view.Diagnosis.ErrorCounts)
	}
	issues, found := lookupPath(decoded.object, []string{"diagnosis", "issues"})
	items, ok := issues.([]any)
	if !found || !ok || len(items) != 1 {
		t.Fatalf("issues = %#v", issues)
	}
	counts, found := lookupPath(decoded.object, []string{"diagnosis", "error_counts"})
	countObject, ok := counts.(map[string]any)
	if !found || !ok || len(countObject) != 2 {
		t.Fatalf("error counts object = %#v", counts)
	}
	timing, found := lookupPath(decoded.object, []string{"diagnosis", "timing_ms"})
	timingObject, ok := timing.(map[string]any)
	if !found || !ok || len(timingObject) != 1 {
		t.Fatalf("timing = %#v", timing)
	}
}

// TestDecodeResultTextDiagnosisErrorCountsStrict pins the bounded count-map
// contract: a non-empty object with non-empty string keys and positive integer
// counts only. Malformed JSON keeps the shared JSON error reason.
func TestDecodeResultTextDiagnosisErrorCountsStrict(t *testing.T) {
	accepted := []string{
		`{"no_safe_point":2,"uncertain":1}`,
		`{"drift":10}`,
	}
	for _, value := range accepted {
		text := "result v4 ok\n" +
			"diagnosis summary=\"probe diagnosis\" coverage=original_record truncated=false\n" +
			"diagnosis.error_counts=" + value + "\n" +
			"end result\n"
		decoded, failure := decodeResultText(text)
		if failure != nil {
			t.Fatalf("valid counts %s rejected: %s %v", value, failure.reason, failure.fields)
		}
		if decoded.view.Diagnosis == nil || len(decoded.view.Diagnosis.ErrorCounts) == 0 {
			t.Fatalf("valid counts %s not projected: %+v", value, decoded.view.Diagnosis)
		}
	}
	rejected := []struct {
		name   string
		value  string
		reason string
	}{
		{"null", `null`, "text_result_diagnosis_error_counts_invalid"},
		{"empty object", `{}`, "text_result_diagnosis_error_counts_invalid"},
		{"array", `[]`, "text_result_diagnosis_error_counts_invalid"},
		{"empty key", `{"":1}`, "text_result_diagnosis_error_counts_invalid"},
		{"zero count", `{"no_safe_point":0}`, "text_result_diagnosis_error_counts_invalid"},
		{"negative count", `{"uncertain":-1}`, "text_result_diagnosis_error_counts_invalid"},
		{"fractional count", `{"uncertain":1.5}`, "text_result_diagnosis_error_counts_invalid"},
		{"string count", `{"uncertain":"1"}`, "text_result_diagnosis_error_counts_invalid"},
		{"malformed", `{"uncertain":1`, "text_result_json_invalid"},
		{"duplicate key", `{"uncertain":1,"uncertain":2}`, "text_result_json_invalid"},
	}
	for _, testCase := range rejected {
		t.Run(testCase.name, func(t *testing.T) {
			text := "result v4 ok\n" +
				"diagnosis summary=\"probe diagnosis\" coverage=original_record truncated=false\n" +
				"diagnosis.error_counts=" + testCase.value + "\n" +
				"end result\n"
			if _, failure := decodeResultText(text); failure == nil ||
				failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
}

// TestProjectDiagnosisErrorCountsModes proves the count map survives all three
// result modes and that both mode still rejects a text/structured disagreement.
func TestProjectDiagnosisErrorCountsModes(t *testing.T) {
	payload := map[string]any{
		"diagnosis": map[string]any{
			"summary":      "probe diagnosis",
			"issues":       []any{},
			"error_counts": map[string]any{"no_safe_point": 2, "uncertain": 1},
			"coverage":     "original_record",
			"truncated":    false,
		},
	}
	text := fakeResultText(payload, false)

	for _, mode := range []string{resultModeBoth, resultModeText, resultModeStructured} {
		t.Run(mode, func(t *testing.T) {
			result := &sdk.CallToolResult{}
			switch mode {
			case resultModeText:
				result.Content = []sdk.Content{&sdk.TextContent{Text: text}}
			case resultModeStructured:
				result.Content = []sdk.Content{}
				result.StructuredContent = payload
			default:
				result.Content = []sdk.Content{&sdk.TextContent{Text: text}}
				result.StructuredContent = payload
			}
			projected, failure := project(result, mode)
			if failure != nil {
				t.Fatalf("project: %s", failure.reason)
			}
			if projected.view.Diagnosis == nil ||
				projected.view.Diagnosis.ErrorCounts["no_safe_point"] != 2 ||
				projected.view.Diagnosis.ErrorCounts["uncertain"] != 1 ||
				len(projected.view.Diagnosis.ErrorCounts) != 2 {
				t.Fatalf("error counts = %+v", projected.view.Diagnosis)
			}
		})
	}

	t.Run("different counts mismatch", func(t *testing.T) {
		structured := deepCloneObject(payload)
		structured["diagnosis"].(map[string]any)["error_counts"] =
			map[string]any{"no_safe_point": 3, "uncertain": 1}
		result := &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: text}},
			StructuredContent: structured,
		}
		if _, failure := project(result, resultModeBoth); failure == nil ||
			failure.reason != "both_mode_object_mismatch" {
			t.Fatalf("different counts = %v, want both_mode_object_mismatch", failure)
		}
	})

	t.Run("omitted counts mismatch", func(t *testing.T) {
		withoutCounts := deepCloneObject(payload)
		delete(withoutCounts["diagnosis"].(map[string]any), "error_counts")
		withoutText := fakeResultText(withoutCounts, false)
		result := &sdk.CallToolResult{
			Content:           []sdk.Content{&sdk.TextContent{Text: withoutText}},
			StructuredContent: payload,
		}
		if _, failure := project(result, resultModeBoth); failure == nil ||
			failure.reason != "both_mode_object_mismatch" {
			t.Fatalf("omitted counts = %v, want both_mode_object_mismatch", failure)
		}
	})
}

// TestDecodeResultTextRecoveryCanonical pins every canonical result v4 recovery
// line shape (including escaped quotes and backslashes) and rejects legacy
// entry=... lines, non-canonical JSON args, invalid spacing, and invalid
// cross-field combinations.
func TestDecodeResultTextRecoveryCanonical(t *testing.T) {
	wait3000 := 3000
	wait5000 := 5000
	valid := []struct {
		name string
		line string
		want *recoveryView
	}{
		{
			name: "retry",
			line: "recovery retry",
			want: &recoveryView{Action: "retry"},
		},
		{
			name: "revise",
			line: `recovery revise "Choose a node from the referenced observation."`,
			want: &recoveryView{Action: "revise", Message: "Choose a node from the referenced observation."},
		},
		{
			name: "check_status_self",
			line: "recovery check status({})",
			want: &recoveryView{Action: "check", Call: &recoveryCallView{Tool: "status"}},
		},
		{
			name: "check_status_wait",
			line: `recovery check status({"wait_ms":3000})`,
			want: &recoveryView{
				Action: "check",
				Call:   &recoveryCallView{Tool: "status", Arguments: recoveryCallArgsView{WaitMS: &wait3000}},
			},
		},
		{
			name: "check_status_op_wait_and_msg",
			line: `recovery check status({"reference":"P123","wait_ms":5000}) "Check the operation before repeating it."`,
			want: &recoveryView{
				Action: "check",
				Call: &recoveryCallView{
					Tool:      "status",
					Arguments: recoveryCallArgsView{Reference: "P123", WaitMS: &wait5000},
				},
				Message: "Check the operation before repeating it.",
			},
		},
		{
			name: "check_observe_op",
			line: `recovery check observe({"reference":"P123"}) "Check the current screen without repeating the action."`,
			want: &recoveryView{
				Action: "check",
				Call: &recoveryCallView{
					Tool:      "observe",
					Arguments: recoveryCallArgsView{Reference: "P123"},
				},
				Message: "Check the current screen without repeating the action.",
			},
		},
		{
			name: "check_snap_o",
			line: `recovery check snap({"reference":"O123"})`,
			want: &recoveryView{
				Action: "check",
				Call: &recoveryCallView{
					Tool:      "snap",
					Arguments: recoveryCallArgsView{Reference: "O123"},
				},
			},
		},
		{
			name: "check_app_list_session",
			line: `recovery check app({"kind":"list","reference":"P123","scope":"session"})`,
			want: &recoveryView{
				Action: "check",
				Call: &recoveryCallView{
					Tool:      "app",
					Arguments: recoveryCallArgsView{Kind: "list", Reference: "P123", Scope: "session"},
				},
			},
		},
		{
			name: "check_app_find",
			line: `recovery check app({"kind":"find"})`,
			want: &recoveryView{
				Action: "check",
				Call: &recoveryCallView{
					Tool:      "app",
					Arguments: recoveryCallArgsView{Kind: "find"},
				},
			},
		},
		{
			name: "check_message_only",
			line: `recovery check "Verify the previous effect before attempting it again."`,
			want: &recoveryView{
				Action:  "check",
				Message: "Verify the previous effect before attempting it again.",
			},
		},
		{
			name: "check_message_with_escaped_quotes_and_delimiters",
			line: `recovery check "Ask \"user\" (now) {ok} \\ entry=observe ref=P"`,
			want: &recoveryView{
				Action:  "check",
				Message: `Ask "user" (now) {ok} \ entry=observe ref=P`,
			},
		},
		{
			name: "user",
			line: `recovery user "Ask the user to unlock the device."`,
			want: &recoveryView{Action: "user", Message: "Ask the user to unlock the device."},
		},
		{
			name: "stop_bare",
			line: "recovery stop",
			want: &recoveryView{Action: "stop"},
		},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			text := "result v4 err\n" + tc.line + "\nend result\n"
			decoded, failure := decodeResultText(text)
			if failure != nil {
				t.Fatalf("valid recovery %q rejected: %s %v", tc.line, failure.reason, failure.fields)
			}
			if !reflect.DeepEqual(decoded.view.Recovery, tc.want) {
				t.Fatalf("recovery = %+v, want %+v", decoded.view.Recovery, tc.want)
			}
		})
	}
	invalid := []struct {
		name string
		line string
	}{
		{"legacy_entry", "recovery entry=observe ref=P123 input=retired"},
		{"legacy_entry_none", "recovery entry=retry ref=none"},
		{"legacy_cause", "recovery entry=observe ref=P123 cause=post_observation_failed"},
		{"bare_check", "recovery check"},
		{"retry_with_message", `recovery retry "Try again."`},
		{"retry_with_call", `recovery retry status({})`},
		{"user_with_call", `recovery user status({}) "Ask user."`},
		{"user_without_message", "recovery user"},
		{"revise_without_message", "recovery revise"},
		{"double_space", `recovery user  "Ask the user to unlock the device."`},
		{"trailing_space", "recovery stop "},
		{"trailing_after_call", `recovery check status({}) trailing`},
		{"trailing_after_msg", `recovery user "Unlock." extra`},
		{"wrong_key_order", `recovery check status({"wait_ms":5000,"reference":"P123"})`},
		{"non_compact_args", `recovery check status({ "reference": "P123" })`},
		{"duplicate_arg_key", `recovery check status({"reference":"P1","reference":"P2"})`},
		{"unknown_arg_key", `recovery check snap({"reference":"O1","node":"n1"})`},
		{"explicit_null_arg", `recovery check status({"reference":null})`},
		{"float_wait_ms", `recovery check status({"wait_ms":3000.0})`},
		{"wrong_wait_ms_self", `recovery check status({"wait_ms":5000})`},
		{"wrong_wait_ms_op", `recovery check status({"reference":"P123","wait_ms":3000})`},
		{"act_tool", `recovery check act({"reference":"O123"})`},
		{"shell_tool", `recovery check shell({})`},
		{"bare_P_ref", `recovery check status({"reference":"P"})`},
		{"bare_O_ref", `recovery check snap({"reference":"O"})`},
		{"illegal_scope", `recovery check app({"kind":"list","reference":"P123","scope":"all"})`},
		{"non_ascii_message", `recovery user "请解锁"`},
		{"leading_space_message", `recovery user " Unlock."`},
		{"trailing_space_message", `recovery user "Unlock. "`},
		{"overlong_message", `recovery user "` + strings.Repeat("a", protocol.MaxRecoveryMessageBytes+1) + `"`},
		{"missing_args_parens", "recovery check status"},
		{"empty_args_parens", "recovery check status()"},
		{"missing_close_paren", `recovery check status({"reference":"P123"}`},
	}
	for _, tc := range invalid {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			text := "result v4 err\n" + tc.line + "\nend result\n"
			if _, failure := decodeResultText(text); failure == nil || failure.reason != "text_result_recovery_invalid" {
				t.Fatalf("line %q = %v, want text_result_recovery_invalid", tc.line, failure)
			}
		})
	}
}

// TestCompareResultTextToStructuredOmissions covers the explicitly declared
// omitted fields and proves that each omission is conditional.
func TestCompareResultTextToStructuredOmissions(t *testing.T) {
	structured := map[string]any{
		"operation_id": "P7391_12",
		"outcome":      outcomeExecuted,
		"effect":       map[string]any{"state": "observed"},
		"session": map[string]any{
			"origin": "P7391_12", "state": sessionActive, "mode": "virtual",
			"agent": "local-agent", "started_at": "2026-11-21T22:05:10.123456789Z",
			"expires_at": "2026-11-21T22:10:10.123456789Z",
		},
		"observation": map[string]any{
			"status": observationComplete, "id": "O4821_85",
			"origin": "P7391_12", "revision": 85,
			"captured_at":      "2026-11-21T22:08:55.867164298Z",
			"actionable_until": "2026-11-21T22:09:55.867164298Z",
			"quality": map[string]any{
				"state": "stable", "samples": 2, "stop_reason": "stable",
			},
			"screen": map[string]any{"width": 1080, "height": 2400, "rotation": 0, "display_id": 148},
			"tree":   map[string]any{"format": treeFull, "scope": "reported_visible_with_context", "view": "compact"},
		},
	}
	text := "result v4 ok op=P7391_12\n" +
		"effect=observed\n" +
		"session active mode=virtual origin=P7391_12 started=22:05:10 expires=22:10:10\n" +
		"obs O4821_85 fg=none at=22:08:55 screen=1080x2400@148\n" +
		"\n" +
		"tree v8 full\n\nn1 root 0,0,1080,2400\nend tree\nend result\n"
	decoded, failure := decodeResultText(text)
	if failure != nil {
		t.Fatalf("decode omitted frame: %s %v", failure.reason, failure.fields)
	}
	// The fixture has no foreground member; fg=none adds one. Drop it from both
	// sides before the consistency gate so only omission behavior is measured.
	delete(structured["observation"].(map[string]any), "foreground")
	observation := decoded.object["observation"].(map[string]any)
	delete(observation, "foreground")
	var structuredView resultView
	encoded, _ := json.Marshal(structured)
	if err := json.Unmarshal(encoded, &structuredView); err != nil {
		t.Fatal(err)
	}
	if failure := compareResultTextToStructured(decoded, structured, structuredView, ""); failure != nil {
		t.Fatalf("declared omissions rejected: %s %v", failure.reason, failure.fields)
	}

	t.Run("quality remains structured-only", func(t *testing.T) {
		structuredBad := deepCloneObject(structured)
		structuredBad["observation"].(map[string]any)["quality"] = map[string]any{
			"state": "unstable", "samples": 5, "stop_reason": "max_samples",
		}
		decodedBad := &decodedTextResult{object: deepCloneObject(decoded.object), isError: false,
			header: decoded.header, view: decoded.view}
		if failure := compareResultTextToStructured(decodedBad, structuredBad, structuredView, ""); failure != nil {
			t.Fatalf("structured-only facts rejected: %s %v", failure.reason, failure.fields)
		}
	})

	t.Run("nonzero rotation must appear", func(t *testing.T) {
		structuredBad := deepCloneObject(structured)
		structuredBad["observation"].(map[string]any)["screen"] = map[string]any{
			"width": 1080, "height": 2400, "rotation": 2, "display_id": 148,
		}
		decodedBad := &decodedTextResult{object: deepCloneObject(decoded.object), isError: false,
			header: decoded.header, view: decoded.view}
		if failure := compareResultTextToStructured(decodedBad, structuredBad, structuredView, ""); failure == nil ||
			failure.reason != "both_mode_screen_rotation_mismatch" {
			t.Fatalf("missing rotation = %v", failure)
		}
	})

	t.Run("unknown field must be projected", func(t *testing.T) {
		structuredBad := deepCloneObject(structured)
		structuredBad["future"] = "must-survive"
		decodedBad := &decodedTextResult{object: deepCloneObject(decoded.object), isError: false,
			header: decoded.header, view: decoded.view}
		if failure := compareResultTextToStructured(decodedBad, structuredBad, structuredView, ""); failure == nil ||
			failure.reason != "both_mode_object_mismatch" {
			t.Fatalf("unknown field = %v", failure)
		}
	})
}

// TestRecoveryStructuredAndModes validates structured recovery strictly against
// protocol.ValidRecovery, verifies text/both lossless round-trips (including
// escaped quotes), and rejects legacy/null/malformed recovery payloads.
func TestRecoveryStructuredAndModes(t *testing.T) {
	diagnostic := []sdk.Content{&sdk.TextContent{Text: "diagnostic v1 is_error=true\ncode=device_busy\nend diagnostic\n"}}
	good := map[string]any{
		"operation_id": "P7391_9",
		"error":        map[string]any{"code": "device_busy", "message": "busy"},
		"recovery": map[string]any{
			"action": "check",
			"call": map[string]any{
				"tool":      "status",
				"arguments": map[string]any{"reference": "P7391_9", "wait_ms": 5000},
			},
			"message": `Check "P7391_9" \ wait.`,
		},
	}
	text := fakeResultText(good, true)
	if strings.Contains(text, "entry=") || strings.Contains(text, "ref=") ||
		strings.Contains(text, "input=") || strings.Contains(text, "cause=") {
		t.Fatalf("legacy token leaked in text projection:\n%s", text)
	}
	for _, mode := range []string{resultModeText, resultModeStructured, resultModeBoth} {
		t.Run("valid_"+mode, func(t *testing.T) {
			res := &sdk.CallToolResult{IsError: true}
			switch mode {
			case resultModeText:
				res.Content = []sdk.Content{&sdk.TextContent{Text: text}}
			case resultModeStructured:
				res.Content = diagnostic
				res.StructuredContent = good
			case resultModeBoth:
				res.Content = []sdk.Content{&sdk.TextContent{Text: text}}
				res.StructuredContent = good
			}
			projected, failure := project(res, mode, "")
			if failure != nil {
				t.Fatalf("%s rejected valid recovery: %s %v", mode, failure.reason, failure.fields)
			}
			rec := projected.view.Recovery
			if rec == nil || rec.Action != "check" || rec.Call == nil ||
				rec.Call.Tool != "status" || rec.Call.Arguments.Reference != "P7391_9" ||
				rec.Call.Arguments.WaitMS == nil || *rec.Call.Arguments.WaitMS != 5000 ||
				rec.Message != `Check "P7391_9" \ wait.` {
				t.Fatalf("%s recovery = %+v", mode, rec)
			}
		})
	}
	badStructured := []struct {
		name string
		raw  string
	}{
		{"null", `{"recovery":null}`},
		{"empty_object", `{"recovery":{}}`},
		{"legacy_entry", `{"recovery":{"entry":"observe","reference":"P123"}}`},
		{"case_variant", `{"recovery":{"Action":"stop"}}`},
		{"unknown_key", `{"recovery":{"action":"stop","extra":true}}`},
		{"duplicate_key", `{"recovery":{"action":"stop","action":"retry"}}`},
		{"float_wait_ms", `{"recovery":{"action":"check","call":{"tool":"status","arguments":{"wait_ms":3000.0}}}}`},
		{"exponent_wait_ms", `{"recovery":{"action":"check","call":{"tool":"status","arguments":{"wait_ms":3e3}}}}`},
		{"act_tool", `{"recovery":{"action":"check","call":{"tool":"act","arguments":{"reference":"O1"}}}}`},
		{"nested_node", `{"recovery":{"action":"check","call":{"tool":"snap","arguments":{"reference":"O1","node":"n1"}}}}`},
		{"missing_arguments", `{"recovery":{"action":"check","call":{"tool":"status"}}}`},
		{"bare_check", `{"recovery":{"action":"check"}}`},
		{"user_with_call", `{"recovery":{"action":"user","call":{"tool":"status","arguments":{}},"message":"Unlock."}}`},
		{"retry_with_message", `{"recovery":{"action":"retry","message":"Again."}}`},
		{"non_ascii_message", `{"recovery":{"action":"user","message":"请解锁"}}`},
		{"overlong_message", `{"recovery":{"action":"user","message":"` + strings.Repeat("x", protocol.MaxRecoveryMessageBytes+1) + `"}}`},
	}
	for _, tc := range badStructured {
		t.Run("reject_structured_"+tc.name, func(t *testing.T) {
			res := &sdk.CallToolResult{
				IsError:           true,
				Content:           diagnostic,
				StructuredContent: jsontext.Value(tc.raw),
			}
			wantReason := "recovery_invalid"
			if tc.name == "duplicate_key" {
				wantReason = "structured_content_unusable"
			}
			if _, failure := project(res, resultModeStructured, ""); failure == nil || failure.reason != wantReason {
				t.Fatalf("%s = %v, want %s", tc.name, failure, wantReason)
			}
		})
	}
}

func TestSelectionRestoreRetiredModes(t *testing.T) {
	diagnostic := "diagnostic v1 is_error=true\ncode=text_result_uncertain\nend diagnostic\n"
	payload := map[string]any{
		"operation_id": "P7391_7", "outcome": "uncertain",
		"text_input": map[string]any{"write": "executed", "submit": "not_executed", "selection_restore": "uncertain"},
		"error":      map[string]any{"code": "text_result_uncertain", "message": "restore unconfirmed"},
	}
	for _, mode := range []string{resultModeText, resultModeStructured, resultModeBoth} {
		text := "result v4 err op=P7391_7 outcome=uncertain\ntext_input write=executed submit=not_executed selection_restore=uncertain\nend result\n"
		result := &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: text}}}
		if mode != resultModeText {
			result.StructuredContent = payload
		}
		if mode == resultModeStructured {
			result.Content = []sdk.Content{&sdk.TextContent{Text: diagnostic}}
		}
		if _, failure := project(result, mode, ""); failure == nil {
			t.Fatalf("%s accepted retired selection_restore", mode)
		}
	}
}

// TestBothModePartialTextSubmit proves the renamed write/submit snapshot and
// outcome=partial survive the both-mode gate, and that recovery round-trips
// losslessly without rewriting references.
func TestBothModePartialTextSubmit(t *testing.T) {
	payload := map[string]any{
		"operation_id": "P7391_7",
		"outcome":      outcomePartial,
		"text_input":   map[string]any{"write": "executed", "submit": "not_executed"},
		"error": map[string]any{
			"code": "text_submit_not_executed", "message": "写入已确认，提交未派发",
		},
		"recovery": map[string]any{
			"action": "check",
			"call": map[string]any{
				"tool":      "observe",
				"arguments": map[string]any{"reference": "P7391_7"},
			},
			"message": "Verify the existing text before deciding whether to submit. Do not rewrite it.",
		},
	}
	text := fakeResultText(payload, true)
	for _, required := range []string{
		"text_input write=executed submit=not_executed\n",
		"result v4 err op=P7391_7 outcome=partial\n",
		`recovery check observe({"reference":"P7391_7"}) "Verify the existing text before deciding whether to submit. Do not rewrite it."` + "\n",
	} {
		if !strings.Contains(text, required) {
			t.Fatalf("text projection lacks %q:\n%s", required, text)
		}
	}
	projected, failure := project(&sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: text}},
		StructuredContent: payload,
		IsError:           true,
	}, resultModeBoth, "")
	if failure != nil {
		t.Fatalf("partial both-mode result rejected: %s %v", failure.reason, failure.fields)
	}
	if projected.view.Outcome != outcomePartial {
		t.Fatalf("outcome = %q, want partial", projected.view.Outcome)
	}
	if projected.view.TextInput == nil ||
		projected.view.TextInput.Write != textInputExecuted ||
		projected.view.TextInput.Submit != textInputNotExecuted {
		t.Fatalf("text_input = %+v", projected.view.TextInput)
	}
	if projected.view.Recovery == nil || projected.view.Recovery.Action != "check" ||
		projected.view.Recovery.Call == nil || projected.view.Recovery.Call.Tool != "observe" ||
		projected.view.Recovery.Call.Arguments.Reference != "P7391_7" {
		t.Fatalf("recovery = %+v", projected.view.Recovery)
	}
}

// TestBothModeRecoveryEquality requires text and structured recovery objects to
// match semantically across action, call, arguments, and message.
func TestBothModeRecoveryEquality(t *testing.T) {
	payload := map[string]any{
		"operation_id":          "P7391_5",
		"blocking_operation_id": "P7391_9",
		"error": map[string]any{
			"code": "device_busy", "message": "设备忙",
		},
		"recovery": map[string]any{
			"action": "check",
			"call": map[string]any{
				"tool":      "status",
				"arguments": map[string]any{"reference": "P7391_9", "wait_ms": 5000},
			},
		},
	}
	goodText := fakeResultText(payload, true)
	result := &sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: goodText}},
		StructuredContent: payload,
		IsError:           true,
	}
	if _, failure := project(result, resultModeBoth, ""); failure != nil {
		t.Fatalf("matching recovery rejected: %s %v", failure.reason, failure.fields)
	}

	mismatched := []struct {
		name     string
		recovery map[string]any
	}{
		{
			name: "different_ref",
			recovery: map[string]any{
				"action": "check",
				"call": map[string]any{
					"tool":      "status",
					"arguments": map[string]any{"reference": "P7391_5", "wait_ms": 5000},
				},
			},
		},
		{
			name: "different_wait_ms",
			recovery: map[string]any{
				"action": "check",
				"call": map[string]any{
					"tool":      "status",
					"arguments": map[string]any{"reference": "P7391_9"},
				},
			},
		},
		{
			name: "different_message",
			recovery: map[string]any{
				"action": "check",
				"call": map[string]any{
					"tool":      "status",
					"arguments": map[string]any{"reference": "P7391_9", "wait_ms": 5000},
				},
				"message": "Check the blocker.",
			},
		},
		{
			name: "different_action",
			recovery: map[string]any{
				"action": "stop",
			},
		},
	}
	for _, tc := range mismatched {
		t.Run(tc.name, func(t *testing.T) {
			badText := fakeResultText(map[string]any{
				"operation_id":          payload["operation_id"],
				"blocking_operation_id": payload["blocking_operation_id"],
				"error":                 payload["error"],
				"recovery":              tc.recovery,
			}, true)
			badResult := &sdk.CallToolResult{
				Content:           []sdk.Content{&sdk.TextContent{Text: badText}},
				StructuredContent: payload,
				IsError:           true,
			}
			if _, failure := project(badResult, resultModeBoth, ""); failure == nil ||
				failure.reason != "both_mode_recovery_mismatch" {
				t.Fatalf("%s = %v, want both_mode_recovery_mismatch", tc.name, failure)
			}
		})
	}
	noRecText := fakeResultText(map[string]any{
		"operation_id":          payload["operation_id"],
		"blocking_operation_id": payload["blocking_operation_id"],
		"error":                 payload["error"],
	}, true)
	if _, failure := project(&sdk.CallToolResult{
		Content:           []sdk.Content{&sdk.TextContent{Text: noRecText}},
		StructuredContent: payload,
		IsError:           true,
	}, resultModeBoth, ""); failure == nil || failure.reason != "both_mode_recovery_mismatch" {
		t.Fatalf("missing text recovery = %v, want both_mode_recovery_mismatch", failure)
	}
}

func TestDecodeResultTextDiagnosisSchedule(t *testing.T) {
	line := `diagnosis.schedule=[{"operation_id":"P1","tool":"app.find","cache_hit":false,"wait_ms":7,"queue_depth":1,"enqueue_seq":2,"acquire_seq":4,"release_seq":5}]`
	text := "result v4 ok\ndiagnosis summary=\"probe\" coverage=own_records truncated=false\ndiagnosis.issues=[]\n" + line + "\ndiagnosis.timing_ms={}\nend result\n"
	decoded, failure := decodeResultText(text)
	if failure != nil {
		t.Fatalf("diagnosis schedule rejected: %s", failure.reason)
	}
	schedule := decoded.object["diagnosis"].(map[string]any)["schedule"].([]any)
	if len(schedule) != 1 || schedule[0].(map[string]any)["cache_hit"] != false {
		t.Fatal("lost explicit miss")
	}
	if _, failure := decodeResultText(strings.Replace(text, line, line+"\n"+line, 1)); failure == nil {
		t.Fatal("duplicate schedule accepted")
	}
}

// noteFixtureBase returns the canonical multi-note projection used by the
// decoder tamper controls. It carries two warnings, a full-screen image and a
// standalone watch summary so the expected tail is contact_sheet, text_prefix,
// text_focus_conflict in table order.
func noteFixtureBase() string {
	return "result v4 ok op=P1\n" +
		"warning code=text_readback_mismatch stage=verify reason=suspected_decorated_prefix expected_len=4 actual_len=8\n" +
		"warning code=text_focus_conflict stage=focus reason=multiple_focused_editors refs=n1\n" +
		"image 100x200 read_only screen=100x200 at=09:08:13\n" +
		"watch fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms\n" +
		probeNoteLine("contact_sheet") + "\n" +
		probeNoteLine("text_prefix") + "\n" +
		probeNoteLine("text_focus_conflict") + "\n" +
		"end result\n"
}

func noteFixtureTwo() string {
	return "result v4 ok op=P1\n" +
		"warning code=text_readback_mismatch stage=verify reason=suspected_decorated_prefix expected_len=4 actual_len=8\n" +
		"image 100x200 read_only screen=100x200 at=09:08:13\n" +
		"watch fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms\n" +
		probeNoteLine("contact_sheet") + "\n" +
		probeNoteLine("text_prefix") + "\n" +
		"end result\n"
}

func TestResultV4DecodesTopLevelWatch(t *testing.T) {
	const watchLine = "fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms"
	watchText := "result v4 ok\nwatch " + watchLine + "\nend result\n"
	decoded, failure := decodeResultText(watchText)
	if failure != nil {
		t.Fatalf("standalone watch rejected: %v %v", failure.reason, failure.fields)
	}
	watchObject, ok := lookupPath(decoded.object, []string{"watch"})
	if !ok {
		t.Fatal("watch object missing")
	}
	want := map[string]any{
		"fps": 1.0, "requested_frames": 2, "captured_frames": 2, "dropped_frames": 0,
		"cols": 2, "rows": 1, "elapsed_ms": int64(1000),
		"frame_offsets_ms": []any{int64(0), int64(500)},
	}
	if !semanticEqual(watchObject, want) {
		t.Fatalf("watch object = %#v", watchObject)
	}

	// A frozen no-image replay carries only the summary and still decodes.
	payload := map[string]any{
		"watch": map[string]any{
			"fps": 1, "requested_frames": 2, "captured_frames": 2, "dropped_frames": 0,
			"cols": 2, "rows": 1, "elapsed_ms": 1000,
			"frame_offsets_ms": []any{0, 500},
		},
	}
	if _, failure := project(&sdk.CallToolResult{
		Content: []sdk.Content{&sdk.TextContent{Text: watchText}}, StructuredContent: payload,
	}, resultModeBoth); failure != nil {
		t.Fatalf("both-mode watch parity: %v %v", failure.reason, failure.fields)
	}

	// The act_watch complete summary uses the identical structure.
	actWatchText := "result v4 ok\nact_watch status=complete start_after=10ms to_tree=20ms " + watchLine + "\nend result\n"
	actDecoded, failure := decodeResultText(actWatchText)
	if failure != nil {
		t.Fatalf("act_watch summary rejected: %v %v", failure.reason, failure.fields)
	}
	summary, ok := lookupPath(actDecoded.object, []string{"act_watch", "summary"})
	if !ok || !semanticEqual(summary, watchObject) {
		t.Fatalf("act_watch summary = %#v, want %#v", summary, watchObject)
	}
}

func TestResultV4WatchRejectsMalformed(t *testing.T) {
	bad := []struct {
		name   string
		line   string
		reason string
	}{
		{"missing dropped", "fps=1 frames=2/2 grid=2x1 elapsed=1000ms offsets=0,500ms", ""},
		{"missing offsets", "fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms", "text_result_watch_invalid"},
		{"captured above requested", "fps=1 frames=3/2 dropped=0 grid=3x1 elapsed=1000ms offsets=0,100,200ms", "text_result_watch_invalid"},
		{"dropped mismatch", "fps=1 frames=2/2 dropped=1 grid=2x1 elapsed=1000ms offsets=0,500ms", "text_result_watch_invalid"},
		{"captured below minimum", "fps=1 frames=1/2 dropped=1 grid=1x1 elapsed=1000ms offsets=0ms", "text_result_watch_invalid"},
		{"grid without rows", "fps=1 frames=2/2 dropped=0 grid=2 elapsed=1000ms offsets=0,500ms", "text_result_watch_invalid"},
		{"grid empty trailing row", "fps=1 frames=2/2 dropped=0 grid=2x3 elapsed=1000ms offsets=0,500ms", "text_result_watch_invalid"},
		{"fps out of set", "fps=3 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms", "text_result_watch_invalid"},
		{"fps non canonical", "fps=1.0 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms", "text_result_watch_invalid"},
		{"fps text", "fps=slow frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms", "text_result_watch_invalid"},
		{"frames shape", "fps=1 frames=2-2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms", "text_result_watch_invalid"},
		{"elapsed without ms", "fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000 offsets=0,500ms", "text_result_watch_invalid"},
		{"offsets without ms", "fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500", "text_result_watch_invalid"},
		{"offsets decrease", "fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=100,0ms", "text_result_watch_invalid"},
		{"extra token", "fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms future=1", ""},
		{"reordered columns", "frames=2/2 fps=1 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms", "text_result_watch_invalid"},
		{"double space", "fps=1  frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms", ""},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			_, failure := decodeResultText("result v4 ok\nwatch " + tc.line + "\nend result\n")
			if failure == nil {
				t.Fatalf("accepted malformed watch line %q", tc.line)
			}
			if tc.reason != "" && failure.reason != tc.reason {
				t.Fatalf("failure = %s, want %s", failure.reason, tc.reason)
			}
		})
	}
	// watch after session is out of rank order.
	orderText := "result v4 ok\nsession active mode=virtual origin=P1\nwatch fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms\nend result\n"
	if _, failure := decodeResultText(orderText); failure == nil || failure.reason != "text_result_order_invalid" {
		t.Fatalf("watch order failure = %v, want text_result_order_invalid", failure)
	}
}

func TestResultV4DecodesDerivedNotesPositive(t *testing.T) {
	cases := []struct {
		name string
		text string
	}{
		{"crop_map", "result v4 ok op=P1\n" +
			"image 20x40 read_only screen=20x100@115 rot=1 crop=[0,30,20,70] at=09:08:13\n" +
			probeNoteLine("crop_map") + "\nend result\n"},
		{"contact_sheet", "result v4 ok op=P1\n" +
			"image 100x200 read_only screen=100x200 at=09:08:13\n" +
			"watch fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms\n" +
			probeNoteLine("contact_sheet") + "\nend result\n"},
		{"text_enter_newline", "result v4 ok\n" +
			"warning code=text_enter_newline stage=submit reason=newline_inserted\n" +
			probeNoteLine("text_enter_newline") + "\nend result\n"},
		{"text_prefix", "result v4 ok\n" +
			"warning code=text_readback_mismatch stage=verify reason=suspected_decorated_prefix expected_len=4 actual_len=8\n" +
			probeNoteLine("text_prefix") + "\nend result\n"},
		{"text_readback", "result v4 ok\n" +
			"warning code=text_readback_mismatch stage=verify reason=length_changed expected_len=7 actual_len=5\n" +
			probeNoteLine("text_readback") + "\nend result\n"},
		{"text_readback_unavailable", "result v4 ok\n" +
			"warning code=text_readback_unavailable stage=verify reason=node_stale\n" +
			probeNoteLine("text_readback") + "\nend result\n"},
		{"text_focus_conflict", "result v4 ok\n" +
			"warning code=text_focus_conflict stage=focus reason=multiple_focused_editors refs=n1\n" +
			probeNoteLine("text_focus_conflict") + "\nend result\n"},
		{"touch_warning", "result v4 ok\n" +
			"warning code=ambiguous_point refs=n1,n2\n" +
			probeNoteLine("touch_warning") + "\nend result\n"},
		{"queued", "result v4 ok op=P1 state=running phase=queued\n" +
			probeNoteLine("queued") + "\nend result\n"},
		{"wait_timeout_met", "result v4 ok\n" +
			"wait trigger=timeout observation=O7 condition=met matches=[n4] total=1 elapsed_ms=1000\n" +
			probeNoteLine("wait_timeout_met") + "\nend result\n"},
		{"wait_timeout_unmet", "result v4 ok\n" +
			"wait trigger=timeout observation=O7 condition=unmet matches=[n4] total=1 elapsed_ms=1000\n" +
			probeNoteLine("wait_timeout") + "\nend result\n"},
		{"wait_timeout_unknown", "result v4 ok\n" +
			"wait trigger=timeout observation=O3 condition=unknown elapsed_ms=1200\n" +
			probeNoteLine("wait_timeout") + "\nend result\n"},
		{"wait_timeout_omitted_condition", "result v4 ok\n" +
			"wait trigger=timeout elapsed_ms=1200\n" +
			probeNoteLine("wait_timeout") + "\nend result\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			decoded, failure := decodeResultText(tc.text)
			if failure != nil {
				t.Fatalf("rejected valid note projection: %v %v\n%s", failure.reason, failure.fields, tc.text)
			}
			if _, present := decoded.object["note"]; present {
				t.Fatal("note became a virtual fact key")
			}
		})
	}
	// No-note projections stay valid.
	for _, text := range []string{
		"result v4 ok\nend result\n",
		"result v4 ok op=P1\nimage 100x200 read_only screen=100x200 at=09:08:13\nend result\n",
		"result v4 ok\nwait trigger=elapsed elapsed_ms=3010\nend result\n",
	} {
		if _, failure := decodeResultText(text); failure != nil {
			t.Fatalf("rejected no-note projection: %v %v", failure.reason, failure.fields)
		}
	}
}

func TestResultV4DerivedNotesDecoderRejectsTampering(t *testing.T) {
	base := noteFixtureBase()
	if _, failure := decodeResultText(base); failure != nil {
		t.Fatalf("baseline note text rejected: %v %v\n%s", failure.reason, failure.fields, base)
	}
	base2 := noteFixtureTwo()
	if _, failure := decodeResultText(base2); failure != nil {
		t.Fatalf("baseline two-note text rejected: %v %v\n%s", failure.reason, failure.fields, base2)
	}
	recoveryValid := "result v4 ok op=P1 state=running phase=queued\n" +
		`recovery check status({"reference":"P1","wait_ms":5000})` + "\n" +
		probeNoteLine("queued") + "\nend result\n"
	if _, failure := decodeResultText(recoveryValid); failure != nil {
		t.Fatalf("baseline recovery/note text rejected: %v %v\n%s", failure.reason, failure.fields, recoveryValid)
	}
	lines := strings.Split(strings.TrimSuffix(base, "\n"), "\n")
	tampered := []struct {
		name string
		text string
	}{
		{"missing expected note", strings.Join(append(append([]string{}, lines[:7]...), lines[8:]...), "\n") + "\n"},
		{"extra unexpected note", strings.Replace(base2, "end result\n", probeNoteLine("touch_warning")+"\nend result\n", 1)},
		{"reordered notes", strings.Join([]string{lines[0], lines[1], lines[2], lines[3], lines[4], lines[5], lines[7], lines[6], lines[8]}, "\n") + "\n"},
		{"changed note text", strings.Replace(base, resultV4NoteTexts["contact_sheet"], "contact sheet frames are tiled and scale separately; never use sheet coordinates as screen coordinates", 1)},
		{"fourth note", strings.Replace(base, "end result\n", probeNoteLine("wait_timeout")+"\nend result\n", 1)},
		{"duplicate kind", strings.Replace(base2, "end result\n", probeNoteLine("contact_sheet")+"\nend result\n", 1)},
		{"unknown kind", strings.Replace(base2, "end result\n", "note future_note \"text\"\nend result\n", 1)},
		{"note before recovery", "result v4 ok op=P1 state=running phase=queued\n" +
			probeNoteLine("queued") + "\n" + `recovery check status({"reference":"P1","wait_ms":5000})` + "\nend result\n"},
		{"json v1 after note", strings.Replace(base, "end result\n", "json v1 path=\"/foo\" value=1\nend result\n", 1)},
		{"body line after note", strings.Replace(base, "end result\n", "can_start=true\nend result\n", 1)},
		{"block after note", strings.Replace(base, "end result\n", "tree v8 full\nend result\n", 1)},
		{"blank line after note", strings.Replace(base, "end result\n", "\nend result\n", 1)},
	}
	for _, tc := range tampered {
		t.Run(tc.name, func(t *testing.T) {
			if _, failure := decodeResultText(tc.text); failure == nil {
				t.Fatalf("accepted tampered note text:\n%s", tc.text)
			}
		})
	}
}

func TestResultV4NoteOracleSuppressesImageError(t *testing.T) {
	if notes := expectedResultV4Notes(canonicalNoteFacts{
		hasCanonicalImage: true, hasImageSize: true, hasImageCrop: true,
		hasImageError: true, hasWatchLine: true, actWatchComplete: true,
	}); len(notes) != 0 {
		t.Fatalf("oracle emitted notes despite hasImageError: %+v", notes)
	}
	if notes := expectedResultV4Notes(canonicalNoteFacts{
		hasCanonicalImage: true, hasImageSize: true, hasImageCrop: true, hasWatchLine: true,
	}); len(notes) != 2 || notes[0].kind != "crop_map" || notes[1].kind != "contact_sheet" {
		t.Fatalf("oracle order = %+v", notes)
	}

	// A /image/error fallback suppresses contact_sheet even with a watch line.
	fallbackText := "result v4 ok op=P1\n" +
		"image 100x200 read_only screen=100x200 at=09:08:13\n" +
		"watch fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms\n" +
		"json v1 path=\"/image/error\" value={\"code\":\"image_capture\"}\n" +
		"end result\n"
	if _, failure := decodeResultText(fallbackText); failure != nil {
		t.Fatalf("image error fallback projection rejected: %v %v", failure.reason, failure.fields)
	}
	forged := strings.Replace(fallbackText, "end result\n", probeNoteLine("contact_sheet")+"\nend result\n", 1)
	if _, failure := decodeResultText(forged); failure == nil || failure.reason != "text_result_note_mismatch" {
		t.Fatalf("forged contact_sheet failure = %v, want text_result_note_mismatch", failure)
	}

	// The canonical image.error line has the same suppression effect.
	canonicalErrorText := "result v4 ok op=P1\n" +
		"image 100x200 read_only screen=100x200 at=09:08:13\n" +
		"image.error image_capture \"failed\"\n" +
		"watch fps=1 frames=2/2 dropped=0 grid=2x1 elapsed=1000ms offsets=0,500ms\n" +
		"end result\n"
	if _, failure := decodeResultText(canonicalErrorText); failure != nil {
		t.Fatalf("canonical image.error projection rejected: %v %v", failure.reason, failure.fields)
	}
	forgedCanonical := strings.Replace(canonicalErrorText, "end result\n", probeNoteLine("contact_sheet")+"\nend result\n", 1)
	if _, failure := decodeResultText(forgedCanonical); failure == nil || failure.reason != "text_result_note_mismatch" {
		t.Fatalf("forged canonical contact_sheet failure = %v, want text_result_note_mismatch", failure)
	}

	// A bare top-level image line carrying only image.error is also canonical.
	bareImageText := "result v4 ok op=P1\nimage\nimage.error image_capture \"failed\"\nend result\n"
	if _, failure := decodeResultText(bareImageText); failure != nil {
		t.Fatalf("bare image error projection rejected: %v %v", failure.reason, failure.fields)
	}
	forgedBare := strings.Replace(bareImageText, "end result\n", probeNoteLine("crop_map")+"\nend result\n", 1)
	if _, failure := decodeResultText(forgedBare); failure == nil || failure.reason != "text_result_note_mismatch" {
		t.Fatalf("forged bare crop_map failure = %v, want text_result_note_mismatch", failure)
	}
}

func TestDecodeResultTextDiagnosisHistory(t *testing.T) {
	line := `diagnosis.historical_issues=[{"phase":"cleanup","code":"retired_cleanup_dropped"}]`
	text := "result v4 ok\ndiagnosis summary=\"own\" coverage=own_records truncated=false\ndiagnosis.issues=[]\n" + line + "\nend result\n"
	decoded, failure := decodeResultText(text)
	if failure != nil {
		t.Fatal(failure.reason)
	}
	history := decoded.object["diagnosis"].(map[string]any)["historical_issues"].([]any)
	if len(history) != 1 || history[0].(map[string]any)["code"] != "retired_cleanup_dropped" {
		t.Fatal("lost history")
	}
	if _, failure := decodeResultText(strings.Replace(text, line, line+"\n"+line, 1)); failure == nil {
		t.Fatal("accepted duplicate history")
	}
}
