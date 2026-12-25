package browser_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/alnah/skixx/internal/browser"
)

type moliTestConnection interface {
	browser.BrowserConnection
	browser.StatelessConnection
	OpenPage(context.Context, browser.OpenPageRequest) (browser.PageInfo, error)
	ListPages(context.Context, browser.SessionRequest) ([]browser.PageInfo, error)
	SwitchPage(context.Context, browser.PageSelection) (browser.PageInfo, error)
	ClosePage(context.Context, browser.PageSelection) error
	Click(context.Context, browser.InteractionRequest) error
	Input(context.Context, browser.InputRequest) error
	Wait(context.Context, browser.WaitRequest) error
	AccessibilityTree(context.Context, browser.AccessibilityRequest) (browser.AccessibilityTree, error)
	Download(context.Context, browser.DownloadRequest) (browser.CapturedDownload, error)
	CapturePDF(context.Context, browser.PDFRequest) ([]byte, error)
	CaptureCurrentScreenshot(context.Context, browser.PageSelection, browser.ScreenshotRequest) ([]byte, error)
	CaptureCurrentPDF(context.Context, browser.PageSelection, browser.PDFRequest) ([]byte, error)
	CurrentResponseMetadata(
		context.Context, browser.PageSelection, browser.ResponseMetadataRequest,
	) (browser.ResponseMetadata, error)
	DetectManualChallenge(context.Context, browser.ManualChallengeRequest) (browser.ManualChallengeResult, error)
	RehydratePageContexts(context.Context) error
}

func connectMoliTestConnection(
	t *testing.T,
	url string,
	policy browser.RequestPolicy,
) moliTestConnection {
	t.Helper()
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineMoli)
	if err != nil {
		t.Fatalf("Factory(moli) error = %v", err)
	}
	connector, err := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineMoli,
		Policy: policy,
	})
	if err != nil {
		t.Fatalf("NewPersistentConnector(moli) error = %v", err)
	}
	rawConnection, err := connector.ConnectBrowser(context.Background(), url)
	if err != nil {
		t.Fatalf("ConnectBrowser() error = %v", err)
	}
	connection, ok := rawConnection.(moliTestConnection)
	if !ok {
		t.Fatalf("Moli connection type = %T, missing capability methods", rawConnection)
	}
	t.Cleanup(func() { _ = connection.Disconnect(context.Background()) })
	return connection
}

func TestMoliConnectionStatelessPageCaptureAndPDF(t *testing.T) {
	server := startFakeMoliServer(t)
	connection := connectMoliTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	pageURL := server.http.URL + "/page"

	loaded, err := connection.OpenStatelessPage(ctx, browser.PageRequest{URL: pageURL})
	if err != nil {
		t.Fatalf("OpenStatelessPage() error = %v", err)
	}
	if loaded.URL != pageURL || loaded.Status != 201 || !strings.Contains(loaded.HTML, "Moli Test") {
		t.Fatalf("OpenStatelessPage() = %#v", loaded)
	}
	if loaded.Timings.Total <= 0 || loaded.Timings.Navigation < 0 || loaded.Timings.Body < 0 {
		t.Fatalf("OpenStatelessPage timings = %#v", loaded.Timings)
	}
	image, err := connection.CaptureScreenshot(ctx, browser.ScreenshotRequest{URL: pageURL})
	if err != nil {
		t.Fatalf("CaptureScreenshot() error = %v", err)
	}
	if string(image) != "PNG-DATA" {
		t.Fatalf("screenshot bytes = %q", image)
	}
	pdf, err := connection.CapturePDF(ctx, browser.PDFRequest{URL: pageURL})
	if err != nil {
		t.Fatalf("CapturePDF() error = %v", err)
	}
	if !strings.HasPrefix(string(pdf), "%PDF") {
		t.Fatalf("pdf prefix = %q", pdf)
	}
}

func TestMoliConnectionPersistentPageOperations(t *testing.T) {
	server := startFakeMoliServer(t)
	connection := connectMoliTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	pageURL := server.http.URL + "/page"

	page, err := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         pageURL,
	})
	if err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	if page.ID == "" || page.URL != pageURL || page.Status != 201 || !page.Active {
		t.Fatalf("OpenPage() = %#v", page)
	}
	exerciseMoliPageListing(ctx, t, connection, page)
	exerciseMoliInteraction(ctx, t, connection, page)
	exerciseMoliInspection(ctx, t, connection, server, page)
	exerciseMoliCapture(ctx, t, connection, page)
	exerciseMoliDownload(ctx, t, connection, page)
	if closeErr := connection.ClosePage(ctx, browser.PageSelection{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	}); closeErr != nil {
		t.Fatalf("ClosePage() error = %v", closeErr)
	}
	pages, err := connection.ListPages(ctx, browser.SessionRequest{ProfileName: "research", SessionName: "live"})
	if err != nil {
		t.Fatalf("ListPages(after close) error = %v", err)
	}
	if len(pages) != 0 {
		t.Fatalf("ListPages(after close) = %#v", pages)
	}
}

func exerciseMoliPageListing(
	ctx context.Context,
	t *testing.T,
	connection moliTestConnection,
	page browser.PageInfo,
) {
	t.Helper()
	pages, err := connection.ListPages(ctx, browser.SessionRequest{ProfileName: "research", SessionName: "live"})
	if err != nil {
		t.Fatalf("ListPages() error = %v", err)
	}
	if len(pages) != 1 || pages[0].ID != page.ID || !pages[0].Active {
		t.Fatalf("ListPages() = %#v", pages)
	}
	switched, err := connection.SwitchPage(ctx, browser.PageSelection{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	})
	if err != nil || switched.ID != page.ID || !switched.Active {
		t.Fatalf("SwitchPage() = (%#v, %v)", switched, err)
	}
}

func exerciseMoliInteraction(
	ctx context.Context,
	t *testing.T,
	connection moliTestConnection,
	page browser.PageInfo,
) {
	t.Helper()
	interaction := browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, Selector: "#go",
	}
	if clickErr := connection.Click(ctx, interaction); clickErr != nil {
		t.Fatalf("Click() error = %v", clickErr)
	}
	if clickErr := connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, Selector: "#missing",
	}); !errors.Is(clickErr, browser.ErrSelectorNotFound) {
		t.Fatalf("Click(missing) error = %v, want ErrSelectorNotFound", clickErr)
	}
	if inputErr := connection.Input(ctx, browser.InputRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
		Selector: "#go", Text: "hello",
	}); inputErr != nil {
		t.Fatalf("Input() error = %v", inputErr)
	}
	if waitErr := connection.Wait(ctx, browser.WaitRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
		Selector: "#go", State: browser.WaitVisible,
	}); waitErr != nil {
		t.Fatalf("Wait() error = %v", waitErr)
	}
}

func exerciseMoliInspection(
	ctx context.Context,
	t *testing.T,
	connection moliTestConnection,
	server *fakeMoliServer,
	page browser.PageInfo,
) {
	t.Helper()
	tree, err := connection.AccessibilityTree(ctx, browser.AccessibilityRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	})
	if err != nil {
		t.Fatalf("AccessibilityTree() error = %v", err)
	}
	if len(tree.Nodes) != 1 || tree.Nodes[0].ID != "7" || tree.Nodes[0].Name != "Go" {
		t.Fatalf("AccessibilityTree() = %#v", tree)
	}
	challenge, err := connection.DetectManualChallenge(ctx, browser.ManualChallengeRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	})
	if err != nil {
		t.Fatalf("DetectManualChallenge() error = %v", err)
	}
	if challenge.ManualRequired {
		t.Fatalf("DetectManualChallenge(default page) = %#v", challenge)
	}
	server.mu.Lock()
	server.html = `<html><body>Please verify you are human</body></html>`
	server.mu.Unlock()
	challenge, err = connection.DetectManualChallenge(ctx, browser.ManualChallengeRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	})
	if err != nil {
		t.Fatalf("DetectManualChallenge(captcha) error = %v", err)
	}
	if !challenge.ManualRequired || challenge.Kind != "captcha" {
		t.Fatalf("DetectManualChallenge(captcha) = %#v", challenge)
	}
}

func exerciseMoliCapture(
	ctx context.Context,
	t *testing.T,
	connection moliTestConnection,
	page browser.PageInfo,
) {
	t.Helper()
	selection := browser.PageSelection{ProfileName: "research", SessionName: "live", PageID: page.ID}
	currentImage, err := connection.CaptureCurrentScreenshot(ctx, selection, browser.ScreenshotRequest{})
	if err != nil || string(currentImage) != "PNG-DATA" {
		t.Fatalf("CaptureCurrentScreenshot() = (%q, %v)", currentImage, err)
	}
	currentPDF, err := connection.CaptureCurrentPDF(ctx, selection, browser.PDFRequest{})
	if err != nil || !strings.HasPrefix(string(currentPDF), "%PDF") {
		t.Fatalf("CaptureCurrentPDF() = (%q, %v)", currentPDF, err)
	}
	metadataServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("metadata"))
	}))
	t.Cleanup(metadataServer.Close)
	if _, metadataErr := connection.CurrentResponseMetadata(
		ctx, selection, browser.ResponseMetadataRequest{URL: metadataServer.URL},
	); metadataErr == nil {
		t.Fatal("CurrentResponseMetadata(public default policy loopback) error = nil, want egress error")
	}
}

func exerciseMoliDownload(
	ctx context.Context,
	t *testing.T,
	connection moliTestConnection,
	page browser.PageInfo,
) {
	t.Helper()
	downloadDir := t.TempDir()
	connectionForDownload, ok := connection.(interface {
		SetDownloadDir(string, string)
	})
	if !ok {
		t.Fatal("Moli connection does not implement SetDownloadDir")
	}
	connectionForDownload.SetDownloadDir(downloadDir, "")
	download, err := connection.Download(ctx, browser.DownloadRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, Selector: "#dl",
	})
	if err != nil {
		t.Fatalf("Download() error = %v", err)
	}
	data, ok := download.Bytes.([]byte)
	if !ok || string(data) != "moli-download" {
		t.Fatalf("Download() bytes = %#v", download.Bytes)
	}
}

func TestMoliConnectionReconnectRestoresPagesFromTargets(t *testing.T) {
	server := startFakeMoliServer(t)
	first := connectMoliTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	pageURL := server.http.URL + "/reconnect"
	page, err := first.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: pageURL,
	})
	if err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	second := connectMoliTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	pages, err := second.ListPages(ctx, browser.SessionRequest{ProfileName: "research", SessionName: "live"})
	if err != nil {
		t.Fatalf("ListPages(reconnected) error = %v", err)
	}
	if len(pages) != 1 || pages[0].ID != page.ID || pages[0].URL != pageURL {
		t.Fatalf("ListPages(reconnected) = %#v, want page %q", pages, page.ID)
	}
}

func TestMoliConnectionReadOnlyPolicyBlocksMethodsAndWebSockets(t *testing.T) {
	server := startFakeMoliServer(t)
	server.onFetchEnable = sendMoliReadOnlyFetchEvents
	connection := connectMoliTestConnection(t, server.url, browser.ReadOnlyRequestPolicy())
	ctx := context.Background()
	if _, err := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: server.http.URL + "/policy",
	}); err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	assertMoliReadOnlyPolicyCommands(t, server)
	waitForMoliFetchDecisions(t, server)
	assertMoliFetchDecisions(t, server)
}

func sendMoliReadOnlyFetchEvents(ctx context.Context, conn *websocket.Conn) {
	_ = writeMoliEvent(ctx, conn, "", "Fetch.requestPaused", map[string]any{
		"requestId":    "post-request",
		"request":      map[string]any{"url": "https://example.test/form", "method": "POST"},
		"resourceType": "Document",
	})
	_ = writeMoliEvent(ctx, conn, "", "Fetch.requestPaused", map[string]any{
		"requestId":    "ws-request",
		"request":      map[string]any{"url": "wss://example.test/socket", "method": "GET"},
		"resourceType": "WebSocket",
	})
	_ = writeMoliEvent(ctx, conn, "", "Fetch.requestPaused", map[string]any{
		"requestId":    "get-request",
		"request":      map[string]any{"url": "https://example.test/", "method": "GET"},
		"resourceType": "Document",
	})
}

func assertMoliReadOnlyPolicyCommands(t *testing.T, server *fakeMoliServer) {
	t.Helper()
	scripts := server.commandParams("Page.addScriptToEvaluateOnNewDocument")
	if len(scripts) == 0 || !strings.Contains(string(scripts[0]), "WebSocket") {
		t.Fatalf("websocket block scripts = %s", scripts)
	}
	if server.commandCount("Fetch.enable") == 0 {
		t.Fatal("Fetch.enable not called under read-only policy")
	}
	params := server.commandParams("Fetch.enable")
	var enable struct {
		Patterns []map[string]any `json:"patterns"`
	}
	if err := json.Unmarshal(params[0], &enable); err != nil || len(enable.Patterns) == 0 {
		t.Fatalf("Fetch.enable params = %s, %v", params[0], err)
	}
}

func waitForMoliFetchDecisions(t *testing.T, server *fakeMoliServer) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if server.commandCount("Fetch.failRequest") >= 2 &&
			server.commandCount("Fetch.continueRequest") >= 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func assertMoliFetchDecisions(t *testing.T, server *fakeMoliServer) {
	t.Helper()
	failed := server.commandParams("Fetch.failRequest")
	if len(failed) != 2 {
		t.Fatalf("Fetch.failRequest count = %d, want 2: %s", len(failed), failed)
	}
	failedIDs := map[string]bool{}
	for _, raw := range failed {
		var params struct {
			RequestID string `json:"requestId"`
		}
		if err := json.Unmarshal(raw, &params); err != nil {
			t.Fatalf("decode fail params: %v", err)
		}
		failedIDs[params.RequestID] = true
	}
	if !failedIDs["post-request"] || !failedIDs["ws-request"] {
		t.Fatalf("failed requests = %#v, want POST and WebSocket blocked", failedIDs)
	}
	continued := server.commandParams("Fetch.continueRequest")
	if len(continued) != 1 || !strings.Contains(string(continued[0]), "get-request") {
		t.Fatalf("continued requests = %s, want GET allowed", continued)
	}
}

func TestMoliConnectionReportsNavigationStatusFromNetworkEvent(t *testing.T) {
	server := startFakeMoliServer(t)
	server.omitNavigationStatus = true
	server.emitNavigationResponse = true
	connection := connectMoliTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	pageURL := server.http.URL + "/event-status"

	loaded, err := connection.OpenStatelessPage(ctx, browser.PageRequest{URL: pageURL})
	if err != nil {
		t.Fatalf("OpenStatelessPage() error = %v", err)
	}
	if loaded.Status != 201 {
		t.Fatalf("OpenStatelessPage().Status = %d, want 201 from Network.responseReceived", loaded.Status)
	}
	if count := server.commandCount("Network.enable"); count == 0 {
		t.Fatal("Network.enable not called for default interactive page configuration")
	}
	page, err := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: pageURL,
	})
	if err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	if page.Status != 201 {
		t.Fatalf("OpenPage().Status = %d, want 201 from Network.responseReceived", page.Status)
	}
	pages, err := connection.ListPages(ctx, browser.SessionRequest{ProfileName: "research", SessionName: "live"})
	if err != nil {
		t.Fatalf("ListPages() error = %v", err)
	}
	if len(pages) != 1 || pages[0].Status != 201 {
		t.Fatalf("ListPages() = %#v, want page status 201", pages)
	}
}

func TestMoliConnectionHandlesFetchEventBurst(t *testing.T) {
	server := startFakeMoliServer(t)
	server.onFetchEnable = func(ctx context.Context, conn *websocket.Conn) {
		_ = writeMoliEvent(ctx, conn, "", "Fetch.requestPaused", map[string]any{
			"requestId":    "burst-request",
			"request":      map[string]any{"url": "https://example.test/", "method": "GET"},
			"resourceType": "Document",
		})
		for index := range 1500 {
			_ = writeMoliEvent(ctx, conn, "", "Network.loadingFinished", map[string]any{
				"requestId": fmt.Sprintf("burst-event-%d", index),
			})
		}
	}
	connection := connectMoliTestConnection(t, server.url, browser.ReadOnlyRequestPolicy())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: server.http.URL + "/burst",
	}); err != nil {
		t.Fatalf("OpenPage(event burst) error = %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && server.commandCount("Fetch.continueRequest") == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if server.commandCount("Fetch.continueRequest") == 0 {
		t.Fatal("Fetch.continueRequest not called after event burst")
	}
}
