//go:build browser

package browser

import (
	"bytes"
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/egress"
)

func TestPersistentServiceRealBrowserSequentialOperations(t *testing.T) {
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/one":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>First persistent page</title>
<button id="click" onclick="const marker = document.createElement('span'); marker.id = 'clicked'; marker.textContent = 'clicked'; document.body.append(marker)">Press me</button>
<input id="input" oninput="document.getElementById('echo').textContent = this.value">
<span id="echo"></span>
<span id="late" style="display:none">late</span>
<script>setTimeout(() => { document.getElementById('late').style.display = 'block'; }, 400);</script>`))
		case "/two":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>Second persistent page</title><h1>Second</h1>`))
		case "/captcha":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>Manual check</title><main>Please verify you are human. CAPTCHA required.</main>`))
		case "/download":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>Download page</title>
<a id="download" href="/fixture.txt" download="fixture.txt">Download fixture</a>`))
		case "/fixture.txt":
			w.Header().Set("Content-Disposition", `attachment; filename="fixture.txt"`)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("persistent download fixture"))
		case "/print":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<!doctype html><title>Printable persistent</title><h1>Printable report</h1>`))
		case "/metadata":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("X-Skixx-Test", "persistent")
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte("metadata body"))
		default:
			http.NotFound(w, r)
		}
	})

	stateDirs := newBrowserStateDirs(t)
	stateless := newBrowserPool(t, WithEgressPolicy(egress.TestPolicy()))
	service := newRealPersistentService(t, stateDirs, InteractiveRequestPolicy(), stateless)
	ctx := newBrowserTestContext(t, 90*time.Second)

	started, err := service.Start(ctx, StartRequest{Scope: "local", Profile: "research"})
	handleBrowserUnavailable(t, err)
	if err != nil {
		t.Fatalf("Start(real persistent browser) error = %v, want nil", err)
	}
	if started.Status != "running" || !started.Owned || started.DebugURL == "" || started.BrowserPID <= 0 {
		t.Fatalf("Start(real persistent browser) = %#v, want running owned browser", started)
	}
	if service.ActiveBrowsers() != 1 {
		t.Fatalf("ActiveBrowsers() = %d, want 1", service.ActiveBrowsers())
	}
	status, err := service.Status(ctx, StatusRequest{Scope: "local"})
	if err != nil {
		t.Fatalf("Status(real persistent browser) error = %v, want nil", err)
	}
	if status.Status != "running" {
		t.Fatalf("Status(real persistent browser) = %#v, want running", status)
	}

	first, err := service.OpenPage(ctx, OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         server.URL + "/one",
	})
	if err != nil {
		t.Fatalf("OpenPage(first) error = %v, want nil", err)
	}
	if first.ID == "" || first.Title != "First persistent page" || !first.Active {
		t.Fatalf("OpenPage(first) = %#v, want active titled page", first)
	}
	second, err := service.OpenPage(ctx, OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         server.URL + "/two",
	})
	if err != nil {
		t.Fatalf("OpenPage(second) error = %v, want nil", err)
	}
	pages, err := service.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"})
	if err != nil {
		t.Fatalf("ListPages(real browser) error = %v, want nil", err)
	}
	assertPageIDs(t, pages, []string{first.ID, second.ID})
	assertActivePage(t, pages, second.ID)

	switched, err := service.SwitchPage(ctx, PageSelection{
		ProfileName: "research",
		SessionName: "live",
		PageID:      first.ID,
	})
	if err != nil {
		t.Fatalf("SwitchPage(real browser) error = %v, want nil", err)
	}
	if switched.ID != first.ID || !switched.Active {
		t.Fatalf("SwitchPage(real browser) = %#v, want first active", switched)
	}

	if err := service.Wait(ctx, WaitRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      first.ID,
		Selector:    "#late",
		State:       WaitAttached,
	}); err != nil {
		t.Fatalf("Wait(attached) error = %v, want nil", err)
	}
	visibleCtx, cancelVisible := context.WithTimeout(ctx, 10*time.Second)
	defer cancelVisible()
	if err := service.Wait(visibleCtx, WaitRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      first.ID,
		Selector:    "#late",
		State:       WaitVisible,
	}); err != nil {
		t.Fatalf("Wait(visible) error = %v, want nil", err)
	}
	if err := service.Click(ctx, InteractionRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      first.ID,
		Selector:    "#click",
		Host:        "127.0.0.1",
	}); err != nil {
		t.Fatalf("Click(real browser) error = %v, want nil", err)
	}
	if err := service.Wait(ctx, WaitRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      first.ID,
		Selector:    "#clicked",
		State:       WaitAttached,
	}); err != nil {
		t.Fatalf("Wait(click marker) error = %v, want nil", err)
	}
	if err := service.Input(ctx, InputRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      first.ID,
		Selector:    "#input",
		Text:        "persistent input",
		Host:        "127.0.0.1",
	}); err != nil {
		t.Fatalf("Input(real browser) error = %v, want nil", err)
	}
	if err := service.Wait(ctx, WaitRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      first.ID,
		Selector:    "#echo",
		State:       WaitAttached,
	}); err != nil {
		t.Fatalf("Wait(input marker) error = %v, want nil", err)
	}
	tree, err := service.AccessibilityTree(ctx, AccessibilityRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      first.ID,
		MaxDepth:    4,
	})
	if err != nil {
		t.Fatalf("AccessibilityTree(real browser) error = %v, want nil", err)
	}
	if !accessibilityTreeContains(tree, "Press me") {
		t.Fatalf("AccessibilityTree(real browser) = %#v, want button name Press me", tree.Nodes)
	}

	challengePage, err := service.OpenPage(ctx, OpenPageRequest{
		ProfileName: "research",
		SessionName: "challenge",
		URL:         server.URL + "/captcha",
	})
	if err != nil {
		t.Fatalf("OpenPage(challenge) error = %v, want nil", err)
	}
	challenge, err := service.DetectManualChallenge(ctx, ManualChallengeRequest{
		ProfileName: "research",
		SessionName: "challenge",
		PageID:      challengePage.ID,
	})
	if err != nil {
		t.Fatalf("DetectManualChallenge(real browser) error = %v, want nil", err)
	}
	if !challenge.ManualRequired || challenge.Kind != "captcha" || challenge.Solved {
		t.Fatalf("DetectManualChallenge(real browser) = %#v, want unsolved captcha", challenge)
	}
	if err := service.ClosePage(ctx, PageSelection{
		ProfileName: "research",
		SessionName: "challenge",
		PageID:      challengePage.ID,
	}); err != nil {
		t.Fatalf("ClosePage(challenge) error = %v, want nil", err)
	}

	downloadPage, err := service.OpenPage(ctx, OpenPageRequest{
		ProfileName: "research",
		SessionName: "downloads",
		URL:         server.URL + "/download",
	})
	if err != nil {
		t.Fatalf("OpenPage(download) error = %v, want nil", err)
	}
	downloadPath := filepath.Join(t.TempDir(), "nested", "fixture.txt")
	download, err := service.Download(ctx, DownloadRequest{
		ProfileName: "research",
		SessionName: "downloads",
		PageID:      downloadPage.ID,
		Selector:    "#download",
		Path:        downloadPath,
		Host:        "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("Download(real browser) error = %v, want nil", err)
	}
	if download.Path != downloadPath {
		t.Fatalf("Download(real browser) path = %q, want %q", download.Path, downloadPath)
	}
	downloadedBytes, err := os.ReadFile(downloadPath) //nolint:gosec // Test path is controlled under t.TempDir.
	if err != nil {
		t.Fatalf("read downloaded fixture: %v", err)
	}
	if !bytes.Equal(downloadedBytes, []byte("persistent download fixture")) {
		t.Fatalf("downloaded fixture = %q, want persistent fixture", downloadedBytes)
	}
	if err := service.ClosePage(ctx, PageSelection{
		ProfileName: "research",
		SessionName: "downloads",
		PageID:      downloadPage.ID,
	}); err != nil {
		t.Fatalf("ClosePage(download) error = %v, want nil", err)
	}

	metadata, err := service.ResponseMetadata(ctx, ResponseMetadataRequest{URL: server.URL + "/metadata"})
	if err != nil {
		t.Fatalf("ResponseMetadata(persistent service) error = %v, want nil", err)
	}
	if metadata.Status != http.StatusAccepted {
		t.Fatalf("ResponseMetadata(persistent service) status = %d, want %d", metadata.Status, http.StatusAccepted)
	}
	screenshotPath := filepath.Join(t.TempDir(), "persistent.png")
	if err := service.Screenshot(ctx, ScreenshotRequest{URL: server.URL + "/one", Path: screenshotPath}); err != nil {
		t.Fatalf("Screenshot(persistent service) error = %v, want nil", err)
	}
	requireNonEmptyFile(t, screenshotPath)
	pdfPath := filepath.Join(t.TempDir(), "persistent.pdf")
	if err := service.PDF(ctx, PDFRequest{URL: server.URL + "/print", Path: pdfPath}); err != nil {
		t.Fatalf("PDF(persistent service) error = %v, want nil", err)
	}
	requireFilePrefix(t, pdfPath, "%PDF-")

	reapReport, err := service.ReapAll(ctx, ReapOptions{})
	if err != nil {
		t.Fatalf("ReapAll(real persistent browser) error = %v, want nil", err)
	}
	if reapReport.Failed != 0 {
		t.Fatalf("ReapAll(real persistent browser) failed = %d, want 0", reapReport.Failed)
	}

	reconnected := newRealPersistentService(t, stateDirs, InteractiveRequestPolicy(), stateless)
	if err := reconnected.ClosePage(ctx, PageSelection{
		ProfileName: "research",
		SessionName: "live",
		PageID:      second.ID,
	}); err != nil {
		t.Fatalf("ClosePage(reconnected browser) error = %v, want nil", err)
	}
	pages, err = reconnected.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"})
	if err != nil {
		t.Fatalf("ListPages(reconnected browser) error = %v, want nil", err)
	}
	assertPageIDs(t, pages, []string{first.ID})
	assertActivePage(t, pages, first.ID)
	restored, err := reconnected.SwitchPage(ctx, PageSelection{
		ProfileName: "research",
		SessionName: "live",
		PageID:      first.ID,
	})
	if err != nil {
		t.Fatalf("SwitchPage(reconnected browser) error = %v, want nil", err)
	}
	if restored.ID != first.ID || !restored.Active {
		t.Fatalf("SwitchPage(reconnected browser) = %#v, want first active", restored)
	}
	if err := reconnected.Click(ctx, InteractionRequest{
		ProfileName: "research",
		SessionName: "live",
		PageID:      first.ID,
		Selector:    "#click",
		Host:        "127.0.0.1",
	}); err != nil {
		t.Fatalf("Click(reconnected browser) error = %v, want nil", err)
	}

	stopped, err := reconnected.Stop(ctx, StopRequest{Scope: "local"})
	if err != nil {
		t.Fatalf("Stop(reconnected browser) error = %v, want nil", err)
	}
	if stopped.Status != "stopped" {
		t.Fatalf("Stop(reconnected browser) = %#v, want stopped", stopped)
	}
	missing, err := reconnected.Status(ctx, StatusRequest{Scope: "local"})
	if err != nil {
		t.Fatalf("Status(after stop) error = %v, want nil", err)
	}
	if missing.Status != "missing" {
		t.Fatalf("Status(after stop) = %#v, want missing", missing)
	}
}

func newBrowserStateDirs(t *testing.T) StateDirs {
	t.Helper()
	root := newBrowserTempDir(t)
	return StateDirs{
		Local:  filepath.Join(root, "local"),
		Global: filepath.Join(root, "global"),
	}
}

func newRealPersistentService(
	t *testing.T,
	stateDirs StateDirs,
	policy RequestPolicy,
	stateless StatelessBrowserService,
) *PersistentService {
	t.Helper()
	factory, factoryErr := NewEngineRegistry().Factory(EngineChrome)
	if factoryErr != nil {
		t.Fatalf("Factory(chrome) error = %v", factoryErr)
	}
	launcher, launchErr := factory.NewPersistentLauncher(context.Background(), EngineLaunchOptions{
		Isolation: IsolationHost,
	})
	if launchErr != nil {
		t.Fatalf("NewPersistentLauncher(chrome) error = %v", launchErr)
	}
	connector, connectErr := factory.NewPersistentConnector(EngineConnectOptions{
		Engine: EngineChrome, Policy: policy,
	})
	if connectErr != nil {
		t.Fatalf("NewPersistentConnector(chrome) error = %v", connectErr)
	}
	service := NewPersistentService(PersistentServiceOptions{
		Engine:           EngineChrome,
		StateDirs:        stateDirs,
		Launcher:         launcher,
		Connector:        connector,
		BrowserBin:       resolveBrowserBin(t),
		Policy:           policy,
		Stateless:        stateless,
		TerminateProcess: DefaultTerminateProcess,
		Isolation:        IsolationHost,
	})
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, _ = service.Stop(stopCtx, StopRequest{Scope: "local"})
		_, _ = service.Stop(stopCtx, StopRequest{Scope: "global"})
	})
	return service
}

func accessibilityTreeContains(tree AccessibilityTree, name string) bool {
	for _, node := range tree.Nodes {
		if strings.Contains(node.Name, name) {
			return true
		}
	}
	return false
}
