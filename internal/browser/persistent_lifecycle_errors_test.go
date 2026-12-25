//go:build !windows

//nolint:gosec // Tests intentionally exercise read-only state directories.
package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPersistentReapClosesExpiredPagesSessionsAndOwnedBrowser(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stateDirs := newTestStateDirs(t)
	browser := newFakePersistentBrowser()
	launcher := &fakePersistentLauncher{result: LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: stateDirs,
		Launcher:  launcher,
		Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://owned": browser}),
		Clock:     fixedPersistentClock,
		Lifecycle: LifecycleOptions{
			BrowserIdle: time.Minute,
			SessionIdle: time.Minute,
			SessionMax:  time.Hour,
			PageIdle:    time.Minute,
			MaxPages:    8,
		},
		TerminateProcess: func(int) error { return nil },
	})
	if _, err := service.Start(ctx, StartRequest{Scope: "local"}); err != nil {
		t.Fatalf("Start(reaper) error = %v, want nil", err)
	}
	for _, pageURL := range []string{"https://example.test/one", "https://example.test/two"} {
		if _, err := service.OpenPage(ctx, OpenPageRequest{
			ProfileName: "research",
			SessionName: "live",
			URL:         pageURL,
		}); err != nil {
			t.Fatalf("OpenPage(%s) error = %v, want nil", pageURL, err)
		}
	}
	report, err := service.Reap(ctx, fixedPersistentClock().Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Reap(expired browser) error = %v, want nil", err)
	}
	if report.ClosedPages != 2 || report.ClosedSessions != 1 || report.ClosedBrowsers != 1 {
		t.Fatalf("Reap(expired browser) = %#v, want 2 pages, 1 session, 1 browser", report)
	}
	if !browser.closed {
		t.Fatal("Reap(expired browser) did not close owned browser")
	}
	if _, err := os.Stat(filepath.Join(stateDirs.Local, persistentStateFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state after Reap error = %v, want removed", err)
	}
	if service.ActiveBrowsers() != 0 {
		t.Fatalf("ActiveBrowsers(after Reap) = %d, want 0", service.ActiveBrowsers())
	}
}

func TestPersistentReapDisconnectsExpiredExternalBrowser(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stateDirs := newTestStateDirs(t)
	browser := newFakePersistentBrowser()
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: stateDirs,
		Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://external": browser}),
		Clock:     fixedPersistentClock,
		Lifecycle: LifecycleOptions{BrowserIdle: time.Minute},
	})
	writeTestState(t, stateDirs.Local, map[string]any{
		"debug_url": "ws://external",
		"owned":     false,
	})
	service.cacheConnection("local", "ws://external", browser)
	service.ensureBrowser("local", fixedPersistentClock(), false)

	report, err := service.Reap(ctx, fixedPersistentClock().Add(2*time.Minute))
	if err != nil {
		t.Fatalf("Reap(external browser) error = %v, want nil", err)
	}
	if report.ClosedBrowsers != 1 {
		t.Fatalf("Reap(external browser) = %#v, want one closed browser", report)
	}
	if browser.disconnects != 1 || browser.closed {
		t.Fatalf("external browser disconnects=%d closed=%v, want disconnect only",
			browser.disconnects, browser.closed)
	}
	if _, err := os.Stat(filepath.Join(stateDirs.Local, persistentStateFileName)); err != nil {
		t.Fatalf("external state after Reap error = %v, want preserved", err)
	}
	if len(report.Decisions) == 0 || report.Decisions[len(report.Decisions)-1].Action != "disconnect_browser" {
		t.Fatalf("Reap(external browser) decisions = %#v, want disconnect_browser", report.Decisions)
	}
}

func TestPersistentReapReportsSyncCloseAndDisconnectFailures(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stateDirs := newTestStateDirs(t)
	browser := newFakePersistentBrowser()
	browser.pages = []PageInfo{{ID: "page-1", URL: "https://example.test", Active: true}}
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: stateDirs,
		Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://fake": browser}),
		Clock:     fixedPersistentClock,
		Lifecycle: LifecycleOptions{BrowserIdle: time.Minute, PageIdle: time.Minute, SessionIdle: time.Hour},
	})
	writeTestState(t, stateDirs.Local, map[string]any{
		"debug_url": "ws://fake",
		"owned":     false,
	})
	service.cacheConnection("local", "ws://fake", browser)
	if _, err := service.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"}); err != nil {
		t.Fatalf("ListPages(prime reaper failures) error = %v, want nil", err)
	}

	syncError := errors.New("sync pages failed")
	browser.listErr = syncError
	if _, err := service.Reap(ctx, fixedPersistentClock().Add(2*time.Minute)); !errors.Is(err, syncError) {
		t.Fatalf("Reap(sync error) error = %v, want sync error", err)
	}
	browser.listErr = nil

	closeError := errors.New("close page failed")
	browser.closePageErr = closeError
	if _, err := service.Reap(ctx, fixedPersistentClock().Add(2*time.Minute)); !errors.Is(err, closeError) {
		t.Fatalf("Reap(page close error) error = %v, want close error", err)
	}
	browser.closePageErr = nil

	disconnectError := errors.New("disconnect failed")
	browser.disconnectErr = disconnectError
	if _, err := service.Reap(ctx, fixedPersistentClock().Add(2*time.Minute)); !errors.Is(err, disconnectError) {
		t.Fatalf("Reap(disconnect error) error = %v, want disconnect error", err)
	}
}

func TestPersistentReapReportsOwnedBrowserCloseFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stateDirs := newTestStateDirs(t)
	browser := newFakePersistentBrowser()
	browser.closeErr = errors.New("close browser failed")
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: stateDirs,
		Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://owned": browser}),
		Clock:     fixedPersistentClock,
		Lifecycle: LifecycleOptions{BrowserIdle: time.Minute},
	})
	writeTestState(t, stateDirs.Local, map[string]any{
		"debug_url":  "ws://owned",
		"owned":      true,
		"chrome_pid": 4242,
	})
	service.cacheConnection("local", "ws://owned", browser)
	service.ensureBrowser("local", fixedPersistentClock(), true)
	if _, err := service.Reap(ctx, fixedPersistentClock().Add(2*time.Minute)); err == nil {
		t.Fatal("Reap(owned close failure) error = nil, want close error")
	}
	if !browser.closed {
		t.Fatal("Reap(owned close failure) did not attempt close")
	}
}

func TestPersistentReapRestoresOrRemovesLifecycleState(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t.Run("corrupt lifecycle", func(t *testing.T) {
		stateDirs := newTestStateDirs(t)
		if err := os.MkdirAll(stateDirs.Local, 0o750); err != nil {
			t.Fatalf("create state dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(stateDirs.Local, persistentLifecycleFileName), []byte("{"), 0o600); err != nil {
			t.Fatalf("write corrupt lifecycle: %v", err)
		}
		service := NewPersistentService(PersistentServiceOptions{StateDirs: stateDirs})
		if _, err := service.Reap(ctx, fixedPersistentClock()); !errors.Is(err, ErrBrowserLifecycleCorrupt) {
			t.Fatalf("Reap(corrupt lifecycle) error = %v, want lifecycle corrupt", err)
		}
	})
	t.Run("missing state removes lifecycle", func(t *testing.T) {
		stateDirs := newTestStateDirs(t)
		service := NewPersistentService(PersistentServiceOptions{StateDirs: stateDirs})
		if err := service.saveLifecycle("local", persistentLifecycle{InstanceID: "orphan"}); err != nil {
			t.Fatalf("save orphan lifecycle: %v", err)
		}
		if _, err := service.Reap(ctx, fixedPersistentClock()); err != nil {
			t.Fatalf("Reap(orphan lifecycle) error = %v, want nil", err)
		}
		if _, err := os.Stat(filepath.Join(stateDirs.Local, persistentLifecycleFileName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("orphan lifecycle after Reap error = %v, want removed", err)
		}
	})
	t.Run("instance mismatch keeps lifecycle", func(t *testing.T) {
		stateDirs := newTestStateDirs(t)
		writeTestState(t, stateDirs.Local, map[string]any{
			"debug_url":   "ws://unused",
			"owned":       false,
			"instance_id": "state-instance",
		})
		service := NewPersistentService(PersistentServiceOptions{
			StateDirs: stateDirs,
			Connector: newFakePersistentConnector(nil),
		})
		if err := service.saveLifecycle("local", persistentLifecycle{InstanceID: "other-instance"}); err != nil {
			t.Fatalf("save mismatched lifecycle: %v", err)
		}
		if _, err := service.Reap(ctx, fixedPersistentClock()); err != nil {
			t.Fatalf("Reap(instance mismatch) error = %v, want nil", err)
		}
		if _, err := os.Stat(filepath.Join(stateDirs.Local, persistentLifecycleFileName)); err != nil {
			t.Fatalf("mismatched lifecycle after Reap error = %v, want preserved", err)
		}
	})
	t.Run("connection failure keeps state", func(t *testing.T) {
		stateDirs := newTestStateDirs(t)
		writeTestState(t, stateDirs.Local, map[string]any{
			"debug_url":   "ws://dead",
			"owned":       false,
			"instance_id": "same-instance",
		})
		connector := newFakePersistentConnector(nil)
		connector.failures["ws://dead"] = errors.New("connection refused")
		service := NewPersistentService(PersistentServiceOptions{StateDirs: stateDirs, Connector: connector})
		if err := service.saveLifecycle("local", persistentLifecycle{InstanceID: "same-instance"}); err != nil {
			t.Fatalf("save matching lifecycle: %v", err)
		}
		if _, err := service.Reap(ctx, fixedPersistentClock()); err != nil {
			t.Fatalf("Reap(connection failure) error = %v, want nil", err)
		}
		if _, err := os.Stat(filepath.Join(stateDirs.Local, persistentStateFileName)); err != nil {
			t.Fatalf("state after connection failure error = %v, want preserved", err)
		}
	})
}

//nolint:gocyclo // Subtest matrix keeps failure paths explicit.
func TestPersistentShutdownReportsStateAndCloseErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t.Run("corrupt state is discarded", func(t *testing.T) {
		stateDirs := newTestStateDirs(t)
		if err := os.MkdirAll(stateDirs.Local, 0o750); err != nil {
			t.Fatalf("create state dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(stateDirs.Local, persistentStateFileName), []byte("{"), 0o600); err != nil {
			t.Fatalf("write corrupt state: %v", err)
		}
		service := NewPersistentService(PersistentServiceOptions{StateDirs: stateDirs})
		service.ensureBrowser("local", fixedPersistentClock(), true)
		if err := service.Shutdown(ctx); err != nil {
			t.Fatalf("Shutdown(corrupt state) error = %v, want nil", err)
		}
		if service.ActiveBrowsers() != 0 {
			t.Fatalf("ActiveBrowsers(after corrupt shutdown) = %d, want 0", service.ActiveBrowsers())
		}
	})
	t.Run("close error falls back to successful termination", func(t *testing.T) {
		stateDirs := newTestStateDirs(t)
		browser := newFakePersistentBrowser()
		browser.closeErr = errors.New("close failed")
		service := NewPersistentService(PersistentServiceOptions{
			StateDirs:        stateDirs,
			TerminateProcess: func(int) error { return nil },
		})
		writeTestState(t, stateDirs.Local, map[string]any{
			"debug_url":  "ws://owned",
			"owned":      true,
			"chrome_pid": 4242,
		})
		service.cacheConnection("local", "ws://owned", browser)
		if err := service.Shutdown(ctx); err != nil {
			t.Fatalf("Shutdown(close fallback) error = %v, want nil", err)
		}
		if _, err := os.Stat(filepath.Join(stateDirs.Local, persistentStateFileName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("state after fallback Shutdown error = %v, want removed", err)
		}
	})
	t.Run("remove state error is reported", func(t *testing.T) {
		stateDirs := newTestStateDirs(t)
		browser := newFakePersistentBrowser()
		service := NewPersistentService(PersistentServiceOptions{StateDirs: stateDirs})
		writeTestState(t, stateDirs.Local, map[string]any{
			"debug_url":  "ws://owned",
			"owned":      true,
			"chrome_pid": 4242,
		})
		service.cacheConnection("local", "ws://owned", browser)
		if err := os.Chmod(stateDirs.Local, 0o500); err != nil {
			t.Fatalf("make state dir read-only: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(stateDirs.Local, 0o750) })
		if err := service.Shutdown(ctx); err == nil {
			t.Fatal("Shutdown(read-only state) error = nil, want removal error")
		}
	})
	t.Run("connect failure terminates owned browser", func(t *testing.T) {
		stateDirs := newTestStateDirs(t)
		terminated := 0
		connector := newFakePersistentConnector(nil)
		connector.failures["ws://dead"] = errors.New("connection refused")
		service := NewPersistentService(PersistentServiceOptions{
			StateDirs: stateDirs,
			Connector: connector,
			TerminateProcess: func(pid int) error {
				terminated = pid
				return nil
			},
		})
		writeTestState(t, stateDirs.Local, map[string]any{
			"debug_url":  "ws://dead",
			"owned":      true,
			"chrome_pid": 4242,
		})
		if err := service.Shutdown(ctx); err != nil {
			t.Fatalf("Shutdown(connect failure) error = %v, want nil", err)
		}
		if terminated != 4242 {
			t.Fatalf("terminated PID = %d, want 4242", terminated)
		}
	})
	t.Run("connect failure ignores external browser", func(t *testing.T) {
		stateDirs := newTestStateDirs(t)
		connector := newFakePersistentConnector(nil)
		connector.failures["ws://dead"] = errors.New("connection refused")
		service := NewPersistentService(PersistentServiceOptions{StateDirs: stateDirs, Connector: connector})
		writeTestState(t, stateDirs.Local, map[string]any{
			"debug_url": "ws://dead",
			"owned":     false,
		})
		if err := service.Shutdown(ctx); err != nil {
			t.Fatalf("Shutdown(external connect failure) error = %v, want nil", err)
		}
	})
	t.Run("close failure joins terminate failure", func(t *testing.T) {
		stateDirs := newTestStateDirs(t)
		browser := newFakePersistentBrowser()
		browser.closeErr = errors.New("close failed")
		terminateError := errors.New("terminate failed")
		service := NewPersistentService(PersistentServiceOptions{
			StateDirs:        stateDirs,
			TerminateProcess: func(int) error { return terminateError },
		})
		writeTestState(t, stateDirs.Local, map[string]any{
			"debug_url":  "ws://owned",
			"owned":      true,
			"chrome_pid": 4242,
		})
		service.cacheConnection("local", "ws://owned", browser)
		err := service.Shutdown(ctx)
		if err == nil || !errors.Is(err, terminateError) {
			t.Fatalf("Shutdown(terminate error) error = %v, want terminate error", err)
		}
	})
	t.Run("terminate honors canceled context", func(t *testing.T) {
		service := NewPersistentService(PersistentServiceOptions{
			TerminateProcess: func(int) error { return nil },
		})
		canceled, cancel := context.WithCancel(context.Background())
		cancel()
		if err := service.terminateOwned(canceled, 4242); !errors.Is(err, context.Canceled) {
			t.Fatalf("terminateOwned(canceled) error = %v, want context.Canceled", err)
		}
		if err := service.terminateOwned(context.Background(), 0); err != nil {
			t.Fatalf("terminateOwned(zero pid) error = %v, want nil", err)
		}
	})
}

func TestPersistentServiceContainerCloseWithoutRuntime(t *testing.T) {
	ctx := context.Background()
	service := NewPersistentService(PersistentServiceOptions{})
	state := persistentBrowserState{
		Scope:       "local",
		Isolation:   IsolationContainer,
		ContainerID: "container-id",
		Owned:       true,
	}
	if err := service.closeContainerBrowser(ctx, state); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("closeContainerBrowser(no runtime) error = %v, want ErrContainerLaunch", err)
	}
	if err := service.stopContainerBrowser(ctx, state); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("stopContainerBrowser(no runtime) error = %v, want ErrContainerLaunch", err)
	}
	runtime := &fakeOCIRuntime{stopErr: errors.New("stop failed")}
	service.runtime = runtime
	missingID := persistentBrowserState{Scope: "local"}
	if err := service.stopContainerBrowser(ctx, missingID); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("stopContainerBrowser(missing ID) error = %v, want ErrContainerLaunch", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := service.stopContainerBrowser(canceled, state); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopContainerBrowser(canceled) error = %v, want context.Canceled", err)
	}
	if err := service.stopContainerBrowser(ctx, state); err == nil {
		t.Fatal("stopContainerBrowser(stop failure) error = nil, want stop failure")
	}
	service.runtime = &fakeOCIRuntime{removeErr: errors.New("remove failed")}
	if err := service.stopContainerBrowser(ctx, state); err == nil {
		t.Fatal("stopContainerBrowser(remove failure) error = nil, want remove failure")
	}
}
