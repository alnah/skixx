package tools_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/tools"
)

type probeRunner struct {
	result tools.Result
	err    error
}

func (runner probeRunner) Run(context.Context, tools.Command) (tools.Result, error) {
	return runner.result, runner.err
}

func writeExecutable(t *testing.T, path string) {
	t.Helper()
	//nolint:gosec // Test executable directory must be searchable.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir executable dir: %v", err)
	}
	//nolint:gosec // Test fixture must be executable.
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write executable %s: %v", path, err)
	}
}

func maskTrafilaturaCandidates(t *testing.T, explicit string) {
	t.Helper()
	t.Setenv("SKIXX_TRAFILATURA_PYTHON", explicit)
	t.Setenv("PATH", t.TempDir())
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", t.TempDir())
	} else {
		t.Setenv("XDG_DATA_HOME", t.TempDir())
	}
}

func TestTrafilaturaResolverExplicitAndEnv(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tools.ResolveTrafilaturaPython(ctx, tools.ResolveOptions{}); err == nil {
		t.Fatal("ResolveTrafilaturaPython(canceled) error = nil, want error")
	}

	missing := filepath.Join(t.TempDir(), "missing-python")
	_, explicitErr := tools.ResolveTrafilaturaPython(context.Background(), tools.ResolveOptions{
		ExplicitPath: missing,
	})
	if !errors.Is(explicitErr, tools.ErrToolMissing) {
		t.Fatalf("ResolveTrafilaturaPython(missing explicit) error = %v, want ErrToolMissing",
			explicitErr)
	}
	maskTrafilaturaCandidates(t, missing)
	_, envMissingErr := tools.ResolveTrafilaturaPython(context.Background(), tools.ResolveOptions{})
	if !errors.Is(envMissingErr, tools.ErrToolMissing) {
		t.Fatalf("ResolveTrafilaturaPython(env missing) error = %v, want ErrToolMissing",
			envMissingErr)
	}

	explicit := fakeExecutablePath(t, t.TempDir(), "python-explicit")
	resolved, err := tools.ResolveTrafilaturaPython(context.Background(), tools.ResolveOptions{
		ExplicitPath: " " + explicit + " ",
	})
	if err != nil || resolved.Path != explicit || resolved.Source != tools.SourceExplicitPath {
		t.Fatalf("ResolveTrafilaturaPython(explicit) = (%#v, %v), want explicit path",
			resolved, err)
	}
	t.Setenv("SKIXX_TRAFILATURA_PYTHON", " "+explicit+" ")
	resolved, err = tools.ResolveTrafilaturaPython(context.Background(), tools.ResolveOptions{})
	if err != nil || resolved.Path != explicit || resolved.Source != tools.SourceEnvPath {
		t.Fatalf("ResolveTrafilaturaPython(env) = (%#v, %v), want env path", resolved, err)
	}
}

func TestTrafilaturaResolverVenvAndPATH(t *testing.T) {
	t.Setenv("SKIXX_TRAFILATURA_PYTHON", "")
	var dataHome string
	if runtime.GOOS == "windows" {
		dataHome = t.TempDir()
		t.Setenv("LOCALAPPDATA", dataHome)
		writeExecutable(t, filepath.Join(dataHome, "skixx", "venv", "Scripts", "python.exe"))
	} else {
		dataHome = t.TempDir()
		t.Setenv("XDG_DATA_HOME", dataHome)
		writeExecutable(t, filepath.Join(dataHome, "skixx", "venv", "bin", "python"))
	}
	t.Setenv("PATH", t.TempDir())
	resolved, err := tools.ResolveTrafilaturaPython(context.Background(), tools.ResolveOptions{})
	if err != nil || resolved.Source != tools.SourceSkixxVenv {
		t.Fatalf("ResolveTrafilaturaPython(venv) = (%#v, %v), want skixx venv", resolved, err)
	}

	if runtime.GOOS != "windows" {
		t.Setenv("XDG_DATA_HOME", "")
		home := t.TempDir()
		t.Setenv("HOME", home)
		venv := filepath.Join(home, ".local", "share", "skixx", "venv", "bin", "python")
		writeExecutable(t, venv)
		resolved, err = tools.ResolveTrafilaturaPython(context.Background(), tools.ResolveOptions{})
		if err != nil || resolved.Source != tools.SourceSkixxVenv ||
			!strings.HasPrefix(resolved.Path, home) {
			t.Fatalf("ResolveTrafilaturaPython(home venv) = (%#v, %v), want home candidate",
				resolved, err)
		}
		t.Setenv("HOME", "")
		_, noHomeErr := tools.ResolveTrafilaturaPython(
			context.Background(),
			tools.ResolveOptions{},
		)
		if !errors.Is(noHomeErr, tools.ErrToolMissing) {
			t.Fatalf("ResolveTrafilaturaPython(no home) error = %v, want ErrToolMissing",
				noHomeErr)
		}
	}

	t.Setenv("SKIXX_TRAFILATURA_PYTHON", "")
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", t.TempDir())
	} else {
		t.Setenv("XDG_DATA_HOME", t.TempDir())
	}
	pathDir := t.TempDir()
	fakeExecutablePath(t, pathDir, "python3")
	t.Setenv("PATH", pathDir)
	resolved, err = tools.ResolveTrafilaturaPython(context.Background(), tools.ResolveOptions{})
	if err != nil || resolved.Source != tools.SourcePATH {
		t.Fatalf("ResolveTrafilaturaPython(PATH) = (%#v, %v), want PATH", resolved, err)
	}
	t.Setenv("PATH", t.TempDir())
	_, noCandidateErr := tools.ResolveTrafilaturaPython(
		context.Background(),
		tools.ResolveOptions{},
	)
	if !errors.Is(noCandidateErr, tools.ErrToolMissing) {
		t.Fatalf("ResolveTrafilaturaPython(no candidate) error = %v, want ErrToolMissing",
			noCandidateErr)
	}
}

func TestProbeTrafilaturaBranches(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	missing := filepath.Join(t.TempDir(), "missing-python")
	if _, err := tools.ProbeTrafilatura(ctx, missing, probeRunner{}); err == nil {
		t.Fatal("ProbeTrafilatura(canceled) error = nil, want error")
	}
	_, runnerErr := tools.ProbeTrafilatura(
		context.Background(),
		"python",
		probeRunner{err: tools.ErrToolFailed},
	)
	if !errors.Is(runnerErr, tools.ErrToolFailed) {
		t.Fatalf("ProbeTrafilatura(runner error) error = %v, want ErrToolFailed", runnerErr)
	}
	_, emptyErr := tools.ProbeTrafilatura(context.Background(), "python", probeRunner{
		result: tools.Result{Stdout: []byte("  \n")},
	})
	if !errors.Is(emptyErr, tools.ErrToolFailed) {
		t.Fatalf("ProbeTrafilatura(empty output) error = %v, want ErrToolFailed", emptyErr)
	}
	version, err := tools.ProbeTrafilatura(context.Background(), "python", probeRunner{
		result: tools.Result{Stdout: []byte("2.4.0\nextra\n")},
	})
	if err != nil || version != "2.4.0" {
		t.Fatalf("ProbeTrafilatura(valid) = (%q, %v), want 2.4.0", version, err)
	}
	if _, err := tools.ProbeTrafilatura(context.Background(), missing, nil); err == nil {
		t.Fatal("ProbeTrafilatura(nil runner missing path) error = nil, want error")
	}
}

func TestDoctorTrafilaturaBranches(t *testing.T) {
	maskTrafilaturaCandidates(t, "")
	report, err := tools.Doctor(context.Background(), tools.DoctorOptions{
		OnlyTools: []tools.ToolName{tools.ToolTrafilatura},
		Platform:  tools.Platform{OS: "linux"},
		Runner:    probeRunner{},
	})
	if err != nil || len(report.Tools) != 1 || report.Tools[0].Status != tools.StatusMissing {
		t.Fatalf("Doctor(trafilatura missing) = (%#v, %v), want missing", report, err)
	}
	python := fakeExecutablePath(t, t.TempDir(), "python-trafilatura")
	t.Setenv("SKIXX_TRAFILATURA_PYTHON", python)
	report, err = tools.Doctor(context.Background(), tools.DoctorOptions{
		OnlyTools: []tools.ToolName{tools.ToolTrafilatura},
		Platform:  tools.Platform{OS: "linux"},
		Runner:    probeRunner{result: tools.Result{Stdout: []byte("2.4.0\n")}},
	})
	if err != nil || len(report.Tools) != 1 || report.Tools[0].Status != tools.StatusOK ||
		report.Tools[0].Version != "2.4.0" {
		t.Fatalf("Doctor(trafilatura ok) = (%#v, %v), want ok 2.4.0", report, err)
	}
	report, err = tools.Doctor(context.Background(), tools.DoctorOptions{
		OnlyTools: []tools.ToolName{tools.ToolTrafilatura},
		Platform:  tools.Platform{OS: "linux"},
		Runner:    probeRunner{err: tools.ErrToolFailed},
	})
	if err != nil || len(report.Tools) != 1 || report.Tools[0].Status != tools.StatusMissing {
		t.Fatalf("Doctor(trafilatura probe error) = (%#v, %v), want missing", report, err)
	}
}

func TestResolveBrowserBranches(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := tools.ResolveBrowser(ctx, tools.BrowserDoctorOptions{}, tools.Platform{}); err == nil {
		t.Fatal("ResolveBrowser(canceled) error = nil, want error")
	}

	missing := filepath.Join(t.TempDir(), "missing-browser")
	_, explicitErr := tools.ResolveBrowser(context.Background(), tools.BrowserDoctorOptions{
		ExplicitPath: missing,
	}, tools.Platform{})
	if !errors.Is(explicitErr, tools.ErrToolMissing) {
		t.Fatalf("ResolveBrowser(missing explicit) error = %v, want ErrToolMissing", explicitErr)
	}
	t.Setenv("ROD_BROWSER_BIN", missing)
	_, envErr := tools.ResolveBrowser(
		context.Background(),
		tools.BrowserDoctorOptions{},
		tools.Platform{},
	)
	if !errors.Is(envErr, tools.ErrToolMissing) {
		t.Fatalf("ResolveBrowser(missing env) error = %v, want ErrToolMissing", envErr)
	}
	t.Setenv("ROD_BROWSER_BIN", "")
	t.Setenv("PATH", t.TempDir())

	loopCtx, loopCancel := context.WithCancel(context.Background())
	_, loopErr := tools.ResolveBrowser(loopCtx, tools.BrowserDoctorOptions{
		SearchCommonInstallPaths: true,
		ExecutableExists: func(string) bool {
			loopCancel()
			return false
		},
	}, tools.Platform{OS: "linux"})
	if loopErr == nil {
		t.Fatal("ResolveBrowser(canceled common path loop) error = nil, want error")
	}
	_, managedErr := tools.ResolveBrowser(context.Background(), tools.BrowserDoctorOptions{
		ManagedBrowserPath: missing,
		ExecutableExists:   func(string) bool { return false },
	}, tools.Platform{OS: "linux"})
	if !errors.Is(managedErr, tools.ErrToolMissing) {
		t.Fatalf("ResolveBrowser(missing managed) error = %v, want ErrToolMissing", managedErr)
	}
	_, notFoundErr := tools.ResolveBrowser(context.Background(), tools.BrowserDoctorOptions{
		ExecutableExists: func(string) bool { return false },
	}, tools.Platform{OS: "linux"})
	if !errors.Is(notFoundErr, tools.ErrToolMissing) {
		t.Fatalf("ResolveBrowser(not found) error = %v, want ErrToolMissing", notFoundErr)
	}
}

func TestDoctorBrowserBranches(t *testing.T) {
	alwaysExists := func(string) bool { return true }
	launcherErr := &fakeBrowserLauncher{err: errors.New("launch failed")}
	for _, tc := range []struct {
		name string
		opts tools.BrowserDoctorOptions
	}{
		{
			name: "launcher nil",
			opts: tools.BrowserDoctorOptions{
				ExplicitPath: "/browser", ExecutableExists: alwaysExists, DeepLaunch: true,
			},
		},
		{
			name: "launcher error",
			opts: tools.BrowserDoctorOptions{
				ExplicitPath: "/browser", ExecutableExists: alwaysExists,
				DeepLaunch: true, Launcher: launcherErr,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := tools.Doctor(context.Background(), tools.DoctorOptions{
				OnlyTools: []tools.ToolName{tools.ToolChromium},
				Platform:  tools.Platform{OS: "linux"},
				Browser:   tc.opts,
				Runner:    probeRunner{result: tools.Result{Stdout: []byte("Chromium 1\n")}},
			})
			if err != nil || len(report.Tools) != 1 {
				t.Fatalf("Doctor() = (%#v, %v), want one status", report, err)
			}
			want := tools.StatusOK
			if strings.Contains(tc.name, "error") {
				want = tools.StatusWarning
			}
			if report.Tools[0].Status != want {
				t.Fatalf("Doctor() status = %#v, want %q", report.Tools[0], want)
			}
			warning := content.Warning("browser_launch_failed")
			if want == tools.StatusWarning &&
				!hasWarning(report.Tools[0].Warnings, warning) {
				t.Fatalf("Doctor() warnings = %#v, want browser_launch_failed",
					report.Tools[0].Warnings)
			}
		})
	}

	probeCtx, probeCancel := context.WithCancel(context.Background())
	probeCancel()
	report, err := tools.Doctor(probeCtx, tools.DoctorOptions{
		OnlyTools: []tools.ToolName{tools.ToolTrafilatura},
	})
	if err == nil || len(report.Tools) != 0 {
		t.Fatalf("Doctor(canceled) = (%#v, %v), want canceled error and empty tools",
			report, err)
	}
}
