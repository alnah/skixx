//go:build browser

package browser

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRodPoolReportsInteractionFailures(t *testing.T) {
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/page" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>Failure paths</title><button id="click">Press me</button>`))
	})
	pool := newBrowserPool(t)
	ctx := newBrowserTestContext(t, 30*time.Second)
	page, err := pool.OpenPage(ctx, OpenPageRequest{
		ProfileName: "failure",
		SessionName: "interactions",
		URL:         server.URL + "/page",
	})
	handleBrowserUnavailable(t, err)
	if err != nil {
		t.Fatalf("OpenPage(failure paths) error = %v, want nil", err)
	}
	selection := PageSelection{ProfileName: "failure", SessionName: "interactions", PageID: page.ID}
	missing := AccessibilityRequest{ProfileName: selection.ProfileName, SessionName: selection.SessionName, PageID: "missing"}
	if _, err := pool.AccessibilityTree(ctx, missing); err == nil {
		t.Fatal("AccessibilityTree(missing page) error = nil, want error")
	}
	if _, err := pool.DetectManualChallenge(ctx, ManualChallengeRequest{
		ProfileName: selection.ProfileName,
		SessionName: selection.SessionName,
		PageID:      "missing",
	}); err == nil {
		t.Fatal("DetectManualChallenge(missing page) error = nil, want error")
	}
	challenge, err := pool.DetectManualChallenge(ctx, ManualChallengeRequest{
		ProfileName: selection.ProfileName,
		SessionName: selection.SessionName,
		PageID:      selection.PageID,
	})
	if err != nil {
		t.Fatalf("DetectManualChallenge(no challenge) error = %v, want nil", err)
	}
	if challenge.ManualRequired {
		t.Fatalf("DetectManualChallenge(no challenge) = %#v, want no manual requirement", challenge)
	}

	missingCtx := newBrowserTestContext(t, 10*time.Second)
	clickErr := pool.Click(missingCtx, InteractionRequest{
		ProfileName: selection.ProfileName,
		SessionName: selection.SessionName,
		PageID:      selection.PageID,
		Selector:    "#missing",
	})
	if !errors.Is(clickErr, ErrSelectorNotFound) {
		t.Fatalf("Click(missing selector) error = %v, want ErrSelectorNotFound", clickErr)
	}
	assertInteractionFailureNames(t, "Click(missing selector)", clickErr, "#missing", "interactable")
	inputErr := pool.Input(missingCtx, InputRequest{
		ProfileName: selection.ProfileName,
		SessionName: selection.SessionName,
		PageID:      selection.PageID,
		Selector:    "#missing",
		Text:        "text",
	})
	if !errors.Is(inputErr, ErrSelectorNotFound) {
		t.Fatalf("Input(missing selector) error = %v, want ErrSelectorNotFound", inputErr)
	}
	assertInteractionFailureNames(t, "Input(missing selector)", inputErr, "#missing", "writable")
	waitCtx := newBrowserTestContext(t, 300*time.Millisecond)
	waitErr := pool.Wait(waitCtx, WaitRequest{
		ProfileName: selection.ProfileName,
		SessionName: selection.SessionName,
		PageID:      selection.PageID,
		Selector:    "#missing",
		State:       WaitVisible,
	})
	if !errors.Is(waitErr, ErrSelectorNotFound) {
		t.Fatalf("Wait(missing visible selector) error = %v, want ErrSelectorNotFound", waitErr)
	}
	assertInteractionFailureNames(t, "Wait(missing visible selector)", waitErr, "#missing", "visible")
	canceledWait, cancelWait := context.WithCancel(context.Background())
	cancelWait()
	waitErr = pool.Wait(canceledWait, WaitRequest{
		ProfileName: selection.ProfileName,
		SessionName: selection.SessionName,
		PageID:      selection.PageID,
		Selector:    "#missing",
		State:       WaitAttached,
	})
	if !errors.Is(waitErr, context.Canceled) {
		t.Fatalf("Wait(canceled attached selector) error = %v, want context.Canceled preserved", waitErr)
	}
	downloadCtx, cancelDownload := context.WithTimeout(ctx, 5*time.Second)
	defer cancelDownload()
	_, downloadErr := pool.Download(downloadCtx, DownloadRequest{
		ProfileName: selection.ProfileName,
		SessionName: selection.SessionName,
		PageID:      selection.PageID,
		Selector:    "#missing",
		Path:        filepath.Join(t.TempDir(), "missing.txt"),
	})
	if !errors.Is(downloadErr, ErrSelectorNotFound) {
		t.Fatalf("Download(missing selector) error = %v, want ErrSelectorNotFound", downloadErr)
	}
	if !strings.Contains(downloadErr.Error(), "#missing") {
		t.Fatalf("Download(missing selector) error = %q, want selector named", downloadErr)
	}
}

func TestRodPoolReportsPageSetupFailures(t *testing.T) {
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>Setup</title>`))
	})
	pool := newBrowserPool(t)
	ctx := newBrowserTestContext(t, 30*time.Second)
	if _, err := pool.FetchPage(ctx, PageRequest{URL: server.URL + "/warm"}); err != nil {
		handleBrowserUnavailable(t, err)
		t.Fatalf("FetchPage(warm worker) error = %v, want nil", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := pool.FetchPage(canceled, PageRequest{URL: server.URL + "/canceled"}); err == nil {
		t.Fatal("FetchPage(canceled context) error = nil, want context error")
	}
	if _, err := pool.FetchPage(ctx, PageRequest{URL: "http://127.0.0.1:1/unreachable"}); err == nil ||
		!strings.Contains(err.Error(), "navigate page") {
		t.Fatalf("FetchPage(unreachable) error = %v, want navigate page", err)
	}
	if _, err := pool.FetchPage(ctx, PageRequest{
		URL:     server.URL + "/headers",
		Headers: map[string]string{"X-Skixx-Bad\nHeader": "value"},
	}); err == nil {
		t.Fatal("FetchPage(invalid extra header) error = nil, want header error")
	}
	if err := pool.Screenshot(ctx, ScreenshotRequest{
		URL:      server.URL + "/screenshot",
		Path:     filepath.Join(t.TempDir(), "oversized.png"),
		MaxBytes: 1,
	}); err == nil {
		t.Fatal("Screenshot(oversized) error = nil, want oversized error")
	}
	if err := pool.PDF(ctx, PDFRequest{
		URL:      server.URL + "/pdf",
		Path:     filepath.Join(t.TempDir(), "oversized.pdf"),
		MaxBytes: 1,
	}); err == nil {
		t.Fatal("PDF(oversized) error = nil, want oversized error")
	}
}

func TestRodPoolReportsDownloadDirectoryFailure(t *testing.T) {
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><title>Download dir</title><a id="download" href="/fixture.txt" download="fixture.txt">Download</a>`))
	})
	pool := newBrowserPool(t)
	ctx := newBrowserTestContext(t, 30*time.Second)
	page, err := pool.OpenPage(ctx, OpenPageRequest{
		ProfileName: "failure",
		SessionName: "download",
		URL:         server.URL + "/page",
	})
	handleBrowserUnavailable(t, err)
	if err != nil {
		t.Fatalf("OpenPage(download dir) error = %v, want nil", err)
	}
	invalidTempRoot := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(invalidTempRoot, []byte("file"), 0o600); err != nil {
		t.Fatalf("write invalid temp root: %v", err)
	}
	t.Setenv("TMPDIR", invalidTempRoot)
	t.Setenv("TMP", invalidTempRoot)
	t.Setenv("TEMP", invalidTempRoot)
	if _, err := pool.Download(ctx, DownloadRequest{
		ProfileName: "failure",
		SessionName: "download",
		PageID:      page.ID,
		Selector:    "#download",
		Path:        filepath.Join(t.TempDir(), "fixture.txt"),
	}); err == nil || !strings.Contains(err.Error(), "create download directory") {
		t.Fatalf("Download(invalid temp dir) error = %v, want create download directory", err)
	}
}
