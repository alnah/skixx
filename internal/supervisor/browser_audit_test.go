//go:build !windows

package supervisor_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/supervisor"
)

type recordingAudit struct {
	mu     sync.Mutex
	events []audit.Event
	err    error
}

func (recorder *recordingAudit) Record(_ context.Context, event audit.Event) error {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.err != nil {
		return recorder.err
	}
	recorder.events = append(recorder.events, event)
	return nil
}

func (recorder *recordingAudit) snapshot() []audit.Event {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	return append([]audit.Event(nil), recorder.events...)
}

func TestServerAuditRecordsMethodsWithoutSensitiveData(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	recorder := &recordingAudit{}
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": newBrowserTestConnection()})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		Policy:                   browser.ReadOnlyRequestPolicy(),
		Audit:                    recorder,
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	decodeBrowserResult[supervisor.BrowserStatusResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserStart,
		supervisor.BrowserStartParams{Scope: "local", Profile: "research"}, headers,
	))
	decodeBrowserResult[supervisor.BrowserPageResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserOpen,
		supervisor.BrowserOpenParams{ProfileName: "research", URL: "https://example.test/page?token=secret"}, headers,
	))
	decodeBrowserResult[supervisor.BrowserStatusResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserStatus,
		supervisor.BrowserStatusParams{Scope: "local", Profile: "research"}, headers,
	))

	events := recorder.snapshot()
	if len(events) == 0 {
		t.Fatal("audit events empty")
	}
	foundOpen := false
	for _, event := range events {
		if event.Action == "open" {
			foundOpen = true
			if event.Profile != "research" || event.Host != "example.test" || event.Mode != "readonly" {
				t.Fatalf("open event = %#v", event)
			}
			if strings.Contains(event.URL, "token") || strings.Contains(event.URL, "secret") {
				t.Fatalf("open event URL leaked query: %q", event.URL)
			}
		}
		if strings.Contains(event.URL, "token") || strings.Contains(event.Reason, "secret") {
			t.Fatalf("audit event leaked sensitive data: %#v", event)
		}
	}
	if !foundOpen {
		t.Fatal("open audit event missing")
	}
}

func TestServerPolicyDenialAndApprovalAreWireErrors(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	recorder := &recordingAudit{}
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": newBrowserTestConnection()})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		Policy:                   browser.ReadOnlyRequestPolicy(),
		Audit:                    recorder,
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserInput,
		supervisor.BrowserInputParams{Selector: "input", Text: "secret"}, headers)
	if reply.Error == nil || reply.Error.Code != supervisor.CodePolicyDenied {
		t.Fatalf("input readonly reply = %#v, want policy_denied", reply.Error)
	}
	if launcher.calls != 0 {
		t.Fatalf("launcher calls = %d, want 0 for policy denial", launcher.calls)
	}
	found := false
	for _, event := range recorder.snapshot() {
		if event.Action == "input" && event.Decision == "deny" {
			found = true
		}
	}
	if !found {
		t.Fatal("policy denial event missing")
	}

	approvalRecorder := &recordingAudit{}
	_, approvalServer := newBrowserTestServer(t, supervisor.ServerOptions{
		Policy:                   browser.ApprovalRequestPolicy().WithCriticalActions(browser.ActionInput),
		Audit:                    approvalRecorder,
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	reply = callBrowserServer(t, approvalServer, supervisor.MethodBrowserInput,
		supervisor.BrowserInputParams{Selector: "input", Text: "secret"}, headers)
	if reply.Error == nil || reply.Error.Code != supervisor.CodeApprovalRequired {
		t.Fatalf("input approval reply = %#v, want approval_required", reply.Error)
	}
}

func TestServerAuditFailureFailClosedAndSafeMethodsAvailable(t *testing.T) {
	recorder := &recordingAudit{err: audit.ErrUnavailable}
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": newBrowserTestConnection()})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		Policy:                   browser.ReadOnlyRequestPolicy(),
		Audit:                    recorder,
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	cwd, dirs := browserTestStateDirs(t)
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	auditFailures := []struct {
		method string
		params any
	}{
		{method: supervisor.MethodBrowserStart, params: supervisor.BrowserStartParams{Scope: "local", Profile: "research"}},
		{
			method: supervisor.MethodBrowserOpen,
			params: supervisor.BrowserOpenParams{ProfileName: "research", URL: "https://example.test/page"},
		},
		{
			method: supervisor.MethodBrowserMetadata,
			params: supervisor.BrowserMetadataParams{URL: "https://example.test/page"},
		},
		{
			method: supervisor.MethodBrowserScreenshot,
			params: supervisor.BrowserScreenshotParams{URL: "https://example.test/page", Path: "out"},
		},
		{
			method: supervisor.MethodBrowserPDF,
			params: supervisor.BrowserPDFParams{URL: "https://example.test/page", Path: "out"},
		},
		{
			method: supervisor.MethodBrowserClick,
			params: supervisor.BrowserInteractionParams{Selector: "button"},
		},
		{
			method: supervisor.MethodBrowserInput,
			params: supervisor.BrowserInputParams{Selector: "input", Text: "secret"},
		},
		{
			method: supervisor.MethodBrowserDownload,
			params: supervisor.BrowserDownloadParams{Selector: "a", Path: "out"},
		},
		{
			method: supervisor.MethodBrowserConnect,
			params: supervisor.BrowserConnectParams{HostPort: "127.0.0.1:9222"},
		},
	}
	for _, item := range auditFailures {
		reply := callBrowserServer(t, httpServer, item.method, item.params, headers)
		if reply.Error == nil || reply.Error.Code != supervisor.CodeAuditUnavailable {
			t.Fatalf("%s audit failure reply = %#v, want audit_unavailable", item.method, reply.Error)
		}
	}
	if launcher.calls != 0 {
		t.Fatalf("launcher calls = %d, want 0 on audit failure", launcher.calls)
	}

	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStatus,
		supervisor.BrowserStatusParams{Scope: "local", Profile: "research"}, headers)
	if reply.Error != nil {
		t.Fatalf("status with audit failure error = %#v, want warning path success", reply.Error)
	}
}

func TestServerConnectPolicyDeniedReadonly(t *testing.T) {
	recorder := &recordingAudit{}
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connector := newBrowserTestConnector(nil)
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		Policy:                   browser.ReadOnlyRequestPolicy(),
		Audit:                    recorder,
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	cwd, dirs := browserTestStateDirs(t)
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserConnect,
		map[string]any{"host_port": "127.0.0.1:9222"}, headers)
	if reply.Error == nil || reply.Error.Code != supervisor.CodePolicyDenied {
		t.Fatalf("connect readonly reply = %#v, want policy_denied", reply.Error)
	}
}
