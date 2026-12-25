//go:build !windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
)

func TestParseOptionsDefaultsFixtureHost(t *testing.T) {
	opts, err := parseOptions(nil)
	if err != nil {
		t.Fatalf("parseOptions(defaults) error = %v", err)
	}
	if opts.FixtureHost != "127.0.0.1" {
		t.Fatalf("FixtureHost = %q, want 127.0.0.1", opts.FixtureHost)
	}
}

func TestParseOptionsRejectsEmptyFixtureHost(t *testing.T) {
	if _, err := parseOptions([]string{"--fixture-host", "  "}); err == nil {
		t.Fatal("parseOptions(empty fixture host) error = nil, want failure")
	}
}

func TestRunWithFakeSkixxReportsAllEnginePlans(t *testing.T) {
	binDir := t.TempDir()
	fakeSkixx := filepath.Join(binDir, "skixx")
	fakeBrowser := filepath.Join(binDir, "fake-browser")
	writeExecutable(t, fakeSkixx, fakeSkixxScript)
	writeExecutable(t, fakeBrowser, "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then printf 'fake 1.0\\n'; fi\nexit 0\n")
	t.Setenv("PATH", binDir+":/bin")
	output := filepath.Join(t.TempDir(), "report.json")
	var stdout bytes.Buffer
	err := run([]string{
		"--skixx", fakeSkixx,
		"--engines", "moli,obscura",
		"--runs", "1",
		"--moli-bin", fakeBrowser,
		"--obscura-bin", fakeBrowser,
		"--output", output,
	}, &stdout)
	if err != nil {
		t.Fatalf("run(fake benchmark) error = %v", err)
	}
	raw, err := os.ReadFile(output) //nolint:gosec // Test reads report under t.TempDir.
	if err != nil {
		t.Fatalf("read benchmark report: %v", err)
	}
	var report Report
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("decode benchmark report: %v", err)
	}
	if report.Version != reportVersion || report.Runs != 1 || len(report.Engines) != 2 {
		t.Fatalf("report header = %#v", report)
	}
	for _, engine := range report.Engines {
		assertFakeEngineReport(t, engine)
	}
}

func assertFakeEngineReport(t *testing.T, engine EngineReport) {
	t.Helper()
	if engine.Error != "" || engine.Version != "fake 1.0" || engine.BinarySizeBytes <= 0 {
		t.Fatalf("engine report = %#v, want healthy fake engine", engine)
	}
	if engine.DaemonStartMS < 0 || engine.ColdStartMS < 0 || engine.WarmStartMS < 0 {
		t.Fatalf("engine timings = %#v, want non-negative", engine)
	}
	if len(engine.Commands) != len(benchmarkPlans(browser.Engine(engine.Engine))) {
		t.Fatalf("engine %s commands = %d, want plan count", engine.Engine, len(engine.Commands))
	}
	for _, command := range engine.Commands {
		if command.SuccessRate != 1 {
			t.Fatalf("engine %s command %s = %#v, want full success", engine.Engine, command.Name, command)
		}
		if command.ErrorCodes == nil {
			t.Fatalf("engine %s command %s error codes missing", engine.Engine, command.Name)
		}
	}
}

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	//nolint:gosec // Test fixture must be executable to run as a fake CLI.
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		t.Fatalf("write fake executable %s: %v", path, err)
	}
}

const fakeSkixxScript = `#!/bin/sh
runtime=""
output=""
want_runtime=0
want_output=0
for arg in "$@"; do
  if [ "$want_runtime" = 1 ]; then runtime="$arg"; want_runtime=0; fi
  if [ "$want_output" = 1 ]; then output="$arg"; want_output=0; fi
  case "$arg" in
    --runtime-dir) want_runtime=1 ;;
    --output-file) want_output=1 ;;
  esac
done
all=" $* "
case "$all" in
  *" daemon run "*)
    mkdir -p "$runtime"
    printf '{"address":"http://127.0.0.1:1","token":"fake-token"}\n' > "$runtime/daemon.json"
    while [ -f "$runtime/daemon.json" ]; do sleep 0.02; done
    exit 0
    ;;
  *" daemon stop "*)
    rm -f "$runtime/daemon.json"
    exit 0
    ;;
esac
case "$all" in
  *" obscura "*)
    case "$all" in
      *" browser page open "*|*" browser inspect metadata "*|*" browser inspect accessibility "*)
        printf '{"type":"error","error":{"code":"browser_capability_unsupported","message":"no"}}\n' >&2
        exit 2
        ;;
      *" browser interact "*|*" browser capture download "*)
        printf '{"type":"error","error":{"code":"browser_capability_unsupported","message":"no"}}\n' >&2
        exit 2
        ;;
    esac
    ;;
esac
case "$all" in
  *" web fetch --render "*)
    printf '{"type":"content_pack","items":[{"text":"SPA rendered content"}]}\n'
    ;;
  *" web fetch "*|*" browser inspect metadata "*)
    printf '{"type":"error","error":{"code":"egress_blocked","message":"blocked"}}\n' >&2
    exit 5
    ;;
  *" browser page open "*)
    printf '{"type":"browser_page","page":{"id":"page-1"}}\n'
    ;;
  *" browser capture screenshot "*|*" browser capture pdf "*|*" browser capture download "*)
    if [ -n "$output" ]; then printf 'artifact' > "$output"; fi
    printf '{"type":"artifact"}\n'
    ;;
  *)
    printf '{"type":"ok"}\n'
    ;;
esac
`

func TestHelperErrorAndEdgePaths(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "browser-bin")
	moliBinary := filepath.Join(dir, "moli")
	writeExecutable(t, binary, "#!/bin/sh\nexit 0\n")
	writeExecutable(t, moliBinary, "#!/bin/sh\nexit 0\n")
	t.Setenv("PATH", dir+":/bin")

	if got, err := resolveExecutable(browser.EngineMoli, binary); err != nil || got != binary {
		t.Fatalf("resolveExecutable(explicit) = %q, %v", got, err)
	}
	if _, err := resolveExecutable(browser.EngineMoli, dir); err == nil {
		t.Fatal("resolveExecutable(directory) error = nil, want failure")
	}
	if _, err := resolveExecutable(browser.EngineMoli, filepath.Join(dir, "missing")); err == nil {
		t.Fatal("resolveExecutable(missing) error = nil, want failure")
	}
	if got := defaultEngineBinary(browser.EngineMoli); got != moliBinary {
		t.Fatalf("defaultEngineBinary(moli) = %q, want %q", got, moliBinary)
	}
	if got := defaultEngineBinary(browser.Engine("unknown")); got != "" {
		t.Fatalf("defaultEngineBinary(unknown) = %q, want empty", got)
	}
	if got := optsBinaryForTest(); got != "" {
		t.Fatalf("binaryFor(unknown) = %q, want empty", got)
	}
	if got := compactOutput([]byte("  a\n b\tc  ")); got != "a b c" {
		t.Fatalf("compactOutput() = %q", got)
	}
	if err := commandExitError("test", commandResult{
		ExitCode: 5, Stderr: []byte(`{"type":"error","error":{"code":"egress_blocked"}}`),
	}); err == nil || !strings.Contains(err.Error(), "egress_blocked") {
		t.Fatalf("commandExitError() = %v, want egress_blocked", err)
	}
	if _, err := parsePageID([]byte(`not json`)); err == nil {
		t.Fatal("parsePageID(invalid) error = nil, want failure")
	}
	if _, err := parsePageID([]byte(`{"page":{}}`)); err == nil {
		t.Fatal("parsePageID(empty) error = nil, want failure")
	}
}

func optsBinaryForTest() string {
	opts, err := parseOptions(nil)
	if err != nil {
		return "parse-error"
	}
	return opts.binaryFor(browser.Engine("unknown"))
}

func TestEvaluateRunOutcomes(t *testing.T) {
	pss := int64(123)
	run := evaluateRun(
		commandResult{ExitCode: 0, Stdout: []byte(`not-json`), Duration: time.Millisecond},
		processMetrics{PeakRSSBytes: 10, PeakPSSBytes: &pss, CPUSeconds: 0.5},
		"success", "", false,
	)
	if run.Matched || run.ErrorCode != "invalid_output" || run.PeakRSSBytes != 10 ||
		run.PeakPSSBytes == nil || *run.PeakPSSBytes != 123 || run.CPUSeconds != 0.5 {
		t.Fatalf("evaluateRun(invalid output) = %#v", run)
	}
	run = evaluateRun(
		commandResult{ExitCode: 0, Stdout: []byte(`{"type":"ok"}`)},
		processMetrics{}, "success", filepath.Join(t.TempDir(), "missing"), true,
	)
	if run.Matched || run.ErrorCode != "artifact_missing" {
		t.Fatalf("evaluateRun(missing artifact) = %#v", run)
	}
	run = evaluateRun(commandResult{ExitCode: 7, Stderr: []byte("plain")}, processMetrics{}, "success", "", false)
	if run.Matched || run.ErrorCode != "exit_7" {
		t.Fatalf("evaluateRun(plain exit) = %#v", run)
	}
	run = evaluateRun(commandResult{ExitCode: 0}, processMetrics{}, "egress_blocked", "", false)
	if run.Matched || run.ErrorCode != "unexpected_success" {
		t.Fatalf("evaluateRun(unexpected success) = %#v", run)
	}
}

func TestMeasureImageSizeUsesFakeRuntime(t *testing.T) {
	if size, note := measureImageSize(context.Background(), ""); size != nil || note == "" {
		t.Fatalf("measureImageSize(empty) = %v/%q, want nil/note", size, note)
	}
	dir := t.TempDir()
	docker := filepath.Join(dir, "docker")
	podman := filepath.Join(dir, "podman")
	writeExecutable(t, docker, "#!/bin/sh\nexit 1\n")
	writeExecutable(t, podman, "#!/bin/sh\nif [ \"$1\" = \"image\" ]; then printf '67890\\n'; fi\n")
	t.Setenv("PATH", dir+":/bin")
	size, note := measureImageSize(context.Background(), "localhost/skixx/browser-moli:latest")
	if size == nil || *size != 67890 || note != "" {
		t.Fatalf("measureImageSize(podman) = %v/%q, want 67890", size, note)
	}
	writeExecutable(t, podman, "#!/bin/sh\nprintf 'bad\\n'\n")
	if size, _ := measureImageSize(context.Background(), "image"); size != nil {
		t.Fatalf("measureImageSize(bad output) = %v, want nil", size)
	}
}

func TestFixtureServerNilAndDefaultHost(t *testing.T) {
	var nilServer *fixtureServer
	if nilServer.BaseURL() != "" || nilServer.Close() != nil {
		t.Fatal("nil fixture server methods should be safe")
	}
	server, err := startFixtureServer("  ")
	if err != nil {
		t.Fatalf("startFixtureServer(default host) error = %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	if !strings.HasPrefix(server.BaseURL(), "http://127.0.0.1:") {
		t.Fatalf("BaseURL() = %q, want 127.0.0.1 default", server.BaseURL())
	}
}

func TestDirectorySizeIfPresentAndRunErrors(t *testing.T) {
	if size, err := directorySizeIfPresent(filepath.Join(t.TempDir(), "missing")); err != nil || size != 0 {
		t.Fatalf("directorySizeIfPresent(missing) = %d, %v", size, err)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "skixx")
	writeExecutable(t, fake, "#!/bin/sh\nexit 1\n")
	output := filepath.Join(t.TempDir(), "report.json")
	err := run([]string{
		"--skixx", fake, "--engines", "moli", "--runs", "1",
		"--moli-bin", filepath.Join(t.TempDir(), "missing"), "--output", output,
	}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("run(missing engine binary) error = nil, want failure")
	}
	raw, readErr := os.ReadFile(output) //nolint:gosec // Test reads report under t.TempDir.
	if readErr != nil {
		t.Fatalf("read failed report: %v", readErr)
	}
	var report Report
	if decodeErr := json.Unmarshal(raw, &report); decodeErr != nil {
		t.Fatalf("decode failed report: %v", decodeErr)
	}
	if len(report.Engines) != 1 || report.Engines[0].Error == "" {
		t.Fatalf("failed report = %#v, want engine error", report)
	}
}

type failingReportWriter struct{}

func (failingReportWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestParseOptionErrorBranches(t *testing.T) {
	for _, args := range [][]string{
		{"extra"},
		{"--unknown-flag"},
		{"--runs", "-1"},
		{"--timeout", "0s"},
		{"--skixx", "  "},
		{"--engines", "moli,,chrome"},
	} {
		if _, err := parseOptions(args); err == nil {
			t.Fatalf("parseOptions(%v) error = nil, want failure", args)
		}
	}
	if engines, err := parseEngines("moli,moli"); err != nil || len(engines) != 1 {
		t.Fatalf("parseEngines(duplicate) = %v, %v, want one engine", engines, err)
	}
	opts := options{MoliBin: " /m ", ObscuraBin: " /o ", ChromeBin: " /c "}
	if opts.binaryFor(browser.EngineMoli) != "/m" || opts.binaryFor(browser.EngineObscura) != "/o" ||
		opts.binaryFor(browser.EngineChrome) != "/c" {
		t.Fatalf("binaryFor() = %#v", opts)
	}
}

func TestBinaryResolutionEdgeBranches(t *testing.T) {
	dir := t.TempDir()
	moliBinary := filepath.Join(dir, "moli")
	chromeBinary := filepath.Join(dir, "google-chrome")
	writeExecutable(t, moliBinary, "#!/bin/sh\nexit 0\n")
	writeExecutable(t, chromeBinary, "#!/bin/sh\nexit 0\n")
	t.Setenv("PATH", dir+":/bin")
	if got := defaultEngineBinary(browser.EngineChrome); got != chromeBinary {
		t.Fatalf("defaultEngineBinary(chrome) = %q, want %q", got, chromeBinary)
	}
	if got, err := resolveExecutable(browser.EngineMoli, "moli"); err != nil || got != moliBinary {
		t.Fatalf("resolveExecutable(PATH) = %q, %v", got, err)
	}
	missingConfig := filepath.Join(dir, "missing", "config.json")
	if err := writeBenchmarkConfig(missingConfig, browser.EngineMoli, moliBinary); err == nil {
		t.Fatal("writeBenchmarkConfig(missing dir) error = nil, want failure")
	}
	if _, err := binarySize(filepath.Join(dir, "missing")); err == nil {
		t.Fatal("binarySize(missing) error = nil, want failure")
	}
	if got := probeChildVersion(context.Background(), filepath.Join(dir, "missing")); got != "" {
		t.Fatalf("probeChildVersion(missing) = %q, want empty", got)
	}
}

func TestRunnerAndReportErrorBranches(t *testing.T) {
	dir := t.TempDir()
	failScript := filepath.Join(dir, "fail-skixx")
	writeExecutable(t, failScript, "#!/bin/sh\nprintf 'boom' >&2\nexit 3\n")
	configPath := filepath.Join(t.TempDir(), "config.json")
	runtimeDir := filepath.Join(t.TempDir(), "run")
	_, _, err := startDaemonProcess(
		context.Background(), failScript, configPath, runtimeDir, t.TempDir(),
		[]string{"PATH=" + dir + ":/bin"},
	)
	if err == nil || !strings.Contains(err.Error(), "exited before ready") {
		t.Fatalf("startDaemonProcess(failing script) error = %v, want exit error", err)
	}
	if _, err := sampleProcessTree(context.Background(), 99999999); err == nil {
		t.Fatal("sampleProcessTree(missing pid) error = nil, want failure")
	}
	report := Report{Version: reportVersion}
	wrongWriter := writeReport("", report, failingReportWriter{})
	if wrongWriter == nil || !strings.Contains(wrongWriter.Error(), "write failed") {
		t.Fatalf("writeReport(failing writer) error = %v, want write failed", wrongWriter)
	}
	if err := run([]string{"--skixx", filepath.Join(dir, "missing")}, &bytes.Buffer{}); err == nil {
		t.Fatal("run(missing skixx) error = nil, want failure")
	}
}

func TestSmallParserAndRunnerBranches(t *testing.T) {
	if got := compactOutput([]byte(strings.Repeat("x", 600))); len(got) != 500 {
		t.Fatalf("compactOutput(long) length = %d, want 500", len(got))
	}
	for _, raw := range []string{"", "bad", "xx:yy", "aa:bb:cc", "1-xx:00"} {
		if _, err := parseCPUTime(raw); err == nil {
			t.Fatalf("parseCPUTime(%q) error = nil, want failure", raw)
		}
	}
	if rows := parsePSOutput("1 2 bad 00:01\n1 2 10 bad\n"); len(rows) != 0 {
		t.Fatalf("parsePSOutput(invalid) = %#v, want empty", rows)
	}
	runner := commandRunner{
		skixx: filepath.Join(t.TempDir(), "missing"), configPath: "config",
		workDir: t.TempDir(), timeout: time.Second,
	}
	if _, err := runner.run(context.Background(), "version"); err == nil {
		t.Fatal("commandRunner.run(missing) error = nil, want failure")
	}
}

func TestRunRecordsDaemonStartFailure(t *testing.T) {
	dir := t.TempDir()
	failSkixx := filepath.Join(dir, "fail-skixx")
	fakeBrowser := filepath.Join(dir, "fake-browser")
	writeExecutable(t, failSkixx, "#!/bin/sh\nexit 3\n")
	writeExecutable(t, fakeBrowser, "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then printf 'fake 1.0\\n'; fi\nexit 0\n")
	t.Setenv("PATH", dir+":/bin")
	output := filepath.Join(t.TempDir(), "report.json")
	err := run([]string{
		"--skixx", failSkixx, "--engines", "moli", "--runs", "1",
		"--moli-bin", fakeBrowser, "--output", output,
	}, &bytes.Buffer{})
	if err == nil {
		t.Fatal("run(daemon failure) error = nil, want failure")
	}
	raw, readErr := os.ReadFile(output) //nolint:gosec // Test reads report under t.TempDir.
	if readErr != nil {
		t.Fatalf("read failed report: %v", readErr)
	}
	var report Report
	if decodeErr := json.Unmarshal(raw, &report); decodeErr != nil {
		t.Fatalf("decode failed report: %v", decodeErr)
	}
	if len(report.Engines) != 1 || !strings.Contains(report.Engines[0].Error, "exited before ready") {
		t.Fatalf("failed report = %#v, want daemon error", report)
	}
}

func TestCanceledCommandAndUnknownPlanBranches(t *testing.T) {
	if _, _, err := parseErrorDocument(nil); err == nil {
		t.Fatal("parseErrorDocument(empty) error = nil, want failure")
	}
	plans := benchmarkPlans(browser.Engine("unknown"))
	if len(plans) < 2 || plans[1].Expected != "browser_capability_unsupported" {
		t.Fatalf("benchmarkPlans(unknown) = %#v, want capability errors", plans)
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "skixx")
	writeExecutable(t, fake, "#!/bin/sh\nexit 0\n")
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	runner := commandRunner{
		skixx: fake, configPath: filepath.Join(dir, "config"), workDir: dir,
		timeout: time.Second,
	}
	if _, err := runner.run(canceled, "version"); err == nil {
		t.Fatal("commandRunner.run(canceled) error = nil, want failure")
	}
}

func TestFixtureUnknownRouteAndSummaryEdges(t *testing.T) {
	server, err := startFixtureServer("127.0.0.1")
	if err != nil {
		t.Fatalf("startFixtureServer() error = %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	request, err := http.NewRequestWithContext(
		context.Background(), http.MethodGet, server.BaseURL()+"/unknown-route", nil,
	)
	if err != nil {
		t.Fatalf("NewRequestWithContext: %v", err)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("GET unknown route: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	body, readErr := io.ReadAll(response.Body)
	if readErr != nil || response.StatusCode != http.StatusNotFound ||
		!strings.Contains(string(body), "fixture route missing") {
		t.Fatalf("unknown route status/body = %d/%q, err=%v", response.StatusCode, body, readErr)
	}
	empty := summarizeCommand("x", "success", nil)
	if empty.Repetitions != 0 || empty.ErrorCodes == nil {
		t.Fatalf("summarizeCommand(empty) = %#v", empty)
	}
	unknown := summarizeCommand("x", "success", []commandRun{{Matched: true, ErrorCode: ""}})
	if unknown.ErrorCodes["unknown"] != 1 {
		t.Fatalf("summarizeCommand(empty code) = %#v", unknown)
	}
	if err := writeReport(t.TempDir(), Report{Version: 1}); err == nil {
		t.Fatal("writeReport(directory path) error = nil, want failure")
	}
	if _, err := resolveExecutable(browser.Engine("unknown"), ""); err == nil {
		t.Fatal("resolveExecutable(unknown, empty) error = nil, want failure")
	}
}

func TestProcessSamplerMissingRootRecordsError(t *testing.T) {
	sampler := startProcessSampler(99999999, 0)
	metrics := sampler.Stop()
	if metrics.LastErr == nil {
		t.Fatal("process sampler missing root LastErr = nil, want failure")
	}
}

func TestMeasurePersistentStartsFailure(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "fail-session")
	writeExecutable(t, fake,
		"#!/bin/sh\nprintf '{\"type\":\"error\",\"error\":{\"code\":\"browser_engine_unavailable\"}}\\n' >&2\nexit 3\n")
	runner := commandRunner{
		skixx: fake, configPath: filepath.Join(dir, "config"), workDir: dir,
		timeout: time.Second,
	}
	if _, _, err := measurePersistentStarts(context.Background(), runner, browser.EngineMoli); err == nil {
		t.Fatal("measurePersistentStarts(failure) error = nil, want failure")
	}
}

func TestMeasureStatelessStartsFailure(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "fail-render")
	writeExecutable(t, fake,
		"#!/bin/sh\nprintf '{\"type\":\"error\",\"error\":{\"code\":\"browser_engine_unavailable\"}}\\n' >&2\nexit 3\n")
	runner := commandRunner{
		skixx: fake, configPath: filepath.Join(dir, "config"), workDir: dir,
		timeout: time.Second,
	}
	_, _, err := measureStatelessStarts(
		context.Background(), runner, 1, browser.EngineObscura, "http://127.0.0.1:1",
	)
	if err == nil {
		t.Fatal("measureStatelessStarts(failure) error = nil, want failure")
	}
}
