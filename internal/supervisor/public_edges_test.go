//go:build !windows

package supervisor_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/oci"
	"github.com/alnah/skixx/internal/supervisor"
)

func callRawMethod(t *testing.T, httpServer *httptest.Server, method string, paramsRaw string) supervisor.Reply {
	t.Helper()
	body := fmt.Sprintf(`{"method":%q,"params":%s}`, method, paramsRaw)
	request, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		httpServer.URL+supervisor.CallPath,
		strings.NewReader(body),
	)
	if err != nil {
		t.Fatalf("create raw call request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+testToken)
	response, err := httpServer.Client().Do(request)
	if err != nil {
		t.Fatalf("post raw call: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	return decodeReply(t, response)
}

func TestBrowserHandlersRejectMalformedParams(t *testing.T) {
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{})
	methods := []string{
		supervisor.MethodBrowserStart,
		supervisor.MethodBrowserStop,
		supervisor.MethodBrowserStatus,
		supervisor.MethodBrowserConnect,
		supervisor.MethodBrowserOpen,
		supervisor.MethodBrowserPages,
		supervisor.MethodBrowserSwitch,
		supervisor.MethodBrowserClosePage,
		supervisor.MethodBrowserClick,
		supervisor.MethodBrowserInput,
		supervisor.MethodBrowserWait,
		supervisor.MethodBrowserAccessibility,
		supervisor.MethodBrowserChallenge,
		supervisor.MethodBrowserDownload,
		supervisor.MethodBrowserPrune,
		supervisor.MethodBrowserReap,
		supervisor.MethodBrowserScreenshot,
		supervisor.MethodBrowserPDF,
		supervisor.MethodBrowserMetadata,
	}
	for _, method := range methods {
		t.Run(method, func(t *testing.T) {
			reply := callRawMethod(t, httpServer, method, `"not json"`)
			if reply.Error == nil {
				t.Fatal("malformed params error = nil, want decode error")
			}
		})
	}
}

func hasAuditEvent(
	recorder *recordingAudit,
	method string,
	action string,
	host string,
) bool {
	for _, event := range recorder.snapshot() {
		if event.Method == method && event.Action == action && event.Host == host {
			return true
		}
	}
	return false
}

func TestServerAuditRecordsAllMethodSubjects(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	recorder := &recordingAudit{}
	launcher := &browserTestLauncher{
		result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242},
	}
	connector := newBrowserTestConnector(
		map[string]*browserTestConnection{"ws://owned": newBrowserTestConnection()},
	)
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		Audit:                    recorder,
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	tests := []struct {
		method     string
		params     any
		wantAction string
		wantHost   string
	}{
		{
			supervisor.MethodBrowserStart,
			supervisor.BrowserStartParams{Scope: "local", Profile: "work"},
			"start",
			"",
		},
		{
			supervisor.MethodBrowserOpen,
			supervisor.BrowserOpenParams{ProfileName: "work", URL: "https://example.test/page"},
			"open",
			"example.test",
		},
		{
			supervisor.MethodBrowserPages,
			supervisor.BrowserSessionParams{ProfileName: "work"},
			"pages",
			"",
		},
		{
			supervisor.MethodBrowserSwitch,
			supervisor.BrowserSelectionParams{ProfileName: "work", PageID: "page-1"},
			"switch",
			"",
		},
		{
			supervisor.MethodBrowserStop,
			supervisor.BrowserStopParams{Scope: "global", Profile: "work"},
			"stop",
			"",
		},
		{
			supervisor.MethodBrowserStatus,
			supervisor.BrowserStatusParams{Scope: "auto", Profile: "work"},
			"status",
			"",
		},
		{
			supervisor.MethodBrowserPrune,
			supervisor.BrowserMaintenanceParams{Profile: "work", DryRun: true},
			"prune",
			"",
		},
		{
			supervisor.MethodBrowserReap,
			supervisor.BrowserMaintenanceParams{Profile: "work", All: true, DryRun: true},
			"reap",
			"",
		},
		{
			supervisor.MethodBrowserClick,
			supervisor.BrowserInteractionParams{ProfileName: "work", Host: "example.test"},
			"click",
			"example.test",
		},
		{
			supervisor.MethodBrowserInput,
			supervisor.BrowserInputParams{ProfileName: "work", Host: "example.test"},
			"input",
			"example.test",
		},
		{
			supervisor.MethodBrowserWait,
			supervisor.BrowserWaitParams{ProfileName: "work"},
			"wait",
			"",
		},
		{
			supervisor.MethodBrowserAccessibility,
			supervisor.BrowserAccessibilityParams{ProfileName: "work"},
			"accessibility",
			"",
		},
		{
			supervisor.MethodBrowserChallenge,
			supervisor.BrowserChallengeParams{ProfileName: "work"},
			"challenge",
			"",
		},
		{
			supervisor.MethodBrowserDownload,
			supervisor.BrowserDownloadParams{
				ProfileName: "work", Host: "example.test", Selector: "a", Path: "out.bin",
			},
			"download",
			"example.test",
		},
		{
			supervisor.MethodBrowserScreenshot,
			supervisor.BrowserScreenshotParams{URL: "https://example.test/img", Path: "out.png"},
			"screenshot",
			"example.test",
		},
		{
			supervisor.MethodBrowserPDF,
			supervisor.BrowserPDFParams{URL: "https://example.test/doc", Path: "out.pdf"},
			"pdf",
			"example.test",
		},
		{
			supervisor.MethodBrowserMetadata,
			supervisor.BrowserMetadataParams{URL: "https://example.test/meta"},
			"metadata",
			"example.test",
		},
		{
			supervisor.MethodBrowserConnect,
			supervisor.BrowserConnectParams{Scope: "global", HostPort: "127.0.0.1:9222"},
			"connect",
			"127.0.0.1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.wantAction, func(t *testing.T) {
			callBrowserServer(t, httpServer, tt.method, tt.params, headers)
			if !hasAuditEvent(recorder, tt.method, tt.wantAction, tt.wantHost) {
				t.Fatalf("missing audit event method=%s action=%s host=%q; events=%#v",
					tt.method, tt.wantAction, tt.wantHost, recorder.snapshot())
			}
		})
	}

	callBrowserServer(t, httpServer, supervisor.MethodBrowserScreenshot,
		supervisor.BrowserScreenshotParams{URL: "%zz", Path: "out.png"}, headers)
	callBrowserServer(t, httpServer, supervisor.MethodBrowserConnect,
		supervisor.BrowserConnectParams{Scope: "global", HostPort: "[::1]"}, headers)
	malformed := hasAuditEvent(recorder, supervisor.MethodBrowserScreenshot, "screenshot", "")
	bracketed := hasAuditEvent(recorder, supervisor.MethodBrowserConnect, "connect", "::1")
	if !malformed || !bracketed {
		t.Fatalf("malformed/bracketed audit host missing: malformed=%v bracketed=%v",
			malformed, bracketed)
	}
}

func TestRequestMetadataAndClientPathBranches(t *testing.T) {
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": newBrowserTestConnection()})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	cwd := t.TempDir()
	dirs := browser.StateDirs{Local: filepath.Join(cwd, "local"), Global: filepath.Join(cwd, "global")}
	valid := browserRequestMetadata(t, " "+cwd+" ", " "+dirs.Local+" ", " "+dirs.Global+" ")
	decodeBrowserResult[supervisor.BrowserStatusResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserStart,
		supervisor.BrowserStartParams{Scope: "local"}, valid,
	))
	decodeBrowserResult[supervisor.BrowserPageResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserOpen,
		supervisor.BrowserOpenParams{URL: "https://example.test/page"}, valid,
	))

	invalidHeaders := []map[string]string{
		{},
		browserRequestMetadata(t, "relative", dirs.Local, dirs.Global),
		browserRequestMetadata(t, cwd, dirs.Local, ""),
		browserRequestMetadata(t, cwd, "relative", dirs.Global),
	}
	for i, headers := range invalidHeaders {
		t.Run(fmt.Sprintf("headers/%d", i), func(t *testing.T) {
			reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart,
				supervisor.BrowserStartParams{Scope: "local"}, headers)
			if reply.Error == nil {
				t.Fatal("browser.start invalid headers error = nil, want error")
			}
		})
	}

	validPath := filepath.Join(cwd, "abs.bin")
	for _, path := range []string{validPath, "rel.bin"} {
		reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserDownload,
			supervisor.BrowserDownloadParams{Selector: "a", Path: path}, valid)
		if reply.Error != nil {
			t.Fatalf("browser.download(%q) error = %#v, want nil", path, reply.Error)
		}
	}
	for _, path := range []string{" ", "bad\x00path"} {
		reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserDownload,
			supervisor.BrowserDownloadParams{Selector: "a", Path: path}, valid)
		if reply.Error == nil {
			t.Fatalf("browser.download(%q) error = nil, want error", path)
		}
	}
}

func TestServerLifecycleAndHandlerValidationViaPublicServer(t *testing.T) {
	server := supervisor.NewServer(supervisor.ServerOptions{Token: testToken})
	if err := server.Close(); err != nil {
		t.Fatalf("Server.Close() error = %v", err)
	}
	report, err := server.ReapWithOptions(context.Background(), browser.ReapOptions{})
	if err != nil || len(report.Decisions) != 0 {
		t.Fatalf("ReapWithOptions(closed) = (%#v, %v), want empty nil", report, err)
	}

	closedHTTP := httptest.NewServer(server.Handler())
	t.Cleanup(closedHTTP.Close)
	cwd, dirs := browserTestStateDirs(t)
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	if reply := callBrowserServer(t, closedHTTP, supervisor.MethodBrowserStart,
		supervisor.BrowserStartParams{Scope: "local"}, headers); reply.Error == nil {
		t.Fatal("browser.start on closed server error = nil, want error")
	}

	_, managerHTTP := newBrowserTestServer(t, supervisor.ServerOptions{
		BrowserIsolation: browser.IsolationContainer,
		ManagerFactory: func(browser.ManagerOptions) *browser.ProfileManager {
			return nil
		},
	})
	if reply := callBrowserServer(t, managerHTTP, supervisor.MethodBrowserPrune,
		supervisor.BrowserMaintenanceParams{DryRun: true}, headers); reply.Error == nil {
		t.Fatal("browser.prune nil manager error = nil, want error")
	}
	invalidGlobal := browserRequestMetadata(t, cwd, dirs.Local, "")
	reply := callBrowserServer(t, managerHTTP, supervisor.MethodBrowserPrune,
		supervisor.BrowserMaintenanceParams{DryRun: true}, invalidGlobal)
	if reply.Error == nil {
		t.Fatal("browser.prune invalid global dir error = nil, want error")
	}

	_, serviceHTTP := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: func(browser.PersistentServiceOptions) *browser.PersistentService {
			return nil
		},
	})
	if reply := callBrowserServer(t, serviceHTTP, supervisor.MethodBrowserStart,
		supervisor.BrowserStartParams{Scope: "local"}, headers); reply.Error == nil {
		t.Fatal("browser.start nil service error = nil, want error")
	}

	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": newBrowserTestConnection()})
	_, validationHTTP := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	validation := []struct {
		name   string
		method string
		params any
		header map[string]string
	}{
		{"connect", supervisor.MethodBrowserConnect, supervisor.BrowserConnectParams{}, headers},
		{"open", supervisor.MethodBrowserOpen, supervisor.BrowserOpenParams{}, headers},
		{"download selector", supervisor.MethodBrowserDownload, supervisor.BrowserDownloadParams{Selector: " "}, headers},
		{
			"download path",
			supervisor.MethodBrowserDownload,
			supervisor.BrowserDownloadParams{Selector: "a", Path: "out"},
			nil,
		},
		{"pdf path", supervisor.MethodBrowserPDF, supervisor.BrowserPDFParams{Path: "out"}, nil},
		{"prune", supervisor.MethodBrowserPrune, supervisor.BrowserMaintenanceParams{}, nil},
		{"reap", supervisor.MethodBrowserReap, supervisor.BrowserMaintenanceParams{}, nil},
	}
	for _, tt := range validation {
		t.Run(tt.name, func(t *testing.T) {
			reply := callBrowserServer(t, validationHTTP, tt.method, tt.params, tt.header)
			if reply.Error == nil {
				t.Fatal("handler validation error = nil, want error")
			}
		})
	}
}

func TestBrowserReapRequiresAllAtDaemon(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	writeBrowserMaintenanceState(t, dirs, map[string]any{
		"debug_url":   "ws://dead",
		"chrome_pid":  0,
		"owned":       true,
		"instance_id": "dead-instance",
	})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(
			&browserTestLauncher{},
			newBrowserTestConnector(nil),
			nil,
		),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)
	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserReap,
		supervisor.BrowserMaintenanceParams{}, headers)
	if reply.Error == nil || reply.Error.Code != supervisor.CodeProtocolError {
		t.Fatalf("browser.reap(all=false) error = %#v, want code %q",
			reply.Error, supervisor.CodeProtocolError)
	}
	message := strings.ToLower(reply.Error.Message)
	if !strings.Contains(message, "all") || !strings.Contains(message, "prune") {
		t.Fatalf("browser.reap(all=false) message = %q, want all and prune", reply.Error.Message)
	}
	stateDir := hostProfileStateDir(t, dirs, "default", browser.DefaultEngine)
	if _, err := os.Stat(filepath.Join(stateDir, "state.json")); err != nil {
		t.Fatalf("state after rejected reap error = %v, want untouched state", err)
	}
	health := decodeBrowserResult[supervisor.Health](t, callBrowserServer(
		t, httpServer, supervisor.MethodHealth, nil, nil,
	))
	if health.Metrics.Reaps != 0 {
		t.Fatalf("health.Metrics.Reaps = %d, want 0 after rejected reap", health.Metrics.Reaps)
	}
}

func TestClientValidationAndCanceledCalls(t *testing.T) {
	client := supervisor.NewClient(supervisor.ClientOptions{WorkingDir: "bad\npath"})
	if _, err := client.Prune(context.Background(), browser.MaintenanceOptions{}); err == nil {
		t.Fatal("Prune(invalid working dir) error = nil, want error")
	}
	client = supervisor.NewClient(supervisor.ClientOptions{
		WorkingDir: t.TempDir(),
		StateDirs:  browser.StateDirs{Local: "bad\x00path"},
	})
	if _, err := client.ReapAll(context.Background(), browser.ReapOptions{All: true}); err == nil {
		t.Fatal("ReapAll(NUL local state dir) error = nil, want error")
	}
	client = supervisor.NewClient(supervisor.ClientOptions{
		WorkingDir: t.TempDir(),
		StateDirs:  browser.StateDirs{Global: "bad\npath"},
	})
	if _, err := client.Prune(context.Background(), browser.MaintenanceOptions{}); err == nil {
		t.Fatal("Prune(newline global state dir) error = nil, want error")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client = supervisor.NewClient(supervisor.ClientOptions{WorkingDir: t.TempDir()})
	if _, err := client.Prune(ctx, browser.MaintenanceOptions{}); err == nil {
		t.Fatal("Prune(canceled) error = nil, want error")
	}
	if _, err := client.ReapAll(ctx, browser.ReapOptions{All: true}); err == nil {
		t.Fatal("ReapAll(canceled) error = nil, want error")
	}
}

func TestDaemonLogAndSetupErrors(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write log blocker: %v", err)
	}
	if _, err := supervisor.OpenLogFile(filepath.Join(blocker, "daemon.log"), 1024); err == nil {
		t.Fatal("OpenLogFile(parent file) error = nil, want error")
	}
	if _, err := supervisor.OpenLogFile(filepath.Join(dir, "daemon.log"), 1024); err != nil {
		t.Fatalf("OpenLogFile(valid) error = %v, want nil", err)
	}

	socketDir := shortRuntimeDir(t)
	socketPath := supervisor.SocketPath(socketDir)
	if err := os.MkdirAll(socketPath, 0o700); err != nil {
		t.Fatalf("create socket path directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(socketPath, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write socket path member: %v", err)
	}
	logPath := filepath.Join(t.TempDir(), "log", "daemon.log")
	if err := supervisor.Run(context.Background(), supervisor.RunOptions{
		RuntimeDir: socketDir,
		LogPath:    logPath,
	}); err == nil {
		t.Fatal("Run(socket path directory) error = nil, want error")
	}

	writeErrDir := shortRuntimeDir(t)
	runtimePath := supervisor.RuntimePath(writeErrDir)
	if err := os.Mkdir(runtimePath, 0o700); err != nil {
		t.Fatalf("create runtime target directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(runtimePath, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write runtime target member: %v", err)
	}
	if err := supervisor.Run(context.Background(), supervisor.RunOptions{
		RuntimeDir: writeErrDir,
	}); err == nil {
		t.Fatal("Run(runtime target directory) error = nil, want error")
	}
}

func TestDaemonShutdownCanceled(t *testing.T) {
	shutdownDir := t.TempDir()
	address := filepath.Join(shutdownDir, "missing.sock")
	runtimeJSON := fmt.Sprintf(
		`{"network":"unix","address":%q,"token":"token","pid":%d}`,
		address,
		os.Getpid(),
	)
	if err := os.WriteFile(supervisor.RuntimePath(shutdownDir), []byte(runtimeJSON), 0o600); err != nil {
		t.Fatalf("write runtime fixture: %v", err)
	}
	client := supervisor.NewClient(supervisor.ClientOptions{RuntimeDir: shutdownDir})
	shutdownCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.Shutdown(shutdownCtx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Shutdown(canceled) error = %v, want context.Canceled", err)
	}
}

func launchLazyContainerDaemon(
	t *testing.T,
	runtimeDir string,
	selectOCI func(context.Context, oci.Config) (oci.Runtime, oci.Info, error),
) {
	t.Helper()
	daemon, err := launchDaemonWithOptions(runtimeDir, testVersion, supervisor.RunOptions{
		BrowserIsolation: string(browser.IsolationContainer),
		OCISelect:        selectOCI,
	})
	if err != nil {
		t.Fatalf("launch daemon error = %v", err)
	}
	t.Cleanup(func() { _ = daemon.stop() })
}

func TestDaemonLazyRuntimeCachesSuccess(t *testing.T) {
	selectCalls := 0
	runtimeDir := shortRuntimeDir(t)
	launchLazyContainerDaemon(t, runtimeDir, func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
		selectCalls++
		return &profileTestRuntime{}, oci.Info{}, nil
	})
	health := readDaemonHealthReadiness(t, runtimeDir)
	if health.Browser == nil || health.Browser.Ready == nil || !*health.Browser.Ready {
		t.Fatalf("health browser ready = %#v, want true", health.Browser)
	}
	health = readDaemonHealthReadiness(t, runtimeDir)
	if health.Browser == nil || health.Browser.Ready == nil ||
		!*health.Browser.Ready || selectCalls != 1 {
		t.Fatalf("health browser ready = %#v, selectCalls=%d, want true/1",
			health.Browser, selectCalls)
	}
}

func TestDaemonLazyRuntimeRetriesContextError(t *testing.T) {
	selectCalls := 0
	runtimeDir := shortRuntimeDir(t)
	launchLazyContainerDaemon(t, runtimeDir, func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
		selectCalls++
		if selectCalls == 1 {
			return nil, oci.Info{}, context.Canceled
		}
		return &profileTestRuntime{}, oci.Info{}, nil
	})
	health := readDaemonHealthReadiness(t, runtimeDir)
	if health.Browser == nil || health.Browser.Ready == nil || *health.Browser.Ready {
		t.Fatalf("health first browser ready = %#v, want false", health.Browser)
	}
	health = readDaemonHealthReadiness(t, runtimeDir)
	if health.Browser == nil || health.Browser.Ready == nil ||
		!*health.Browser.Ready || selectCalls != 2 {
		t.Fatalf("health second browser ready = %#v, selectCalls=%d, want true/2",
			health.Browser, selectCalls)
	}
}

func TestDaemonLazyRuntimeCachesNonContextError(t *testing.T) {
	selectCalls := 0
	runtimeDir := shortRuntimeDir(t)
	launchLazyContainerDaemon(t, runtimeDir, func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
		selectCalls++
		return nil, oci.Info{}, errors.New("oci unavailable")
	})
	for range 2 {
		health := readDaemonHealthReadiness(t, runtimeDir)
		if health.Browser == nil || health.Browser.Ready == nil || *health.Browser.Ready {
			t.Fatalf("health browser ready = %#v, want false", health.Browser)
		}
	}
	if selectCalls != 1 {
		t.Fatalf("selectCalls = %d, want 1 cached failure", selectCalls)
	}
}

func TestDaemonLazyRuntimeForwardingViaReap(t *testing.T) {
	runtimeDir := shortRuntimeDir(t)
	fake := &profileTestRuntime{listStates: []oci.ContainerState{{
		ID: "orphan-browser", Running: false,
		Labels: map[string]string{
			"skixx.managed": "true", "skixx.role": "browser", "skixx.scope": "local",
			"skixx.profile": "research", "skixx.isolation": "container",
		},
	}}}
	daemon, err := launchDaemonWithOptions(runtimeDir, testVersion, supervisor.RunOptions{
		BrowserIsolation: string(browser.IsolationContainer),
		BrowserImage:     "skixx/browser:test",
		OCISelect: func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
			return fake, oci.Info{Backend: oci.BackendDocker}, nil
		},
	})
	if err != nil {
		t.Fatalf("launch daemon error = %v", err)
	}
	t.Cleanup(func() { _ = daemon.stop() })

	client := supervisor.NewClient(supervisor.ClientOptions{
		RuntimeDir: runtimeDir,
		Version:    testVersion,
		WorkingDir: t.TempDir(),
		StateDirs: browser.StateDirs{
			Local:  filepath.Join(t.TempDir(), "local"),
			Global: filepath.Join(t.TempDir(), "global"),
		},
	})
	t.Cleanup(func() { _ = client.Close() })
	if _, err := client.ReapAll(context.Background(), browser.ReapOptions{All: true}); err != nil {
		t.Fatalf("ReapAll() error = %v", err)
	}
	if len(fake.removed) == 0 {
		t.Fatalf("forwarded ListContainers/RemoveContainer calls = %#v, want orphan removed", fake.removed)
	}
}

type countingRuntime struct {
	ensureNetwork    int
	listContainers   int
	createContainer  int
	startContainer   int
	inspectContainer int
	stopContainer    int
	removeContainer  int
	info             int
	removeNetwork    int
}

func (runtime *countingRuntime) Info(context.Context) (oci.Info, error) {
	runtime.info++
	return oci.Info{Backend: oci.BackendDocker}, nil
}

func (runtime *countingRuntime) EnsureNetwork(context.Context, oci.NetworkSpec) (oci.Network, error) {
	runtime.ensureNetwork++
	return oci.Network{ID: "network"}, nil
}

func (runtime *countingRuntime) RemoveNetwork(context.Context, string) error {
	runtime.removeNetwork++
	return nil
}

func (runtime *countingRuntime) ListContainers(context.Context, oci.LabelSelector) ([]oci.ContainerState, error) {
	runtime.listContainers++
	return nil, nil
}

func (runtime *countingRuntime) CreateContainer(context.Context, oci.ContainerSpec) (oci.Container, error) {
	runtime.createContainer++
	return oci.Container{ID: "container", Name: "container"}, nil
}

func (runtime *countingRuntime) StartContainer(context.Context, string) error {
	runtime.startContainer++
	return nil
}

func (runtime *countingRuntime) InspectContainer(context.Context, string) (oci.ContainerState, error) {
	runtime.inspectContainer++
	return oci.ContainerState{ID: "container", Running: true}, nil
}

func (runtime *countingRuntime) StopContainer(context.Context, string, time.Duration) error {
	runtime.stopContainer++
	return nil
}

func (runtime *countingRuntime) RemoveContainer(context.Context, string) error {
	runtime.removeContainer++
	return nil
}

func TestDaemonLazyRuntimeForwardsContainerBrowserStartCalls(t *testing.T) {
	runtimeDir := shortRuntimeDir(t)
	fake := &countingRuntime{}
	daemon, err := launchDaemonWithOptions(runtimeDir, testVersion, supervisor.RunOptions{
		BrowserIsolation: string(browser.IsolationContainer),
		BrowserImage:     "skixx/browser:test",
		OCISelect: func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
			return fake, oci.Info{Backend: oci.BackendDocker}, nil
		},
	})
	if err != nil {
		t.Fatalf("launch daemon error = %v", err)
	}
	t.Cleanup(func() { _ = daemon.stop() })

	client := supervisor.NewClient(supervisor.ClientOptions{
		RuntimeDir: runtimeDir,
		Version:    testVersion,
		WorkingDir: t.TempDir(),
		StateDirs: browser.StateDirs{
			Local:  filepath.Join(t.TempDir(), "local"),
			Global: filepath.Join(t.TempDir(), "global"),
		},
	})
	t.Cleanup(func() { _ = client.Close() })
	_, startErr := client.Start(context.Background(), browser.StartRequest{Scope: "local"})
	if startErr == nil {
		t.Fatal("Start() error = nil, want container launch failure")
	}
	if fake.ensureNetwork == 0 || fake.listContainers == 0 || fake.createContainer == 0 ||
		fake.startContainer == 0 || fake.inspectContainer == 0 || fake.stopContainer == 0 ||
		fake.removeContainer == 0 {
		t.Fatalf("forwarded lazy runtime calls = %#v, want container launch calls", fake)
	}
	if _, err := client.ReapAll(context.Background(), browser.ReapOptions{All: true}); err != nil {
		t.Fatalf("ReapAll() error = %v", err)
	}
}
