package browser_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/alnah/skixx/internal/browser"
)

func TestMoliConnectionEdgeOperations(t *testing.T) {
	server := startFakeMoliServer(t)
	connection := connectMoliTestConnection(t, server.url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	if err := connection.Ping(ctx); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}
	pageURL := server.http.URL + "/edge"
	page, openErr := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: pageURL,
	})
	if openErr != nil {
		t.Fatalf("OpenPage() error = %v", openErr)
	}
	if _, err := connection.CaptureScreenshot(ctx, browser.ScreenshotRequest{
		URL: pageURL, FullPage: true, Scale: 0.5,
	}); err != nil {
		t.Fatalf("scaled CaptureScreenshot() error = %v", err)
	}
	if _, err := connection.CapturePDF(ctx, browser.PDFRequest{URL: pageURL, MaxBytes: 2}); err == nil {
		t.Fatal("CapturePDF(oversized) error = nil, want size error")
	}
	if err := connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, A11yID: "7",
	}); err != nil {
		t.Fatalf("Click(a11y) error = %v", err)
	}
	if err := connection.Input(ctx, browser.InputRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, A11yID: "7", Text: "hello",
	}); err != nil {
		t.Fatalf("Input(a11y) error = %v", err)
	}
	if err := connection.Input(ctx, browser.InputRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, Selector: "#missing",
	}); !errors.Is(err, browser.ErrSelectorNotFound) {
		t.Fatalf("Input(missing) error = %v, want ErrSelectorNotFound", err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	if err := connection.Wait(waitCtx, browser.WaitRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
		Selector: "#missing", State: browser.WaitVisible,
	}); !errors.Is(err, browser.ErrSelectorNotFound) {
		t.Fatalf("Wait(timeout) error = %v, want ErrSelectorNotFound", err)
	}
	exerciseMoliAccessibilityState(ctx, t, connection, server, page)
	exerciseMoliEdgeLifecycle(ctx, t, connection, page.ID)
}

func exerciseMoliEdgeLifecycle(ctx context.Context, t *testing.T, connection moliTestConnection, pageID string) {
	t.Helper()
	if err := connection.ClosePage(ctx, browser.PageSelection{
		ProfileName: "research", SessionName: "live", PageID: "missing",
	}); !errors.Is(err, browser.ErrPageNotFound) {
		t.Fatalf("ClosePage(missing) error = %v, want ErrPageNotFound", err)
	}
	if err := connection.RehydratePageContexts(ctx); err != nil {
		t.Fatalf("RehydratePageContexts() error = %v", err)
	}
	pages, listErr := connection.ListPages(ctx, browser.SessionRequest{ProfileName: "research", SessionName: "live"})
	if listErr != nil || len(pages) != 1 {
		t.Fatalf("ListPages(rehydrated) = (%#v, %v)", pages, listErr)
	}
	downloadDir := t.TempDir()
	setDownloadDir(t, connection, downloadDir, downloadDir)
	download, err := connection.Download(ctx, browser.DownloadRequest{
		ProfileName: "research", SessionName: "live", PageID: pageID, Selector: "#dl",
	})
	if err != nil {
		t.Fatalf("Download(container dir) error = %v", err)
	}
	if data, ok := download.Bytes.([]byte); !ok || string(data) != "moli-download" {
		t.Fatalf("Download(container dir) bytes = %#v", download.Bytes)
	}
	if err := connection.Close(ctx); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := connection.Disconnect(ctx); err != nil {
		t.Fatalf("Disconnect() error = %v", err)
	}
}

func setDownloadDir(t *testing.T, connection moliTestConnection, host string, container string) {
	t.Helper()
	setter, ok := connection.(interface{ SetDownloadDir(string, string) })
	if !ok {
		t.Fatal("connection missing SetDownloadDir")
	}
	setter.SetDownloadDir(host, container)
}

func exerciseMoliAccessibilityState(
	ctx context.Context,
	t *testing.T,
	connection moliTestConnection,
	server *fakeMoliServer,
	page browser.PageInfo,
) {
	t.Helper()
	server.mu.Lock()
	server.axNodes = []any{
		map[string]any{"nodeId": "ignored", "ignored": true},
		map[string]any{
			"nodeId": "ax-no-backend", "ignored": false,
			"role": map[string]any{"type": "role", "value": "button"},
			"name": map[string]any{"type": "computedString", "value": "Save"},
		},
		map[string]any{
			"nodeId": "ax-rich", "ignored": false, "backendDOMNodeId": 9,
			"role":  map[string]any{"type": "role", "value": "checkbox"},
			"name":  map[string]any{"type": "computedString", "value": "Agree"},
			"value": map[string]any{"type": "string", "value": "yes"},
			"properties": []any{
				map[string]any{"name": "disabled", "value": map[string]any{"type": "boolean", "value": true}},
				map[string]any{"name": "checked", "value": map[string]any{"type": "tristate", "value": "true"}},
				map[string]any{"name": "expanded", "value": map[string]any{"type": "boolean", "value": false}},
				map[string]any{"name": "bounds", "value": map[string]any{
					"type": "rect", "value": map[string]any{"x": 1, "y": 2, "width": 30, "height": 40},
				}},
			},
		},
	}
	server.mu.Unlock()
	tree, err := connection.AccessibilityTree(ctx, browser.AccessibilityRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, MaxDepth: 3,
	})
	if err != nil {
		t.Fatalf("AccessibilityTree(rich) error = %v", err)
	}
	if len(tree.Nodes) != 2 {
		t.Fatalf("AccessibilityTree(rich) len = %d, want 2: %#v", len(tree.Nodes), tree.Nodes)
	}
	if tree.Nodes[0].ID != "ax-no-backend" || tree.Nodes[0].Name != "Save" {
		t.Fatalf("AccessibilityTree(first) = %#v", tree.Nodes[0])
	}
	rich := tree.Nodes[1]
	if !rich.State.Disabled || !rich.State.Checked || rich.State.Expanded ||
		rich.Bounds == nil || rich.Bounds.Width != 30 {
		t.Fatalf("AccessibilityTree(rich) = %#v", rich)
	}
}

func connectRawMoli(t *testing.T, url string, policy browser.RequestPolicy) moliTestConnection {
	t.Helper()
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineMoli)
	if err != nil {
		t.Fatalf("Factory(moli) error = %v", err)
	}
	connector, err := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineMoli, Policy: policy,
	})
	if err != nil {
		t.Fatalf("NewPersistentConnector() error = %v", err)
	}
	raw, err := connector.ConnectBrowser(context.Background(), url)
	if err != nil {
		t.Fatalf("ConnectBrowser() error = %v", err)
	}
	connection, ok := raw.(moliTestConnection)
	if !ok {
		t.Fatalf("raw Moli connection type = %T", raw)
	}
	t.Cleanup(func() { _ = connection.Disconnect(context.Background()) })
	return connection
}

func TestMoliConnectionTargetErrors(t *testing.T) {
	createFailed := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		command, err := readRawMoliCommand(ctx, conn)
		if err != nil {
			return
		}
		_ = writeMoliProtocolError(ctx, conn, command.ID, "create failed")
	})
	connection := connectRawMoli(t, createFailed, browser.InteractiveRequestPolicy())
	if _, err := connection.OpenStatelessPage(
		context.Background(), browser.PageRequest{URL: "https://example.test"},
	); err == nil {
		t.Fatal("OpenStatelessPage(create error) error = nil, want error")
	}

	attachFailed := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		for {
			command, err := readRawMoliCommand(ctx, conn)
			if err != nil {
				return
			}
			if command.Method == "Target.createTarget" {
				_ = writeMoliResult(ctx, conn, command.ID, map[string]any{"targetId": "t1"})
				continue
			}
			_ = writeMoliProtocolError(ctx, conn, command.ID, "attach failed")
		}
	})
	connection = connectRawMoli(t, attachFailed, browser.InteractiveRequestPolicy())
	if _, err := connection.OpenStatelessPage(
		context.Background(), browser.PageRequest{URL: "https://example.test"},
	); err == nil {
		t.Fatal("OpenStatelessPage(attach error) error = nil, want error")
	}

	navigateFailed := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			return rawMoliSuccess(command, map[string]any{"errorText": "net::ERR_FAILED"}), true
		})
	})
	connection = connectRawMoli(t, navigateFailed, browser.InteractiveRequestPolicy())
	if _, err := connection.OpenStatelessPage(
		context.Background(), browser.PageRequest{URL: "https://example.test"},
	); err == nil {
		t.Fatal("OpenStatelessPage(navigate errorText) error = nil, want error")
	}
}

func loopRawMoliCommands(
	ctx context.Context,
	conn *websocket.Conn,
	respond func(fakeMoliCommand) (any, bool),
) {
	for {
		command, err := readRawMoliCommand(ctx, conn)
		if err != nil {
			return
		}
		result, ok := respond(command)
		if ok {
			_ = writeMoliResult(ctx, conn, command.ID, result)
		}
	}
}

func rawMoliSuccess(command fakeMoliCommand, override map[string]any) any {
	switch command.Method {
	case "Target.createTarget":
		return map[string]any{"targetId": "target-raw"}
	case "Target.attachToTarget":
		return map[string]any{"sessionId": "session-raw"}
	case "Page.navigate":
		if override != nil {
			return override
		}
		return map[string]any{}
	default:
		return map[string]any{}
	}
}

func TestMoliConnectionEvaluationAndCaptureErrors(t *testing.T) {
	url := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			switch command.Method {
			case "Target.createTarget":
				return map[string]any{"targetId": "target-raw"}, true
			case "Target.attachToTarget":
				return map[string]any{"sessionId": "session-raw"}, true
			case "Runtime.evaluate":
				return map[string]any{"exceptionDetails": map[string]any{"text": "script error"}}, true
			case "Page.captureScreenshot", "Page.printToPDF", "Page.getLayoutMetrics",
				"Accessibility.getFullAXTree", "Target.activateTarget", "Target.closeTarget",
				"DOM.resolveNode":
				_ = writeMoliProtocolError(ctx, conn, command.ID, "raw failure")
				return nil, false
			default:
				return map[string]any{}, true
			}
		})
	})
	connection := connectRawMoli(t, url, browser.InteractiveRequestPolicy())
	ctx := context.Background()
	if _, err := connection.CaptureScreenshot(ctx, browser.ScreenshotRequest{
		URL: "https://example.test", Scale: 0.5,
	}); err == nil {
		t.Fatal("CaptureScreenshot(scale metrics error) error = nil, want error")
	}
	if _, err := connection.CaptureScreenshot(ctx, browser.ScreenshotRequest{
		URL: "https://example.test",
	}); err == nil {
		t.Fatal("CaptureScreenshot(error) error = nil, want error")
	}
	if _, err := connection.CapturePDF(ctx, browser.PDFRequest{URL: "https://example.test"}); err == nil {
		t.Fatal("CapturePDF(error) error = nil, want error")
	}
	if _, err := connection.OpenStatelessPage(ctx, browser.PageRequest{
		URL: "https://example.test",
	}); err == nil {
		t.Fatal("OpenStatelessPage(eval error) error = nil, want error")
	}
	page, openErr := connection.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test",
	})
	if openErr != nil {
		t.Fatalf("OpenPage(eval errors tolerated) error = %v", openErr)
	}
	exerciseMoliEvalErrorOperations(ctx, t, connection, page.ID)
}

func exerciseMoliEvalErrorOperations(ctx context.Context, t *testing.T, connection moliTestConnection, pageID string) {
	t.Helper()
	if err := connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: pageID, Selector: "#go",
	}); !errors.Is(err, browser.ErrElementNotInteractive) {
		t.Fatalf("Click(eval error) error = %v, want ErrElementNotInteractive", err)
	}
	if err := connection.Input(ctx, browser.InputRequest{
		ProfileName: "research", SessionName: "live", PageID: pageID, Selector: "#go",
	}); !errors.Is(err, browser.ErrElementNotInteractive) {
		t.Fatalf("Input(eval error) error = %v, want ErrElementNotInteractive", err)
	}
	if err := connection.Wait(ctx, browser.WaitRequest{
		ProfileName: "research", SessionName: "live", PageID: pageID,
		Selector: "#go", State: browser.WaitAttached,
	}); !errors.Is(err, browser.ErrSelectorNotFound) {
		t.Fatalf("Wait(eval error) error = %v, want ErrSelectorNotFound", err)
	}
	if _, err := connection.DetectManualChallenge(ctx, browser.ManualChallengeRequest{
		ProfileName: "research", SessionName: "live", PageID: pageID,
	}); err == nil {
		t.Fatal("DetectManualChallenge(eval error) error = nil, want error")
	}
	if _, err := connection.AccessibilityTree(ctx, browser.AccessibilityRequest{
		ProfileName: "research", SessionName: "live", PageID: pageID,
	}); err == nil {
		t.Fatal("AccessibilityTree(error) error = nil, want error")
	}
	if _, err := connection.SwitchPage(ctx, browser.PageSelection{
		ProfileName: "research", SessionName: "live", PageID: pageID,
	}); err == nil {
		t.Fatal("SwitchPage(activate error) error = nil, want error")
	}
	if err := connection.ClosePage(ctx, browser.PageSelection{
		ProfileName: "research", SessionName: "live", PageID: pageID,
	}); err == nil {
		t.Fatal("ClosePage(error) error = nil, want error")
	}
	if err := connection.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: pageID, A11yID: "7",
	}); err == nil {
		t.Fatal("Click(a11y resolve error) error = nil, want error")
	}
}

func TestMoliConnectionListTargetsAndPolicyConfigureErrors(t *testing.T) {
	url := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			_ = writeMoliProtocolError(ctx, conn, command.ID, "raw failure")
			return nil, false
		})
	})
	connection := connectRawMoli(t, url, browser.InteractiveRequestPolicy())
	if _, err := connection.ListPages(context.Background(), browser.SessionRequest{}); err == nil {
		t.Fatal("ListPages(getTargets error) error = nil, want error")
	}

	policyURL := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			switch command.Method {
			case "Target.createTarget":
				return map[string]any{"targetId": "target-raw"}, true
			case "Target.attachToTarget":
				return map[string]any{"sessionId": "session-raw"}, true
			default:
				_ = writeMoliProtocolError(ctx, conn, command.ID, "policy failure")
				return nil, false
			}
		})
	})
	readOnly := connectRawMoli(t, policyURL, browser.ReadOnlyRequestPolicy())
	if _, err := readOnly.OpenPage(context.Background(), browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test",
	}); err == nil {
		t.Fatal("OpenPage(readonly configure error) error = nil, want error")
	}

	blockedURL := startRawMoliServer(t, func(ctx context.Context, conn *websocket.Conn) {
		loopRawMoliCommands(ctx, conn, func(command fakeMoliCommand) (any, bool) {
			switch command.Method {
			case "Target.createTarget":
				return map[string]any{"targetId": "target-raw"}, true
			case "Target.attachToTarget":
				return map[string]any{"sessionId": "session-raw"}, true
			case "Network.setExtraHTTPHeaders", "Network.setUserAgentOverride", "Network.setBlockedURLs":
				_ = writeMoliProtocolError(ctx, conn, command.ID, "configure failure")
				return nil, false
			default:
				return map[string]any{}, true
			}
		})
	})
	blocked := connectRawMoli(t, blockedURL, browser.InteractiveRequestPolicy())
	if _, err := blocked.OpenStatelessPage(context.Background(), browser.PageRequest{
		URL: "https://example.test", Headers: map[string]string{"X": "y"},
	}); err == nil {
		t.Fatal("OpenStatelessPage(headers error) error = nil, want error")
	}
}
