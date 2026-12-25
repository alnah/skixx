package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	moliStartupTimeout = 30 * time.Second
	moliProbeTimeout   = 500 * time.Millisecond
	moliProbeInterval  = 50 * time.Millisecond
)

// moliLauncher launches one owned Moli serve process on loopback.
type moliLauncher struct {
	guard ProcessGuard
}

// LaunchBrowser starts `moli serve` with lazy layout and resources enabled.
func (launcher moliLauncher) LaunchBrowser(ctx context.Context, request LaunchRequest) (LaunchResult, error) {
	if err := ctx.Err(); err != nil {
		return LaunchResult{}, err
	}
	binary, err := resolveMoliBinary(request.BrowserBin)
	if err != nil {
		return LaunchResult{}, err
	}
	if strings.TrimSpace(request.DataDir) == "" {
		return LaunchResult{}, errors.New("launch moli: data directory is empty")
	}
	if mkdirErr := os.MkdirAll(request.DataDir, 0o700); mkdirErr != nil {
		return LaunchResult{}, fmt.Errorf("create moli profile directory: %w", mkdirErr)
	}
	port, err := reserveMoliPort(ctx)
	if err != nil {
		return LaunchResult{}, fmt.Errorf("%w: reserve moli port: %w", ErrEngineUnavailable, err)
	}
	//nolint:gosec // Moli binary is resolved and validated before launch.
	command := exec.CommandContext(context.WithoutCancel(ctx), binary, moliServeArgs(request.DataDir, port)...)
	command.SysProcAttr = browserSysProcAttr()
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if startErr := command.Start(); startErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return LaunchResult{}, ctxErr
		}
		return LaunchResult{}, fmt.Errorf("%w: start moli: %w", ErrEngineUnavailable, startErr)
	}
	pid := command.Process.Pid
	untrack := trackBrowserProcess(launcher.guard, pid)
	waitCh := make(chan error, 1)
	go func() {
		waitErr := command.Wait()
		untrack()
		waitCh <- waitErr
	}()
	debugURL, err := waitForMoliReady(ctx, port, waitCh)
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

func resolveMoliBinary(configured string) (string, error) {
	path := strings.TrimSpace(configured)
	if path == "" {
		path = strings.TrimSpace(os.Getenv("SKIXX_BROWSER_BIN"))
	}
	if path == "" {
		resolved, err := exec.LookPath("moli")
		if err != nil {
			return "", fmt.Errorf("resolve moli binary: %w: %w", ErrEngineNotInstalled, err)
		}
		return resolved, nil
	}
	info, err := os.Stat(path) //nolint:gosec // Moli binary path is operator-configured or resolved from PATH.
	if err != nil {
		resolved, lookErr := exec.LookPath(path)
		if lookErr != nil {
			return "", fmt.Errorf("resolve moli binary %q: %w: %w", path, ErrEngineNotInstalled, err)
		}
		path = resolved
		info, err = os.Stat(path) //nolint:gosec // Moli binary path is operator-configured or resolved from PATH.
	}
	if err != nil {
		return "", fmt.Errorf("resolve moli binary %q: %w: %w", path, ErrEngineNotInstalled, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("resolve moli binary %q is a directory: %w", path, ErrEngineNotInstalled)
	}
	return path, nil
}

func reserveMoliPort(ctx context.Context) (int, error) {
	return reserveLoopbackPort(ctx)
}

func reserveLoopbackPort(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = listener.Close() }()
	address, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("listener address is not TCP")
	}
	return address.Port, nil
}

func moliServeArgs(dataDir string, port int) []string {
	return []string{
		"serve",
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(port),
		"--lazy",
		"--resource",
		"--profile-dir", dataDir,
	}
}

func waitForMoliReady(ctx context.Context, port int, waitCh <-chan error) (string, error) {
	readyCtx, cancel := context.WithTimeout(ctx, moliStartupTimeout)
	defer cancel()
	endpoint := "http://127.0.0.1:" + strconv.Itoa(port) + "/json/version"
	client := &http.Client{Timeout: moliProbeTimeout}
	var lastErr error
	for {
		select {
		case exitErr := <-waitCh:
			return "", moliExitBeforeReadyError(exitErr)
		default:
		}
		debugURL, err := fetchMoliDebugURL(readyCtx, client, endpoint)
		if err == nil {
			return debugURL, nil
		}
		lastErr = err
		select {
		case <-readyCtx.Done():
			if ctxErr := ctx.Err(); ctxErr != nil {
				return "", fmt.Errorf("%w: %w", ErrEngineUnavailable, ctxErr)
			}
			return "", fmt.Errorf("%w: wait for Moli CDP: %w", ErrEngineUnavailable, lastErr)
		case exitErr := <-waitCh:
			return "", moliExitBeforeReadyError(exitErr)
		case <-time.After(moliProbeInterval):
		}
	}
}

func moliExitBeforeReadyError(exitErr error) error {
	if exitErr == nil {
		exitErr = errors.New("process exited")
	}
	return fmt.Errorf("%w: Moli exited before ready: %w", ErrEngineUnavailable, exitErr)
}

func fetchMoliDebugURL(ctx context.Context, client *http.Client, endpoint string) (string, error) {
	return fetchDebuggerURL(ctx, client, endpoint, "moli")
}

func fetchDebuggerURL(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	label string,
) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", fmt.Errorf("%s version status %d", label, response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxDebuggerVersionBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxDebuggerVersionBytes {
		return "", fmt.Errorf("%s version response exceeds %d bytes", label, maxDebuggerVersionBytes)
	}
	var payload struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", err
	}
	debugURL := strings.TrimSpace(payload.WebSocketDebuggerURL)
	if debugURL == "" {
		return "", fmt.Errorf("%s version missing webSocketDebuggerUrl", label)
	}
	if !strings.HasPrefix(debugURL, "ws://") && !strings.HasPrefix(debugURL, "wss://") {
		return "", fmt.Errorf("unsupported %s CDP URL %q", label, debugURL)
	}
	parsedURL, parseErr := url.Parse(debugURL)
	if parseErr != nil {
		return "", fmt.Errorf("parse %s CDP URL %q: %w", label, debugURL, parseErr)
	}
	if parsedURL.Path == "" || parsedURL.Path == "/" {
		parsedURL.Path = "/devtools/browser/"
	}
	return parsedURL.String(), nil
}
