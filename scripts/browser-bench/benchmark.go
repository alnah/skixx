package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/alnah/skixx/internal/browser"
)

func executeBenchmark(ctx context.Context, opts options) (Report, error) {
	skixx, err := resolveExecutable(browser.EngineMoli, opts.Skixx)
	if err != nil {
		return Report{}, fmt.Errorf("resolve skixx binary: %w", err)
	}
	fixture, err := startFixtureServer(opts.FixtureHost)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = fixture.Close() }()

	report := Report{
		Version:     reportVersion,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Runs:        opts.Runs,
		Isolation:   string(browser.IsolationHost),
		Mode:        string(browser.ModeInteractive),
		Host:        HostInfo{OS: runtime.GOOS, Arch: runtime.GOARCH},
		FixtureHost: opts.FixtureHost,
		Notes: []string{
			"All commands run in host isolation against a local deterministic fixture server.",
			"cold_start_ms measures the first browser start; warm_start_ms measures a warm profile restart " +
				"for persistent engines and repeated rendered fetches for Obscura.",
			"peak_pss_bytes is null when the platform process table does not expose PSS.",
			"Obscura fixture access uses OBSCURA_ALLOW_PRIVATE_NETWORK=1 for the benchmark daemon only.",
			"Direct HTTP web fetch and metadata reject the loopback fixture with egress_blocked by production policy; " +
				"their expected error records that policy check.",
		},
	}
	var errs []error
	for _, engine := range opts.Engines {
		engineReport, engineErr := benchmarkEngine(ctx, opts, skixx, fixture, engine)
		if engineErr != nil {
			engineReport.Engine = string(engine)
			engineReport.Error = engineErr.Error()
			errs = append(errs, fmt.Errorf("benchmark engine %s: %w", engine, engineErr))
		}
		report.Engines = append(report.Engines, engineReport)
	}
	return report, errors.Join(errs...)
}

func benchmarkEngine(
	ctx context.Context,
	opts options,
	skixx string,
	fixture *fixtureServer,
	engine browser.Engine,
) (EngineReport, error) {
	binary, err := resolveExecutable(engine, opts.binaryFor(engine))
	if err != nil {
		return EngineReport{}, err
	}
	size, err := binarySize(binary)
	if err != nil {
		return EngineReport{}, err
	}
	registry := browser.NewEngineRegistry()
	descriptor, err := registry.Descriptor(engine)
	if err != nil {
		return EngineReport{}, err
	}
	imageSize, imageNote := measureImageSize(ctx, descriptor.Image)
	report := EngineReport{
		Engine: string(engine), Version: probeChildVersion(ctx, binary),
		BinarySizeBytes: size, Image: descriptor.Image,
		ImageSizeBytes: imageSize, ImageSizeNote: imageNote,
		Isolation: string(browser.IsolationHost),
	}

	setup, setupErr := prepareEngineRuntime(ctx, opts, skixx, engine, binary)
	if setupErr != nil {
		return report, setupErr
	}
	defer setup.cleanup()
	report.DaemonStartMS = durationMS(setup.daemonStart)
	runner := setup.runner

	persistent := descriptor.Capabilities.PersistentSessions
	if persistent {
		cold, warm, startErr := measurePersistentStarts(ctx, runner, engine)
		if startErr != nil {
			return report, startErr
		}
		report.ColdStartMS = cold
		report.WarmStartMS = warm
	} else {
		cold, warm, startErr := measureStatelessStarts(ctx, runner, opts.Runs, engine, fixture.BaseURL())
		if startErr != nil {
			return report, startErr
		}
		report.ColdStartMS = cold
		report.WarmStartMS = warm
	}

	commands, commandsErr := runEngineCases(ctx, opts, setup, engine, fixture.BaseURL())
	if commandsErr != nil {
		return report, commandsErr
	}
	report.Commands = commands
	if persistent {
		_, _ = runner.run(ctx, "browser", "session", "stop", "--scope", "local", "--engine", string(engine))
	}
	profileRoot := filepath.Join(setup.workDir, ".skixx", "browser")
	profileSize, sizeErr := directorySizeIfPresent(profileRoot)
	if sizeErr != nil {
		return report, sizeErr
	}
	report.ProfileSizeBytes = profileSize
	return report, nil
}

type engineRuntime struct {
	runner      commandRunner
	daemon      *daemonProcess
	daemonStart time.Duration
	workDir     string
	root        string
}

func (runtime engineRuntime) cleanup() {
	if runtime.daemon != nil {
		runtime.daemon.stop(context.Background(), runtime.runner)
	}
	_ = os.RemoveAll(runtime.root)
}

func makeBenchmarkTempRoot() (string, error) {
	parent := ""
	if runtime.GOOS != "windows" {
		if info, err := os.Stat("/tmp"); err == nil && info.IsDir() {
			parent = "/tmp"
		}
	}
	return os.MkdirTemp(parent, "skixxbb-*")
}

func prepareEngineRuntime(
	ctx context.Context,
	opts options,
	skixx string,
	engine browser.Engine,
	binary string,
) (engineRuntime, error) {
	root, err := makeBenchmarkTempRoot()
	if err != nil {
		return engineRuntime{}, fmt.Errorf("create benchmark temp dir: %w", err)
	}
	cleanupRoot := func() { _ = os.RemoveAll(root) }
	home := filepath.Join(root, "home")
	workDir := filepath.Join(root, "work")
	tempDir := filepath.Join(root, "tmp")
	for _, dir := range []string{home, workDir, tempDir} {
		if mkdirErr := os.MkdirAll(dir, 0o700); mkdirErr != nil {
			cleanupRoot()
			return engineRuntime{}, fmt.Errorf("create benchmark directory: %w", mkdirErr)
		}
	}
	configPath := filepath.Join(root, "skixx.json")
	if configErr := writeBenchmarkConfig(configPath, engine, binary); configErr != nil {
		cleanupRoot()
		return engineRuntime{}, configErr
	}
	runtimeDir := filepath.Join(home, ".skixx", "run")
	env := benchmarkEnvironment(home, tempDir)
	daemon, daemonStart, startErr := startDaemonProcess(ctx, skixx, configPath, runtimeDir, workDir, env)
	if startErr != nil {
		cleanupRoot()
		return engineRuntime{}, startErr
	}
	runner := commandRunner{
		skixx: skixx, configPath: configPath, workDir: workDir,
		env: env, timeout: opts.Timeout,
	}
	return engineRuntime{
		runner: runner, daemon: daemon, daemonStart: daemonStart, workDir: workDir, root: root,
	}, nil
}

func runEngineCases(
	ctx context.Context,
	opts options,
	setup engineRuntime,
	engine browser.Engine,
	baseURL string,
) ([]CommandReport, error) {
	artifactDir := filepath.Join(setup.workDir, "artifacts")
	if err := os.MkdirAll(artifactDir, 0o700); err != nil {
		return nil, fmt.Errorf("create benchmark artifact directory: %w", err)
	}
	commands := make([]CommandReport, 0, len(benchmarkPlans(engine)))
	for _, plan := range benchmarkPlans(engine) {
		commandReport, caseErr := benchmarkCase(
			ctx, opts, setup.runner, setup.daemon.pid, engine, plan,
			baseURL, artifactDir, setup.workDir,
		)
		if caseErr != nil {
			return nil, fmt.Errorf("case %s: %w", plan.Name, caseErr)
		}
		commands = append(commands, commandReport)
	}
	return commands, nil
}

func measurePersistentStarts(
	ctx context.Context,
	runner commandRunner,
	engine browser.Engine,
) (float64, float64, error) {
	startArgs := []string{"browser", "session", "start", "--scope", "local", "--engine", string(engine)}
	coldResult, err := runner.run(ctx, startArgs...)
	if err != nil {
		return 0, 0, err
	}
	if coldResult.ExitCode != 0 {
		return 0, 0, commandExitError("cold start", coldResult)
	}
	stopArgs := []string{"browser", "session", "stop", "--scope", "local", "--engine", string(engine)}
	stopResult, err := runner.run(ctx, stopArgs...)
	if err != nil {
		return 0, 0, err
	}
	if stopResult.ExitCode != 0 {
		return 0, 0, commandExitError("warm stop", stopResult)
	}
	warmResult, err := runner.run(ctx, startArgs...)
	if err != nil {
		return 0, 0, err
	}
	if warmResult.ExitCode != 0 {
		return 0, 0, commandExitError("warm start", warmResult)
	}
	return durationMS(coldResult.Duration), durationMS(warmResult.Duration), nil
}

func measureStatelessStarts(
	ctx context.Context,
	runner commandRunner,
	runs int,
	engine browser.Engine,
	baseURL string,
) (float64, float64, error) {
	args := []string{"web", "fetch", "--render", "--engine", string(engine), baseURL + "/spa"}
	coldResult, err := runner.run(ctx, args...)
	if err != nil {
		return 0, 0, err
	}
	if coldResult.ExitCode != 0 {
		return 0, 0, commandExitError("cold stateless start", coldResult)
	}
	warm := make([]float64, 0, runs)
	for range runs {
		result, runErr := runner.run(ctx, args...)
		if runErr != nil {
			return 0, 0, runErr
		}
		if result.ExitCode != 0 {
			return 0, 0, commandExitError("warm stateless start", result)
		}
		warm = append(warm, durationMS(result.Duration))
	}
	return durationMS(coldResult.Duration), percentile(warm, 50), nil
}

func benchmarkCase(
	ctx context.Context,
	opts options,
	runner commandRunner,
	daemonPID int,
	engine browser.Engine,
	plan casePlan,
	baseURL string,
	artifactDir string,
	workDir string,
) (CommandReport, error) {
	_ = workDir
	expectedError := plan.Expected != "success"
	setupPath := caseSetupPath(plan.Name)
	if !expectedError && setupPath != "" {
		pageID, err := openBenchmarkPage(ctx, runner, baseURL+setupPath, engine)
		if err != nil {
			return CommandReport{}, err
		}
		defer closeBenchmarkPage(ctx, runner, pageID, engine)
	}
	runs := make([]commandRun, 0, opts.Runs)
	for index := range opts.Runs {
		artifactPath := ""
		extension := caseArtifactExtension(plan.Name)
		if extension != "" {
			artifactPath = filepath.Join(artifactDir,
				fmt.Sprintf("%s-%d%s", plan.Name, index, extension))
		}
		requiresArtifact := !expectedError && extension != ""
		args := caseArgs(plan.Name, baseURL, artifactPath, index, engine)
		sampler := startProcessSampler(daemonPID, 50*time.Millisecond)
		result, runErr := runner.run(ctx, args...)
		metrics := sampler.Stop()
		if runErr != nil {
			return CommandReport{}, runErr
		}
		run := evaluateRun(result, metrics, plan.Expected, artifactPath, requiresArtifact)
		pageID := ""
		if !expectedError && plan.Name == "browser_page_open" && result.ExitCode == 0 {
			parsed, err := parsePageID(result.Stdout)
			if err != nil {
				run.Matched = false
				run.ErrorCode = "invalid_output"
			} else {
				pageID = parsed
			}
		}
		if pageID != "" {
			closeBenchmarkPage(ctx, runner, pageID, engine)
		}
		runs = append(runs, run)
	}
	return summarizeCommand(plan.Name, plan.Expected, runs), nil
}

func caseSetupPath(name string) string {
	switch name {
	case "browser_accessibility":
		return "/accessibility"
	case "browser_interaction":
		return "/form"
	case "browser_download":
		return "/download"
	default:
		return ""
	}
}

func caseArtifactExtension(name string) string {
	switch name {
	case "browser_screenshot":
		return ".png"
	case "browser_pdf":
		return ".pdf"
	case "browser_download":
		return ".txt"
	default:
		return ""
	}
}

func caseArgs(name, baseURL, artifactPath string, index int, engine browser.Engine) []string {
	engineFlag := string(engine)
	switch name {
	case "web_fetch":
		return []string{"web", "fetch", baseURL + "/static"}
	case "web_fetch_render":
		return []string{"web", "fetch", "--render", "--engine", engineFlag, baseURL + "/spa"}
	case "browser_page_open":
		return []string{"browser", "page", "open",
			baseURL + "/spa?run=" + strconv.Itoa(index), "--engine", engineFlag}
	case "browser_screenshot":
		return []string{"browser", "capture", "screenshot", baseURL + "/screenshot",
			"--output-file", artifactPath, "--engine", engineFlag}
	case "browser_pdf":
		return []string{"browser", "capture", "pdf", baseURL + "/pdf",
			"--output-file", artifactPath, "--engine", engineFlag}
	case "browser_metadata":
		return []string{"browser", "inspect", "metadata", baseURL + "/redirect", "--engine", engineFlag}
	case "browser_accessibility":
		return []string{"browser", "inspect", "accessibility", "--engine", engineFlag}
	case "browser_interaction":
		return []string{"browser", "interact", "click", "#action", "--engine", engineFlag}
	case "browser_download":
		return []string{"browser", "capture", "download", "#download-link",
			"--output-file", artifactPath, "--engine", engineFlag}
	default:
		return nil
	}
}

func evaluateRun(
	result commandResult,
	metrics processMetrics,
	expected string,
	artifactPath string,
	requiresArtifact bool,
) commandRun {
	run := commandRun{
		Duration: result.Duration, PeakRSSBytes: metrics.PeakRSSBytes,
		PeakPSSBytes: metrics.PeakPSSBytes, CPUSeconds: metrics.CPUSeconds,
	}
	if expected == "success" {
		if result.ExitCode != 0 {
			run.ErrorCode = commandErrorCode(result)
			return run
		}
		if !json.Valid(result.Stdout) {
			run.ErrorCode = "invalid_output"
			return run
		}
		if requiresArtifact {
			hash, size, err := hashFile(artifactPath)
			if err != nil {
				run.ErrorCode = "artifact_missing"
				return run
			}
			run.ArtifactSHA256 = hash
			run.ArtifactBytes = size
		}
		run.Matched = true
		run.ErrorCode = "ok"
		return run
	}
	run.ErrorCode = commandErrorCode(result)
	run.Matched = result.ExitCode != 0 && run.ErrorCode == expected
	return run
}

func commandErrorCode(result commandResult) string {
	if code, _, err := parseErrorDocument(result.Stderr); err == nil {
		return code
	}
	if result.ExitCode == 0 {
		return "unexpected_success"
	}
	return "exit_" + strconv.Itoa(result.ExitCode)
}

func commandExitError(label string, result commandResult) error {
	code := commandErrorCode(result)
	return fmt.Errorf("%s failed with %s", label, code)
}

func parsePageID(stdout []byte) (string, error) {
	var document struct {
		Page struct {
			ID string `json:"id"`
		} `json:"page"`
	}
	if err := json.Unmarshal(stdout, &document); err != nil {
		return "", fmt.Errorf("decode page response: %w", err)
	}
	if document.Page.ID == "" {
		return "", errors.New("page response missing id")
	}
	return document.Page.ID, nil
}

const pageCloseSettle = 100 * time.Millisecond

func openBenchmarkPage(
	ctx context.Context,
	runner commandRunner,
	url string,
	engine browser.Engine,
) (string, error) {
	result, err := runner.run(ctx, "browser", "page", "open", url, "--engine", string(engine))
	if err != nil {
		return "", err
	}
	if result.ExitCode != 0 {
		return "", fmt.Errorf("open setup page failed: %s", commandErrorCode(result))
	}
	pageID, err := parsePageID(result.Stdout)
	if err != nil {
		return "", err
	}
	return pageID, nil
}

func closeBenchmarkPage(
	ctx context.Context,
	runner commandRunner,
	pageID string,
	engine browser.Engine,
) {
	if pageID == "" {
		return
	}
	closeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	_, _ = runner.run(closeCtx, "browser", "page", "close", pageID, "--engine", string(engine))
	// Give multi-process engines a brief settle window after target close.
	time.Sleep(pageCloseSettle)
}

func durationMS(duration time.Duration) float64 {
	return float64(duration) / float64(time.Millisecond)
}

func directorySizeIfPresent(root string) (int64, error) {
	if _, err := os.Stat(root); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("stat profile root: %w", err)
	}
	return directorySize(root)
}
