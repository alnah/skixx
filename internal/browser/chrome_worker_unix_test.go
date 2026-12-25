//go:build !windows

package browser_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
)

func writeChromeWorkerScript(t *testing.T) string {
	t.Helper()
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	script := filepath.Join(t.TempDir(), "fake-chrome-worker.sh")
	binary, binaryErr := os.Executable()
	if binaryErr != nil {
		t.Fatalf("os.Executable() error = %v", binaryErr)
	}
	content := "#!/bin/sh\n" +
		"port=\"\"\n" +
		"address=\"\"\n" +
		"for arg in \"$@\"; do\n" +
		"  case \"$arg\" in\n" +
		"    --remote-debugging-port=*) port=\"${arg#*=}\" ;;\n" +
		"    --remote-debugging-address=*) address=\"${arg#*=}\" ;;\n" +
		"  esac\n" +
		"done\n" +
		"if [ -z \"$port\" ] || [ \"$port\" = \"0\" ] || [ \"$address\" != \"127.0.0.1\" ]; then\n" +
		"  exit 12\n" +
		"fi\n" +
		"printf '%s\\n' \"$@\" > \"$CHROME_ARGS_FILE\"\n" +
		"exec \"$CHROME_TEST_BINARY\" -test.run=^TestChromeHelperProcess$ -- \"$@\"\n"
	//nolint:gosec // Test fixture executable.
	if writeErr := os.WriteFile(script, []byte(content), 0o700); writeErr != nil {
		t.Fatalf("write fake Chrome worker: %v", writeErr)
	}
	t.Setenv("CHROME_ARGS_FILE", argsFile)
	t.Setenv("CHROME_TEST_BINARY", binary)
	t.Setenv("CHROME_WORKER_HELPER", "1")
	return script
}

func TestChromeHelperProcess(t *testing.T) {
	if os.Getenv("CHROME_WORKER_HELPER") != "1" {
		return
	}
	port := ""
	for _, arg := range os.Args {
		if after, ok := strings.CutPrefix(arg, "--remote-debugging-port="); ok {
			port = after
		}
	}
	if port == "" || port == "0" {
		os.Exit(2)
	}
	if marker := os.Getenv("CHROME_WORKER_STDERR"); marker != "" {
		_, _ = os.Stderr.Write([]byte(marker + "\n"))
	}
	fake := startFakeMoliServerWith(t, func(server *fakeMoliServer) {
		server.dropMethod = os.Getenv("CHROME_WORKER_DROP_METHOD")
	})
	listener, listenErr := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:"+port)
	if listenErr != nil {
		os.Exit(3)
	}
	debugURL := fake.url
	if os.Getenv("CHROME_WORKER_BAD_URL") == "1" {
		debugURL = "ws://127.0.0.1:1/devtools/browser/missing"
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"webSocketDebuggerUrl":"` + debugURL + `"}`))
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: time.Second}
	_ = server.Serve(listener)
	os.Exit(0)
}

func TestChromeWorkerPoolStatelessAndPersistentOperations(t *testing.T) {
	script := writeChromeWorkerScript(t)
	metadataServer := newMoliMetadataTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool := browser.NewPool(
		1,
		browser.WithEngine(browser.EngineChrome),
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

func TestChromeLauncherUsesSharedReadyProbeAndHeadlessFlags(t *testing.T) {
	script := writeChromeWorkerScript(t)
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineChrome)
	if err != nil {
		t.Fatalf("Factory(chrome) error = %v", err)
	}
	launcher, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation: browser.IsolationHost,
	})
	if err != nil {
		t.Fatalf("NewPersistentLauncher() error = %v", err)
	}
	dataDir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := launcher.LaunchBrowser(ctx, browser.LaunchRequest{
		Engine:     browser.EngineChrome,
		BrowserBin: script,
		DataDir:    dataDir,
	})
	if err != nil {
		t.Fatalf("LaunchBrowser() error = %v", err)
	}
	t.Cleanup(func() { _ = browser.DefaultTerminateProcess(result.BrowserPID) })
	if result.BrowserPID <= 0 {
		t.Fatalf("BrowserPID = %d, want positive", result.BrowserPID)
	}
	if !strings.HasPrefix(result.DebugURL, "ws://127.0.0.1:") ||
		!strings.Contains(result.DebugURL, "/devtools/browser/") {
		t.Fatalf("DebugURL = %q", result.DebugURL)
	}
	raw, readErr := os.ReadFile(os.Getenv("CHROME_ARGS_FILE")) //nolint:gosec // Test path is under t.TempDir.
	if readErr != nil {
		t.Fatalf("read recorded args: %v", readErr)
	}
	args := strings.Fields(string(raw))
	for _, want := range []string{
		"--disable-gpu",
		"--headless=new",
		"--no-first-run",
		"--remote-debugging-address=127.0.0.1",
		"--user-data-dir=" + dataDir,
	} {
		if !slices.Contains(args, want) {
			t.Fatalf("chrome args = %#v, missing %q", args, want)
		}
	}
	for _, arg := range args {
		if strings.Contains(strings.ToLower(arg), "leakless") || strings.Contains(strings.ToLower(arg), "rod-") {
			t.Fatalf("chrome args = %#v, contains removed Rod flag %q", args, arg)
		}
	}
}

func TestChromeLauncherHeadfulShowAndSandboxFlags(t *testing.T) {
	script := writeChromeWorkerScript(t)
	t.Setenv("ROD_NO_SANDBOX", "1")
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineChrome)
	if err != nil {
		t.Fatalf("Factory(chrome) error = %v", err)
	}
	launcher, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation: browser.IsolationHost,
	})
	if err != nil {
		t.Fatalf("NewPersistentLauncher() error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := launcher.LaunchBrowser(ctx, browser.LaunchRequest{
		Engine:     browser.EngineChrome,
		BrowserBin: script,
		DataDir:    t.TempDir(),
		Show:       true,
	})
	if err != nil {
		t.Fatalf("LaunchBrowser(show) error = %v", err)
	}
	t.Cleanup(func() { _ = browser.DefaultTerminateProcess(result.BrowserPID) })
	raw, readErr := os.ReadFile(os.Getenv("CHROME_ARGS_FILE")) //nolint:gosec // Test path is under t.TempDir.
	if readErr != nil {
		t.Fatalf("read recorded args: %v", readErr)
	}
	args := strings.Fields(string(raw))
	if slices.Contains(args, "--headless=new") {
		t.Fatalf("chrome headful args = %#v, contains headless flag", args)
	}
	if !slices.Contains(args, "--no-sandbox") {
		t.Fatalf("chrome args = %#v, missing --no-sandbox from ROD_NO_SANDBOX=1", args)
	}
}

func TestChromeWorkerConnectFailureCleansUpProcess(t *testing.T) {
	script := writeChromeWorkerScript(t)
	t.Setenv("CHROME_WORKER_BAD_URL", "1")
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineChrome)
	if err != nil {
		t.Fatalf("Factory(chrome) error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := factory.NewStatelessConnection(ctx, browser.EngineConnectionOptions{
		Engine: browser.EngineChrome, BrowserBin: script,
	}); !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("NewStatelessConnection(connect failure) error = %v, want ErrEngineUnavailable", err)
	}
}

func TestChromeFactoryStatelessOperations(t *testing.T) {
	script := writeChromeWorkerScript(t)
	metadataServer := newMoliMetadataTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	factory, factoryErr := browser.NewEngineRegistry().Factory(browser.EngineChrome)
	if factoryErr != nil {
		t.Fatalf("Factory(chrome) error = %v", factoryErr)
	}
	rawStateless, connectErr := factory.NewStatelessConnection(ctx, browser.EngineConnectionOptions{
		Engine:       browser.EngineChrome,
		BrowserBin:   script,
		Policy:       browser.InteractiveRequestPolicy(),
		EgressPolicy: egress.TestPolicy(),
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
	if _, err := stateless.CaptureScreenshot(
		ctx, browser.ScreenshotRequest{URL: metadataServer.URL + "/page"},
	); err != nil {
		t.Fatalf("stateless CaptureScreenshot() error = %v", err)
	}
	if _, err := stateless.CapturePDF(
		ctx, browser.PDFRequest{URL: metadataServer.URL + "/page"},
	); err != nil {
		t.Fatalf("stateless CapturePDF() error = %v", err)
	}
	metadata, metadataErr := stateless.ResponseMetadata(
		ctx, browser.ResponseMetadataRequest{URL: metadataServer.URL + "/meta"},
	)
	if metadataErr != nil || metadata.Status != http.StatusAccepted {
		t.Fatalf("stateless ResponseMetadata() = (%#v, %v)", metadata, metadataErr)
	}
	if _, err := stateless.ResponseMetadata(
		ctx, browser.ResponseMetadataRequest{URL: "://bad"},
	); err == nil {
		t.Fatal("stateless ResponseMetadata(bad URL) error = nil, want error")
	}
	if closeErr := stateless.Close(ctx); closeErr != nil {
		t.Fatalf("stateless Close() error = %v", closeErr)
	}
}

func TestChromeLauncherAndConnectorValidationErrors(t *testing.T) {
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineChrome)
	if err != nil {
		t.Fatalf("Factory(chrome) error = %v", err)
	}
	launcher, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation: browser.IsolationHost,
	})
	if err != nil {
		t.Fatalf("NewPersistentLauncher() error = %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, launchErr := launcher.LaunchBrowser(canceled, browser.LaunchRequest{}); !errors.Is(launchErr, context.Canceled) {
		t.Fatalf("LaunchBrowser(canceled) error = %v, want context.Canceled", launchErr)
	}
	if _, launchErr := launcher.LaunchBrowser(context.Background(), browser.LaunchRequest{
		BrowserBin: filepath.Join(t.TempDir(), "missing-chrome"),
		DataDir:    t.TempDir(),
	}); !errors.Is(launchErr, browser.ErrBrowserMissing) {
		t.Fatalf("LaunchBrowser(missing binary) error = %v, want ErrBrowserMissing", launchErr)
	}
	if _, launchErr := launcher.LaunchBrowser(context.Background(), browser.LaunchRequest{
		BrowserBin: filepath.Join(t.TempDir(), "fake-chrome"),
		DataDir:    t.TempDir(),
	}); !errors.Is(launchErr, browser.ErrBrowserMissing) {
		t.Fatalf("LaunchBrowser(unlaunchable binary) error = %v, want ErrBrowserMissing", launchErr)
	}
	failingScript := filepath.Join(t.TempDir(), "failing-chrome.sh")
	//nolint:gosec // Test fixture executable.
	if writeErr := os.WriteFile(failingScript, []byte("#!/bin/sh\nexit 12\n"), 0o700); writeErr != nil {
		t.Fatalf("write failing Chrome script: %v", writeErr)
	}
	if _, launchErr := launcher.LaunchBrowser(context.Background(), browser.LaunchRequest{
		BrowserBin: failingScript,
		DataDir:    t.TempDir(),
	}); !errors.Is(launchErr, browser.ErrBrowserMissing) {
		t.Fatalf("LaunchBrowser(exiting process) error = %v, want ErrBrowserMissing", launchErr)
	}
	dataFile := filepath.Join(t.TempDir(), "data-file")
	if writeErr := os.WriteFile(dataFile, []byte("x"), 0o600); writeErr != nil {
		t.Fatalf("write data file: %v", writeErr)
	}
	if _, launchErr := launcher.LaunchBrowser(context.Background(), browser.LaunchRequest{
		BrowserBin: failingScript,
		DataDir:    dataFile,
	}); launchErr == nil {
		t.Fatal("LaunchBrowser(file data dir) error = nil, want directory error")
	}
	connector, err := factory.NewPersistentConnector(browser.EngineConnectOptions{Engine: browser.EngineChrome})
	if err != nil {
		t.Fatalf("NewPersistentConnector() error = %v", err)
	}
	if _, connectErr := connector.ConnectBrowser(
		canceled,
		"ws://127.0.0.1:1/missing",
	); !errors.Is(connectErr, context.Canceled) {
		t.Fatalf("ConnectBrowser(canceled) error = %v, want context.Canceled", connectErr)
	}
	dialCtx, dialCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer dialCancel()
	if _, connectErr := connector.ConnectBrowser(
		dialCtx,
		"ws://127.0.0.1:1/missing",
	); !errors.Is(connectErr, browser.ErrEngineUnavailable) {
		t.Fatalf("ConnectBrowser(unreachable) error = %v, want ErrEngineUnavailable", connectErr)
	}
}
