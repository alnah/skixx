package browser_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/alnah/skixx/internal/browser"
)

//nolint:gocyclo // Fake CDP handler keeps all stateless command shapes explicit.
func serveObscuraContainerCDP(
	ctx context.Context,
	t *testing.T,
	conn *websocket.Conn,
	fetchEvents chan<- string,
) {
	t.Helper()
	for {
		command, err := readRawMoliCommand(ctx, conn)
		if err != nil {
			return
		}
		result := make(map[string]any)
		switch command.Method {
		case "Target.createTarget":
			result = map[string]any{"targetId": "target-1"}
		case "Target.attachToTarget":
			result = map[string]any{"sessionId": "session-1"}
		case "Runtime.evaluate":
			var params struct {
				Expression string `json:"expression"`
			}
			_ = json.Unmarshal(command.Params, &params)
			value := any(true)
			switch {
			case strings.Contains(params.Expression, "responseStatus"):
				value = 200
			case strings.Contains(params.Expression, "outerHTML"):
				value = "<html><body>Obscura Test</body></html>"
			case strings.Contains(params.Expression, "document.title"):
				value = "Obscura Test"
			case strings.Contains(params.Expression, "location.href"):
				value = "https://example.test/page"
			}
			result = map[string]any{"result": map[string]any{"type": "object", "value": value}}
		case "Page.captureScreenshot":
			result = map[string]any{"data": base64.StdEncoding.EncodeToString([]byte("PNG"))}
		case "Page.printToPDF":
			result = map[string]any{"data": base64.StdEncoding.EncodeToString([]byte("%PDF"))}
		case "Page.getLayoutMetrics":
			result = map[string]any{
				"cssContentSize": map[string]any{"width": 800, "height": 600},
			}
		}
		if writeErr := writeMoliResult(ctx, conn, command.ID, result); writeErr != nil {
			t.Errorf("write Obscura CDP result: %v", writeErr)
			return
		}
		switch command.Method {
		case "Fetch.enable":
			_ = writeMoliEvent(ctx, conn, "session-1", "Fetch.requestPaused", map[string]any{
				"requestId": "r1", "resourceType": "XHR",
				"request": map[string]any{"url": "https://example.test/api", "method": "POST"},
			})
			_ = writeMoliEvent(ctx, conn, "session-1", "Fetch.requestPaused", map[string]any{
				"requestId": "r2", "resourceType": "XHR",
				"request": map[string]any{"url": "https://example.test/page", "method": "GET"},
			})
		case "Fetch.failRequest", "Fetch.continueRequest":
			var params struct {
				RequestID string `json:"requestId"`
			}
			_ = json.Unmarshal(command.Params, &params)
			fetchEvents <- command.Method + ":" + params.RequestID
		}
	}
}

//nolint:gocyclo // Test keeps auth, container policy, and fetch events explicit.
func TestObscuraContainerPoolDefaultConnectorUsesTokenAndPolicy(t *testing.T) {
	var runtime *obscuraFakeRuntime
	fetchEvents := make(chan string, 16)
	authSeen := false
	var authMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		spec, found := runtime.browserSpec()
		token := ""
		if found {
			token = spec.Env["OBSCURA_CDP_TOKEN"]
		}
		authOK := token != "" && request.Header.Get("Authorization") == "Bearer "+token
		authMu.Lock()
		if authOK {
			authSeen = true
		}
		authMu.Unlock()
		if !authOK {
			http.Error(writer, "unauthorized", http.StatusUnauthorized)
			return
		}
		if request.URL.Path == "/json/version" {
			writer.Header().Set("Content-Type", "application/json")
			debugURL := `{"webSocketDebuggerUrl":"ws://` + request.Host + `/devtools/browser"}`
			//nolint:gosec // Test fixture echoes its own request host.
			_, _ = writer.Write([]byte(debugURL))
			return
		}
		if request.URL.Path != "/devtools/browser" {
			http.NotFound(writer, request)
			return
		}
		conn, err := websocket.Accept(writer, request, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			t.Errorf("accept Obscura CDP WebSocket: %v", err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		serveObscuraContainerCDP(request.Context(), t, conn, fetchEvents)
	}))
	defer server.Close()
	runtime = newObscuraFakeRuntime(t, server)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool := browser.NewPool(
		1,
		browser.WithEngine(browser.EngineObscura),
		browser.WithRequestPolicy(browser.ReadOnlyRequestPolicy()),
		browser.WithContainerPool(browser.ContainerPoolOptions{
			Runtime: runtime, Image: "obscura-image", DataRoot: t.TempDir(),
			ProxyProbe: func(context.Context, string, int) error { return nil },
		}),
	)
	t.Cleanup(func() { _ = pool.Close() })
	page, err := pool.FetchRenderedPage(ctx, browser.PageRequest{URL: "https://example.test/page"})
	if err != nil || !strings.Contains(page.HTML, "Obscura Test") {
		t.Fatalf("FetchRenderedPage() = (%#v, %v)", page, err)
	}
	if err := pool.Screenshot(ctx, browser.ScreenshotRequest{
		URL: "https://example.test/page", Path: t.TempDir() + "/shot.png",
	}); err != nil {
		t.Fatalf("Screenshot() error = %v", err)
	}
	if err := pool.PDF(ctx, browser.PDFRequest{
		URL: "https://example.test/page", Path: t.TempDir() + "/page.pdf",
	}); err != nil {
		t.Fatalf("PDF() error = %v", err)
	}
	seen := map[string]bool{}
	for range 2 {
		select {
		case event := <-fetchEvents:
			seen[event] = true
		case <-ctx.Done():
			t.Fatalf("timed out waiting for Obscura fetch policy events; seen = %#v", seen)
		}
	}
	if !seen["Fetch.failRequest:r1"] || !seen["Fetch.continueRequest:r2"] {
		t.Fatalf("fetch policy events = %#v, want POST blocked and GET continued", seen)
	}
	spec, found := runtime.browserSpec()
	if !found || len(spec.Env["OBSCURA_CDP_TOKEN"]) < 32 {
		t.Fatalf("browser container spec = %#v", spec)
	}
	authMu.Lock()
	seenAuth := authSeen
	authMu.Unlock()
	if !seenAuth {
		t.Fatal("Obscura container connector did not send bearer token")
	}
}
