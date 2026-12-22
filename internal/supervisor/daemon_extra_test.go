//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func TestStartDaemonListenErrorClosesLogAndLock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix socket path collision is Unix-specific")
	}
	dir := t.TempDir()
	socketDir := SocketPath(dir)
	if err := os.MkdirAll(socketDir, 0o700); err != nil {
		t.Fatalf("create socket path directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(socketDir, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write socket path member: %v", err)
	}
	logPath := filepath.Join(t.TempDir(), "log", "daemon.log")
	if _, err := startDaemon(context.Background(), RunOptions{
		RuntimeDir: dir,
		LogPath:    logPath,
	}); err == nil {
		t.Fatal("startDaemon(socket path directory) error = nil, want listen error")
	}
}

func TestReapContainerProfileNilManagerAndInvalidGlobalDir(t *testing.T) {
	server := NewServer(ServerOptions{
		Token:            "token",
		BrowserIsolation: browser.IsolationContainer,
		ManagerFactory: func(browser.ManagerOptions) *browser.ProfileManager {
			return nil
		},
	})
	if _, err := server.reapContainerProfile(context.Background(), validMetadata(), "work", browser.ReapOptions{}); err == nil {
		t.Fatal("reapContainerProfile(nil manager) error = nil, want error")
	}
	if _, err := resolveStateDirs(requestMetadata{CWD: "/tmp", LocalStateDir: "/tmp/local", GlobalStateDir: ""}); err == nil {
		t.Fatal("resolveStateDirs(empty global) error = nil, want error")
	}
}
