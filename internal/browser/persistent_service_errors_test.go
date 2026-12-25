//go:build !windows

//nolint:gosec // Tests intentionally exercise read-only state directories.
package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPersistentServicePropagatesBrowserOperationErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	service, browser := newCachedFakePersistentService(t)
	if _, err := service.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"}); err != nil {
		t.Fatalf("ListPages(prime) error = %v, want nil", err)
	}
	operationError := errors.New("fake browser operation failed")
	openRequest := OpenPageRequest{ProfileName: "research", SessionName: "live", URL: "https://example.test/new"}
	sessionRequest := SessionRequest{ProfileName: "research", SessionName: "live"}
	selection := PageSelection{ProfileName: "research", SessionName: "live", PageID: "page-1"}

	cases := []struct {
		name string
		set  func()
		call func() error
	}{
		{
			name: "open page",
			set:  func() { browser.openErr = operationError },
			call: func() error { _, err := service.OpenPage(ctx, openRequest); return err },
		},
		{
			name: "list pages in open sync",
			set:  func() { browser.listErr = operationError },
			call: func() error { _, err := service.OpenPage(ctx, openRequest); return err },
		},
		{
			name: "list pages",
			set:  func() { browser.listErr = operationError },
			call: func() error { _, err := service.ListPages(ctx, sessionRequest); return err },
		},
		{
			name: "switch page sync",
			set:  func() { browser.listErr = operationError },
			call: func() error { _, err := service.SwitchPage(ctx, selection); return err },
		},
		{
			name: "switch page",
			set:  func() { browser.switchErr = operationError },
			call: func() error { _, err := service.SwitchPage(ctx, selection); return err },
		},
		{
			name: "close page",
			set:  func() { browser.closePageErr = operationError },
			call: func() error { return service.ClosePage(ctx, selection) },
		},
		{
			name: "click",
			set:  func() { browser.clickErr = operationError },
			call: func() error {
				return service.Click(ctx, InteractionRequest{ProfileName: "research", SessionName: "live", PageID: "page-1"})
			},
		},
		{
			name: "input",
			set:  func() { browser.inputErr = operationError },
			call: func() error {
				return service.Input(ctx, InputRequest{ProfileName: "research", SessionName: "live", PageID: "page-1"})
			},
		},
		{
			name: "wait",
			set:  func() { browser.waitErr = operationError },
			call: func() error {
				return service.Wait(ctx, WaitRequest{ProfileName: "research", SessionName: "live", PageID: "page-1"})
			},
		},
		{
			name: "accessibility",
			set:  func() { browser.treeErr = operationError },
			call: func() error {
				_, err := service.AccessibilityTree(ctx, AccessibilityRequest{
					ProfileName: "research",
					SessionName: "live",
					PageID:      "page-1",
				})
				return err
			},
		},
		{
			name: "challenge",
			set:  func() { browser.challengeErr = operationError },
			call: func() error {
				_, err := service.DetectManualChallenge(ctx, ManualChallengeRequest{
					ProfileName: "research",
					SessionName: "live",
					PageID:      "page-1",
				})
				return err
			},
		},
		{
			name: "download",
			set:  func() { browser.downloadErr = operationError },
			call: func() error {
				_, err := service.Download(ctx, DownloadRequest{
					ProfileName: "research",
					SessionName: "live",
					PageID:      "page-1",
					Path:        filepath.Join(t.TempDir(), "download.bin"),
				})
				return err
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.set()
			defer func() {
				browser.openErr = nil
				browser.listErr = nil
				browser.switchErr = nil
				browser.closePageErr = nil
				browser.clickErr = nil
				browser.inputErr = nil
				browser.waitErr = nil
				browser.treeErr = nil
				browser.challengeErr = nil
				browser.downloadErr = nil
			}()
			if err := testCase.call(); !errors.Is(err, operationError) {
				t.Fatalf("%s error = %v, want operation error", testCase.name, err)
			}
		})
	}
}

func TestPersistentServiceReportsLifecycleWriteFailures(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	service, browser := newCachedFakePersistentService(t)
	if _, err := service.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"}); err != nil {
		t.Fatalf("ListPages(prime) error = %v, want nil", err)
	}
	if err := os.Chmod(service.stateDirs.Local, 0o500); err != nil {
		t.Fatalf("make state dir read-only: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(service.stateDirs.Local, 0o750) })

	if _, err := service.OpenPage(ctx, OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         "https://example.test/new",
	}); err == nil {
		t.Fatal("OpenPage(read-only state) error = nil, want lifecycle error")
	}
	if _, err := service.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"}); err == nil {
		t.Fatal("ListPages(read-only state) error = nil, want lifecycle error")
	}
	if _, err := service.SwitchPage(ctx, PageSelection{
		ProfileName: "research",
		SessionName: "live",
		PageID:      "page-1",
	}); err == nil {
		t.Fatal("SwitchPage(read-only state) error = nil, want lifecycle error")
	}
	if err := service.ClosePage(ctx, PageSelection{
		ProfileName: "research",
		SessionName: "live",
		PageID:      "page-2",
	}); err == nil {
		t.Fatal("ClosePage(read-only state) error = nil, want lifecycle error")
	}
	if err := service.Wait(ctx, WaitRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      "page-1",
	}); err == nil {
		t.Fatal("Wait(read-only state) error = nil, want lifecycle error")
	}
	if _, err := service.AccessibilityTree(ctx, AccessibilityRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      "page-1",
	}); err == nil {
		t.Fatal("AccessibilityTree(read-only state) error = nil, want lifecycle error")
	}
	if _, err := service.DetectManualChallenge(ctx, ManualChallengeRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      "page-1",
	}); err == nil {
		t.Fatal("DetectManualChallenge(read-only state) error = nil, want lifecycle error")
	}
	if _, err := service.Download(ctx, DownloadRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      "page-1",
		Path:        filepath.Join(t.TempDir(), "download.bin"),
	}); err == nil {
		t.Fatal("Download(read-only state) error = nil, want lifecycle error")
	}
	if err := service.Click(ctx, InteractionRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      "page-1",
	}); err != nil {
		t.Fatalf("Click(read-only state) error = %v, want logged lifecycle failure", err)
	}
	if err := service.Input(ctx, InputRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      "page-1",
	}); err != nil {
		t.Fatalf("Input(read-only state) error = %v, want logged lifecycle failure", err)
	}
	if len(browser.actions) == 0 {
		t.Fatal("browser actions = empty, want click and input recorded")
	}
}

func TestPersistentServiceDownloadReportsUnsupportedAndWriteErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	service, browser := newCachedFakePersistentService(t)
	if _, err := service.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"}); err != nil {
		t.Fatalf("ListPages(prime) error = %v, want nil", err)
	}
	request := DownloadRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      "page-1",
		Path:        filepath.Join(t.TempDir(), "nested", "download.bin"),
	}

	service.cacheConnection("local", "ws://fake", browserConnectionWithoutDownload{BrowserConnection: browser})
	_, unsupportedErr := service.Download(ctx, request)
	assertCapabilityError(t, unsupportedErr, EngineChrome, CapabilityDownload)
	service.cacheConnection("local", "ws://fake", browser)

	browser.hasDownloadResult = true
	browser.downloadResult = CapturedDownload{Bytes: 42}
	if _, err := service.Download(ctx, request); err == nil {
		t.Fatal("Download(unsupported bytes) error = nil, want byte type error")
	}
	browser.downloadResult = CapturedDownload{Bytes: []byte("download")}
	parentFile := filepath.Join(t.TempDir(), "parent-file")
	if err := os.WriteFile(parentFile, []byte("file"), 0o600); err != nil {
		t.Fatalf("write parent file: %v", err)
	}
	request.Path = filepath.Join(parentFile, "download.bin")
	if _, err := service.Download(ctx, request); err == nil {
		t.Fatal("Download(unwritable path) error = nil, want write error")
	}
}

func TestPersistentServiceRejectsPageBeyondLimitAndKeepsLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stateDirs := newTestStateDirs(t)
	browser := newFakePersistentBrowser()
	browser.pages = []PageInfo{{ID: "page-1", URL: "https://example.test", Active: true}}
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: stateDirs,
		Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://fake": browser}),
		Clock:     fixedPersistentClock,
		Lifecycle: LifecycleOptions{MaxPages: 1},
	})
	writeTestState(t, stateDirs.Local, map[string]any{
		"debug_url": "ws://fake",
		"owned":     false,
	})
	service.cacheConnection("local", "ws://fake", browser)
	if _, err := service.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"}); err != nil {
		t.Fatalf("ListPages(prime page limit) error = %v, want nil", err)
	}
	_, err := service.OpenPage(ctx, OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         "https://example.test/second",
	})
	if err == nil {
		t.Fatal("OpenPage(page limit) error = nil, want page limit error")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "page limit") {
		t.Fatalf("OpenPage(page limit) error = %q, want page limit named", err)
	}
	pages, err := service.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"})
	if err != nil {
		t.Fatalf("ListPages(after page limit) error = %v, want nil", err)
	}
	assertPageIDs(t, pages, []string{"page-1"})
}

func TestPersistentServiceStateFileErrors(t *testing.T) {
	stateDirs := newTestStateDirs(t)
	service := NewPersistentService(PersistentServiceOptions{StateDirs: stateDirs})
	stateDirectory := filepath.Join(stateDirs.Local, persistentStateFileName)
	if err := os.MkdirAll(stateDirectory, 0o750); err != nil {
		t.Fatalf("create state directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stateDirectory, "keep"), []byte("keep"), 0o600); err != nil {
		t.Fatalf("write state directory marker: %v", err)
	}
	if err := service.removeState("local"); err == nil {
		t.Fatal("removeState(directory) error = nil, want removal error")
	}
	if _, err := service.loadState("local"); err == nil {
		t.Fatal("loadState(directory) error = nil, want read error")
	}
	if err := os.RemoveAll(stateDirectory); err != nil {
		t.Fatalf("remove state directory: %v", err)
	}
	writeTestState(t, stateDirs.Local, map[string]any{"owned": false})
	if _, err := service.loadState("local"); !errors.Is(err, ErrBrowserStateCorrupt) {
		t.Fatalf("loadState(missing debug URL) error = %v, want ErrBrowserStateCorrupt", err)
	}
	fileDir := filepath.Join(t.TempDir(), "state-file")
	if err := os.WriteFile(fileDir, []byte("file"), 0o600); err != nil {
		t.Fatalf("write state file: %v", err)
	}
	brokenDirs := StateDirs{Local: fileDir, Global: stateDirs.Global}
	broken := NewPersistentService(PersistentServiceOptions{StateDirs: brokenDirs})
	if err := broken.saveState(persistentBrowserState{Scope: "local"}); err == nil {
		t.Fatal("saveState(file parent) error = nil, want write error")
	}
}

type browserConnectionWithoutDownload struct {
	BrowserConnection
}

func newCachedFakePersistentService(t *testing.T) (*PersistentService, *fakePersistentBrowser) {
	t.Helper()
	stateDirs := newTestStateDirs(t)
	browser := newFakePersistentBrowser()
	browser.pages = []PageInfo{
		{ID: "page-1", URL: "https://example.test/one", Active: true},
		{ID: "page-2", URL: "https://example.test/two"},
	}
	service := NewPersistentService(PersistentServiceOptions{
		Engine:    EngineChrome,
		StateDirs: stateDirs,
		Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://fake": browser}),
		Clock:     fixedPersistentClock,
	})
	writeTestState(t, stateDirs.Local, map[string]any{
		"debug_url":      "ws://fake",
		"owned":          false,
		"active_page_id": "page-1",
	})
	service.cacheConnection("local", "ws://fake", browser)
	return service, browser
}

type lifecycleOnlyConnection struct{}

func (lifecycleOnlyConnection) Ping(context.Context) error       { return nil }
func (lifecycleOnlyConnection) Close(context.Context) error      { return nil }
func (lifecycleOnlyConnection) Disconnect(context.Context) error { return nil }

type pageOnlyConnection struct {
	pages []PageInfo
}

func (connection pageOnlyConnection) Ping(context.Context) error       { return nil }
func (connection pageOnlyConnection) Close(context.Context) error      { return nil }
func (connection pageOnlyConnection) Disconnect(context.Context) error { return nil }
func (connection pageOnlyConnection) OpenPage(context.Context, OpenPageRequest) (PageInfo, error) {
	return PageInfo{}, nil
}
func (connection pageOnlyConnection) ListPages(context.Context, SessionRequest) ([]PageInfo, error) {
	return connection.pages, nil
}
func (connection pageOnlyConnection) SwitchPage(context.Context, PageSelection) (PageInfo, error) {
	return PageInfo{}, nil
}
func (connection pageOnlyConnection) ClosePage(context.Context, PageSelection) error { return nil }

type staticConnectionConnector struct {
	connection BrowserConnection
}

func (connector staticConnectionConnector) ConnectBrowser(context.Context, string) (BrowserConnection, error) {
	return connector.connection, nil
}

func newCapabilityService(t *testing.T, engine Engine, connection BrowserConnection) *PersistentService {
	t.Helper()
	stateDirs := newTestStateDirs(t)
	writeTestState(t, stateDirs.Local, map[string]any{
		"engine":         string(engine),
		"debug_url":      "ws://capabilities",
		"owned":          false,
		"active_page_id": "page-1",
	})
	return NewPersistentService(PersistentServiceOptions{
		Engine:    engine,
		StateDirs: stateDirs,
		Connector: staticConnectionConnector{connection: connection},
		Policy:    InteractiveRequestPolicy(),
	})
}

func assertCapabilityError(t *testing.T, err error, engine Engine, capability Capability) {
	t.Helper()
	if !errors.Is(err, ErrCapabilityUnsupported) {
		t.Fatalf("error = %v, want ErrCapabilityUnsupported", err)
	}
	var capabilityErr *CapabilityUnsupportedError
	if !errors.As(err, &capabilityErr) {
		t.Fatalf("error type = %T, want *CapabilityUnsupportedError", err)
	}
	if capabilityErr.Engine != engine || capabilityErr.Capability != capability {
		t.Fatalf("capability error = %#v, want engine %q capability %q", capabilityErr, engine, capability)
	}
	if !strings.Contains(err.Error(), string(engine)) || !strings.Contains(err.Error(), string(capability)) {
		t.Fatalf("capability error = %q, want engine and capability", err)
	}
}

func TestPersistentServiceReportsMissingConnectionCapabilities(t *testing.T) {
	ctx := context.Background()
	service := newCapabilityService(t, EngineObscura, lifecycleOnlyConnection{})

	_, err := service.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"})
	assertCapabilityError(t, err, EngineObscura, CapabilityPersistentPages)
	_, err = service.OpenPage(ctx, OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test",
	})
	assertCapabilityError(t, err, EngineObscura, CapabilityPersistentPages)
	err = service.Click(ctx, InteractionRequest{ProfileName: "research", SessionName: "live", Selector: "button"})
	assertCapabilityError(t, err, EngineObscura, CapabilityInteraction)
	err = service.Input(ctx, InputRequest{
		ProfileName: "research", SessionName: "live", Selector: "input", Text: "query",
	})
	assertCapabilityError(t, err, EngineObscura, CapabilityInteraction)
	err = service.Wait(ctx, WaitRequest{ProfileName: "research", SessionName: "live", Selector: "main"})
	assertCapabilityError(t, err, EngineObscura, CapabilityInteraction)
	_, err = service.Download(ctx, DownloadRequest{
		ProfileName: "research", SessionName: "live", Selector: "a", Path: filepath.Join(t.TempDir(), "file.bin"),
	})
	assertCapabilityError(t, err, EngineObscura, CapabilityDownload)
}

func TestPersistentServiceReportsMissingCurrentAndInspectionCapabilities(t *testing.T) {
	ctx := context.Background()
	connection := pageOnlyConnection{pages: []PageInfo{
		{ID: "page-1", URL: "https://example.test", Active: true},
	}}
	service := newCapabilityService(t, EngineMoli, connection)

	_, err := service.AccessibilityTree(ctx, AccessibilityRequest{
		ProfileName: "research", SessionName: "live", PageID: "page-1",
	})
	assertCapabilityError(t, err, EngineMoli, CapabilityAccessibility)
	_, err = service.DetectManualChallenge(ctx, ManualChallengeRequest{
		ProfileName: "research", SessionName: "live", PageID: "page-1",
	})
	assertCapabilityError(t, err, EngineMoli, CapabilityManualChallenge)
	err = service.Screenshot(ctx, ScreenshotRequest{
		Path:        filepath.Join(t.TempDir(), "shot.png"),
		ProfileName: "research", SessionName: "live", PageID: "page-1",
	})
	assertCapabilityError(t, err, EngineMoli, CapabilityCurrentCapture)
	err = service.PDF(ctx, PDFRequest{
		Path:        filepath.Join(t.TempDir(), "page.pdf"),
		ProfileName: "research", SessionName: "live", PageID: "page-1",
	})
	assertCapabilityError(t, err, EngineMoli, CapabilityCurrentCapture)
	_, err = service.ResponseMetadata(ctx, ResponseMetadataRequest{
		ProfileName: "research", SessionName: "live", PageID: "page-1",
	})
	assertCapabilityError(t, err, EngineMoli, CapabilityCurrentCapture)
}
