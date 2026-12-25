//go:build !windows

package supervisor_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/oci"
	"github.com/alnah/skixx/internal/supervisor"
)

type profileBrowserTestLauncher struct {
	requests []browser.LaunchRequest
}

type profileTestRuntime struct {
	stopped    []string
	removed    []string
	listStates []oci.ContainerState
}

func (runtime *profileTestRuntime) Info(context.Context) (oci.Info, error) {
	return oci.Info{Backend: oci.BackendDocker}, nil
}

func (runtime *profileTestRuntime) EnsureNetwork(_ context.Context, spec oci.NetworkSpec) (oci.Network, error) {
	return oci.Network{ID: "network", Name: spec.Name}, nil
}

func (runtime *profileTestRuntime) RemoveNetwork(context.Context, string) error { return nil }

func (runtime *profileTestRuntime) ListContainers(context.Context, oci.LabelSelector) ([]oci.ContainerState, error) {
	return runtime.listStates, nil
}

func (runtime *profileTestRuntime) CreateContainer(context.Context, oci.ContainerSpec) (oci.Container, error) {
	return oci.Container{ID: "container"}, nil
}

func (runtime *profileTestRuntime) StartContainer(context.Context, string) error { return nil }

func (runtime *profileTestRuntime) InspectContainer(context.Context, string) (oci.ContainerState, error) {
	return oci.ContainerState{ID: "container", Running: true}, nil
}

func (runtime *profileTestRuntime) StopContainer(_ context.Context, id string, _ time.Duration) error {
	runtime.stopped = append(runtime.stopped, id)
	return nil
}

func (runtime *profileTestRuntime) RemoveContainer(_ context.Context, id string) error {
	runtime.removed = append(runtime.removed, id)
	return nil
}

func (launcher *profileBrowserTestLauncher) LaunchBrowser(
	_ context.Context,
	request browser.LaunchRequest,
) (browser.LaunchResult, error) {
	launcher.requests = append(launcher.requests, request)
	return browser.LaunchResult{
		DebugURL:      "ws://" + request.Profile,
		BrowserPID:    1000 + len(launcher.requests),
		ContainerID:   "container-" + request.Profile,
		Isolation:     browser.IsolationContainer,
		ContainerName: "container-" + request.Profile,
	}, nil
}

func TestServerContainerProfilesAndHandlers(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	launcher := &profileBrowserTestLauncher{}
	runtime := &profileTestRuntime{}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{
		"ws://research": newBrowserTestConnection(),
		"ws://default":  newBrowserTestConnection(),
	})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		BrowserIsolation:         browser.IsolationContainer,
		BrowserImage:             "skixx/browser:test",
		BrowserSeccompProfile:    "/tmp/seccomp.json",
		Runtime:                  runtime,
		PersistentServiceFactory: newProfileBrowserTestFactory(launcher, connector),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	started := decodeBrowserResult[supervisor.BrowserStatusResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserStart,
		supervisor.BrowserStartParams{Scope: "local", Profile: "research"}, headers,
	))
	if started.Profile != "research" {
		t.Fatalf("browser.start profile = %q, want research", started.Profile)
	}
	researchState := filepath.Join(
		dirs.Local, "profiles", browser.ProfileHash("research"), string(browser.DefaultEngine), "state.json",
	)
	if _, err := os.Stat(researchState); err != nil {
		t.Fatalf("research profile state missing: %v", err)
	}
	page := decodeBrowserResult[supervisor.BrowserPageResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserOpen,
		supervisor.BrowserOpenParams{ProfileName: "research", URL: "https://example.test/page"}, headers,
	))
	if page.URL != "https://example.test/page" {
		t.Fatalf("browser.open page = %#v", page)
	}
	status := decodeBrowserResult[supervisor.BrowserStatusResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserStatus,
		supervisor.BrowserStatusParams{Scope: "local", Profile: "research"}, headers,
	))
	if status.Profile != "research" || status.Status != "running" {
		t.Fatalf("browser.status = %#v", status)
	}
	stopped := decodeBrowserResult[supervisor.BrowserStatusResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserStop,
		supervisor.BrowserStopParams{Scope: "local", Profile: "research"}, headers,
	))
	if stopped.Status != "stopped" || stopped.Profile != "research" {
		t.Fatalf("browser.stop = %#v", stopped)
	}
	if len(runtime.stopped) != 1 || runtime.stopped[0] != "container-research" {
		t.Fatalf("container stop calls = %#v", runtime.stopped)
	}
	if _, err := os.Stat(researchState); !os.IsNotExist(err) {
		t.Fatalf("research profile state after stop error = %v, want removed", err)
	}
	pruned := decodeBrowserResult[supervisor.BrowserMaintenanceResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserPrune,
		supervisor.BrowserMaintenanceParams{Profile: "research", DryRun: true}, headers,
	))
	if pruned.Report.Failed != 0 {
		t.Fatalf("browser.prune = %#v", pruned)
	}
}

func TestDaemonStartsWithContainerIsolationWhenOCIUnavailable(t *testing.T) {
	runtimeDir := shortRuntimeDir(t)
	daemon, err := launchDaemonWithOptions(runtimeDir, testVersion, supervisor.RunOptions{
		BrowserIsolation: string(browser.IsolationContainer),
		OCISelect: func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
			return nil, oci.Info{}, errors.New("oci command failed: docker.sock: no such file or directory")
		},
	})
	if err != nil {
		t.Fatalf("launchDaemonWithOptions(container without OCI) error = %v, want daemon started", err)
	}
	t.Cleanup(func() { _ = daemon.stop() })

	client := supervisor.NewClient(supervisor.ClientOptions{
		RuntimeDir: runtimeDir,
		Version:    testVersion,
	})
	t.Cleanup(func() { _ = client.Close() })

	health, err := client.Health(context.Background())
	if err != nil {
		t.Fatalf("Health() after OCI-unavailable startup error = %v, want nil", err)
	}
	if health.Status != "ok" {
		t.Fatalf("Health().Status = %q, want ok", health.Status)
	}
}

func TestDaemonHostDoesNotSelectOCI(t *testing.T) {
	runtimeDir := shortRuntimeDir(t)
	daemon, err := launchDaemonWithOptions(runtimeDir, testVersion, supervisor.RunOptions{
		OCISelect: func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
			t.Error("OCI Select called for host isolation")
			return nil, oci.Info{}, errors.New("should not be called")
		},
	})
	if err != nil {
		t.Fatalf("launchDaemonWithOptions(host) error = %v", err)
	}
	defer func() { _ = daemon.stop() }()
}

func newProfileBrowserTestFactory(
	launcher *profileBrowserTestLauncher,
	connector *browserTestConnector,
) supervisor.BrowserServiceFactory {
	return func(options browser.PersistentServiceOptions) *browser.PersistentService {
		options.Launcher = launcher
		options.Connector = connector
		return browser.NewPersistentService(options)
	}
}

func shortRuntimeDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "skixx-")
	if err != nil {
		t.Fatalf("create short runtime dir: %v", err)
	}
	home, err := os.MkdirTemp("/tmp", "skixx-home-")
	if err != nil {
		t.Fatalf("create test home: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Cleanup(func() {
		_ = os.RemoveAll(dir)
		_ = os.RemoveAll(home)
	})
	return dir
}

func TestDaemonContainerWithInjectedRuntimeStarts(t *testing.T) {
	runtimeDir := shortRuntimeDir(t)
	runtime := &profileTestRuntime{}
	daemon, err := launchDaemonWithOptions(runtimeDir, testVersion, supervisor.RunOptions{
		BrowserIsolation: string(browser.IsolationContainer),
		BrowserImage:     "skixx/browser:test",
		OCIRuntime:       runtime,
	})
	if err != nil {
		t.Fatalf("launchDaemonWithOptions(container) error = %v", err)
	}
	defer func() { _ = daemon.stop() }()
}

func TestClientContainerOptionsReachDaemonSpec(t *testing.T) {
	runtimeDir := shortRuntimeDir(t)
	var got supervisor.DaemonSpec
	var daemon *inProcessDaemon
	client := supervisor.NewClient(supervisor.ClientOptions{
		RuntimeDir:            runtimeDir,
		Version:               testVersion,
		BrowserEngine:         "moli",
		BrowserBackend:        "docker",
		BrowserIsolation:      "container",
		BrowserAllowHosts:     []string{"example.org"},
		BrowserAllowPorts:     []int{443, 8443},
		BrowserImage:          "skixx/browser:test",
		BrowserSeccompProfile: "/etc/skixx/seccomp.json",
		CommandFunc: func(_ context.Context, spec supervisor.DaemonSpec) error {
			got = spec
			var err error
			daemon, err = launchDaemon(spec.RuntimeDir, spec.Version)
			return err
		},
	})
	t.Cleanup(func() {
		_ = client.Close()
		if daemon != nil {
			_ = daemon.stop()
		}
	})
	if _, err := client.Health(context.Background()); err != nil {
		t.Fatalf("Health() error = %v", err)
	}
	if got.BrowserBackend != "docker" || got.BrowserIsolation != "container" ||
		got.BrowserEngine != "moli" ||
		got.BrowserImage != "skixx/browser:test" || got.BrowserSeccompProfile != "/etc/skixx/seccomp.json" ||
		!slices.Equal(got.BrowserAllowHosts, []string{"example.org"}) ||
		!slices.Equal(got.BrowserAllowPorts, []int{443, 8443}) {
		t.Fatalf("DaemonSpec = %#v", got)
	}
}

func TestDaemonAuditDefaultsToHomeAndSurvivesRuntimeRemoval(t *testing.T) {
	runtimeDir := shortRuntimeDir(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	daemon, err := launchDaemonWithOptions(runtimeDir, testVersion, supervisor.RunOptions{})
	if err != nil {
		t.Fatalf("launchDaemonWithOptions(audit default) error = %v", err)
	}
	client := supervisor.NewClient(supervisor.ClientOptions{RuntimeDir: runtimeDir, Version: testVersion})
	t.Cleanup(func() { _ = client.Close() })
	if _, err := client.Health(context.Background()); err != nil {
		t.Fatalf("Health() error = %v", err)
	}
	auditDir := filepath.Join(home, ".skixx", "audit")
	if _, err := os.Stat(auditDir); err != nil {
		t.Fatalf("default audit dir missing: %v", err)
	}
	if err := daemon.stop(); err != nil {
		t.Fatalf("daemon.stop() error = %v", err)
	}
	if err := os.RemoveAll(runtimeDir); err != nil {
		t.Fatalf("remove runtime dir: %v", err)
	}
	if _, err := os.Stat(auditDir); err != nil {
		t.Fatalf("audit dir removed with runtime: %v", err)
	}
}

func TestDaemonAuditFailureFailsStartup(t *testing.T) {
	runtimeDir := shortRuntimeDir(t)
	blocker := filepath.Join(t.TempDir(), "audit-blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write audit blocker: %v", err)
	}
	err := supervisor.Run(context.Background(), supervisor.RunOptions{
		RuntimeDir: runtimeDir,
		Version:    testVersion,
		AuditDir:   blocker,
	})
	if err == nil {
		t.Fatal("Run(audit unavailable) error = nil, want startup failure")
	}
}

func TestDaemonAuditDirOverride(t *testing.T) {
	runtimeDir := shortRuntimeDir(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	auditDir := t.TempDir()
	daemon, err := launchDaemonWithOptions(runtimeDir, testVersion, supervisor.RunOptions{AuditDir: auditDir})
	if err != nil {
		t.Fatalf("launchDaemonWithOptions(audit override) error = %v", err)
	}
	client := supervisor.NewClient(supervisor.ClientOptions{RuntimeDir: runtimeDir, Version: testVersion})
	t.Cleanup(func() { _ = client.Close() })
	if _, healthErr := client.Health(context.Background()); healthErr != nil {
		t.Fatalf("Health() error = %v", healthErr)
	}
	entries, err := os.ReadDir(auditDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("audit override entries = %#v, %v", entries, err)
	}
	if err := daemon.stop(); err != nil {
		t.Fatalf("daemon.stop() error = %v", err)
	}
}

func TestServerReapRunsGlobalContainerReaper(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	launcher := &profileBrowserTestLauncher{}
	runtime := &profileTestRuntime{}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{
		"ws://research": newBrowserTestConnection(),
	})
	server, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		BrowserIsolation:         browser.IsolationContainer,
		BrowserImage:             "skixx/browser:test",
		BrowserSeccompProfile:    "/tmp/seccomp.json",
		Runtime:                  runtime,
		PersistentServiceFactory: newProfileBrowserTestFactory(launcher, connector),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	decodeBrowserResult[supervisor.BrowserStatusResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserStart,
		supervisor.BrowserStartParams{Scope: "local", Profile: "research"}, headers,
	))
	researchState := filepath.Join(
		dirs.Local, "profiles", browser.ProfileHash("research"), string(browser.DefaultEngine), "state.json",
	)
	if err := os.Remove(researchState); err != nil {
		t.Fatalf("remove research state: %v", err)
	}
	runtime.listStates = []oci.ContainerState{{
		ID: "orphan-browser", Running: false,
		Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "browser", "skixx.scope": "local",
			"skixx.profile": "research", "skixx.isolation": "container",
		},
	}}
	report, err := server.ReapWithOptions(context.Background(), browser.ReapOptions{DryRun: true})
	if err != nil {
		t.Fatalf("ReapWithOptions(dry-run) error = %v", err)
	}
	if containsRemoved(runtime.removed, "orphan-browser") {
		t.Fatalf("dry-run removed = %#v", runtime.removed)
	}
	if countReapDecision(report, "dry_run") == 0 {
		t.Fatalf("dry-run decisions = %#v", report.Decisions)
	}
	report, err = server.Reap(context.Background())
	if err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if !containsRemoved(runtime.removed, "orphan-browser") {
		t.Fatalf("reap removed = %#v, want orphan", runtime.removed)
	}
	if report.ClosedBrowsers == 0 {
		t.Fatalf("reap report = %#v, want closed browser", report)
	}
}

func containsRemoved(values []string, want string) bool {
	return slices.Contains(values, want)
}

func countReapDecision(report browser.ReapReport, reason string) int {
	count := 0
	for _, decision := range report.Decisions {
		if decision.Reason == reason {
			count++
		}
	}
	return count
}

func TestServerContainerMaintenanceUsesGlobalReaperWithoutService(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	runtime := &profileTestRuntime{listStates: []oci.ContainerState{{
		ID: "orphan-browser", Running: false,
		Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "browser", "skixx.scope": "local",
			"skixx.profile": "research", "skixx.isolation": "container",
		},
	}}}
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		BrowserIsolation:      browser.IsolationContainer,
		BrowserImage:          "skixx/browser:test",
		BrowserSeccompProfile: "/tmp/seccomp.json",
		Runtime:               runtime,
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserReap, map[string]any{
		"all": true, "dry_run": false,
	}, headers)
	if reply.Error != nil {
		t.Fatalf("browser.reap error = %#v", reply.Error)
	}
	result := decodeBrowserResult[supervisor.BrowserMaintenanceResult](t, reply)
	if !containsRemoved(runtime.removed, "orphan-browser") {
		t.Fatalf("removed = %#v, want orphan after restart", runtime.removed)
	}
	if result.Report.ClosedBrowsers == 0 {
		t.Fatalf("report = %#v, want closed browser", result.Report)
	}
}

func TestServerContainerPruneDoesNotStopRunningOrphan(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	runtime := &profileTestRuntime{listStates: []oci.ContainerState{{
		ID: "stale-browser", Running: true, StartedAt: now.Add(-time.Hour),
		Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "browser", "skixx.scope": "local",
			"skixx.profile": "research", "skixx.isolation": "container",
		},
	}}}
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		BrowserIsolation:      browser.IsolationContainer,
		BrowserImage:          "skixx/browser:test",
		BrowserSeccompProfile: "/tmp/seccomp.json",
		Runtime:               runtime,
		Clock:                 func() time.Time { return now },
		Lifecycle:             browser.LifecycleOptions{BrowserIdle: time.Minute},
	})
	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserPrune,
		map[string]any{"profile": "research"}, browserRequestMetadata(t, cwd, dirs.Local, dirs.Global))
	if reply.Error != nil {
		t.Fatalf("browser.prune error = %#v", reply.Error)
	}
	if len(runtime.removed) != 0 || len(runtime.stopped) != 0 {
		t.Fatalf("prune mutated running orphan: removed=%#v stopped=%#v", runtime.removed, runtime.stopped)
	}
}

func TestServerContainerMaintenanceDryRunAndProfileFilter(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	runtime := &profileTestRuntime{listStates: []oci.ContainerState{
		{ID: "research-browser", Running: false, Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "browser", "skixx.scope": "local",
			"skixx.profile": "research", "skixx.isolation": "container",
		}},
		{ID: "other-browser", Running: false, Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "browser", "skixx.scope": "local",
			"skixx.profile": "other", "skixx.isolation": "container",
		}},
	}}
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		BrowserIsolation:      browser.IsolationContainer,
		BrowserImage:          "skixx/browser:test",
		BrowserSeccompProfile: "/tmp/seccomp.json",
		Runtime:               runtime,
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserReap, map[string]any{
		"all": true, "dry_run": true, "profile": "research",
	}, headers)
	if reply.Error != nil {
		t.Fatalf("browser.reap(dry-run) error = %#v", reply.Error)
	}
	if len(runtime.removed) != 0 || len(runtime.stopped) != 0 {
		t.Fatalf("dry-run mutated: removed=%#v stopped=%#v", runtime.removed, runtime.stopped)
	}
	reply = callBrowserServer(t, httpServer, supervisor.MethodBrowserReap, map[string]any{
		"all": true, "dry_run": false, "profile": "research",
	}, headers)
	if reply.Error != nil {
		t.Fatalf("browser.reap(profile) error = %#v", reply.Error)
	}
	if !containsRemoved(runtime.removed, "research-browser") || containsRemoved(runtime.removed, "other-browser") {
		t.Fatalf("removed = %#v, want only research", runtime.removed)
	}
}

func TestServerContainerMaintenanceFiltersExplicitEngine(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	runtime := &profileTestRuntime{listStates: []oci.ContainerState{
		{ID: "moli-browser", Running: false, Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "browser", "skixx.scope": "local",
			"skixx.profile": "research", "skixx.engine": string(browser.EngineMoli),
			"skixx.isolation": "container",
		}},
		{ID: "chrome-browser", Running: false, Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "browser", "skixx.scope": "local",
			"skixx.profile": "research", "skixx.engine": string(browser.EngineChrome),
			"skixx.isolation": "container",
		}},
	}}
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		BrowserIsolation:      browser.IsolationContainer,
		BrowserImage:          "skixx/browser:test",
		BrowserSeccompProfile: "/tmp/seccomp.json",
		Runtime:               runtime,
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserReap, map[string]any{
		"all": true, "dry_run": false, "profile": "research", "engine": string(browser.EngineMoli),
	}, headers)
	if reply.Error != nil {
		t.Fatalf("browser.reap(engine) error = %#v", reply.Error)
	}
	if !containsRemoved(runtime.removed, "moli-browser") || containsRemoved(runtime.removed, "chrome-browser") {
		t.Fatalf("removed = %#v, want only Moli browser", runtime.removed)
	}
}
