package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/supervisor"
)

func TestStartDaemonProcessStartsAndReleasesCommand(t *testing.T) {
	previous := daemonCommandBuilder
	t.Cleanup(func() { daemonCommandBuilder = previous })
	daemonCommandBuilder = func(ctx context.Context, _ supervisor.DaemonSpec) (*exec.Cmd, error) {
		//nolint:gosec // Test starts the current test binary with a no-op test filter.
		return exec.CommandContext(ctx, os.Args[0], "-test.run=^$"), nil
	}

	if err := startDaemonProcess(context.Background(), supervisor.DaemonSpec{}); err != nil {
		t.Fatalf("startDaemonProcess() error = %v, want nil", err)
	}
}

func TestStartDaemonProcessReturnsCommandError(t *testing.T) {
	previous := daemonCommandBuilder
	t.Cleanup(func() { daemonCommandBuilder = previous })
	want := errors.New("command failed")
	daemonCommandBuilder = func(context.Context, supervisor.DaemonSpec) (*exec.Cmd, error) {
		return nil, want
	}

	err := startDaemonProcess(context.Background(), supervisor.DaemonSpec{})
	if !errors.Is(err, want) {
		t.Fatalf("startDaemonProcess() error = %v, want %v", err, want)
	}
}

func TestStartDaemonProcessReportsStartError(t *testing.T) {
	previous := daemonCommandBuilder
	t.Cleanup(func() { daemonCommandBuilder = previous })
	daemonCommandBuilder = func(ctx context.Context, _ supervisor.DaemonSpec) (*exec.Cmd, error) {
		//nolint:gosec // Test starts a deliberately missing binary to force a start error.
		return exec.CommandContext(ctx, filepath.Join(t.TempDir(), "missing-binary")), nil
	}

	err := startDaemonProcess(context.Background(), supervisor.DaemonSpec{})
	if err == nil || !strings.Contains(err.Error(), "start daemon process") {
		t.Fatalf("startDaemonProcess() error = %v, want start failure", err)
	}
}
