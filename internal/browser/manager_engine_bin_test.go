package browser_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func TestManagerResolvesBrowserBinPerEngine(t *testing.T) {
	dirs := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	captured := map[browser.Engine]string{}
	options := browser.ManagerOptions{
		StateDirs: dirs,
		Isolation: browser.IsolationHost,
		ServiceOptions: browser.PersistentServiceOptions{
			Launcher:  captureLauncher{},
			Connector: captureConnector{connection: &plainConnection{}},
		},
		ServiceFactory: func(options browser.PersistentServiceOptions) *browser.PersistentService {
			captured[options.Engine] = options.BrowserBin
			return browser.NewPersistentService(options)
		},
	}
	field := reflect.ValueOf(&options).Elem().FieldByName("BrowserBinForEngine")
	if !field.IsValid() || !field.CanSet() {
		t.Fatal("ManagerOptions has no BrowserBinForEngine resolver field")
	}
	field.Set(reflect.ValueOf(func(engine browser.Engine) string {
		if engine == browser.EngineMoli {
			return "/engines/moli"
		}
		return ""
	}))
	manager := browser.NewManager(options)
	t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })

	if service := manager.ServiceForProfile("moli-profile", browser.EngineMoli); service == nil {
		t.Fatal("ServiceForProfile(moli) = nil")
	}
	if service := manager.ServiceForProfile("chrome-profile", browser.EngineChrome); service == nil {
		t.Fatal("ServiceForProfile(chrome) = nil")
	}
	if got := captured[browser.EngineMoli]; got != "/engines/moli" {
		t.Fatalf("Moli service BrowserBin = %q, want /engines/moli", got)
	}
	if got := captured[browser.EngineChrome]; got != "" {
		t.Fatalf("Chrome service BrowserBin = %q, want empty engine-local resolution", got)
	}
}
