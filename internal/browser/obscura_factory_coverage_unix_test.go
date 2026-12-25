//go:build !windows

package browser_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
)

//nolint:gocyclo // Coverage test exercises factory success and error branches together.
func TestObscuraFactoryStatelessConnectionLifecycle(t *testing.T) {
	script, argsFile := writeObscuraWorkerScript(t)
	metadataServer := newMoliMetadataTestServer(t)
	factory, factoryErr := browser.NewEngineRegistry().Factory(browser.EngineObscura)
	if factoryErr != nil {
		t.Fatalf("Factory(obscura) error = %v", factoryErr)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := factory.NewStatelessConnection(
		canceled,
		browser.EngineConnectionOptions{Engine: browser.EngineObscura},
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("NewStatelessConnection(canceled) error = %v, want context.Canceled", err)
	}
	if _, launchErr := factory.NewPersistentLauncher(
		canceled,
		browser.EngineLaunchOptions{},
	); !errors.Is(launchErr, context.Canceled) {
		t.Fatalf(
			"NewPersistentLauncher(canceled) error = %v, want context.Canceled",
			launchErr,
		)
	}
	if _, err := factory.NewPersistentConnector(browser.EngineConnectOptions{
		Engine: browser.EngineMoli,
	}); !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("NewPersistentConnector(moli) error = %v, want ErrEngineUnavailable", err)
	}
	missing := filepath.Join(t.TempDir(), "missing-obscura")
	if _, err := factory.NewStatelessConnection(context.Background(), browser.EngineConnectionOptions{
		Engine: browser.EngineObscura, BrowserBin: missing,
	}); !errors.Is(err, browser.ErrEngineNotInstalled) {
		t.Fatalf("NewStatelessConnection(missing) error = %v, want ErrEngineNotInstalled", err)
	}
	if _, err := factory.NewStatelessConnection(context.Background(), browser.EngineConnectionOptions{
		Engine: browser.EngineObscura, BrowserBin: t.TempDir(),
	}); !errors.Is(err, browser.ErrEngineNotInstalled) {
		t.Fatalf("NewStatelessConnection(directory) error = %v, want ErrEngineNotInstalled", err)
	}
	t.Setenv("SKIXX_BROWSER_BIN", missing)
	if _, err := factory.NewStatelessConnection(context.Background(), browser.EngineConnectionOptions{
		Engine: browser.EngineObscura,
	}); !errors.Is(err, browser.ErrEngineNotInstalled) {
		t.Fatalf("NewStatelessConnection(env missing) error = %v, want ErrEngineNotInstalled", err)
	}
	t.Setenv("SKIXX_BROWSER_BIN", script)
	ctx, contextCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer contextCancel()
	raw, err := factory.NewStatelessConnection(ctx, browser.EngineConnectionOptions{
		Engine:       browser.EngineObscura,
		ProxyURL:     "http://127.0.0.1:3128",
		Policy:       browser.ReadOnlyRequestPolicy(),
		EgressPolicy: egress.TestPolicy(),
	})
	if err != nil {
		t.Fatalf("NewStatelessConnection() error = %v", err)
	}
	page, pageErr := raw.OpenStatelessPage(ctx, browser.PageRequest{URL: metadataServer.URL + "/page"})
	if pageErr != nil || !strings.Contains(page.HTML, "Moli Test") {
		t.Fatalf("OpenStatelessPage() = (%#v, %v)", page, pageErr)
	}
	image, imageErr := raw.CaptureScreenshot(ctx, browser.ScreenshotRequest{
		URL: metadataServer.URL + "/page", FullPage: true, Scale: 0.5,
	})
	if imageErr != nil || string(image) != "PNG-DATA" {
		t.Fatalf("CaptureScreenshot() = (%q, %v)", image, imageErr)
	}
	pdfWorker, ok := raw.(interface {
		CapturePDF(context.Context, browser.PDFRequest) ([]byte, error)
	})
	if !ok {
		t.Fatal("Obscura factory connection does not implement PDF capture")
	}
	pdf, pdfErr := pdfWorker.CapturePDF(ctx, browser.PDFRequest{URL: metadataServer.URL + "/page"})
	if pdfErr != nil || !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) {
		t.Fatalf("CapturePDF() = (%q, %v)", pdf, pdfErr)
	}
	if closeErr := raw.Close(ctx); closeErr != nil {
		t.Fatalf("Close() error = %v", closeErr)
	}
	rawArgs, readErr := os.ReadFile(argsFile) //nolint:gosec // Test path is under t.TempDir.
	if readErr != nil {
		t.Fatalf("read args: %v", readErr)
	}
	args := strings.Fields(string(rawArgs))
	if !slices.Contains(args, "--proxy") || !slices.Contains(args, "http://127.0.0.1:3128") ||
		!slices.Contains(args, "--allow-private-network") {
		t.Fatalf("obscura args = %#v, want proxy and private opt-in", args)
	}
}

func TestObscuraLauncherReadyFileValidationErrors(t *testing.T) {
	for _, mode := range []string{"bad_json", "large", "bad_host", "bad_port", "wrong_pid"} {
		t.Run(mode, func(t *testing.T) {
			script, _ := writeObscuraWorkerScript(t)
			t.Setenv("OBSCURA_READY_MODE", mode)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			pool := browser.NewPool(1,
				browser.WithEngine(browser.EngineObscura),
				browser.WithBrowserBin(script),
				browser.WithEgressPolicy(egress.TestPolicy()),
			)
			t.Cleanup(func() { _ = pool.Close() })
			if _, err := pool.Acquire(ctx); !errors.Is(err, browser.ErrEngineUnavailable) {
				t.Fatalf("Acquire(%s) error = %v, want ErrEngineUnavailable", mode, err)
			}
		})
	}
}

func TestObscuraLauncherCancellationWhileWaitingForReadyFile(t *testing.T) {
	script, _ := writeObscuraWorkerScript(t)
	t.Setenv("OBSCURA_READY_MODE", "stall")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	pool := browser.NewPool(1,
		browser.WithEngine(browser.EngineObscura),
		browser.WithBrowserBin(script),
		browser.WithEgressPolicy(egress.TestPolicy()),
	)
	t.Cleanup(func() { _ = pool.Close() })
	_, err := pool.Acquire(ctx)
	if !errors.Is(err, browser.ErrEngineUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Acquire(stall) error = %v, want engine unavailable and deadline exceeded", err)
	}
}

func TestObscuraBinaryLookupMissingOnPath(t *testing.T) {
	t.Setenv("SKIXX_BROWSER_BIN", "")
	t.Setenv("PATH", t.TempDir())
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineObscura)
	if err != nil {
		t.Fatalf("Factory(obscura) error = %v", err)
	}
	if _, err := factory.NewStatelessConnection(context.Background(), browser.EngineConnectionOptions{
		Engine: browser.EngineObscura,
	}); !errors.Is(err, browser.ErrEngineNotInstalled) {
		t.Fatalf("NewStatelessConnection(missing PATH) error = %v, want ErrEngineNotInstalled", err)
	}
}

func TestObscuraLauncherExitsBeforeReadyWithZeroStatus(t *testing.T) {
	script := filepath.Join(t.TempDir(), "fake-obscura-zero.sh")
	//nolint:gosec // Test fixture executable.
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatalf("write exit script: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pool := browser.NewPool(1,
		browser.WithEngine(browser.EngineObscura),
		browser.WithBrowserBin(script),
		browser.WithEgressPolicy(egress.TestPolicy()),
	)
	t.Cleanup(func() { _ = pool.Close() })
	if _, err := pool.Acquire(ctx); !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("Acquire(exit 0) error = %v, want ErrEngineUnavailable", err)
	}
}

func TestObscuraLauncherAcceptsLocalhostReadyHost(t *testing.T) {
	script, _ := writeObscuraWorkerScript(t)
	t.Setenv("OBSCURA_READY_MODE", "localhost_host")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pool := browser.NewPool(1,
		browser.WithEngine(browser.EngineObscura),
		browser.WithBrowserBin(script),
		browser.WithEgressPolicy(egress.TestPolicy()),
	)
	t.Cleanup(func() { _ = pool.Close() })
	if _, err := pool.Acquire(ctx); err != nil {
		t.Fatalf("Acquire(localhost ready host) error = %v", err)
	}
}
