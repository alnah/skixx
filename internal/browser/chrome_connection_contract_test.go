package browser_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
)

func connectChromeTestConnection(
	t *testing.T,
	url string,
	policy browser.RequestPolicy,
) moliTestConnection {
	t.Helper()
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineChrome)
	if err != nil {
		t.Fatalf("Factory(chrome) error = %v", err)
	}
	connector, err := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineChrome,
		Policy: policy,
	})
	if err != nil {
		t.Fatalf("NewPersistentConnector(chrome) error = %v", err)
	}
	rawConnection, err := connector.ConnectBrowser(context.Background(), url)
	if err != nil {
		t.Fatalf("ConnectBrowser(chrome) error = %v", err)
	}
	connection, ok := rawConnection.(moliTestConnection)
	if !ok {
		t.Fatalf("Chrome connection type = %T, missing capability methods", rawConnection)
	}
	t.Cleanup(func() { _ = connection.Disconnect(context.Background()) })
	return connection
}

func TestChromeConnectionUsesSharedCDPAndSupportsAllOperations(t *testing.T) {
	server := startFakeMoliServer(t)
	connection := connectChromeTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	if commands := server.commands(); len(commands) != 0 {
		t.Fatalf("ConnectBrowser sent %d CDP commands before use: %#v", len(commands), commands)
	}
	ctx := context.Background()
	exerciseChromeConnectionStateless(ctx, t, connection, server)
	exerciseChromeConnectionPersistent(ctx, t, connection, server)
}

func exerciseChromeConnectionStateless(
	ctx context.Context,
	t *testing.T,
	connection moliTestConnection,
	server *fakeMoliServer,
) {
	t.Helper()
	if err := connection.Ping(ctx); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}
	if got := server.commandParams("Browser.getVersion"); len(got) != 1 {
		t.Fatalf("Browser.getVersion calls = %d, want 1", len(got))
	}
	pageURL := server.http.URL + "/page"
	loaded, err := connection.OpenStatelessPage(ctx, browser.PageRequest{URL: pageURL})
	if err != nil {
		t.Fatalf("OpenStatelessPage() error = %v", err)
	}
	if loaded.URL != pageURL || loaded.Status != 201 || !strings.Contains(loaded.HTML, "Moli Test") {
		t.Fatalf("OpenStatelessPage() = %#v", loaded)
	}
	image, err := connection.CaptureScreenshot(ctx, browser.ScreenshotRequest{URL: pageURL})
	if err != nil || string(image) != "PNG-DATA" {
		t.Fatalf("CaptureScreenshot() = (%q, %v)", image, err)
	}
	pdf, err := connection.CapturePDF(ctx, browser.PDFRequest{URL: pageURL})
	if err != nil || !strings.HasPrefix(string(pdf), "%PDF") {
		t.Fatalf("CapturePDF() = (%q, %v)", pdf, err)
	}
}

func exerciseChromeConnectionPersistent(
	ctx context.Context,
	t *testing.T,
	connection moliTestConnection,
	server *fakeMoliServer,
) {
	t.Helper()
	pageURL := server.http.URL + "/page"
	page, err := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         pageURL,
	})
	if err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	exerciseMoliPageListing(ctx, t, connection, page)
	exerciseMoliInteraction(ctx, t, connection, page)
	exerciseMoliInspection(ctx, t, connection, server, page)
	exerciseMoliCapture(ctx, t, connection, page)
	exerciseMoliDownload(ctx, t, connection, page)
	closeErr := connection.ClosePage(ctx, browser.PageSelection{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	})
	if closeErr != nil {
		t.Fatalf("ClosePage() error = %v", closeErr)
	}
	pages, listErr := connection.ListPages(ctx, browser.SessionRequest{ProfileName: "research", SessionName: "live"})
	if listErr != nil || len(pages) != 0 {
		t.Fatalf("ListPages(after close) = (%#v, %v)", pages, listErr)
	}
}

func TestChromeConnectionInteractivePolicySkipsFetchAndUsesNumericAccessibilityIDs(t *testing.T) {
	server := startFakeMoliServer(t)
	connection := connectChromeTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	page, err := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         server.http.URL + "/page",
	})
	if err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	if count := server.commandCount("Fetch.enable"); count != 0 {
		t.Fatalf("Fetch.enable calls = %d, want 0 for interactive policy", count)
	}
	if err := connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, A11yID: "7",
	}); err != nil {
		t.Fatalf("Click(A11yID) error = %v", err)
	}
	params := server.commandParams("DOM.resolveNode")
	if len(params) != 1 {
		t.Fatalf("DOM.resolveNode calls = %d, want 1", len(params))
	}
	var resolved struct {
		BackendNodeID int `json:"backendNodeId"`
	}
	if err := json.Unmarshal(params[0], &resolved); err != nil {
		t.Fatalf("decode DOM.resolveNode params %s: %v", params[0], err)
	}
	if resolved.BackendNodeID != 7 {
		t.Fatalf("DOM.resolveNode backendNodeId = %d, want numeric 7; params: %s", resolved.BackendNodeID, params[0])
	}
	if err := connection.Input(ctx, browser.InputRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	}); !errors.Is(err, browser.ErrSelectorNotFound) {
		t.Fatalf("Input(empty selector) error = %v, want ErrSelectorNotFound", err)
	}
	if err := connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	}); !errors.Is(err, browser.ErrSelectorNotFound) {
		t.Fatalf("Click(empty selector) error = %v, want ErrSelectorNotFound", err)
	}
}

func TestChromeConnectionAccessibilityUnknownIDReportsSelectorNotFound(t *testing.T) {
	server := startFakeMoliServer(t)
	server.domResolveError = "No node with given id found"
	connection := connectChromeTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	page, err := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         server.http.URL + "/page",
	})
	if err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	err = connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, A11yID: "999999999",
	})
	if !errors.Is(err, browser.ErrSelectorNotFound) {
		t.Fatalf("Click(unknown A11yID) error = %v, want ErrSelectorNotFound", err)
	}
	if errors.Is(err, browser.ErrElementNotInteractive) {
		t.Fatalf("Click(unknown A11yID) error = %v, want no ErrElementNotInteractive", err)
	}
	if !strings.Contains(err.Error(), "999999999") {
		t.Fatalf("Click(unknown A11yID) error = %q, want id named", err)
	}
}

func TestChromeConnectionAccessibilityValidationAndActionErrors(t *testing.T) {
	server := startFakeMoliServer(t)
	connection := connectChromeTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	page, err := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: server.http.URL + "/page",
	})
	if err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	for _, id := range []string{"bogus", "0"} {
		clickErr := connection.Click(ctx, browser.InteractionRequest{
			ProfileName: "research", SessionName: "live", PageID: page.ID, A11yID: id,
		})
		if !errors.Is(clickErr, browser.ErrSelectorNotFound) {
			t.Fatalf("Click(A11yID=%q) error = %v, want ErrSelectorNotFound", id, clickErr)
		}
	}
	server.mu.Lock()
	server.callFunctionValue = map[string]any{"detached": true}
	server.mu.Unlock()
	clickErr := connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, A11yID: "7",
	})
	if !errors.Is(clickErr, browser.ErrSelectorNotFound) {
		t.Fatalf("Click(detached A11yID) error = %v, want ErrSelectorNotFound", clickErr)
	}
	inputErr := connection.Input(ctx, browser.InputRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, A11yID: "7", Text: "x",
	})
	if !errors.Is(inputErr, browser.ErrSelectorNotFound) {
		t.Fatalf("Input(detached A11yID) error = %v, want ErrSelectorNotFound", inputErr)
	}
	server.mu.Lock()
	server.callFunctionValue = map[string]any{"error": "element disabled"}
	server.mu.Unlock()
	clickErr = connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, A11yID: "7",
	})
	if !errors.Is(clickErr, browser.ErrElementNotInteractive) {
		t.Fatalf("Click(disabled A11yID) error = %v, want ErrElementNotInteractive", clickErr)
	}
	inputErr = connection.Input(ctx, browser.InputRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, A11yID: "7", Text: "x",
	})
	if !errors.Is(inputErr, browser.ErrElementNotInteractive) {
		t.Fatalf("Input(disabled A11yID) error = %v, want ErrElementNotInteractive", inputErr)
	}
}
