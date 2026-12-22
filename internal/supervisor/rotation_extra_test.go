package supervisor

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func TestRotatingWriterErrorAndReopenBranches(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if _, err := openLogPath(filepath.Join(blocker, "daemon.log")); err == nil {
		t.Fatal("openLogPath(parent file) error = nil, want error")
	}

	logPath := filepath.Join(dir, "daemon.log")
	if err := os.WriteFile(logPath, []byte("log"), 0o600); err != nil {
		t.Fatalf("write log fixture: %v", err)
	}
	if runtime.GOOS != "windows" {
		readOnly := filepath.Join(dir, "readonly.log")
		if err := os.WriteFile(readOnly, []byte("log"), 0o400); err != nil {
			t.Fatalf("write read-only log: %v", err)
		}
		if _, err := openLogPath(readOnly); err == nil {
			t.Fatal("openLogPath(read-only file) error = nil, want error")
		}
	}

	closed, err := os.Open(logPath) //nolint:gosec // Test reads a temporary log fixture.
	if err != nil {
		t.Fatalf("open log fixture: %v", err)
	}
	if closeErr := closed.Close(); closeErr != nil {
		t.Fatalf("close log fixture: %v", closeErr)
	}
	writer := &rotatingWriter{file: closed, path: logPath, maxBytes: 1, size: 1}
	if _, writeErr := writer.Write([]byte("more")); writeErr == nil {
		t.Fatal("Write(closed file rotation) error = nil, want error")
	}

	reopen, err := os.Open(logPath) //nolint:gosec // Test reads a temporary log fixture.
	if err != nil {
		t.Fatalf("reopen fixture: %v", err)
	}
	writer = &rotatingWriter{file: reopen, path: logPath}
	if err := writer.reopenLocked(); err != nil {
		t.Fatalf("reopenLocked() error = %v, want nil", err)
	}
	_ = writer.Close()

	writer = &rotatingWriter{path: filepath.Join(blocker, "child.log")}
	if err := writer.openLocked(); err == nil {
		t.Fatal("openLocked(parent file) error = nil, want error")
	}
}

type failingListener struct{}

func (failingListener) Accept() (net.Conn, error) { return nil, errors.New("accept failed") }
func (failingListener) Close() error              { return errors.New("close failed") }
func (failingListener) Addr() net.Addr            { return nil }

func TestDaemonCloseResourcesAndClientWaitBranches(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "daemon.log")
	if err := os.WriteFile(logPath, []byte("log"), 0o600); err != nil {
		t.Fatalf("write log fixture: %v", err)
	}
	closed, err := os.Open(logPath) //nolint:gosec // Test reads a temporary log fixture.
	if err != nil {
		t.Fatalf("open log fixture: %v", err)
	}
	if closeErr := closed.Close(); closeErr != nil {
		t.Fatalf("close log fixture: %v", closeErr)
	}
	daemon := &daemonProcess{
		listener: failingListener{},
		lock:     &runtimeLock{file: closed},
		logFile:  &LogFile{writer: &rotatingWriter{file: closed}},
	}
	if err := daemon.closeResources(); err == nil {
		t.Fatal("closeResources(error closers) error = nil, want joined error")
	}

	runtimeDir := t.TempDir()
	runtimePath := RuntimePath(runtimeDir)
	if err := os.WriteFile(runtimePath, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write runtime file: %v", err)
	}
	client := NewClient(ClientOptions{RuntimeDir: runtimeDir})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.waitStoppedLocked(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("waitStoppedLocked(canceled) error = %v, want context.Canceled", err)
	}
}

func TestSortedManagerKeysAndActiveBrowsersWithManager(t *testing.T) {
	keys := []browserServiceKey{
		{Local: "/b", Global: "/a"},
		{Local: "/a", Global: "/z"},
		{Local: "/a", Global: "/a"},
	}
	managers := map[browserServiceKey]*browser.ProfileManager{}
	for _, key := range keys {
		managers[key] = browser.NewManager(browser.ManagerOptions{})
	}
	sorted := sortedManagerKeys(managers)
	if sorted[0] != keys[2] || sorted[1] != keys[1] || sorted[2] != keys[0] {
		t.Fatalf("sortedManagerKeys() = %#v, want local then global ordering", sorted)
	}
	server := NewServer(ServerOptions{Token: "token"})
	server.managers[keys[0]] = managers[keys[0]]
	_ = server.activeBrowsers()
}

func TestRuntimeWriteErrorAndSortBrowserKeys(t *testing.T) {
	dir := t.TempDir()
	runtimePath := RuntimePath(dir)
	if err := os.Mkdir(runtimePath, 0o700); err != nil {
		t.Fatalf("create runtime target directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(runtimePath, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write runtime target member: %v", err)
	}
	if err := writeRuntime(dir, Runtime{Version: "v", PID: 1}); err == nil {
		t.Fatal("writeRuntime(target directory) error = nil, want rename error")
	}
	keys := []browserServiceKey{
		{Local: "/b", Global: "/a"},
		{Local: "/a", Global: "/z"},
		{Local: "/a", Global: "/a"},
	}
	services := map[browserServiceKey]*browser.PersistentService{}
	for _, key := range keys {
		services[key] = nil
	}
	sorted := sortedBrowserServiceKeys(services)
	if sorted[0] != keys[2] || sorted[1] != keys[1] || sorted[2] != keys[0] {
		t.Fatalf("sortedBrowserServiceKeys() = %#v, want local then global ordering", sorted)
	}
	if got := selectContainerRuntime(RunOptions{}, browser.IsolationContainer); got == nil {
		t.Fatal("selectContainerRuntime(default) = nil, want lazy runtime")
	}
}
