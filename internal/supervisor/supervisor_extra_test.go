//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package supervisor

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func TestRequestMetadataValidationBranches(t *testing.T) {
	if _, err := absoluteHeaderPath("cwd", ""); err == nil {
		t.Fatal("absoluteHeaderPath(empty) error = nil, want error")
	}
	if _, err := absoluteHeaderPath("cwd", "bad\npath"); err == nil {
		t.Fatal("absoluteHeaderPath(newline) error = nil, want error")
	}
	if _, err := absoluteHeaderPath("cwd", "relative"); err == nil {
		t.Fatal("absoluteHeaderPath(relative) error = nil, want error")
	}
	if got, err := absoluteHeaderPath("cwd", " /tmp/../tmp "); err != nil || got != "/tmp" {
		t.Fatalf("absoluteHeaderPath(valid) = (%q, %v), want /tmp", got, err)
	}
	if _, err := resolveStateDirs(requestMetadata{}); err == nil {
		t.Fatal("resolveStateDirs(empty) error = nil, want error")
	}
	if _, err := resolveClientPath("/tmp", " "); err == nil {
		t.Fatal("resolveClientPath(blank path) error = nil, want error")
	}
	if _, err := resolveClientPath("/tmp", "bad\x00path"); err == nil {
		t.Fatal("resolveClientPath(NUL) error = nil, want error")
	}
	if got, err := resolveClientPath("/tmp", "/abs/path"); err != nil || got != "/abs/path" {
		t.Fatalf("resolveClientPath(abs) = (%q, %v), want /abs/path", got, err)
	}
	if got, err := resolveClientPath("/tmp", "rel/path"); err != nil || got != "/tmp/rel/path" {
		t.Fatalf("resolveClientPath(rel) = (%q, %v), want /tmp/rel/path", got, err)
	}
}

func TestServerLifecycleAndBrowserErrors(t *testing.T) {
	server := NewServer(ServerOptions{Token: "token", BrowserIsolation: browser.IsolationContainer})
	server.closed.Store(true)
	if report, err := server.ReapWithOptions(context.Background(), browser.ReapOptions{}); err != nil || len(report.Decisions) != 0 {
		t.Fatalf("ReapWithOptions(closed) = (%#v, %v), want empty nil", report, err)
	}
	if _, err := server.reapContainerProfile(context.Background(), requestMetadata{}, "work", browser.ReapOptions{}); err == nil {
		t.Fatal("reapContainerProfile(invalid metadata) error = nil, want error")
	}
	if _, err := server.reapContainerProfile(context.Background(), validMetadata(), "work", browser.ReapOptions{}); err != nil {
		t.Fatalf("reapContainerProfile(closed) error = %v, want nil", err)
	}

	server = NewServer(ServerOptions{
		Token:            "token",
		BrowserIsolation: browser.IsolationContainer,
		ManagerFactory: func(browser.ManagerOptions) *browser.ProfileManager {
			return nil
		},
	})
	if err := server.useBrowserProfile(validMetadata(), "work", false, func(*browser.PersistentService) error {
		return nil
	}); err == nil {
		t.Fatal("useBrowserProfile(nil manager) error = nil, want error")
	}

	server = NewServer(ServerOptions{Token: "token", BrowserIsolation: browser.IsolationHost})
	server.newBrowserService = func(browser.PersistentServiceOptions) *browser.PersistentService {
		return nil
	}
	if err := server.useBrowserProfile(validMetadata(), "", false, func(*browser.PersistentService) error {
		return nil
	}); err == nil {
		t.Fatal("useBrowserProfile(nil service) error = nil, want error")
	}
	if err := server.useBrowserProfile(requestMetadata{}, "", false, func(*browser.PersistentService) error {
		return nil
	}); err == nil {
		t.Fatal("useBrowserProfile(invalid metadata) error = nil, want error")
	}
	server.closed.Store(true)
	if err := server.useBrowserProfile(validMetadata(), "", false, func(*browser.PersistentService) error {
		return nil
	}); err == nil || !strings.Contains(err.Error(), "daemon closing") {
		t.Fatalf("useBrowserProfile(closed) error = %v, want daemon closing", err)
	}
}

func TestBrowserHandlerValidationAndReapErrors(t *testing.T) {
	server := &Server{browserIsolation: browser.IsolationContainer}
	ctx := context.Background()
	handlers := []struct {
		name string
		raw  string
		run  func() error
	}{
		{"connect", `{}`, func() error {
			_, err := server.handleBrowserConnect(ctx, requestMetadata{}, json.RawMessage(`{}`))
			return err
		}},
		{"open", `{}`, func() error {
			_, err := server.handleBrowserOpen(ctx, requestMetadata{}, json.RawMessage(`{}`))
			return err
		}},
		{"download selector", `{"selector":" "}`, func() error {
			_, err := server.handleBrowserDownload(ctx, validMetadata(), json.RawMessage(`{"selector":" "}`))
			return err
		}},
		{"download path", `{"selector":"a","path":"out"}`, func() error {
			_, err := server.handleBrowserDownload(ctx, requestMetadata{}, json.RawMessage(`{"selector":"a","path":"out"}`))
			return err
		}},
		{"pdf path", `{"path":"out"}`, func() error {
			_, err := server.handleBrowserPDF(ctx, requestMetadata{}, json.RawMessage(`{"path":"out"}`))
			return err
		}},
		{"prune", `{}`, func() error {
			_, err := server.handleBrowserPrune(ctx, requestMetadata{}, json.RawMessage(`{}`))
			return err
		}},
		{"reap", `{}`, func() error {
			_, err := server.handleBrowserReap(ctx, requestMetadata{}, json.RawMessage(`{}`))
			return err
		}},
	}
	for _, tt := range handlers {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); err == nil {
				t.Fatal("handler error = nil, want error")
			}
		})
	}

	report := newBrowserReapReport(BrowserMaintenanceResult{
		Report: BrowserMaintenanceReport{ClosedPages: 1, RemovedProxies: 2},
		Decisions: []BrowserMaintenanceDecision{{
			Action: "close", Reason: "stale", Scope: "local", ProfileName: "work",
			ContainerID: "id", PID: 42, Owned: true, AgeMS: 10,
		}},
	})
	if report.ClosedPages != 1 || len(report.Decisions) != 1 || report.Decisions[0].Age <= 0 {
		t.Fatalf("newBrowserReapReport() = %#v, want converted report", report)
	}
}

func TestClientWorkingDirectoryAndCanceledCalls(t *testing.T) {
	client := NewClient(ClientOptions{WorkingDir: "bad\npath"})
	if err := client.callBrowserWithoutHeaders(context.Background(), MethodBrowserStatus, BrowserStatusParams{}, nil); err == nil {
		t.Fatal("callBrowserWithoutHeaders(invalid working dir) error = nil, want error")
	}
	client = NewClient(ClientOptions{WorkingDir: t.TempDir(), StateDirs: browser.StateDirs{Local: "bad\x00path"}})
	if _, err := client.browserHeaders(true); err == nil {
		t.Fatal("browserHeaders(NUL state dir) error = nil, want error")
	}
	client = NewClient(ClientOptions{WorkingDir: t.TempDir(), StateDirs: browser.StateDirs{Global: "bad\npath"}})
	if _, err := client.browserHeaders(true); err == nil {
		t.Fatal("browserHeaders(newline global dir) error = nil, want error")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client = NewClient(ClientOptions{WorkingDir: t.TempDir()})
	if err := client.callBrowserWithoutHeaders(ctx, MethodBrowserStatus, BrowserStatusParams{}, nil); err == nil {
		t.Fatal("callBrowserWithoutHeaders(canceled) error = nil, want error")
	}
	if err := client.callBrowserWithHeaders(ctx, MethodBrowserStatus, BrowserStatusParams{}, nil, false); err == nil {
		t.Fatal("callBrowserWithHeaders(canceled) error = nil, want error")
	}
	if _, err := client.Prune(ctx, browser.MaintenanceOptions{}); err == nil {
		t.Fatal("Prune(canceled) error = nil, want error")
	}
	if _, err := client.ReapAll(ctx, browser.ReapOptions{}); err == nil {
		t.Fatal("ReapAll(canceled) error = nil, want error")
	}
}

func validMetadata() requestMetadata {
	return requestMetadata{
		CWD:            "/tmp",
		LocalStateDir:  "/tmp/local-state",
		GlobalStateDir: "/tmp/global-state",
	}
}
