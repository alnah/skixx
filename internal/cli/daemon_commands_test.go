package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/supervisor"
)

var runIntegrationSubprocess func([]string) bool

func TestMain(m *testing.M) {
	args := os.Args[1:]
	if len(args) == 2 && args[0] == "daemon" && args[1] == "guard" {
		code := 0
		if err := Execute(context.Background(), args, os.Stdout, os.Stderr); err != nil {
			code = 1
		}
		os.Exit(code)
	}
	if runIntegrationSubprocess != nil && runIntegrationSubprocess(args) {
		return
	}
	os.Exit(m.Run())
}

func TestDaemonCommandHelpListsStatusAndStop(t *testing.T) {
	stdout, stderr, err := executeRootCommand("daemon", "--help")
	if err != nil {
		t.Fatalf("execute daemon help: %v", err)
	}
	help := stdout + stderr
	for _, name := range []string{"status", "stop"} {
		if !strings.Contains(help, name) {
			t.Fatalf("daemon help = %q, want %s", help, name)
		}
	}
}

func TestDaemonStatusMissingRendersStatusJSON(t *testing.T) {
	runtimeDir := t.TempDir()

	stdout, stderr, err := executeRootCommand("daemon", "status", "--runtime-dir", runtimeDir)
	if err != nil {
		t.Fatalf("execute daemon status: %v\nstderr: %s", err, stderr)
	}
	document := decodeDaemonStatus(t, stdout)
	if document.Type != "daemon_status" {
		t.Fatalf("type = %q, want daemon_status", document.Type)
	}
	if document.Status != "missing" {
		t.Fatalf("status = %q, want missing", document.Status)
	}
}

func TestDaemonStatusRunningHidesToken(t *testing.T) {
	runtimeDir := newShortRuntimeDir(t)
	startTestDaemon(t, runtimeDir)
	runtime, err := supervisor.ReadRuntime(runtimeDir)
	if err != nil {
		t.Fatalf("read runtime: %v", err)
	}

	stdout, stderr, err := executeRootCommand("daemon", "status", "--runtime-dir", runtimeDir)
	if err != nil {
		t.Fatalf("execute daemon status: %v\nstderr: %s", err, stderr)
	}
	document := decodeDaemonStatus(t, stdout)
	if document.Type != "daemon_status" || document.Status != "running" {
		t.Fatalf("daemon status = %#v, want running", document)
	}
	if strings.Contains(stdout, runtime.Token) {
		t.Fatal("daemon status JSON contains the runtime token")
	}
}

func TestDaemonStopMissingAndRunning(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		runtimeDir := t.TempDir()
		stdout, stderr, err := executeRootCommand("daemon", "stop", "--runtime-dir", runtimeDir, "--yes")
		if err != nil {
			t.Fatalf("execute daemon stop: %v\nstderr: %s", err, stderr)
		}
		document := decodeDaemonStatus(t, stdout)
		if document.Status != "stopped" {
			t.Fatalf("status = %q, want stopped", document.Status)
		}
	})

	t.Run("running", func(t *testing.T) {
		runtimeDir := newShortRuntimeDir(t)
		startTestDaemon(t, runtimeDir)

		stdout, stderr, err := executeRootCommand("daemon", "stop", "--runtime-dir", runtimeDir, "--yes")
		if err != nil {
			t.Fatalf("execute daemon stop: %v\nstderr: %s", err, stderr)
		}
		document := decodeDaemonStatus(t, stdout)
		if document.Status != "stopped" {
			t.Fatalf("status = %q, want stopped", document.Status)
		}
		if _, err := supervisor.ReadRuntime(runtimeDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("runtime after stop error = %v, want removed", err)
		}
	})
}

func TestDaemonRunPassesOptionsAndUsesRootContext(t *testing.T) {
	previousRunDaemon := runDaemon
	t.Cleanup(func() { runDaemon = previousRunDaemon })

	var got supervisor.RunOptions
	var hadDeadline bool
	runDaemon = func(ctx context.Context, options supervisor.RunOptions) error {
		_, hadDeadline = ctx.Deadline()
		got = options
		return nil
	}

	stdout, stderr, err := executeRootCommand(
		"daemon", "run",
		"--runtime-dir", "/tmp/skixx-test-run",
		"--browser-bin", "/opt/chrome",
	)
	if err != nil {
		t.Fatalf("execute daemon run: %v\nstderr: %s", err, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	if hadDeadline {
		t.Fatal("daemon run context has a deadline, want root context without CLI timeout")
	}
	if got.RuntimeDir != "/tmp/skixx-test-run" || got.BrowserBin != "/opt/chrome" {
		t.Fatalf("run options = %#v, want runtime dir and browser bin", got)
	}
}

func TestCLIErrorMapsDaemonErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "unavailable", err: supervisor.ErrDaemonUnavailable, want: "daemon_unavailable"},
		{name: "version", err: supervisor.ErrDaemonVersion, want: "daemon_version_mismatch"},
		{name: "auth", err: supervisor.ErrDaemonAuth, want: "daemon_unauthorized"},
		{name: "protocol", err: supervisor.ErrDaemonProtocol, want: "daemon_protocol_error"},
		{name: "method", err: supervisor.ErrDaemonMethod, want: "daemon_method_failed"},
		{name: "already running", err: supervisor.ErrDaemonAlreadyRunning, want: "daemon_already_running"},
		{name: "approval denied", err: audit.ErrApprovalDenied, want: "approval_denied"},
		{name: "approval not tty", err: audit.ErrApprovalNotTTY, want: "approval_required"},
		{name: "wrapped method", err: wrapError{supervisor.ErrDaemonMethod}, want: "daemon_method_failed"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, _, _, _ := commandErrorFields(tt.err)
			if got != tt.want {
				t.Fatalf("commandErrorFields() = %q, want %q", got, tt.want)
			}
		})
	}
}

type wrapError struct{ err error }

func (err wrapError) Error() string { return "wrapped: " + err.err.Error() }
func (err wrapError) Unwrap() error { return err.err }

type daemonStatusDocumentTest struct {
	Type   string `json:"type"`
	Status string `json:"status"`
}

func decodeDaemonStatus(t *testing.T, payload string) daemonStatusDocumentTest {
	t.Helper()

	var document daemonStatusDocumentTest
	if err := json.Unmarshal([]byte(payload), &document); err != nil {
		t.Fatalf("decode daemon status %q: %v", payload, err)
	}
	return document
}

func TestDaemonRunPassesDefaultLogPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	previousRunDaemon := runDaemon
	t.Cleanup(func() { runDaemon = previousRunDaemon })

	var got supervisor.RunOptions
	runDaemon = func(_ context.Context, options supervisor.RunOptions) error {
		got = options
		return nil
	}

	stdout, stderr, err := executeRootCommand("daemon", "run")
	if err != nil {
		t.Fatalf("execute daemon run: %v\nstderr: %s", err, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}

	want := supervisor.DefaultLogPath()
	if got.LogPath != want {
		t.Fatalf("RunOptions.LogPath = %q, want %q", got.LogPath, want)
	}
	if _, statErr := os.Stat(want); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("CLI created log file, stat error = %v", statErr)
	}
}

func TestDaemonStatusStaleRendersStatusJSON(t *testing.T) {
	runtimeDir := t.TempDir()
	if err := os.WriteFile(supervisor.RuntimePath(runtimeDir), []byte("{"), 0o600); err != nil {
		t.Fatalf("write corrupt runtime file: %v", err)
	}

	stdout, stderr, err := executeRootCommand("daemon", "status", "--runtime-dir", runtimeDir)
	if err != nil {
		t.Fatalf("execute daemon status with stale runtime: %v\nstderr: %s", err, stderr)
	}
	document := decodeDaemonStatus(t, stdout)
	if document.Type != "daemon_status" || document.Status != "stale" {
		t.Fatalf("daemon status = %#v, want stale daemon_status", document)
	}
}

func TestDaemonStatusAndStopRejectPositionalArguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "status",
			args: []string{"daemon", "status", "extra"},
			want: "daemon status accepts no positional arguments",
		},
		{
			name: "stop",
			args: []string{"daemon", "stop", "extra"},
			want: "daemon stop accepts no positional arguments",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, err := executeRootCommand(tt.args...)
			if err == nil {
				t.Fatalf("execute %q: error = nil, want invalid arguments", tt.name)
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want empty stdout for rejected arguments", stdout)
			}
			document := decodeSingleJSONErrorDocument(t, stderr)
			if document.Error.Code != "invalid_arguments" {
				t.Fatalf("error.code = %q, want invalid_arguments", document.Error.Code)
			}
			if !strings.Contains(document.Error.Message, tt.want) {
				t.Fatalf("error.message = %q, want %q", document.Error.Message, tt.want)
			}
		})
	}
}

func TestDaemonRunRejectsInvalidSpecEnvironment(t *testing.T) {
	t.Setenv(supervisor.DaemonSpecEnv, "{")

	stdout, stderr, err := executeRootCommand("daemon", "run")
	if err == nil {
		t.Fatalf("execute daemon run with invalid spec: error = nil, want decode error; stderr: %s", stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty stdout for invalid daemon spec", stdout)
	}
	if !strings.Contains(err.Error(), "decode daemon spec") {
		t.Fatalf("error = %v, want daemon spec decode context", err)
	}
}

func TestDaemonRuntimeDirDefaults(t *testing.T) {
	if got := (*daemonFlags)(nil).runtimeDir(); got != supervisor.DefaultRuntimeDir() {
		t.Fatalf("nil daemon flags runtime dir = %q, want %q", got, supervisor.DefaultRuntimeDir())
	}

	dir := t.TempDir()
	if got := (&daemonFlags{RuntimeDir: "  " + dir + "  "}).runtimeDir(); got != dir {
		t.Fatalf("trimmed runtime dir = %q, want %q", got, dir)
	}
}

func TestDaemonBrowserBinPrefersConfiguredPath(t *testing.T) {
	if got := daemonBrowserBin("/opt/chrome", newRootFlags()); got != "/opt/chrome" {
		t.Fatalf("daemon browser bin = %q, want configured path", got)
	}
}

func TestDaemonStatusReportsUnreachableDaemonAsStale(t *testing.T) {
	runtimeDir := t.TempDir()
	runtime := supervisor.Runtime{
		Version: version,
		Network: "unix",
		Address: filepath.Join(runtimeDir, "absent.sock"),
		Token:   "test-token",
	}
	payload, err := json.Marshal(runtime)
	if err != nil {
		t.Fatalf("encode runtime fixture: %v", err)
	}
	if writeErr := os.WriteFile(supervisor.RuntimePath(runtimeDir), payload, 0o600); writeErr != nil {
		t.Fatalf("write runtime fixture: %v", writeErr)
	}

	stdout, stderr, err := executeRootCommand("daemon", "status", "--runtime-dir", runtimeDir)
	if err != nil {
		t.Fatalf("execute daemon status with unreachable daemon: %v\nstderr: %s", err, stderr)
	}
	document := decodeDaemonStatus(t, stdout)
	if document.Status != "stale" {
		t.Fatalf("daemon status = %q, want stale", document.Status)
	}
}
