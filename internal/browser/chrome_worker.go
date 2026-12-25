package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/alnah/skixx/internal/egress"
)

// chromePersistentConnector connects a persistent Chrome browser over shared CDP.
type chromePersistentConnector struct {
	RequestPolicy RequestPolicy
	EgressPolicy  *egress.Policy
	Blocked       ResourceSet
}

// ConnectBrowser opens one Chrome CDP connection over the shared client.
func (connector chromePersistentConnector) ConnectBrowser(
	ctx context.Context,
	debugURL string,
) (BrowserConnection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return connectSharedCDP(
		ctx,
		debugURL,
		EngineChrome,
		connector.RequestPolicy,
		connector.EgressPolicy,
		connector.Blocked,
		true,
	)
}

type chromeWorker struct {
	connection     *moliConnection
	pid            int
	tempProfileDir string
	closeOnce      sync.Once
	closeErr       error
}

func newChromeWorker(ctx context.Context, config poolConfig) (*chromeWorker, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dataDir := config.userDataDir()
	tempProfileDir := ""
	if strings.TrimSpace(dataDir) == "" {
		dir, err := os.MkdirTemp("", "skixx-chrome-profile-*")
		if err != nil {
			return nil, fmt.Errorf("create Chrome profile directory: %w", err)
		}
		dataDir = dir
		tempProfileDir = dir
	}
	cleanup := func(cause error) error {
		if tempProfileDir != "" {
			_ = os.RemoveAll(tempProfileDir)
		}
		return cause
	}
	launcher := chromeLauncher{proxyURL: config.proxyURL, guard: config.processGuard}
	result, err := launcher.LaunchBrowser(ctx, LaunchRequest{
		Engine:     EngineChrome,
		DataDir:    dataDir,
		BrowserBin: config.browserBin,
		NoSandbox:  config.noSandbox,
	})
	if err != nil {
		return nil, cleanup(err)
	}
	connector := chromePersistentConnector{
		RequestPolicy: config.requestPolicy,
		EgressPolicy:  config.egressPolicy,
		Blocked:       config.blockedResources,
	}
	rawConnection, err := connector.ConnectBrowser(ctx, result.DebugURL)
	if err != nil {
		_ = DefaultTerminateProcess(result.BrowserPID)
		return nil, cleanup(fmt.Errorf(
			"connect Chrome worker: %w",
			appendChromeDiagnostics(err, result.stderrOutput(), true),
		))
	}
	connection, ok := rawConnection.(*moliConnection)
	if !ok {
		_ = rawConnection.Close(ctx)
		_ = DefaultTerminateProcess(result.BrowserPID)
		return nil, cleanup(errors.New("connect Chrome worker: unexpected connection type"))
	}
	connection.setProcessDiagnostics(result.diagnostics)
	return &chromeWorker{
		connection:     connection,
		pid:            result.BrowserPID,
		tempProfileDir: tempProfileDir,
	}, nil
}

func (worker *chromeWorker) OpenPage(ctx context.Context, request PageRequest) (LoadedPage, error) {
	return worker.connection.OpenStatelessPage(ctx, request)
}

func (worker *chromeWorker) CaptureScreenshot(
	ctx context.Context,
	request ScreenshotRequest,
) ([]byte, error) {
	return worker.connection.CaptureScreenshot(ctx, request)
}

func (worker *chromeWorker) CapturePDF(ctx context.Context, request PDFRequest) ([]byte, error) {
	return worker.connection.CapturePDF(ctx, request)
}

func (worker *chromeWorker) ResponseMetadata(
	ctx context.Context,
	request ResponseMetadataRequest,
) (ResponseMetadata, error) {
	return worker.connection.ResponseMetadata(ctx, request)
}

func (worker *chromeWorker) OpenPersistentPage(
	ctx context.Context,
	request OpenPageRequest,
) (PageInfo, error) {
	return worker.connection.OpenPage(ctx, request)
}

func (worker *chromeWorker) ListPersistentPages(
	ctx context.Context,
	request SessionRequest,
) ([]PageInfo, error) {
	return worker.connection.ListPages(ctx, request)
}

func (worker *chromeWorker) SwitchPersistentPage(
	ctx context.Context,
	request PageSelection,
) (PageInfo, error) {
	return worker.connection.SwitchPage(ctx, request)
}

func (worker *chromeWorker) ClosePersistentPage(ctx context.Context, request PageSelection) error {
	return worker.connection.ClosePage(ctx, request)
}

func (worker *chromeWorker) Click(ctx context.Context, request InteractionRequest) error {
	return worker.connection.Click(ctx, request)
}

func (worker *chromeWorker) Input(ctx context.Context, request InputRequest) error {
	return worker.connection.Input(ctx, request)
}

func (worker *chromeWorker) Wait(ctx context.Context, request WaitRequest) error {
	return worker.connection.Wait(ctx, request)
}

func (worker *chromeWorker) AccessibilityTree(
	ctx context.Context,
	request AccessibilityRequest,
) (AccessibilityTree, error) {
	return worker.connection.AccessibilityTree(ctx, request)
}

func (worker *chromeWorker) CaptureDownload(
	ctx context.Context,
	request DownloadRequest,
) (CapturedDownload, error) {
	return worker.connection.Download(ctx, request)
}

func (worker *chromeWorker) DetectManualChallenge(
	ctx context.Context,
	request ManualChallengeRequest,
) (ManualChallengeResult, error) {
	return worker.connection.DetectManualChallenge(ctx, request)
}

func (worker *chromeWorker) Close() error {
	if worker == nil {
		return nil
	}
	worker.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		closeErr := worker.connection.Close(ctx)
		var terminateErr error
		if worker.pid > 0 {
			terminateErr = DefaultTerminateProcess(worker.pid)
		}
		var cleanupErr error
		if worker.tempProfileDir != "" {
			cleanupErr = os.RemoveAll(worker.tempProfileDir)
		}
		worker.closeErr = errors.Join(closeErr, terminateErr, cleanupErr)
	})
	return worker.closeErr
}

var _ Worker = (*chromeWorker)(nil)
var _ pdfWorker = (*chromeWorker)(nil)
var _ metadataWorker = (*chromeWorker)(nil)
var _ persistentPageWorker = (*chromeWorker)(nil)
var _ interactiveWorker = (*chromeWorker)(nil)
var _ accessibleWorker = (*chromeWorker)(nil)
var _ downloadWorker = (*chromeWorker)(nil)
var _ manualChallengeWorker = (*chromeWorker)(nil)
var _ PersistentConnector = chromePersistentConnector{}
