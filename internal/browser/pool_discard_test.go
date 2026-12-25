package browser_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
)

type discardTestWorker struct {
	mu            sync.Mutex
	id            int
	closeCount    *atomic.Int32
	firstClose    *atomic.Int32
	captureErrors []error
	captureCalls  int
	openErrors    []error
	openCalls     int
}

func (worker *discardTestWorker) OpenPage(
	_ context.Context,
	request browser.PageRequest,
) (browser.LoadedPage, error) {
	return browser.LoadedPage{URL: request.URL, HTML: "<html></html>"}, nil
}

func (worker *discardTestWorker) CaptureScreenshot(
	_ context.Context,
	_ browser.ScreenshotRequest,
) ([]byte, error) {
	worker.mu.Lock()
	defer worker.mu.Unlock()
	index := worker.captureCalls
	worker.captureCalls++
	if index < len(worker.captureErrors) && worker.captureErrors[index] != nil {
		return nil, worker.captureErrors[index]
	}
	return []byte("PNG-DATA"), nil
}

func (worker *discardTestWorker) OpenPersistentPage(
	_ context.Context,
	request browser.OpenPageRequest,
) (browser.PageInfo, error) {
	worker.mu.Lock()
	defer worker.mu.Unlock()
	index := worker.openCalls
	worker.openCalls++
	if index < len(worker.openErrors) && worker.openErrors[index] != nil {
		return browser.PageInfo{}, worker.openErrors[index]
	}
	return browser.PageInfo{
		ID: fmt.Sprintf("page-%d-%d", worker.id, index+1), URL: request.URL, Active: true,
	}, nil
}

func (worker *discardTestWorker) ListPersistentPages(
	context.Context,
	browser.SessionRequest,
) ([]browser.PageInfo, error) {
	return []browser.PageInfo{}, nil
}

func (worker *discardTestWorker) SwitchPersistentPage(
	_ context.Context,
	request browser.PageSelection,
) (browser.PageInfo, error) {
	return browser.PageInfo{ID: request.PageID, Active: true}, nil
}

func (worker *discardTestWorker) ClosePersistentPage(
	context.Context,
	browser.PageSelection,
) error {
	return nil
}

func (worker *discardTestWorker) Close() error {
	worker.mu.Lock()
	closeCount := worker.closeCount
	firstClose := worker.firstClose
	worker.mu.Unlock()
	if closeCount != nil {
		closeCount.Add(1)
	}
	if firstClose != nil {
		firstClose.Add(1)
	}
	return nil
}

func TestPoolReplacesUnavailableStatelessWorker(t *testing.T) {
	var mu sync.Mutex
	created := 0
	var firstClosed atomic.Int32
	var secondClosed atomic.Int32
	pool := browser.NewPool(1, browser.WithWorkerFactory(func(context.Context) (browser.Worker, error) {
		mu.Lock()
		defer mu.Unlock()
		created++
		worker := &discardTestWorker{id: created}
		if created == 1 {
			worker.firstClose = &firstClosed
			worker.captureErrors = []error{
				errors.New("capture screenshot: read CDP message: unexpected EOF"),
			}
		} else {
			worker.closeCount = &secondClosed
		}
		return worker, nil
	}))
	t.Cleanup(func() { _ = pool.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	failedPath := filepath.Join(t.TempDir(), "failed.png")
	firstErr := pool.Screenshot(ctx, browser.ScreenshotRequest{
		URL: "https://example.test/page", Path: failedPath,
	})
	if firstErr == nil {
		t.Fatal("Screenshot(unavailable worker) error = nil, want error")
	}
	if got := created; got != 1 {
		t.Fatalf("workers created after failed screenshot = %d, want 1", got)
	}

	screenshotPath := filepath.Join(t.TempDir(), "page.png")
	if err := pool.Screenshot(ctx, browser.ScreenshotRequest{
		URL: "https://example.test/page", Path: screenshotPath,
	}); err != nil {
		t.Fatalf("Screenshot(after discard) error = %v, want nil", err)
	}
	if got := created; got != 2 {
		t.Fatalf("workers created after discard = %d, want 2", got)
	}
	if got := firstClosed.Load(); got != 1 {
		t.Fatalf("first worker close count = %d, want 1", got)
	}
	if _, err := os.Stat(screenshotPath); err != nil {
		t.Fatalf("screenshot after discard missing: %v", err)
	}
	if err := pool.Close(); err != nil {
		t.Fatalf("Close() error = %v, want nil", err)
	}
	if got := secondClosed.Load(); got != 1 {
		t.Fatalf("second worker close count = %d, want 1", got)
	}
}

func TestPoolDiscardsPinnedSessionWorkerAfterUnavailableError(t *testing.T) {
	var mu sync.Mutex
	created := 0
	var firstClosed atomic.Int32
	pool := browser.NewPool(1, browser.WithWorkerFactory(func(context.Context) (browser.Worker, error) {
		mu.Lock()
		defer mu.Unlock()
		created++
		worker := &discardTestWorker{id: created}
		if created == 1 {
			worker.firstClose = &firstClosed
			worker.openErrors = []error{
				nil,
				fmt.Errorf("%w: read CDP message: EOF", browser.ErrEngineUnavailable),
			}
		}
		return worker, nil
	}))
	t.Cleanup(func() { _ = pool.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := pool.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test/one",
	}); err != nil {
		t.Fatalf("OpenPage(first) error = %v, want nil", err)
	}
	if _, err := pool.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test/two",
	}); !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("OpenPage(crash) error = %v, want ErrEngineUnavailable", err)
	}
	if got := firstClosed.Load(); got != 1 {
		t.Fatalf("first worker close count after pinned failure = %d, want 1", got)
	}
	if _, err := pool.OpenPage(ctx, browser.OpenPageRequest{
		ProfileName: "research", SessionName: "live", URL: "https://example.test/three",
	}); err != nil {
		t.Fatalf("OpenPage(after discard) error = %v, want nil", err)
	}
	mu.Lock()
	workersCreated := created
	mu.Unlock()
	if workersCreated != 2 {
		t.Fatalf("workers created after pinned discard = %d, want 2", workersCreated)
	}
}

func TestPoolKeepsWorkerOnBusinessFailures(t *testing.T) {
	failures := []struct {
		name string
		err  error
	}{
		{name: "policy denied", err: fmt.Errorf("screenshot: %w", browser.ErrPolicyDenied)},
		{name: "capability unsupported", err: fmt.Errorf("screenshot: %w", browser.ErrCapabilityUnsupported)},
		{name: "selector not found", err: fmt.Errorf("screenshot: %w", browser.ErrSelectorNotFound)},
		{name: "page not found", err: fmt.Errorf("screenshot: %w", browser.ErrPageNotFound)},
		{name: "timeout", err: fmt.Errorf("screenshot: %w", context.DeadlineExceeded)},
	}
	for _, failure := range failures {
		t.Run(failure.name, func(t *testing.T) {
			var mu sync.Mutex
			created := 0
			var closed atomic.Int32
			pool := browser.NewPool(1, browser.WithWorkerFactory(func(context.Context) (browser.Worker, error) {
				mu.Lock()
				defer mu.Unlock()
				created++
				return &discardTestWorker{
					id:            created,
					closeCount:    &closed,
					captureErrors: []error{failure.err},
				}, nil
			}))
			t.Cleanup(func() { _ = pool.Close() })
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			if err := pool.Screenshot(ctx, browser.ScreenshotRequest{
				URL: "https://example.test/page", Path: filepath.Join(t.TempDir(), "first.png"),
			}); err == nil {
				t.Fatal("Screenshot(business failure) error = nil, want error")
			}
			if err := pool.Screenshot(ctx, browser.ScreenshotRequest{
				URL: "https://example.test/page", Path: filepath.Join(t.TempDir(), "second.png"),
			}); err != nil {
				t.Fatalf("Screenshot(reused worker) error = %v, want nil", err)
			}
			mu.Lock()
			workersCreated := created
			mu.Unlock()
			if workersCreated != 1 {
				t.Fatalf("workers created after business failure = %d, want 1", workersCreated)
			}
			if got := closed.Load(); got != 0 {
				t.Fatalf("worker close count after business failure = %d, want 0", got)
			}
		})
	}
}

func TestPoolDiscardPublicMethodClosesWorkerAndFreesSlot(t *testing.T) {
	var mu sync.Mutex
	created := 0
	var closed atomic.Int32
	pool := browser.NewPool(1, browser.WithWorkerFactory(func(context.Context) (browser.Worker, error) {
		mu.Lock()
		defer mu.Unlock()
		created++
		return &discardTestWorker{id: created, closeCount: &closed}, nil
	}))
	t.Cleanup(func() { _ = pool.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	leased, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire() error = %v, want nil", err)
	}
	discard := reflect.ValueOf(pool).MethodByName("Discard")
	if !discard.IsValid() {
		t.Fatal("Pool has no Discard method")
	}
	discard.Call([]reflect.Value{reflect.ValueOf(leased)})
	if got := closed.Load(); got != 1 {
		t.Fatalf("worker close count after Discard = %d, want 1", got)
	}
	replacement, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire(after Discard) error = %v, want nil", err)
	}
	if replacement == leased {
		t.Fatal("Acquire(after Discard) reused discarded worker")
	}
	mu.Lock()
	workersCreated := created
	mu.Unlock()
	if workersCreated != 2 {
		t.Fatalf("workers created after Discard = %d, want 2", workersCreated)
	}
	pool.Release(replacement)
}
