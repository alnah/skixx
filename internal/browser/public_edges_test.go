package browser_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/oci"
)

type captureLauncher struct{}

func (captureLauncher) LaunchBrowser(context.Context, browser.LaunchRequest) (browser.LaunchResult, error) {
	return browser.LaunchResult{DebugURL: "ws://capture", BrowserPID: 4242, Isolation: browser.IsolationHost}, nil
}

type captureConnector struct {
	connection browser.BrowserConnection
}

func (connector captureConnector) ConnectBrowser(context.Context, string) (browser.BrowserConnection, error) {
	return connector.connection, nil
}

type plainConnection struct {
	pages []browser.PageInfo
}

func (connection *plainConnection) OpenPage(
	_ context.Context,
	request browser.OpenPageRequest,
) (browser.PageInfo, error) {
	page := browser.PageInfo{ID: "page-1", URL: request.URL, Active: true}
	connection.pages = append(connection.pages, page)
	return page, nil
}

func (connection *plainConnection) ListPages(context.Context, browser.SessionRequest) ([]browser.PageInfo, error) {
	return append([]browser.PageInfo(nil), connection.pages...), nil
}

func (connection *plainConnection) SwitchPage(
	_ context.Context,
	selection browser.PageSelection,
) (browser.PageInfo, error) {
	for _, page := range connection.pages {
		if page.ID == selection.PageID {
			return page, nil
		}
	}
	return browser.PageInfo{}, browser.ErrPageNotFound
}

func (connection *plainConnection) ClosePage(context.Context, browser.PageSelection) error {
	return nil
}
func (connection *plainConnection) Click(context.Context, browser.InteractionRequest) error {
	return nil
}
func (connection *plainConnection) Input(context.Context, browser.InputRequest) error { return nil }
func (connection *plainConnection) Wait(context.Context, browser.WaitRequest) error   { return nil }
func (connection *plainConnection) AccessibilityTree(
	context.Context,
	browser.AccessibilityRequest,
) (browser.AccessibilityTree, error) {
	return browser.AccessibilityTree{}, nil
}
func (connection *plainConnection) DetectManualChallenge(
	context.Context,
	browser.ManualChallengeRequest,
) (browser.ManualChallengeResult, error) {
	return browser.ManualChallengeResult{}, nil
}
func (connection *plainConnection) Ping(context.Context) error       { return nil }
func (connection *plainConnection) Close(context.Context) error      { return nil }
func (connection *plainConnection) Disconnect(context.Context) error { return nil }

type captureConnection struct {
	plainConnection
}

func (connection *captureConnection) CaptureCurrentScreenshot(
	context.Context,
	browser.PageSelection,
	browser.ScreenshotRequest,
) ([]byte, error) {
	return []byte("PNG"), nil
}
func (connection *captureConnection) CaptureCurrentPDF(
	context.Context,
	browser.PageSelection,
	browser.PDFRequest,
) ([]byte, error) {
	return []byte("%PDF"), nil
}
func (connection *captureConnection) CurrentResponseMetadata(
	context.Context,
	browser.PageSelection,
	browser.ResponseMetadataRequest,
) (browser.ResponseMetadata, error) {
	return browser.ResponseMetadata{
		URL:         "https://example.test/page#frag",
		Status:      200,
		ContentType: " text/html ",
		Redirects:   []string{"https://example.test/start#frag"},
	}, nil
}

func newCaptureService(
	t *testing.T,
	connection browser.BrowserConnection,
	policy browser.RequestPolicy,
) *browser.PersistentService {
	t.Helper()
	cwd := t.TempDir()
	dirs := browser.StateDirs{Local: filepath.Join(cwd, "local"), Global: filepath.Join(cwd, "global")}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		StateDirs: dirs,
		Launcher:  captureLauncher{},
		Connector: captureConnector{connection: connection},
		Policy:    policy,
	})
	t.Cleanup(func() {
		if err := service.Shutdown(context.Background()); err != nil {
			t.Errorf("Shutdown() error = %v", err)
		}
	})
	if _, err := service.Start(context.Background(), browser.StartRequest{Scope: "local"}); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	request := browser.OpenPageRequest{URL: "https://example.test/page"}
	if _, err := service.OpenPage(context.Background(), request); err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	return service
}

func TestPersistentCurrentCapturePublicBranches(t *testing.T) {
	service := newCaptureService(t, &captureConnection{}, browser.RequestPolicy{})
	ctx := context.Background()
	screenshot := filepath.Join(t.TempDir(), "shot.png")
	if err := service.Screenshot(ctx, browser.ScreenshotRequest{Path: screenshot}); err != nil {
		t.Fatalf("Screenshot(current) error = %v", err)
	}
	data, err := os.ReadFile(screenshot) //nolint:gosec // Test reads temp capture.
	if err != nil || string(data) != "PNG" {
		t.Fatalf("screenshot = (%q, %v), want PNG", data, err)
	}
	pdf := filepath.Join(t.TempDir(), "page.pdf")
	if err = service.PDF(ctx, browser.PDFRequest{Path: pdf}); err != nil {
		t.Fatalf("PDF(current) error = %v", err)
	}
	data, err = os.ReadFile(pdf) //nolint:gosec // Test reads temp capture.
	if err != nil || string(data) != "%PDF" {
		t.Fatalf("pdf = (%q, %v), want %%PDF", data, err)
	}
	metadata, err := service.ResponseMetadata(ctx, browser.ResponseMetadataRequest{})
	if err != nil {
		t.Fatalf("ResponseMetadata(current) error = %v", err)
	}
	if metadata.URL != "https://example.test/page" || metadata.ContentType != "text/html" ||
		metadata.Redirects[0] != "https://example.test/start" {
		t.Fatalf("metadata = %#v, want normalized URL/content type/redirect", metadata)
	}

	// An explicit stale page reports fallback context from the live session.
	if err := service.Screenshot(ctx, browser.ScreenshotRequest{
		Path:   screenshot,
		PageID: "missing",
	}); !errors.Is(err, browser.ErrPageNotFound) {
		t.Fatalf("Screenshot(missing page) error = %v, want ErrPageNotFound", err)
	}
}

func TestPersistentCurrentCaptureErrors(t *testing.T) {
	ctx := context.Background()
	unsupported := newCaptureService(t, &plainConnection{}, browser.RequestPolicy{})
	outDir := t.TempDir()
	shot := filepath.Join(outDir, "out.png")
	pdfPath := filepath.Join(outDir, "out.pdf")
	if err := unsupported.Screenshot(ctx, browser.ScreenshotRequest{Path: shot}); err == nil {
		t.Fatal("Screenshot(unsupported capture) error = nil, want error")
	}
	if err := unsupported.PDF(ctx, browser.PDFRequest{Path: pdfPath}); err == nil {
		t.Fatal("PDF(unsupported capture) error = nil, want error")
	}
	if _, err := unsupported.ResponseMetadata(ctx, browser.ResponseMetadataRequest{}); err == nil {
		t.Fatal("ResponseMetadata(unsupported capture) error = nil, want error")
	}

	approval := newCaptureService(t, &captureConnection{},
		browser.ApprovalRequestPolicy().WithCriticalActions(browser.ActionScreenshot, browser.ActionPDF))
	if err := approval.Screenshot(ctx, browser.ScreenshotRequest{Path: shot}); err == nil {
		t.Fatal("Screenshot(approval policy) error = nil, want approval error")
	}
	if err := approval.PDF(ctx, browser.PDFRequest{Path: pdfPath}); err == nil {
		t.Fatal("PDF(approval policy) error = nil, want approval error")
	}

	missing := browser.NewPersistentService(browser.PersistentServiceOptions{
		StateDirs: browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()},
		Launcher:  captureLauncher{},
		Connector: captureConnector{connection: &captureConnection{}},
	})
	err := missing.Screenshot(ctx, browser.ScreenshotRequest{Path: shot})
	if !errors.Is(err, browser.ErrBrowserStateUnavailable) {
		t.Fatalf("Screenshot(no state) error = %v, want ErrBrowserStateUnavailable", err)
	}
}

type fakeRuntime struct {
	removed []string
}

func (runtime *fakeRuntime) Info(context.Context) (oci.Info, error) {
	return oci.Info{Backend: oci.BackendDocker}, nil
}
func (runtime *fakeRuntime) EnsureNetwork(context.Context, oci.NetworkSpec) (oci.Network, error) {
	return oci.Network{}, nil
}
func (runtime *fakeRuntime) RemoveNetwork(_ context.Context, name string) error {
	runtime.removed = append(runtime.removed, name)
	return nil
}
func (runtime *fakeRuntime) ListContainers(context.Context, oci.LabelSelector) ([]oci.ContainerState, error) {
	return nil, nil
}
func (runtime *fakeRuntime) CreateContainer(context.Context, oci.ContainerSpec) (oci.Container, error) {
	return oci.Container{}, nil
}
func (runtime *fakeRuntime) StartContainer(context.Context, string) error { return nil }
func (runtime *fakeRuntime) InspectContainer(context.Context, string) (oci.ContainerState, error) {
	return oci.ContainerState{}, nil
}
func (runtime *fakeRuntime) StopContainer(context.Context, string, time.Duration) error { return nil }
func (runtime *fakeRuntime) RemoveContainer(context.Context, string) error              { return nil }

func TestBrowserPublicOptionScaleWaitAndNetworkBranches(t *testing.T) {
	if browser.ValidScreenshotScale(0.09) || !browser.ValidScreenshotScale(0.1) ||
		!browser.ValidScreenshotScale(1) || browser.ValidScreenshotScale(1.1) {
		t.Fatal("ValidScreenshotScale() boundary mismatch")
	}
	err := browser.NewSelectorWaitError(context.Background(), "#id", browser.WaitVisible, nil)
	if !errors.Is(err, browser.ErrSelectorNotFound) {
		t.Fatalf("NewSelectorWaitError() error = %v, want ErrSelectorNotFound", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	err = browser.NewSelectorWaitError(canceled, "#id", browser.WaitVisible, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("NewSelectorWaitError(canceled) error = %v, want context.Canceled", err)
	}

	runtime := &fakeRuntime{}
	manager := browser.NewManager(browser.ManagerOptions{
		Isolation: browser.IsolationContainer,
		Runtime:   runtime,
	})
	if err := manager.RemoveUnusedNetworks(context.Background()); err != nil {
		t.Fatalf("RemoveUnusedNetworks() error = %v", err)
	}
	if len(runtime.removed) == 0 {
		t.Fatal("RemoveUnusedNetworks() removed no network, want managed networks removed")
	}
	pool := browser.NewPool(1, browser.WithEgressPolicy(nil))
	if err := pool.Close(); err != nil {
		t.Fatalf("Close(pool with egress policy option) error = %v, want nil", err)
	}
}
