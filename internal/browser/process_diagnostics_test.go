//go:build !windows

package browser_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func TestChromeLauncherCapsInlineStderrMessage(t *testing.T) {
	t.Setenv("ROD_NO_SANDBOX", "")
	script := filepath.Join(t.TempDir(), "chrome-long-stderr.sh")
	content := "#!/bin/sh\n" +
		"printf 'BEGIN' >&2\n" +
		"i=0\n" +
		"while [ $i -lt 2000 ]; do printf 'x' >&2; i=$((i+1)); done\n" +
		"printf 'TAIL\\n' >&2\n" +
		"exit 2\n"
	//nolint:gosec // Test fixture must be executable to launch as a fake engine.
	if err := os.WriteFile(script, []byte(content), 0o700); err != nil {
		t.Fatalf("write fake Chrome script: %v", err)
	}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		Engine:     browser.EngineChrome,
		StateDirs:  browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()},
		BrowserBin: script,
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })

	_, err := service.Start(context.Background(), browser.StartRequest{Scope: "local"})
	if err == nil {
		t.Fatal("Start(long stderr) error = nil, want launch failure")
	}
	_, detail, found := strings.Cut(err.Error(), "stderr: ")
	if !found {
		t.Fatalf("Start(long stderr) error = %q, want stderr detail", err)
	}
	if len(detail) > 512 {
		t.Fatalf("inline stderr length = %d, want at most 512: %q", len(detail), detail)
	}
	if !strings.HasPrefix(detail, "...") {
		t.Fatalf("inline stderr = %q, want truncation marker", detail)
	}
	if !strings.HasSuffix(detail, "TAIL") {
		t.Fatalf("inline stderr = %q, want retained tail", detail)
	}
	if strings.Contains(detail, "BEGIN") {
		t.Fatalf("inline stderr = %q, want only bounded tail", detail)
	}
}
