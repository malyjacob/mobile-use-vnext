package client

import (
	"bytes"
	"context"
	"encoding/base64"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/malyjacob/mobile-use-vnext/internal/protocol"
)

const testToken = "fake-agent-token-for-tests"

type requestCapture struct {
	method  string
	path    string
	headers http.Header
	body    string
}

func captureRequest(t *testing.T, request *http.Request) requestCapture {
	t.Helper()
	body, err := io.ReadAll(request.Body)
	if err != nil {
		// Handler goroutines must not call FailNow; the capture still lets
		// the test goroutine report the mismatch.
		t.Errorf("read request body: %v", err)
	}
	return requestCapture{
		method:  request.Method,
		path:    request.URL.Path,
		headers: request.Header.Clone(),
		body:    string(body),
	}
}

func newTestClient(t *testing.T, baseURL string, configure ...func(*Config)) *Client {
	t.Helper()
	config := Config{BaseURL: baseURL, AgentToken: testToken}
	for _, apply := range configure {
		apply(&config)
	}
	client, err := New(config)
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	return client
}

func writeResponse(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func requireClientError(t *testing.T, err error) *Error {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	var clientErr *Error
	if !errors.As(err, &clientErr) {
		t.Fatalf("error type is not *client.Error")
	}
	return clientErr
}

func assertToolRequest(t *testing.T, capture requestCapture, path string) {
	t.Helper()
	if capture.method != http.MethodPost {
		t.Fatalf("method = %s, want POST", capture.method)
	}
	if capture.path != path {
		t.Fatalf("path = %s, want %s", capture.path, path)
	}
	authorization := capture.headers.Values(authorizationHeader)
	if len(authorization) != 1 || authorization[0] != "Bearer "+testToken {
		t.Fatal("Authorization header is missing, duplicated or unexpected")
	}
	contract := capture.headers.Values(contractHeader)
	if len(contract) != 1 || contract[0] != protocol.ContractVersion {
		t.Fatal("contract header is missing, duplicated or unexpected")
	}
	contentType := capture.headers.Values("Content-Type")
	if len(contentType) != 1 || contentType[0] != "application/json" {
		t.Fatal("Content-Type header is missing or duplicated")
	}
}

func onlyOperationHeader(t *testing.T, headers http.Header) string {
	t.Helper()
	values := headers.Values(operationHeader)
	if len(values) != 1 {
		t.Fatalf("%s header count = %d, want 1", operationHeader, len(values))
	}
	return values[0]
}

func assertNoOperationHeader(t *testing.T, headers http.Header) {
	t.Helper()
	if values := headers.Values(operationHeader); len(values) != 0 {
		t.Fatalf("unexpected %s header", operationHeader)
	}
}

// generatedOperationParts splits one generated P of the form
// "P" + 4-digit process tag + "_" + monotonic sequence.
func generatedOperationParts(t *testing.T, operation string) (string, uint64) {
	t.Helper()
	if len(operation) < 7 || operation[0] != 'P' || operation[5] != '_' {
		t.Fatalf("generated operation ID %q has the wrong shape", operation)
	}
	tag := operation[1:5]
	if tag[0] < '1' || tag[0] > '9' {
		t.Fatalf("generated operation tag %q has a leading zero", tag)
	}
	for index := 0; index < len(tag); index++ {
		if tag[index] < '0' || tag[index] > '9' {
			t.Fatalf("generated operation tag %q is not 4 decimal digits", tag)
		}
	}
	sequence, err := strconv.ParseUint(operation[6:], 10, 64)
	if err != nil || sequence == 0 {
		t.Fatalf("generated operation sequence %q is not a positive decimal", operation[6:])
	}
	return tag, sequence
}

func assertGeneratedOperation(t *testing.T, operation string) {
	t.Helper()
	generatedOperationParts(t, operation)
	if !validOperationID(operation) {
		t.Fatalf("generated operation ID does not satisfy validOperationID")
	}
}

func TestStartSendsCanonicalRequestAndDecodesResult(t *testing.T) {
	captures := make(chan requestCapture, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		captures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK, `{"operation_id":"Pserver","outcome":"executed","session":{"origin":"Pserver","state":"active","mode":"virtual","agent":"local-agent"},"observation":{"status":"complete","id":"O1","origin":"Pserver","revision":1}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL+"/")
	response, err := client.Start(context.Background())
	if err != nil {
		t.Fatalf("Start() error: %v", err)
	}
	capture := <-captures
	assertToolRequest(t, capture, "/api/start")
	if capture.body != "{}" {
		t.Fatalf("start body = %q, want {}", capture.body)
	}
	operation := onlyOperationHeader(t, capture.headers)
	assertGeneratedOperation(t, operation)

	if response == nil {
		t.Fatal("Start() returned a nil response")
	}
	if response.HTTPStatus != http.StatusOK {
		t.Fatalf("HTTPStatus = %d, want 200", response.HTTPStatus)
	}
	if response.OperationID != operation {
		t.Fatalf("Response.OperationID = %q, want the request operation", response.OperationID)
	}
	if response.Result == nil {
		t.Fatal("Result is nil")
	}
	if response.Result.Session == nil || response.Result.Session.State != "active" {
		t.Fatal("session was not decoded")
	}
	if response.Result.Observation == nil || response.Result.Observation.Status != "complete" {
		t.Fatal("observation was not decoded")
	}
}

func TestWithOperationIDHonored(t *testing.T) {
	captures := make(chan requestCapture, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		captures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK, `{}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.Start(context.Background(), WithOperationID("Pclient-op_1"))
	if err != nil {
		t.Fatalf("Start() error: %v", err)
	}
	capture := <-captures
	if got := onlyOperationHeader(t, capture.headers); got != "Pclient-op_1" {
		t.Fatalf("operation header = %q, want the explicit ID", got)
	}
	if response == nil || response.OperationID != "Pclient-op_1" {
		t.Fatal("Response.OperationID did not keep the explicit ID")
	}
}

func TestKeepaliveDurationRequests(t *testing.T) {
	captures := make(chan requestCapture, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		captures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK, fmt.Sprintf(
			`{"operation_id":%q,"outcome":"executed","session":{"origin":"Pstart","state":"active","mode":"virtual","agent":"local-agent","started_at":"2026-11-11T02:00:00Z","expires_at":"2026-11-11T02:30:00Z"}}`,
			request.Header.Get(operationHeader)))
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	for _, tc := range []struct {
		name    string
		minutes int
		body    string
	}{
		{"omitted", 0, `{"reference":"O1"}`},
		{"minimum", 5, `{"reference":"O1","duration_minutes":5}`},
		{"maximum", 120, `{"reference":"O1","duration_minutes":120}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			operation := "Pkeep-" + tc.name
			var response *Response
			var err error
			if tc.name == "omitted" {
				response, err = client.Keepalive(context.Background(), "O1", WithOperationID(operation))
			} else {
				response, err = client.KeepaliveWithDuration(context.Background(), "O1", tc.minutes, WithOperationID(operation))
			}
			if err != nil {
				t.Fatalf("Keepalive: %v", err)
			}
			capture := <-captures
			assertToolRequest(t, capture, "/api/keepalive")
			if capture.body != tc.body || onlyOperationHeader(t, capture.headers) != operation {
				t.Fatalf("body/P changed: %+v", capture)
			}
			if response.OperationID != operation || response.Result.Session.ExpiresAt != "2026-11-11T02:30:00Z" {
				t.Fatalf("response lost P or deadline: %+v", response)
			}
		})
	}
}

func TestKeepaliveInvalidDurationDoesNotSend(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		writeResponse(w, http.StatusOK, `{}`)
	}))
	defer server.Close()
	client := newTestClient(t, server.URL)
	for _, minutes := range []int{-1, 0, 4, 121} {
		response, err := client.KeepaliveWithDuration(context.Background(), "O1", minutes, WithOperationID("Pinvalid-duration"))
		clientErr := requireClientError(t, err)
		if response != nil || clientErr.Code != protocol.CodeInvalidRequest || clientErr.Transport ||
			clientErr.OperationID != "Pinvalid-duration" {
			t.Fatalf("duration %d: response=%+v err=%+v", minutes, response, clientErr)
		}
	}
	_, err := client.KeepaliveWithDuration(context.Background(), "O1", 0)
	assertGeneratedOperation(t, requireClientError(t, err).OperationID)
	if hits.Load() != 0 {
		t.Fatalf("invalid durations reached service %d times", hits.Load())
	}
}

func TestInvalidOperationIDSendsNothing(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		writeResponse(w, http.StatusOK, `{}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	invalid := []string{
		"",
		"Q1",
		"P bad",
		"P" + strings.Repeat("a", 64),
		"P-ok\n",
		"Pé",
	}
	for index, operation := range invalid {
		response, err := client.Start(context.Background(), WithOperationID(operation))
		if response != nil {
			t.Fatalf("case %d: invalid operation ID produced a response", index)
		}
		clientErr := requireClientError(t, err)
		if clientErr.Code != protocol.CodeInvalidRequest {
			t.Fatalf("case %d: code = %q, want %q", index, clientErr.Code, protocol.CodeInvalidRequest)
		}
		if clientErr.Transport {
			t.Fatalf("case %d: invalid operation ID was reported as transport", index)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("invalid operation IDs reached the service %d times", hits.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (function roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestNewOperationIDFormatAndUniqueness(t *testing.T) {
	const count = 256
	seen := make(map[string]struct{}, count)
	var prefix string
	var previous uint64
	for index := 0; index < count; index++ {
		operation, err := NewOperationID()
		if err != nil {
			t.Fatalf("NewOperationID() error: %v", err)
		}
		assertGeneratedOperation(t, operation)
		tag, sequence := generatedOperationParts(t, operation)
		if index == 0 {
			prefix = tag
		} else if tag != prefix {
			t.Fatalf("case %d: process prefix changed from %q to %q", index, prefix, tag)
		}
		if sequence <= previous {
			t.Fatalf("case %d: sequence %d did not advance past %d", index, sequence, previous)
		}
		previous = sequence
		if _, duplicate := seen[operation]; duplicate {
			t.Fatalf("case %d: NewOperationID returned a duplicate", index)
		}
		seen[operation] = struct{}{}
	}
}

// TestNewOperationIDConcurrentCallsAreUnique proves the shared process prefix
// plus the atomic sequence keep concurrent allocations collision-free without a
// lock on the hot path.
func TestNewOperationIDConcurrentCallsAreUnique(t *testing.T) {
	const workers, perWorker = 8, 64
	const total = workers * perWorker

	ids := make(chan string, total)
	var group sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for index := 0; index < perWorker; index++ {
				operation, err := NewOperationID()
				if err != nil {
					t.Errorf("NewOperationID() error: %v", err)
					return
				}
				ids <- operation
			}
		}()
	}
	group.Wait()
	close(ids)

	seen := make(map[string]struct{}, total)
	var prefix string
	for operation := range ids {
		assertGeneratedOperation(t, operation)
		tag, _ := generatedOperationParts(t, operation)
		if prefix == "" {
			prefix = tag
		} else if tag != prefix {
			t.Fatalf("concurrent prefixes %q and %q differ", prefix, tag)
		}
		if _, duplicate := seen[operation]; duplicate {
			t.Fatalf("concurrent call returned a duplicate %q", operation)
		}
		seen[operation] = struct{}{}
	}
	if len(seen) != total {
		t.Fatalf("collected %d unique operation IDs, want %d", len(seen), total)
	}
}

func TestTransportFailureKeepsGeneratedOperation(t *testing.T) {
	var attempts atomic.Int32
	var attemptedOperation string
	httpClient := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		attempts.Add(1)
		attemptedOperation = request.Header.Get(operationHeader)
		return nil, errors.New("dial failure with non-identifying detail")
	})}
	client, err := New(Config{
		BaseURL:    "http://127.0.0.1:1",
		AgentToken: testToken,
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	response, err := client.Start(context.Background())
	if response != nil {
		t.Fatal("transport failure produced a response")
	}
	clientErr := requireClientError(t, err)
	if !clientErr.Transport || clientErr.Code != ErrorTransport {
		t.Fatal("transport failure was not reported as a transport error")
	}
	if clientErr.HTTPStatus != 0 {
		t.Fatalf("transport HTTPStatus = %d, want 0", clientErr.HTTPStatus)
	}
	assertGeneratedOperation(t, clientErr.OperationID)
	if attemptedOperation != clientErr.OperationID {
		t.Fatal("transport error did not retain the operation ID sent on the attempt")
	}
	if attempts.Load() != 1 {
		t.Fatalf("attempts = %d, want exactly 1", attempts.Load())
	}
	if clientErr.Result != nil {
		t.Fatal("transport failure produced a structured result")
	}
	if strings.Contains(clientErr.Error(), "dial failure with non-identifying detail") {
		t.Fatal("error text exposed the raw transport error")
	}
	if strings.Contains(clientErr.Error(), testToken) {
		t.Fatal("error text exposed the credential")
	}
}

func TestServiceStructuredErrorIsReturnedWithResult(t *testing.T) {
	const operation = "Pservice409"
	captures := make(chan requestCapture, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		captures <- captureRequest(t, request)
		writeResponse(w, http.StatusConflict,
			`{"operation_id":"Pservice409","outcome":"not_executed","error":{"code":"session_exists","message":"会话已存在"},"recovery":{"action":"check","call":{"tool":"status","arguments":{}}}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.Start(context.Background(), WithOperationID(operation))
	capture := <-captures
	if got := onlyOperationHeader(t, capture.headers); got != operation {
		t.Fatalf("operation header = %q, want the explicit ID", got)
	}
	if response == nil {
		t.Fatal("structured service error dropped the response")
	}
	clientErr := requireClientError(t, err)
	if clientErr.Code != "session_exists" {
		t.Fatalf("code = %q, want session_exists", clientErr.Code)
	}
	if clientErr.Message != "会话已存在" {
		t.Fatalf("message = %q, want the service message", clientErr.Message)
	}
	if clientErr.HTTPStatus != http.StatusConflict {
		t.Fatalf("HTTPStatus = %d, want 409", clientErr.HTTPStatus)
	}
	if clientErr.OperationID != operation {
		t.Fatal("service error did not keep the request operation ID")
	}
	if clientErr.Transport {
		t.Fatal("service error was reported as transport")
	}
	if clientErr.Result == nil || clientErr.Result.Error == nil {
		t.Fatal("service error did not keep the structured result")
	}
	if response.Result == nil || response.Result.Error == nil {
		t.Fatal("response did not keep the structured result")
	}
	if response.HTTPStatus != http.StatusConflict || response.OperationID != operation {
		t.Fatal("response status or operation ID changed")
	}
}

func TestFailedObservationIsReturnedWithoutError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusServiceUnavailable,
			`{"operation_id":"Pfailed503","outcome":"executed","observation":{"status":"failed","id":"O1","origin":"Pfailed503","missing":["tree"]},"recovery":{"action":"check","call":{"tool":"snap","arguments":{"reference":"Pfailed503"}},"message":"Inspect the screen visually. Input requires a ready observation."}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.Observe(context.Background(), &protocol.ObserveRequest{
		Reference: "O1",
	}, WithOperationID("Pfailed503"))
	if err != nil {
		t.Fatalf("503 failed observation returned an error: %v", err)
	}
	if response == nil {
		t.Fatal("503 failed observation returned a nil response")
	}
	if response.HTTPStatus != http.StatusServiceUnavailable {
		t.Fatalf("HTTPStatus = %d, want 503", response.HTTPStatus)
	}
	if response.Result == nil || response.Result.Observation == nil {
		t.Fatal("failed observation was not decoded")
	}
	if response.Result.Observation.Status != "failed" {
		t.Fatalf("observation status = %q, want failed", response.Result.Observation.Status)
	}
	if len(response.Result.Observation.Missing) != 1 || response.Result.Observation.Missing[0] != "tree" {
		t.Fatal("failed observation missing fields were not decoded")
	}
}

func TestObserveEncodingIsCanonical(t *testing.T) {
	captures := make(chan requestCapture, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		captures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK, `{}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	_, err := client.Observe(context.Background(), &protocol.ObserveRequest{
		Reference: "O1",
		Full:      true,
		Image:     true,
		WaitMS:    250,
	}, WithOperationID("Pobserve"))
	if err != nil {
		t.Fatalf("Observe() error: %v", err)
	}
	capture := <-captures
	assertToolRequest(t, capture, "/api/observe")
	const expected = `{"reference":"O1","full":true,"image":true,"wait_ms":250}`
	if capture.body != expected {
		t.Fatalf("observe body = %q, want %q", capture.body, expected)
	}
	for _, member := range []string{`"reference"`, `"full"`, `"image"`, `"wait_ms"`} {
		if strings.Count(capture.body, member) != 1 {
			t.Fatalf("member %s did not appear exactly once", member)
		}
	}
	if got := onlyOperationHeader(t, capture.headers); got != "Pobserve" {
		t.Fatalf("operation header = %q, want Pobserve", got)
	}
}

func TestAppEncodesKindBranches(t *testing.T) {
	cases := []struct {
		name    string
		request *protocol.AppRequest
		body    string
	}{
		{"find-all", &protocol.AppRequest{Kind: protocol.AppKindFind}, `{"kind":"find"}`},
		{"find-empty", &protocol.AppRequest{Kind: protocol.AppKindFind, HasQuery: true}, `{"kind":"find","query":""}`},
		{"find-array", &protocol.AppRequest{Kind: protocol.AppKindFind, QueryTerms: []string{"设置", " Settings "}}, `{"kind":"find","query":["设置"," Settings "]}`},
		{
			"find-query",
			&protocol.AppRequest{
				Kind: protocol.AppKindFind, Query: "设置", HasQuery: true,
				Reference: "invalid", Scope: "invalid", FilterApp: "invalid package", HasFilter: true,
				Target:            &protocol.AppTarget{TaskID: -1, App: "invalid package", UseTask: true},
				RestoreForeground: true, AllowBorrowed: true, AllowStopPlayback: true,
			},
			`{"kind":"find","query":"设置"}`,
		},
		{
			"list-default",
			&protocol.AppRequest{
				Kind: protocol.AppKindList, Reference: "O1", Query: "unused",
				Target: &protocol.AppTarget{App: "invalid package"}, AllowStopPlayback: true,
			},
			`{"kind":"list","reference":"O1"}`,
		},
		{
			"list-primary-filter",
			&protocol.AppRequest{
				Kind: protocol.AppKindList, Reference: "P1",
				Scope: protocol.AppScopePrimary, FilterApp: "com.example", HasFilter: true,
			},
			`{"kind":"list","reference":"P1","scope":"primary","app":"com.example"}`,
		},
		{
			"open",
			&protocol.AppRequest{
				Kind: protocol.AppKindOpen, Reference: "O1",
				Target: &protocol.AppTarget{App: "com.example"}, FilterApp: "unused", HasFilter: true,
				RestoreForeground: true,
			},
			`{"kind":"open","reference":"O1","target":{"app":"com.example"}}`,
		},
		{
			"claim-task",
			&protocol.AppRequest{
				Kind: protocol.AppKindClaim, Reference: "O1",
				Target: &protocol.AppTarget{TaskID: 42, UseTask: true}, AllowBorrowed: true,
			},
			`{"kind":"claim","reference":"O1","target":{"task_id":42}}`,
		},
		{
			"claim-app",
			&protocol.AppRequest{
				Kind: protocol.AppKindClaim, Reference: "O1",
				Target: &protocol.AppTarget{App: "com.example"},
			},
			`{"kind":"claim","reference":"O1","target":{"app":"com.example"}}`,
		},
		{
			"handoff-restore",
			&protocol.AppRequest{
				Kind: protocol.AppKindHandoff, Reference: "O1",
				Target: &protocol.AppTarget{TaskID: 42, UseTask: true}, RestoreForeground: true, AllowBorrowed: true,
			},
			`{"kind":"handoff","reference":"O1","target":{"task_id":42},"restore_foreground":true}`,
		},
		{
			"close-borrowed",
			&protocol.AppRequest{
				Kind: protocol.AppKindClose, Reference: "O1",
				Target: &protocol.AppTarget{App: "com.example"}, AllowBorrowed: true, AllowStopPlayback: true,
			},
			`{"kind":"close","reference":"O1","target":{"app":"com.example"},"allow_borrowed":true}`,
		},
		{
			"kill-playback",
			&protocol.AppRequest{
				Kind: protocol.AppKindKill, Reference: "O1",
				Target: &protocol.AppTarget{TaskID: 42, UseTask: true}, AllowStopPlayback: true,
			},
			`{"kind":"kill","reference":"O1","target":{"task_id":42},"allow_stop_playback":true}`,
		},
		{
			"kill-package",
			&protocol.AppRequest{
				Kind: protocol.AppKindKill, Reference: "O1",
				Target: &protocol.AppTarget{App: "com.example"}, RestoreForeground: true,
			},
			`{"kind":"kill","reference":"O1","target":{"app":"com.example"}}`,
		},
	}

	captures := make(chan requestCapture, len(cases))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		captures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK, `{}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			operation := "Papp-" + tc.name
			response, err := client.App(context.Background(), tc.request, WithOperationID(operation))
			if err != nil {
				t.Fatalf("App() error: %v", err)
			}
			capture := <-captures
			assertToolRequest(t, capture, "/api/app")
			if capture.body != tc.body {
				t.Fatalf("app body = %q, want %q", capture.body, tc.body)
			}
			if got := onlyOperationHeader(t, capture.headers); got != operation {
				t.Fatalf("operation header = %q, want %q", got, operation)
			}
			if response == nil || response.OperationID != operation {
				t.Fatal("response did not keep the pre-assigned operation ID")
			}
		})
	}
}

func TestAppRejectsUnencodableBranchesWithoutSending(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		writeResponse(w, http.StatusOK, `{}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	cases := []struct {
		name    string
		request *protocol.AppRequest
	}{
		{"unknown-kind", &protocol.AppRequest{Kind: "bogus"}},
		{"list-missing-reference", &protocol.AppRequest{Kind: protocol.AppKindList}},
		{"open-missing-target", &protocol.AppRequest{Kind: protocol.AppKindOpen, Reference: "O1"}},
		{"claim-missing-target", &protocol.AppRequest{Kind: protocol.AppKindClaim, Reference: "O1"}},
		{"kill-missing-target", &protocol.AppRequest{Kind: protocol.AppKindKill, Reference: "O1"}},
		{
			"open-task-target",
			&protocol.AppRequest{
				Kind: protocol.AppKindOpen, Reference: "O1",
				Target: &protocol.AppTarget{TaskID: 42, UseTask: true},
			},
		},
		{
			"ambiguous-target",
			&protocol.AppRequest{
				Kind: protocol.AppKindClaim, Reference: "O1",
				Target: &protocol.AppTarget{UseTask: true, TaskID: 42, App: "com.example"},
			},
		},
		{
			"invalid-reference",
			&protocol.AppRequest{Kind: protocol.AppKindList, Reference: "X1"},
		},
		{
			"invalid-filter-package",
			&protocol.AppRequest{
				Kind: protocol.AppKindList, Reference: "O1",
				FilterApp: "not a package", HasFilter: true,
			},
		},
		{
			"query-without-presence",
			&protocol.AppRequest{Kind: protocol.AppKindFind, Query: "设置"},
		},
		{"array-and-empty-scalar", &protocol.AppRequest{Kind: "find", HasQuery: true, QueryTerms: []string{"x"}}},
		{"array-and-scalar", &protocol.AppRequest{Kind: "find", Query: "x", QueryTerms: []string{"x"}}},
		{"list-array", &protocol.AppRequest{Kind: "list", Reference: "O1", QueryTerms: []string{"x"}}},
		{"empty-array", &protocol.AppRequest{Kind: "find", QueryTerms: []string{}}},
		{"blank-term", &protocol.AppRequest{Kind: "find", QueryTerms: []string{"x", "　"}}},
		{"long-term", &protocol.AppRequest{Kind: "find", QueryTerms: []string{strings.Repeat("😀", 257)}}},
		{"too-many", &protocol.AppRequest{Kind: "find", QueryTerms: strings.Fields(strings.Repeat("x ", 17))}},
		{"oversize", &protocol.AppRequest{Kind: "find", QueryTerms: strings.Fields(strings.Repeat(strings.Repeat("😀", 256)+" ", 8))}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response, err := client.App(context.Background(), tc.request, WithOperationID("Papp-reject"))
			if response != nil {
				t.Fatal("unencodable request produced a response")
			}
			clientErr := requireClientError(t, err)
			if clientErr.Code != protocol.CodeInvalidRequest || clientErr.Transport {
				t.Fatalf("code = %q transport=%t, want a caller-side invalid request", clientErr.Code, clientErr.Transport)
			}
			if clientErr.OperationID != "Papp-reject" {
				t.Fatal("caller-side rejection lost the pre-assigned operation ID")
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("unencodable app branches reached the service %d times", hits.Load())
	}
}

func TestAppDecodesFindView(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK,
			`{"operation_id":"Pappfind","app":{"kind":"find","items":[{"name":"设置","package":"com.android.settings"},{"name":"示例应用","package":"com.example"}],"total":7,"truncated":false,"captured_at":"2026-11-12T03:00:00+08:00"}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.App(context.Background(),
		&protocol.AppRequest{Kind: protocol.AppKindFind}, WithOperationID("Pappfind"))
	if err != nil {
		t.Fatalf("App() error: %v", err)
	}
	if response == nil || response.Result == nil || response.Result.App == nil {
		t.Fatal("find view was not decoded")
	}
	app := response.Result.App
	if app.Kind != protocol.AppKindFind {
		t.Fatalf("kind = %q, want find", app.Kind)
	}
	if len(app.Items) != 2 || app.Items[0] != (protocol.AppItem{Name: "设置", Package: "com.android.settings"}) ||
		app.Items[1] != (protocol.AppItem{Name: "示例应用", Package: "com.example"}) {
		t.Fatalf("find items differ: %+v", app.Items)
	}
	if !app.HasTotal || app.Total != 7 {
		t.Fatalf("total = %d (present=%t), want 7", app.Total, app.HasTotal)
	}
	if app.Truncated == nil || *app.Truncated {
		t.Fatal("explicit truncated=false was not preserved")
	}
	if app.CapturedAt != "2026-11-12T03:00:00+08:00" {
		t.Fatalf("captured_at = %q", app.CapturedAt)
	}
	if response.Result.Outcome != "" {
		t.Fatalf("query outcome = %q, want omitted", response.Result.Outcome)
	}
}

func TestAppDecodesListView(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK,
			`{"operation_id":"Papplist","app":{"kind":"list","display_id":12,"items":[{"task_id":42,"package":"com.example","ownership":"borrowed","origin_display":0},{"task_id":43,"package":"com.example","ownership":"shared"}],"total":2,"truncated":false,"captured_at":"2026-11-12T03:00:01+08:00","foreground":{"state":"present","package":"com.example","task_id":null}}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.App(context.Background(),
		&protocol.AppRequest{Kind: protocol.AppKindList, Reference: "O1"}, WithOperationID("Papplist"))
	if err != nil {
		t.Fatalf("App() error: %v", err)
	}
	if response == nil || response.Result == nil || response.Result.App == nil {
		t.Fatal("list view was not decoded")
	}
	app := response.Result.App
	if app.Kind != protocol.AppKindList {
		t.Fatalf("kind = %q, want list", app.Kind)
	}
	if app.DisplayID == nil || *app.DisplayID != 12 {
		t.Fatalf("display_id = %v, want 12", app.DisplayID)
	}
	if len(app.TaskItems) != 2 {
		t.Fatalf("list items = %d, want 2", len(app.TaskItems))
	}
	first, second := app.TaskItems[0], app.TaskItems[1]
	if first.TaskID != 42 || first.Ownership != protocol.TaskOwnershipBorrowed ||
		first.OriginDisplay == nil || *first.OriginDisplay != 0 {
		t.Fatalf("first list item differs: %+v", first)
	}
	if second.TaskID != 43 || second.Ownership != protocol.TaskOwnershipShared ||
		second.OriginDisplay != nil {
		t.Fatalf("second list item differs: %+v", second)
	}
	if app.Foreground == nil || app.Foreground.State != "present" ||
		app.Foreground.Package != "com.example" {
		t.Fatalf("foreground differs: %+v", app.Foreground)
	}
	if !app.Foreground.HasTask || app.Foreground.TaskID != nil {
		t.Fatal("foreground task_id=null was not decoded as present-but-unknown")
	}
}

func TestAppDecodesOpenView(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK,
			`{"operation_id":"Pappopen","outcome":"executed","app":{"kind":"open","package":"com.example","task_id":42,"display_id":12,"ownership":"owned","reused":true,"state_preserved":true}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.App(context.Background(),
		&protocol.AppRequest{Kind: protocol.AppKindOpen, Reference: "O1",
			Target: &protocol.AppTarget{App: "com.example"}},
		WithOperationID("Pappopen"))
	if err != nil {
		t.Fatalf("App() error: %v", err)
	}
	if response == nil || response.Result == nil || response.Result.App == nil {
		t.Fatal("open view was not decoded")
	}
	app := response.Result.App
	if app.Kind != protocol.AppKindOpen || app.Package != "com.example" {
		t.Fatalf("open identity differs: %+v", app)
	}
	if app.TaskID == nil || *app.TaskID != 42 || app.DisplayID == nil || *app.DisplayID != 12 {
		t.Fatalf("open task/display differs: %+v", app)
	}
	if app.Ownership != protocol.TaskOwnershipOwned {
		t.Fatalf("ownership = %q, want owned", app.Ownership)
	}
	if app.Reused == nil || !*app.Reused {
		t.Fatal("reused=true was not decoded")
	}
	if !app.HasStatePreserved || app.StatePreserved == nil || !*app.StatePreserved {
		t.Fatal("state_preserved=true was not decoded")
	}
}

func TestAppDecodesClaimAmbiguity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusConflict,
			`{"operation_id":"Pappclaim","outcome":"not_executed","app":{"kind":"claim","package":"com.example","source_display_id":0},"error":{"code":"task_target_ambiguous","message":"主屏存在多个同名应用任务，请用 task_id 精确选择","details":{"task_ids":[42,43]}}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.App(context.Background(),
		&protocol.AppRequest{
			Kind: protocol.AppKindClaim, Reference: "O1",
			Target: &protocol.AppTarget{App: "com.example"},
		}, WithOperationID("Pappclaim"))
	if response == nil {
		t.Fatal("structured ambiguity error dropped the response")
	}
	clientErr := requireClientError(t, err)
	if clientErr.Code != protocol.CodeTaskAmbiguous || clientErr.HTTPStatus != http.StatusConflict {
		t.Fatalf("code = %q HTTP = %d, want task_target_ambiguous/409", clientErr.Code, clientErr.HTTPStatus)
	}
	if clientErr.Result == nil || clientErr.Result.App == nil {
		t.Fatal("ambiguity error lost the app view")
	}
	if clientErr.Result.App.Kind != protocol.AppKindClaim ||
		clientErr.Result.App.SourceDisplayID == nil || *clientErr.Result.App.SourceDisplayID != 0 {
		t.Fatalf("claim source identity differs: %+v", clientErr.Result.App)
	}
	taskIDs, ok := clientErr.Result.Error.Details["task_ids"].([]any)
	if !ok || len(taskIDs) != 2 ||
		taskIDs[0] != float64(42) || taskIDs[1] != float64(43) {
		t.Fatalf("details.task_ids = %#v, want [42,43]", clientErr.Result.Error.Details["task_ids"])
	}
}

func requireClientCandidate(t *testing.T, raw any, wantRef, wantRelation string,
	wantExecutable bool, confidence any) {
	t.Helper()
	candidate, ok := raw.(map[string]any)
	size := 3
	if confidence != nil {
		size++
	}
	if !ok || len(candidate) != size || candidate["tap_confidence"] != confidence {
		t.Fatalf("candidate = %#v, want three fixed fields and confidence %v", raw, confidence)
	}
	if candidate["ref"] != wantRef || candidate["relation"] != wantRelation {
		t.Fatalf("candidate identity = %#v", candidate)
	}
	executable, ok := candidate["executable"].(bool)
	if !ok || executable != wantExecutable {
		t.Fatalf("candidate executable = %#v, want %t", candidate["executable"], wantExecutable)
	}
}

// TestActCandidatesErrorDetailsOverHTTP exercises the actual client transport
// and strict response decoder for the slimmed candidate contract. All
// candidate fields and optional blocking refs survive the round trip.
func TestActCandidatesErrorDetailsOverHTTP(t *testing.T) {
	cases := []struct {
		name         string
		code         string
		message      string
		reason       string
		scopeRef     string
		candidates   []map[string]any
		blockingRefs []string
		request      *protocol.ActRequest
	}{
		{
			name:     "no safe point",
			code:     protocol.CodeNoSafePoint,
			message:  "存在多个共位目标，无法证明点击落点",
			reason:   "colocated_ambiguous",
			scopeRef: "n5233",
			candidates: []map[string]any{
				{
					"tap_confidence": "declared",
					"ref":            "n5232",
					"relation":       "overlapping",
					"executable":     true,
				},
				{
					"ref":        "n5231",
					"relation":   "child",
					"executable": false,
				},
			},
			blockingRefs: []string{"n5230", "n5253"},
			request: &protocol.ActRequest{
				Reference: "O1",
				Operation: protocol.Operation{
					Type:   "tap",
					Target: &protocol.Target{UseRef: true, Ref: "n5233"},
				},
			},
		},
		{
			name:     "no safe trajectory",
			code:     protocol.CodeNoSafeTrajectory,
			message:  "滚动容器在三条轴线上均无安全轨迹",
			reason:   "trajectory_blocked",
			scopeRef: "n56",
			candidates: []map[string]any{{
				"ref":        "n66",
				"relation":   "child",
				"executable": true,
			}},
			request: &protocol.ActRequest{
				Reference: "O1",
				Operation: protocol.Operation{
					Type:      "scroll",
					Target:    &protocol.Target{UseRef: true, Ref: "n56"},
					Direction: protocol.ScrollDirectionDown,
					Amount:    protocol.ScrollAmountPage,
				},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			details := map[string]any{
				"reason":     tc.reason,
				"scope":      "target",
				"scope_ref":  tc.scopeRef,
				"candidates": tc.candidates,
			}
			if tc.blockingRefs != nil {
				details["blocking_refs"] = tc.blockingRefs
			}
			source := &protocol.Result{
				OperationID:    "Pactdetails",
				OperationState: "finished",
				Outcome:        "not_executed",
				Error: &protocol.Error{
					Code:    tc.code,
					Message: tc.message,
					Details: details,
				},
			}
			sourceJSON, err := protocol.JSON(source)
			if err != nil {
				t.Fatalf("encode service result: %v", err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				writeResponse(w, http.StatusUnprocessableEntity, string(sourceJSON))
			}))
			defer server.Close()

			client := newTestClient(t, server.URL)
			response, err := client.Act(context.Background(), tc.request, WithOperationID("Pactdetails"))
			if response == nil {
				t.Fatal("structured failure dropped the response")
			}
			clientErr := requireClientError(t, err)
			if clientErr.Code != tc.code ||
				clientErr.HTTPStatus != http.StatusUnprocessableEntity ||
				clientErr.Result == nil || clientErr.Result.Error == nil {
				t.Fatalf("structured failure changed: %+v", clientErr)
			}
			gotDetails := clientErr.Result.Error.Details
			if gotDetails["reason"] != tc.reason || gotDetails["scope"] != "target" ||
				gotDetails["scope_ref"] != tc.scopeRef {
				t.Fatalf("details = %#v", gotDetails)
			}
			candidates, ok := gotDetails["candidates"].([]any)
			if !ok || len(candidates) != len(tc.candidates) {
				t.Fatalf("candidates = %#v", gotDetails["candidates"])
			}
			for index, candidate := range candidates {
				want := tc.candidates[index]
				requireClientCandidate(t, candidate, want["ref"].(string),
					want["relation"].(string), want["executable"].(bool), want["tap_confidence"])
			}
			blockingRefs, present := gotDetails["blocking_refs"]
			if tc.blockingRefs == nil {
				if present || strings.Contains(string(sourceJSON), `"blocking_refs"`) {
					t.Fatalf("absent blocking_refs was emitted: %#v", blockingRefs)
				}
			} else {
				refs, ok := blockingRefs.([]any)
				if !ok || len(refs) != len(tc.blockingRefs) {
					t.Fatalf("blocking_refs = %#v", blockingRefs)
				}
				for index, want := range tc.blockingRefs {
					if refs[index] != want {
						t.Fatalf("blocking_refs = %#v, want %v", refs, tc.blockingRefs)
					}
				}
			}

			roundTripped, err := protocol.JSON(clientErr.Result)
			if err != nil {
				t.Fatalf("re-encode decoded result: %v", err)
			}
			var want, got any
			if err := jsonv2.Unmarshal(sourceJSON, &want); err != nil {
				t.Fatalf("decode source JSON: %v", err)
			}
			if err := jsonv2.Unmarshal(roundTripped, &got); err != nil {
				t.Fatalf("decode round-tripped JSON: %v", err)
			}
			if !reflect.DeepEqual(want, got) {
				t.Fatalf("JSON values changed across HTTP:\nwant %#v\n got %#v", want, got)
			}
		})
	}
}

// TestActTextSubmitBody proves the act(text) transport uses the single submit
// member and never publishes retired auto_submit/submit_ref/press_enter names.
func TestActTextSubmitBody(t *testing.T) {
	cases := []struct {
		name string
		op   protocol.Operation
		body string
	}{
		{
			name: "defaults omitted",
			op: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "x",
			},
			body: `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","image":false}`,
		},
		{
			name: "submit enter_key",
			op: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "x",
				Submit: protocol.SubmitEnterKey, HasSubmit: true,
			},
			body: `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit":"enter_key","image":false}`,
		},
		{
			name: "submit ref node",
			op: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "x",
				Submit: "n5", HasSubmit: true,
			},
			body: `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit":"n5","image":false}`,
		},
		{
			name: "submit without HasSubmit still emits",
			op: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "x",
				Submit: "n7",
			},
			body: `{"reference":"O1","kind":"text","target":{"ref":"n1"},"text":"x","submit":"n7","image":false}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			captures := make(chan requestCapture, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				captures <- captureRequest(t, request)
				writeResponse(w, http.StatusOK,
					`{"operation_id":"Ptext","outcome":"executed","text_input":{"write":"executed","submit":"executed"}}`)
			}))
			defer server.Close()

			operation := tc.op
			response, err := newTestClient(t, server.URL).Act(context.Background(),
				&protocol.ActRequest{Reference: "O1", Operation: operation}, WithOperationID("Ptext"))
			if err != nil {
				t.Fatalf("Act() error: %v", err)
			}
			capture := <-captures
			if capture.body != tc.body {
				t.Fatalf("body = %s, want %s", capture.body, tc.body)
			}
			for _, retired := range []string{"press_enter", "auto_submit", "submit_ref"} {
				if strings.Contains(capture.body, retired) {
					t.Fatalf("act body still publishes %s", retired)
				}
			}
			if response.Result == nil || response.Result.TextInput == nil ||
				response.Result.TextInput.Write != protocol.TextInputExecuted ||
				response.Result.TextInput.Submit != protocol.TextInputExecuted {
				t.Fatalf("text_input = %+v", response.Result)
			}
		})
	}
	for _, rejected := range []struct {
		name string
		op   protocol.Operation
	}{
		{
			name: "empty submit with HasSubmit",
			op: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "x",
				Submit: "", HasSubmit: true,
			},
		},
		{
			name: "invalid submit word",
			op: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "x",
				Submit: "enter", HasSubmit: true,
			},
		},
		{
			name: "leading zero submit ref",
			op: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "x",
				Submit: "n01", HasSubmit: true,
			},
		},
		{
			name: "submit on tap",
			op: protocol.Operation{
				Type: "tap", Target: &protocol.Target{UseRef: true, Ref: "n1"},
				Submit: protocol.SubmitEnterKey, HasSubmit: true,
			},
		},
	} {
		t.Run(rejected.name, func(t *testing.T) {
			called := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				called = true
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer server.Close()
			if _, err := newTestClient(t, server.URL).Act(context.Background(),
				&protocol.ActRequest{Reference: "O1", Operation: rejected.op}, WithOperationID("Ptext")); err == nil {
				t.Fatalf("Act() accepted invalid submit case %s", rejected.name)
			}
			if called {
				t.Fatal("rejected act(text) request reached the HTTP server")
			}
		})
	}
}

// TestActRejectsSelectionRestore proves the retired selection_restore member
// is rejected by the strict response decoder instead of being decoded.
func TestActRejectsSelectionRestore(t *testing.T) {
	const body = `{"operation_id":"Ptext","outcome":"uncertain",
        "text_input":{"write":"executed","submit":"not_executed","selection_restore":"uncertain"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeResponse(w, http.StatusConflict, body)
	}))
	defer server.Close()
	_, err := newTestClient(t, server.URL).Act(context.Background(), &protocol.ActRequest{
		Reference: "O1", Operation: protocol.Operation{Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "x"},
	}, WithOperationID("Ptext"))
	if err == nil {
		t.Fatal("accepted the retired selection_restore member")
	}
}

// TestActDecodesPartialTextSubmit pins the partial outcome: the closed
// text_submit_not_executed code, the renamed write/submit snapshot and the
// observe(P, retired) recovery survive the strict response decoder.
func TestActDecodesPartialTextSubmit(t *testing.T) {
	const body = `{"operation_id":"Ppartial","outcome":"partial",` +
		`"text_input":{"write":"executed","submit":"not_executed"},` +
		`"error":{"code":"text_submit_not_executed","message":"写入已确认，提交未派发","details":` +
		`{"stage":"submit","reason":"submit_target_unconfirmed","candidate_count":0,` +
		`"dispatch":{"focus":"not_attempted","write":"executed","submit":"not_attempted"}}},` +
		`"observation":{"status":"complete","id":"O2"},` +
		`"recovery":{"action":"check","call":{"tool":"observe","arguments":{"reference":"Ppartial"}},"message":"Check the current screen without repeating the action."}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusConflict, body)
	}))
	defer server.Close()

	response, err := newTestClient(t, server.URL).Act(context.Background(),
		&protocol.ActRequest{
			Reference: "O1",
			Operation: protocol.Operation{
				Type: "text", Target: &protocol.Target{UseRef: true, Ref: "n1"}, Text: "x",
			},
		}, WithOperationID("Ppartial"))
	if response == nil {
		t.Fatal("partial response dropped")
	}
	if response.HTTPStatus != http.StatusConflict {
		t.Fatalf("HTTP status = %d, want 409", response.HTTPStatus)
	}
	clientErr := requireClientError(t, err)
	if clientErr.Code != protocol.CodeTextSubmitNotExecuted ||
		clientErr.HTTPStatus != http.StatusConflict {
		t.Fatalf("client error = %+v", clientErr)
	}
	result := response.Result
	if result.Outcome != protocol.OutcomePartial {
		t.Fatalf("outcome = %q, want partial", result.Outcome)
	}
	if result.TextInput == nil || result.TextInput.Write != protocol.TextInputExecuted ||
		result.TextInput.Submit != protocol.TextInputNotExecuted {
		t.Fatalf("text_input = %+v", result.TextInput)
	}
	if result.Error == nil || result.Error.Code != protocol.CodeTextSubmitNotExecuted {
		t.Fatalf("error = %+v", result.Error)
	}
	details := result.Error.Details
	if details["stage"] != "submit" || details["reason"] != "submit_target_unconfirmed" ||
		details["candidate_count"] != float64(0) {
		t.Fatalf("details = %#v", details)
	}
	dispatch, ok := details["dispatch"].(map[string]any)
	if !ok || dispatch["focus"] != "not_attempted" || dispatch["write"] != "executed" ||
		dispatch["submit"] != "not_attempted" {
		t.Fatalf("dispatch = %#v", details["dispatch"])
	}
	if result.Observation == nil || result.Observation.ID != "O2" {
		t.Fatalf("observation = %+v", result.Observation)
	}
	if result.Recovery == nil || result.Recovery.Action != protocol.RecoveryActionCheck ||
		result.Recovery.Call == nil || result.Recovery.Call.Tool != "observe" ||
		result.Recovery.Call.Arguments.Reference != "Ppartial" {
		t.Fatalf("recovery = %+v", result.Recovery)
	}
}

func TestAppDecodesHandoffNullStatePreserved(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK,
			`{"operation_id":"Papphandoff","outcome":"executed","app":{"kind":"handoff","package":"com.example","task_id":42,"source_display_id":12,"display_id":0,"ownership":"shared","state_preserved":null,"foreground_restore":"not_requested"}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.App(context.Background(),
		&protocol.AppRequest{
			Kind: protocol.AppKindHandoff, Reference: "O1",
			Target: &protocol.AppTarget{TaskID: 42, UseTask: true},
		}, WithOperationID("Papphandoff"))
	if err != nil {
		t.Fatalf("App() error: %v", err)
	}
	if response == nil || response.Result == nil || response.Result.App == nil {
		t.Fatal("handoff view was not decoded")
	}
	app := response.Result.App
	if app.Kind != protocol.AppKindHandoff || app.Ownership != protocol.TaskOwnershipShared {
		t.Fatalf("handoff identity differs: %+v", app)
	}
	if app.SourceDisplayID == nil || *app.SourceDisplayID != 12 {
		t.Fatalf("source_display_id = %v, want 12", app.SourceDisplayID)
	}
	if app.DisplayID == nil || *app.DisplayID != 0 {
		t.Fatalf("display_id = %v, want the proven primary display 0", app.DisplayID)
	}
	if !app.HasStatePreserved || app.StatePreserved != nil {
		t.Fatal("explicit state_preserved=null was not preserved")
	}
	if app.ForegroundRestore != protocol.ForegroundRestoreNotRequested {
		t.Fatalf("foreground_restore = %q", app.ForegroundRestore)
	}
	if app.Reused != nil {
		t.Fatal("handoff carried an open-only reused member")
	}
}

func TestAppDecodesCloseTasks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusConflict,
			`{"operation_id":"Pappclose","outcome":"uncertain","app":{"kind":"close","display_id":12,"tasks":[{"task_id":42,"outcome":"executed","recents_cleaned":true},{"task_id":43,"outcome":"uncertain","recents_cleaned":null},{"task_id":44,"outcome":"not_executed"}],"complete":false},"error":{"code":"task_remove_unconfirmed","message":"部分任务的关闭结果未确认，请先核验现状"}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.App(context.Background(),
		&protocol.AppRequest{
			Kind: protocol.AppKindClose, Reference: "O1",
			Target: &protocol.AppTarget{TaskID: 42, UseTask: true},
		}, WithOperationID("Pappclose"))
	if response == nil {
		t.Fatal("structured close error dropped the response")
	}
	if clientErr := requireClientError(t, err); clientErr.Code != protocol.CodeAppTaskUnconfirmed {
		t.Fatalf("code = %q, want task_remove_unconfirmed", clientErr.Code)
	}
	app := response.Result.App
	if app == nil || app.Kind != protocol.AppKindClose {
		t.Fatal("close view was not decoded")
	}
	if app.DisplayID == nil || *app.DisplayID != 12 {
		t.Fatalf("close display_id = %v, want 12", app.DisplayID)
	}
	if !app.HasTasks || len(app.Tasks) != 3 {
		t.Fatalf("close tasks = %d (present=%t), want 3", len(app.Tasks), app.HasTasks)
	}
	executed, uncertain, notExecuted := app.Tasks[0], app.Tasks[1], app.Tasks[2]
	if executed.TaskID != 42 || executed.Outcome != "executed" ||
		executed.RecentsCleaned == nil || !*executed.RecentsCleaned {
		t.Fatalf("executed close item differs: %+v", executed)
	}
	if uncertain.TaskID != 43 || uncertain.Outcome != "uncertain" || uncertain.RecentsCleaned != nil {
		t.Fatalf("uncertain close item differs: %+v", uncertain)
	}
	if notExecuted.TaskID != 44 || notExecuted.Outcome != "not_executed" || notExecuted.RecentsCleaned != nil {
		t.Fatalf("not_executed close item differs: %+v", notExecuted)
	}
	if app.Complete == nil || *app.Complete {
		t.Fatal("complete=false was not preserved")
	}
}

func TestAppDecodesKillFacts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK,
			`{"operation_id":"Pappkill","outcome":"executed","app":{"kind":"kill","package":"com.example","android_user_id":0,"source_task_id":42,"target_task_ids":[42],"display_id":12,"remaining_task_ids":[],"target_pids":[1234,1235],"killed_pids":[1234,1235],"remaining_pids":[],"restarted":false,"package_state":"stopped_at_check"}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.App(context.Background(),
		&protocol.AppRequest{
			Kind: protocol.AppKindKill, Reference: "O1",
			Target: &protocol.AppTarget{TaskID: 42, UseTask: true},
		}, WithOperationID("Pappkill"))
	if err != nil {
		t.Fatalf("App() error: %v", err)
	}
	if response == nil || response.Result == nil || response.Result.App == nil {
		t.Fatal("kill view was not decoded")
	}
	app := response.Result.App
	if app.Kind != protocol.AppKindKill || app.Package != "com.example" ||
		app.AndroidUserID == nil || *app.AndroidUserID != 0 {
		t.Fatalf("kill identity differs: %+v", app)
	}
	if app.SourceTaskID == nil || *app.SourceTaskID != 42 ||
		app.DisplayID == nil || *app.DisplayID != 12 {
		t.Fatalf("kill task/display differs: %+v", app)
	}
	if !app.HasTargetTaskIDs || len(app.TargetTaskIDs) != 1 || app.TargetTaskIDs[0] != 42 {
		t.Fatalf("target_task_ids = %v (present=%t)", app.TargetTaskIDs, app.HasTargetTaskIDs)
	}
	if !app.HasRemainingTaskIDs || app.RemainingTaskIDs == nil || len(app.RemainingTaskIDs) != 0 {
		t.Fatalf("remaining_task_ids = %v (present=%t), want a present empty array", app.RemainingTaskIDs, app.HasRemainingTaskIDs)
	}
	if !app.HasTargetPIDs || len(app.TargetPIDs) != 2 ||
		app.TargetPIDs[0] != 1234 || app.TargetPIDs[1] != 1235 {
		t.Fatalf("target_pids = %v (present=%t)", app.TargetPIDs, app.HasTargetPIDs)
	}
	if !app.HasKilledPIDs || len(app.KilledPIDs) != 2 ||
		app.KilledPIDs[0] != 1234 || app.KilledPIDs[1] != 1235 {
		t.Fatalf("killed_pids = %v (present=%t)", app.KilledPIDs, app.HasKilledPIDs)
	}
	if !app.HasRemainingPIDs || app.RemainingPIDs == nil || len(app.RemainingPIDs) != 0 {
		t.Fatalf("remaining_pids = %v (present=%t), want a present empty array", app.RemainingPIDs, app.HasRemainingPIDs)
	}
	if !app.HasRestarted || app.Restarted == nil || *app.Restarted || app.PackageState != "stopped_at_check" {
		t.Fatalf("final package state differs: %+v", app)
	}
}

// TestActDecodesEffectAndQuality pins the contract-10 response decoder behind
// Client: effect.state and observation.quality.state/samples/stop_reason keep
// the same values, including the valid explicit samples=0 fact. The client is
// one decode hop, not a second projection layer.
func TestActDecodesEffectAndQuality(t *testing.T) {
	cases := []struct {
		name    string
		effect  string
		quality string
		samples int
		stop    string
	}{
		{"observed_unstable", "observed", "unstable", 3, "max_samples"},
		{"not_observed_stable", "not_observed", "stable", 5, "stable"},
		{"unknown_not_sampled", "unknown", "unknown", 0, "not_sampled"},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			body := fmt.Sprintf(
				`{"operation_id":"Pscroll","outcome":"executed","phase":"completed",`+
					`"effect":{"state":%q},"target_reference":"O1",`+
					`"observation":{"status":"complete","id":"O2","origin":"Pscroll","revision":2,`+
					`"captured_at":"2026-11-10T00:00:00Z","actionable_until":"2026-11-10T00:01:00Z",`+
					`"quality":{"state":%q,"samples":%d,"stop_reason":%q},`+
					`"screen":{"width":1080,"height":2400,"rotation":0}}}`,
				testCase.effect, testCase.quality, testCase.samples, testCase.stop)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
				writeResponse(w, http.StatusOK, body)
			}))
			defer server.Close()

			client := newTestClient(t, server.URL)
			response, err := client.Act(context.Background(), &protocol.ActRequest{
				Reference: "O1",
				Operation: protocol.Operation{
					Type:      "scroll",
					Target:    &protocol.Target{UseRef: true, Ref: "n372"},
					Direction: protocol.ScrollDirectionDown,
					Amount:    protocol.ScrollAmountPage,
				},
			}, WithOperationID("Pscroll"))
			if err != nil {
				t.Fatalf("Act() error: %v", err)
			}
			if response == nil || response.Result == nil || response.Result.Observation == nil {
				t.Fatal("scroll result was not decoded")
			}
			result := response.Result
			if result.Effect == nil || result.Effect.State != testCase.effect {
				t.Fatalf("effect = %+v, want state %q", result.Effect, testCase.effect)
			}
			quality := result.Observation.Quality
			if quality == nil {
				t.Fatal("observation.quality was not decoded")
			}
			if quality.State != testCase.quality || quality.Samples != testCase.samples ||
				quality.StopReason != testCase.stop {
				t.Fatalf("quality = %+v, want %s/%d/%s",
					quality, testCase.quality, testCase.samples, testCase.stop)
			}
			if result.Phase != "completed" || result.TargetReference != "O1" {
				t.Fatalf("surrounding facts changed: %+v", result)
			}
		})
	}
}

// TestRejectsInvalidEffectAndQualityResponses proves the decoder behind Client
// rejects unknown enums, an explicit-null quality object, and absent or
// negative samples instead of manufacturing a quality fact.
func TestRejectsInvalidEffectAndQualityResponses(t *testing.T) {
	bodies := []struct {
		name string
		body string
	}{
		{"unknown quality state", `{"observation":{"status":"complete","id":"O1","quality":{"state":"bogus","samples":1,"stop_reason":"stable"}}}`},
		{"unknown quality stop reason", `{"observation":{"status":"complete","id":"O1","quality":{"state":"stable","samples":1,"stop_reason":"bogus"}}}`},
		{"unknown effect state", `{"effect":{"state":"bogus"}}`},
		{"null quality object", `{"observation":{"status":"complete","id":"O1","quality":null}}`},
		{"missing samples", `{"observation":{"status":"complete","id":"O1","quality":{"state":"stable","stop_reason":"stable"}}}`},
		{"negative samples", `{"observation":{"status":"complete","id":"O1","quality":{"state":"stable","samples":-1,"stop_reason":"stable"}}}`},
		{"null effect object", `{"effect":null}`},
	}
	var index atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		current := int(index.Add(1)) - 1
		if current >= len(bodies) {
			current = len(bodies) - 1
		}
		writeResponse(w, http.StatusOK, bodies[current].body)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	for _, testCase := range bodies {
		t.Run(testCase.name, func(t *testing.T) {
			response, err := client.Observe(context.Background(), &protocol.ObserveRequest{
				Reference: "O1",
			}, WithOperationID("Pbadquality"))
			if response != nil {
				t.Fatalf("invalid response produced a result: %+v", response)
			}
			clientErr := requireClientError(t, err)
			if clientErr.Code != ErrorResponse {
				t.Fatalf("code = %q, want %q", clientErr.Code, ErrorResponse)
			}
			if clientErr.OperationID != "Pbadquality" {
				t.Fatal("decode rejection lost the operation ID")
			}
		})
	}
}

func TestStatusEncodingAndNoOperation(t *testing.T) {
	captures := make(chan requestCapture, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		captures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK, `{"can_start":true}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	first, err := client.Status(context.Background(), "")
	if err != nil {
		t.Fatalf("Status(\"\") error: %v", err)
	}
	second, err := client.Status(context.Background(), "O1")
	if err != nil {
		t.Fatalf("Status(\"O1\") error: %v", err)
	}
	emptyCapture := <-captures
	referenceCapture := <-captures

	assertToolRequest(t, emptyCapture, "/api/status")
	assertNoOperationHeader(t, emptyCapture.headers)
	if emptyCapture.body != "{}" {
		t.Fatalf("status() body = %q, want {}", emptyCapture.body)
	}
	assertToolRequest(t, referenceCapture, "/api/status")
	assertNoOperationHeader(t, referenceCapture.headers)
	if referenceCapture.body != `{"reference":"O1"}` {
		t.Fatalf("status(reference) body = %q, want reference object", referenceCapture.body)
	}
	if first.OperationID != "" || second.OperationID != "" {
		t.Fatal("status reported an operation ID")
	}
}

func TestInspectAndDiagnoseNeverAllocateOperation(t *testing.T) {
	captures := make(chan requestCapture, 4)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/inspect", func(w http.ResponseWriter, request *http.Request) {
		captures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK, `{}`)
	})
	mux.HandleFunc("/api/diagnose", func(w http.ResponseWriter, request *http.Request) {
		captures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK, `{}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := newTestClient(t, server.URL)
	inspectResponse, err := client.Inspect(context.Background(), &protocol.InspectRequest{
		Reference: "O2", Ref: "n7",
	})
	if err != nil {
		t.Fatalf("Inspect() error: %v", err)
	}
	diagnoseResponse, err := client.Diagnose(context.Background(), &protocol.DiagnoseRequest{
		HasRef:    true,
		Reference: "O2",
	})
	if err != nil {
		t.Fatalf("Diagnose(reference) error: %v", err)
	}
	emptyDiagnoseResponse, err := client.Diagnose(context.Background(), &protocol.DiagnoseRequest{})
	if err != nil {
		t.Fatalf("Diagnose() error: %v", err)
	}
	detailResponse, err := client.Diagnose(context.Background(), &protocol.DiagnoseRequest{Detail: true, HasRef: true, Reference: "P1"})
	if err != nil {
		t.Fatal(err)
	}
	inspectCapture := <-captures
	diagnoseCapture := <-captures
	emptyDiagnoseCapture := <-captures
	detailCapture := <-captures
	assertToolRequest(t, detailCapture, "/api/diagnose")
	assertNoOperationHeader(t, detailCapture.headers)
	if detailResponse.OperationID != "" || detailCapture.body != `{"reference":"P1","detail":true}` {
		t.Fatal("invalid detailed diagnosis request")
	}

	assertToolRequest(t, inspectCapture, "/api/inspect")
	assertNoOperationHeader(t, inspectCapture.headers)
	if inspectCapture.body != `{"reference":"O2","ref":"n7"}` {
		t.Fatalf("inspect body = %q", inspectCapture.body)
	}
	assertToolRequest(t, diagnoseCapture, "/api/diagnose")
	assertNoOperationHeader(t, diagnoseCapture.headers)
	if diagnoseCapture.body != `{"reference":"O2"}` {
		t.Fatalf("diagnose body = %q", diagnoseCapture.body)
	}
	assertToolRequest(t, emptyDiagnoseCapture, "/api/diagnose")
	assertNoOperationHeader(t, emptyDiagnoseCapture.headers)
	if emptyDiagnoseCapture.body != "{}" {
		t.Fatalf("diagnose() body = %q, want {}", emptyDiagnoseCapture.body)
	}
	if inspectResponse.OperationID != "" || diagnoseResponse.OperationID != "" ||
		emptyDiagnoseResponse.OperationID != "" {
		t.Fatal("read-only tool reported an operation ID")
	}
}

func snapJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
func TestSnapImageDecodedAndCarrierCleared(t *testing.T) {
	imageBytes := snapJPEG(t, 461, 1024)
	encoded := base64.StdEncoding.EncodeToString(imageBytes)
	body := fmt.Sprintf(`{"operation_id":"Psnap","image":{"captured_at":"2026-11-18T00:00:00Z","width":461,"height":1024,"media_type":"image/jpeg","read_only":true,"screen":{"width":1080,"height":2400,"rotation":0},"base64":"%s"}}`, encoded)
	var capture requestCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		capture = captureRequest(t, request)
		writeResponse(w, http.StatusOK, body)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.Snap(context.Background(), &protocol.SnapRequest{Reference: "O1"},
		WithOperationID("Psnap"))
	if err != nil {
		t.Fatalf("Snap() error: %v", err)
	}
	assertToolRequest(t, capture, "/api/snap")
	if capture.body != `{"reference":"O1"}` {
		t.Fatalf("snap body = %q", capture.body)
	}
	if capture.headers.Get(operationHeader) != "Psnap" {
		t.Fatal("snap did not send the pre-assigned operation ID")
	}
	if response.OperationID != "Psnap" || response.HTTPStatus != http.StatusOK {
		t.Fatalf("response identity = %+v", response)
	}
	if response.Image == nil || !bytes.Equal(response.Image.Data, imageBytes) {
		t.Fatal("snap image was not decoded")
	}
	if response.Image.MediaType != "image/jpeg" || response.Image.Width != 461 ||
		response.Image.Height != 1024 || !response.Image.ReadOnly ||
		response.Image.CapturedAt != "2026-11-18T00:00:00Z" ||
		response.Image.Screen == nil || response.Image.Screen.Width != 1080 {
		t.Fatalf("snap image metadata = %+v", response.Image)
	}
	if response.Result.Image == nil || response.Result.Image.Base64 != "" {
		t.Fatal("snap metadata was not retained without the base64 carrier")
	}
}

func TestSnapRejectsInvalidSuccessShapes(t *testing.T) {
	baseImage := `"captured_at":"2026-11-18T00:00:00Z","width":461,"height":1024,"media_type":"image/jpeg","read_only":true,"screen":{"width":1080,"height":2400,"rotation":0},"base64":"AAAA"`
	mutate := func(old, replacement string) string {
		return strings.Replace(baseImage, old, replacement, 1)
	}
	imageBodies := []string{
		mutate(`"base64":"AAAA"`, `"base64":""`),
		mutate(`image/jpeg`, `image/png`),
		mutate(`"read_only":true`, `"read_only":false`),
		mutate(`"captured_at":"2026-11-18T00:00:00Z"`, `"captured_at":""`),
		mutate(`"captured_at":"2026-11-18T00:00:00Z"`, `"captured_at":"yesterday"`),
		mutate(`"width":461`, `"width":0`),
		mutate(`"height":1024`, `"height":0`),
		mutate(`{"width":1080,"height":2400,"rotation":0}`, `{"width":0,"height":2400,"rotation":0}`),
		mutate(`{"width":1080,"height":2400,"rotation":0}`, `{"width":1080,"height":2400,"rotation":4}`),
		mutate(`"screen":{"width":1080,"height":2400,"rotation":0}`, `"screen":null`),
		mutate(`"base64":"AAAA"`, `"base64":"!!!"`),
		mutate(`"base64":"AAAA"`, `"base64":"AAAA","error":{"code":"x","message":"y"}`),
	}
	bodies := make([]string, 0, len(imageBodies)+3)
	for _, image := range imageBodies {
		bodies = append(bodies, `{"operation_id":"P1","image":{`+image+`}}`)
	}
	bodies = append(bodies,
		`{"operation_id":"P1","image":{`+baseImage+`},"observation":{"status":"complete","id":"O1"}}`,
		`{"operation_id":"P1","image":{`+baseImage+`},"error":{"code":"x","message":"y"}}`,
		`{"operation_id":"P1","image":{`+baseImage+`},"outcome":"executed"}`,
	)
	var index atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		current := int(index.Add(1)) - 1
		if current >= len(bodies) {
			current = len(bodies) - 1
		}
		writeResponse(w, http.StatusOK, bodies[current])
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	for caseIndex := range bodies {
		response, err := client.Snap(context.Background(),
			&protocol.SnapRequest{Reference: "O1"}, WithOperationID("Pbad"))
		if response != nil {
			t.Fatalf("case %d: invalid shape produced a response: %+v", caseIndex, response)
		}
		clientErr := requireClientError(t, err)
		if clientErr.Code != ErrorResponse {
			t.Fatalf("case %d: code = %q, want %q", caseIndex, clientErr.Code, ErrorResponse)
		}
	}
}

// TestSnapDuplicateSummaryWithoutImageDecodes pins the allowed no-image summary:
// a duplicate P replay is a normal result, just not an MCP success.
func TestSnapDuplicateSummaryWithoutImageDecodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK, `{"operation_id":"P1","operation_state":"finished","phase":"finished"}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.Snap(context.Background(),
		&protocol.SnapRequest{Reference: "O1"}, WithOperationID("P1"))
	if err != nil {
		t.Fatalf("Snap() error: %v", err)
	}
	if response.Image != nil || response.Result.Image != nil {
		t.Fatal("duplicate summary carried an image")
	}
	if response.Result.OperationState != "finished" || response.Result.Phase != "finished" {
		t.Fatalf("duplicate summary = %+v", response.Result)
	}
}

// watchImageFields is one well-formed top-level contact-sheet image metadata
// object without its transport carrier. Fixtures append a base64 member.
const watchImageFields = `"captured_at":"2026-12-06T10:11:12Z","width":2048,"height":1024,"media_type":"image/jpeg","read_only":true,"screen":{"width":1264,"height":2780,"rotation":0}`

// watchSummaryJSON is one well-formed watch result with six captured frames in
// a 3x2 grid and millisecond offsets measured from the sampling origin.
const watchSummaryJSON = `{"fps":2,"requested_frames":6,"captured_frames":6,"dropped_frames":0,"cols":3,"rows":2,"elapsed_ms":2720,"frame_offsets_ms":[0,500,1000,1500,2000,2500]}`

// TestWatchTransportAndDecodedPayload pins the watch request placement, the
// pre-assigned operation ID and the single success carrier: the top-level image
// is decoded once while the watch summary stays structured on the result.
func TestWatchTransportAndDecodedPayload(t *testing.T) {
	imageBytes := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 0x4a, 0x46}
	encodedImage := base64.StdEncoding.EncodeToString(imageBytes)
	body := fmt.Sprintf(`{"operation_id":"Pwatch","watch":%s,"image":{%s,"base64":"%s"}}`,
		watchSummaryJSON, watchImageFields, encodedImage)
	var capture requestCapture
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		capture = captureRequest(t, request)
		writeResponse(w, http.StatusOK, body)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.Watch(context.Background(), &protocol.WatchRequest{Reference: "O1"},
		WithOperationID("Pwatch"))
	if err != nil {
		t.Fatalf("Watch() error: %v", err)
	}
	assertToolRequest(t, capture, "/api/watch")
	if capture.body != `{"reference":"O1"}` {
		t.Fatalf("watch body = %q", capture.body)
	}
	if onlyOperationHeader(t, capture.headers) != "Pwatch" {
		t.Fatal("watch did not send the pre-assigned operation ID")
	}
	if response.OperationID != "Pwatch" || response.HTTPStatus != http.StatusOK {
		t.Fatalf("response identity = %+v", response)
	}
	if response.Image == nil || !bytes.Equal(response.Image.Data, imageBytes) {
		t.Fatal("watch image was not decoded")
	}
	if response.Image.MediaType != "image/jpeg" || response.Image.Width != 2048 ||
		response.Image.Height != 1024 || !response.Image.ReadOnly ||
		response.Image.CapturedAt != "2026-12-06T10:11:12Z" ||
		response.Image.Screen == nil || response.Image.Screen.Width != 1264 {
		t.Fatalf("watch image metadata = %+v", response.Image)
	}
	if response.Result.Image == nil || response.Result.Image.Base64 != "" {
		t.Fatal("watch metadata was not retained without the base64 carrier")
	}
	watch := response.Result.Watch
	if watch == nil {
		t.Fatal("watch summary was not decoded")
	}
	if watch.FPS != 2 || watch.RequestedFrames != 6 || watch.CapturedFrames != 6 ||
		watch.DroppedFrames != 0 || watch.Cols != 3 || watch.Rows != 2 || watch.ElapsedMS != 2720 {
		t.Fatalf("watch summary = %+v", watch)
	}
	wantOffsets := []int64{0, 500, 1000, 1500, 2000, 2500}
	if !reflect.DeepEqual(watch.FrameOffsetsMS, wantOffsets) {
		t.Fatalf("frame offsets = %v, want %v", watch.FrameOffsetsMS, wantOffsets)
	}
}

// TestWatchRequestEncoding proves the optional fps and frames members are sent
// only when their presence bit is set and that each accepted value reaches the
// canonical body.
func TestWatchRequestEncoding(t *testing.T) {
	captures := make(chan requestCapture, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		captures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK, `{"operation_id":"P1","operation_state":"finished","phase":"finished"}`)
	}))
	defer server.Close()

	cases := []struct {
		name       string
		request    *protocol.WatchRequest
		wantFPS    any
		wantFrames any
	}{
		{"defaults", &protocol.WatchRequest{Reference: "O1"}, nil, nil},
		{"fps-only", &protocol.WatchRequest{Reference: "O1", FPS: 0.5, HasFPS: true}, 0.5, nil},
		{"frames-only", &protocol.WatchRequest{Reference: "O1", Frames: 12, HasFrames: true}, nil, float64(12)},
		{"both", &protocol.WatchRequest{Reference: "O1", FPS: 2, HasFPS: true, Frames: 8, HasFrames: true},
			float64(2), float64(8)},
	}
	client := newTestClient(t, server.URL)
	for index, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			operation := fmt.Sprintf("Pwatchenc%d", index)
			if _, err := client.Watch(context.Background(), testCase.request,
				WithOperationID(operation)); err != nil {
				t.Fatalf("Watch() error: %v", err)
			}
			capture := <-captures
			assertToolRequest(t, capture, "/api/watch")
			if onlyOperationHeader(t, capture.headers) != operation {
				t.Fatal("watch did not send the pre-assigned operation ID")
			}
			if testCase.wantFPS == nil && testCase.wantFrames == nil {
				if capture.body != `{"reference":"O1"}` {
					t.Fatalf("default watch body = %q", capture.body)
				}
				return
			}
			var fields map[string]any
			if err := jsonv2.Unmarshal([]byte(capture.body), &fields); err != nil {
				t.Fatalf("decode watch body: %v", err)
			}
			if fields["reference"] != "O1" {
				t.Fatalf("watch reference = %#v", fields["reference"])
			}
			fps, hasFPS := fields["fps"]
			if testCase.wantFPS == nil {
				if hasFPS {
					t.Fatalf("omitted fps was sent: %#v", fps)
				}
			} else if !hasFPS || fps != testCase.wantFPS {
				t.Fatalf("fps = %#v, want %#v", fps, testCase.wantFPS)
			}
			frames, hasFrames := fields["frames"]
			if testCase.wantFrames == nil {
				if hasFrames {
					t.Fatalf("omitted frames was sent: %#v", frames)
				}
			} else if !hasFrames || frames != testCase.wantFrames {
				t.Fatalf("frames = %#v, want %#v", frames, testCase.wantFrames)
			}
		})
	}
}

// TestWatchRejectsUnencodableRequestsWithoutSending proves a missing request,
// an empty reference and an explicit out-of-set fps or frames are rejected
// before any request reaches the service.
func TestWatchRejectsUnencodableRequestsWithoutSending(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		writeResponse(w, http.StatusOK, `{}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	cases := []struct {
		name    string
		request *protocol.WatchRequest
	}{
		{"nil-request", nil},
		{"empty-reference", &protocol.WatchRequest{}},
		{"fps-zero", &protocol.WatchRequest{Reference: "O1", FPS: 0, HasFPS: true}},
		{"fps-not-in-set", &protocol.WatchRequest{Reference: "O1", FPS: 0.25, HasFPS: true}},
		{"fps-too-high", &protocol.WatchRequest{Reference: "O1", FPS: 3, HasFPS: true}},
		{"frames-too-low", &protocol.WatchRequest{Reference: "O1", Frames: 1, HasFrames: true}},
		{"frames-too-high", &protocol.WatchRequest{Reference: "O1", Frames: 13, HasFrames: true}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response, err := client.Watch(context.Background(), testCase.request,
				WithOperationID("Pbadwatch"))
			if response != nil {
				t.Fatalf("unencodable request produced a response: %+v", response)
			}
			clientErr := requireClientError(t, err)
			if clientErr.Code != protocol.CodeInvalidRequest {
				t.Fatalf("code = %q, want %q", clientErr.Code, protocol.CodeInvalidRequest)
			}
			if clientErr.OperationID != "Pbadwatch" {
				t.Fatal("caller-side rejection lost its preallocated operation ID")
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("unencodable requests reached the service %d times", hits.Load())
	}
}

// TestWatchRejectsInvalidSuccessShapes proves the paired carrier is checked
// strictly: an image without the watch summary, a watch summary without the
// image on the success path, and every contradictory or malformed metadata
// shape are all invalid responses rather than usable results.
func TestWatchRejectsInvalidSuccessShapes(t *testing.T) {
	baseImage := watchImageFields + `,"base64":"AAAA"`
	mutateImage := func(old, replacement string) string {
		return strings.Replace(baseImage, old, replacement, 1)
	}
	imageBodies := []string{
		mutateImage(`"base64":"AAAA"`, `"base64":""`),
		mutateImage(`image/jpeg`, `image/png`),
		mutateImage(`"read_only":true`, `"read_only":false`),
		mutateImage(`"captured_at":"2026-12-06T10:11:12Z"`, `"captured_at":""`),
		mutateImage(`"captured_at":"2026-12-06T10:11:12Z"`, `"captured_at":"yesterday"`),
		mutateImage(`"width":2048`, `"width":0`),
		mutateImage(`"height":1024`, `"height":0`),
		mutateImage(`{"width":1264,"height":2780,"rotation":0}`, `{"width":0,"height":2780,"rotation":0}`),
		mutateImage(`{"width":1264,"height":2780,"rotation":0}`, `{"width":1264,"height":2780,"rotation":4}`),
		mutateImage(`"screen":{"width":1264,"height":2780,"rotation":0}`, `"screen":null`),
		mutateImage(`"base64":"AAAA"`, `"base64":"!!!"`),
		mutateImage(`"base64":"AAAA"`, `"base64":"AAAA","error":{"code":"x","message":"y"}`),
	}
	bodies := make([]string, 0, len(imageBodies)+5)
	// An image without the watch summary is not a watch success.
	bodies = append(bodies, `{"operation_id":"P1","image":{`+baseImage+`}}`)
	for _, image := range imageBodies {
		bodies = append(bodies,
			`{"operation_id":"P1","watch":`+watchSummaryJSON+`,"image":{`+image+`}}`)
	}
	bodies = append(bodies,
		`{"operation_id":"P1","watch":`+watchSummaryJSON+`,"image":{`+baseImage+`},"observation":{"status":"complete","id":"O1"}}`,
		`{"operation_id":"P1","watch":`+watchSummaryJSON+`,"image":{`+baseImage+`},"error":{"code":"x","message":"y"}}`,
		`{"operation_id":"P1","watch":`+watchSummaryJSON+`,"image":{`+baseImage+`},"outcome":"executed"}`,
		`{"operation_id":"P1","watch":`+watchSummaryJSON+`,"observation":{"status":"complete","id":"O1","image":{`+baseImage+`}}}`,
		`{"operation_id":"P1","watch":`+watchSummaryJSON+`,"outcome":"executed"}`,
	)
	var index atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		current := int(index.Add(1)) - 1
		if current >= len(bodies) {
			current = len(bodies) - 1
		}
		writeResponse(w, http.StatusOK, bodies[current])
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	for caseIndex := range bodies {
		response, err := client.Watch(context.Background(),
			&protocol.WatchRequest{Reference: "O1"}, WithOperationID("Pbad"))
		if response != nil {
			t.Fatalf("case %d: invalid shape produced a response: %+v", caseIndex, response)
		}
		clientErr := requireClientError(t, err)
		if clientErr.Code != ErrorResponse {
			t.Fatalf("case %d: code = %q, want %q", caseIndex, clientErr.Code, ErrorResponse)
		}
	}
}

// TestWatchSummaryWithoutImageDecodes pins the allowed no-image summary: a
// duplicate P replay or status(P) keeps the watch facts but never an image.
func TestWatchSummaryWithoutImageDecodes(t *testing.T) {
	const summary = `{"fps":1,"requested_frames":6,"captured_frames":4,"dropped_frames":2,"cols":2,"rows":2,"elapsed_ms":5100,"frame_offsets_ms":[0,1000,2100,3100]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK,
			`{"operation_id":"P1","operation_state":"finished","phase":"finished","watch":`+summary+`}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.Watch(context.Background(),
		&protocol.WatchRequest{Reference: "O1"}, WithOperationID("P1"))
	if err != nil {
		t.Fatalf("Watch() error: %v", err)
	}
	if response.Image != nil || response.Result.Image != nil {
		t.Fatal("watch summary replay carried an image")
	}
	watch := response.Result.Watch
	if watch == nil || watch.CapturedFrames != 4 || watch.DroppedFrames != 2 ||
		watch.RequestedFrames != 6 || watch.Cols != 2 || watch.Rows != 2 ||
		watch.ElapsedMS != 5100 {
		t.Fatalf("watch summary = %+v", watch)
	}
	if !reflect.DeepEqual(watch.FrameOffsetsMS, []int64{0, 1000, 2100, 3100}) {
		t.Fatalf("frame offsets = %v", watch.FrameOffsetsMS)
	}
}

// TestSnapRejectsWatchCarriers proves a snap response never projects the watch
// summary member, either beside its image or as a no-image summary.
func TestSnapRejectsWatchCarriers(t *testing.T) {
	baseImage := watchImageFields + `,"base64":"AAAA"`
	bodies := []string{
		`{"operation_id":"P1","image":{` + baseImage + `},"watch":` + watchSummaryJSON + `}`,
		`{"operation_id":"P1","watch":` + watchSummaryJSON + `}`,
	}
	var index atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		current := int(index.Add(1)) - 1
		if current >= len(bodies) {
			current = len(bodies) - 1
		}
		writeResponse(w, http.StatusOK, bodies[current])
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	for caseIndex := range bodies {
		response, err := client.Snap(context.Background(),
			&protocol.SnapRequest{Reference: "O1"}, WithOperationID("Pbad"))
		if response != nil {
			t.Fatalf("case %d: snap accepted the watch carrier: %+v", caseIndex, response)
		}
		clientErr := requireClientError(t, err)
		if clientErr.Code != ErrorResponse {
			t.Fatalf("case %d: code = %q, want %q", caseIndex, clientErr.Code, ErrorResponse)
		}
	}
}

func TestObservationImageDecodedAndCarrierCleared(t *testing.T) {
	imageBytes := []byte{0x89, 'P', 'N', 'G', 0x00, 0x01, 0x02, 0xff}
	encoded := base64.StdEncoding.EncodeToString(imageBytes)
	body := fmt.Sprintf(`{"operation_id":"Pimage","observation":{"status":"complete","id":"O2","image":{"captured_at":"2026-01-01T00:00:00Z","width":32,"height":64,"media_type":"image/jpeg","read_only":true,"screen":{"width":1080,"height":2400,"rotation":1},"base64":"%s"}}}`, encoded)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK, body)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.Observe(context.Background(), &protocol.ObserveRequest{
		Reference: "O1",
	}, WithOperationID("Pimage"))
	if err != nil {
		t.Fatalf("Observe() error: %v", err)
	}
	if response.Image == nil {
		t.Fatal("observation image was not decoded")
	}
	if !bytes.Equal(response.Image.Data, imageBytes) {
		t.Fatal("decoded image bytes differ")
	}
	if response.Image.MediaType != "image/jpeg" || response.Image.Width != 32 || response.Image.Height != 64 {
		t.Fatal("decoded image metadata differs")
	}
	if response.Image.CapturedAt != "2026-01-01T00:00:00Z" || !response.Image.ReadOnly {
		t.Fatal("decoded image facts differ")
	}
	if response.Image.Screen == nil || response.Image.Screen.Rotation != 1 {
		t.Fatal("decoded image screen differs")
	}
	if response.Result == nil || response.Result.Observation == nil || response.Result.Observation.Image == nil {
		t.Fatal("structured image metadata is missing")
	}
	if response.Result.Observation.Image.Base64 != "" {
		t.Fatal("base64 carrier was not cleared from the structured result")
	}
}

func TestMalformedImageCarrierIsInvalidResponse(t *testing.T) {
	bodies := []string{
		`{"observation":{"status":"complete","image":{"width":32,"height":64,"media_type":"image/jpeg","base64":"!!!"}}}`,
		`{"observation":{"status":"complete","image":{"width":32,"height":64,"base64":"AAAA"}}}`,
		`{"observation":{"status":"complete","image":{"width":0,"height":64,"media_type":"image/jpeg","base64":"AAAA"}}}`,
		`{"observation":{"status":"complete","image":{"width":32,"height":0,"media_type":"image/jpeg","base64":"AAAA"}}}`,
	}
	var index atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		current := int(index.Add(1)) - 1
		if current >= len(bodies) {
			current = len(bodies) - 1
		}
		writeResponse(w, http.StatusOK, bodies[current])
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	for caseIndex := range bodies {
		response, err := client.Observe(context.Background(), &protocol.ObserveRequest{
			Reference: "O1",
		}, WithOperationID("Pbadimage"))
		if response != nil {
			t.Fatalf("case %d: malformed image produced a response", caseIndex)
		}
		clientErr := requireClientError(t, err)
		if clientErr.Code != ErrorResponse {
			t.Fatalf("case %d: code = %q, want %q", caseIndex, clientErr.Code, ErrorResponse)
		}
		if clientErr.HTTPStatus != http.StatusOK {
			t.Fatalf("case %d: HTTPStatus = %d, want 200", caseIndex, clientErr.HTTPStatus)
		}
		if clientErr.OperationID != "Pbadimage" {
			t.Fatalf("case %d: operation ID was not retained", caseIndex)
		}
	}
}

func TestObservationImageWithoutCarrierIsAbsent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK,
			`{"observation":{"status":"complete","image":{"width":32,"height":64,"media_type":"image/jpeg"}}}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.Observe(context.Background(), &protocol.ObserveRequest{
		Reference: "O1",
	})
	if err != nil {
		t.Fatalf("Observe() error: %v", err)
	}
	if response.Image != nil {
		t.Fatal("image without a base64 carrier was projected")
	}
	if response.Result.Observation.Image.Base64 != "" {
		t.Fatal("unexpected base64 carrier")
	}
}

// TestObservationTreeTriStateDecode pins the client as a transparent wire
// consumer: a missing complete-node state member restores the contract default,
// explicit null stays unknown, and explicit non-default values stay false/true.
// Re-encoding must omit only the known defaults and retain every null.
func TestObservationTreeTriStateDecode(t *testing.T) {
	const responseBody = `{"observation":{"status":"complete","id":"O1","tree":{` +
		`"format":"full","scope":"reported_visible_with_context","view":"compact",` +
		`"root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400],"children":[` +
		`{"ref":"n2","role":"text"},` +
		`{"ref":"n3","role":"text","bounds":null,` +
		`"enabled":null,"focused":null,"selected":null,"checked":null,"protected":null},` +
		`{"ref":"n4","role":"button",` +
		`"enabled":false,"focused":true,"selected":true,"checked":true,"protected":true}` +
		`]}}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK, responseBody)
	}))
	defer server.Close()

	response, err := newTestClient(t, server.URL).Status(context.Background(), "O1")
	if err != nil {
		t.Fatalf("Status() error: %v", err)
	}
	if response == nil || response.Result == nil || response.Result.Observation == nil ||
		response.Result.Observation.Tree == nil || response.Result.Observation.Tree.Full == nil ||
		response.Result.Observation.Tree.Full.Root == nil {
		t.Fatal("full observation tree was not decoded")
	}
	children := response.Result.Observation.Tree.Full.Root.Children
	if len(children) != 3 {
		t.Fatalf("child count = %d, want 3", len(children))
	}
	byRef := make(map[string]*protocol.ReadNode, len(children))
	for _, child := range children {
		byRef[child.Ref] = child
	}

	defaults := byRef["n2"]
	if defaults == nil || defaults.Bounds.Kind != protocol.GeometryHidden || defaults.Enabled == nil || !*defaults.Enabled {
		t.Fatal("missing enabled did not restore known true")
	}
	for name, value := range map[string]*bool{
		"focused": defaults.Focused, "selected": defaults.Selected,
		"checked": defaults.Checked, "protected": defaults.Protected,
	} {
		if value == nil || *value {
			t.Fatalf("missing %s did not restore known false", name)
		}
	}

	unknown := byRef["n3"]
	if unknown == nil || unknown.Bounds.Kind != protocol.GeometryUnknown || unknown.Enabled != nil || unknown.Focused != nil ||
		unknown.Selected != nil || unknown.Checked != nil || unknown.Protected != nil {
		t.Fatal("explicit null was not preserved as unknown")
	}

	explicit := byRef["n4"]
	if explicit == nil || explicit.Enabled == nil || *explicit.Enabled {
		t.Fatal("explicit enabled=false was not preserved")
	}
	for name, value := range map[string]*bool{
		"focused": explicit.Focused, "selected": explicit.Selected,
		"checked": explicit.Checked, "protected": explicit.Protected,
	} {
		if value == nil || !*value {
			t.Fatalf("explicit %s=true was not preserved", name)
		}
	}

	encoded, err := protocol.JSON(response.Result)
	if err != nil {
		t.Fatalf("protocol.JSON: %v", err)
	}
	text := string(encoded)
	if strings.Contains(text, "defaults") {
		t.Fatal("client re-encode emitted a defaults declaration")
	}
	for _, member := range []string{"bounds", "enabled", "focused", "selected", "checked", "protected"} {
		if !strings.Contains(text, `"`+member+`":null`) {
			t.Fatalf("explicit null %s was not retained: %s", member, text)
		}
	}
	defaultNode, err := protocol.JSON(defaults)
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range []string{"bounds", "enabled", "focused", "selected", "checked", "protected"} {
		if strings.Contains(string(defaultNode), `"`+member+`"`) {
			t.Fatalf("known default %s was not omitted: %s", member, defaultNode)
		}
	}
	if !strings.Contains(text, `"enabled":false`) {
		t.Fatalf("explicit enabled=false was not retained: %s", text)
	}
}

// TestTargetChangedKeepsDeliveredObservationAndRetry pins the client's error
// branch: a structured rejection may carry the new observation and the retry
// entry. The client performs exactly one request and never retries by itself.
func TestTargetChangedKeepsDeliveredObservationAndRetry(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		if request.URL.Path != "/api/act" {
			t.Errorf("path = %s, want /api/act", request.URL.Path)
		}
		if got := request.Header.Get(operationHeader); !strings.HasPrefix(got, "P") {
			t.Errorf("operation header = %q", got)
		}
		writeResponse(w, http.StatusConflict,
			`{"operation_id":"P7","operation_state":"finished","outcome":"not_executed","phase":"revalidate",`+
				`"observation":{"status":"complete","id":"O2","origin":"P1","revision":2,"tree":{`+
				`"format":"full","scope":"reported_visible_with_context","view":"compact",`+
				`"root":{"ref":"n1","role":"root","bounds":[0,0,1080,2400]}}},`+
				`"error":{"code":"target_changed","message":"目标元素已变化，本次未派发"},`+
				`"recovery":{"action":"check","call":{"tool":"observe","arguments":{"reference":"P1"}},"message":"Check the current screen without repeating the action."}}`)
	}))
	defer server.Close()

	response, err := newTestClient(t, server.URL).Act(context.Background(), &protocol.ActRequest{
		Reference: "O1",
		Operation: protocol.Operation{
			Type: string(protocol.ActionTap),
			Target: &protocol.Target{
				Ref: "n1", UseRef: true,
			},
		},
	}, WithOperationID("Pclient"))
	clientErr := requireClientError(t, err)
	if response == nil || response.Result == nil {
		t.Fatal("service rejection did not retain a response result")
	}
	if clientErr.Code != protocol.CodeTargetChanged || clientErr.HTTPStatus != http.StatusConflict {
		t.Fatalf("client error = %+v, want target_changed/409", clientErr)
	}
	if clientErr.Result != response.Result {
		t.Fatal("typed error and response do not share the decoded result")
	}
	if response.Result.Observation == nil || response.Result.Observation.ID != "O2" {
		t.Fatalf("delivered observation = %+v, want O2", response.Result.Observation)
	}
	if response.Result.Recovery == nil || response.Result.Recovery.Action != protocol.RecoveryActionCheck ||
		response.Result.Recovery.Call == nil || response.Result.Recovery.Call.Tool != "observe" ||
		response.Result.Recovery.Call.Arguments.Reference != "P1" {
		t.Fatalf("recovery = %+v, want check observe(P1)", response.Result.Recovery)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want exactly one (no automatic retry)", got)
	}
}

func TestOversizedResponseIsRejected(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		remaining := int64(maxResponseBytes + 1)
		chunk := bytes.Repeat([]byte("x"), 256<<10)
		for remaining > 0 {
			size := int64(len(chunk))
			if size > remaining {
				size = remaining
			}
			if _, err := w.Write(chunk[:size]); err != nil {
				return
			}
			remaining -= size
		}
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	response, err := client.Start(context.Background(), WithOperationID("Poversize"))
	if response != nil {
		t.Fatal("oversized response produced a response")
	}
	clientErr := requireClientError(t, err)
	if clientErr.Code != ErrorTooLarge {
		t.Fatalf("code = %q, want %q", clientErr.Code, ErrorTooLarge)
	}
	if clientErr.HTTPStatus != http.StatusOK {
		t.Fatalf("HTTPStatus = %d, want 200", clientErr.HTTPStatus)
	}
	if clientErr.OperationID != "Poversize" {
		t.Fatal("oversized response lost the operation ID")
	}
}

func TestContextCancellationRetainsOperation(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		close(started)
		<-release
	}))
	defer func() {
		close(release)
		server.Close()
	}()

	client := newTestClient(t, server.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	canceled := make(chan struct{})
	go func() {
		defer close(canceled)
		select {
		case <-started:
		case <-time.After(2 * time.Second):
		}
		cancel()
	}()

	response, err := client.Start(ctx, WithOperationID("Pcanceled"))
	<-canceled
	if response != nil {
		t.Fatal("canceled call produced a response")
	}
	clientErr := requireClientError(t, err)
	if !clientErr.Transport || clientErr.Code != ErrorTransport {
		t.Fatal("cancellation was not reported as a transport error")
	}
	if clientErr.OperationID != "Pcanceled" {
		t.Fatal("cancellation lost the operation ID")
	}
	if clientErr.HTTPStatus != 0 {
		t.Fatalf("HTTPStatus = %d, want 0", clientErr.HTTPStatus)
	}
}

func TestConfiguredTimeoutIsApplied(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		<-release
	}))
	defer func() {
		close(release)
		server.Close()
	}()

	client := newTestClient(t, server.URL, func(config *Config) {
		config.Timeout = 100 * time.Millisecond
	})
	begin := time.Now()
	response, err := client.Start(context.Background(), WithOperationID("Ptimeout"))
	elapsed := time.Since(begin)
	if response != nil {
		t.Fatal("timed out call produced a response")
	}
	clientErr := requireClientError(t, err)
	if !clientErr.Transport || clientErr.Code != ErrorTransport {
		t.Fatal("timeout was not reported as a transport error")
	}
	if clientErr.OperationID != "Ptimeout" {
		t.Fatal("timeout lost the operation ID")
	}
	if elapsed > 5*time.Second {
		t.Fatalf("call did not respect the configured deadline (elapsed %s)", elapsed)
	}
}

func TestRedirectIsNotFollowed(t *testing.T) {
	var targetHits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/api/start", func(w http.ResponseWriter, request *http.Request) {
		http.Redirect(w, request, "/target", http.StatusFound)
	})
	mux.HandleFunc("/target", func(w http.ResponseWriter, request *http.Request) {
		targetHits.Add(1)
		writeResponse(w, http.StatusOK, `{}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	shared := &http.Client{}
	client := newTestClient(t, server.URL, func(config *Config) {
		config.HTTPClient = shared
	})
	if shared.CheckRedirect != nil {
		t.Fatal("New mutated the caller-supplied HTTP client")
	}
	response, err := client.Start(context.Background(), WithOperationID("Predirect"))
	if response != nil {
		t.Fatal("redirect produced a response")
	}
	clientErr := requireClientError(t, err)
	if clientErr.Code != ErrorResponse {
		t.Fatalf("code = %q, want %q", clientErr.Code, ErrorResponse)
	}
	if clientErr.HTTPStatus != http.StatusFound {
		t.Fatalf("HTTPStatus = %d, want 302", clientErr.HTTPStatus)
	}
	if clientErr.OperationID != "Predirect" {
		t.Fatal("redirect lost the operation ID")
	}
	if targetHits.Load() != 0 {
		t.Fatal("redirect target was requested")
	}
}

func TestDiscoverBuildsInstance(t *testing.T) {
	healthCaptures := make(chan requestCapture, 1)
	statusCaptures := make(chan requestCapture, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, request *http.Request) {
		healthCaptures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK,
			fmt.Sprintf(`{"status":"ok","contract_version":"%s","service_instance_id":"instance-1","release_version":"0.1.0-dev"}`, protocol.ContractVersion))
	})
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, request *http.Request) {
		statusCaptures <- captureRequest(t, request)
		writeResponse(w, http.StatusOK,
			`{"can_start":false,"blocking_code":"device_unavailable","start_operation_id":"P1","session":{"origin":"P1","state":"ended","mode":"virtual","agent":"local-agent"},"cleanup":{"state":"unconfirmed","execution":"confirmed","tasks":"confirmed","recents":"not_applicable","display":"unconfirmed"}}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := newTestClient(t, server.URL)
	instance, err := client.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover() error: %v", err)
	}
	healthCapture := <-healthCaptures
	statusCapture := <-statusCaptures

	if healthCapture.method != http.MethodGet || healthCapture.path != "/health" {
		t.Fatal("health request did not use GET /health")
	}
	if healthCapture.headers.Get(authorizationHeader) != "" {
		t.Fatal("health request carried an Authorization header")
	}
	assertToolRequest(t, statusCapture, "/api/status")
	assertNoOperationHeader(t, statusCapture.headers)
	if statusCapture.body != "{}" {
		t.Fatalf("status body = %q, want {}", statusCapture.body)
	}

	if instance == nil {
		t.Fatal("Discover() returned a nil instance")
	}
	if instance.ContractVersion != protocol.ContractVersion || instance.ServiceInstanceID != "instance-1" ||
		instance.ReleaseVersion != "0.1.0-dev" {
		t.Fatal("discovered service identity differs")
	}
	if instance.CanStart {
		t.Fatal("instance reported can_start=true")
	}
	if instance.BlockingCode != "device_unavailable" {
		t.Fatalf("blocking code = %q", instance.BlockingCode)
	}
	if instance.StartOperationID != "P1" {
		t.Fatal("start operation ID was not decoded")
	}
	if instance.Session == nil || instance.Session.State != "ended" {
		t.Fatal("session was not decoded")
	}
	if instance.Cleanup == nil || instance.Cleanup.State != "unconfirmed" {
		t.Fatal("cleanup was not decoded")
	}
}

func TestDiscoverCanStart(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK,
			fmt.Sprintf(`{"status":"ok","contract_version":"%s","service_instance_id":"instance-2","release_version":"0.1.0-dev"}`, protocol.ContractVersion))
	})
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK, `{"can_start":true}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := newTestClient(t, server.URL)
	instance, err := client.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover() error: %v", err)
	}
	if !instance.CanStart {
		t.Fatal("instance did not report can_start=true")
	}
	if instance.BlockingCode != "" || instance.Session != nil || instance.Cleanup != nil {
		t.Fatal("healthy instance carried blocking facts")
	}
}

func TestDiscoverRejectsContractMismatch(t *testing.T) {
	var statusHits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK,
			`{"status":"ok","contract_version":"0","service_instance_id":"instance-1","release_version":"0.1.0-dev"}`)
	})
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, request *http.Request) {
		statusHits.Add(1)
		writeResponse(w, http.StatusOK, `{"can_start":true}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := newTestClient(t, server.URL)
	instance, err := client.Discover(context.Background())
	if instance != nil {
		t.Fatal("contract mismatch produced an instance")
	}
	clientErr := requireClientError(t, err)
	if clientErr.Code != protocol.CodeContractMismatch {
		t.Fatalf("code = %q, want %q", clientErr.Code, protocol.CodeContractMismatch)
	}
	if clientErr.OperationID != "" {
		t.Fatal("discovery error carried an operation ID")
	}
	if statusHits.Load() != 0 {
		t.Fatal("status was requested despite a contract mismatch")
	}
}

func TestDiscoverRejectsUnreadyHealth(t *testing.T) {
	var statusHits atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK,
			fmt.Sprintf(`{"status":"recovering","contract_version":"%s","service_instance_id":"instance-1","release_version":"0.1.0-dev"}`, protocol.ContractVersion))
	})
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, request *http.Request) {
		statusHits.Add(1)
		writeResponse(w, http.StatusOK, `{"can_start":true}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := newTestClient(t, server.URL)
	instance, err := client.Discover(context.Background())
	if instance != nil {
		t.Fatal("unready health produced an instance")
	}
	clientErr := requireClientError(t, err)
	if clientErr.Code != ErrorResponse {
		t.Fatalf("code = %q, want %q", clientErr.Code, ErrorResponse)
	}
	if statusHits.Load() != 0 {
		t.Fatal("status was requested despite unready health")
	}
}

func TestMalformedResponsesAreInvalid(t *testing.T) {
	bodies := []string{
		`not json`,
		`{"can_start":true}{"can_start":false}`,
		`null`,
		`[]`,
		``,
	}
	var index atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		current := int(index.Add(1)) - 1
		if current >= len(bodies) {
			current = len(bodies) - 1
		}
		writeResponse(w, http.StatusOK, bodies[current])
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	for caseIndex := range bodies {
		response, err := client.Status(context.Background(), "")
		if response != nil {
			t.Fatalf("case %d: malformed response was accepted", caseIndex)
		}
		clientErr := requireClientError(t, err)
		if clientErr.Code != ErrorResponse {
			t.Fatalf("case %d: code = %q, want %q", caseIndex, clientErr.Code, ErrorResponse)
		}
		if clientErr.HTTPStatus != http.StatusOK {
			t.Fatalf("case %d: HTTPStatus = %d, want 200", caseIndex, clientErr.HTTPStatus)
		}
	}
}

func TestNilOrUnencodableRequestsDoNotSend(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		hits.Add(1)
		writeResponse(w, http.StatusOK, `{}`)
	}))
	defer server.Close()

	client := newTestClient(t, server.URL)
	ctx := context.Background()
	calls := []struct {
		name             string
		invoke           func() (*Response, error)
		retainsOperation bool
	}{
		{"observe-nil", func() (*Response, error) { return client.Observe(ctx, nil) }, true},
		{"snap-nil", func() (*Response, error) { return client.Snap(ctx, nil) }, true},
		{"snap-empty", func() (*Response, error) { return client.Snap(ctx, &protocol.SnapRequest{}) }, true},
		{"act-nil", func() (*Response, error) { return client.Act(ctx, nil) }, true},
		{"app-nil", func() (*Response, error) { return client.App(ctx, nil) }, true},
		{"notify-nil", func() (*Response, error) { return client.Notify(ctx, nil) }, true},
		{"shell-nil", func() (*Response, error) { return client.Shell(ctx, nil) }, true},
		{"inspect-nil", func() (*Response, error) { return client.Inspect(ctx, nil) }, false},
		{"diagnose-nil", func() (*Response, error) { return client.Diagnose(ctx, nil) }, false},
		{"end-empty", func() (*Response, error) { return client.End(ctx, "") }, true},
		{"keepalive-empty", func() (*Response, error) { return client.Keepalive(ctx, "") }, true},
	}
	for _, call := range calls {
		t.Run(call.name, func(t *testing.T) {
			response, err := call.invoke()
			if response != nil {
				t.Fatal("caller-side rejection produced a response")
			}
			clientErr := requireClientError(t, err)
			if clientErr.Code != protocol.CodeInvalidRequest {
				t.Fatalf("code = %q, want %q", clientErr.Code, protocol.CodeInvalidRequest)
			}
			if clientErr.Transport {
				t.Fatal("caller-side rejection was reported as transport")
			}
			if call.retainsOperation {
				if !validOperationID(clientErr.OperationID) {
					t.Fatal("work tool did not retain its preallocated operation ID")
				}
			} else if clientErr.OperationID != "" {
				t.Fatal("read-only tool reported an operation ID")
			}
		})
	}
	if hits.Load() != 0 {
		t.Fatalf("caller-side rejections reached the service %d times", hits.Load())
	}
}

func TestResponseReadFailureIsTransport(t *testing.T) {
	var attempts atomic.Int32
	httpClient := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		attempts.Add(1)
		return &http.Response{
			StatusCode:    http.StatusOK,
			Header:        make(http.Header),
			Body:          failingReadCloser{},
			ContentLength: -1,
		}, nil
	})}
	client, err := New(Config{
		BaseURL:    "http://127.0.0.1:1",
		AgentToken: testToken,
		HTTPClient: httpClient,
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	response, err := client.Start(context.Background(), WithOperationID("Preadfail"))
	if response != nil {
		t.Fatal("read failure produced a response")
	}
	clientErr := requireClientError(t, err)
	if !clientErr.Transport || clientErr.Code != ErrorTransport {
		t.Fatal("read failure was not reported as a transport error")
	}
	if clientErr.HTTPStatus != 0 {
		t.Fatalf("HTTPStatus = %d, want 0", clientErr.HTTPStatus)
	}
	if clientErr.OperationID != "Preadfail" {
		t.Fatal("read failure lost the operation ID")
	}
	if attempts.Load() != 1 {
		t.Fatalf("attempts = %d, want exactly 1", attempts.Load())
	}
	if strings.Contains(clientErr.Error(), "read failure with non-identifying detail") {
		t.Fatal("error text exposed the raw read error")
	}
}

type failingReadCloser struct{}

func (failingReadCloser) Read([]byte) (int, error) {
	return 0, errors.New("read failure with non-identifying detail")
}

func (failingReadCloser) Close() error { return nil }

func TestNewValidatesConfig(t *testing.T) {
	client, err := New(Config{BaseURL: "http://example.com/", AgentToken: testToken})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	if client.baseURL != "http://example.com" {
		t.Fatalf("baseURL = %q, want trailing slash trimmed", client.baseURL)
	}
	if client.timeout != defaultTimeout {
		t.Fatalf("timeout = %s, want default %s", client.timeout, defaultTimeout)
	}
	if client.httpClient.CheckRedirect == nil {
		t.Fatal("default client does not block redirects")
	}
	if err := client.httpClient.CheckRedirect(nil, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatal("default client does not use ErrUseLastResponse")
	}

	pathClient, err := New(Config{BaseURL: "http://example.com/base/", AgentToken: testToken})
	if err != nil {
		t.Fatalf("New() path error: %v", err)
	}
	if pathClient.baseURL != "http://example.com/base" {
		t.Fatalf("baseURL = %q, want trimmed base path", pathClient.baseURL)
	}

	timeoutClient, err := New(Config{
		BaseURL:    "http://example.com",
		AgentToken: testToken,
		Timeout:    5 * time.Second,
	})
	if err != nil {
		t.Fatalf("New() timeout error: %v", err)
	}
	if timeoutClient.timeout != 5*time.Second {
		t.Fatalf("timeout = %s, want 5s", timeoutClient.timeout)
	}

	invalid := []Config{
		{BaseURL: "", AgentToken: testToken},
		{BaseURL: "example.com", AgentToken: testToken},
		{BaseURL: "ftp://example.com", AgentToken: testToken},
		{BaseURL: "http://", AgentToken: testToken},
		{BaseURL: "http:///path", AgentToken: testToken},
		{BaseURL: "http://user:pass@example.com", AgentToken: testToken},
		{BaseURL: "http://example.com?query=1", AgentToken: testToken},
		{BaseURL: "http://example.com?", AgentToken: testToken},
		{BaseURL: "http://example.com#fragment", AgentToken: testToken},
		{BaseURL: "http://example.com#", AgentToken: testToken},
	}
	for index, config := range invalid {
		if _, err := New(config); err == nil {
			t.Fatalf("case %d: New accepted an invalid configuration", index)
		}
	}
	if _, err := New(Config{BaseURL: "http://example.com"}); err == nil {
		t.Fatal("New accepted an empty agent token")
	}
}

func TestCallerHTTPClientIsNotMutated(t *testing.T) {
	shared := &http.Client{}
	if _, err := New(Config{
		BaseURL:    "http://example.com",
		AgentToken: testToken,
		HTTPClient: shared,
	}); err != nil {
		t.Fatalf("New() error: %v", err)
	}
	if shared.CheckRedirect != nil {
		t.Fatal("New mutated the caller-supplied HTTP client")
	}
}

// TestAutoRecoveryOverHTTP proves the typed client decodes the top-level
// zero-dispatch recovery marker of an accepted action, including the
// coordinate-only shape with no refs, keeps it absent on a rejected
// revalidation, and rejects a malformed marker as an invalid response.
func TestAutoRecoveryOverHTTP(t *testing.T) {
	actRequest := &protocol.ActRequest{
		Reference: "O1",
		Operation: protocol.Operation{
			Type:   "text",
			Target: &protocol.Target{UseRef: true, Ref: "n12"},
			Text:   "probe",
		},
	}
	t.Run("accepted action carries the marker", func(t *testing.T) {
		source := &protocol.Result{
			OperationID: "Pautorec",
			Outcome:     "executed",
			TextInput: &protocol.TextInputView{
				Write: protocol.TextInputExecuted, Submit: protocol.TextInputExecuted,
			},
			AutoRecovery: &protocol.AutoRecoveryView{
				Strategy:     protocol.AutoRecoveryTextRebind,
				OriginalRef:  "n12",
				RecoveredRef: "n31",
				Attempts:     2,
			},
		}
		body, err := protocol.JSON(source)
		if err != nil {
			t.Fatalf("encode service result: %v", err)
		}
		if !bytes.Contains(body, []byte(`"auto_recovery"`)) {
			t.Fatalf("service encoding lost auto_recovery: %s", body)
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			writeResponse(w, http.StatusOK, string(body))
		}))
		defer server.Close()

		client := newTestClient(t, server.URL)
		response, err := client.Act(context.Background(), actRequest, WithOperationID("Pautorec"))
		if err != nil {
			t.Fatalf("Act() error: %v", err)
		}
		if response.Result == nil || response.Result.AutoRecovery == nil {
			t.Fatal("client dropped auto_recovery")
		}
		if *response.Result.AutoRecovery != *source.AutoRecovery {
			t.Fatalf("auto_recovery = %+v, want %+v",
				*response.Result.AutoRecovery, *source.AutoRecovery)
		}
		if response.Result.TextInput == nil ||
			*response.Result.TextInput != *source.TextInput {
			t.Fatalf("text_input = %+v", response.Result.TextInput)
		}
	})

	t.Run("scroll rebind carries the marker", func(t *testing.T) {
		source := &protocol.Result{
			OperationID: "Pscroll",
			Outcome:     "executed",
			AutoRecovery: &protocol.AutoRecoveryView{
				Strategy:     protocol.AutoRecoveryScrollRebind,
				OriginalRef:  "n12",
				RecoveredRef: "n31",
				Attempts:     1,
			},
		}
		body, err := protocol.JSON(source)
		if err != nil {
			t.Fatalf("encode service result: %v", err)
		}
		if !bytes.Contains(body, []byte(`"strategy":"scroll_rebind"`)) {
			t.Fatalf("service encoding lost scroll_rebind: %s", body)
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			writeResponse(w, http.StatusOK, string(body))
		}))
		defer server.Close()

		client := newTestClient(t, server.URL)
		response, err := client.Act(context.Background(), actRequest, WithOperationID("Pscroll"))
		if err != nil {
			t.Fatalf("Act() error: %v", err)
		}
		if response.Result == nil || response.Result.AutoRecovery == nil {
			t.Fatal("client dropped scroll_rebind auto_recovery")
		}
		if *response.Result.AutoRecovery != *source.AutoRecovery {
			t.Fatalf("auto_recovery = %+v, want %+v",
				*response.Result.AutoRecovery, *source.AutoRecovery)
		}
		if response.Result.AutoRecovery.Strategy != protocol.AutoRecoveryScrollRebind ||
			response.Result.AutoRecovery.OriginalRef != "n12" ||
			response.Result.AutoRecovery.RecoveredRef != "n31" ||
			response.Result.AutoRecovery.Attempts != 1 {
			t.Fatalf("scroll rebind fields changed: %+v", *response.Result.AutoRecovery)
		}
	})

	t.Run("coordinate retry omits both refs", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			writeResponse(w, http.StatusOK,
				`{"operation_id":"Pautorec","outcome":"executed",`+
					`"auto_recovery":{"strategy":"transient_retry","attempts":2}}`)
		}))
		defer server.Close()

		client := newTestClient(t, server.URL)
		response, err := client.Act(context.Background(), actRequest, WithOperationID("Pautorec"))
		if err != nil {
			t.Fatalf("Act() error: %v", err)
		}
		recovery := response.Result.AutoRecovery
		if recovery == nil || recovery.Strategy != protocol.AutoRecoveryTransientRetry ||
			recovery.Attempts != 2 ||
			recovery.OriginalRef != "" || recovery.RecoveredRef != "" {
			t.Fatalf("coordinate auto_recovery = %+v", recovery)
		}
	})

	t.Run("rejected revalidation keeps unified details and no marker", func(t *testing.T) {
		source := &protocol.Result{
			OperationID:    "Prevalid",
			OperationState: "finished",
			Outcome:        "not_executed",
			TextInput: &protocol.TextInputView{
				Write: protocol.TextInputNotExecuted, Submit: protocol.TextInputNotExecuted,
			},
			Error: &protocol.Error{
				Code:    protocol.CodeTargetChanged,
				Message: "目标所在结构已变化，本次未派发；请先读新 O 或按 recovery 重新定位",
				Details: map[string]any{
					"reason": "lineage_changed",
					"candidates": []map[string]any{{
						"ref":        "n31",
						"relation":   "competing",
						"executable": true,
					}},
					"blocking_refs": []string{"n57"},
				},
			},
		}
		body, err := protocol.JSON(source)
		if err != nil {
			t.Fatalf("encode service result: %v", err)
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			writeResponse(w, http.StatusConflict, string(body))
		}))
		defer server.Close()

		client := newTestClient(t, server.URL)
		response, err := client.Act(context.Background(), actRequest, WithOperationID("Prevalid"))
		if response == nil {
			t.Fatal("structured revalidation failure dropped the response")
		}
		clientErr := requireClientError(t, err)
		if clientErr.Code != protocol.CodeTargetChanged ||
			clientErr.HTTPStatus != http.StatusConflict ||
			clientErr.Result == nil || clientErr.Result.Error == nil {
			t.Fatalf("structured failure changed: %+v", clientErr)
		}
		if response.Result.AutoRecovery != nil {
			t.Fatalf("rejected revalidation invented auto_recovery: %+v", response.Result.AutoRecovery)
		}
		details := clientErr.Result.Error.Details
		if details["reason"] != "lineage_changed" {
			t.Fatalf("details[\"reason\"] = %#v, want \"lineage_changed\"", details["reason"])
		}
		for _, removed := range []string{"phase", "kind", "original_ref", "changed_ref", "recovery_attempted"} {
			if _, exists := details[removed]; exists {
				t.Fatalf("removed target_changed detail %q present: %#v", removed, details)
			}
		}
		blocking, ok := details["blocking_refs"].([]any)
		if !ok || len(blocking) != 1 || blocking[0] != "n57" {
			t.Fatalf("blocking_refs = %#v", details["blocking_refs"])
		}
		candidates, ok := details["candidates"].([]any)
		if !ok || len(candidates) != 1 {
			t.Fatalf("candidates = %#v", details["candidates"])
		}
		requireClientCandidate(t, candidates[0], "n31", "competing", true, nil)
	})

	t.Run("rejected revalidation decodes slimmed scroll target_changed", func(t *testing.T) {
		source := &protocol.Result{
			OperationID:    "Pscrollbad",
			OperationState: "finished",
			Outcome:        "not_executed",
			Error: &protocol.Error{
				Code:    protocol.CodeTargetChanged,
				Message: "滚动容器区域已变化，本次未派发；请先读新 O 或按 recovery 重新定位",
				Details: map[string]any{
					"reason": "scroll_scope_changed",
				},
			},
		}
		body, err := protocol.JSON(source)
		if err != nil {
			t.Fatalf("encode service result: %v", err)
		}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			writeResponse(w, http.StatusConflict, string(body))
		}))
		defer server.Close()

		client := newTestClient(t, server.URL)
		response, err := client.Act(context.Background(), actRequest, WithOperationID("Pscrollbad"))
		if response == nil {
			t.Fatal("structured revalidation failure dropped the response")
		}
		clientErr := requireClientError(t, err)
		if clientErr.Code != protocol.CodeTargetChanged || clientErr.Result == nil ||
			clientErr.Result.Error == nil {
			t.Fatalf("structured failure changed: %+v", clientErr)
		}
		if response.Result.AutoRecovery != nil {
			t.Fatalf("rejected revalidation invented auto_recovery: %+v", response.Result.AutoRecovery)
		}
		if got := clientErr.Result.Error.Details["reason"]; got != "scroll_scope_changed" {
			t.Fatalf("reason = %#v, want scroll_scope_changed", got)
		}
		if len(clientErr.Result.Error.Details) != 1 {
			t.Fatalf("details = %#v, want only reason", clientErr.Result.Error.Details)
		}
	})

	t.Run("malformed marker is an invalid response", func(t *testing.T) {
		bodies := []string{
			`{"operation_id":"Pbad","outcome":"executed","auto_recovery":{"strategy":"transient_retry","attempts":0}}`,
			`{"operation_id":"Pbad","outcome":"executed","auto_recovery":{"strategy":"","attempts":2}}`,
			`{"operation_id":"Pbad","outcome":"executed","auto_recovery":{"strategy":"transient_retry"}}`,
			`{"operation_id":"Pbad","outcome":"executed","auto_recovery":null}`,
			`{"operation_id":"Pbad","outcome":"executed","auto_recovery":{"strategy":"transient_retry","attempts":2,"future":true}}`,
			`{"operation_id":"Pbad","outcome":"executed","auto_recovery":{"strategy":"transient_retry","original_ref":null,"attempts":2}}`,
			`{"operation_id":"Pbad","outcome":"executed","auto_recovery":{"strategy":"scroll_rebind","original_ref":"n12","attempts":2}}`,
			`{"operation_id":"Pbad","outcome":"executed","auto_recovery":{"strategy":"scroll_rebind","recovered_ref":"n31","attempts":2}}`,
			`{"operation_id":"Pbad","outcome":"executed","auto_recovery":{"strategy":"scroll_rebind","original_ref":"n12","recovered_ref":"n31","attempts":0}}`,
		}
		var index atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
			current := int(index.Add(1)) - 1
			if current >= len(bodies) {
				current = len(bodies) - 1
			}
			writeResponse(w, http.StatusOK, bodies[current])
		}))
		defer server.Close()

		client := newTestClient(t, server.URL)
		for caseIndex := range bodies {
			response, err := client.Act(context.Background(), actRequest, WithOperationID("Pbad"))
			if response != nil {
				t.Fatalf("case %d: invalid marker produced a response", caseIndex)
			}
			clientErr := requireClientError(t, err)
			if clientErr.Code != ErrorResponse {
				t.Fatalf("case %d: code = %q, want %q", caseIndex, clientErr.Code, ErrorResponse)
			}
		}
	})
}

// recordingDeadlineTransport captures the wait budget the client attached to
// one outgoing request before the server sees it.
type recordingDeadlineTransport struct {
	next     http.RoundTripper
	deadline chan time.Duration
}

func (t recordingDeadlineTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if at, ok := request.Context().Deadline(); ok {
		t.deadline <- time.Until(at)
	} else {
		t.deadline <- 0
	}
	return t.next.RoundTrip(request)
}

func testClientWithDeadline(t *testing.T, baseURL string, configure ...func(*Config)) (*Client, chan time.Duration) {
	t.Helper()
	deadline := make(chan time.Duration, 4)
	configure = append(configure, func(config *Config) {
		config.HTTPClient = &http.Client{
			Transport: recordingDeadlineTransport{next: http.DefaultTransport, deadline: deadline},
		}
	})
	return newTestClient(t, baseURL, configure...), deadline
}

// TestShellWaitBudgetDerivesFromRequestTimeout proves an implicit client
// timeout is widened to the managed shell's own budget while other tools keep
// the 90s default.
func TestShellWaitBudgetDerivesFromRequestTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK, `{"outcome":"executed"}`)
	}))
	defer server.Close()

	client, deadline := testClientWithDeadline(t, server.URL)
	if _, err := client.Shell(context.Background(), &protocol.ShellRequest{
		Reference: "O1", Command: "sleep 5", TimeoutSeconds: 5, HasTimeoutSeconds: true,
	}); err != nil {
		t.Fatalf("Shell: %v", err)
	}
	if got := <-deadline; got < 150*time.Second || got > 160*time.Second {
		t.Fatalf("shell wait = %v, want about 155s", got)
	}

	if _, err := client.Observe(context.Background(), &protocol.ObserveRequest{Reference: "O1"}); err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if got := <-deadline; got < 80*time.Second || got > 95*time.Second {
		t.Fatalf("observe wait = %v, want about 90s", got)
	}
}

// TestExplicitClientTimeoutWinsForShell proves a configured timeout is never
// widened, even for a long managed shell.
func TestExplicitClientTimeoutWinsForShell(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		writeResponse(w, http.StatusOK, `{"outcome":"executed"}`)
	}))
	defer server.Close()

	client, deadline := testClientWithDeadline(t, server.URL, func(config *Config) {
		config.Timeout = 2 * time.Second
	})
	if _, err := client.Shell(context.Background(), &protocol.ShellRequest{
		Reference: "O1", Command: "sleep 5", TimeoutSeconds: 120, HasTimeoutSeconds: true,
	}); err != nil {
		t.Fatalf("Shell: %v", err)
	}
	if got := <-deadline; got > 3*time.Second || got < time.Second {
		t.Fatalf("explicit wait = %v, want about 2s", got)
	}
}

func TestSnapCropBoundToRequest(t *testing.T) {
	good := snapJPEG(t, 20, 40)
	for _, tc := range []struct {
		name, args, crop string
		data             []byte
		ok               bool
	}{
		{"node", `"node":"n2"`, `,"crop":[0,30,20,70]`, good, true},
		{"preset", `"region":"middle"`, `,"crop":[0,30,20,70]`, good, true},
		{"rect", `"region":[0,0,20,40]`, `,"crop":[0,0,20,40]`, good, true},
		{"wrong_origin", `"region":[0,0,20,40]`, `,"crop":[0,1,20,41]`, good, false},
		{"wrong_preset", `"region":"top"`, `,"crop":[0,1,20,41]`, good, false},
		{"missing", `"node":"n2"`, "", good, false},
		{"extra", "", `,"crop":[0,30,20,70]`, good, false},
		{"wrong_size", `"node":"n2"`, `,"crop":[0,30,20,71]`, good, false},
		{"wrong_jpeg", `"node":"n2"`, `,"crop":[0,30,20,70]`, snapJPEG(t, 20, 39), false},
		{"short_jpeg", `"node":"n2"`, `,"crop":[0,30,20,70]`, good[:len(good)-8], false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := fmt.Sprintf(`{"operation_id":"Pc","image":{"captured_at":"2026-12-24T09:08:13+08:00","width":20,"height":40,"media_type":"image/jpeg","read_only":true,"screen":{"width":20,"height":100,"rotation":1}%s,"base64":%q}}`, tc.crop, base64.StdEncoding.EncodeToString(tc.data))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeResponse(w, 200, body) }))
			defer server.Close()
			if tc.args != "" {
				tc.args = "," + tc.args
			}
			req, e := protocol.DecodeSnap([]byte(`{"reference":"O1"` + tc.args + "}"))
			if e != nil {
				t.Fatal(e)
			}
			out, err := newTestClient(t, server.URL).Snap(t.Context(), req, WithOperationID("Pc"))
			if (err == nil) != tc.ok {
				t.Fatalf("accepted=%v, err=%v", err == nil, err)
			}
			if tc.ok && (out.Image == nil || out.Image.Crop == nil || out.Result.Image.Crop == nil || *out.Image.Crop != *out.Result.Image.Crop || out.Result.Image.Base64 != "" || !bytes.Equal(out.Image.Data, good)) {
				t.Fatal("carrier mismatch")
			}
		})
	}
}

func TestActAssumeAction(t *testing.T) {
	captures := make(chan requestCapture, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captures <- captureRequest(t, r)
		writeResponse(w, http.StatusOK, `{"operation_id":"Passume","outcome":"executed","warnings":[{"code":"action_assumed","refs":["n1"]}]}`)
	}))
	defer server.Close()
	op := protocol.Operation{Type: "long_press", Target: &protocol.Target{UseRef: true, Ref: "n1"}, HasAssumeAction: true, AssumeAction: true}
	res, err := newTestClient(t, server.URL).Act(context.Background(), &protocol.ActRequest{Reference: "O1", Operation: op}, WithOperationID("Passume"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains((<-captures).body, `"assume_action":true`) || len(res.Result.Warnings) != 1 || res.Result.Warnings[0].Code != "action_assumed" {
		t.Fatal("missing assumption")
	}
}

func TestActUncertainErrorDelivery(t *testing.T) {
	for _, status := range []int{409, 504} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			code := "action_result_uncertain"
			if status == 409 {
				code = "text_result_uncertain"
			}
			writeResponse(w, status, fmt.Sprintf(`{"operation_id":"Pact","outcome":"uncertain","warnings":[{"code":"action_completion_unknown"}],"observation":{"status":"complete","id":"O2","image":{"base64":"AQID","media_type":"image/jpeg","width":1,"height":1},"quality":{"state":"unstable","samples":13,"stop_reason":"max_samples"}},"error":{"code":%q,"message":"unknown"}}`, code))
		}))
		response, err := newTestClient(t, server.URL).Act(context.Background(), &protocol.ActRequest{Reference: "O1", Image: true, Operation: protocol.Operation{Type: "key", Key: "BACK"}}, WithOperationID("Pact"))
		server.Close()
		if err == nil || response == nil || response.Image == nil || len(response.Image.Data) != 3 || response.Result == nil || response.Result.Observation == nil || response.Result.Observation.Image == nil || response.Result.Observation.Image.Base64 != "" || response.Result.Observation.ID != "O2" || len(response.Result.Warnings) != 1 || response.Result.Error == nil {
			t.Errorf("status=%d err=%v", status, err)
		}
	}
}

func TestStatusWithRequestAndWaitMS(t *testing.T) {
	var requests atomic.Int32
	var seenBody atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		body, _ := io.ReadAll(r.Body)
		seenBody.Store(string(body))
		writeResponse(w, http.StatusOK, `{"can_start":true}`)
	}))
	defer server.Close()

	c := newTestClient(t, server.URL)
	resp, err := c.StatusWithRequest(context.Background(), &protocol.StatusRequest{
		Reference: "P7", HasRef: true, WaitMS: 5000, HasWaitMS: true,
	})
	if err != nil || resp == nil || resp.Result == nil || resp.Result.CanStart == nil || !*resp.Result.CanStart {
		t.Fatalf("StatusWithRequest failed: resp=%+v err=%v", resp, err)
	}
	if requests.Load() != 1 || seenBody.Load() != `{"reference":"P7","wait_ms":5000}` {
		t.Fatalf("requests=%d body=%v", requests.Load(), seenBody.Load())
	}

	// Explicit wait_ms=0 stays present on the wire.
	_, err = c.StatusWithRequest(context.Background(), &protocol.StatusRequest{
		WaitMS: 0, HasWaitMS: true,
	})
	if err != nil || seenBody.Load() != `{"wait_ms":0}` {
		t.Fatalf("explicit 0 body=%v err=%v", seenBody.Load(), err)
	}

	// O reference with positive wait_ms fails locally without sending HTTP.
	before := requests.Load()
	_, err = c.StatusWithRequest(context.Background(), &protocol.StatusRequest{
		Reference: "O1", HasRef: true, WaitMS: 1, HasWaitMS: true,
	})
	clientErr := requireClientError(t, err)
	if clientErr.Code != protocol.CodeInvalidRequest || clientErr.MayHaveSent || requests.Load() != before {
		t.Fatalf("O+wait_ms clientErr=%+v requests=%d", clientErr, requests.Load())
	}
}

func TestClientMayHaveSentDistinction(t *testing.T) {
	// Pre-send encode rejection -> MayHaveSent == false.
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		writeResponse(w, http.StatusOK, `not-json`)
	}))
	defer server.Close()

	c := newTestClient(t, server.URL)
	_, err := c.Act(context.Background(), &protocol.ActRequest{}, WithOperationID("Ppresend"))
	clientErr := requireClientError(t, err)
	if clientErr.MayHaveSent || hits.Load() != 0 {
		t.Fatalf("pre-send error marked MayHaveSent=%v hits=%d", clientErr.MayHaveSent, hits.Load())
	}

	// Pre-cancelled context before Do -> MayHaveSent == false.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = c.Act(ctx, &protocol.ActRequest{
		Reference: "O1", Operation: protocol.Operation{Type: "key", Key: "BACK"},
	}, WithOperationID("Pcancelled"))
	clientErr = requireClientError(t, err)
	if clientErr.MayHaveSent || hits.Load() != 0 {
		t.Fatalf("pre-cancelled error marked MayHaveSent=%v hits=%d", clientErr.MayHaveSent, hits.Load())
	}

	// Bad JSON after send -> MayHaveSent == true.
	_, err = c.Act(context.Background(), &protocol.ActRequest{
		Reference: "O1", Operation: protocol.Operation{Type: "key", Key: "BACK"},
	}, WithOperationID("Pbadjson"))
	clientErr = requireClientError(t, err)
	if !clientErr.MayHaveSent || clientErr.Code != ErrorResponse || hits.Load() != 1 {
		t.Fatalf("bad JSON error = %+v hits=%d", clientErr, hits.Load())
	}

	// Oversized response after send -> MayHaveSent == true.
	bigServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		chunk := bytes.Repeat([]byte("a"), 256<<10)
		for range (maxResponseBytes/(256<<10)) + 1 {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer bigServer.Close()
	_, err = newTestClient(t, bigServer.URL).Act(context.Background(), &protocol.ActRequest{
		Reference: "O1", Operation: protocol.Operation{Type: "key", Key: "BACK"},
	}, WithOperationID("Ptoobig"))
	clientErr = requireClientError(t, err)
	if !clientErr.MayHaveSent || clientErr.Code != ErrorTooLarge {
		t.Fatalf("oversized error = %+v", clientErr)
	}
}
