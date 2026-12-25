package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/supervisor"
)

type commandResult struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
	Duration time.Duration
}

type commandRunner struct {
	skixx      string
	configPath string
	workDir    string
	env        []string
	timeout    time.Duration
}

func (runner commandRunner) run(ctx context.Context, args ...string) (commandResult, error) {
	runCtx, cancel := context.WithTimeout(ctx, runner.timeout)
	defer cancel()
	fullArgs := []string{"--config", runner.configPath, "--no-input", "--yes"}
	fullArgs = append(fullArgs, args...)
	//nolint:gosec // skixx path comes from the benchmark CLI and is validated before use.
	command := exec.CommandContext(runCtx, runner.skixx, fullArgs...)
	command.Dir = runner.workDir
	command.Env = append([]string(nil), runner.env...)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	started := time.Now()
	err := command.Run()
	result := commandResult{
		Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), Duration: time.Since(started),
	}
	if err == nil {
		result.ExitCode = 0
		return result, nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		result.ExitCode = exitErr.ExitCode()
		return result, nil
	}
	if ctxErr := runCtx.Err(); ctxErr != nil {
		return result, fmt.Errorf("run skixx %v: %w", args, ctxErr)
	}
	return result, fmt.Errorf("run skixx %v: %w", args, err)
}

type daemonProcess struct {
	cmd        *exec.Cmd
	done       chan struct{}
	waitErr    error
	stdout     bytes.Buffer
	stderr     bytes.Buffer
	pid        int
	runtimeDir string
}

func startDaemonProcess(
	ctx context.Context,
	skixx string,
	configPath string,
	runtimeDir string,
	workDir string,
	env []string,
) (*daemonProcess, time.Duration, error) {
	//nolint:gosec // skixx path is validated by the benchmark entry point.
	command := exec.CommandContext(context.Background(), skixx, "--config", configPath,
		"daemon", "run", "--runtime-dir", runtimeDir)
	command.Dir = workDir
	command.Env = append([]string(nil), env...)
	daemon := &daemonProcess{cmd: command, done: make(chan struct{}), runtimeDir: runtimeDir}
	command.Stdout = &daemon.stdout
	command.Stderr = &daemon.stderr
	started := time.Now()
	if err := command.Start(); err != nil {
		return nil, 0, fmt.Errorf("start benchmark daemon: %w", err)
	}
	daemon.pid = command.Process.Pid
	go func() {
		daemon.waitErr = command.Wait()
		close(daemon.done)
	}()
	deadline := time.Now().Add(30 * time.Second)
	for {
		select {
		case <-daemon.done:
			return nil, time.Since(started), fmt.Errorf(
				"benchmark daemon exited before ready: %w: %s",
				daemon.waitErr, compactOutput(daemon.stderr.Bytes()),
			)
		default:
		}
		if _, err := supervisor.ReadRuntime(runtimeDir); err == nil {
			return daemon, time.Since(started), nil
		}
		if time.Now().After(deadline) {
			_ = command.Process.Kill()
			<-daemon.done
			return nil, time.Since(started), errors.New("wait for benchmark daemon readiness: timeout")
		}
		select {
		case <-ctx.Done():
			_ = command.Process.Kill()
			<-daemon.done
			return nil, time.Since(started), ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func (daemon *daemonProcess) stop(ctx context.Context, runner commandRunner) {
	if daemon == nil {
		return
	}
	stopCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, _ = runner.run(stopCtx, "daemon", "stop", "--runtime-dir", daemon.runtimeDir)
	select {
	case <-daemon.done:
		return
	case <-time.After(5 * time.Second):
	}
	if daemon.cmd.Process != nil {
		_ = daemon.cmd.Process.Kill()
	}
	select {
	case <-daemon.done:
	case <-time.After(5 * time.Second):
	}
}

func writeBenchmarkConfig(path string, engine browser.Engine, binary string) error {
	config := map[string]any{
		"browser": map[string]any{
			"engine": string(engine), "isolation": string(browser.IsolationHost),
			"mode": string(browser.ModeInteractive), "bin": binary,
		},
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("encode benchmark config: %w", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("write benchmark config: %w", err)
	}
	return nil
}

func benchmarkEnvironment(home, tempDir string) []string {
	allowed := map[string]struct{}{
		"PATH": {}, "HOME": {}, "USERPROFILE": {}, "TMPDIR": {}, "TMP": {}, "TEMP": {},
		"LANG": {}, "LC_ALL": {}, "LC_CTYPE": {}, "ROD_NO_SANDBOX": {},
		"SYSTEMROOT": {}, "WINDIR": {}, "COMSPEC": {}, "PATHEXT": {},
		"PROGRAMDATA": {}, "ALLUSERSPROFILE": {}, "PROGRAMFILES": {}, "PROGRAMFILES(X86)": {},
		"COMMONPROGRAMFILES": {}, "COMMONPROGRAMFILES(X86)": {}, "PROGRAMW6432": {},
		"USERNAME": {}, "USERDOMAIN": {}, "COMPUTERNAME": {}, "PROCESSOR_ARCHITECTURE": {},
		"NUMBER_OF_PROCESSORS": {},
	}
	values := make(map[string]string, len(allowed)+4)
	for _, entry := range os.Environ() {
		name, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if _, keep := allowed[strings.ToUpper(name)]; keep {
			values[strings.ToUpper(name)] = value
		}
	}
	values["HOME"] = home
	values["USERPROFILE"] = home
	values["TMPDIR"] = tempDir
	values["TMP"] = tempDir
	values["TEMP"] = tempDir
	values["OBSCURA_ALLOW_PRIVATE_NETWORK"] = "1"
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]string, 0, len(names))
	for _, name := range names {
		result = append(result, name+"="+values[name])
	}
	return result
}

func compactOutput(raw []byte) string {
	text := strings.Join(strings.Fields(string(raw)), " ")
	if len(text) > 500 {
		text = text[:500]
	}
	return text
}

func resolveExecutable(engine browser.Engine, explicit string) (string, error) {
	path := normalizeValue(explicit)
	if path == "" {
		path = defaultEngineBinary(engine)
	}
	if path == "" {
		return "", fmt.Errorf("resolve %s binary: %w", engine, browser.ErrEngineNotInstalled)
	}
	if strings.ContainsAny(path, `/\`) || filepath.IsAbs(path) {
		info, err := os.Stat(path)
		if err != nil {
			return "", fmt.Errorf("stat %s binary %q: %w", engine, path, err)
		}
		if info.IsDir() {
			return "", fmt.Errorf("%s binary %q is a directory", engine, path)
		}
		return path, nil
	}
	resolved, err := exec.LookPath(path)
	if err != nil {
		return "", fmt.Errorf("look up %s binary %q: %w", engine, path, err)
	}
	return resolved, nil
}

func defaultEngineBinary(engine browser.Engine) string {
	candidates := []string{string(engine)}
	if engine == browser.EngineChrome {
		candidates = []string{"google-chrome", "chromium", "chromium-browser", "chrome"}
		if runtime.GOOS == "darwin" {
			candidates = append(candidates, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
		}
	}
	for _, candidate := range candidates {
		if strings.ContainsAny(candidate, `/\`) {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return candidate
			}
			continue
		}
		if resolved, err := exec.LookPath(candidate); err == nil {
			return resolved
		}
	}
	return ""
}

func probeChildVersion(ctx context.Context, binary string) string {
	versionCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	command := exec.CommandContext(versionCtx, binary, "--version")
	output, err := command.CombinedOutput()
	if err != nil {
		return ""
	}
	return normalizeVersion(string(output))
}

func normalizeVersion(raw string) string {
	line := strings.TrimSpace(strings.SplitN(raw, "\n", 2)[0])
	return strings.TrimSpace(line)
}

func binarySize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, fmt.Errorf("stat binary %q: %w", path, err)
	}
	return info.Size(), nil
}

func measureImageSize(ctx context.Context, image string) (*int64, string) {
	if strings.TrimSpace(image) == "" {
		return nil, "no default image"
	}
	for _, tool := range []string{"docker", "podman"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			continue
		}
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		//nolint:gosec // tool is a fixed local container runtime name.
		command := exec.CommandContext(probeCtx, path, "image", "inspect", "--format", "{{.Size}}", image)
		output, runErr := command.Output()
		cancel()
		if runErr != nil {
			continue
		}
		size, parseErr := strconv.ParseInt(strings.TrimSpace(string(output)), 10, 64)
		if parseErr != nil {
			continue
		}
		return &size, ""
	}
	return nil, "container runtime unavailable or image not built"
}
