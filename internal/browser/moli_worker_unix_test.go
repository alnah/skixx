//go:build !windows

package browser_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
)

func writeMoliWorkerScript(t *testing.T) string {
	t.Helper()
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	script := filepath.Join(t.TempDir(), "fake-moli-worker.sh")
	binary, binaryErr := os.Executable()
	if binaryErr != nil {
		t.Fatalf("os.Executable() error = %v", binaryErr)
	}
	content := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$MOLI_ARGS_FILE\"\n" +
		"exec \"$MOLI_TEST_BINARY\" -test.run=^TestMoliWorkerHelperProcess$ -- \"$@\"\n"
	//nolint:gosec // Test fixture executable.
	if writeErr := os.WriteFile(script, []byte(content), 0o700); writeErr != nil {
		t.Fatalf("write fake Moli worker: %v", writeErr)
	}
	t.Setenv("MOLI_ARGS_FILE", argsFile)
	t.Setenv("MOLI_TEST_BINARY", binary)
	t.Setenv("MOLI_WORKER_HELPER", "1")
	return script
}

func TestMoliWorkerHelperProcess(t *testing.T) {
	if os.Getenv("MOLI_WORKER_HELPER") != "1" {
		return
	}
	port := ""
	for index, arg := range os.Args {
		if arg == "--port" && index+1 < len(os.Args) {
			port = os.Args[index+1]
		}
	}
	if port == "" {
		os.Exit(2)
	}
	fake := startFakeMoliServer(t)
	listener, listenErr := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:"+port)
	if listenErr != nil {
		os.Exit(3)
	}
	debugURL := fake.url
	if os.Getenv("MOLI_WORKER_BAD_URL") == "1" {
		debugURL = "ws://127.0.0.1:1/devtools/browser/missing"
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"webSocketDebuggerUrl":"` + debugURL + `"}`))
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: time.Second}
	_ = server.Serve(listener)
	os.Exit(0)
}

func newMoliMetadataTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("<!doctype html><html><body>ok</body></html>"))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestMoliWorkerPoolStatelessOperations(t *testing.T) {
	script := writeMoliWorkerScript(t)
	metadataServer := newMoliMetadataTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool := browser.NewPool(
		1,
		browser.WithBrowserBin(script),
		browser.WithEgressPolicy(egress.TestPolicy()),
		browser.WithRequestPolicy(browser.InteractiveRequestPolicy()),
	)
	t.Cleanup(func() { _ = pool.Close() })
	if _, err := pool.FetchRenderedPage(ctx, browser.PageRequest{URL: metadataServer.URL + "/page"}); err != nil {
		t.Fatalf("FetchRenderedPage() error = %v", err)
	}
	screenshotPath := filepath.Join(t.TempDir(), "shot.png")
	if err := pool.Screenshot(ctx, browser.ScreenshotRequest{
		URL: metadataServer.URL + "/page", Path: screenshotPath,
	}); err != nil {
		t.Fatalf("Screenshot() error = %v", err)
	}
	pdfPath := filepath.Join(t.TempDir(), "page.pdf")
	if err := pool.PDF(ctx, browser.PDFRequest{URL: metadataServer.URL + "/page", Path: pdfPath}); err != nil {
		t.Fatalf("PDF() error = %v", err)
	}
	metadata, metadataErr := pool.ResponseMetadata(
		ctx, browser.ResponseMetadataRequest{URL: metadataServer.URL + "/meta"},
	)
	if metadataErr != nil {
		t.Fatalf("ResponseMetadata() error = %v", metadataErr)
	}
	if metadata.Status != http.StatusAccepted {
		t.Fatalf("ResponseMetadata() status = %d, want 202", metadata.Status)
	}
	exerciseMoliPoolPersistentOperations(ctx, t, pool, metadataServer)
}

func exerciseMoliPoolPersistentOperations(
	ctx context.Context,
	t *testing.T,
	pool *browser.Pool,
	metadataServer *httptest.Server,
) {
	t.Helper()
	page, openErr := pool.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: metadataServer.URL + "/page",
	})
	if openErr != nil {
		t.Fatalf("OpenPage() error = %v", openErr)
	}
	pages, listErr := pool.ListPages(ctx, browser.SessionRequest{ProfileName: "research", SessionName: "live"})
	if listErr != nil || len(pages) != 1 {
		t.Fatalf("ListPages() = (%#v, %v)", pages, listErr)
	}
	if _, err := pool.SwitchPage(ctx, browser.PageSelection{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	}); err != nil {
		t.Fatalf("SwitchPage() error = %v", err)
	}
	if err := pool.Click(ctx, browser.InteractionRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, Selector: "#go",
	}); err != nil {
		t.Fatalf("Click() error = %v", err)
	}
	if err := pool.Input(ctx, browser.InputRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID, Selector: "#go", Text: "x",
	}); err != nil {
		t.Fatalf("Input() error = %v", err)
	}
	if err := pool.Wait(ctx, browser.WaitRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
		Selector: "#go", State: browser.WaitAttached,
	}); err != nil {
		t.Fatalf("Wait() error = %v", err)
	}
	if _, err := pool.AccessibilityTree(ctx, browser.AccessibilityRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	}); err != nil {
		t.Fatalf("AccessibilityTree() error = %v", err)
	}
	if _, err := pool.DetectManualChallenge(ctx, browser.ManualChallengeRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	}); err != nil {
		t.Fatalf("DetectManualChallenge() error = %v", err)
	}
	downloadPath := filepath.Join(t.TempDir(), "download.bin")
	if _, err := pool.Download(ctx, browser.DownloadRequest{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
		Selector: "#dl", Path: downloadPath,
	}); err != nil {
		t.Fatalf("Download() error = %v", err)
	}
	if err := pool.ClosePage(ctx, browser.PageSelection{
		ProfileName: "research", SessionName: "live", PageID: page.ID,
	}); err != nil {
		t.Fatalf("ClosePage() error = %v", err)
	}
}

func TestMoliFactoryStatelessOperations(t *testing.T) {
	script := writeMoliWorkerScript(t)
	metadataServer := newMoliMetadataTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	factory, factoryErr := browser.NewEngineRegistry().Factory(browser.EngineMoli)
	if factoryErr != nil {
		t.Fatalf("Factory(moli) error = %v", factoryErr)
	}
	rawStateless, connectErr := factory.NewStatelessConnection(ctx, browser.EngineConnectionOptions{
		Engine: browser.EngineMoli, BrowserBin: script, Policy: browser.InteractiveRequestPolicy(),
	})
	if connectErr != nil {
		t.Fatalf("NewStatelessConnection() error = %v", connectErr)
	}
	stateless, ok := rawStateless.(interface {
		browser.StatelessConnection
		CapturePDF(context.Context, browser.PDFRequest) ([]byte, error)
		ResponseMetadata(context.Context, browser.ResponseMetadataRequest) (browser.ResponseMetadata, error)
	})
	if !ok {
		t.Fatalf("stateless connection type = %T, missing capture capabilities", rawStateless)
	}
	if _, err := stateless.OpenStatelessPage(ctx, browser.PageRequest{URL: metadataServer.URL + "/page"}); err != nil {
		t.Fatalf("stateless OpenStatelessPage() error = %v", err)
	}
	screenshotRequest := browser.ScreenshotRequest{URL: metadataServer.URL + "/page"}
	if _, screenshotErr := stateless.CaptureScreenshot(ctx, screenshotRequest); screenshotErr != nil {
		t.Fatalf("stateless CaptureScreenshot() error = %v", screenshotErr)
	}
	pdfRequest := browser.PDFRequest{URL: metadataServer.URL + "/page"}
	if _, pdfErr := stateless.CapturePDF(ctx, pdfRequest); pdfErr != nil {
		t.Fatalf("stateless CapturePDF() error = %v", pdfErr)
	}
	if _, statelessErr := stateless.ResponseMetadata(
		ctx, browser.ResponseMetadataRequest{URL: "://bad"},
	); statelessErr == nil {
		t.Fatal("stateless ResponseMetadata(bad URL) error = nil, want error")
	}
	if closeErr := stateless.Close(ctx); closeErr != nil {
		t.Fatalf("stateless Close() error = %v", closeErr)
	}
}

func TestMoliWorkerConnectFailureCleansUpProcess(t *testing.T) {
	script := writeMoliWorkerScript(t)
	t.Setenv("MOLI_WORKER_BAD_URL", "1")
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineMoli)
	if err != nil {
		t.Fatalf("Factory(moli) error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := factory.NewStatelessConnection(ctx, browser.EngineConnectionOptions{
		Engine: browser.EngineMoli, BrowserBin: script,
	}); !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("NewStatelessConnection(connect failure) error = %v, want ErrEngineUnavailable", err)
	}
}
