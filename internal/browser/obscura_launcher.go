package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	obscuraStartupTimeout       = 30 * time.Second
	obscuraReadyPollInterval    = 50 * time.Millisecond
	obscuraReadyFileMaxBytes    = 64 * 1024
	obscuraReadyFileName        = "obscura-ready.json"
	obscuraDefaultWebSocketPath = "/devtools/browser"
)

var (
	errObscuraNotReady = errors.New("obscura ready file missing")
	errObscuraReadyPID = errors.New("obscura ready file pid mismatch")
)

// obscuraLauncher launches one owned stateless Obscura serve process on loopback.
type obscuraLauncher struct {
	allowPrivateNetwork bool
	proxyURL            string
	guard               ProcessGuard
}

// LaunchBrowser starts `obscura serve` with stealth, storage, and ready file.
func (launcher obscuraLauncher) LaunchBrowser(
	ctx context.Context,
	request LaunchRequest,
) (LaunchResult, error) {
	if err := ctx.Err(); err != nil {
		return LaunchResult{}, err
	}
	binary, err := resolveObscuraBinary(request.BrowserBin)
	if err != nil {
		return LaunchResult{}, err
	}
	if strings.TrimSpace(request.DataDir) == "" {
		return LaunchResult{}, errors.New("launch obscura: data directory is empty")
	}
	if mkdirErr := os.MkdirAll(request.DataDir, 0o700); mkdirErr != nil {
		return LaunchResult{}, fmt.Errorf("create obscura storage directory: %w", mkdirErr)
	}
	readyFile := filepath.Join(request.DataDir, obscuraReadyFileName)
	if removeErr := os.Remove(readyFile); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
		return LaunchResult{}, fmt.Errorf("remove stale obscura ready file: %w", removeErr)
	}
	port, err := reserveLoopbackPort(ctx)
	if err != nil {
		return LaunchResult{}, fmt.Errorf("%w: reserve obscura port: %w", ErrEngineUnavailable, err)
	}
	//nolint:gosec // Obscura binary is resolved and validated before launch.
	command := exec.CommandContext(
		context.WithoutCancel(ctx),
		binary,
		obscuraServeArgs(
			request.DataDir,
			readyFile,
			port,
			launcher.proxyURL,
			launcher.allowPrivateNetwork,
		)...,
	)
	command.SysProcAttr = browserSysProcAttr()
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if startErr := command.Start(); startErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return LaunchResult{}, ctxErr
		}
		return LaunchResult{}, fmt.Errorf("%w: start obscura: %w", ErrEngineUnavailable, startErr)
	}
	pid := command.Process.Pid
	untrack := trackBrowserProcess(launcher.guard, pid)
	waitCh := make(chan error, 1)
	go func() {
		waitErr := command.Wait()
		untrack()
		waitCh <- waitErr
	}()
	debugURL, err := waitForObscuraReady(ctx, readyFile, pid, waitCh)
	if err != nil {
		untrack()
		_ = DefaultTerminateProcess(pid)
		if command.Process != nil {
			_ = command.Process.Kill()
		}
		return LaunchResult{}, err
	}
	return LaunchResult{
		DebugURL:   debugURL,
		BrowserPID: pid,
		Isolation:  IsolationHost,
	}, nil
}

func resolveObscuraBinary(configured string) (string, error) {
	path := strings.TrimSpace(configured)
	if path == "" {
		path = strings.TrimSpace(os.Getenv("SKIXX_BROWSER_BIN"))
	}
	if path == "" {
		resolved, err := exec.LookPath("obscura")
		if err != nil {
			return "", fmt.Errorf("resolve obscura binary: %w: %w", ErrEngineNotInstalled, err)
		}
		return resolved, nil
	}
	info, err := os.Stat(path) //nolint:gosec // Obscura binary path is operator-configured or resolved from PATH.
	if err != nil {
		resolved, lookErr := exec.LookPath(path)
		if lookErr != nil {
			return "", fmt.Errorf("resolve obscura binary %q: %w: %w", path, ErrEngineNotInstalled, err)
		}
		path = resolved
		info, err = os.Stat(path) //nolint:gosec // Obscura binary path is operator-configured or resolved from PATH.
	}
	if err != nil {
		return "", fmt.Errorf("resolve obscura binary %q: %w: %w", path, ErrEngineNotInstalled, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("resolve obscura binary %q is a directory: %w", path, ErrEngineNotInstalled)
	}
	return path, nil
}

func obscuraServeArgs(
	dataDir string,
	readyFile string,
	port int,
	proxyURL string,
	allowPrivateNetwork bool,
) []string {
	args := []string{
		"serve",
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"--stealth",
		"--storage-dir", dataDir,
		"--ready-file", readyFile,
	}
	if strings.TrimSpace(proxyURL) != "" {
		args = append(args, "--proxy", strings.TrimSpace(proxyURL))
	}
	if allowPrivateNetwork {
		args = append(args, "--allow-private-network")
	}
	return args
}

func waitForObscuraReady(
	ctx context.Context,
	readyFile string,
	pid int,
	waitCh <-chan error,
) (string, error) {
	readyCtx, cancel := context.WithTimeout(ctx, obscuraStartupTimeout)
	defer cancel()
	var lastErr error
	for {
		select {
		case exitErr := <-waitCh:
			return "", obscuraExitBeforeReadyError(exitErr)
		default:
		}
		debugURL, err := readObscuraReady(readyFile, pid)
		if err == nil {
			return debugURL, nil
		}
		if !errors.Is(err, errObscuraNotReady) {
			return "", fmt.Errorf("%w: %w", ErrEngineUnavailable, err)
		}
		lastErr = err
		select {
		case <-readyCtx.Done():
			if ctxErr := ctx.Err(); ctxErr != nil {
				return "", fmt.Errorf("%w: %w", ErrEngineUnavailable, ctxErr)
			}
			return "", fmt.Errorf("%w: wait for Obscura ready file: %w", ErrEngineUnavailable, lastErr)
		case exitErr := <-waitCh:
			return "", obscuraExitBeforeReadyError(exitErr)
		case <-time.After(obscuraReadyPollInterval):
		}
	}
}

func readObscuraReady(readyFile string, pid int) (string, error) {
	data, err := os.ReadFile(readyFile) //nolint:gosec // Ready file path lives under the owned Obscura profile.
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", errObscuraNotReady
		}
		return "", fmt.Errorf("read Obscura ready file: %w", err)
	}
	if len(data) > obscuraReadyFileMaxBytes {
		return "", fmt.Errorf("obscura ready file exceeds %d bytes", obscuraReadyFileMaxBytes)
	}
	var record struct {
		PID           int    `json:"pid"`
		Host          string `json:"host"`
		Port          int    `json:"port"`
		WebSocketPath string `json:"websocket_path"`
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return "", fmt.Errorf("decode Obscura ready file: %w", err)
	}
	if record.PID != pid {
		return "", fmt.Errorf("%w: ready file pid %d, want %d", errObscuraReadyPID, record.PID, pid)
	}
	host := strings.TrimSpace(record.Host)
	if !strings.EqualFold(host, "localhost") && !isLoopbackHost(host) {
		return "", fmt.Errorf("obscura ready file host %q is not loopback", host)
	}
	if record.Port < 1 || record.Port > 65535 {
		return "", fmt.Errorf("obscura ready file port %d is invalid", record.Port)
	}
	path := strings.TrimSpace(record.WebSocketPath)
	if path == "" {
		path = obscuraDefaultWebSocketPath
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	address := net.JoinHostPort(host, strconv.Itoa(record.Port))
	return "ws://" + address + path, nil
}

func obscuraExitBeforeReadyError(exitErr error) error {
	if exitErr == nil {
		exitErr = errors.New("process exited")
	}
	return fmt.Errorf("%w: Obscura exited before ready: %w", ErrEngineUnavailable, exitErr)
}
