package processguard_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/oci"
	"github.com/alnah/skixx/internal/processguard"
)

const (
	fakeRuntimeEnv = "PROCESSGUARD_FAKE_RUNTIME"
	fakeRuntimeLog = "PROCESSGUARD_FAKE_RUNTIME_LOG"
	targetEnv      = "PROCESSGUARD_TARGET"
)

func TestMain(m *testing.M) {
	args := os.Args[1:]
	if processguard.IsGuardInvocation(args) {
		if err := processguard.Run(os.Stdin); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if os.Getenv(fakeRuntimeEnv) == "1" && len(args) > 0 &&
		(args[0] == "stop" || args[0] == "rm") {
		logPath := os.Getenv(fakeRuntimeLog)
		//nolint:gosec // Fake runtime log lives under the test temporary directory.
		file, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			os.Exit(2)
		}
		_, _ = fmt.Fprintln(file, strings.Join(args, " "))
		_ = file.Close()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestGuardTargetHelperProcess(t *testing.T) {
	if os.Getenv(targetEnv) != "1" {
		return
	}
	for {
		time.Sleep(time.Hour)
	}
}

type guardMessage struct {
	Action      string `json:"action"`
	Kind        string `json:"kind"`
	PID         int    `json:"pid,omitempty"`
	ContainerID string `json:"container_id,omitempty"`
	RuntimePath string `json:"runtime_path,omitempty"`
	Backend     string `json:"backend,omitempty"`
}

func encodeMessages(t *testing.T, messages ...guardMessage) string {
	t.Helper()
	var builder strings.Builder
	for _, message := range messages {
		line, err := json.Marshal(message)
		if err != nil {
			t.Fatalf("marshal guard message: %v", err)
		}
		builder.Write(line)
		builder.WriteByte('\n')
	}
	return builder.String()
}

func TestGuardInvocation(t *testing.T) {
	if !processguard.IsGuardInvocation(processguard.GuardArgs()) {
		t.Fatal("IsGuardInvocation(GuardArgs()) = false, want true")
	}
	for _, args := range [][]string{
		nil,
		{"daemon"},
		{"daemon", "guard", "extra"},
		{"browser", "engines"},
	} {
		if processguard.IsGuardInvocation(args) {
			t.Fatalf("IsGuardInvocation(%#v) = true, want false", args)
		}
	}
}

func TestRunCleansTrackedPidsAndContainersOnEOF(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "runtime.log")
	t.Setenv(fakeRuntimeEnv, "1")
	t.Setenv(fakeRuntimeLog, logPath)
	tracked := startGuardTarget(t)
	survivor := startGuardTarget(t)

	input := encodeMessages(t,
		guardMessage{Action: "track", Kind: "process", PID: tracked.pid},
		guardMessage{Action: "track", Kind: "process", PID: survivor.pid},
		guardMessage{Action: "untrack", Kind: "process", PID: survivor.pid},
		guardMessage{Action: "track", Kind: "process", PID: tracked.pid},
		guardMessage{Action: "track", Kind: "container", ContainerID: "browser-1",
			RuntimePath: os.Args[0], Backend: string(oci.BackendPodman)},
		guardMessage{Action: "track", Kind: "container", ContainerID: "browser-1",
			RuntimePath: os.Args[0], Backend: string(oci.BackendPodman)},
		guardMessage{Action: "untrack", Kind: "container", ContainerID: "browser-1"},
		guardMessage{Action: "track", Kind: "container", ContainerID: "dropped-1",
			RuntimePath: os.Args[0], Backend: string(oci.BackendDocker)},
		guardMessage{Action: "untrack", Kind: "container", ContainerID: "dropped-1"},
		guardMessage{Action: "bogus", Kind: "process", PID: tracked.pid},
		guardMessage{Action: "track", Kind: "process", PID: 0},
		guardMessage{Action: "track", Kind: "container", ContainerID: ""},
	)
	if err := processguard.Run(strings.NewReader(input)); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	tracked.waitGone(t)
	if !testProcessAlive(survivor.pid) {
		t.Fatal("untracked process died after guard cleanup")
	}
	raw, err := os.ReadFile(logPath) //nolint:gosec // Fake runtime log lives under the test temporary directory.
	if err != nil {
		t.Fatalf("read fake runtime log: %v", err)
	}
	logText := string(raw)
	for _, want := range []string{
		"stop --time 10 browser-1",
		"rm browser-1",
	} {
		if !strings.Contains(logText, want) {
			t.Fatalf("runtime log = %q, missing %q", logText, want)
		}
	}
	if strings.Contains(logText, "dropped-1") {
		t.Fatalf("runtime log = %q, contains untracked container", logText)
	}
}

func TestRunReturnsReaderErrorAfterCleanup(t *testing.T) {
	target := startGuardTarget(t)
	input := strings.NewReader(encodeMessages(t,
		guardMessage{Action: "track", Kind: "process", PID: target.pid},
	))
	err := processguard.Run(io.MultiReader(input, errorReader{}))
	if err == nil {
		t.Fatal("Run(reader error) error = nil, want error")
	}
	target.waitGone(t)
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) {
	return 0, errors.New("read failed")
}

func TestClientKillsTrackedProcessOnClose(t *testing.T) {
	target := startGuardTarget(t)
	client, err := processguard.Start(os.Args[0], processguard.GuardArgs()...)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	client.TrackProcess(target.pid)
	client.TrackProcess(0)
	client.TrackProcess(-1)
	client.UntrackProcess(999999)
	if err := client.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if err := client.Close(); err != nil {
		t.Fatalf("Close(second) error = %v", err)
	}
	target.waitGone(t)
}

func TestClientUntracksProcessAndContainer(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "runtime.log")
	t.Setenv(fakeRuntimeEnv, "1")
	t.Setenv(fakeRuntimeLog, logPath)
	survivor := startGuardTarget(t)
	client, err := processguard.Start(os.Args[0], processguard.GuardArgs()...)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	client.TrackProcess(survivor.pid)
	client.UntrackProcess(survivor.pid)
	client.TrackContainer("dropped-1", os.Args[0], oci.BackendDocker)
	client.UntrackContainer("dropped-1")
	client.TrackContainer("browser-1", os.Args[0], oci.BackendPodman)
	if closeErr := client.Close(); closeErr != nil {
		t.Fatalf("Close() error = %v", closeErr)
	}
	if !testProcessAlive(survivor.pid) {
		t.Fatal("untracked process died after client close")
	}
	raw, err := os.ReadFile(logPath) //nolint:gosec // Fake runtime log lives under the test temporary directory.
	if err != nil {
		t.Fatalf("read fake runtime log: %v", err)
	}
	logText := string(raw)
	if !strings.Contains(logText, "stop --time 10 browser-1") ||
		!strings.Contains(logText, "rm browser-1") {
		t.Fatalf("runtime log = %q, missing browser cleanup", logText)
	}
	if strings.Contains(logText, "dropped-1") {
		t.Fatalf("runtime log = %q, contains untracked container", logText)
	}
}

func TestRunIgnoresInvalidContainerMessages(t *testing.T) {
	t.Run("malformed and unknown", func(t *testing.T) {
		var input strings.Builder
		input.WriteString("not-json\n")
		input.WriteString("{}\n")
		input.WriteString(encodeMessages(t,
			guardMessage{Action: "track", Kind: "container", ContainerID: "missing-runtime",
				Backend: string(oci.BackendPodman)},
			guardMessage{Action: "track", Kind: "container", ContainerID: "bad-backend",
				RuntimePath: os.Args[0], Backend: "invalid"},
			guardMessage{Action: "track", Kind: "container", ContainerID: "line\nbreak",
				RuntimePath: os.Args[0], Backend: string(oci.BackendPodman)},
			guardMessage{Action: "track", Kind: "container", ContainerID: strings.Repeat("x", 257),
				RuntimePath: os.Args[0], Backend: string(oci.BackendPodman)},
			guardMessage{Action: "untrack", Kind: "container", ContainerID: "unknown"},
			guardMessage{Action: "track", Kind: "process", PID: os.Getpid()},
			guardMessage{Action: "untrack", Kind: "process", PID: 999999},
		))
		if err := processguard.Run(strings.NewReader(input.String())); err != nil {
			t.Fatalf("Run(invalid messages) error = %v", err)
		}
	})
	t.Run("empty reader", func(t *testing.T) {
		if err := processguard.Run(strings.NewReader("")); err != nil {
			t.Fatalf("Run(empty) error = %v", err)
		}
	})
}

func TestClientNilAndInvalidInputs(t *testing.T) {
	var nilClient *processguard.Client
	nilClient.TrackProcess(123)
	nilClient.UntrackProcess(123)
	nilClient.TrackContainer("id", os.Args[0], oci.BackendPodman)
	nilClient.UntrackContainer("id")
	if err := nilClient.Close(); err != nil {
		t.Fatalf("nil Close() error = %v", err)
	}
	if client, err := processguard.Start(""); err == nil || client != nil {
		t.Fatalf("Start(empty) = (%v, %v), want error", client, err)
	}
	client, err := processguard.Start(os.Args[0], processguard.GuardArgs()...)
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	client.TrackProcess(os.Getpid())
	client.UntrackProcess(0)
	client.TrackContainer("", os.Args[0], oci.BackendPodman)
	client.TrackContainer("id", "", oci.BackendPodman)
	client.UntrackContainer("")
	if err := client.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	client.TrackProcess(1234)
	client.TrackContainer("id", os.Args[0], oci.BackendPodman)
}

func TestClientStartRejectsUnavailableExecutable(t *testing.T) {
	client, err := processguard.Start(filepath.Join(t.TempDir(), "missing-guard"))
	if err == nil || client != nil {
		t.Fatalf("Start(missing) = (%v, %v), want error", client, err)
	}
}

type guardTarget struct {
	pid  int
	cmd  *exec.Cmd
	done chan struct{}
}

func startGuardTarget(t *testing.T) *guardTarget {
	t.Helper()
	//nolint:gosec // The test binary path comes from os.Args and the selector is fixed.
	cmd := exec.CommandContext(context.Background(), os.Args[0], "-test.run=^TestGuardTargetHelperProcess$")
	cmd.Env = append(os.Environ(), targetEnv+"=1")
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	configureGuardTestTarget(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start guard target: %v", err)
	}
	target := &guardTarget{pid: cmd.Process.Pid, cmd: cmd, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(target.done)
	}()
	t.Cleanup(func() {
		select {
		case <-target.done:
			return
		default:
		}
		killGuardTestTarget(target.pid)
		select {
		case <-target.done:
		case <-time.After(5 * time.Second):
		}
	})
	return target
}

func (target *guardTarget) waitGone(t *testing.T) {
	t.Helper()
	select {
	case <-target.done:
	case <-time.After(5 * time.Second):
		t.Fatalf("process %d did not exit", target.pid)
	}
}
