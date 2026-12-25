package browser_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
)

type obscuraCountingLauncher struct {
	calls int
}

func (launcher *obscuraCountingLauncher) LaunchBrowser(
	context.Context,
	browser.LaunchRequest,
) (browser.LaunchResult, error) {
	launcher.calls++
	return browser.LaunchResult{DebugURL: "ws://obscura-owned", BrowserPID: 4242}, nil
}

type obscuraCountingConnector struct {
	calls      int
	connection browser.BrowserConnection
}

func (connector *obscuraCountingConnector) ConnectBrowser(
	context.Context,
	string,
) (browser.BrowserConnection, error) {
	connector.calls++
	if connector.connection != nil {
		return connector.connection, nil
	}
	return &obscuraTestConnection{}, nil
}

type obscuraStaticConnector struct {
	connection browser.BrowserConnection
}

func (connector obscuraStaticConnector) ConnectBrowser(
	context.Context,
	string,
) (browser.BrowserConnection, error) {
	return connector.connection, nil
}

type obscuraTestConnection struct{}

func (*obscuraTestConnection) Ping(context.Context) error       { return nil }
func (*obscuraTestConnection) Close(context.Context) error      { return nil }
func (*obscuraTestConnection) Disconnect(context.Context) error { return nil }

type obscuraCurrentCaptureConnection struct {
	obscuraTestConnection
}

func (*obscuraCurrentCaptureConnection) ListPages(
	context.Context,
	browser.SessionRequest,
) ([]browser.PageInfo, error) {
	return []browser.PageInfo{{ID: "page-1", URL: "https://example.test", Active: true}}, nil
}

func (*obscuraCurrentCaptureConnection) OpenPage(
	context.Context,
	browser.OpenPageRequest,
) (browser.PageInfo, error) {
	return browser.PageInfo{ID: "page-1", URL: "https://example.test", Active: true}, nil
}

func (*obscuraCurrentCaptureConnection) SwitchPage(
	context.Context,
	browser.PageSelection,
) (browser.PageInfo, error) {
	return browser.PageInfo{ID: "page-1", URL: "https://example.test", Active: true}, nil
}

func (*obscuraCurrentCaptureConnection) ClosePage(context.Context, browser.PageSelection) error {
	return nil
}

func (*obscuraCurrentCaptureConnection) Click(context.Context, browser.InteractionRequest) error {
	return nil
}

func (*obscuraCurrentCaptureConnection) Input(context.Context, browser.InputRequest) error {
	return nil
}

func (*obscuraCurrentCaptureConnection) Wait(context.Context, browser.WaitRequest) error {
	return nil
}

func (*obscuraCurrentCaptureConnection) AccessibilityTree(
	context.Context,
	browser.AccessibilityRequest,
) (browser.AccessibilityTree, error) {
	return browser.AccessibilityTree{}, nil
}

func (*obscuraCurrentCaptureConnection) Download(
	context.Context,
	browser.DownloadRequest,
) (browser.CapturedDownload, error) {
	return browser.CapturedDownload{Bytes: []byte("download")}, nil
}

func (*obscuraCurrentCaptureConnection) DetectManualChallenge(
	context.Context,
	browser.ManualChallengeRequest,
) (browser.ManualChallengeResult, error) {
	return browser.ManualChallengeResult{}, nil
}

func (*obscuraCurrentCaptureConnection) CaptureCurrentScreenshot(
	context.Context,
	browser.PageSelection,
	browser.ScreenshotRequest,
) ([]byte, error) {
	return []byte("PNG"), nil
}

func (*obscuraCurrentCaptureConnection) CaptureCurrentPDF(
	context.Context,
	browser.PageSelection,
	browser.PDFRequest,
) ([]byte, error) {
	return []byte("%PDF"), nil
}

func (*obscuraCurrentCaptureConnection) CurrentResponseMetadata(
	context.Context,
	browser.PageSelection,
	browser.ResponseMetadataRequest,
) (browser.ResponseMetadata, error) {
	return browser.ResponseMetadata{Status: 200}, nil
}

type obscuraAllCapabilitiesWorker struct {
	calls int
}

func (worker *obscuraAllCapabilitiesWorker) OpenPage(
	context.Context,
	browser.PageRequest,
) (browser.LoadedPage, error) {
	worker.calls++
	return browser.LoadedPage{URL: "https://example.test", HTML: "<html></html>", Status: 200}, nil
}

func (worker *obscuraAllCapabilitiesWorker) CaptureScreenshot(
	context.Context,
	browser.ScreenshotRequest,
) ([]byte, error) {
	worker.calls++
	return []byte("PNG"), nil
}

func (worker *obscuraAllCapabilitiesWorker) CapturePDF(
	context.Context,
	browser.PDFRequest,
) ([]byte, error) {
	worker.calls++
	return []byte("%PDF"), nil
}

func (worker *obscuraAllCapabilitiesWorker) ResponseMetadata(
	context.Context,
	browser.ResponseMetadataRequest,
) (browser.ResponseMetadata, error) {
	worker.calls++
	return browser.ResponseMetadata{Status: 200}, nil
}

func (worker *obscuraAllCapabilitiesWorker) OpenPersistentPage(
	context.Context,
	browser.OpenPageRequest,
) (browser.PageInfo, error) {
	worker.calls++
	return browser.PageInfo{ID: "page-1", URL: "https://example.test", Active: true}, nil
}

func (worker *obscuraAllCapabilitiesWorker) ListPersistentPages(
	context.Context,
	browser.SessionRequest,
) ([]browser.PageInfo, error) {
	worker.calls++
	return nil, nil
}

func (worker *obscuraAllCapabilitiesWorker) SwitchPersistentPage(
	context.Context,
	browser.PageSelection,
) (browser.PageInfo, error) {
	worker.calls++
	return browser.PageInfo{}, nil
}

func (worker *obscuraAllCapabilitiesWorker) ClosePersistentPage(
	context.Context,
	browser.PageSelection,
) error {
	worker.calls++
	return nil
}

func (worker *obscuraAllCapabilitiesWorker) Click(
	context.Context,
	browser.InteractionRequest,
) error {
	worker.calls++
	return nil
}

func (worker *obscuraAllCapabilitiesWorker) Input(context.Context, browser.InputRequest) error {
	worker.calls++
	return nil
}

func (worker *obscuraAllCapabilitiesWorker) Wait(context.Context, browser.WaitRequest) error {
	worker.calls++
	return nil
}

func (worker *obscuraAllCapabilitiesWorker) AccessibilityTree(
	context.Context,
	browser.AccessibilityRequest,
) (browser.AccessibilityTree, error) {
	worker.calls++
	return browser.AccessibilityTree{}, nil
}

func (worker *obscuraAllCapabilitiesWorker) CaptureDownload(
	context.Context,
	browser.DownloadRequest,
) (browser.CapturedDownload, error) {
	worker.calls++
	return browser.CapturedDownload{Bytes: []byte("download")}, nil
}

func (worker *obscuraAllCapabilitiesWorker) DetectManualChallenge(
	context.Context,
	browser.ManualChallengeRequest,
) (browser.ManualChallengeResult, error) {
	worker.calls++
	return browser.ManualChallengeResult{}, nil
}

func (worker *obscuraAllCapabilitiesWorker) Close() error {
	worker.calls++
	return nil
}

func assertObscuraCapabilityError(t *testing.T, err error, capability browser.Capability) {
	t.Helper()
	if !errors.Is(err, browser.ErrCapabilityUnsupported) {
		t.Fatalf("error = %v, want ErrCapabilityUnsupported", err)
	}
	var capabilityErr *browser.CapabilityUnsupportedError
	if !errors.As(err, &capabilityErr) {
		t.Fatalf("error type = %T, want *CapabilityUnsupportedError", err)
	}
	if capabilityErr.Engine != browser.EngineObscura || capabilityErr.Capability != capability {
		t.Fatalf("capability error = %#v, want engine obscura capability %q", capabilityErr, capability)
	}
}

func TestObscuraFactoryProvidesDescriptorAndRejectsPersistentUse(t *testing.T) {
	registry := browser.NewEngineRegistry()
	factory, err := registry.Factory(browser.EngineObscura)
	if err != nil {
		t.Fatalf("Factory(obscura) error = %v", err)
	}
	descriptor := factory.Descriptor()
	wantCaps := browser.EngineCapabilities{
		StatelessPage: true,
		Screenshot:    true,
		PDF:           true,
		RequestPolicy: true,
	}
	if descriptor.Engine != browser.EngineObscura || descriptor.Default ||
		descriptor.Capabilities != wantCaps || len(descriptor.Limitations) == 0 ||
		descriptor.Image != "localhost/skixx/browser-obscura:latest" {
		t.Fatalf("Obscura descriptor = %#v", descriptor)
	}
	if _, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation: browser.IsolationHost,
		Request:   browser.LaunchRequest{Engine: browser.EngineObscura},
	}); !errors.Is(err, browser.ErrCapabilityUnsupported) {
		t.Fatalf("NewPersistentLauncher(obscura) error = %v, want capability error", err)
	}
	if _, err := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineObscura,
	}); !errors.Is(err, browser.ErrCapabilityUnsupported) {
		t.Fatalf("NewPersistentConnector(obscura) error = %v, want capability error", err)
	}
}

func TestObscuraPersistentSessionCommandsReturnCapabilityErrors(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name       string
		run        func(*browser.PersistentService) error
		capability browser.Capability
	}{
		{
			name: "start",
			run: func(service *browser.PersistentService) error {
				_, startErr := service.Start(ctx, browser.StartRequest{Scope: "local"})
				return startErr
			},
			capability: browser.CapabilityPersistentSessions,
		},
		{
			name: "show",
			run: func(service *browser.PersistentService) error {
				_, startErr := service.Start(ctx, browser.StartRequest{Scope: "local", Show: true})
				return startErr
			},
			capability: browser.CapabilityHeadful,
		},
		{
			name: "stop",
			run: func(service *browser.PersistentService) error {
				_, stopErr := service.Stop(ctx, browser.StopRequest{Scope: "local"})
				return stopErr
			},
			capability: browser.CapabilityPersistentSessions,
		},
		{
			name: "status",
			run: func(service *browser.PersistentService) error {
				_, statusErr := service.Status(ctx, browser.StatusRequest{Scope: "local"})
				return statusErr
			},
			capability: browser.CapabilityPersistentSessions,
		},
		{
			name: "connect",
			run: func(service *browser.PersistentService) error {
				_, connectErr := service.Connect(ctx, browser.ConnectRequest{
					Scope: "local", HostPort: "127.0.0.1:9222",
				})
				return connectErr
			},
			capability: browser.CapabilityPersistentSessions,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			launcher := &obscuraCountingLauncher{}
			connector := &obscuraCountingConnector{}
			service := browser.NewPersistentService(browser.PersistentServiceOptions{
				Engine:    browser.EngineObscura,
				StateDirs: browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()},
				Launcher:  launcher,
				Connector: connector,
				Policy:    browser.InteractiveRequestPolicy(),
			})
			t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
			assertObscuraCapabilityError(t, tt.run(service), tt.capability)
			if launcher.calls != 0 || connector.calls != 0 {
				t.Fatalf(
					"launcher calls = %d, connector calls = %d, want none",
					launcher.calls,
					connector.calls,
				)
			}
		})
	}
}

func TestObscuraPersistentAndMetadataSurfacesReturnCapabilityErrors(t *testing.T) {
	assertObscuraSurfaceCapabilities(t)
}

func assertObscuraSurfaceCapabilities(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	tests := []struct {
		name       string
		run        func(*browser.Pool) error
		capability browser.Capability
	}{
		{
			name: "open page",
			run: func(pool *browser.Pool) error {
				_, err := pool.OpenPage(ctx, browser.OpenPageRequest{
					ProfileName: "research", SessionName: "live", URL: "https://example.test",
				})
				return err
			},
			capability: browser.CapabilityPersistentPages,
		},
		{
			name: "list pages",
			run: func(pool *browser.Pool) error {
				_, err := pool.ListPages(ctx, browser.SessionRequest{
					ProfileName: "research", SessionName: "live",
				})
				return err
			},
			capability: browser.CapabilityPersistentPages,
		},
		{
			name: "switch page",
			run: func(pool *browser.Pool) error {
				_, err := pool.SwitchPage(ctx, browser.PageSelection{
					ProfileName: "research", SessionName: "live", PageID: "page-1",
				})
				return err
			},
			capability: browser.CapabilityPersistentPages,
		},
		{
			name: "close page",
			run: func(pool *browser.Pool) error {
				return pool.ClosePage(ctx, browser.PageSelection{
					ProfileName: "research", SessionName: "live", PageID: "page-1",
				})
			},
			capability: browser.CapabilityPersistentPages,
		},
		{
			name: "click",
			run: func(pool *browser.Pool) error {
				return pool.Click(ctx, browser.InteractionRequest{
					ProfileName: "research", SessionName: "live", Selector: "button",
				})
			},
			capability: browser.CapabilityInteraction,
		},
		{
			name: "input",
			run: func(pool *browser.Pool) error {
				return pool.Input(ctx, browser.InputRequest{
					ProfileName: "research", SessionName: "live", Selector: "input", Text: "query",
				})
			},
			capability: browser.CapabilityInteraction,
		},
		{
			name: "wait",
			run: func(pool *browser.Pool) error {
				return pool.Wait(ctx, browser.WaitRequest{
					ProfileName: "research", SessionName: "live", Selector: "main",
				})
			},
			capability: browser.CapabilityInteraction,
		},
		{
			name: "accessibility",
			run: func(pool *browser.Pool) error {
				_, err := pool.AccessibilityTree(ctx, browser.AccessibilityRequest{
					ProfileName: "research", SessionName: "live",
				})
				return err
			},
			capability: browser.CapabilityAccessibility,
		},
		{
			name: "download",
			run: func(pool *browser.Pool) error {
				_, err := pool.Download(ctx, browser.DownloadRequest{
					ProfileName: "research", SessionName: "live",
					Selector: "a", Path: filepath.Join(t.TempDir(), "download.bin"),
				})
				return err
			},
			capability: browser.CapabilityDownload,
		},
		{
			name: "manual challenge",
			run: func(pool *browser.Pool) error {
				_, err := pool.DetectManualChallenge(ctx, browser.ManualChallengeRequest{
					ProfileName: "research", SessionName: "live",
				})
				return err
			},
			capability: browser.CapabilityManualChallenge,
		},
		{
			name: "response metadata",
			run: func(pool *browser.Pool) error {
				_, err := pool.ResponseMetadata(ctx, browser.ResponseMetadataRequest{
					URL: "https://example.test",
				})
				return err
			},
			capability: browser.CapabilityResponseMetadata,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			worker := &obscuraAllCapabilitiesWorker{}
			factoryCalls := 0
			pool := browser.NewPool(1,
				browser.WithEngine(browser.EngineObscura),
				browser.WithWorkerFactory(func(context.Context) (browser.Worker, error) {
					factoryCalls++
					return worker, nil
				}),
			)
			t.Cleanup(func() { _ = pool.Close() })
			assertObscuraCapabilityError(t, tt.run(pool), tt.capability)
			if factoryCalls != 0 || worker.calls != 0 {
				t.Fatalf(
					"factory calls = %d, worker calls = %d, want none",
					factoryCalls,
					worker.calls,
				)
			}
		})
	}
}

func TestObscuraCurrentCaptureReturnsCapabilityErrors(t *testing.T) {
	ctx := context.Background()
	dirs := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	if err := os.WriteFile(
		filepath.Join(dirs.Local, "state.json"),
		[]byte(`{"engine":"obscura","debug_url":"ws://obscura","owned":false,"active_page_id":"page-1"}`),
		0o600,
	); err != nil {
		t.Fatalf("write state: %v", err)
	}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		Engine:    browser.EngineObscura,
		StateDirs: dirs,
		Connector: obscuraStaticConnector{connection: &obscuraCurrentCaptureConnection{}},
		Policy:    browser.InteractiveRequestPolicy(),
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
	err := service.Screenshot(ctx, browser.ScreenshotRequest{
		Path:        filepath.Join(t.TempDir(), "shot.png"),
		ProfileName: "research", SessionName: "live", PageID: "page-1",
	})
	assertObscuraCapabilityError(t, err, browser.CapabilityCurrentCapture)
	err = service.PDF(ctx, browser.PDFRequest{
		Path:        filepath.Join(t.TempDir(), "page.pdf"),
		ProfileName: "research", SessionName: "live", PageID: "page-1",
	})
	assertObscuraCapabilityError(t, err, browser.CapabilityCurrentCapture)
	_, err = service.ResponseMetadata(ctx, browser.ResponseMetadataRequest{
		ProfileName: "research", SessionName: "live", PageID: "page-1",
	})
	assertObscuraCapabilityError(t, err, browser.CapabilityCurrentCapture)
}

func TestObscuraPrivateNetworkPolicyRejectsLoopbackUnlessTestPolicy(t *testing.T) {
	if !egress.TestPolicy().AllowsPrivateNetwork() || egress.DefaultPolicy().AllowsPrivateNetwork() {
		t.Fatal("egress private-network opt-in must be limited to the explicit test policy")
	}
	ctx := context.Background()
	const loopbackURL = "http://127.0.0.1:8080/page"
	worker := &obscuraAllCapabilitiesWorker{}
	factoryCalls := 0
	defaultPool := browser.NewPool(1,
		browser.WithEngine(browser.EngineObscura),
		browser.WithWorkerFactory(func(context.Context) (browser.Worker, error) {
			factoryCalls++
			return worker, nil
		}),
	)
	t.Cleanup(func() { _ = defaultPool.Close() })
	_, err := defaultPool.FetchRenderedPage(ctx, browser.PageRequest{URL: loopbackURL})
	if !errors.Is(err, egress.ErrBlockedDestination) {
		t.Fatalf("FetchRenderedPage(loopback) error = %v, want ErrBlockedDestination", err)
	}
	if factoryCalls != 0 {
		t.Fatalf("default policy factory calls = %d, want 0", factoryCalls)
	}
	_, err = defaultPool.FetchRenderedPage(ctx, browser.PageRequest{URL: "http://localhost/page"})
	if !errors.Is(err, egress.ErrBlockedDestination) {
		t.Fatalf("FetchRenderedPage(localhost) error = %v, want ErrBlockedDestination", err)
	}
	_, err = defaultPool.FetchRenderedPage(ctx, browser.PageRequest{URL: "ftp://example.test/page"})
	if !errors.Is(err, browser.ErrPolicyDenied) {
		t.Fatalf("FetchRenderedPage(ftp) error = %v, want ErrPolicyDenied", err)
	}

	testWorker := &obscuraAllCapabilitiesWorker{}
	testFactoryCalls := 0
	testPool := browser.NewPool(1,
		browser.WithEngine(browser.EngineObscura),
		browser.WithEgressPolicy(egress.TestPolicy()),
		browser.WithWorkerFactory(func(context.Context) (browser.Worker, error) {
			testFactoryCalls++
			return testWorker, nil
		}),
	)
	t.Cleanup(func() { _ = testPool.Close() })
	if _, err := testPool.FetchRenderedPage(ctx, browser.PageRequest{URL: loopbackURL}); err != nil {
		t.Fatalf("FetchRenderedPage(test policy) error = %v", err)
	}
	if testFactoryCalls != 1 {
		t.Fatalf("test policy factory calls = %d, want 1", testFactoryCalls)
	}
}
