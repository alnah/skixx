package browser_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func assertMoliCapabilities(t *testing.T, descriptor browser.EngineDescriptor) {
	t.Helper()
	wantCaps := browser.EngineCapabilities{
		StatelessPage: true, Screenshot: true, PDF: true, ResponseMetadata: true,
		PersistentSessions: true, PersistentPages: true, Interaction: true,
		Accessibility: true, Download: true, CurrentCapture: true,
		ManualChallenge: true, RequestPolicy: true,
	}
	if descriptor.Engine != browser.EngineMoli || !descriptor.Default ||
		descriptor.Capabilities != wantCaps || len(descriptor.Limitations) == 0 {
		t.Fatalf("Moli descriptor = %#v", descriptor)
	}
}

func TestMoliFactoryProvidesDescriptorLauncherAndConnector(t *testing.T) {
	registry := browser.NewEngineRegistry()
	factory, err := registry.Factory(browser.EngineMoli)
	if err != nil {
		t.Fatalf("Factory(moli) error = %v", err)
	}
	assertMoliCapabilities(t, factory.Descriptor())
	connector, err := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineMoli,
		Policy: browser.InteractiveRequestPolicy(),
	})
	if err != nil || connector == nil {
		t.Fatalf("NewPersistentConnector(moli) = (%v, %v)", connector, err)
	}
	launcher, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation: browser.IsolationHost,
		Request:   browser.LaunchRequest{Engine: browser.EngineMoli},
	})
	if err != nil || launcher == nil {
		t.Fatalf("NewPersistentLauncher(moli) = (%v, %v)", launcher, err)
	}
}

func TestMoliMissingBinaryReturnsEngineNotInstalled(t *testing.T) {
	registry := browser.NewEngineRegistry()
	factory, err := registry.Factory(browser.EngineMoli)
	if err != nil {
		t.Fatalf("Factory(moli) error = %v", err)
	}
	launcher, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation: browser.IsolationHost,
	})
	if err != nil {
		t.Fatalf("NewPersistentLauncher(moli) error = %v", err)
	}
	missing := filepath.Join(t.TempDir(), "missing-moli")
	if _, launchErr := launcher.LaunchBrowser(context.Background(), browser.LaunchRequest{
		Engine:     browser.EngineMoli,
		BrowserBin: missing,
		DataDir:    t.TempDir(),
	}); !errors.Is(launchErr, browser.ErrEngineNotInstalled) {
		t.Fatalf("LaunchBrowser(missing moli) error = %v, want ErrEngineNotInstalled", launchErr)
	}
}

func TestDefaultRuntimeEngineIsMoli(t *testing.T) {
	dirs := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{StateDirs: dirs})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
	status, err := service.Status(context.Background(), browser.StatusRequest{Scope: "local"})
	if err != nil {
		t.Fatalf("Status() error = %v", err)
	}
	if status.Engine != browser.EngineMoli {
		t.Fatalf("default service engine = %q, want moli", status.Engine)
	}

	pool := browser.NewPool(1, browser.WithBrowserBin(filepath.Join(t.TempDir(), "missing-moli")))
	t.Cleanup(func() { _ = pool.Close() })
	if _, err := pool.Acquire(context.Background()); !errors.Is(err, browser.ErrEngineNotInstalled) {
		t.Fatalf("default pool Acquire() error = %v, want ErrEngineNotInstalled", err)
	}
}
