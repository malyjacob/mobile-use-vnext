package main

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

// v7FullText wraps one compact full body into a complete result projection.
func v7FullText(body string, nodes string) string {
	return "result v4 ok\nobs O4821_1\n\n" +
		"tree v7 full nodes=" + nodes + "\n\n" + body + "end tree\nend result\n"
}

// v7DeltaText wraps one compact delta body into a complete result projection.
func v7DeltaText(body string, changes string, observation string) string {
	return "result v4 ok\nobs " + observation + "\n\n" +
		"tree v7 delta base=O4821_1 changes=" + changes + "\n\n" + body +
		"end tree\nend result\n"
}

// Only root and scroll deliver a rectangle. Every role may report an unknown
// rectangle with "-", while known ordinary nodes omit the column.
func TestV7CompactGeometryBindsRoleToDeliveredForm(t *testing.T) {
	accepted := []struct {
		name  string
		body  string
		nodes string
	}{
		{
			name: "every role in its delivered form",
			body: "n1 root 0,0,1080,2400\n" +
				" n2 scroll 0,300,1080,2400 axis=y\n" +
				" n3 button \"设置\"\n" +
				" n4 input value=\"\"\n" +
				" n5 text - \"说明\"\n" +
				" n6 image\n" +
				" n7 group \"分组\"\n" +
				" n8 scroll - axis=both\n" +
				" n9 \"120,300\"\n",
			nodes: "9",
		},
		{
			name:  "view with label and view with action only",
			body:  "n1 root 0,0,1080,2400\n n2 view \"@\" tap\n n3 tap\n",
			nodes: "3",
		},
		{
			name:  "hidden geometry omits the column",
			body:  "n1 root 0,0,1080,2400\n n2 \"hidden text\"\n n3 view tap\n",
			nodes: "3",
		},
		{
			name:  "unknown root and disabled scroll gesture",
			body:  "n1 root -\n n2 scroll 0,0,1,1 !swipe\n n3 button -\n",
			nodes: "3",
		},
	}
	for _, testCase := range accepted {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(v7FullText(testCase.body, testCase.nodes)); failure != nil {
				t.Fatalf("valid v7 compact geometry rejected: %s %v",
					failure.reason, failure.fields)
			}
		})
	}

	rejected := []struct {
		name string
		body string
	}{
		{name: "root keeps its rectangle", body: "n1 root 540,1200\n"},
		{name: "scroll keeps its rectangle", body: "n1 root 0,0,1080,2400\n n2 scroll 540,1200\n"},
		{name: "hidden root", body: "n1 root\n"},
		{name: "hidden scroll", body: "n1 root -\n n2 scroll !swipe\n"},
		{name: "point on button", body: "n1 root -\n n2 button 20,30 \"保存\"\n"},
		{name: "point on default view", body: "n1 root -\n n2 20,30 tap\n"},
		{name: "rectangle on button", body: "n1 root 0,0,1080,2400\n n2 button 0,0,1,1\n"},
		{name: "rectangle on text", body: "n1 root 0,0,1080,2400\n n2 text 0,0,1,1 \"说明\"\n"},
		{name: "rectangle on input", body: "n1 root 0,0,1080,2400\n n2 input 0,0,1,1 value=\"\"\n"},
		{name: "rectangle on default view", body: "n1 root 0,0,1080,2400\n n2 0,0,1,1\n"},
		{name: "inverted rectangle", body: "n1 root 10,0,5,2400\n"},
	}
	for _, testCase := range rejected {
		t.Run(testCase.name, func(t *testing.T) {
			frame := v7FullText(testCase.body, strconv.Itoa(strings.Count(testCase.body, "\n")))
			if _, failure := decodeResultText(frame); failure == nil ||
				failure.reason != "text_tree_body_invalid" {
				t.Fatalf("failure = %v, want text_tree_body_invalid", failure)
			}
		})
	}
}

// The "@" marker resolves to the nearest strict ancestor that
// actually delivered geometry (hidden and unknown columns are skipped), the
// resolved form must still match the role, and each added or replaced subtree
// starts with its own ancestor stack.
func TestV7AtAbbreviationResolvesNearestDeliveredAncestor(t *testing.T) {
	accepted := []struct {
		name  string
		body  string
		nodes string
	}{
		{
			name:  "nested rectangle abbreviation",
			body:  "n1 root 0,0,1080,2400\n n2 scroll 0,0,100,100\n  n3 scroll @ !swipe\n",
			nodes: "3",
		},
		{
			name:  "rectangle abbreviation follows the root",
			body:  "n1 root 0,0,1080,2400\n n2 scroll @ axis=y\n",
			nodes: "2",
		},
		{
			name:  "hidden and unknown ancestors are skipped",
			body:  "n1 root 0,0,1080,2400\n n2 button \"设置\"\n  n3 \"hidden\"\n   n4 view -\n    n5 scroll @\n",
			nodes: "5",
		},
	}
	for _, testCase := range accepted {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(v7FullText(testCase.body, testCase.nodes)); failure != nil {
				t.Fatalf("valid @ abbreviation rejected: %s %v", failure.reason, failure.fields)
			}
		})
	}

	// An added subtree keeps its own ancestor stack, so a nested "@" resolves
	// against the subtree root and never against the block or its base.
	addSubtree := v7DeltaText("+ n20 scroll 0,0,10,10\n n21 scroll @\n", "1", "O4821_2")
	if _, failure := decodeResultText(addSubtree); failure != nil {
		t.Fatalf("subtree-local @ abbreviation rejected: %s %v", failure.reason, failure.fields)
	}

	rejected := []struct {
		name string
		text string
	}{
		{
			name: "no delivered ancestor",
			text: v7FullText("n1 root -\n n2 scroll @\n", "2"),
		},
		{
			name: "no reference across sibling definitions",
			text: v7DeltaText("+ n20 scroll 0,0,10,10\n= n21 view\n n22 scroll @\n", "2", "O4821_2"),
		},
		{
			name: "ordinary nodes cannot abbreviate rectangles",
			text: v7FullText("n1 root 0,0,1080,2400\n n2 button @\n", "2"),
		},
		{
			name: "subtree root has no ancestor stack",
			text: v7DeltaText("+ n20 scroll @\n", "1", "O4821_2"),
		},
		{
			name: "chain definition never abbreviates",
			text: v7FullText(
				"n1 root 0,0,1080,2400\n chain [n10 n11] scroll @ \"分组\"\n", "3"),
		},
	}
	for _, testCase := range rejected {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(testCase.text); failure == nil ||
				failure.reason != "text_tree_body_invalid" {
				t.Fatalf("failure = %v, want text_tree_body_invalid", failure)
			}
		})
	}
}

func TestV7DeltaRejectsLegacyDefinitions(t *testing.T) {
	for _, prefix := range []string{"+ ", "= "} {
		for _, body := range []string{
			"n2 button 10,20", "n2 group\n n3 button 10,20",
			"n2 scroll", "n2 group\n n3 scroll",
			"n2 scroll 0,0,10,10\n n3 view @", "n2 group\n n3 view 0,0,10,10",
		} {
			text := v7DeltaText(prefix+body+"\n", "1", "O4821_2")
			if _, failure := decodeResultText(text); failure == nil || failure.reason != "text_tree_body_invalid" {
				t.Errorf("definition %q: got %v, want text_tree_body_invalid", prefix+body, failure)
			}
		}
	}
}

func TestV7DeltaEmptyBlockAndEmptySet(t *testing.T) {
	if _, failure := decodeResultText(v7DeltaText("", "0", "O4821_2")); failure != nil {
		t.Fatalf("valid empty delta rejected: %v", failure)
	}
	if _, failure := decodeResultText(v7DeltaText("~ n2\n", "1", "O4821_2")); failure == nil ||
		failure.reason != "text_tree_body_invalid" {
		t.Fatalf("empty set: got %v, want text_tree_body_invalid", failure)
	}
}

// A set line carries no role. Only hidden, null and a four-sided rectangle
// can be checked without consulting the baseline.
func TestV7DeltaSetBoundsForms(t *testing.T) {
	accepted := []string{
		"~ n2 bounds=hidden\n",
		"~ n2 bounds=null\n",
		"~ n2 bounds=[0,300,1080,2400]\n",
		"~ n6 bounds=hidden checked=false\n",
	}
	for _, body := range accepted {
		t.Run("accept "+body, func(t *testing.T) {
			if _, failure := decodeResultText(v7DeltaText(body, "1", "O4821_2")); failure != nil {
				t.Fatalf("valid set bounds rejected: %s %v", failure.reason, failure.fields)
			}
		})
	}

	rejected := []string{
		"~ n2 bounds=@\n",
		"~ n2 bounds=540,120\n",
		"~ n2 bounds=0,300,1080,2400\n",
		"~ n2 bounds=[540]\n",
		"~ n2 bounds=[540,120]\n",
		"~ n2 bounds=[1,2,3]\n",
		"~ n2 bounds=[1,2,3,4,5]\n",
		"~ n2 bounds=[]\n",
		"~ n2 bounds=hiddenish\n",
		"~ n2 bounds=[1,2]trailing\n",
	}
	for _, body := range rejected {
		t.Run("reject "+body, func(t *testing.T) {
			if _, failure := decodeResultText(v7DeltaText(body, "1", "O4821_2")); failure == nil ||
				failure.reason != "text_tree_bounds_invalid" {
				t.Fatalf("failure = %v, want text_tree_bounds_invalid", failure)
			}
		})
	}
}

// TestV7TruncatedColumnGrammar pins the contract 29 truncation column of the
// compact tree block. A complete node writes only the true fact, between
// resource= and context; the same column applies to chain and delta +/=
// definitions; a delta set line preserves both explicit booleans after
// resource=; and the detailed inspection view never carries the column at all.
func TestV7TruncatedColumnGrammar(t *testing.T) {
	acceptedFull := []struct {
		name  string
		body  string
		nodes string
	}{
		{
			name: "true after resource and before context",
			body: "n1 root 0,0,1080,2400\n" +
				" n2 button \"设置\" truncated=true\n" +
				" n3 text \"说明\" resource=\"id/text\" truncated=true context\n",
			nodes: "3",
		},
		{
			name: "chain definition keeps the same column",
			body: "n1 root 0,0,1080,2400\n" +
				" chain [n2 n3] group \"分组\" resource=\"id/group\" truncated=true\n",
			nodes: "3",
		},
	}
	for _, testCase := range acceptedFull {
		t.Run("full accept "+testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(
				v7FullText(testCase.body, testCase.nodes)); failure != nil {
				t.Fatalf("valid truncated full node rejected: %s %v",
					failure.reason, failure.fields)
			}
		})
	}

	acceptedDelta := []struct {
		name    string
		body    string
		changes string
	}{
		{
			name: "add and replace definitions",
			body: "+ n20 button \"x\" resource=\"id/x\" truncated=true\n" +
				"= n24 view resource=\"id/v\" truncated=true\n",
			changes: "2",
		},
		{
			name:    "set keeps both explicit values",
			body:    "~ n2 resource=\"id/b\" truncated=true\n~ n3 truncated=false\n",
			changes: "2",
		},
		{
			name:    "set keeps the column after an earlier flag",
			body:    "~ n4 checked=false resource=\"id/c\" truncated=true\n",
			changes: "1",
		},
		{
			name:    "set keeps an explicit false after resource",
			body:    "~ n5 resource=\"id/d\" truncated=false\n",
			changes: "1",
		},
	}
	for _, testCase := range acceptedDelta {
		t.Run("delta accept "+testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(
				v7DeltaText(testCase.body, testCase.changes, "O4821_2")); failure != nil {
				t.Fatalf("valid truncated delta line rejected: %s %v",
					failure.reason, failure.fields)
			}
		})
	}

	rejected := []struct {
		name   string
		text   string
		reason string
	}{
		{
			name: "full column before resource",
			text: v7FullText(
				"n1 root 0,0,1080,2400\n n2 text \"x\" truncated=true resource=\"r\"\n",
				"2"),
			reason: "text_tree_body_invalid",
		},
		{
			name: "full column before axis",
			text: v7FullText(
				"n1 root 0,0,1080,2400\n n2 scroll 0,0,1080,2400 truncated=true axis=y\n",
				"2"),
			reason: "text_tree_body_invalid",
		},
		{
			name: "full column after context",
			text: v7FullText(
				"n1 root 0,0,1080,2400\n n2 text \"x\" resource=\"r\" context truncated=true\n",
				"2"),
			reason: "text_tree_body_invalid",
		},
		{
			name: "full column repeated",
			text: v7FullText(
				"n1 root 0,0,1080,2400\n n2 text \"x\" resource=\"r\" truncated=true truncated=true\n",
				"2"),
			reason: "text_tree_body_invalid",
		},
		{
			name: "full node writes the default false",
			text: v7FullText(
				"n1 root 0,0,1080,2400\n n2 text \"x\" truncated=false\n",
				"2"),
			reason: "text_tree_flag_default",
		},
		{
			name: "full node writes null",
			text: v7FullText(
				"n1 root 0,0,1080,2400\n n2 text \"x\" truncated=null\n",
				"2"),
			reason: "text_tree_flag_invalid",
		},
		{
			name: "full node writes an unknown word",
			text: v7FullText(
				"n1 root 0,0,1080,2400\n n2 text \"x\" truncated=maybe\n",
				"2"),
			reason: "text_tree_flag_invalid",
		},
		{
			name: "full node member has no value",
			text: v7FullText(
				"n1 root 0,0,1080,2400\n n2 text \"x\" truncated\n",
				"2"),
			reason: "text_tree_flag_invalid",
		},
		{
			name: "delta add writes the default false",
			text: v7DeltaText(
				"+ n20 button \"x\" truncated=false\n", "1", "O4821_2"),
			reason: "text_tree_flag_default",
		},
		{
			name:   "set line writes null",
			text:   v7DeltaText("~ n2 truncated=null\n", "1", "O4821_2"),
			reason: "text_tree_flag_invalid",
		},
		{
			name:   "set line writes an unknown word",
			text:   v7DeltaText("~ n2 truncated=maybe\n", "1", "O4821_2"),
			reason: "text_tree_flag_invalid",
		},
		{
			name:   "set line member has no value",
			text:   v7DeltaText("~ n2 truncated\n", "1", "O4821_2"),
			reason: "text_tree_flag_invalid",
		},
		{
			name:   "set line column before resource",
			text:   v7DeltaText("~ n2 truncated=true resource=\"r\"\n", "1", "O4821_2"),
			reason: "text_tree_flag_invalid",
		},
		{
			name:   "set line column repeated",
			text:   v7DeltaText("~ n2 truncated=true truncated=false\n", "1", "O4821_2"),
			reason: "text_tree_flag_invalid",
		},
	}
	for _, testCase := range rejected {
		t.Run("reject "+testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(testCase.text); failure == nil ||
				failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}
}

// TestInspectRejectsTruncatedColumn pins the detailed view half of the same
// contract: inspect v4 always delivers full text, so neither the true fact nor
// its default spelling is writable there.
func TestInspectRejectsTruncatedColumn(t *testing.T) {
	header := "inspect v4 scope=tree observation=O1 revision=1 captured_at=22:00:00 " +
		"tree_scope=reported_visible_with_context view=detailed nodes=1 entries=1\n\n"
	rejected := []struct {
		name   string
		node   string
		reason string
	}{
		{
			name:   "detailed node writes true",
			node:   "n1 root [0,0,1080,2400] truncated=true\n",
			reason: "text_inspect_flag_invalid",
		},
		{
			name:   "detailed node writes false",
			node:   "n1 root [0,0,1080,2400] truncated=false\n",
			reason: "text_inspect_flag_default",
		},
		{
			name:   "detailed node writes null",
			node:   "n1 root [0,0,1080,2400] truncated=null\n",
			reason: "text_inspect_flag_invalid",
		},
	}
	for _, testCase := range rejected {
		t.Run(testCase.name, func(t *testing.T) {
			text := "result v4 ok\n\n" + header + testCase.node + "end inspect\nend result\n"
			if _, failure := decodeResultText(text); failure == nil ||
				failure.reason != testCase.reason {
				t.Fatalf("failure = %v, want %s", failure, testCase.reason)
			}
		})
	}

	t.Run("query matches keep the same ban", func(t *testing.T) {
		queryHeader := "inspect v4 scope=query observation=O1 revision=1 captured_at=22:00:00 " +
			"tree_scope=reported_visible_with_context view=detailed " +
			"matches=1 total=1 truncated=false nodes=2 entries=2\n\n"
		text := "result v4 ok\n\n" + queryHeader +
			"match 1/1 path=[n1 n2]\nn1 group [0,0,10,10]\n  n2 text [0,0,5,5] " +
			"truncated=true\nend inspect\nend result\n"
		if _, failure := decodeResultText(text); failure == nil ||
			failure.reason != "text_inspect_flag_invalid" {
			t.Fatalf("failure = %v, want text_inspect_flag_invalid", failure)
		}
	})
}

func TestObsLineChangeTokenGrammar(t *testing.T) {
	const prefix = "result v4 ok\nobs O4821_85 "
	const suffix = "\n\ntree v7 delta base=_72 changes=0\n\nend tree\nend result\n"
	for _, test := range []struct{ line, tree, visual string }{
		{"tree_change=unchanged", "unchanged", ""},
		{"tree_change=matched_base", "matched_base", ""},
		{"visual_change=unchanged", "", "unchanged"},
		{"tree_change=detail_only visual_change=minor", "detail_only", "minor"},
		{"at=22:08:55 tree_change=unchanged visual_change=major rot=2", "unchanged", "major"},
		{"status=partial visual_change=unknown missing=image", "", "unknown"},
	} {
		t.Run(test.line, func(t *testing.T) {
			decoded, failure := decodeResultText(prefix + test.line + suffix)
			if failure != nil {
				t.Fatalf("decode: %v", failure)
			}
			observation := decoded.view.Observation
			if observation == nil || observation.TreeChange != test.tree || observation.VisualChange != test.visual {
				t.Fatalf("unexpected observation: %+v", observation)
			}
		})
	}
	for _, line := range []string{
		"change=unchanged", "hint=snap", "hint=wait_for", "visual=loading", "visual=image_heavy(52%)",
		"tree_change=", "visual_change=", "tree_change=unknown", "visual_change=detail_only",
		"tree_change=changed", "visual_change=Major", "visual_change=null", "visual_change=\"\"",
		"visual_change=minor tree_change=unchanged", "visual_change=major at=22:08:55",
		"screen=1080x2400 tree_change=detail_only", "rot=2 visual_change=minor",
		"tree_change=unchanged tree_change=matched_base", "visual_change=major visual_change=major",
	} {
		t.Run(line, func(t *testing.T) {
			if _, failure := decodeResultText(prefix + line + suffix); failure == nil || failure.reason != "text_result_obs_invalid" {
				t.Fatalf("failure = %v, want text_result_obs_invalid", failure)
			}
		})
	}
	for _, test := range []struct{ line, reason string }{
		{"visual_change=minor quality=unstable(max_samples)", "text_result_obs_quality_present"},
		{"tree_change=matched_base visual_change=unknown", "observation_visual_change_with_matched_base"},
	} {
		if _, failure := decodeResultText(prefix + test.line + suffix); failure == nil || failure.reason != test.reason {
			t.Fatalf("failure = %v, want %s", failure, test.reason)
		}
	}
}

// TestInspectKeepsBracketedRectanglesForEveryRole pins the detailed contract: the
// inspection body always delivers the bracketed four-sided rectangle, whatever the
// role, and never a center point or the compact "@" abbreviation.
func TestInspectKeepsBracketedRectanglesForEveryRole(t *testing.T) {
	header := "inspect v4 scope=tree observation=O1 revision=1 captured_at=22:00:00 " +
		"tree_scope=reported_visible_with_context view=detailed nodes=5 entries=5\n\n"
	accepted := header +
		"n1 root [0,0,1080,2400]\n" +
		"  n2 button [0,0,10,10] \"设置\"\n" +
		"  n3 scroll [0,300,1080,2400] swipe axis=y\n" +
		"  n4 input [0,0,10,10] value=\"\"\n" +
		"  n5 text -\n" +
		"end inspect\n"
	if _, failure := decodeResultText("result v4 ok\n\n" + accepted + "end result\n"); failure != nil {
		t.Fatalf("bracketed detailed rectangles rejected: %s %v", failure.reason, failure.fields)
	}

	rejected := []struct {
		name string
		body string
	}{
		{
			name: "point geometry",
			body: header + "n1 root [0,0,1080,2400]\n  n2 button 540,120\nend inspect\n",
		},
		{
			name: "abbreviated geometry",
			body: header + "n1 root [0,0,1080,2400]\n  n2 view @\nend inspect\n",
		},
		{
			name: "unbracketed rectangle",
			body: header + "n1 root [0,0,1080,2400]\n  n2 button 0,0,10,10\nend inspect\n",
		},
	}
	for _, testCase := range rejected {
		t.Run(testCase.name, func(t *testing.T) {
			text := "result v4 ok\n\n" + testCase.body + "end result\n"
			if _, failure := decodeResultText(text); failure == nil ||
				failure.reason != "text_inspect_body_invalid" {
				t.Fatalf("failure = %v, want text_inspect_body_invalid", failure)
			}
		})
	}
}

// Old blocks must be rejected even if their nodes fit the new grammar.
func TestV7RejectsLegacyTreeBlockHeaders(t *testing.T) {
	for _, text := range []string{
		"result v4 ok\nobs O4821_1\n\ntree v4 full nodes=1\n\nn1 root 0,0,1080,2400\nend tree\nend result\n",
		"result v4 ok\nobs O4821_1\n\ntree v4 delta base=O4821_1 changes=0\n\nend tree\nend result\n",
		"result v4 ok\nobs O4821_1\n\ntree v6 full nodes=1\n\nn1 root 0,0,1080,2400\nend tree\nend result\n",
		"result v4 ok\nobs O4821_2\n\ntree v6 delta base=_1 changes=0\n\nend tree\nend result\n",
	} {
		if _, failure := decodeResultText(text); failure == nil ||
			failure.reason != "text_result_block_unknown" {
			t.Fatalf("failure = %v, want text_result_block_unknown", failure)
		}
	}
	// The v7 header check cannot be satisfied by a legacy block either.
	projected := &callResult{texts: []string{
		"result v4 ok\nobs O4821_1\n\ntree v6 full nodes=1\n\nn1 root 0,0,1080,2400\nend tree\nend result\n",
	}}
	if _, failure := treeBlockText(projected, "tree v7 full nodes="); failure == nil ||
		failure.reason != "text_tree_block_missing" {
		t.Fatalf("v6 block satisfied the v7 header check: %v", failure)
	}
}

// Drive the fake adapter with the same key action and image request as the probe.
func TestProbeActAcceptsVisualChange(t *testing.T) {
	for _, mode := range []string{resultModeBoth, resultModeText, resultModeStructured} {
		t.Run(mode, func(t *testing.T) {
			adapter := newFakeAdapter()
			adapter.resultMode = mode
			adapter.visualChange = "major"
			session := startFakeAdapter(t, adapter)
			var output bytes.Buffer
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			runner := &probe{reporter: newReporter(&output), session: session, resultMode: mode}
			if !runner.actCheck(ctx, "O4821_1") {
				t.Fatalf("act with visual change failed:\n%s", output.String())
			}
			if !strings.Contains(output.String(), "visual_change=major") || !strings.Contains(output.String(), "tree_change=") || !strings.Contains(output.String(), "elapsed_ms=") {
				t.Fatalf("missing change diagnostic on successful act: %s", output.String())
			}
		})
	}
}
