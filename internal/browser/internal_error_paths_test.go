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

func TestWriteFileAtomicReportsFileSystemErrors(t *testing.T) {
	parentFile := filepath.Join(t.TempDir(), "parent-file")
	if err := os.WriteFile(parentFile, []byte("file"), 0o600); err != nil {
		t.Fatalf("write parent file: %v", err)
	}
	if err := writeFileAtomic(filepath.Join(parentFile, "state.json"), []byte("data"), 0o600); err == nil {
		t.Fatal("writeFileAtomic(file parent) error = nil, want directory error")
	}
	readOnlyDir := t.TempDir()
	if err := os.Chmod(readOnlyDir, 0o500); err != nil {
		t.Fatalf("make temp dir read-only: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(readOnlyDir, 0o750) })
	if err := writeFileAtomic(filepath.Join(readOnlyDir, "state.json"), []byte("data"), 0o600); err == nil {
		t.Fatal("writeFileAtomic(read-only dir) error = nil, want temporary file error")
	}
}

func TestPoolSessionWorkerErrorPaths(t *testing.T) {
	ctx := context.Background()
	pool := NewPool(1)
	defer func() { _ = pool.Close() }()
	if _, err := pool.acquirePinnedWorker(ctx, &fakeWorker{}); err == nil {
		t.Fatal("acquirePinnedWorker(unknown worker) error = nil, want error")
	}
	worker := &fakeWorker{}
	pool.mu.Lock()
	pool.workers = append(pool.workers, worker)
	pool.mu.Unlock()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := pool.acquirePinnedWorker(canceled, worker); !errors.Is(err, context.Canceled) {
		t.Fatalf("acquirePinnedWorker(canceled) error = %v, want context.Canceled", err)
	}
	pool.mu.Lock()
	pool.closed = true
	pool.mu.Unlock()
	if _, err := pool.acquirePinnedWorker(ctx, worker); !errors.Is(err, ErrPoolClosed) {
		t.Fatalf("acquirePinnedWorker(closed) error = %v, want ErrPoolClosed", err)
	}
	if profile, session := splitSessionKey("profile-only"); profile != "profile-only" || session != "" {
		t.Fatalf("splitSessionKey(no separator) = %q/%q, want profile-only/empty", profile, session)
	}
}

func TestPoolSessionAffinityErrorPaths(t *testing.T) {
	ctx := context.Background()
	t.Run("acquire session propagates worker error", func(t *testing.T) {
		pool := NewPool(1, WithWorkerFactory(func(ctx context.Context) (Worker, error) {
			return nil, ctx.Err()
		}))
		defer func() { _ = pool.Close() }()
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		if _, _, err := pool.acquireSession(canceled, "profile\x00session"); !errors.Is(err, context.Canceled) {
			t.Fatalf("acquireSession(canceled) error = %v, want context.Canceled", err)
		}
	})
	t.Run("remove session validates persistent worker and list", func(t *testing.T) {
		pool := NewPool(1)
		defer func() { _ = pool.Close() }()
		if err := pool.removeSessionIfEmpty(ctx, "profile\x00session", &poolSession{worker: &fakeWorker{}}); err == nil {
			t.Fatal("removeSessionIfEmpty(non-persistent worker) error = nil, want capability error")
		}
		listError := errors.New("list pages failed")
		worker := &persistentOnlyWorker{listErr: listError}
		session := &poolSession{worker: worker}
		if err := pool.removeSessionIfEmpty(ctx, "profile\x00session", session); !errors.Is(err, listError) {
			t.Fatalf("removeSessionIfEmpty(list error) error = %v, want list error", err)
		}
	})
	t.Run("unknown session and closed pool", func(t *testing.T) {
		pool := NewPool(1)
		defer func() { _ = pool.Close() }()
		if err := pool.Click(ctx, InteractionRequest{
			ProfileName: "missing",
			SessionName: "missing",
		}); err == nil {
			t.Fatal("Click(unknown session) error = nil, want session error")
		}
		worker := &fakeWorker{}
		key := sessionKey("research", "live")
		pool.mu.Lock()
		pool.workers = append(pool.workers, worker)
		pool.sessions[key] = &poolSession{worker: worker}
		pool.closed = true
		pool.mu.Unlock()
		if err := pool.Click(ctx, InteractionRequest{
			ProfileName: "research",
			SessionName: "live",
		}); !errors.Is(err, ErrPoolClosed) {
			t.Fatalf("Click(closed pool) error = %v, want ErrPoolClosed", err)
		}
	})
}

func TestRodWorkerHasPersistentPage(t *testing.T) {
	worker := &rodWorker{sessions: map[string]*rodSession{
		"research\x00live": {
			pages:  []*rodPersistentPage{{id: "page-1"}},
			active: 0,
		},
	}}
	if !worker.hasPersistentPage("research", "live", "") {
		t.Fatal("hasPersistentPage(active) = false, want true")
	}
	if !worker.hasPersistentPage("research", "live", "page-1") {
		t.Fatal("hasPersistentPage(explicit) = false, want true")
	}
	if worker.hasPersistentPage("research", "live", "missing") {
		t.Fatal("hasPersistentPage(missing) = true, want false")
	}
	if worker.hasPersistentPage("missing", "live", "") {
		t.Fatal("hasPersistentPage(missing session) = true, want false")
	}
}

func TestRodPageLifecycleRejectsCanceledContext(t *testing.T) {
	worker := &rodWorker{}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := worker.newPersistentPage(canceled, "https://example.test", nil, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("newPersistentPage(canceled) error = %v, want context.Canceled", err)
	}
	_, err := worker.newLoadedPage(canceled, "https://example.test", nil, "", "page")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("newLoadedPage(canceled) error = %v, want context.Canceled", err)
	}
}

func TestNewRodWorkerReportsConfigurationErrors(t *testing.T) {
	ctx := context.Background()
	config := defaultPoolConfig()
	config.browserBin = t.TempDir()
	if _, err := newRodWorker(ctx, config); !errors.Is(err, ErrBrowserMissing) {
		t.Fatalf("newRodWorker(directory binary) error = %v, want ErrBrowserMissing", err)
	}
	profileFile := filepath.Join(t.TempDir(), "profile-root")
	if err := os.WriteFile(profileFile, []byte("file"), 0o600); err != nil {
		t.Fatalf("write profile root file: %v", err)
	}
	config = defaultPoolConfig()
	config.browserBin = os.Args[0]
	config.profileRoot = profileFile
	config.profileName = "research"
	if _, err := newRodWorker(ctx, config); err == nil {
		t.Fatal("newRodWorker(file user data dir) error = nil, want directory error")
	}
}

func TestPersistentReapScopeAndIdleContainerPaths(t *testing.T) {
	ctx := context.Background()
	now := fixedPersistentClock()
	service := NewPersistentService(PersistentServiceOptions{StateDirs: newTestStateDirs(t)})
	report, err := service.reapScope(ctx, "local", now)
	if err != nil || report.ClosedPages != 0 {
		t.Fatalf("reapScope(no record) report=%#v err=%v, want empty", report, err)
	}
	service.ensureBrowser("local", now, false)
	service.cacheConnection("local", "ws://missing", newFakePersistentBrowser())
	report, err = service.reapScope(ctx, "local", now)
	if err != nil || report.ClosedBrowsers != 0 {
		t.Fatalf("reapScope(missing state) report=%#v err=%v, want empty", report, err)
	}
	if _, ok := service.cachedConnection("local"); ok {
		t.Fatal("reapScope(missing state) kept cached connection")
	}

	containerState := persistentBrowserState{Scope: "local", Isolation: IsolationContainer, ContainerID: "container-id"}
	disconnecting := newFakePersistentBrowser()
	disconnecting.disconnectErr = errors.New("disconnect failed")
	err = service.closeIdleBrowser(ctx, containerState, disconnecting)
	if !errors.Is(err, disconnecting.disconnectErr) {
		t.Fatalf("closeIdleBrowser(disconnect error) error = %v, want disconnect error", err)
	}
	err = service.closeIdleBrowser(ctx, containerState, newFakePersistentBrowser())
	if !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("closeIdleBrowser(no runtime) error = %v, want ErrContainerLaunch", err)
	}
	runtime := &fakeOCIRuntime{}
	service.runtime = runtime
	service.containerStopTimeout = time.Second
	if err := service.closeIdleBrowser(ctx, containerState, newFakePersistentBrowser()); err != nil {
		t.Fatalf("closeIdleBrowser(stopped container) error = %v, want nil", err)
	}
	if len(runtime.stopped) != 1 || len(runtime.removed) != 1 {
		t.Fatalf("closeIdleBrowser runtime stopped=%#v removed=%#v, want one each", runtime.stopped, runtime.removed)
	}
}

func TestPersistentReapClosesAllSessionsOnIdleBrowser(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stateDirs := newTestStateDirs(t)
	browser := newFakePersistentBrowser()
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: stateDirs,
		Launcher:  &fakePersistentLauncher{result: LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}},
		Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://owned": browser}),
		Clock:     fixedPersistentClock,
		Lifecycle: LifecycleOptions{
			BrowserIdle: time.Minute,
			SessionIdle: 24 * time.Hour,
			SessionMax:  48 * time.Hour,
			PageIdle:    24 * time.Hour,
			MaxPages:    8,
		},
		TerminateProcess: func(int) error { return nil },
	})
	if _, err := service.Start(ctx, StartRequest{Scope: "local"}); err != nil {
		t.Fatalf("Start(close all sessions) error = %v", err)
	}
	if _, err := service.OpenPage(ctx, OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         "https://example.test",
	}); err != nil {
		t.Fatalf("OpenPage(close all sessions) error = %v", err)
	}
	browser.closePageErr = errors.New("close page failed")
	if _, err := service.Reap(ctx, fixedPersistentClock().Add(2*time.Minute)); err == nil {
		t.Fatal("Reap(close all sessions error) error = nil, want close error")
	}
	browser.closePageErr = nil
	report, err := service.Reap(ctx, fixedPersistentClock().Add(2*time.Minute))
	if err != nil {
		t.Fatalf("Reap(close all sessions) error = %v", err)
	}
	if report.ClosedPages != 1 || report.ClosedBrowsers != 1 {
		t.Fatalf("Reap(close all sessions) = %#v, want one page and browser", report)
	}
	if keys := sortedSessionKeys(map[persistentSessionKey]*sessionRecord{
		{ProfileName: "b", SessionName: "a"}: {},
		{ProfileName: "a", SessionName: "z"}: {},
		{ProfileName: "a", SessionName: "a"}: {},
	}); keys[0].ProfileName != "a" || keys[0].SessionName != "a" || keys[2].ProfileName != "b" {
		t.Fatalf("sortedSessionKeys() = %#v, want profile/session ordering", keys)
	}
}
