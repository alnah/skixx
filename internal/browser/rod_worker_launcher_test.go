package browser

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-rod/rod/lib/launcher/flags"
)

func TestNewRodChromeLauncherUsesLeakless(t *testing.T) {
	t.Setenv("ROD_NO_SANDBOX", "")

	config := defaultPoolConfig()
	config.noSandbox = true
	chromeLauncher := newRodChromeLauncher(context.Background(), config, "/fake/chrome")

	if !chromeLauncher.Has(flags.Leakless) {
		t.Fatal("Leakless flag is not set, want Chrome owned by the daemon guard")
	}
	if !chromeLauncher.Has(flags.Headless) {
		t.Fatal("Headless flag is not set, want default headless worker")
	}
	if !chromeLauncher.Has(flags.NoSandbox) {
		t.Fatal("NoSandbox flag is not set, want configured no-sandbox")
	}
	if got := chromeLauncher.Get(flags.Bin); got != "/fake/chrome" {
		t.Fatalf("Bin = %q, want /fake/chrome", got)
	}
}

func TestMoliFetchDebugURLValidationPaths(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{name: "status", status: http.StatusServiceUnavailable, body: "{}"},
		{name: "invalid json", status: http.StatusOK, body: "{"},
		{name: "missing url", status: http.StatusOK, body: "{}"},
		{name: "bad scheme", status: http.StatusOK, body: `{"webSocketDebuggerUrl":"http://localhost"}`},
		{name: "oversized", status: http.StatusOK, body: string(make([]byte, maxDebuggerVersionBytes+1))},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(testCase.status)
				_, _ = w.Write([]byte(testCase.body))
			}))
			defer server.Close()
			endpoint := server.URL + "/json/version"
			if _, err := fetchMoliDebugURL(context.Background(), server.Client(), endpoint); err == nil {
				t.Fatalf("fetchMoliDebugURL(%s) error = nil, want error", testCase.name)
			}
		})
	}
	if _, err := fetchMoliDebugURL(context.Background(), http.DefaultClient, "http://[::1"); err == nil {
		t.Fatal("fetchMoliDebugURL(bad endpoint) error = nil, want error")
	}
}

func TestMoliBinaryResolutionValidation(t *testing.T) {
	temp := t.TempDir()
	script := filepath.Join(temp, "moli")
	//nolint:gosec // Test fixture executable.
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatalf("write fake moli: %v", err)
	}
	t.Setenv("SKIXX_BROWSER_BIN", "")
	t.Setenv("PATH", temp)
	resolved, err := resolveMoliBinary("")
	if err != nil || resolved != script {
		t.Fatalf("resolveMoliBinary(PATH) = (%q, %v), want %q", resolved, err, script)
	}
	resolved, err = resolveMoliBinary("moli")
	if err != nil || resolved != script {
		t.Fatalf("resolveMoliBinary(bare) = (%q, %v), want %q", resolved, err, script)
	}
	t.Setenv("SKIXX_BROWSER_BIN", script)
	if got, envErr := resolveMoliBinary(""); envErr != nil || got != script {
		t.Fatalf("resolveMoliBinary(SKIXX_BROWSER_BIN) = (%q, %v)", got, envErr)
	}
	t.Setenv("SKIXX_BROWSER_BIN", "")
	t.Setenv("PATH", "")
	if _, pathErr := resolveMoliBinary(""); !errors.Is(pathErr, ErrEngineNotInstalled) {
		t.Fatalf("resolveMoliBinary(missing PATH) error = %v", pathErr)
	}
	if _, pathErr := resolveMoliBinary(filepath.Join(temp, "missing")); !errors.Is(pathErr, ErrEngineNotInstalled) {
		t.Fatalf("resolveMoliBinary(missing path) error = %v", pathErr)
	}
	if _, pathErr := resolveMoliBinary(temp); !errors.Is(pathErr, ErrEngineNotInstalled) {
		t.Fatalf("resolveMoliBinary(directory) error = %v", pathErr)
	}
}

func TestMoliLauncherValidationPaths(t *testing.T) {
	temp := t.TempDir()
	script := filepath.Join(temp, "moli")
	//nolint:gosec // Test fixture executable.
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatalf("write fake moli: %v", err)
	}
	launcher := moliLauncher{}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := launcher.LaunchBrowser(canceled, LaunchRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("LaunchBrowser(canceled) error = %v", err)
	}
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{BrowserBin: script}); err == nil {
		t.Fatal("LaunchBrowser(empty data dir) error = nil")
	}
	blocker := filepath.Join(temp, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		BrowserBin: script, DataDir: filepath.Join(blocker, "profile"),
	}); err == nil {
		t.Fatal("LaunchBrowser(unwritable data dir) error = nil")
	}
	nonExecutable := filepath.Join(temp, "plain")
	if err := os.WriteFile(nonExecutable, []byte("not executable"), 0o600); err != nil {
		t.Fatalf("write non executable: %v", err)
	}
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		BrowserBin: nonExecutable, DataDir: t.TempDir(),
	}); !errors.Is(err, ErrEngineUnavailable) {
		t.Fatalf("LaunchBrowser(non-executable) error = %v", err)
	}
	if _, err := reserveMoliPort(canceled); err == nil {
		t.Fatal("reserveMoliPort(canceled) error = nil")
	}
	if err := moliExitBeforeReadyError(nil); err == nil {
		t.Fatal("moliExitBeforeReadyError(nil) error = nil")
	}
	readyCh := make(chan error, 1)
	readyCh <- nil
	if _, err := waitForMoliReady(context.Background(), 1, readyCh); !errors.Is(err, ErrEngineUnavailable) {
		t.Fatalf("waitForMoliReady(exited) error = %v", err)
	}
	if _, err := waitForMoliReady(canceled, 1, make(chan error, 1)); !errors.Is(err, context.Canceled) {
		t.Fatalf("waitForMoliReady(canceled) error = %v", err)
	}
}

func TestMoliFactoryAndConnectionNilAndErrorPaths(t *testing.T) {
	factory, err := NewEngineRegistry().Factory(EngineMoli)
	if err != nil {
		t.Fatalf("Factory(moli) error = %v", err)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := factory.NewStatelessConnection(
		canceled, EngineConnectionOptions{Engine: EngineMoli},
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("NewStatelessConnection(canceled) error = %v, want context.Canceled", err)
	}
	if _, err := factory.NewPersistentLauncher(canceled, EngineLaunchOptions{
		Isolation: IsolationContainer,
	}); !errors.Is(err, context.Canceled) {
		t.Fatalf("NewPersistentLauncher(canceled) error = %v, want context.Canceled", err)
	}
	if _, err := factory.NewPersistentConnector(EngineConnectOptions{
		Engine: EngineObscura,
	}); !errors.Is(err, ErrEngineUnavailable) {
		t.Fatalf("NewPersistentConnector(obscura) error = %v, want ErrEngineUnavailable", err)
	}
	if _, err := factory.NewStatelessConnection(context.Background(), EngineConnectionOptions{
		Engine: EngineMoli, BrowserBin: filepath.Join(t.TempDir(), "missing"),
	}); !errors.Is(err, ErrEngineNotInstalled) {
		t.Fatalf("NewStatelessConnection(missing) error = %v, want ErrEngineNotInstalled", err)
	}
	var stateless *moliStatelessConnection
	if err := stateless.Close(context.Background()); err != nil {
		t.Fatalf("moliStatelessConnection.Close(nil) error = %v", err)
	}
	var connection *moliConnection
	if err := connection.Ping(context.Background()); err == nil {
		t.Fatal("moliConnection.Ping(nil) error = nil")
	}
	if err := connection.Close(context.Background()); err != nil {
		t.Fatalf("moliConnection.Close(nil) error = %v", err)
	}
	if err := connection.Disconnect(context.Background()); err != nil {
		t.Fatalf("moliConnection.Disconnect(nil) error = %v", err)
	}
	connection.SetDownloadDir("a", "b")
	if _, err := newMoliWorker(canceled, defaultPoolConfig()); !errors.Is(err, context.Canceled) {
		t.Fatalf("newMoliWorker(canceled) error = %v, want context.Canceled", err)
	}
	var worker *moliWorker
	if err := worker.Close(); err != nil {
		t.Fatalf("moliWorker.Close(nil) error = %v", err)
	}
}
