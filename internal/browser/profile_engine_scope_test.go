package browser_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

type countingEngineLauncher struct {
	calls int
}

func (launcher *countingEngineLauncher) LaunchBrowser(
	context.Context,
	browser.LaunchRequest,
) (browser.LaunchResult, error) {
	launcher.calls++
	return browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}, nil
}

func writeEngineProfileState(t *testing.T, dir string, engine browser.Engine) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("create profile state dir: %v", err)
	}
	content := []byte(`{"engine":"` + string(engine) + `","debug_url":"ws://existing","owned":true}`)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), content, 0o600); err != nil {
		t.Fatalf("write profile state: %v", err)
	}
}

func TestPersistentServiceStartRefusesProfileOwnedByAnotherEngine(t *testing.T) {
	ctx := context.Background()
	base := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	chromeDirs, err := browser.ProfileStateDirs(base, "shared", browser.EngineChrome)
	if err != nil {
		t.Fatalf("ProfileStateDirs(chrome) error = %v", err)
	}
	writeEngineProfileState(t, chromeDirs.Local, browser.EngineChrome)
	moliDirs, err := browser.ProfileStateDirs(base, "shared", browser.EngineMoli)
	if err != nil {
		t.Fatalf("ProfileStateDirs(moli) error = %v", err)
	}
	launcher := &countingEngineLauncher{}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		Engine:    browser.EngineMoli,
		StateDirs: moliDirs,
		Launcher:  launcher,
		Connector: captureConnector{connection: &plainConnection{}},
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })

	_, startErr := service.Start(ctx, browser.StartRequest{Scope: "local", Profile: "shared"})
	if !errors.Is(startErr, browser.ErrEngineProfileMismatch) {
		t.Fatalf("Start(profile owned by chrome) error = %v, want ErrEngineProfileMismatch", startErr)
	}
	if launcher.calls != 0 {
		t.Fatalf("launcher calls = %d, want 0 when profile belongs to another engine", launcher.calls)
	}
}

func TestPersistentServiceStartAutoRefusesGlobalProfileOwnedByAnotherEngine(t *testing.T) {
	ctx := context.Background()
	base := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	chromeDirs, err := browser.ProfileStateDirs(base, "shared", browser.EngineChrome)
	if err != nil {
		t.Fatalf("ProfileStateDirs(chrome) error = %v", err)
	}
	writeEngineProfileState(t, chromeDirs.Global, browser.EngineChrome)
	moliDirs, err := browser.ProfileStateDirs(base, "shared", browser.EngineMoli)
	if err != nil {
		t.Fatalf("ProfileStateDirs(moli) error = %v", err)
	}
	launcher := &countingEngineLauncher{}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		Engine:    browser.EngineMoli,
		StateDirs: moliDirs,
		Launcher:  launcher,
		Connector: captureConnector{connection: &plainConnection{}},
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })

	_, startErr := service.Start(ctx, browser.StartRequest{Scope: "auto", Profile: "shared"})
	if !errors.Is(startErr, browser.ErrEngineProfileMismatch) {
		t.Fatalf("Start(auto profile owned by chrome) error = %v, want ErrEngineProfileMismatch", startErr)
	}
	if launcher.calls != 0 {
		t.Fatalf("launcher calls = %d, want 0 when profile belongs to another engine", launcher.calls)
	}
}
