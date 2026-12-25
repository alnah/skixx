//go:build !windows

package browser_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
)

func writeObscuraWorkerScript(t *testing.T) (string, string) {
	t.Helper()
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	script := filepath.Join(t.TempDir(), "fake-obscura-worker.sh")
	binary, binaryErr := os.Executable()
	if binaryErr != nil {
		t.Fatalf("os.Executable() error = %v", binaryErr)
	}
	content := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$OBSCURA_ARGS_FILE\"\n" +
		"exec \"$OBSCURA_TEST_BINARY\" -test.run=^TestObscuraWorkerHelperProcess$ -- \"$@\"\n"
	//nolint:gosec // Test fixture executable.
	if writeErr := os.WriteFile(script, []byte(content), 0o700); writeErr != nil {
		t.Fatalf("write fake Obscura worker: %v", writeErr)
	}
	t.Setenv("OBSCURA_ARGS_FILE", argsFile)
	t.Setenv("OBSCURA_TEST_BINARY", binary)
	t.Setenv("OBSCURA_WORKER_HELPER", "1")
	return script, argsFile
}

//nolint:gocyclo // Helper process keeps ready-file fixture modes explicit.
func TestObscuraWorkerHelperProcess(t *testing.T) {
	if os.Getenv("OBSCURA_WORKER_HELPER") != "1" {
		return
	}
	port := argValue(os.Args, "--port")
	readyFile := argValue(os.Args, "--ready-file")
	if port == "" || readyFile == "" {
		os.Exit(2)
	}
	if os.Getenv("OBSCURA_READY_MODE") == "stall" {
		time.Sleep(time.Hour)
	}
	serverURL := startFakeMoliServer(t).url
	if mode := os.Getenv("OBSCURA_SERVER_MODE"); mode != "" {
		serverURL = startObscuraRawServer(t, mode)
	}
	parsed, parseErr := url.Parse(serverURL)
	if parseErr != nil || parsed == nil {
		os.Exit(3)
	}
	readyPID := os.Getpid()
	if os.Getenv("OBSCURA_WRONG_PID") == "1" || os.Getenv("OBSCURA_READY_MODE") == "wrong_pid" {
		readyPID++
	}
	readyPort, portErr := strconv.Atoi(parsed.Port())
	if portErr != nil {
		os.Exit(6)
	}
	readyHost := parsed.Hostname()
	switch os.Getenv("OBSCURA_READY_MODE") {
	case "bad_host":
		readyHost = "192.0.2.1"
	case "bad_port":
		readyPort = 0
	case "localhost_host":
		readyHost = "localhost"
	case "bad_json":
		//nolint:gosec // Test helper writes its ready file to a test path.
		if writeErr := os.WriteFile(readyFile, []byte("{"), 0o600); writeErr != nil {
			os.Exit(5)
		}
		select {}
	case "large":
		//nolint:gosec // Test helper writes its ready file to a test path.
		if writeErr := os.WriteFile(readyFile, []byte(strings.Repeat("x", 70000)), 0o600); writeErr != nil {
			os.Exit(5)
		}
		select {}
	}
	record, marshalErr := json.Marshal(map[string]any{
		"pid":            readyPID,
		"host":           readyHost,
		"port":           readyPort,
		"websocket_path": "/devtools/browser",
	})
	if marshalErr != nil {
		os.Exit(4)
	}
	//nolint:gosec // Test helper writes its ready file to a test path.
	if writeErr := os.WriteFile(readyFile, record, 0o600); writeErr != nil {
		os.Exit(5)
	}
	select {}
}

func argValue(args []string, name string) string {
	for index, arg := range args {
		if arg == name && index+1 < len(args) {
			return args[index+1]
		}
	}
	return ""
}

func writeFailingObscuraScript(t *testing.T) (string, string) {
	t.Helper()
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	script := filepath.Join(t.TempDir(), "fake-obscura-fail.sh")
	content := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$OBSCURA_ARGS_FILE\"\nexit 12\n"
	//nolint:gosec // Test fixture executable.
	if writeErr := os.WriteFile(script, []byte(content), 0o700); writeErr != nil {
		t.Fatalf("write failing Obscura worker: %v", writeErr)
	}
	t.Setenv("OBSCURA_ARGS_FILE", argsFile)
	return script, argsFile
}

//nolint:gocyclo // Test keeps launch, policy, and stateless capture invariants together.
func TestObscuraHostWorkerUsesStealthStorageReadyFileAndStatelessOperations(t *testing.T) {
	script, argsFile := writeObscuraWorkerScript(t)
	metadataServer := newMoliMetadataTestServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool := browser.NewPool(
		1,
		browser.WithEngine(browser.EngineObscura),
		browser.WithBrowserBin(script),
		browser.WithEgressPolicy(egress.TestPolicy()),
		browser.WithRequestPolicy(browser.InteractiveRequestPolicy()),
	)
	t.Cleanup(func() { _ = pool.Close() })
	worker, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	page, pageErr := worker.OpenPage(ctx, browser.PageRequest{URL: metadataServer.URL + "/page"})
	if pageErr != nil {
		t.Fatalf("OpenPage() error = %v", pageErr)
	}
	if page.Status != 201 && page.Status != 0 || !strings.Contains(page.HTML, "Moli Test") {
		t.Fatalf("OpenPage() = %#v, want fake CDP rendered page", page)
	}
	image, imageErr := worker.CaptureScreenshot(ctx, browser.ScreenshotRequest{
		URL: metadataServer.URL + "/page",
	})
	if imageErr != nil || string(image) != "PNG-DATA" {
		t.Fatalf("CaptureScreenshot() = (%q, %v), want PNG-DATA", image, imageErr)
	}
	pdfWorker, ok := worker.(interface {
		CapturePDF(context.Context, browser.PDFRequest) ([]byte, error)
	})
	if !ok {
		t.Fatal("Obscura worker does not implement PDF capture")
	}
	pdf, pdfErr := pdfWorker.CapturePDF(ctx, browser.PDFRequest{URL: metadataServer.URL + "/page"})
	if pdfErr != nil || !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) {
		t.Fatalf("CapturePDF() = (%q, %v), want PDF bytes", pdf, pdfErr)
	}

	rawArgs, readErr := os.ReadFile(argsFile) //nolint:gosec // Test path is under t.TempDir.
	if readErr != nil {
		t.Fatalf("read recorded args: %v", readErr)
	}
	args := strings.Fields(string(rawArgs))
	for _, want := range []string{
		"serve", "--host", "127.0.0.1", "--port", "--stealth",
		"--storage-dir", "--ready-file", "--allow-private-network",
	} {
		if !slices.Contains(args, want) {
			t.Fatalf("obscura args = %#v, missing %q", args, want)
		}
	}
	readyFile := argValue(args, "--ready-file")
	if readyFile == "" {
		t.Fatal("obscura args missing ready file path")
	}
	data, readyErr := os.ReadFile(readyFile) //nolint:gosec // Test path is under the worker temp profile.
	if readyErr != nil {
		t.Fatalf("read ready file: %v", readyErr)
	}
	var record struct {
		PID  int    `json:"pid"`
		Host string `json:"host"`
		Port int    `json:"port"`
	}
	if err := json.Unmarshal(data, &record); err != nil || record.PID <= 0 || record.Host != "127.0.0.1" {
		t.Fatalf("ready file = %s, %v; want positive pid on loopback", data, err)
	}
}

func TestObscuraHostLauncherOmitsPrivateNetworkOptInByDefault(t *testing.T) {
	script, argsFile := writeFailingObscuraScript(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pool := browser.NewPool(
		1,
		browser.WithEngine(browser.EngineObscura),
		browser.WithBrowserBin(script),
		browser.WithRequestPolicy(browser.InteractiveRequestPolicy()),
	)
	t.Cleanup(func() { _ = pool.Close() })
	if _, err := pool.Acquire(ctx); !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("Acquire(failing Obscura) error = %v, want ErrEngineUnavailable", err)
	}
	rawArgs, readErr := os.ReadFile(argsFile) //nolint:gosec // Test path is under t.TempDir.
	if readErr != nil {
		t.Fatalf("read recorded args: %v", readErr)
	}
	args := strings.Fields(string(rawArgs))
	for _, want := range []string{"serve", "--host", "127.0.0.1", "--stealth", "--storage-dir", "--ready-file"} {
		if !slices.Contains(args, want) {
			t.Fatalf("obscura args = %#v, missing %q", args, want)
		}
	}
	if slices.Contains(args, "--allow-private-network") {
		t.Fatalf("default obscura args = %#v, want no --allow-private-network", args)
	}
}

func TestObscuraLauncherRejectsReadyFilePIDMismatch(t *testing.T) {
	script, _ := writeObscuraWorkerScript(t)
	t.Setenv("OBSCURA_WRONG_PID", "1")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pool := browser.NewPool(
		1,
		browser.WithEngine(browser.EngineObscura),
		browser.WithBrowserBin(script),
		browser.WithEgressPolicy(egress.TestPolicy()),
		browser.WithRequestPolicy(browser.InteractiveRequestPolicy()),
	)
	t.Cleanup(func() { _ = pool.Close() })
	_, err := pool.Acquire(ctx)
	if !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("Acquire(pid mismatch) error = %v, want ErrEngineUnavailable", err)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "pid") {
		t.Fatalf("Acquire(pid mismatch) error = %v, want pid context", err)
	}
}
