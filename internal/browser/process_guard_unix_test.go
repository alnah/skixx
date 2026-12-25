//go:build !windows

package browser_test

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
	"github.com/alnah/skixx/internal/oci"
)

type browserProcessGuardRecorder struct {
	mu        sync.Mutex
	tracked   []int
	untracked []int
	container map[string]string
}

func (guard *browserProcessGuardRecorder) TrackProcess(pid int) {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	guard.tracked = append(guard.tracked, pid)
}

func (guard *browserProcessGuardRecorder) UntrackProcess(pid int) {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	guard.untracked = append(guard.untracked, pid)
}

func (guard *browserProcessGuardRecorder) TrackContainer(id, runtimePath string, backend oci.Backend) {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	if guard.container == nil {
		guard.container = make(map[string]string)
	}
	guard.container[id] = runtimePath + ":" + string(backend)
}

func (guard *browserProcessGuardRecorder) UntrackContainer(id string) {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	delete(guard.container, id)
}

func (guard *browserProcessGuardRecorder) trackedPID() int {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	if len(guard.tracked) == 0 {
		return 0
	}
	return guard.tracked[len(guard.tracked)-1]
}

func (guard *browserProcessGuardRecorder) waitUntracked(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		guard.mu.Lock()
		found := slices.Contains(guard.untracked, pid)
		guard.mu.Unlock()
		if found {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("process %d was not untracked", pid)
}

func TestChromePoolTracksProcessWithGuard(t *testing.T) {
	script := writeChromeWorkerScript(t)
	metadataServer := newMoliMetadataTestServer(t)
	guard := &browserProcessGuardRecorder{}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool := browser.NewPool(
		1,
		browser.WithEngine(browser.EngineChrome),
		browser.WithBrowserBin(script),
		browser.WithEgressPolicy(egress.TestPolicy()),
		browser.WithRequestPolicy(browser.InteractiveRequestPolicy()),
		browser.WithProcessGuard(guard),
	)
	t.Cleanup(func() { _ = pool.Close() })
	if _, err := pool.FetchRenderedPage(ctx, browser.PageRequest{URL: metadataServer.URL + "/page"}); err != nil {
		t.Fatalf("FetchRenderedPage() error = %v", err)
	}
	pid := guard.trackedPID()
	if pid <= 0 {
		t.Fatalf("tracked pid = %d, want positive", pid)
	}
	if err := pool.Close(); err != nil {
		t.Fatalf("Pool.Close() error = %v", err)
	}
	guard.waitUntracked(t, pid)
}

func TestChromePersistentLauncherTracksProcessWithGuard(t *testing.T) {
	script := writeChromeWorkerScript(t)
	guard := &browserProcessGuardRecorder{}
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineChrome)
	if err != nil {
		t.Fatalf("Factory(chrome) error = %v", err)
	}
	launcher, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation:    browser.IsolationHost,
		ProcessGuard: guard,
	})
	if err != nil {
		t.Fatalf("NewPersistentLauncher(chrome) error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := launcher.LaunchBrowser(ctx, browser.LaunchRequest{
		Engine:     browser.EngineChrome,
		BrowserBin: script,
		DataDir:    filepath.Join(t.TempDir(), "chrome-data"),
	})
	if err != nil {
		t.Fatalf("LaunchBrowser() error = %v", err)
	}
	if guard.trackedPID() != result.BrowserPID {
		t.Fatalf("tracked pid = %d, want %d", guard.trackedPID(), result.BrowserPID)
	}
	if err := browser.DefaultTerminateProcess(result.BrowserPID); err != nil {
		t.Fatalf("DefaultTerminateProcess() error = %v", err)
	}
	guard.waitUntracked(t, result.BrowserPID)
}
