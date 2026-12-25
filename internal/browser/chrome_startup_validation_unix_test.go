//go:build !windows

package browser_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func TestChromePersistentStartRejectsUnusableCDP(t *testing.T) {
	t.Setenv("ROD_NO_SANDBOX", "")
	script := writeChromeWorkerScript(t)
	t.Setenv("CHROME_WORKER_BAD_URL", "1")
	dirs := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		Engine:           browser.EngineChrome,
		StateDirs:        dirs,
		BrowserBin:       script,
		TerminateProcess: browser.DefaultTerminateProcess,
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })

	_, err := service.Start(context.Background(), browser.StartRequest{Scope: "local"})
	if !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("Start(unusable Chrome CDP) error = %v, want ErrEngineUnavailable", err)
	}
	if strings.Contains(err.Error(), "ROD_NO_SANDBOX=1") {
		t.Fatalf("Start(unusable Chrome CDP) error = %q, want hint outside message", err)
	}
	if hint := diagnosticHint(err); !strings.Contains(hint, "ROD_NO_SANDBOX=1") {
		t.Fatalf("Start(unusable Chrome CDP) hint = %q, want sandbox hint", hint)
	}
	if _, statErr := os.Stat(filepath.Join(dirs.Local, "state.json")); !os.IsNotExist(statErr) {
		t.Fatalf("state after failed Chrome start error = %v, want no state", statErr)
	}
}
