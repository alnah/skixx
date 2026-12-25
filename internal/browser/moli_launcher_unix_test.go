//go:build !windows

package browser_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
)

func TestMoliLauncherUsesServeFlagsAndMapsStartupFailure(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	script := filepath.Join(t.TempDir(), "fake-moli.sh")
	content := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$MOLI_ARGS_FILE\"\nexit 12\n"
	//nolint:gosec // Test fixture executable.
	if writeErr := os.WriteFile(script, []byte(content), 0o700); writeErr != nil {
		t.Fatalf("write fake moli: %v", writeErr)
	}
	t.Setenv("MOLI_ARGS_FILE", argsFile)
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineMoli)
	if err != nil {
		t.Fatalf("Factory(moli) error = %v", err)
	}
	launcher, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation: browser.IsolationHost,
	})
	if err != nil {
		t.Fatalf("NewPersistentLauncher() error = %v", err)
	}
	dataDir := t.TempDir()
	_, launchErr := launcher.LaunchBrowser(context.Background(), browser.LaunchRequest{
		Engine:     browser.EngineMoli,
		BrowserBin: script,
		DataDir:    dataDir,
	})
	if !errors.Is(launchErr, browser.ErrEngineUnavailable) {
		t.Fatalf("LaunchBrowser(failing process) error = %v, want ErrEngineUnavailable", launchErr)
	}
	raw, readErr := os.ReadFile(argsFile) //nolint:gosec // Test path is under t.TempDir.
	if readErr != nil {
		t.Fatalf("read recorded args: %v", readErr)
	}
	args := strings.Fields(string(raw))
	wants := []string{
		"serve", "--host", "127.0.0.1", "--port", "--lazy", "--resource", "--profile-dir", dataDir,
	}
	for _, want := range wants {
		if !slices.Contains(args, want) {
			t.Fatalf("moli args = %#v, missing %q", args, want)
		}
	}
}

func TestMoliLauncherStartsServeAndReturnsDebugURLAndPID(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	script := filepath.Join(t.TempDir(), "fake-moli.sh")
	binary, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error = %v", err)
	}
	content := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$MOLI_ARGS_FILE\"\n" +
		"exec \"$MOLI_TEST_BINARY\" -test.run=^TestMoliLauncherHelperProcess$ -- \"$@\"\n"
	//nolint:gosec // Test fixture executable.
	if writeErr := os.WriteFile(script, []byte(content), 0o700); writeErr != nil {
		t.Fatalf("write fake moli: %v", writeErr)
	}
	t.Setenv("MOLI_ARGS_FILE", argsFile)
	t.Setenv("MOLI_TEST_BINARY", binary)
	t.Setenv("MOLI_HELPER", "1")
	factory, err := browser.NewEngineRegistry().Factory(browser.EngineMoli)
	if err != nil {
		t.Fatalf("Factory(moli) error = %v", err)
	}
	launcher, err := factory.NewPersistentLauncher(context.Background(), browser.EngineLaunchOptions{
		Isolation: browser.IsolationHost,
	})
	if err != nil {
		t.Fatalf("NewPersistentLauncher() error = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := launcher.LaunchBrowser(ctx, browser.LaunchRequest{
		Engine:     browser.EngineMoli,
		BrowserBin: script,
		DataDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatalf("LaunchBrowser() error = %v", err)
	}
	t.Cleanup(func() { _ = browser.DefaultTerminateProcess(result.BrowserPID) })
	if result.BrowserPID <= 0 {
		t.Fatalf("BrowserPID = %d, want positive", result.BrowserPID)
	}
	if !strings.HasPrefix(result.DebugURL, "ws://127.0.0.1:") ||
		!strings.Contains(result.DebugURL, "/devtools/browser/") {
		t.Fatalf("DebugURL = %q", result.DebugURL)
	}
}

func TestMoliLauncherHelperProcess(t *testing.T) {
	if os.Getenv("MOLI_HELPER") != "1" {
		return
	}
	port := ""
	for index, arg := range os.Args {
		if arg == "--port" && index+1 < len(os.Args) {
			port = os.Args[index+1]
		}
	}
	if port == "" {
		os.Exit(2)
	}
	listener, listenErr := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:"+port)
	if listenErr != nil {
		os.Exit(3)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		//nolint:gosec // Test helper echoes its own loopback port into JSON.
		_, _ = w.Write([]byte(`{"webSocketDebuggerUrl":"ws://127.0.0.1:` + port + `/devtools/browser/test"}`))
	})
	server := &http.Server{Handler: handler, ReadHeaderTimeout: time.Second}
	_ = server.Serve(listener)
	os.Exit(0)
}
