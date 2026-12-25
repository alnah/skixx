//go:build !windows

package browser_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

type validationLauncher struct {
	result browser.LaunchResult
	calls  int
}

func (launcher *validationLauncher) LaunchBrowser(
	context.Context,
	browser.LaunchRequest,
) (browser.LaunchResult, error) {
	launcher.calls++
	return launcher.result, nil
}

type validationConnector struct {
	connection browser.BrowserConnection
}

func (connector validationConnector) ConnectBrowser(
	context.Context,
	string,
) (browser.BrowserConnection, error) {
	return connector.connection, nil
}

type pingFailureConnection struct {
	pingErr     error
	pings       int
	disconnects int
}

func (connection *pingFailureConnection) Ping(context.Context) error {
	connection.pings++
	return connection.pingErr
}

func (connection *pingFailureConnection) Close(context.Context) error {
	return nil
}

func (connection *pingFailureConnection) Disconnect(context.Context) error {
	connection.disconnects++
	return nil
}

func TestPersistentServiceStartValidatesConnectionBeforeRunning(t *testing.T) {
	ctx := context.Background()
	dirs := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	connection := &pingFailureConnection{
		pingErr: errors.New("read CDP message: unexpected EOF"),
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

	_, err := service.Start(ctx, browser.StartRequest{Scope: "local", Profile: "m1"})
	if !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("Start(unusable CDP) error = %v, want ErrEngineUnavailable", err)
	}
	if strings.Contains(err.Error(), "ROD_NO_SANDBOX=1") {
		t.Fatalf("Start(unusable CDP) error = %q, want hint outside message", err)
	}
	if hint := diagnosticHint(err); !strings.Contains(hint, "ROD_NO_SANDBOX=1") {
		t.Fatalf("Start(unusable CDP) hint = %q, want sandbox hint", hint)
	}
	if terminatedPID != 4242 {
		t.Fatalf("terminated PID = %d, want 4242", terminatedPID)
	}
	if connection.pings != 1 {
		t.Fatalf("Ping calls = %d, want 1 before reporting running", connection.pings)
	}
	if connection.disconnects != 1 {
		t.Fatalf("Disconnect calls = %d, want 1 on failed validation", connection.disconnects)
	}
	if _, statErr := os.Stat(filepath.Join(dirs.Local, "state.json")); !os.IsNotExist(statErr) {
		t.Fatalf("state after failed validation error = %v, want no state", statErr)
	}
}
