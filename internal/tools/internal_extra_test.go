//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package tools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type coverageToolRunner struct {
	result Result
	err    error
}

func (runner *coverageToolRunner) Run(context.Context, Command) (Result, error) {
	return runner.result, runner.err
}

//nolint:gocyclo // Coverage test keeps branch assertions explicit.
func TestTrafilaturaResolverAndProbeBranches(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ResolveTrafilaturaPython(ctx, ResolveOptions{}); err == nil {
		t.Fatal("ResolveTrafilaturaPython(canceled) error = nil, want error")
	}

	missing := filepath.Join(t.TempDir(), "missing-python")
	if _, err := ResolveTrafilaturaPython(context.Background(), ResolveOptions{ExplicitPath: missing}); !errors.Is(err, ErrToolMissing) {
		t.Fatalf("ResolveTrafilaturaPython(missing explicit) error = %v, want ErrToolMissing", err)
	}
	t.Setenv(trafilaturaPythonEnv, missing)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	if _, err := ResolveTrafilaturaPython(context.Background(), ResolveOptions{}); !errors.Is(err, ErrToolMissing) {
		t.Fatalf("ResolveTrafilaturaPython(env missing) error = %v, want ErrToolMissing", err)
	}

	if path, source, ok := explicitTrafilaturaPython(ResolveOptions{ExplicitPath: " /bin/python "}); !ok ||
		path != "/bin/python" || source != SourceExplicitPath {
		t.Fatalf("explicitTrafilaturaPython() = (%q, %q, %v), want explicit", path, source, ok)
	}
	if path, source, ok := explicitTrafilaturaPython(ResolveOptions{}); !ok || path != missing || source != SourceEnvPath {
		t.Fatalf("explicitTrafilaturaPython(env) = (%q, %q, %v), want env", path, source, ok)
	}

	dataHome := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", dataHome)
	} else {
		t.Setenv("XDG_DATA_HOME", dataHome)
	}
	if got := trafilaturaVenvCandidates(); len(got) != 1 {
		t.Fatalf("trafilaturaVenvCandidates() = %#v, want one candidate", got)
	}
	if _, _, err := trafilaturaVenvTool(ctx); err == nil {
		t.Fatal("trafilaturaVenvTool(canceled) error = nil, want error")
	}
	if _, _, err := trafilaturaPathTool(ctx); err == nil {
		t.Fatal("trafilaturaPathTool(canceled) error = nil, want error")
	}

	if _, err := ProbeTrafilatura(ctx, missing, &coverageToolRunner{}); err == nil {
		t.Fatal("ProbeTrafilatura(canceled) error = nil, want error")
	}
	runner := &coverageToolRunner{err: ErrToolFailed}
	if _, err := ProbeTrafilatura(context.Background(), "python", runner); !errors.Is(err, ErrToolFailed) {
		t.Fatalf("ProbeTrafilatura(runner error) error = %v, want ErrToolFailed", err)
	}
	runner = &coverageToolRunner{result: Result{Stdout: []byte("  \n")}}
	if _, err := ProbeTrafilatura(context.Background(), "python", runner); !errors.Is(err, ErrToolFailed) {
		t.Fatalf("ProbeTrafilatura(empty output) error = %v, want ErrToolFailed", err)
	}
	runner = &coverageToolRunner{result: Result{Stdout: []byte("2.4.0\nextra\n")}}
	if version, err := ProbeTrafilatura(context.Background(), "python", runner); err != nil || version != "2.4.0" {
		t.Fatalf("ProbeTrafilatura(valid) = (%q, %v), want 2.4.0", version, err)
	}
	if _, err := ProbeTrafilatura(context.Background(), missing, nil); err == nil {
		t.Fatal("ProbeTrafilatura(nil runner missing path) error = nil, want error")
	}

	status := checkTrafilatura(context.Background(), &coverageToolRunner{}, Platform{OS: "linux"})
	if status.Status != StatusMissing {
		t.Fatalf("checkTrafilatura(missing) status = %q, want missing", status.Status)
	}
	if runtime.GOOS != "windows" {
		python := filepath.Join(t.TempDir(), "python")
		if err := os.WriteFile(python, []byte("#!/bin/sh\n"), 0o755); err != nil { //nolint:gosec // Test fixture must be executable.
			t.Fatalf("write python executable: %v", err)
		}
		t.Setenv(trafilaturaPythonEnv, python)
		runner = &coverageToolRunner{result: Result{Stdout: []byte("2.4.0\n")}}
		status = checkTrafilatura(context.Background(), runner, Platform{OS: "linux"})
		if status.Status != StatusOK || status.Version != "2.4.0" {
			t.Fatalf("checkTrafilatura(ok) = %#v, want ok 2.4.0", status)
		}
		status = checkTrafilatura(context.Background(), &coverageToolRunner{err: ErrToolFailed}, Platform{OS: "linux"})
		if status.Status != StatusMissing {
			t.Fatalf("checkTrafilatura(probe error) status = %q, want missing", status.Status)
		}
	}
}

type coverageLauncher struct {
	err error
}

func (launcher coverageLauncher) Launch(context.Context, string) error { return launcher.err }

func TestTrafilaturaFallthroughAndHomeBranches(t *testing.T) {
	t.Setenv(trafilaturaPythonEnv, "")
	t.Setenv("PATH", t.TempDir())
	dataHome := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("LOCALAPPDATA", dataHome)
	} else {
		t.Setenv("XDG_DATA_HOME", dataHome)
	}
	if _, err := ResolveTrafilaturaPython(context.Background(), ResolveOptions{}); !errors.Is(err, ErrToolMissing) {
		t.Fatalf("ResolveTrafilaturaPython(no candidate) error = %v, want ErrToolMissing", err)
	}
	if _, ok, err := trafilaturaPathTool(context.Background()); err != nil || ok {
		t.Fatalf("trafilaturaPathTool(empty PATH) = (%v, %v), want false nil", ok, err)
	}
	if runtime.GOOS != "windows" {
		t.Setenv("XDG_DATA_HOME", "")
		home := t.TempDir()
		t.Setenv("HOME", home)
		if got := trafilaturaVenvCandidates(); len(got) != 1 || !strings.HasPrefix(got[0], home) {
			t.Fatalf("trafilaturaVenvCandidates(home) = %#v, want home candidate", got)
		}
		t.Setenv("HOME", "")
		if got := trafilaturaVenvCandidates(); len(got) != 0 {
			t.Fatalf("trafilaturaVenvCandidates(no home) = %#v, want none", got)
		}
	}
}

func TestResolveBrowserAndDoctorBranches(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ResolveBrowser(ctx, BrowserDoctorOptions{}, Platform{}); err == nil {
		t.Fatal("ResolveBrowser(canceled) error = nil, want error")
	}

	missing := filepath.Join(t.TempDir(), "missing-browser")
	if _, err := ResolveBrowser(context.Background(), BrowserDoctorOptions{ExplicitPath: missing}, Platform{}); !errors.Is(err, ErrToolMissing) {
		t.Fatalf("ResolveBrowser(missing explicit) error = %v, want ErrToolMissing", err)
	}
	t.Setenv("ROD_BROWSER_BIN", missing)
	if _, err := ResolveBrowser(context.Background(), BrowserDoctorOptions{}, Platform{}); !errors.Is(err, ErrToolMissing) {
		t.Fatalf("ResolveBrowser(missing env) error = %v, want ErrToolMissing", err)
	}
	t.Setenv("ROD_BROWSER_BIN", "")
	t.Setenv("PATH", t.TempDir())

	loopCtx, loopCancel := context.WithCancel(context.Background())
	if _, err := ResolveBrowser(loopCtx, BrowserDoctorOptions{
		SearchCommonInstallPaths: true,
		ExecutableExists: func(string) bool {
			loopCancel()
			return false
		},
	}, Platform{OS: "linux"}); err == nil {
		t.Fatal("ResolveBrowser(canceled common path loop) error = nil, want error")
	}

	if _, err := ResolveBrowser(context.Background(), BrowserDoctorOptions{
		ManagedBrowserPath: missing,
		ExecutableExists:   func(string) bool { return false },
	}, Platform{OS: "linux"}); !errors.Is(err, ErrToolMissing) {
		t.Fatalf("ResolveBrowser(missing managed) error = %v, want ErrToolMissing", err)
	}
	if _, err := ResolveBrowser(context.Background(), BrowserDoctorOptions{
		ExecutableExists: func(string) bool { return false },
	}, Platform{OS: "linux"}); !errors.Is(err, ErrToolMissing) {
		t.Fatalf("ResolveBrowser(not found) error = %v, want ErrToolMissing", err)
	}

	status := ToolStatus{Status: StatusOK, Path: "/browser"}
	if got := deepLaunchBrowser(context.Background(), status, nil); got.Status != StatusOK {
		t.Fatalf("deepLaunchBrowser(nil) = %#v, want unchanged", got)
	}
	if got := deepLaunchBrowser(context.Background(), status, coverageLauncher{err: errors.New("launch failed")}); got.Status != StatusWarning {
		t.Fatalf("deepLaunchBrowser(error) = %#v, want warning", got)
	}

	if got := completedDoctorStatuses([]ToolStatus{{Name: ToolYTDLP}, {Name: ToolFFmpeg}}, []bool{true, false}); len(got) != 1 || got[0].Name != ToolYTDLP {
		t.Fatalf("completedDoctorStatuses() = %#v, want only finished status", got)
	}
	probeCtx, probeCancel := context.WithCancel(context.Background())
	probeCancel()
	report, err := Doctor(probeCtx, DoctorOptions{OnlyTools: []ToolName{ToolTrafilatura}})
	if err == nil || len(report.Tools) != 0 {
		t.Fatalf("Doctor(canceled) = (%#v, %v), want canceled error and empty tools", report, err)
	}
}
