package browser_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func TestDefaultEngineIsMoli(t *testing.T) {
	if browser.DefaultEngine != browser.EngineMoli {
		t.Fatalf("DefaultEngine = %q, want %q", browser.DefaultEngine, browser.EngineMoli)
	}
	if browser.EngineMoli != "moli" ||
		browser.EngineObscura != "obscura" ||
		browser.EngineChrome != "chrome" {
		t.Fatalf(
			"engine values = %q, %q, %q, want moli, obscura, chrome",
			browser.EngineMoli,
			browser.EngineObscura,
			browser.EngineChrome,
		)
	}
}

func TestEngineRegistryDescriptors(t *testing.T) {
	registry := browser.NewEngineRegistry()

	if got := registry.Default(); got != browser.EngineMoli {
		t.Fatalf("registry.Default() = %q, want %q", got, browser.EngineMoli)
	}

	tests := []struct {
		engine      browser.Engine
		wantDefault bool
		wantImage   string
		wantCaps    browser.EngineCapabilities
	}{
		{
			engine:      browser.EngineMoli,
			wantDefault: true,
			wantImage:   "localhost/skixx/browser-moli:latest",
			wantCaps: browser.EngineCapabilities{
				StatelessPage:      true,
				Screenshot:         true,
				PDF:                true,
				ResponseMetadata:   true,
				PersistentSessions: true,
				PersistentPages:    true,
				Interaction:        true,
				Accessibility:      true,
				Download:           true,
				CurrentCapture:     true,
				ManualChallenge:    true,
				RequestPolicy:      true,
				Headful:            false,
			},
		},
		{
			engine:      browser.EngineObscura,
			wantDefault: false,
			wantImage:   "localhost/skixx/browser-obscura:latest",
			wantCaps: browser.EngineCapabilities{
				StatelessPage: true,
				Screenshot:    true,
				PDF:           true,
				RequestPolicy: true,
			},
		},
		{
			engine:      browser.EngineChrome,
			wantDefault: false,
			wantImage:   "localhost/skixx/browser-chrome:latest",
			wantCaps: browser.EngineCapabilities{
				StatelessPage:      true,
				Screenshot:         true,
				PDF:                true,
				ResponseMetadata:   true,
				PersistentSessions: true,
				PersistentPages:    true,
				Interaction:        true,
				Accessibility:      true,
				Download:           true,
				CurrentCapture:     true,
				ManualChallenge:    true,
				RequestPolicy:      true,
				Headful:            true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(string(tt.engine), func(t *testing.T) {
			descriptor, err := registry.Descriptor(tt.engine)
			if err != nil {
				t.Fatalf("Descriptor(%q) error = %v", tt.engine, err)
			}
			if descriptor.Engine != tt.engine {
				t.Fatalf("descriptor.Engine = %q, want %q", descriptor.Engine, tt.engine)
			}
			if descriptor.Default != tt.wantDefault {
				t.Fatalf("descriptor.Default = %v, want %v", descriptor.Default, tt.wantDefault)
			}
			if descriptor.Image != tt.wantImage {
				t.Fatalf("descriptor.Image = %q, want %q", descriptor.Image, tt.wantImage)
			}
			if descriptor.Capabilities != tt.wantCaps {
				t.Fatalf("descriptor.Capabilities = %+v, want %+v", descriptor.Capabilities, tt.wantCaps)
			}
			if len(descriptor.Limitations) == 0 {
				t.Fatal("descriptor.Limitations is empty, want documented limitation")
			}
		})
	}

	list := registry.List()
	if len(list) != 3 {
		t.Fatalf("List() = %d descriptors, want 3", len(list))
	}
	wantOrder := []browser.Engine{browser.EngineMoli, browser.EngineObscura, browser.EngineChrome}
	for index, want := range wantOrder {
		if list[index].Engine != want {
			t.Fatalf("List()[%d].Engine = %q, want %q", index, list[index].Engine, want)
		}
	}
}

func TestEngineRegistryUnknownEngine(t *testing.T) {
	registry := browser.NewEngineRegistry()

	for _, engine := range []browser.Engine{"firefox", ""} {
		_, err := registry.Descriptor(engine)
		if !errors.Is(err, browser.ErrEngineUnknown) {
			t.Fatalf("Descriptor(%q) error = %v, want ErrEngineUnknown", engine, err)
		}
		if !strings.Contains(err.Error(), string(engine)) && engine != "" {
			t.Fatalf("Descriptor(%q) error = %q, want engine value", engine, err)
		}
		if err := registry.Require(engine, browser.CapabilityScreenshot); !errors.Is(err, browser.ErrEngineUnknown) {
			t.Fatalf("Require(%q) error = %v, want ErrEngineUnknown", engine, err)
		}
	}
}

func TestEngineRegistryRequiresCapability(t *testing.T) {
	registry := browser.NewEngineRegistry()

	if err := registry.Require(browser.EngineMoli, browser.CapabilityDownload); err != nil {
		t.Fatalf("Require(moli, download) error = %v, want nil", err)
	}
	if err := registry.Require(browser.EngineChrome, browser.CapabilityHeadful); err != nil {
		t.Fatalf("Require(chrome, headful) error = %v, want nil", err)
	}

	err := registry.Require(browser.EngineObscura, browser.CapabilityDownload)
	if !errors.Is(err, browser.ErrCapabilityUnsupported) {
		t.Fatalf("Require(obscura, download) error = %v, want ErrCapabilityUnsupported", err)
	}
	var capabilityErr *browser.CapabilityUnsupportedError
	if !errors.As(err, &capabilityErr) {
		t.Fatalf("Require(obscura, download) error type = %T, want *CapabilityUnsupportedError", err)
	}
	if capabilityErr.Engine != browser.EngineObscura {
		t.Fatalf("capability error engine = %q, want %q", capabilityErr.Engine, browser.EngineObscura)
	}
	if capabilityErr.Capability != browser.CapabilityDownload {
		t.Fatalf("capability error capability = %q, want %q", capabilityErr.Capability, browser.CapabilityDownload)
	}
	if !strings.Contains(err.Error(), "obscura") || !strings.Contains(err.Error(), "download") {
		t.Fatalf("capability error = %q, want engine and capability", err)
	}

	err = registry.Require(browser.EngineMoli, browser.CapabilityHeadful)
	if !errors.Is(err, browser.ErrCapabilityUnsupported) {
		t.Fatalf("Require(moli, headful) error = %v, want ErrCapabilityUnsupported", err)
	}
}

func TestEngineRegistryProvidesChromeFactory(t *testing.T) {
	registry := browser.NewEngineRegistry()
	factory, err := registry.Factory(browser.EngineChrome)
	if err != nil {
		t.Fatalf("Factory(chrome) error = %v", err)
	}
	descriptor := factory.Descriptor()
	if descriptor.Engine != browser.EngineChrome {
		t.Fatalf("factory descriptor engine = %q, want chrome", descriptor.Engine)
	}
	if !descriptor.Capabilities.Headful ||
		!descriptor.Capabilities.PersistentSessions ||
		!descriptor.Capabilities.PersistentPages ||
		!descriptor.Capabilities.CurrentCapture {
		t.Fatalf(
			"factory descriptor capabilities = %+v, want current Chrome capabilities and headful",
			descriptor.Capabilities,
		)
	}
	connector, err := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineChrome,
		Policy: browser.InteractiveRequestPolicy(),
	})
	if err != nil || connector == nil {
		t.Fatalf("NewPersistentConnector() = (%v, %v), want connector", connector, err)
	}
	launcher, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation: browser.IsolationHost,
		Request:   browser.LaunchRequest{Engine: browser.EngineChrome},
	})
	if err != nil || launcher == nil {
		t.Fatalf("NewPersistentLauncher() = (%v, %v), want launcher", launcher, err)
	}
	if _, err := registry.Factory(browser.Engine("firefox")); !errors.Is(err, browser.ErrEngineUnknown) {
		t.Fatalf("Factory(unknown) error = %v, want ErrEngineUnknown", err)
	}
}

func TestChromeFactoryErrorPathsAndContainerLauncher(t *testing.T) {
	registry := browser.NewEngineRegistry()
	if moliFactory, factoryErr := registry.Factory(browser.EngineMoli); factoryErr != nil || moliFactory == nil {
		t.Fatalf("Factory(moli) = (%v, %v), want Moli adapter", moliFactory, factoryErr)
	}
	factory, err := registry.Factory(browser.EngineChrome)
	if err != nil {
		t.Fatalf("Factory(chrome) error = %v", err)
	}
	if _, connectorErr := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineMoli,
	}); !errors.Is(connectorErr, browser.ErrEngineUnavailable) {
		t.Fatalf("NewPersistentConnector(moli) error = %v, want ErrEngineUnavailable", connectorErr)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, canceledErr := factory.NewStatelessConnection(
		canceled,
		browser.EngineConnectionOptions{Engine: browser.EngineChrome},
	); !errors.Is(canceledErr, context.Canceled) {
		t.Fatalf("NewStatelessConnection(canceled) error = %v, want context.Canceled", canceledErr)
	}
	if _, launcherErr := factory.NewPersistentLauncher(
		canceled,
		browser.EngineLaunchOptions{Isolation: browser.IsolationHost},
	); !errors.Is(launcherErr, context.Canceled) {
		t.Fatalf("NewPersistentLauncher(canceled) error = %v, want context.Canceled", launcherErr)
	}
	missingBin := filepath.Join(t.TempDir(), "missing-chrome")
	if _, missingErr := factory.NewStatelessConnection(
		context.Background(),
		browser.EngineConnectionOptions{Engine: browser.EngineChrome, BrowserBin: missingBin},
	); !errors.Is(missingErr, browser.ErrBrowserMissing) {
		t.Fatalf("NewStatelessConnection(missing bin) error = %v, want ErrBrowserMissing", missingErr)
	}
	launcher, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation: browser.IsolationContainer,
	})
	if err != nil || launcher == nil {
		t.Fatalf("NewPersistentLauncher(container) = (%v, %v), want launcher", launcher, err)
	}
}
