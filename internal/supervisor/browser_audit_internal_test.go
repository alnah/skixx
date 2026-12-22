package supervisor

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/browser"
)

func TestAuditSubjectForMapsEveryMethod(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		params     any
		wantAction string
		wantScope  string
		wantHost   string
		wantPolicy browser.Action
	}{
		{
			name: "start", method: MethodBrowserStart,
			params:     BrowserStartParams{Scope: "local", Profile: "work"},
			wantAction: "start", wantScope: "local",
		},
		{
			name: "stop", method: MethodBrowserStop,
			params:     BrowserStopParams{Scope: "global", Profile: "work"},
			wantAction: "stop", wantScope: "global",
		},
		{
			name: "status", method: MethodBrowserStatus,
			params:     BrowserStatusParams{Scope: "auto", Profile: "work"},
			wantAction: "status", wantScope: "auto",
		},
		{
			name: "prune", method: MethodBrowserPrune,
			params:     BrowserMaintenanceParams{Profile: "work"},
			wantAction: "prune",
		},
		{
			name: "reap", method: MethodBrowserReap,
			params:     BrowserMaintenanceParams{Profile: "work"},
			wantAction: "reap",
		},
		{
			name: "open", method: MethodBrowserOpen,
			params:     BrowserOpenParams{ProfileName: "work", URL: "https://example.test/page"},
			wantAction: "open", wantHost: "example.test", wantPolicy: browser.ActionOpen,
		},
		{
			name: "pages", method: MethodBrowserPages,
			params:     BrowserSessionParams{ProfileName: "work"},
			wantAction: "pages",
		},
		{
			name: "switch", method: MethodBrowserSwitch,
			params:     BrowserSelectionParams{ProfileName: "work", PageID: "page-1"},
			wantAction: "switch",
		},
		{
			name: "close page", method: MethodBrowserClosePage,
			params:     BrowserSelectionParams{ProfileName: "work", PageID: "page-1"},
			wantAction: "close_page",
		},
		{
			name: "click", method: MethodBrowserClick,
			params:     BrowserInteractionParams{ProfileName: "work", Host: "example.test"},
			wantAction: "click", wantHost: "example.test", wantPolicy: browser.ActionClick,
		},
		{
			name: "input", method: MethodBrowserInput,
			params:     BrowserInputParams{ProfileName: "work", Host: "example.test"},
			wantAction: "input", wantHost: "example.test", wantPolicy: browser.ActionInput,
		},
		{
			name: "wait", method: MethodBrowserWait,
			params:     BrowserWaitParams{ProfileName: "work"},
			wantAction: "wait",
		},
		{
			name: "accessibility", method: MethodBrowserAccessibility,
			params:     BrowserAccessibilityParams{ProfileName: "work"},
			wantAction: "accessibility",
		},
		{
			name: "challenge", method: MethodBrowserChallenge,
			params:     BrowserChallengeParams{ProfileName: "work"},
			wantAction: "challenge",
		},
		{
			name: "download", method: MethodBrowserDownload,
			params:     BrowserDownloadParams{ProfileName: "work", Host: "example.test"},
			wantAction: "download", wantHost: "example.test", wantPolicy: browser.ActionDownload,
		},
		{
			name: "screenshot", method: MethodBrowserScreenshot,
			params:     BrowserScreenshotParams{URL: "https://example.test/img"},
			wantAction: "screenshot", wantHost: "example.test", wantPolicy: browser.ActionScreenshot,
		},
		{
			name: "pdf", method: MethodBrowserPDF,
			params:     BrowserPDFParams{URL: "https://example.test/doc"},
			wantAction: "pdf", wantHost: "example.test", wantPolicy: browser.ActionPDF,
		},
		{
			name: "metadata", method: MethodBrowserMetadata,
			params:     BrowserMetadataParams{URL: "https://example.test/meta"},
			wantAction: "metadata", wantHost: "example.test",
		},
		{
			name: "connect", method: MethodBrowserConnect,
			params:     BrowserConnectParams{Scope: "global", HostPort: "127.0.0.1:9222"},
			wantAction: "connect", wantScope: "global", wantHost: "127.0.0.1", wantPolicy: browser.ActionConnect,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params, err := json.Marshal(tt.params)
			if err != nil {
				t.Fatalf("marshal params: %v", err)
			}
			subject := auditSubjectFor(Call{Method: tt.method, Params: params})
			if subject.action != tt.wantAction || subject.scope != tt.wantScope || subject.host != tt.wantHost {
				t.Fatalf("auditSubjectFor() = %#v, want action=%q scope=%q host=%q",
					subject, tt.wantAction, tt.wantScope, tt.wantHost)
			}
			if subject.policy != tt.wantPolicy || subject.hasPolicy != (tt.wantPolicy != "") {
				t.Fatalf("auditSubjectFor() policy = (%q, %v), want (%q, %v)",
					subject.policy, subject.hasPolicy, tt.wantPolicy, tt.wantPolicy != "")
			}
		})
	}
}

func TestAuditHelpersHandleMalformedAndDelimitedInputs(t *testing.T) {
	if got := hostFromURLForAudit("%zz"); got != "" {
		t.Fatalf("hostFromURLForAudit(malformed) = %q, want empty", got)
	}
	if got := hostFromURLForAudit("https://example.test:8443/path"); got != "example.test" {
		t.Fatalf("hostFromURLForAudit(valid) = %q, want example.test", got)
	}
	if got := hostFromHostPortForAudit("127.0.0.1:9222"); got != "127.0.0.1" {
		t.Fatalf("hostFromHostPortForAudit(valid) = %q, want 127.0.0.1", got)
	}
	if got := hostFromHostPortForAudit("[::1]"); got != "::1" {
		t.Fatalf("hostFromHostPortForAudit(bracketed) = %q, want ::1", got)
	}

	cases := []struct {
		err  error
		want string
	}{
		{err: browser.ErrPolicyDenied, want: "policy_denied"},
		{err: browser.ErrApprovalRequired, want: "approval_required"},
		{err: audit.ErrUnavailable, want: "audit_unavailable"},
		{err: errors.New("other"), want: "method_failed"},
	}
	for _, tc := range cases {
		if got := auditErrorReason(tc.err); got != tc.want {
			t.Errorf("auditErrorReason(%v) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
