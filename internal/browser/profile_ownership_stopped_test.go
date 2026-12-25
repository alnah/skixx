package browser_test

import (
	"context"
	"errors"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

type stoppedOwnerLauncher struct {
	calls int
}

func (launcher *stoppedOwnerLauncher) LaunchBrowser(
	context.Context,
	browser.LaunchRequest,
) (browser.LaunchResult, error) {
	launcher.calls++
	return browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}, nil
}

func TestHostProfileOwnershipSurvivesStop(t *testing.T) {
	ctx := context.Background()
	base := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	launcher := &stoppedOwnerLauncher{}
	manager := browser.NewManager(browser.ManagerOptions{
		StateDirs: base,
		Isolation: browser.IsolationHost,
		ServiceOptions: browser.PersistentServiceOptions{
			Launcher:  launcher,
			Connector: captureConnector{connection: &plainConnection{}},
		},
	})
	t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })

	moliKey := browser.InstanceKey{Scope: "local", Profile: "shared", Engine: browser.EngineMoli}
	if _, err := manager.Ensure(ctx, moliKey); err != nil {
		t.Fatalf("Ensure(moli) error = %v", err)
	}
	if err := manager.Stop(ctx, moliKey); err != nil {
		t.Fatalf("Stop(moli) error = %v", err)
	}
	chromeKey := browser.InstanceKey{Scope: "local", Profile: "shared", Engine: browser.EngineChrome}
	if _, err := manager.Ensure(ctx, chromeKey); !errors.Is(err, browser.ErrEngineProfileMismatch) {
		t.Fatalf("Ensure(chrome after stopped moli) error = %v, want ErrEngineProfileMismatch", err)
	}
	if launcher.calls != 1 {
		t.Fatalf("launcher calls = %d, want 1 before refused launch", launcher.calls)
	}
}
