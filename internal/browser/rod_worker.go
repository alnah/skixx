package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/launcher/flags"
	"github.com/go-rod/rod/lib/proto"

	"github.com/alnah/skixx/internal/egress"
)

const browserCloseTimeout = 5 * time.Second

type rodWorker struct {
	browser              *rod.Browser
	launcher             *launcher.Launcher
	options              WorkerOptions
	egressPolicy         *egress.Policy
	requestPolicy        RequestPolicy
	downloadHostDir      string
	downloadContainerDir string

	mu       sync.Mutex
	sessions map[string]*rodSession

	fetchOnce sync.Once
	fetchErr  error

	closeOnce sync.Once
}

func newRodWorker(ctx context.Context, config poolConfig) (*rodWorker, error) {
	browserBin := resolvedBrowserBin(config.browserBin)
	if err := validateBrowserBin(browserBin); err != nil {
		return nil, err
	}
	userDataDir := config.userDataDir()
	if userDataDir != "" {
		if err := os.MkdirAll(userDataDir, 0o750); err != nil {
			return nil, fmt.Errorf("create browser profile: %w", err)
		}
	}

	workerOptions := config.workerOptions()
	browserLauncher := newRodChromeLauncher(ctx, config, browserBin)
	controlURL, err := browserLauncher.Launch()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("launch browser: %w: %w", ErrBrowserMissing, err)
	}

	rodBrowser := rod.New().ControlURL(controlURL).Context(ctx)
	if err := rodBrowser.Connect(); err != nil {
		cleanupRodLauncher(browserLauncher, userDataDir != "")
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("connect browser: %w: %w", ErrBrowserMissing, err)
	}

	return &rodWorker{
		browser:       rodBrowser.Context(context.Background()),
		launcher:      browserLauncher,
		options:       workerOptions,
		egressPolicy:  config.egressPolicy,
		requestPolicy: config.requestPolicy,
		sessions:      make(map[string]*rodSession),
	}, nil
}

func newRodChromeLauncher(ctx context.Context, config poolConfig, browserBin string) *launcher.Launcher {
	browserLauncher := newLeaklessChromeLauncher(ctx, config.headless).
		Set(flags.Flag("disable-gpu"))
	applyChromeLauncherOptions(browserLauncher, browserBin, config.noSandbox)
	if config.proxyURL != "" {
		browserLauncher = browserLauncher.Proxy(config.proxyURL)
	}
	if userDataDir := config.userDataDir(); userDataDir != "" {
		browserLauncher = browserLauncher.UserDataDir(userDataDir)
	}
	return browserLauncher
}

func resolvedBrowserBin(path string) string {
	if path != "" {
		return path
	}
	if envPath := os.Getenv("SKIXX_BROWSER_BIN"); envPath != "" {
		return envPath
	}
	return os.Getenv("ROD_BROWSER_BIN")
}

func validateBrowserBin(path string) error {
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("browser binary %q: %w: %w", path, ErrBrowserMissing, err)
	}
	if info.IsDir() {
		return fmt.Errorf("browser binary %q is a directory: %w", path, ErrBrowserMissing)
	}
	return nil
}

func (worker *rodWorker) OpenPage(ctx context.Context, request PageRequest) (LoadedPage, error) {
	var loadedPage LoadedPage
	started := time.Now()
	err := worker.withStatelessPage(
		ctx,
		request.URL,
		request.Headers,
		request.UserAgent,
		func(page *rod.Page, timings RenderTimings) error {
			// Reuse the navigation response recorded by the browser instead of
			// issuing a second navigation.
			status := navigationStatus(ctx, page)
			bodyStarted := time.Now()
			html, err := page.HTML()
			timings.Body = time.Since(bodyStarted)
			if err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return ctxErr
				}
				return fmt.Errorf("read rendered html: %w", err)
			}
			timings.Total = time.Since(started)
			loadedPage = LoadedPage{
				URL:     request.URL,
				HTML:    html,
				Status:  status,
				Timings: timings,
			}
			return nil
		},
	)
	return loadedPage, err
}

func (worker *rodWorker) CaptureScreenshot(ctx context.Context, request ScreenshotRequest) ([]byte, error) {
	var image []byte
	err := worker.withStatelessPage(
		ctx,
		request.URL,
		request.Headers,
		request.UserAgent,
		func(page *rod.Page, _ RenderTimings) error {
			capturedImage, err := capturePageScreenshot(page, request)
			if err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return ctxErr
				}
				return fmt.Errorf("capture screenshot: %w", err)
			}
			if err := rejectOversizedCapture(capturedImage, "screenshot", request.MaxBytes); err != nil {
				return err
			}
			image = capturedImage
			return nil
		},
	)
	return image, err
}

// capturePageScreenshot captures the page PNG at the requested scale. A scale
// below 1 clips the capture to the page content size and lets the compositor
// shrink it, so both dimensions follow the scale.
func capturePageScreenshot(page *rod.Page, request ScreenshotRequest) ([]byte, error) {
	capture := &proto.PageCaptureScreenshot{
		Format:                proto.PageCaptureScreenshotFormatPng,
		FromSurface:           true,
		CaptureBeyondViewport: request.FullPage,
	}
	fullPage := request.FullPage
	scale := screenshotScale(request.Scale)
	if scale != DefaultScreenshotScale {
		metrics, err := proto.PageGetLayoutMetrics{}.Call(page)
		if err != nil {
			return nil, fmt.Errorf("read page layout metrics: %w", err)
		}
		if metrics.CSSContentSize == nil {
			return nil, errors.New("read page layout metrics: missing content size")
		}
		capture.Clip = &proto.PageViewport{
			Width:  metrics.CSSContentSize.Width,
			Height: metrics.CSSContentSize.Height,
			Scale:  scale,
		}
		capture.CaptureBeyondViewport = true
		fullPage = false
	}

	return page.Screenshot(fullPage, capture)
}

// screenshotScale returns the accepted capture scale and falls back to 1 for an
// unset or out-of-range value, so a worker never captures a distorted image.
func screenshotScale(scale float64) float64 {
	if !ValidScreenshotScale(scale) {
		return DefaultScreenshotScale
	}
	return scale
}

// invalidatePage drops the cached handle of pageID so the next lookup rebuilds
// it from the live browser. An empty pageID drops every cached handle. Browser
// targets stay open; only Skixx's handles and their contexts are discarded. Each
// session keeps its active index in range: it is clamped to the remaining
// handles and set to -1 when no handle remains.
func (worker *rodWorker) invalidatePage(pageID string) {
	worker.mu.Lock()
	defer worker.mu.Unlock()

	if pageID == "" {
		for _, session := range worker.sessions {
			session.pages = nil
			session.active = -1
		}
		return
	}
	for _, session := range worker.sessions {
		for index, page := range session.pages {
			if page.id != pageID {
				continue
			}
			session.pages = append(session.pages[:index], session.pages[index+1:]...)
			if session.active >= len(session.pages) {
				session.active = len(session.pages) - 1
			}
			break
		}
	}
}

func (worker *rodWorker) Close() error {
	var closeErr error
	worker.closeOnce.Do(func() {
		pagesErr := worker.closePersistentPages()
		browserErr := worker.closeBrowserProcess()
		worker.cleanupLauncherProcess()
		closeErr = errors.Join(pagesErr, browserErr)
	})
	return closeErr
}

func (worker *rodWorker) closeBrowserProcess() error {
	if worker.browser == nil {
		return nil
	}
	browserErr := closeBrowserWithTimeout(worker.browser)
	worker.browser = nil
	return browserErr
}

func (worker *rodWorker) cleanupLauncherProcess() {
	if worker.launcher == nil {
		return
	}
	cleanupRodLauncher(worker.launcher, worker.options.UserDataDir != "")
	worker.launcher = nil
}

func cleanupRodLauncher(browserLauncher *launcher.Launcher, preserveUserDataDir bool) {
	browserLauncher.Kill()
	if preserveUserDataDir {
		return
	}
	browserLauncher.Cleanup()
}

func closeBrowserWithTimeout(browser *rod.Browser) error {
	done := make(chan error, 1)
	go func() {
		done <- browser.Close()
	}()

	timer := time.NewTimer(browserCloseTimeout)
	defer timer.Stop()

	select {
	case err := <-done:
		return err
	case <-timer.C:
		return nil
	}
}
