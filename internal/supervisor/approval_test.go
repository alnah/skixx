package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/browser"
)

const approvalTestToken = "approval-test-token"

func TestApprovalTokenBindsMethodParamsAndExpiry(t *testing.T) {
	secret := "daemon-token"
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	call := Call{Method: MethodBrowserInput, Params: json.RawMessage(`{"selector":"input"}`)}
	token := approvalTokenFor(secret, call.Method, call.Params, now.Add(approvalTokenTTL))
	call.ApprovalToken = token
	if !validApprovalToken(secret, call, now) {
		t.Fatal("validApprovalToken() = false, want true")
	}
	changedMethod := call
	changedMethod.Method = MethodBrowserOpen
	if validApprovalToken(secret, changedMethod, now) {
		t.Fatal("token valid for another method")
	}
	changedParams := call
	changedParams.Params = json.RawMessage(`{"selector":"other"}`)
	if validApprovalToken(secret, changedParams, now) {
		t.Fatal("token valid for other params")
	}
	changedToken := call
	changedToken.ApprovalToken = token + "0"
	if validApprovalToken(secret, changedToken, now) {
		t.Fatal("altered token valid")
	}
	if validApprovalToken(secret, call, now.Add(approvalTokenTTL+time.Second)) {
		t.Fatal("expired token valid")
	}
	future := Call{Method: call.Method, Params: call.Params}
	future.ApprovalToken = approvalTokenFor(secret, call.Method, call.Params, now.Add(approvalTokenTTL+time.Second))
	if validApprovalToken(secret, future, now) {
		t.Fatal("overlong token valid")
	}
}

func TestClientApprovalRetriesOnceWithToken(t *testing.T) {
	var requests int
	var approval audit.ApprovalRequest
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		var call Call
		if err := json.NewDecoder(request.Body).Decode(&call); err != nil {
			t.Fatalf("decode call: %v", err)
		}
		if requests == 1 {
			return replyResponse(`{"error":{"code":"approval_required","message":"approval"}}`), nil
		}
		if !validApprovalToken(approvalTestToken, call, time.Now()) {
			return replyResponse(`{"error":{"code":"approval_required","message":"invalid token"}}`), nil
		}
		return replyResponse(`{"result":{}}`), nil
	})
	client := NewClient(ClientOptions{
		Approver: approverFunc(func(_ context.Context, request audit.ApprovalRequest) error {
			approval = request
			return nil
		}),
		HTTPClient: &http.Client{Transport: transport},
	})
	client.endpoint = &Endpoint{Token: approvalTestToken}
	err := client.callWithParamsLocked(context.Background(), MethodBrowserInput, map[string]string{
		"selector": "input", "profile_name": "research", "host": "example.org",
	}, nil)
	if err != nil {
		t.Fatalf("callWithParamsLocked() error = %v", err)
	}
	if requests != 2 {
		t.Fatalf("requests = %d, want 2", requests)
	}
	if approval.Action != "input" || approval.Method != MethodBrowserInput ||
		approval.Profile != "research" || approval.Host != "example.org" {
		t.Fatalf("approval = %#v", approval)
	}
}

func TestClientApprovalStopsOnDenialNonTTYAndSecondFailure(t *testing.T) {
	tests := []struct {
		name      string
		approve   error
		wantCalls int
		wantErr   error
	}{
		{name: "denied", approve: audit.ErrApprovalDenied, wantCalls: 1, wantErr: audit.ErrApprovalDenied},
		{name: "non tty", approve: audit.ErrApprovalNotTTY, wantCalls: 1, wantErr: audit.ErrApprovalNotTTY},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			client := NewClient(ClientOptions{
				Approver: approverFunc(func(context.Context, audit.ApprovalRequest) error { return tt.approve }),
				HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
					calls++
					return replyResponse(`{"error":{"code":"approval_required","message":"approval"}}`), nil
				})},
			})
			client.endpoint = &Endpoint{Token: approvalTestToken}
			err := client.callWithParamsLocked(
				context.Background(), MethodBrowserInput, map[string]string{"selector": "input"}, nil,
			)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if calls != tt.wantCalls {
				t.Fatalf("calls = %d, want %d", calls, tt.wantCalls)
			}
		})
	}

	calls := 0
	client := NewClient(ClientOptions{
		Approver: approverFunc(func(context.Context, audit.ApprovalRequest) error { return nil }),
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			calls++
			return replyResponse(`{"error":{"code":"approval_required","message":"approval"}}`), nil
		})},
	})
	client.endpoint = &Endpoint{Token: approvalTestToken}
	err := client.callWithParamsLocked(
		context.Background(), MethodBrowserInput, map[string]string{"selector": "input"}, nil,
	)
	if !errors.Is(err, browser.ErrApprovalRequired) {
		t.Fatalf("second approval error = %v, want approval required", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want exactly 2", calls)
	}
}

func TestClientWithoutApproverReturnsApprovalRequired(t *testing.T) {
	client := NewClient(ClientOptions{
		HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			return replyResponse(`{"error":{"code":"approval_required","message":"approval"}}`), nil
		})},
	})
	client.endpoint = &Endpoint{Token: approvalTestToken}
	err := client.callWithParamsLocked(context.Background(), MethodBrowserInput, nil, nil)
	if !errors.Is(err, browser.ErrApprovalRequired) {
		t.Fatalf("error = %v, want approval required", err)
	}
}

type approverFunc func(context.Context, audit.ApprovalRequest) error

func (fn approverFunc) Approve(ctx context.Context, request audit.ApprovalRequest) error {
	return fn(ctx, request)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func replyResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestServerApprovalTokenGrantsAndAuditsApproved(t *testing.T) {
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	recorder := &approvalAudit{}
	server := NewServer(ServerOptions{
		Token:  approvalTestToken,
		Clock:  func() time.Time { return now },
		Policy: browser.ApprovalRequestPolicy().WithCriticalActions(browser.ActionInput),
		Audit:  recorder,
	})
	calls := 0
	server.handlers[MethodBrowserInput] = func(
		ctx context.Context, _ requestMetadata, _ json.RawMessage,
	) (json.RawMessage, error) {
		calls++
		if !browser.ApprovalGranted(ctx) {
			t.Error("approved token did not mark dispatch context")
		}
		return json.RawMessage(`{"ok":true}`), nil
	}
	httpServer := newApprovalHTTPServer(t, server)
	params := rawApprovalParams(t, BrowserInputParams{Selector: "input", Host: "example.org", ProfileName: "research"})
	call := Call{Method: MethodBrowserInput, Params: params}
	call.ApprovalToken = approvalTokenFor(approvalTestToken, call.Method, call.Params, now.Add(time.Second))

	reply := postApprovalCall(t, httpServer, call)
	if reply.Error != nil || calls != 1 {
		t.Fatalf("valid approval reply=%#v calls=%d", reply, calls)
	}
	found := false
	for _, event := range recorder.snapshot() {
		if event.Result == "approved" && event.Decision == "approved" {
			found = true
		}
	}
	if !found {
		t.Fatalf("audit events = %#v, want approved decision", recorder.snapshot())
	}
}

func TestServerApprovalTokenRejectsReplay(t *testing.T) {
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	server := NewServer(ServerOptions{
		Token: approvalTestToken, Clock: func() time.Time { return now },
		Policy: browser.ApprovalRequestPolicy().WithCriticalActions(browser.ActionInput),
	})
	calls := 0
	server.handlers[MethodBrowserInput] = func(
		context.Context, requestMetadata, json.RawMessage,
	) (json.RawMessage, error) {
		calls++
		return json.RawMessage(`{"ok":true}`), nil
	}
	httpServer := newApprovalHTTPServer(t, server)
	params := rawApprovalParams(t, BrowserInputParams{Selector: "input", Host: "example.org"})
	call := Call{
		Method: MethodBrowserInput, Params: params,
		ApprovalToken: approvalTokenFor(approvalTestToken, MethodBrowserInput, params, now.Add(time.Second)),
	}
	if reply := postApprovalCall(t, httpServer, call); reply.Error != nil || calls != 1 {
		t.Fatalf("first approval reply=%#v calls=%d", reply, calls)
	}
	reply := postApprovalCall(t, httpServer, call)
	if reply.Error == nil || reply.Error.Code != CodeApprovalRequired || calls != 1 {
		t.Fatalf("replayed approval reply=%#v calls=%d", reply, calls)
	}
}

func TestServerApprovalTokenRejectsInvalidOrExpired(t *testing.T) {
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	server := NewServer(ServerOptions{
		Token:  approvalTestToken,
		Clock:  func() time.Time { return now },
		Policy: browser.ApprovalRequestPolicy().WithCriticalActions(browser.ActionInput),
	})
	calls := 0
	server.handlers[MethodBrowserInput] = func(
		ctx context.Context, _ requestMetadata, _ json.RawMessage,
	) (json.RawMessage, error) {
		calls++
		if !browser.ApprovalGranted(ctx) {
			t.Error("approved token did not mark dispatch context")
		}
		return json.RawMessage(`{"ok":true}`), nil
	}
	httpServer := newApprovalHTTPServer(t, server)
	params := rawApprovalParams(t, BrowserInputParams{Selector: "input"})
	valid := approvalTokenFor(approvalTestToken, MethodBrowserInput, params, now.Add(time.Second))
	tests := []struct {
		name  string
		token string
	}{
		{name: "missing", token: ""},
		{name: "altered", token: valid + "0"},
		{name: "expired", token: approvalTokenFor(approvalTestToken, MethodBrowserInput, params, now.Add(-time.Second))},
		{name: "future", token: approvalTokenFor(
			approvalTestToken, MethodBrowserInput, params, now.Add(approvalTokenTTL+time.Second),
		)},
		{name: "other params", token: approvalTokenFor(
			approvalTestToken, MethodBrowserInput,
			rawApprovalParams(t, BrowserInputParams{Selector: "other"}), now.Add(time.Second),
		)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := calls
			reply := postApprovalCall(t, httpServer, Call{
				Method: MethodBrowserInput, Params: params, ApprovalToken: tt.token,
			})
			if reply.Error == nil || reply.Error.Code != CodeApprovalRequired {
				t.Fatalf("reply = %#v, want approval_required", reply)
			}
			if calls != before {
				t.Fatalf("handler called for invalid token")
			}
		})
	}
}

type approvalAudit struct {
	events []audit.Event
}

func (recorder *approvalAudit) Record(_ context.Context, event audit.Event) error {
	recorder.events = append(recorder.events, event)
	return nil
}

func (recorder *approvalAudit) snapshot() []audit.Event {
	return append([]audit.Event(nil), recorder.events...)
}

func rawApprovalParams(t *testing.T, value any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal params: %v", err)
	}
	return data
}

func newApprovalHTTPServer(t *testing.T, server *Server) *httptest.Server {
	t.Helper()
	httpServer := httptest.NewServer(server.Handler())
	t.Cleanup(httpServer.Close)
	t.Cleanup(func() { _ = server.Close() })
	return httpServer
}

func postApprovalCall(t *testing.T, httpServer *httptest.Server, call Call) Reply {
	t.Helper()
	data, err := json.Marshal(call)
	if err != nil {
		t.Fatalf("marshal call: %v", err)
	}
	request, err := http.NewRequestWithContext(
		context.Background(), http.MethodPost, httpServer.URL+CallPath, strings.NewReader(string(data)),
	)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+approvalTestToken)
	response, err := httpServer.Client().Do(request)
	if err != nil {
		t.Fatalf("post request: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	var reply Reply
	if err := json.NewDecoder(response.Body).Decode(&reply); err != nil {
		t.Fatalf("decode reply: %v", err)
	}
	return reply
}

func TestApprovalTokenMalformedForms(t *testing.T) {
	now := time.Now()
	if _, ok := approvalTokenExpiry("secret", Call{Method: "m", ApprovalToken: "no-dot"}, now); ok {
		t.Fatal("approvalTokenExpiry(no dot) ok = true, want false")
	}
	if _, ok := approvalTokenExpiry("secret", Call{Method: "m", ApprovalToken: "bad.signature"}, now); ok {
		t.Fatal("approvalTokenExpiry(non-numeric expiry) ok = true, want false")
	}
}
