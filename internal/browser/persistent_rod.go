package browser

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/cdp"
	"github.com/go-rod/rod/lib/launcher"
)

type rodPersistentLauncher struct{}

func (rodPersistentLauncher) LaunchBrowser(ctx context.Context, request LaunchRequest) (LaunchResult, error) {
	browserBin := resolvedBrowserBin(request.BrowserBin)
	if err := validateBrowserBin(browserBin); err != nil {
		return LaunchResult{}, err
	}
	if err := os.MkdirAll(request.DataDir, 0o750); err != nil {
		return LaunchResult{}, fmt.Errorf("create browser data directory: %w", err)
	}
	browserLauncher := newRodPersistentChromeLauncher(ctx, request, browserBin)
	controlURL, err := browserLauncher.Launch()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return LaunchResult{}, ctxErr
		}
		return LaunchResult{}, fmt.Errorf("launch browser: %w: %w", ErrBrowserMissing, err)
	}
	return LaunchResult{DebugURL: controlURL, BrowserPID: browserLauncher.PID()}, nil
}

func newRodPersistentChromeLauncher(ctx context.Context, request LaunchRequest, browserBin string) *launcher.Launcher {
	browserLauncher := newLeaklessChromeLauncher(ctx, !request.Show).
		UserDataDir(request.DataDir)
	applyChromeLauncherOptions(browserLauncher, browserBin, request.NoSandbox)
	return browserLauncher
}

type rodPersistentConnector struct {
	RequestPolicy RequestPolicy
}

func (connector rodPersistentConnector) ConnectBrowser(
	ctx context.Context,
	debugURL string,
) (BrowserConnection, error) {
	websocket := &cdp.WebSocket{}
	if err := websocket.Connect(ctx, debugURL, nil); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("connect browser websocket: %w", err)
	}
	client := cdp.New().Start(websocket)
	rodBrowser := rod.New().ControlURL("").Client(client).Context(context.Background())
	if err := rodBrowser.Connect(); err != nil {
		_ = websocket.Close()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("connect browser: %w", err)
	}
	worker := &rodWorker{
		browser:       rodBrowser,
		requestPolicy: connector.RequestPolicy,
		sessions:      make(map[string]*rodSession),
	}
	return &rodBrowserConnection{worker: worker, websocket: websocket}, nil
}

type rodBrowserConnection struct {
	worker         *rodWorker
	websocket      *cdp.WebSocket
	disconnectOnce sync.Once
	disconnectErr  error
}

// SetDownloadDir configures host and container download directories.
func (connection *rodBrowserConnection) SetDownloadDir(hostDir string, containerDir string) {
	if connection == nil || connection.worker == nil {
		return
	}
	connection.worker.downloadHostDir = hostDir
	connection.worker.downloadContainerDir = containerDir
}

func (connection *rodBrowserConnection) Ping(ctx context.Context) error {
	if connection.worker == nil || connection.worker.browser == nil {
		return errors.New("browser connection unavailable")
	}
	_, err := connection.worker.browser.Context(ctx).Version()
	return err
}

func (connection *rodBrowserConnection) OpenPage(ctx context.Context, request OpenPageRequest) (PageInfo, error) {
	return connection.worker.OpenPersistentPage(ctx, request)
}

func (connection *rodBrowserConnection) OpenStatelessPage(
	ctx context.Context,
	request PageRequest,
) (LoadedPage, error) {
	return connection.worker.OpenPage(ctx, request)
}

func (connection *rodBrowserConnection) CaptureScreenshot(
	ctx context.Context,
	request ScreenshotRequest,
) ([]byte, error) {
	return connection.worker.CaptureScreenshot(ctx, request)
}

func (connection *rodBrowserConnection) CapturePDF(
	ctx context.Context,
	request PDFRequest,
) ([]byte, error) {
	return connection.worker.CapturePDF(ctx, request)
}

func (connection *rodBrowserConnection) ResponseMetadata(
	ctx context.Context,
	request ResponseMetadataRequest,
) (ResponseMetadata, error) {
	return connection.worker.ResponseMetadata(ctx, request)
}

func (connection *rodBrowserConnection) ListPages(ctx context.Context, request SessionRequest) ([]PageInfo, error) {
	if err := connection.hydrateSession(ctx, request, ""); err != nil {
		return nil, err
	}
	return connection.worker.ListPersistentPages(ctx, request)
}

func (connection *rodBrowserConnection) SwitchPage(ctx context.Context, request PageSelection) (PageInfo, error) {
	if err := connection.hydrateSession(ctx, selectionSession(request), request.PageID); err != nil {
		return PageInfo{}, err
	}
	return connection.worker.SwitchPersistentPage(ctx, request)
}

func (connection *rodBrowserConnection) ClosePage(ctx context.Context, request PageSelection) error {
	if err := connection.hydrateSession(ctx, selectionSession(request), request.PageID); err != nil {
		return err
	}
	return connection.worker.ClosePersistentPage(ctx, request)
}

func (connection *rodBrowserConnection) Click(ctx context.Context, request InteractionRequest) error {
	if err := connection.hydrateSession(ctx, interactionSession(request), request.PageID); err != nil {
		return err
	}
	return connection.worker.Click(ctx, request)
}

func (connection *rodBrowserConnection) Input(ctx context.Context, request InputRequest) error {
	if err := connection.hydrateSession(ctx, inputSession(request), request.PageID); err != nil {
		return err
	}
	return connection.worker.Input(ctx, request)
}

func (connection *rodBrowserConnection) Wait(ctx context.Context, request WaitRequest) error {
	if err := connection.hydrateSession(ctx, waitSession(request), request.PageID); err != nil {
		return err
	}
	return connection.worker.Wait(ctx, request)
}

func (connection *rodBrowserConnection) AccessibilityTree(
	ctx context.Context,
	request AccessibilityRequest,
) (AccessibilityTree, error) {
	if err := connection.hydrateSession(ctx, accessibilitySession(request), request.PageID); err != nil {
		return AccessibilityTree{}, err
	}
	return connection.worker.AccessibilityTree(ctx, request)
}

func (connection *rodBrowserConnection) DetectManualChallenge(
	ctx context.Context,
	request ManualChallengeRequest,
) (ManualChallengeResult, error) {
	if err := connection.hydrateSession(ctx, challengeSession(request), request.PageID); err != nil {
		return ManualChallengeResult{}, err
	}
	return connection.worker.DetectManualChallenge(ctx, request)
}

func (connection *rodBrowserConnection) Download(
	ctx context.Context,
	request DownloadRequest,
) (CapturedDownload, error) {
	if err := connection.hydrateSession(ctx, downloadSession(request), request.PageID); err != nil {
		return CapturedDownload{}, err
	}
	return connection.worker.CaptureDownload(ctx, request)
}

func (connection *rodBrowserConnection) Close(ctx context.Context) error {
	if connection.worker == nil || connection.worker.browser == nil {
		return connection.Disconnect(ctx)
	}
	done := make(chan error, 1)
	go func() { done <- connection.worker.browser.Context(ctx).Close() }()
	timer := time.NewTimer(browserCloseTimeout)
	defer timer.Stop()

	var closeErr error
	select {
	case closeErr = <-done:
	case <-ctx.Done():
		closeErr = ctx.Err()
	case <-timer.C:
		closeErr = context.DeadlineExceeded
	}
	return errors.Join(closeErr, connection.Disconnect(ctx))
}

func (connection *rodBrowserConnection) Disconnect(context.Context) error {
	connection.disconnectOnce.Do(func() {
		if connection.websocket == nil {
			return
		}
		err := connection.websocket.Close()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		connection.disconnectErr = err
	})
	return connection.disconnectErr
}

// RehydratePageContexts drops cached page handles so the next lookup rebuilds
// them from the live browser. Open targets stay untouched; only Skixx's cached
// handles and their contexts are discarded. The context is accepted for the
// interface contract and unused: rehydration is local and immediate. Calling it
// repeatedly is safe and reports an error only when the connection has no
// worker to invalidate.
func (connection *rodBrowserConnection) RehydratePageContexts(context.Context) error {
	if connection == nil || connection.worker == nil {
		return errors.New("browser connection unavailable")
	}
	connection.worker.invalidatePage("")
	return nil
}

func (connection *rodBrowserConnection) hydrateSession(
	ctx context.Context,
	request SessionRequest,
	activePageID string,
) error {
	if connection.worker.hasPersistentPage(request.ProfileName, request.SessionName, activePageID) {
		return nil
	}
	// Cache page handles from the long-lived browser only. A browser clone
	// carrying the operation context would make every cached handle fail later
	// with "context canceled" once that operation returns.
	pages, err := connection.worker.browser.Pages()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("list browser pages: %w", err)
	}
	persistentPages := make([]*rodPersistentPage, 0, len(pages))
	activeIndex := -1
	for _, page := range pages {
		info, err := pageInfo(ctx, page, request.ProfileName, request.SessionName, page.String())
		if err != nil {
			return err
		}
		if !navigablePageURL(info.URL) {
			continue
		}
		if activePageID != "" && info.ID == activePageID {
			activeIndex = len(persistentPages)
		}
		persistentPages = append(persistentPages, &rodPersistentPage{
			id:   info.ID,
			page: page.Context(context.Background()),
			info: info,
		})
	}
	if activeIndex == -1 && len(persistentPages) > 0 {
		activeIndex = 0
	}
	for index := range persistentPages {
		persistentPages[index].info.Active = index == activeIndex
	}

	connection.worker.mu.Lock()
	defer connection.worker.mu.Unlock()
	session := connection.worker.sessionLocked(request.ProfileName, request.SessionName)
	session.pages = persistentPages
	session.active = activeIndex
	return nil
}
