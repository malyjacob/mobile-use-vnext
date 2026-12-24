package main

import (
	"testing"
)

func geometryColumnsFullFrame(body string) string { return v8FullText(body + "\n") }

// TestAnonymousChainShorthandDecodes is the positive gate for the historical
// bare `[n2 n3]` anonymous chain: the reader decodes it in a compact tree even
// though the canonical v8 encoder never emits it and the live smoke gate still
// rejects every chain in product output.
func TestAnonymousChainShorthandDecodes(t *testing.T) {
	full := geometryColumnsFullFrame("n1 root 0,0,100,100\n [n2 n3]")
	if _, failure := decodeResultText(full); failure != nil {
		t.Fatalf("bare shorthand full tree rejected: %s %v", failure.reason, failure.fields)
	}
	if _, failure := decodeResultText(v8DeltaText("children n1\n n20\n  [n21 n22]\n")); failure == nil {
		t.Fatal("bare shorthand in delta accepted")
	}
	rejected := []struct {
		name string
		text string
	}{
		{
			name: "shorthand as delta definition root",
			text: "result v4 ok\nobs O4821_2\n\ntree v8 delta base=O4821_1\n\n" +
				"[n21 n22]\nend tree\nend result\n",
		},
		{
			name: "shorthand with an extra column",
			text: geometryColumnsFullFrame("n1 root 0,0,100,100\n [n2 n3] view"),
		},
		{
			name: "shorthand with one ref",
			text: geometryColumnsFullFrame("n1 root 0,0,100,100\n [n2]"),
		},
	}
	for _, testCase := range rejected {
		if _, failure := decodeResultText(testCase.text); failure == nil {
			t.Fatalf("%s accepted", testCase.name)
		}
	}
}

// TestGeometryColumnDoesNotSwallowCommaAttributes is the regression gate for the
// geometry column scanner: only an integer list (or the "-"/"@" marker) may be
// read as geometry, so a comma inside a label, value, hint or resource string
// stays an attribute value instead of being rejected as a malformed coordinate.
func TestGeometryColumnDoesNotSwallowCommaAttributes(t *testing.T) {
	root := "n1 root 0,0,100,100\n"
	accepted := []struct {
		name string
		body string
	}{
		{name: "value with one comma", body: root + " n2 text value=\"a,b\""},
		{name: "value with three commas", body: root + " n2 text value=\"a,b,c,d\""},
		{name: "value and hint with commas", body: root + " n2 input value=\"a,b\" hint=\"c,d\""},
		{name: "label with commas", body: root + " n2 text \"a,b,c,d\""},
		{name: "resource with one comma", body: root + " n2 tap resource=\"a,b\""},
		{name: "resource with three commas", body: root + " n2 tap resource=\"a,b,c,d\""},
	}
	for _, testCase := range accepted {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(geometryColumnsFullFrame(testCase.body)); failure != nil {
				t.Fatalf("legal frame rejected: %s %v", failure.reason, failure.fields)
			}
		})
	}

	rejected := []struct {
		name string
		body string
	}{
		{name: "rectangle on a non-container", body: root + " n2 group 1,2,3,4"},
		{name: "point on root", body: "n1 root 1,2\n n2 group"},
		{name: "point on group", body: root + " n2 group 1,2"},
		{name: "three coordinates", body: root + " n2 group 1,2,3"},
		{name: "trailing comma", body: root + " n2 group 1,2,"},
	}
	for _, testCase := range rejected {
		t.Run(testCase.name, func(t *testing.T) {
			if _, failure := decodeResultText(geometryColumnsFullFrame(testCase.body)); failure == nil {
				t.Fatalf("malformed geometry accepted: %q", testCase.body)
			}
		})
	}
}

// The reader accepts historical chains with the same role-bound geometry
// as ordinary definitions. Chains cannot abbreviate with "@".
func TestLegacyChainDefinitionsUseContainerGeometry(t *testing.T) {
	for _, body := range []string{
		" chain [n21 n22] view\n  n23 button \"增加\"",
		" chain [n31 n32] view -\n  n33 text \"分组\"",
		" chain [n41 n42] scroll 0,0,30,40\n  n43 text \"子\"",
	} {
		if _, failure := decodeResultText(geometryColumnsFullFrame("n1 root 0,0,30,40\n" + body)); failure != nil {
			t.Fatal(failure)
		}
		if _, failure := decodeResultText(v8DeltaText("children n1\n" + body + "\n")); failure == nil {
			t.Fatal("chain in delta")
		}
	}
	for _, body := range []string{"scroll @", "scroll 5,5", "group 5,5"} {
		if _, failure := decodeResultText(geometryColumnsFullFrame("n1 root 0,0,30,40\n chain [n2 n3] " + body)); failure == nil {
			t.Fatal("malformed chain accepted")
		}
	}
}

func TestUpdateBoundsShapeAcceptsRectanglesAndStates(t *testing.T) {
	for _, value := range []string{"scroll -1,-2,3,4", "root 1,2,3,4", "scroll -", "button -", "button"} {
		if _, failure := decodeResultText(v8DeltaText("updates\n n2 " + value + "\n")); failure != nil {
			t.Errorf("valid update %s rejected: %v", value, failure)
		}
	}
	for _, value := range []string{"scroll @", "scroll 1,2", "scroll 1,2,3", "scroll [1,2,3,4]", "scroll", "scroll null", "button 1,2,3,4", "button hidden", "bounds=hidden"} {
		if _, failure := decodeResultText(v8DeltaText("updates\n n2 " + value + "\n")); failure == nil {
			t.Errorf("malformed update %s accepted", value)
		}
	}
}
