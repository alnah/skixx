package browser_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/alnah/skixx/internal/browser"
)

func startRawMoliWithFailures(t *testing.T, failing map[string]bool) string {
	t.Helper()
	return startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			switch command.Method {
			case "Target.createTarget":
				return map[string]any{"targetId": "target-fail"}, true
			case "Target.attachToTarget":
				return map[string]any{"sessionId": "session-fail"}, true
			}
			if failing[command.Method] {
				_ = writeMoliProtocolError(ctx, conn, command.ID, "configure failed")
				return nil, false
			}
			return map[string]any{}, true
		})
	})
}

func TestMoliConnectionConfigureErrorBranches(t *testing.T) {
	failingMethods := []struct {
		name    string
		method  string
		policy  browser.RequestPolicy
		request browser.PageRequest
	}{
		{
			name: "headers", method: "Network.setExtraHTTPHeaders",
			policy:  browser.InteractiveRequestPolicy(),
			request: browser.PageRequest{URL: "https://example.test", Headers: map[string]string{"X": "y"}},
		},
		{
			name: "user agent", method: "Network.setUserAgentOverride",
			policy:  browser.InteractiveRequestPolicy(),
			request: browser.PageRequest{URL: "https://example.test", UserAgent: "agent"},
		},
		{
			name: "readonly download deny", method: "Browser.setDownloadBehavior",
			policy:  browser.ReadOnlyRequestPolicy(),
			request: browser.PageRequest{URL: "https://example.test"},
		},
		{
			name: "readonly websocket script", method: "Page.addScriptToEvaluateOnNewDocument",
			policy:  browser.ReadOnlyRequestPolicy(),
			request: browser.PageRequest{URL: "https://example.test"},
		},
		{
			name: "readonly fetch enable", method: "Fetch.enable",
			policy:  browser.ReadOnlyRequestPolicy(),
			request: browser.PageRequest{URL: "https://example.test"},
		},
	}
	for _, testCase := range failingMethods {
		t.Run(testCase.name, func(t *testing.T) {
			url := startRawMoliWithFailures(t, map[string]bool{testCase.method: true})
			connection := connectRawMoli(t, url, testCase.policy)
			if _, err := connection.OpenStatelessPage(context.Background(), testCase.request); err == nil {
				t.Fatalf("OpenStatelessPage(%s failure) error = nil, want error", testCase.name)
			}
		})
	}
}

func TestMoliConnectionEvaluationVariants(t *testing.T) {
	url := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, evaluateVariantResponse)
	})
	connection := connectRawMoli(t, url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	if _, err := connection.CaptureScreenshot(ctx, browser.ScreenshotRequest{
		URL: "https://example.test", Scale: 0.5,
	}); err == nil {
		t.Fatal("CaptureScreenshot(missing metrics) error = nil, want error")
	}
	if _, err := connection.CaptureScreenshot(ctx, browser.ScreenshotRequest{
		URL: "https://example.test",
	}); err == nil {
		t.Fatal("CaptureScreenshot(invalid base64) error = nil, want error")
	}
	if _, err := connection.CapturePDF(ctx, browser.PDFRequest{
		URL: "https://example.test",
	}); err == nil {
		t.Fatal("CapturePDF(invalid base64) error = nil, want error")
	}
	page, openErr := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test",
	})
	if openErr != nil {
		t.Fatalf("OpenPage() error = %v", openErr)
	}
	if err := connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, Selector: "#go",
	}); !errors.Is(err, browser.ErrElementNotInteractive) {
		t.Fatalf("Click(disabled) error = %v, want ErrElementNotInteractive", err)
	}
	if err := connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	}); !errors.Is(err, browser.ErrSelectorNotFound) {
		t.Fatalf("Click(empty selector) error = %v, want ErrSelectorNotFound", err)
	}
	if err := connection.Input(ctx, browser.InputRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, Selector: "#go",
	}); !errors.Is(err, browser.ErrElementNotInteractive) {
		t.Fatalf("Input(readonly) error = %v, want ErrElementNotInteractive", err)
	}
	if err := connection.Input(ctx, browser.InputRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	}); !errors.Is(err, browser.ErrSelectorNotFound) {
		t.Fatalf("Input(empty selector) error = %v, want ErrSelectorNotFound", err)
	}
	if err := connection.Wait(ctx, browser.WaitRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
		Selector: "#go", State: browser.WaitVisible,
	}); err != nil {
		t.Fatalf("Wait(string true) error = %v", err)
	}
	exerciseMoliVariantMissingPageErrors(ctx, t, connection)
}

func exerciseMoliVariantMissingPageErrors(
	ctx context.Context,
	t *testing.T,
	connection moliTestConnection,
) {
	t.Helper()
	if _, err := connection.CaptureCurrentScreenshot(
		ctx, browser.PageSelection{ProfileName: "research", SessionName: "live", PageID: "missing"},
		browser.ScreenshotRequest{},
	); !errors.Is(err, browser.ErrPageNotFound) {
		t.Fatalf("CaptureCurrentScreenshot(missing) error = %v, want ErrPageNotFound", err)
	}
	if _, err := connection.CaptureCurrentPDF(
		ctx, browser.PageSelection{ProfileName: "research", SessionName: "live", PageID: "missing"},
		browser.PDFRequest{},
	); !errors.Is(err, browser.ErrPageNotFound) {
		t.Fatalf("CaptureCurrentPDF(missing) error = %v, want ErrPageNotFound", err)
	}
	if _, err := connection.CurrentResponseMetadata(
		ctx, browser.PageSelection{ProfileName: "research", SessionName: "live", PageID: "missing"},
		browser.ResponseMetadataRequest{},
	); !errors.Is(err, browser.ErrPageNotFound) {
		t.Fatalf("CurrentResponseMetadata(missing) error = %v, want ErrPageNotFound", err)
	}
	if _, err := connection.DetectManualChallenge(ctx, browser.ManualChallengeRequest{
		ProfileName: "research", SessionName: "live", PageID: "missing",
	}); !errors.Is(err, browser.ErrPageNotFound) {
		t.Fatalf("DetectManualChallenge(missing) error = %v, want ErrPageNotFound", err)
	}
	if _, err := connection.Download(ctx, browser.DownloadRequest{
		ProfileName: "research", SessionName: "live", PageID: "missing", Selector: "#dl",
	}); !errors.Is(err, browser.ErrPageNotFound) {
		t.Fatalf("Download(missing) error = %v, want ErrPageNotFound", err)
	}
	if _, err := connection.AccessibilityTree(ctx, browser.AccessibilityRequest{
		ProfileName: "research", SessionName: "live", PageID: "missing",
	}); !errors.Is(err, browser.ErrPageNotFound) {
		t.Fatalf("AccessibilityTree(missing) error = %v, want ErrPageNotFound", err)
	}
}

func evaluateVariantResponse(command fakeMoliCommand) (any, bool) {
	switch command.Method {
	case "Target.createTarget":
		return map[string]any{"targetId": "target-variant"}, true
	case "Target.attachToTarget":
		return map[string]any{"sessionId": "session-variant"}, true
	case "Page.captureScreenshot":
		return map[string]any{"data": "%%%"}, true
	case "Page.printToPDF":
		return map[string]any{"data": "%%%"}, true
	case "Page.getLayoutMetrics":
		return map[string]any{}, true
	case "Runtime.evaluate":
		return evaluateVariantValue(command), true
	default:
		return map[string]any{}, true
	}
}

func evaluateVariantValue(command fakeMoliCommand) any {
	var params struct {
		Expression string `json:"expression"`
	}
	_ = json.Unmarshal(command.Params, &params)
	expression := params.Expression
	switch {
	case strings.Contains(expression, "outerHTML"):
		return map[string]any{"exceptionDetails": map[string]any{
			"exception": map[string]any{"description": "boom"},
		}}
	case strings.Contains(expression, "location.href"), strings.Contains(expression, "document.title"):
		return map[string]any{"result": map[string]any{"type": "number", "value": 42}}
	case strings.Contains(expression, "responseStatus"):
		return map[string]any{"result": map[string]any{"type": "string", "value": "bad"}}
	case strings.Contains(expression, "click()"):
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{
			"found": true, "clicked": false, "error": "disabled",
		}}}
	case strings.Contains(expression, "dispatchEvent"):
		return map[string]any{"result": map[string]any{"type": "object", "value": map[string]any{
			"found": true, "written": false, "error": "readonly",
		}}}
	case strings.Contains(expression, "getBoundingClientRect"):
		return map[string]any{"result": map[string]any{"type": "string", "value": "true"}}
	default:
		return map[string]any{"result": map[string]any{"type": "boolean", "value": true}}
	}
}

func TestMoliConnectionTransientWaitAndTargetHydrationErrors(t *testing.T) {
	url := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			switch command.Method {
			case "Target.createTarget":
				return map[string]any{"targetId": "target-wait"}, true
			case "Target.attachToTarget":
				return map[string]any{"sessionId": "session-wait"}, true
			case "Runtime.evaluate":
				_ = writeMoliProtocolError(ctx, conn, command.ID, "context timeout")
				return nil, false
			default:
				return map[string]any{}, true
			}
		})
	})
	connection := connectRawMoli(t, url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	page, openErr := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test",
	})
	if openErr != nil {
		t.Fatalf("OpenPage() error = %v", openErr)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if err := connection.Wait(waitCtx, browser.WaitRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
		Selector: "#go", State: browser.WaitAttached,
	}); !errors.Is(err, browser.ErrSelectorNotFound) {
		t.Fatalf("Wait(transient error timeout) error = %v, want ErrSelectorNotFound", err)
	}

	hydrationURL := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			switch command.Method {
			case "Target.getTargets":
				return map[string]any{"targetInfos": []any{
					map[string]any{"targetId": "internal", "type": "worker", "url": "worker://x"},
					map[string]any{"targetId": "page-1", "type": "page", "url": "https://example.test"},
				}}, true
			case "Target.attachToTarget":
				_ = writeMoliProtocolError(ctx, conn, command.ID, "attach failed")
				return nil, false
			default:
				return map[string]any{}, true
			}
		})
	})
	hydration := connectRawMoli(t, hydrationURL, browser.InteractiveRequestPolicy())
	pages, listErr := hydration.ListPages(ctx, browser.SessionRequest{ProfileName: "p", SessionName: "s"})
	if listErr != nil {
		t.Fatalf("ListPages(attach failure) error = %v", listErr)
	}
	if len(pages) != 0 {
		t.Fatalf("ListPages(attach failure) = %#v, want empty", pages)
	}
}

func TestMoliConnectionCloseFirstPageAndRichAccessibility(t *testing.T) {
	server := startFakeMoliServer(t)
	connection := connectMoliTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	first, firstErr := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: server.http.URL + "/one",
	})
	if firstErr != nil {
		t.Fatalf("OpenPage(first) error = %v", firstErr)
	}
	second, secondErr := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: server.http.URL + "/two",
	})
	if secondErr != nil {
		t.Fatalf("OpenPage(second) error = %v", secondErr)
	}
	if err := connection.ClosePage(ctx, browser.PageSelection{
		ProfileName: "research", SessionName: "live", PageID: first.ID,
	}); err != nil {
		t.Fatalf("ClosePage(first) error = %v", err)
	}
	pages, err := connection.ListPages(ctx, browser.SessionRequest{ProfileName: "research", SessionName: "live"})
	if err != nil || len(pages) != 1 || pages[0].ID != second.ID || !pages[0].Active {
		t.Fatalf("ListPages(after first close) = (%#v, %v)", pages, err)
	}
	server.mu.Lock()
	server.axNodes = []any{map[string]any{
		"nodeId": "ax-extra", "ignored": false,
		"value": map[string]any{"type": "string", "value": 42},
		"properties": []any{
			map[string]any{"name": "selected", "value": map[string]any{"type": "", "value": "true"}},
			map[string]any{"name": "bounds", "value": map[string]any{"type": "string", "value": "not-rect"}},
		},
	}}
	server.mu.Unlock()
	tree, err := connection.AccessibilityTree(ctx, browser.AccessibilityRequest{
		ProfileName: "research", SessionName: "live", PageID: second.ID,
	})
	if err != nil {
		t.Fatalf("AccessibilityTree(extra) error = %v", err)
	}
	if len(tree.Nodes) != 1 || !tree.Nodes[0].State.Selected || tree.Nodes[0].Bounds != nil {
		t.Fatalf("AccessibilityTree(extra) = %#v", tree)
	}
}

func TestMoliConnectorAndDownloadErrorBranches(t *testing.T) {
	factory, factoryErr := browser.NewEngineRegistry().Factory(browser.EngineMoli)
	if factoryErr != nil {
		t.Fatalf("Factory(moli) error = %v", factoryErr)
	}
	connector, connectorErr := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineMoli, Policy: browser.InteractiveRequestPolicy(),
	})
	if connectorErr != nil {
		t.Fatalf("NewPersistentConnector(moli) error = %v", connectorErr)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := connector.ConnectBrowser(canceled, "ws://127.0.0.1:1/missing"); !errors.Is(err, context.Canceled) {
		t.Fatalf("ConnectBrowser(canceled) error = %v, want context.Canceled", err)
	}
	if _, err := connector.ConnectBrowser(
		context.Background(), "ws://127.0.0.1:1/missing",
	); !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("ConnectBrowser(unreachable) error = %v, want ErrEngineUnavailable", err)
	}

	url := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			switch command.Method {
			case "Target.createTarget":
				return map[string]any{"targetId": "target-download"}, true
			case "Target.attachToTarget":
				return map[string]any{"sessionId": "session-download"}, true
			case "Browser.setDownloadBehavior":
				_ = writeMoliProtocolError(ctx, conn, command.ID, "download denied")
				return nil, false
			case "Runtime.evaluate":
				return map[string]any{"result": map[string]any{"type": "boolean", "value": true}}, true
			default:
				return map[string]any{}, true
			}
		})
	})
	connection := connectRawMoli(t, url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	page, openErr := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test",
	})
	if openErr != nil {
		t.Fatalf("OpenPage() error = %v", openErr)
	}
	setDownloadDir(t, connection, t.TempDir(), "")
	if _, err := connection.Download(ctx, browser.DownloadRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, Selector: "#dl",
	}); err == nil {
		t.Fatal("Download(set behavior error) error = nil, want error")
	}

	server := startFakeMoliServer(t)
	standard := connectMoliTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	page, openErr = standard.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: server.http.URL + "/download",
	})
	if openErr != nil {
		t.Fatalf("OpenPage(standard) error = %v", openErr)
	}
	hostFile := writeTempFile(t, "not-a-directory")
	setDownloadDir(t, standard, hostFile, "")
	if _, err := standard.Download(ctx, browser.DownloadRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, Selector: "#dl",
	}); err == nil {
		t.Fatal("Download(host dir file) error = nil, want error")
	}
}

func writeTempFile(t *testing.T, content string) string {
	t.Helper()
	path := t.TempDir() + "/file"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	return path
}

func TestMoliConnectionOpenPageNavigationErrors(t *testing.T) {
	url := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			switch command.Method {
			case "Target.createTarget":
				return map[string]any{"targetId": "target-open-error"}, true
			case "Target.attachToTarget":
				return map[string]any{"sessionId": "session-open-error"}, true
			case "Page.navigate":
				return map[string]any{"errorText": "net::ERR_ABORTED"}, true
			default:
				return map[string]any{}, true
			}
		})
	})
	connection := connectRawMoli(t, url, browser.InteractiveRequestPolicy())
	if _, err := connection.OpenPage(context.Background(), browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test",
	}); err == nil {
		t.Fatal("OpenPage(navigate errorText) error = nil, want error")
	}
}

func TestMoliConnectionOpenPageWaitAndCloseActiveErrors(t *testing.T) {
	url := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			switch command.Method {
			case "Target.createTarget":
				return map[string]any{"targetId": "target-wait-error"}, true
			case "Target.attachToTarget":
				return map[string]any{"sessionId": "session-wait-error"}, true
			case "Page.navigate":
				return map[string]any{}, true
			case "Runtime.evaluate":
				return nil, false
			default:
				return map[string]any{}, true
			}
		})
	})
	connection := connectRawMoli(t, url, browser.InteractiveRequestPolicy())
	waitCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := connection.OpenPage(waitCtx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test",
	}); err == nil {
		t.Fatal("OpenPage(wait context timeout) error = nil, want error")
	}

	server := startFakeMoliServer(t)
	standard := connectMoliTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	page, err := standard.OpenPage(context.Background(), browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: server.http.URL + "/close",
	})
	if err != nil {
		t.Fatalf("OpenPage(standard) error = %v", err)
	}
	if closeErr := standard.ClosePage(context.Background(), browser.PageSelection{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	}); closeErr != nil {
		t.Fatalf("ClosePage() error = %v", closeErr)
	}
	if _, switchErr := standard.SwitchPage(context.Background(), browser.PageSelection{
		ProfileName: "research", SessionName: "live",
	}); !errors.Is(switchErr, browser.ErrPageNotFound) {
		t.Fatalf("SwitchPage(no active page) error = %v, want ErrPageNotFound", switchErr)
	}
}
