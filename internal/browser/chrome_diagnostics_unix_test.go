//go:build !windows

package browser_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/alnah/skixx/internal/browser"
)

func TestChromeLauncherReportsStderrAndSandboxHint(t *testing.T) {
	t.Setenv("ROD_NO_SANDBOX", "")
	script := filepath.Join(t.TempDir(), "chrome-sandbox-fail.sh")
	content := "#!/bin/sh\n" +
		"echo 'Failed to move to new namespace: Operation not permitted' >&2\n" +
		"exit 2\n"
	//nolint:gosec // Test fixture must be executable to launch as a fake engine.
	if err := os.WriteFile(script, []byte(content), 0o700); err != nil {
		t.Fatalf("write fake Chrome script: %v", err)
	}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		Engine: browser.EngineChrome,
		StateDirs: browser.StateDirs{
			Local: t.TempDir(), Global: t.TempDir(),
		},
		BrowserBin: script,
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })

	_, err := service.Start(context.Background(), browser.StartRequest{Scope: "local"})
	if !errors.Is(err, browser.ErrBrowserMissing) {
		t.Fatalf("Start() error = %v, want ErrBrowserMissing", err)
	}
	message := err.Error()
	if !strings.Contains(message, "Operation not permitted") {
		t.Fatalf("Start() error = %q, want Chrome stderr diagnostic", message)
	}
	if strings.Contains(message, "ROD_NO_SANDBOX=1") {
		t.Fatalf("Start() error = %q, want hint outside message", message)
	}
	if hint := diagnosticHint(err); !strings.Contains(hint, "ROD_NO_SANDBOX=1") {
		t.Fatalf("Start() hint = %q, want ROD_NO_SANDBOX=1 hint", hint)
	}
}

func TestChromeCDPConnectionClosedAddsSandboxHint(t *testing.T) {
	url := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		_, _, _ = conn.Read(ctx)
		_ = conn.CloseNow()
	})
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineChrome)
	if err != nil {
		t.Fatalf("Factory(chrome) error = %v", err)
	}
	connector, err := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineChrome,
		Policy: browser.InteractiveRequestPolicy(),
	})
	if err != nil {
		t.Fatalf("NewPersistentConnector(chrome) error = %v", err)
	}
	rawConnection, err := connector.ConnectBrowser(context.Background(), url)
	if err != nil {
		t.Fatalf("ConnectBrowser(chrome) error = %v", err)
	}
	connection, ok := rawConnection.(moliTestConnection)
	if !ok {
		t.Fatalf("Chrome connection type = %T, missing capability methods", rawConnection)
	}
	t.Cleanup(func() { _ = connection.Disconnect(context.Background()) })

	_, openErr := connection.OpenPage(context.Background(), browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test/page",
	})
	if openErr == nil {
		t.Fatal("OpenPage() error = nil, want CDP closed error")
	}
	if !errors.Is(openErr, browser.ErrEngineUnavailable) {
		t.Fatalf("OpenPage() error = %v, want ErrEngineUnavailable", openErr)
	}
	if strings.Contains(openErr.Error(), "ROD_NO_SANDBOX=1") {
		t.Fatalf("OpenPage() error = %q, want hint outside message", openErr)
	}
	if hint := diagnosticHint(openErr); !strings.Contains(hint, "ROD_NO_SANDBOX=1") {
		t.Fatalf("OpenPage() hint = %q, want ROD_NO_SANDBOX=1 hint", hint)
	}
}
