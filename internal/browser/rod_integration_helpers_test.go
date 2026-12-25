//go:build browser

package browser

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/tools"
)

const browserRequiredEnv = "SKIXX_BROWSER_REQUIRED"

func newBrowserTestContext(t *testing.T, timeout time.Duration) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	t.Cleanup(cancel)
	return ctx
}

func newBrowserTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func newBrowserPool(t *testing.T, options ...Option) *Pool {
	t.Helper()
	browserBin := resolveBrowserBin(t)
	options = append([]Option{WithBrowserBin(browserBin), WithEngine(EngineChrome)}, options...)
	pool := NewPool(1, options...)
	t.Cleanup(func() { _ = pool.Close() })
	return pool
}

func resolveBrowserBin(t *testing.T) string {
	t.Helper()
	if browserBin := os.Getenv("SKIXX_BROWSER_BIN"); browserBin != "" {
		return browserBin
	}
	if browserBin := os.Getenv("ROD_BROWSER_BIN"); browserBin != "" {
		return browserBin
	}
	resolved, err := tools.ResolveBrowser(t.Context(), tools.BrowserDoctorOptions{
		SearchCommonInstallPaths: true,
	}, tools.Platform{OS: runtime.GOOS})
	if err != nil {
		handleBrowserUnavailable(t, err)
		t.Fatalf("resolve browser: %v", err)
	}
	return resolved.Path
}

func requireNonEmptyFile(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if info.Size() == 0 {
		t.Fatalf("%s size = 0, want bytes", path)
	}
}

func requireFilePrefix(t *testing.T, path string, prefix string) {
	t.Helper()
	contents, err := os.ReadFile(path) //nolint:gosec // Test path is controlled under t.TempDir.
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !strings.HasPrefix(string(contents), prefix) {
		preview := string(contents)
		if len(preview) > 8 {
			preview = preview[:8]
		}
		t.Fatalf("%s prefix = %q, want %q", path, preview, prefix)
	}
}

func handleBrowserUnavailable(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrBrowserMissing) {
		return
	}
	if os.Getenv(browserRequiredEnv) == "1" {
		t.Fatalf("browser unavailable while %s=1: %v", browserRequiredEnv, err)
	}
	t.Skipf("browser unavailable for browser-tag integration test: %v", err)
}

func newBrowserTempDir(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp("", "skixx-browser-*")
	if err != nil {
		t.Fatalf("create browser temp root: %v", err)
	}
	t.Cleanup(func() {
		deadline := time.Now().Add(10 * time.Second)
		for {
			removeErr := os.RemoveAll(root)
			if removeErr == nil || time.Now().After(deadline) {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	return root
}

func waitForAccessibilityText(
	t *testing.T,
	ctx context.Context,
	pool *Pool,
	request AccessibilityRequest,
	want string,
) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		tree, err := pool.AccessibilityTree(ctx, request)
		if err == nil {
			for _, node := range tree.Nodes {
				if strings.Contains(node.Name, want) {
					return
				}
			}
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			t.Fatalf("accessibility tree did not contain %q before timeout (last error %v)", want, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// assertInteractionFailureNames requires one interaction failure to name both
// the selector and the expected element state.
func assertInteractionFailureNames(t *testing.T, label string, err error, selector string, expected string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s error = nil, want named interaction failure", label)
	}
	if !strings.Contains(err.Error(), selector) {
		t.Fatalf("%s error = %q, want selector %q named", label, err, selector)
	}
	if !strings.Contains(err.Error(), expected) {
		t.Fatalf("%s error = %q, want expected state %q named", label, err, expected)
	}
}
