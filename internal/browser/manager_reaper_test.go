package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

func TestManagerReapRemovesStoppedOrphanAndProxyThenNetworks(t *testing.T) {
	dirs := newTestStateDirs(t)
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-stopped", "research", false, time.Time{}),
		managedProxyContainer("proxy-research", "research"),
	}}
	manager := newReapingManager(dirs, runtime)

	report, err := manager.Reap(context.Background(), fixedPersistentClock())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if len(runtime.removed) != 2 || !containsString(runtime.removed, "browser-stopped") ||
		!containsString(runtime.removed, "proxy-research") {
		t.Fatalf("removed = %#v, want browser and proxy", runtime.removed)
	}
	if len(runtime.stopped) != 1 || runtime.stopped[0] != "proxy-research" {
		t.Fatalf("stopped = %#v, want running proxy only", runtime.stopped)
	}
	if report.ClosedBrowsers != 1 || report.RemovedProxies != 1 || report.RemovedNetworks != 2 {
		t.Fatalf("report = %#v", report)
	}
	if len(runtime.networks) != 2 || runtime.networks[0] != defaultContainerNetwork ||
		runtime.networks[1] != defaultEgressNetwork {
		t.Fatalf("networks = %#v", runtime.networks)
	}
}

func TestManagerReapKeepsRecentRunningOrphanAndItsProxy(t *testing.T) {
	dirs := newTestStateDirs(t)
	now := fixedPersistentClock()
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-active", "research", true, now.Add(-time.Minute)),
		managedProxyContainer("proxy-research", "research"),
	}}
	manager := newReapingManager(dirs, runtime)

	report, err := manager.Reap(context.Background(), now)
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if len(runtime.removed) != 0 || len(runtime.stopped) != 0 || len(runtime.networks) != 0 {
		t.Fatalf("recent orphan mutated: stopped=%#v removed=%#v networks=%#v",
			runtime.stopped, runtime.removed, runtime.networks)
	}
	if report.Skipped < 2 {
		t.Fatalf("report.Skipped = %d, want browser and proxy", report.Skipped)
	}
}

func TestManagerReapRemovesStaleRunningOrphan(t *testing.T) {
	dirs := newTestStateDirs(t)
	now := fixedPersistentClock()
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-stale", "research", true, now.Add(-2*time.Hour)),
		managedProxyContainer("proxy-research", "research"),
	}}
	manager := newReapingManager(dirs, runtime)

	report, err := manager.Reap(context.Background(), now)
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if !containsString(runtime.removed, "browser-stale") || !containsString(runtime.removed, "proxy-research") {
		t.Fatalf("removed = %#v, want stale browser and proxy", runtime.removed)
	}
	if report.KilledProcesses != 1 || report.RemovedProxies != 1 || report.RemovedNetworks != 2 {
		t.Fatalf("report = %#v", report)
	}
}

func TestManagerReapPreservesStateBackedRunningBrowser(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeManagerState(t, dirs, "research", "local", "browser-active")
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-active", "research", true, fixedPersistentClock().Add(-2*time.Hour)),
		managedProxyContainer("proxy-research", "research"),
	}}
	manager := newReapingManager(dirs, runtime)

	report, err := manager.Reap(context.Background(), fixedPersistentClock())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if len(runtime.removed) != 0 || len(runtime.stopped) != 0 || len(runtime.networks) != 0 {
		t.Fatalf("state-backed browser mutated: %#v %#v %#v", runtime.stopped, runtime.removed, runtime.networks)
	}
	if report.Skipped < 2 {
		t.Fatalf("report.Skipped = %d, want browser and proxy", report.Skipped)
	}
}

func TestManagerReapIgnoresOtherProfilesAndBadLabels(t *testing.T) {
	dirs := newTestStateDirs(t)
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("other-profile", "other", false, time.Time{}),
		{ID: "unlabeled", Labels: map[string]string{"skixx.managed": "true"}},
		{ID: "bad-labels", Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "browser", "skixx.scope": "local",
		}},
		{ID: "not-managed", Labels: map[string]string{"skixx.role": "browser"}},
		managedProxyContainer("other-proxy", "other"),
	}}
	manager := newReapingManager(dirs, runtime)

	report, err := manager.ReapWithOptions(context.Background(), fixedPersistentClock(), ReapOptions{
		Profile: "research",
	})
	if err != nil {
		t.Fatalf("ReapWithOptions(profile) error = %v", err)
	}
	if len(runtime.removed) != 0 || len(runtime.stopped) != 0 || len(runtime.networks) != 0 {
		t.Fatalf("unrelated containers mutated: %#v %#v %#v", runtime.stopped, runtime.removed, runtime.networks)
	}
	if report.Skipped != 0 {
		t.Fatalf("report = %#v, want filtered decisions", report)
	}
}

func TestManagerReapDryRunPlansWithoutMutation(t *testing.T) {
	dirs := newTestStateDirs(t)
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-stopped", "research", false, time.Time{}),
		managedProxyContainer("proxy-research", "research"),
	}}
	manager := newReapingManager(dirs, runtime)

	report, err := manager.ReapWithOptions(context.Background(), fixedPersistentClock(), ReapOptions{DryRun: true})
	if err != nil {
		t.Fatalf("ReapWithOptions(dry-run) error = %v", err)
	}
	if len(runtime.removed) != 0 || len(runtime.stopped) != 0 || len(runtime.networks) != 0 {
		t.Fatalf("dry-run mutated: %#v %#v %#v", runtime.stopped, runtime.removed, runtime.networks)
	}
	if report.RemovedNetworks != 0 || report.RemovedProxies != 0 || report.ClosedBrowsers != 0 {
		t.Fatalf("dry-run counts = %#v", report)
	}
	if countDecisionReason(report, "dry_run") < 4 {
		t.Fatalf("dry-run decisions = %#v, want browser, proxy and two networks", report.Decisions)
	}
}

func TestManagerReapKeepsNetworkUsedByOtherManagedContainer(t *testing.T) {
	dirs := newTestStateDirs(t)
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-stopped", "research", false, time.Time{}),
		managedBrowserContainer("browser-other", "other", true, fixedPersistentClock()),
	}}
	manager := newReapingManager(dirs, runtime)

	if _, err := manager.Reap(context.Background(), fixedPersistentClock()); err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if !containsString(runtime.removed, "browser-stopped") {
		t.Fatalf("removed = %#v, want stopped browser", runtime.removed)
	}
	if len(runtime.networks) != 0 {
		t.Fatalf("networks = %#v, want kept while other managed container exists", runtime.networks)
	}
}

func TestManagerReapNetworkRemovalErrorIsReportedWithoutBlocking(t *testing.T) {
	dirs := newTestStateDirs(t)
	runtime := &fakeOCIRuntime{networkRemoveErr: errFakeRuntime}
	manager := newReapingManager(dirs, runtime)

	report, err := manager.Reap(context.Background(), fixedPersistentClock())
	if err != nil {
		t.Fatalf("Reap() error = %v, want nil despite network removal failure", err)
	}
	if report.Failed != 2 || len(runtime.networks) != 2 {
		t.Fatalf("report.Failed=%d networks=%#v", report.Failed, runtime.networks)
	}
}

func TestManagerReapIsIdempotent(t *testing.T) {
	dirs := newTestStateDirs(t)
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-stopped", "research", false, time.Time{}),
	}}
	manager := newReapingManager(dirs, runtime)
	if _, err := manager.Reap(context.Background(), fixedPersistentClock()); err != nil {
		t.Fatalf("first Reap() error = %v", err)
	}
	runtime.listStates = nil
	report, err := manager.Reap(context.Background(), fixedPersistentClock())
	if err != nil {
		t.Fatalf("second Reap() error = %v", err)
	}
	if report.RemovedProxies != 0 || report.ClosedBrowsers != 0 {
		t.Fatalf("second Reap() report = %#v", report)
	}
	if len(runtime.networks) != 4 {
		t.Fatalf("networks = %#v, want internal and external on each pass", runtime.networks)
	}
}

func TestManagerReapProxyInUseIsKept(t *testing.T) {
	dirs := newTestStateDirs(t)
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-active", "research", true, fixedPersistentClock()),
		managedProxyContainer("proxy-research", "research"),
	}}
	manager := newReapingManager(dirs, runtime)

	if _, err := manager.Reap(context.Background(), fixedPersistentClock()); err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if len(runtime.removed) != 0 || len(runtime.stopped) != 0 {
		t.Fatalf("proxy in use mutated: %#v %#v", runtime.stopped, runtime.removed)
	}
}

func TestManagerReapReportsListAndRemoveErrors(t *testing.T) {
	dirs := newTestStateDirs(t)
	runtime := &fakeOCIRuntime{listErr: errFakeRuntime}
	manager := newReapingManager(dirs, runtime)
	if _, err := manager.Reap(context.Background(), fixedPersistentClock()); !errors.Is(err, errFakeRuntime) {
		t.Fatalf("Reap(list error) error = %v", err)
	}

	runtime = &fakeOCIRuntime{
		removeErr: errFakeRuntime,
		listStates: []oci.ContainerState{
			managedBrowserContainer("browser-stopped", "research", false, time.Time{}),
		},
	}
	manager = newReapingManager(dirs, runtime)
	report, err := manager.Reap(context.Background(), fixedPersistentClock())
	if err != nil {
		t.Fatalf("Reap(remove error) error = %v", err)
	}
	if report.Failed == 0 || len(runtime.networks) != 0 {
		t.Fatalf("report=%#v networks=%#v", report, runtime.networks)
	}
}

func newReapingManager(dirs StateDirs, runtime oci.Runtime) *ProfileManager {
	manager := NewManager(ManagerOptions{
		StateDirs: dirs,
		Isolation: IsolationContainer,
		Runtime:   runtime,
		ServiceOptions: PersistentServiceOptions{
			Lifecycle: LifecycleOptions{BrowserIdle: time.Hour},
		},
	})
	if manager.ServiceForProfile("research") == nil {
		panic("test profile service unavailable")
	}
	return manager
}

func managedBrowserContainer(id, profile string, running bool, started time.Time) oci.ContainerState {
	return oci.ContainerState{
		ID: id, Running: running, StartedAt: started,
		Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "browser", "skixx.network": defaultContainerNetwork,
			"skixx.scope": "local", "skixx.profile": profile, "skixx.engine": string(EngineChrome),
			"skixx.isolation": string(IsolationContainer),
		},
	}
}

func managedProxyContainer(id, profile string) oci.ContainerState {
	return oci.ContainerState{
		ID: id, Running: true,
		Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "egress-proxy", "skixx.network": defaultContainerNetwork,
			"skixx.scope": "local", "skixx.profile": profile, "skixx.engine": string(EngineChrome),
			"skixx.isolation": string(IsolationContainer),
		},
	}
}

func writeManagerState(t *testing.T, dirs StateDirs, profile, scope, containerID string) {
	t.Helper()
	profileDirs := chromeProfileDirs(dirs, profile)
	dir := profileDirs.Local
	if scope == "global" {
		dir = profileDirs.Global
	}
	writeTestState(t, dir, map[string]any{
		"profile": profile, "isolation": string(IsolationContainer),
		"container_id": containerID, "debug_url": "ws://browser", "owned": true,
	})
}

func containsString(values []string, want string) bool {
	return slices.Contains(values, want)
}

func countDecisionReason(report ReapReport, reason string) int {
	count := 0
	for _, decision := range report.Decisions {
		if decision.Reason == reason {
			count++
		}
	}
	return count
}

func TestManagerReapDiscoversProfileOutsideStateFile(t *testing.T) {
	dirs := newTestStateDirs(t)
	if err := os.MkdirAll(chromeProfileDirs(dirs, "research").Local, 0o700); err != nil {
		t.Fatalf("create profile dir: %v", err)
	}
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-stopped", "research", false, time.Time{}),
	}}
	manager := NewManager(ManagerOptions{
		StateDirs: dirs,
		Isolation: IsolationContainer,
		Runtime:   runtime,
	})
	if _, err := manager.Reap(context.Background(), fixedPersistentClock()); err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if !containsString(runtime.removed, "browser-stopped") {
		t.Fatalf("removed = %#v, want orphan outside state file", runtime.removed)
	}
}

func TestManagerReapRemovesStoppedProxyAndStateBackedBrowser(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeManagerState(t, dirs, "research", "local", "browser-stopped")
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-stopped", "research", false, time.Time{}),
		{ID: "proxy-stopped", Running: false, Labels: managedProxyContainer("proxy-stopped", "research").Labels},
	}}
	manager := newReapingManager(dirs, runtime)

	report, err := manager.Reap(context.Background(), fixedPersistentClock())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if !containsString(runtime.removed, "browser-stopped") || !containsString(runtime.removed, "proxy-stopped") {
		t.Fatalf("removed = %#v", runtime.removed)
	}
	if len(runtime.stopped) != 0 {
		t.Fatalf("stopped = %#v, want none for stopped containers", runtime.stopped)
	}
	statePath := filepath.Join(chromeProfileDirs(dirs, "research").Local, persistentStateFileName)
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("state after reap error = %v, want removed", err)
	}
	if report.ClosedBrowsers != 1 || report.RemovedProxies != 1 {
		t.Fatalf("report = %#v", report)
	}
}

func TestManagerReapContainerFailurePaths(t *testing.T) {
	t.Run("browser stop", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		now := fixedPersistentClock()
		runtime := &fakeOCIRuntime{
			stopErr: errFakeRuntime,
			listStates: []oci.ContainerState{
				managedBrowserContainer("browser-stale", "research", true, now.Add(-2*time.Hour)),
			},
		}
		manager := newReapingManager(dirs, runtime)
		report, err := manager.Reap(context.Background(), now)
		if err != nil {
			t.Fatalf("Reap() error = %v", err)
		}
		if report.Failed == 0 || len(runtime.networks) != 0 {
			t.Fatalf("report=%#v networks=%#v", report, runtime.networks)
		}
	})
	for _, tt := range []struct {
		name    string
		running bool
		runtime *fakeOCIRuntime
	}{
		{name: "proxy stop", running: true, runtime: &fakeOCIRuntime{stopErr: errFakeRuntime}},
		{name: "proxy remove", running: false, runtime: &fakeOCIRuntime{removeErr: errFakeRuntime}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dirs := newTestStateDirs(t)
			proxy := managedProxyContainer("proxy-failed", "research")
			proxy.Running = tt.running
			tt.runtime.listStates = []oci.ContainerState{proxy}
			manager := newReapingManager(dirs, tt.runtime)
			report, err := manager.Reap(context.Background(), fixedPersistentClock())
			if err != nil {
				t.Fatalf("Reap() error = %v", err)
			}
			if report.Failed == 0 || len(tt.runtime.networks) != 0 {
				t.Fatalf("report=%#v networks=%#v", report, tt.runtime.networks)
			}
		})
	}
}
func TestManagerReapSkipsUnreadableOrMismatchedStateAndUnknownAge(t *testing.T) {
	dirs := newTestStateDirs(t)
	profileDir := chromeProfileDirs(dirs, "research").Local
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		t.Fatalf("create profile dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(profileDir, persistentStateFileName), []byte("{"), 0o600); err != nil {
		t.Fatalf("write corrupt state: %v", err)
	}
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-no-started", "research", true, time.Time{}),
	}}
	manager := newReapingManager(dirs, runtime)
	report, err := manager.Reap(context.Background(), fixedPersistentClock())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if len(runtime.removed) != 0 || report.Skipped == 0 {
		t.Fatalf("corrupt state report=%#v removed=%#v", report, runtime.removed)
	}

	writeManagerState(t, dirs, "research", "local", "other-container")
	runtime.listStates = []oci.ContainerState{
		managedBrowserContainer("browser-no-started", "research", true, time.Time{}),
	}
	report, err = manager.Reap(context.Background(), fixedPersistentClock())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if len(runtime.removed) != 0 || report.Skipped == 0 {
		t.Fatalf("mismatched state report=%#v removed=%#v", report, runtime.removed)
	}
}

func TestManagerReapSkipsMismatchedProxyNetwork(t *testing.T) {
	dirs := newTestStateDirs(t)
	proxy := managedProxyContainer("proxy-network", "research")
	proxy.Labels["skixx.network"] = "skixx-other"
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{proxy}}
	manager := newReapingManager(dirs, runtime)
	report, err := manager.Reap(context.Background(), fixedPersistentClock())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if len(runtime.removed) != 0 || report.Skipped == 0 {
		t.Fatalf("report=%#v removed=%#v", report, runtime.removed)
	}
}

func TestManagerReapWithoutAllKeepsStaleRunningOrphan(t *testing.T) {
	dirs := newTestStateDirs(t)
	now := fixedPersistentClock()
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		managedBrowserContainer("browser-stale", "research", true, now.Add(-2*time.Hour)),
	}}
	manager := newReapingManager(dirs, runtime)
	report, err := manager.ReapWithOptions(context.Background(), now, ReapOptions{})
	if err != nil {
		t.Fatalf("ReapWithOptions() error = %v", err)
	}
	if len(runtime.removed) != 0 || len(runtime.stopped) != 0 || report.Skipped == 0 {
		t.Fatalf("report=%#v removed=%#v stopped=%#v", report, runtime.removed, runtime.stopped)
	}
	if countDecisionReason(report, "not_allowed") == 0 {
		t.Fatalf("decisions = %#v, want not_allowed", report.Decisions)
	}
}

func TestManagerReapFiltersContainersByEngine(t *testing.T) {
	dirs := newTestStateDirs(t)
	moliBrowser := managedBrowserContainer("moli-browser", "research", false, time.Time{})
	moliBrowser.Labels["skixx.engine"] = string(EngineMoli)
	chromeBrowser := managedBrowserContainer("chrome-browser", "research", false, time.Time{})
	moliProxy := managedProxyContainer("moli-proxy", "research")
	moliProxy.Labels["skixx.engine"] = string(EngineMoli)
	chromeProxy := managedProxyContainer("chrome-proxy", "research")
	runtime := &fakeOCIRuntime{listStates: []oci.ContainerState{
		moliBrowser, chromeBrowser, moliProxy, chromeProxy,
	}}
	manager := newReapingManager(dirs, runtime)
	report, err := manager.ReapWithOptions(context.Background(), fixedPersistentClock(), ReapOptions{
		Profile: "research",
		Engine:  EngineMoli,
	})
	if err != nil {
		t.Fatalf("ReapWithOptions(engine) error = %v", err)
	}
	if !containsString(runtime.removed, "moli-browser") || !containsString(runtime.removed, "moli-proxy") {
		t.Fatalf("removed = %#v, want Moli browser and proxy", runtime.removed)
	}
	if containsString(runtime.removed, "chrome-browser") || containsString(runtime.removed, "chrome-proxy") {
		t.Fatalf("removed = %#v, must keep Chrome containers", runtime.removed)
	}
	if report.ClosedBrowsers != 1 || report.RemovedProxies != 1 {
		t.Fatalf("report = %#v, want one Moli browser and proxy", report)
	}
}
