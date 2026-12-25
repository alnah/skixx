package tools_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/tools"
)

func TestResolveBrowserByEngine(t *testing.T) {
	binDir := t.TempDir()
	moliPath := fakeExecutablePath(t, binDir, "moli")
	obscuraPath := fakeExecutablePath(t, binDir, "obscura")
	t.Setenv("PATH", binDir)
	t.Setenv("SKIXX_BROWSER_BIN", "")
	t.Setenv("ROD_BROWSER_BIN", filepath.Join(t.TempDir(), "missing-rod-browser"))

	moli, err := tools.ResolveBrowser(
		context.Background(),
		tools.BrowserDoctorOptions{Engine: "moli"},
		tools.Platform{OS: "linux"},
	)
	if err != nil || filepath.Clean(moli.Path) != filepath.Clean(moliPath) {
		t.Fatalf("ResolveBrowser(moli) = (%#v, %v), want %q", moli, err, moliPath)
	}
	obscura, err := tools.ResolveBrowser(
		context.Background(),
		tools.BrowserDoctorOptions{Engine: "obscura"},
		tools.Platform{OS: "linux"},
	)
	if err != nil || filepath.Clean(obscura.Path) != filepath.Clean(obscuraPath) {
		t.Fatalf("ResolveBrowser(obscura) = (%#v, %v), want %q", obscura, err, obscuraPath)
	}
	_, err = tools.ResolveBrowser(
		context.Background(),
		tools.BrowserDoctorOptions{Engine: "firefox"},
		tools.Platform{OS: "linux"},
	)
	if err == nil {
		t.Fatal("ResolveBrowser(firefox) error = nil, want error")
	}
	t.Setenv("PATH", t.TempDir())
	_, err = tools.ResolveBrowser(
		context.Background(),
		tools.BrowserDoctorOptions{Engine: "moli"},
		tools.Platform{OS: "linux"},
	)
	if !errors.Is(err, tools.ErrToolMissing) {
		t.Fatalf("ResolveBrowser(missing moli) error = %v, want ErrToolMissing", err)
	}
}

func TestDoctorReportsEngineSpecificBrowserHints(t *testing.T) {
	t.Setenv("PATH", isolatedPATH(t))
	t.Setenv("SKIXX_BROWSER_BIN", "")
	t.Setenv("ROD_BROWSER_BIN", "")
	for _, engine := range []string{"moli", "obscura", "chrome"} {
		report, err := tools.Doctor(context.Background(), tools.DoctorOptions{
			OnlyTools: []tools.ToolName{tools.ToolBrowser},
			Platform:  tools.Platform{OS: "linux"},
			Browser:   tools.BrowserDoctorOptions{Engine: engine},
		})
		if err != nil || len(report.Tools) != 1 {
			t.Fatalf("Doctor(%s) = (%#v, %v), want one browser status", engine, report, err)
		}
		status := report.Tools[0]
		hints := strings.ToLower(strings.Join(status.InstallHints, "\n"))
		if status.Name != tools.ToolBrowser || status.Status != tools.StatusMissing {
			t.Fatalf("Doctor(%s) status = %#v, want missing browser", engine, status)
		}
		if engine != "chrome" && (!strings.Contains(hints, engine) || !strings.Contains(hints, "skixx_browser_bin")) {
			t.Fatalf("Doctor(%s) hints = %q, want engine and SKIXX_BROWSER_BIN", engine, hints)
		}
	}
	if names := tools.AllToolNames(); len(names) < 2 || names[len(names)-1] != tools.ToolBrowser {
		t.Fatalf("AllToolNames() = %v, want browser tail", names)
	}
	if tool, ok := tools.ParseToolName("chromium"); !ok || tool != tools.ToolBrowser {
		t.Fatalf("ParseToolName(chromium) = (%q, %v), want browser alias", tool, ok)
	}
}
