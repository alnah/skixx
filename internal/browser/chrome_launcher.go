package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const chromeStartupTimeout = 30 * time.Second

// chromeLauncher launches one owned Chrome process on loopback.
type chromeLauncher struct {
	proxyURL string
	guard    ProcessGuard
}

// LaunchBrowser starts Chrome with a reserved loopback debugging port and waits
// for its /json/version endpoint to publish the CDP WebSocket URL.
func (launcher chromeLauncher) LaunchBrowser(
	ctx context.Context,
	request LaunchRequest,
) (LaunchResult, error) {
	if err := ctx.Err(); err != nil {
		return LaunchResult{}, err
	}
	binary := strings.TrimSpace(resolvedBrowserBin(request.BrowserBin))
	if binary == "" {
		return LaunchResult{}, fmt.Errorf("resolve browser binary: %w", ErrBrowserMissing)
	}
	if err := validateBrowserBin(binary); err != nil {
		return LaunchResult{}, err
	}
	if strings.TrimSpace(request.DataDir) == "" {
		return LaunchResult{}, errors.New("launch browser: data directory is empty")
	}
	if err := os.MkdirAll(request.DataDir, 0o750); err != nil {
		return LaunchResult{}, fmt.Errorf("create browser data directory: %w", err)
	}
	port, err := reserveLoopbackPort(ctx)
	if err != nil {
		return LaunchResult{}, fmt.Errorf("launch browser: %w: reserve CDP port: %w", ErrBrowserMissing, err)
	}
	//nolint:gosec // Chrome binary is resolved and validated before launch.
	command := exec.CommandContext(
		context.WithoutCancel(ctx),
		binary,
		chromeArgs(request, port, launcher.proxyURL)...,
	)
	command.SysProcAttr = browserSysProcAttr()
	command.Stdout = io.Discard
	stderr := &processOutputTail{}
	command.Stderr = stderr
	if startErr := command.Start(); startErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return LaunchResult{}, ctxErr
		}
		return LaunchResult{}, fmt.Errorf("launch browser: %w: %w", ErrBrowserMissing, startErr)
	}
	pid := command.Process.Pid
	untrack := trackBrowserProcess(launcher.guard, pid)
	waitCh := make(chan error, 1)
	go func() {
		waitErr := command.Wait()
		untrack()
		waitCh <- waitErr
	}()
	debugURL, err := waitForChromeReady(ctx, port, waitCh, stderr)
	if err != nil {
		untrack()
		_ = DefaultTerminateProcess(pid)
		if command.Process != nil {
			_ = command.Process.Kill()
		}
		return LaunchResult{}, err
	}
	return LaunchResult{
		DebugURL:    debugURL,
		BrowserPID:  pid,
		Isolation:   IsolationHost,
		diagnostics: stderr,
	}, nil
}

func chromeArgs(request LaunchRequest, port int, proxyURL string) []string {
	args := []string{
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--use-mock-keychain",
		"--user-data-dir=" + request.DataDir,
		"--remote-debugging-address=127.0.0.1",
		"--remote-debugging-port=" + strconv.Itoa(port),
	}
	if !request.Show {
		args = append(args, "--headless=new")
	}
	if request.NoSandbox || os.Getenv("ROD_NO_SANDBOX") == "1" {
		args = append(args, "--no-sandbox")
	}
	if proxy := strings.TrimSpace(proxyURL); proxy != "" {
		args = append(args, "--proxy-server="+proxy)
	}
	return args
}

func waitForChromeReady(
	ctx context.Context,
	port int,
	waitCh <-chan error,
	stderr *processOutputTail,
) (string, error) {
	readyCtx, cancel := context.WithTimeout(ctx, chromeStartupTimeout)
	defer cancel()
	endpoint := "http://127.0.0.1:" + strconv.Itoa(port) + "/json/version"
	client := &http.Client{Timeout: moliProbeTimeout}
	var lastErr error
	for {
		select {
		case exitErr := <-waitCh:
			return "", chromeExitBeforeReadyError(exitErr, stderr.String())
		default:
		}
		debugURL, err := fetchDebuggerURL(readyCtx, client, endpoint, "chrome")
		if err == nil {
			return debugURL, nil
		}
		lastErr = err
		select {
		case <-readyCtx.Done():
			if ctxErr := ctx.Err(); ctxErr != nil {
				return "", fmt.Errorf("%w: %w", ErrEngineUnavailable, ctxErr)
			}
			return "", appendChromeDiagnostics(
				fmt.Errorf("%w: wait for Chrome CDP: %w", ErrEngineUnavailable, lastErr),
				stderr.String(),
				true,
			)
		case exitErr := <-waitCh:
			return "", chromeExitBeforeReadyError(exitErr, stderr.String())
		case <-time.After(moliProbeInterval):
		}
	}
}

func chromeExitBeforeReadyError(exitErr error, output string) error {
	if exitErr == nil {
		exitErr = errors.New("process exited")
	}
	return appendChromeDiagnostics(
		fmt.Errorf("%w: Chrome exited before ready: %w", ErrBrowserMissing, exitErr),
		output,
		true,
	)
}
