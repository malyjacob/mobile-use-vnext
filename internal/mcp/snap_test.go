package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/client"
	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

func snapJPEGBase64(w, h int) string {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h)), nil); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

var snapTestImageBase64 = snapJPEGBase64(461, 1024)

func snapTestImageBytes(t *testing.T) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(snapTestImageBase64)
	if err != nil {
		t.Fatalf("decode test image: %v", err)
	}
	return data
}

func snapSuccessBody(operationID string) string {
	return fmt.Sprintf(`{"operation_id":%q,"image":{"captured_at":"2026-11-18T00:00:00Z",`+
		`"width":461,"height":1024,"media_type":"image/jpeg","read_only":true,`+
		`"screen":{"width":1080,"height":2400,"rotation":0},"base64":%q}}`,
		operationID, snapTestImageBase64)
}

func TestReadOnlyToolAnnotations(t *testing.T) {
	fake := newTestDeviceService(t)
	session := connectTestInMemory(t, newTestMCPServer(t, fake))
	ctx, cancel := testCallContext(t)
	defer cancel()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	want := map[string]bool{"status": true, "inspect": true, "diagnose": true, "snap": true, "watch": true}
	seen := 0
	for _, tool := range list.Tools {
		readOnly := tool.Annotations != nil && tool.Annotations.ReadOnlyHint
		if readOnly != want[tool.Name] {
			t.Errorf("%s: readOnlyHint = %t, want %t", tool.Name, readOnly, want[tool.Name])
		}
		if readOnly {
			seen++
		}
	}
	if seen != len(want) {
		t.Errorf("received %d read-only hints, want %d", seen, len(want))
	}
}

func TestSnapProjectsOneImageInEveryMode(t *testing.T) {
	for _, mode := range []ResultMode{ResultModeBoth, ResultModeText, ResultModeStructured} {
		t.Run(mode.String(), func(t *testing.T) {
			fake := newTestDeviceService(t)
			fake.setHandler("snap", func(writer http.ResponseWriter, request *http.Request, body string) {
				writeTestJSON(writer, http.StatusOK, snapSuccessBody(testOperationHeader(request)))
			})
			adapter := &adapter{
				client:            newTestDeviceClient(t, fake),
				defaultResultMode: mode,
			}
			execution := adapter.run(context.Background(), testDefinitionByName(t, "snap"),
				[]byte(`{"reference":"O1"}`))
			if execution.isError("snap") {
				t.Fatalf("snap projected an error: %+v", execution.result)
			}
			requests := fake.requestsFor("snap")
			if len(requests) != 1 {
				t.Fatalf("snap requests = %d, want 1", len(requests))
			}
			if requests[0].Body != `{"reference":"O1"}` {
				t.Fatalf("snap body = %q", requests[0].Body)
			}
			if requests[0].OperationID == "" || !strings.HasPrefix(requests[0].OperationID, "P") {
				t.Fatal("snap did not send a pre-allocated P")
			}
			if fake.requestCount("end") != 0 {
				t.Fatal("a successful snap issued an end")
			}
			if execution.image == nil || !bytes.Equal(execution.image.Data, snapTestImageBytes(t)) ||
				execution.image.MediaType != "image/jpeg" {
				t.Fatalf("adapter image = %+v", execution.image)
			}
			out := projectExecution(execution, "snap", mode)
			if out.IsError {
				t.Fatal("snap success was projected as an error")
			}
			images := testImageContents(out)
			if len(images) != 1 {
				t.Fatalf("ImageContent count = %d, want 1", len(images))
			}
			if images[0].MIMEType != "image/jpeg" ||
				!bytes.Equal(images[0].Data, snapTestImageBytes(t)) {
				t.Fatal("ImageContent does not carry the decoded JPEG")
			}
			if mode != ResultModeStructured {
				text := testTextContent(t, out)
				requireTestContains(t, text, "result v4 ok")
				requireTestContains(t, text, "image 461x1024 read_only screen=1080x2400 at=00:00:00")
				requireTestNotContains(t, text, "media=")
				requireTestNotContains(t, text, snapTestImageBase64)
			}
			if mode != ResultModeText {
				structured := testStructuredObject(t, out)
				image, ok := structured["image"].(map[string]any)
				if !ok {
					t.Fatalf("structured image missing: %v", structured)
				}
				if image["captured_at"] != "2026-11-18T00:00:00Z" ||
					image["width"] != float64(461) || image["height"] != float64(1024) ||
					image["media_type"] != "image/jpeg" || image["read_only"] != true {
					t.Fatalf("structured image = %v", image)
				}
				if _, leaked := image["base64"]; leaked {
					t.Fatal("structured image retained the base64 carrier")
				}
			}
		})
	}
}

// TestSnapDuplicateSummaryIsNotSuccess pins the MCP success rule: a replay
// without an image is a normal controllable summary, but not a snap success.
func TestSnapDuplicateSummaryIsNotSuccess(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("snap", func(writer http.ResponseWriter, request *http.Request, body string) {
		writeTestJSON(writer, http.StatusOK,
			`{"operation_id":"P7","operation_state":"finished","phase":"finished"}`)
	})
	adapter := &adapter{client: newTestDeviceClient(t, fake)}
	execution := adapter.run(context.Background(), testDefinitionByName(t, "snap"),
		[]byte(`{"reference":"O1"}`))
	if !execution.isError("snap") {
		t.Fatal("a duplicate summary without an image counted as success")
	}
	if len(testImageContents(projectExecution(execution, "snap", ResultModeBoth))) != 0 {
		t.Fatal("a duplicate summary delivered an image")
	}
}

func TestSnapCancellationClearsImageAndSkipsEnd(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("snap", fake.blockTestUntilStopped)
	adapter := &adapter{client: newTestDeviceClient(t, fake)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resultChannel := make(chan *execution, 1)
	go func() {
		resultChannel <- adapter.run(ctx, testDefinitionByName(t, "snap"),
			[]byte(`{"reference":"O1"}`))
	}()
	snapRequests := fake.waitFor(t, "snap", 1, mcpTestTimeout)
	cancel()
	var execution *execution
	select {
	case execution = <-resultChannel:
	case <-time.After(mcpTestTimeout):
		t.Fatal("cancelled snap did not return")
	}
	if fake.requestCount("end") != 0 {
		t.Fatal("cancelled snap issued an end")
	}
	if len(fake.requestsFor("snap")) != 1 {
		t.Fatal("cancelled snap was dispatched more than once")
	}
	if execution.result.OperationID != snapRequests[0].OperationID {
		t.Fatalf("operation_id = %q, want %q",
			execution.result.OperationID, snapRequests[0].OperationID)
	}
	if execution.result.Error == nil || execution.result.Error.Code != "call_cancelled" {
		t.Fatalf("cancellation error = %#v", execution.result.Error)
	}
	if recovery := execution.result.Recovery; recovery == nil ||
		recovery.Action != protocol.RecoveryActionCheck ||
		recovery.Call == nil || recovery.Call.Tool != "status" ||
		recovery.Call.Arguments.Reference != snapRequests[0].OperationID ||
		recovery.Call.Arguments.WaitMS != nil ||
		recovery.Message != msgCheckOperationBeforeRepeat {
		t.Fatalf("cancelled snap recovery = %#v, want check status(%s)", recovery, snapRequests[0].OperationID)
	}
	if execution.result.Image != nil || execution.image != nil {
		t.Fatal("cancelled snap retained image material")
	}
	out := projectExecution(execution, "snap", ResultModeBoth)
	if len(testImageContents(out)) != 0 {
		t.Fatal("cancelled snap published an ImageContent")
	}
	text := testTextContent(t, out)
	requireTestContains(t, text, "call_cancelled")
	requireTestContains(t, text, "不交付图片")
	requireTestNotContains(t, text, snapTestImageBase64)
}

// TestSnapCancellationDropsKnownCommitResult covers the race where the service
// already committed and returned an image before the adapter entered its
// cancellation branch: the image must still be discarded.
func TestSnapCancellationDropsKnownCommitResult(t *testing.T) {
	fake := newTestDeviceService(t)
	adapter := &adapter{client: newTestDeviceClient(t, fake)}
	call := &preparedCall{snap: true}
	known := callOutcome{response: &client.Response{
		Result: &protocol.Result{
			OperationID: "P7",
			Image: &protocol.ImageMeta{
				CapturedAt: "2026-11-18T00:00:00Z", Width: 461, Height: 1024,
				MediaType: "image/jpeg", ReadOnly: true,
			},
		},
		Image: &client.Image{Data: []byte{1, 2, 3}, MediaType: "image/jpeg"},
	}}
	execution := adapter.cancelled(call, "P7", nil, known, true)
	if fake.requestCount("end") != 0 {
		t.Fatal("cancelled snap issued an end")
	}
	if execution.image != nil || execution.result.Image != nil {
		t.Fatal("cancelled snap kept the committed image")
	}
	if execution.result.Error == nil || execution.result.Error.Code != "call_cancelled" {
		t.Fatalf("cancellation error = %#v", execution.result.Error)
	}
	out := projectExecution(execution, "snap", ResultModeBoth)
	if len(testImageContents(out)) != 0 {
		t.Fatal("cancelled snap published an ImageContent")
	}
}

// TestSnapStructuredSchemaIsClosed pins the admitted members and the read
// path of the deployed tool definition.
func TestSnapStructuredSchemaIsClosed(t *testing.T) {
	definition := testDefinitionByName(t, "snap")
	var schema struct {
		Type                 string                     `json:"type"`
		AdditionalProperties *bool                      `json:"additionalProperties"`
		Required             []string                   `json:"required"`
		Properties           map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(definition.schema, &schema); err != nil {
		t.Fatalf("snap schema: %v", err)
	}
	if schema.Type != "object" || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Fatalf("snap schema shape = %+v", schema)
	}
	if len(schema.Required) != 1 || schema.Required[0] != "reference" {
		t.Fatalf("snap required = %v", schema.Required)
	}
	if len(schema.Properties) != 4 || schema.Properties["reference"] == nil || schema.Properties["region"] == nil || schema.Properties["node"] == nil || schema.Properties["strict"] == nil {
		t.Fatalf("snap properties = %v", schema.Properties)
	}
	if !definition.snap || definition.readOnly {
		t.Fatalf("snap definition = snap=%v readOnly=%v", definition.snap, definition.readOnly)
	}
}

func TestSnapLocalProjectionAndForwarding(t *testing.T) {
	for _, tc := range []struct {
		args                          string
		w, h, width, height, rotation int
		crop, line                    string
	}{
		{`{"reference":"O1","node":"n20","strict":false}`, 148, 106, 1080, 2400, 0, "[932,2294,1080,2400]", "image 148x106 read_only screen=1080x2400@115 crop=[932,2294,1080,2400] at=09:08:13"},
		{`{"reference":"P1","region":"middle"}`, 1024, 910, 1080, 2400, 0, "[0,720,1080,1680]", "image 1024x910 read_only screen=1080x2400@115 crop=[0,720,1080,1680] at=09:08:13"},
		{`{"reference":"O1","region":[600,100,1800,900]}`, 1024, 683, 2400, 1080, 1, "[600,100,1800,900]", "image 1024x683 read_only screen=2400x1080@115 rot=1 crop=[600,100,1800,900] at=09:08:13"},
	} {
		fake := newTestDeviceService(t)
		fake.setHandler("snap", func(w http.ResponseWriter, r *http.Request, body string) {
			if body != tc.args {
				t.Errorf("selector lost: %s", body)
			}
			writeTestJSON(w, 200, fmt.Sprintf(`{"operation_id":%q,"image":{"width":%d,"height":%d,"media_type":"image/jpeg","read_only":true,"screen":{"width":%d,"height":%d,"rotation":%d,"display_id":115},"captured_at":"2026-12-24T09:08:13+08:00","crop":%s,"base64":%q}}`, testOperationHeader(r), tc.w, tc.h, tc.width, tc.height, tc.rotation, tc.crop, snapJPEGBase64(tc.w, tc.h)))
		})
		a := &adapter{client: newTestDeviceClient(t, fake)}
		exec := a.run(t.Context(), testDefinitionByName(t, "snap"), []byte(tc.args))
		if exec.isError("snap") {
			t.Fatalf("snap failed: %+v", exec.result)
		}
		for _, mode := range []ResultMode{ResultModeText, ResultModeBoth, ResultModeStructured} {
			out := projectExecution(exec, "snap", mode)
			if out.IsError || len(testImageContents(out)) != 1 {
				t.Fatal("image delivery")
			}
			if mode != ResultModeStructured {
				line := testTextContent(t, out)
				wantNote := "note crop_map \"" + resultV4NoteKindTexts["crop_map"] + "\""
				if !strings.Contains(line, "\n"+tc.line+"\n"+wantNote+"\nend result") || strings.Contains(line, "json v1") {
					t.Fatal(line)
				}
			}
			if mode != ResultModeText {
				raw, _ := json.Marshal(testStructuredObject(t, out)["image"])
				if !strings.Contains(string(raw), `"crop":`+tc.crop) || strings.Contains(string(raw), "base64") {
					t.Fatal("structured metadata")
				}
			}
		}
	}
}

func TestSnapInvalidImageLosesCropBeforeProjection(t *testing.T) {
	fake := newTestDeviceService(t)
	fake.setHandler("snap", func(w http.ResponseWriter, r *http.Request, _ string) {
		body := strings.Replace(snapSuccessBody(testOperationHeader(r)), `"base64":`, `"crop":[0,0,1080,2400],"base64":`, 1)
		writeTestJSON(w, 200, body)
	})
	a := &adapter{client: newTestDeviceClient(t, fake)}
	exec := a.run(t.Context(), testDefinitionByName(t, "snap"), []byte(`{"reference":"O1","region":"top"}`))
	if !exec.isError("snap") || exec.result.Error == nil || exec.result.Error.Code != client.ErrorResponse {
		t.Fatal("wrong crop accepted")
	}
	for _, mode := range []ResultMode{ResultModeBoth, ResultModeText, ResultModeStructured} {
		out := projectExecution(exec, "snap", mode)
		data, _ := json.Marshal(out)
		if !out.IsError || len(testImageContents(out)) != 0 || bytes.Contains(data, []byte("crop")) || bytes.Contains(data, []byte(`"image"`)) || bytes.Contains(data, []byte("base64")) {
			t.Fatalf("mode=%v retained the rejected image", mode)
		}
	}
}
