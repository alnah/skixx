//go:build !windows

package supervisor_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/supervisor"
)

// currentCaptureConnection records captures that target the live page instead
// of a stateless URL.
type currentCaptureConnection struct {
	*browserTestConnection

	mu                   sync.Mutex
	screenshotRequests   []browser.ScreenshotRequest
	screenshotSelections []browser.PageSelection
	pdfRequests          []browser.PDFRequest
	pdfSelections        []browser.PageSelection
	metadataRequests     []browser.ResponseMetadataRequest
	metadataSelections   []browser.PageSelection
	metadataResult       browser.ResponseMetadata
}

func newCurrentCaptureConnection() *currentCaptureConnection {
	return &currentCaptureConnection{
		browserTestConnection: newBrowserTestConnection(),
		metadataResult: browser.ResponseMetadata{
			URL:       "https://example.test/page",
			Status:    http.StatusOK,
			ElapsedMS: 1,
		},
	}
}

func (connection *currentCaptureConnection) CaptureCurrentScreenshot(
	_ context.Context,
	selection browser.PageSelection,
	request browser.ScreenshotRequest,
) ([]byte, error) {
	connection.mu.Lock()
	defer connection.mu.Unlock()
	connection.screenshotSelections = append(connection.screenshotSelections, selection)
	connection.screenshotRequests = append(connection.screenshotRequests, request)
	return []byte("image"), nil
}

func (connection *currentCaptureConnection) CaptureCurrentPDF(
	_ context.Context,
	selection browser.PageSelection,
	request browser.PDFRequest,
) ([]byte, error) {
	connection.mu.Lock()
	defer connection.mu.Unlock()
	connection.pdfSelections = append(connection.pdfSelections, selection)
	connection.pdfRequests = append(connection.pdfRequests, request)
	return []byte("pdf"), nil
}

func (connection *currentCaptureConnection) CurrentResponseMetadata(
	_ context.Context,
	selection browser.PageSelection,
	request browser.ResponseMetadataRequest,
) (browser.ResponseMetadata, error) {
	connection.mu.Lock()
	defer connection.mu.Unlock()
	connection.metadataSelections = append(connection.metadataSelections, selection)
	connection.metadataRequests = append(connection.metadataRequests, request)
	return connection.metadataResult, nil
}

func (connection *currentCaptureConnection) lastScreenshotSelection(t *testing.T) browser.PageSelection {
	t.Helper()
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if len(connection.screenshotSelections) == 0 {
		t.Fatal("no screenshot reached the active page")
	}
	return connection.screenshotSelections[len(connection.screenshotSelections)-1]
}

func (connection *currentCaptureConnection) lastPDFSelection(t *testing.T) browser.PageSelection {
	t.Helper()
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if len(connection.pdfSelections) == 0 {
		t.Fatal("no pdf reached the active page")
	}
	return connection.pdfSelections[len(connection.pdfSelections)-1]
}

func (connection *currentCaptureConnection) lastMetadataSelection(t *testing.T) browser.PageSelection {
	t.Helper()
	connection.mu.Lock()
	defer connection.mu.Unlock()
	if len(connection.metadataSelections) == 0 {
		t.Fatal("no metadata probe reached the active page")
	}
	return connection.metadataSelections[len(connection.metadataSelections)-1]
}

type currentCaptureConnector struct {
	connection *currentCaptureConnection
}

func (connector *currentCaptureConnector) ConnectBrowser(
	context.Context,
	string,
) (browser.BrowserConnection, error) {
	return connector.connection, nil
}

func newCurrentCaptureFactory(
	launcher *browserTestLauncher,
	connection *currentCaptureConnection,
) supervisor.BrowserServiceFactory {
	return func(options browser.PersistentServiceOptions) *browser.PersistentService {
		options.Launcher = launcher
		options.Connector = &currentCaptureConnector{connection: connection}
		return browser.NewPersistentService(options)
	}
}

func openCurrentCapturePage(
	t *testing.T,
	httpServer *httptest.Server,
	headers map[string]string,
) supervisor.BrowserPageResult {
	t.Helper()
	start := callBrowserServer(
		t, httpServer, supervisor.MethodBrowserStart,
		supervisor.BrowserStartParams{Scope: "local"}, headers,
	)
	if start.Error != nil {
		t.Fatalf("browser.start error = %#v, want nil", start.Error)
	}
	open := callBrowserServer(
		t, httpServer, supervisor.MethodBrowserOpen,
		supervisor.BrowserOpenParams{URL: "https://example.test/page"}, headers,
	)
	if open.Error != nil {
		t.Fatalf("browser.open error = %#v, want nil", open.Error)
	}
	return decodeBrowserResult[supervisor.BrowserPageResult](t, open)
}

// TestClientBrowserCurrentCaptureSendsPageSelection requires URL-less
// screenshot, pdf, and metadata calls to send the page selection and browser
// state directories needed to resolve the active page.
func TestClientBrowserCurrentCaptureSendsPageSelection(t *testing.T) {
	client, daemon := newBrowserClient(t, func(call browserClientCall) supervisor.Reply {
		switch call.method {
		case supervisor.MethodBrowserScreenshot, supervisor.MethodBrowserPDF:
			return browserClientReply(t, struct{}{})
		case supervisor.MethodBrowserMetadata:
			return browserClientReply(t, supervisor.BrowserMetadataResult{
				URL:    "https://example.test/page",
				Status: http.StatusOK,
			})
		default:
			t.Fatalf("unexpected method %q", call.method)
			return supervisor.Reply{}
		}
	})

	capture := browser.CaptureRequest{
		ProfileName: "work",
		SessionName: "session-1",
		PageID:      "page-1",
	}
	if err := client.Screenshot(context.Background(), browser.ScreenshotRequest{
		Path:           "shot.png",
		CaptureRequest: capture,
	}); err != nil {
		t.Fatalf("Screenshot() error = %v", err)
	}
	if err := client.PDF(context.Background(), browser.PDFRequest{
		Path:           "page.pdf",
		CaptureRequest: capture,
	}); err != nil {
		t.Fatalf("PDF() error = %v", err)
	}
	if _, err := client.ResponseMetadata(context.Background(), browser.ResponseMetadataRequest{
		CaptureRequest: capture,
	}); err != nil {
		t.Fatalf("ResponseMetadata() error = %v", err)
	}

	daemon.mu.Lock()
	calls := append([]browserClientCall(nil), daemon.calls...)
	daemon.mu.Unlock()

	seen := map[string]bool{}
	for _, call := range calls {
		switch call.method {
		case supervisor.MethodBrowserScreenshot, supervisor.MethodBrowserPDF, supervisor.MethodBrowserMetadata:
		default:
			continue
		}
		seen[call.method] = true
		payload := decodeCurrentCaptureParams(t, call.params)
		if got := payload["page_id"]; got != "page-1" {
			t.Fatalf("%s page_id = %#v, want %q", call.method, got, "page-1")
		}
		if got := payload["profile_name"]; got != "work" {
			t.Fatalf("%s profile_name = %#v, want %q", call.method, got, "work")
		}
		if got := payload["session_name"]; got != "session-1" {
			t.Fatalf("%s session_name = %#v, want %q", call.method, got, "session-1")
		}
		if _, ok := payload["url"]; ok {
			t.Fatalf("%s sent url for an active-page capture: %s", call.method, call.params)
		}
		assertCurrentCaptureHeaders(t, call)
	}
	for _, method := range []string{
		supervisor.MethodBrowserScreenshot,
		supervisor.MethodBrowserPDF,
		supervisor.MethodBrowserMetadata,
	} {
		if !seen[method] {
			t.Fatalf("client did not call %s", method)
		}
	}
}

// TestServerBrowserScreenshotWithoutURLUsesActivePage requires an empty URL to
// capture the active page instead of rejecting the request.
func TestServerBrowserScreenshotWithoutURLUsesActivePage(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	connection := newCurrentCaptureConnection()
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newCurrentCaptureFactory(
			&browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}},
			connection,
		),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	page := openCurrentCapturePage(t, httpServer, headers)

	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserScreenshot, map[string]any{
		"path": "shot.png",
	}, headers)
	if reply.Error != nil {
		t.Fatalf("browser.screenshot error = %#v, want nil", reply.Error)
	}

	selection := connection.lastScreenshotSelection(t)
	if selection.PageID != page.ID {
		t.Fatalf("screenshot page = %q, want active page %q", selection.PageID, page.ID)
	}
	data, err := os.ReadFile(filepath.Join(cwd, "shot.png")) //nolint:gosec // Test artifact under t.TempDir().
	if err != nil {
		t.Fatalf("read screenshot: %v", err)
	}
	if string(data) != "image" {
		t.Fatalf("screenshot data = %q, want image", data)
	}
}

// TestServerBrowserPDFWithoutURLUsesActivePage requires an empty URL to print
// the active page instead of rejecting the request.
func TestServerBrowserPDFWithoutURLUsesActivePage(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	connection := newCurrentCaptureConnection()
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newCurrentCaptureFactory(
			&browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}},
			connection,
		),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	page := openCurrentCapturePage(t, httpServer, headers)

	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserPDF, map[string]any{
		"path": "page.pdf",
	}, headers)
	if reply.Error != nil {
		t.Fatalf("browser.pdf error = %#v, want nil", reply.Error)
	}

	selection := connection.lastPDFSelection(t)
	if selection.PageID != page.ID {
		t.Fatalf("pdf page = %q, want active page %q", selection.PageID, page.ID)
	}
	data, err := os.ReadFile(filepath.Join(cwd, "page.pdf")) //nolint:gosec // Test artifact under t.TempDir().
	if err != nil {
		t.Fatalf("read pdf: %v", err)
	}
	if string(data) != "pdf" {
		t.Fatalf("pdf data = %q, want pdf", data)
	}
}

// TestServerBrowserMetadataWithoutURLUsesActivePage requires an empty URL to
// probe the active page instead of rejecting the request.
func TestServerBrowserMetadataWithoutURLUsesActivePage(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	connection := newCurrentCaptureConnection()
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newCurrentCaptureFactory(
			&browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}},
			connection,
		),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	page := openCurrentCapturePage(t, httpServer, headers)

	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserMetadata, map[string]any{
		"max_header_bytes": 512,
	}, headers)
	if reply.Error != nil {
		t.Fatalf("browser.metadata error = %#v, want nil", reply.Error)
	}

	selection := connection.lastMetadataSelection(t)
	if selection.PageID != page.ID {
		t.Fatalf("metadata page = %q, want active page %q", selection.PageID, page.ID)
	}
	result := decodeBrowserResult[supervisor.BrowserMetadataResult](t, reply)
	if result.Status != http.StatusOK {
		t.Fatalf("browser.metadata status = %d, want %d", result.Status, http.StatusOK)
	}
}

// TestBrowserCurrentCaptureRoundTrip requires URL-less captures set by the
// client to reach the daemon, resolve the active page, and write the result.
func TestBrowserCurrentCaptureRoundTrip(t *testing.T) {
	workingDir := t.TempDir()
	connection := newCurrentCaptureConnection()
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newCurrentCaptureFactory(
			&browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}},
			connection,
		),
	})
	client := newCurrentCaptureClient(t, httpServer, workingDir)

	if _, err := client.Start(context.Background(), browser.StartRequest{Scope: "local"}); err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	page, err := client.OpenPage(context.Background(), browser.OpenPageRequest{
		URL: "https://example.test/page",
	})
	if err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}

	if screenshotErr := client.Screenshot(context.Background(), browser.ScreenshotRequest{
		Path: "shot.png",
	}); screenshotErr != nil {
		t.Fatalf("Screenshot() error = %v", screenshotErr)
	}
	if selection := connection.lastScreenshotSelection(t); selection.PageID != page.ID {
		t.Fatalf("round-trip screenshot page = %q, want %q", selection.PageID, page.ID)
	}

	if pdfErr := client.PDF(context.Background(), browser.PDFRequest{
		Path: "page.pdf",
	}); pdfErr != nil {
		t.Fatalf("PDF() error = %v", pdfErr)
	}
	if selection := connection.lastPDFSelection(t); selection.PageID != page.ID {
		t.Fatalf("round-trip pdf page = %q, want %q", selection.PageID, page.ID)
	}

	metadata, err := client.ResponseMetadata(context.Background(), browser.ResponseMetadataRequest{
		MaxHeaderBytes: 512,
	})
	if err != nil {
		t.Fatalf("ResponseMetadata() error = %v", err)
	}
	if metadata.Status != http.StatusOK {
		t.Fatalf("round-trip metadata status = %d, want %d", metadata.Status, http.StatusOK)
	}
	if selection := connection.lastMetadataSelection(t); selection.PageID != page.ID {
		t.Fatalf("round-trip metadata page = %q, want %q", selection.PageID, page.ID)
	}

	data, err := os.ReadFile(filepath.Join(workingDir, "shot.png")) //nolint:gosec // Test artifact under t.TempDir().
	if err != nil {
		t.Fatalf("read screenshot: %v", err)
	}
	if string(data) != "image" {
		t.Fatalf("round-trip screenshot data = %q, want image", data)
	}
}

func newCurrentCaptureClient(
	t *testing.T,
	httpServer *httptest.Server,
	workingDir string,
) *supervisor.Client {
	t.Helper()
	runtimeDir := newRuntimeDir(t)
	host := strings.TrimPrefix(httpServer.URL, "http://")
	runtime := supervisor.Runtime{
		Version:   testVersion,
		PID:       os.Getpid(),
		Network:   "tcp",
		Address:   host,
		Token:     testToken,
		StartedAt: time.Now().UTC(),
	}
	data, err := json.Marshal(runtime)
	if err != nil {
		t.Fatalf("marshal runtime: %v", err)
	}
	if err := os.WriteFile(supervisor.RuntimePath(runtimeDir), data, 0o600); err != nil {
		t.Fatalf("write runtime: %v", err)
	}

	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", host)
		},
		DisableKeepAlives: true,
	}
	client := supervisor.NewClient(supervisor.ClientOptions{
		RuntimeDir: runtimeDir,
		Version:    testVersion,
		WorkingDir: workingDir,
		StateDirs: browser.StateDirs{
			Local:  filepath.Join(workingDir, ".skixx", "browser"),
			Global: filepath.Join(t.TempDir(), ".skixx", "browser"),
		},
		HTTPClient: &http.Client{Transport: transport, Timeout: 5 * time.Second},
	})
	t.Cleanup(func() {
		_ = client.Close()
		transport.CloseIdleConnections()
	})
	return client
}

func decodeCurrentCaptureParams(t *testing.T, params json.RawMessage) map[string]any {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(params, &payload); err != nil {
		t.Fatalf("decode params %s: %v", params, err)
	}
	return payload
}

func assertCurrentCaptureHeaders(t *testing.T, call browserClientCall) {
	t.Helper()
	for _, name := range []string{
		"X-Skixx-CWD",
		"X-Skixx-Local-State-Dir",
		"X-Skixx-Global-State-Dir",
	} {
		if call.headers.Get(name) == "" {
			t.Fatalf("%s missing %s for an active-page capture", call.method, name)
		}
	}
}
