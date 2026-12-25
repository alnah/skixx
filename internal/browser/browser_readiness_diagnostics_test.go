//go:build !windows

package browser_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
)

const chromeDiagnosticMarker = "chrome launch stderr marker"

func diagnosticHint(err error) string {
	var provider interface{ Hint() string }
	if errors.As(err, &provider) {
		return provider.Hint()
	}
	return ""
}

type probeFailureConnection struct {
	pingErr     error
	probeErr    error
	pings       int
	probes      int
	disconnects int
}

func (connection *probeFailureConnection) Ping(context.Context) error {
	connection.pings++
	return connection.pingErr
}

func (connection *probeFailureConnection) ValidateReady(context.Context) error {
	connection.probes++
	return connection.probeErr
}

func (connection *probeFailureConnection) Close(context.Context) error {
	return nil
}

func (connection *probeFailureConnection) Disconnect(context.Context) error {
	connection.disconnects++
	return nil
}

func TestPersistentServiceStartValidatesPageReadinessBeforeRunning(t *testing.T) {
	dirs := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	connection := &probeFailureConnection{
		probeErr: errors.New("enable network domain: read CDP message: unexpected EOF"),
	}
	launcher := &validationLauncher{
		result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242},
	}
	terminatedPID := 0
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		Engine:    browser.EngineChrome,
		StateDirs: dirs,
		Launcher:  launcher,
		Connector: validationConnector{connection: connection},
		TerminateProcess: func(pid int) error {
			terminatedPID = pid
			return nil
		},
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })

	_, err := service.Start(context.Background(), browser.StartRequest{Scope: "local", Profile: "m1"})
	if !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("Start(unusable page probe) error = %v, want ErrEngineUnavailable", err)
	}
	if connection.probes != 1 {
		t.Fatalf("ValidateReady calls = %d, want 1 before reporting running", connection.probes)
	}
	if connection.pings != 0 {
		t.Fatalf("Ping calls = %d, want 0 when ValidateReady is available", connection.pings)
	}
	if terminatedPID != 4242 {
		t.Fatalf("terminated PID = %d, want 4242", terminatedPID)
	}
	if connection.disconnects != 1 {
		t.Fatalf("Disconnect calls = %d, want 1 on failed validation", connection.disconnects)
	}
	if hint := diagnosticHint(err); !strings.Contains(hint, "ROD_NO_SANDBOX=1") {
		t.Fatalf("Start(unusable page probe) hint = %q, want sandbox hint", hint)
	}
	if _, statErr := os.Stat(filepath.Join(dirs.Local, "state.json")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("state after failed page probe error = %v, want no state", statErr)
	}
}

func connectChromeReadinessConnection(
	t *testing.T,
	url string,
	policy browser.RequestPolicy,
) browser.BrowserConnection {
	t.Helper()
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineChrome)
	if err != nil {
		t.Fatalf("Factory(chrome) error = %v", err)
	}
	connector, err := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineChrome,
		Policy: policy,
	})
	if err != nil {
		t.Fatalf("NewPersistentConnector(chrome) error = %v", err)
	}
	connection, err := connector.ConnectBrowser(context.Background(), url)
	if err != nil {
		t.Fatalf("ConnectBrowser(chrome) error = %v", err)
	}
	t.Cleanup(func() { _ = connection.Disconnect(context.Background()) })
	return connection
}

type readinessProbe interface {
	ValidateReady(context.Context) error
}

func TestChromeValidateReadyConfiguresPageDomain(t *testing.T) {
	server := startFakeMoliServer(t)
	connection := connectChromeReadinessConnection(
		t, server.url, browser.InteractiveRequestPolicy(),
	)
	probe, ok := connection.(readinessProbe)
	if !ok {
		t.Fatalf("Chrome connection %T has no ValidateReady method", connection)
	}
	if err := probe.ValidateReady(context.Background()); err != nil {
		t.Fatalf("ValidateReady() error = %v, want nil", err)
	}
	for _, method := range []string{
		"Browser.getVersion",
		"Target.createTarget",
		"Network.enable",
		"Page.enable",
		"Target.closeTarget",
	} {
		if server.commandCount(method) == 0 {
			t.Fatalf("ValidateReady() did not call %s", method)
		}
	}
}

func TestChromeValidateReadyReportsNetworkEnableFailure(t *testing.T) {
	server := startFakeMoliServerWith(t, func(server *fakeMoliServer) {
		server.dropMethod = "Network.enable"
	})
	connection := connectChromeReadinessConnection(
		t, server.url, browser.InteractiveRequestPolicy(),
	)
	probe, ok := connection.(readinessProbe)
	if !ok {
		t.Fatalf("Chrome connection %T has no ValidateReady method", connection)
	}
	err := probe.ValidateReady(context.Background())
	if !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("ValidateReady(Network.enable failure) error = %v, want ErrEngineUnavailable", err)
	}
	if strings.Contains(err.Error(), "ROD_NO_SANDBOX=1") {
		t.Fatalf("ValidateReady(Network.enable failure) error = %q, want hint outside message", err)
	}
	if hint := diagnosticHint(err); !strings.Contains(hint, "ROD_NO_SANDBOX=1") {
		t.Fatalf("ValidateReady(Network.enable failure) hint = %q, want sandbox hint", hint)
	}
}

func assertChromeEngineDiagnostic(t *testing.T, err error, marker string) {
	t.Helper()
	if err == nil {
		t.Fatal("operation error = nil, want Chrome engine unavailable")
	}
	if !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("operation error = %v, want ErrEngineUnavailable", err)
	}
	if !strings.Contains(err.Error(), marker) {
		t.Fatalf("operation error = %q, want stderr marker %q", err, marker)
	}
	if strings.Contains(err.Error(), "ROD_NO_SANDBOX=1") {
		t.Fatalf("operation error = %q, want hint outside message", err)
	}
	hint := diagnosticHint(err)
	if !strings.Contains(hint, "ROD_NO_SANDBOX=1") {
		t.Fatalf("operation hint = %q, want ROD_NO_SANDBOX=1", hint)
	}
	if !strings.Contains(hint, "daemon log") {
		t.Fatalf("operation hint = %q, want daemon log reference", hint)
	}
}

func TestChromePersistentStartRetainsDiagnosticsForLaterPageErrors(t *testing.T) {
	t.Setenv("ROD_NO_SANDBOX", "")
	t.Setenv("CHROME_WORKER_STDERR", chromeDiagnosticMarker)
	t.Setenv("CHROME_WORKER_DROP_METHOD", "Page.navigate")
	script := writeChromeWorkerScript(t)
	dirs := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		Engine:           browser.EngineChrome,
		StateDirs:        dirs,
		BrowserBin:       script,
		TerminateProcess: browser.DefaultTerminateProcess,
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	started, err := service.Start(ctx, browser.StartRequest{Scope: "local"})
	if err != nil {
		t.Fatalf("Start() error = %v, want nil", err)
	}
	if started.Status != "running" {
		t.Fatalf("Start() status = %q, want running", started.Status)
	}

	_, openErr := service.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         "https://example.test/page",
	})
	assertChromeEngineDiagnostic(t, openErr, chromeDiagnosticMarker)

	status, statusErr := service.Status(ctx, browser.StatusRequest{Scope: "local"})
	if statusErr != nil {
		t.Fatalf("Status() error = %v, want nil", statusErr)
	}
	if status.Status != "stale" {
		t.Fatalf("Status() after crash = %q, want stale", status.Status)
	}
	if err := browser.DefaultTerminateProcess(started.BrowserPID); err != nil {
		t.Fatalf("terminate helper Chrome: %v", err)
	}
	_, reconnectErr := service.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         "https://example.test/two",
	})
	assertChromeEngineDiagnostic(t, reconnectErr, chromeDiagnosticMarker)
}

func TestChromeScreenshotTransportFailureIsEngineUnavailableWithSeparateHint(t *testing.T) {
	t.Setenv("ROD_NO_SANDBOX", "")
	t.Setenv("CHROME_WORKER_STDERR", chromeDiagnosticMarker)
	t.Setenv("CHROME_WORKER_DROP_METHOD", "Target.createTarget")
	script := writeChromeWorkerScript(t)
	pool := browser.NewPool(
		1,
		browser.WithEngine(browser.EngineChrome),
		browser.WithBrowserBin(script),
		browser.WithRequestPolicy(browser.InteractiveRequestPolicy()),
	)
	t.Cleanup(func() { _ = pool.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	path := filepath.Join(t.TempDir(), "shot.png")
	err := pool.Screenshot(ctx, browser.ScreenshotRequest{
		URL: "https://example.test/page", Path: path,
	})
	assertChromeEngineDiagnostic(t, err, chromeDiagnosticMarker)
	if _, statErr := os.Stat(path); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("screenshot artifact after failure error = %v, want absent", statErr)
	}
}
