package tools

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/alnah/skixx/internal/content"
)

const (
	typeToolDoctor              = "tool_doctor"
	defaultBrowserLaunchTimeout = 5 * time.Second
	toolProbeOutputLimitBytes   = 64 * 1024
	toolVersionLimitBytes       = 256
	// doctorProbeConcurrency bounds simultaneous probe processes so a check
	// never spawns one external process per tool at once.
	doctorProbeConcurrency = 4
)

// BrowserLauncher verifies a resolved browser executable without exposing Rod internals.
type BrowserLauncher interface {
	Launch(ctx context.Context, path string) error
}

// BrowserDoctorOptions configures Chromium/browser checks.
type BrowserDoctorOptions struct {
	Engine                   string
	ExplicitPath             string
	DeepLaunch               bool
	Launcher                 BrowserLauncher
	ManagedBrowserPath       string
	ExecutableExists         func(string) bool
	SearchCommonInstallPaths bool
}

// DoctorOptions configures all external tool checks.
type DoctorOptions struct {
	ToolsDir                   string
	RequiredTesseractLanguages []string
	Browser                    BrowserDoctorOptions
	Platform                   Platform
	Runner                     Runner

	// OnlyTools restricts probes to the listed tools; an empty list probes
	// every tool.
	OnlyTools []ToolName
}

// Doctor checks external tools and returns a JSON-ready report in probe order.
// A missing or degraded tool is recorded in the report, not returned as an
// error; Doctor returns an error only when the check cannot complete, such as
// when ctx is canceled, and then also returns the partial report.
func Doctor(ctx context.Context, options DoctorOptions) (DoctorReport, error) {
	browserDiscoveryPlatform := options.Platform
	platform := options.Platform
	if platform.OS == "" {
		platform.OS = runtime.GOOS
	}
	runner := options.Runner
	if runner == nil {
		runner = LocalRunner{}
	}
	includesTool := func(name ToolName) bool {
		return len(options.OnlyTools) == 0 || slices.Contains(options.OnlyTools, name)
	}
	cache := newProbeCache()
	probes := make([]doctorProbe, 0, len(requiredToolSpecs())+2)
	for _, spec := range requiredToolSpecs() {
		if !includesTool(spec.name) {
			continue
		}
		probes = append(probes, func(ctx context.Context) ToolStatus {
			status := checkTool(ctx, spec, options.ToolsDir, platform, runner, cache)
			if spec.name == ToolTesseract && status.Status != StatusMissing {
				status = checkTesseractLanguages(ctx, runner, status, options.RequiredTesseractLanguages, platform)
			}
			return status
		})
	}

	if includesTool(ToolTrafilatura) {
		probes = append(probes, func(ctx context.Context) ToolStatus {
			return checkTrafilatura(ctx, runner, platform)
		})
	}

	if includesTool(ToolBrowser) {
		probes = append(probes, func(ctx context.Context) ToolStatus {
			return checkBrowser(ctx, options.Browser, browserDiscoveryPlatform, platform, runner, cache)
		})
	}

	statuses, err := runDoctorProbes(ctx, probes)
	report := DoctorReport{
		Type:     typeToolDoctor,
		Tools:    statuses,
		Warnings: []content.Warning{},
	}
	if err != nil {
		return report, err
	}

	return report, nil
}

// doctorProbe produces one tool status; probes run concurrently and are
// assembled in slice order.
type doctorProbe func(context.Context) ToolStatus

// runDoctorProbes runs probes with bounded concurrency and returns their
// statuses in probe order. A canceled context stops pending probes and returns
// the statuses that completed, so the caller can still publish a partial report.
func runDoctorProbes(ctx context.Context, probes []doctorProbe) ([]ToolStatus, error) {
	statuses := make([]ToolStatus, len(probes))
	finished := make([]bool, len(probes))
	slots := make(chan struct{}, doctorProbeConcurrency)

	var waitGroup sync.WaitGroup
	for index, probe := range probes {
		waitGroup.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			if ctx.Err() != nil {
				return
			}
			statuses[index] = probe(ctx)
			finished[index] = true
		})
	}
	waitGroup.Wait()

	if err := ctx.Err(); err != nil {
		return completedDoctorStatuses(statuses, finished), fmt.Errorf("run tools check: %w", err)
	}

	return statuses, nil
}

// completedDoctorStatuses keeps the statuses of finished probes in probe order.
func completedDoctorStatuses(statuses []ToolStatus, finished []bool) []ToolStatus {
	completed := make([]ToolStatus, 0, len(statuses))
	for index, status := range statuses {
		if finished[index] {
			completed = append(completed, status)
		}
	}

	return completed
}

// OK reports whether every probed tool is present. Warnings keep a tool
// present, and an empty report is OK because it probed nothing.
func (report DoctorReport) OK() bool {
	return len(report.MissingRequired()) == 0
}

// MissingRequired lists the tools the report marks missing, in report order.
// The report defines the required set, so a filtered report names only the
// tools it probed. Present tools, even degraded with warnings, are not missing.
func (report DoctorReport) MissingRequired() []ToolName {
	missing := make([]ToolName, 0, len(report.Tools))
	for _, status := range report.Tools {
		if status.Status == StatusMissing {
			missing = append(missing, status.Name)
		}
	}
	return missing
}

// Err always returns nil. A completed report records no operational failure: a
// missing tool is a result published through OK and MissingRequired, while
// Doctor returns operational failures as its error. The method lets callers
// treat a report as a result without inspecting how it was produced.
func (report DoctorReport) Err() error {
	return nil
}

type toolSpec struct {
	name        ToolName
	envVar      string
	versionArgs []string
}

func requiredToolSpecs() []toolSpec {
	return []toolSpec{
		{name: ToolYTDLP, envVar: "YT_DLP_PATH", versionArgs: []string{"--version"}},
		{name: ToolFFmpeg, envVar: "FFMPEG_PATH", versionArgs: []string{"--version"}},
		{name: ToolFFprobe, envVar: "FFPROBE_PATH", versionArgs: []string{"--version"}},
		{name: ToolPDFToText, envVar: "PDFTOTEXT_PATH", versionArgs: []string{"-v"}},
		{name: ToolOCRMyPDF, envVar: "OCRMYPDF_PATH", versionArgs: []string{"--version"}},
		{name: ToolTesseract, envVar: "TESSERACT_PATH", versionArgs: []string{"--version"}},
	}
}

// checkTool resolves spec and reports its version through cache, so tools
// sharing an executable reuse one version probe. A resolution failure yields a
// missing status with install hints instead of an error.
func checkTool(
	ctx context.Context,
	spec toolSpec,
	toolsDir string,
	platform Platform,
	runner Runner,
	cache *probeCache,
) ToolStatus {
	resolved, err := Resolve(ctx, ResolveOptions{
		Name:     spec.name,
		EnvVar:   spec.envVar,
		ToolsDir: toolsDir,
	})
	if err != nil {
		return missingStatus(spec.name, installHints(spec.name, platform, "", nil))
	}

	status := okStatus(resolved)
	status.Version = cache.version(ctx, runner, resolved, spec.versionArgs)
	return status
}

func detectVersion(ctx context.Context, runner Runner, resolved ResolvedTool, args []string) string {
	result, _ := runner.Run(ctx, probeCommand(resolved, args))
	combined := strings.TrimSpace(strings.Join([]string{string(result.Stdout), string(result.Stderr)}, "\n"))
	return sanitizedVersionLine(strings.Split(combined, "\n")[0])
}

func sanitizedVersionLine(version string) string {
	version = strings.TrimSpace(version)
	for _, entry := range os.Environ() {
		_, value, ok := strings.Cut(entry, "=")
		if !ok || len(value) < 8 {
			continue
		}
		version = strings.ReplaceAll(version, value, "[redacted]")
	}
	if len(version) > toolVersionLimitBytes {
		version = version[:toolVersionLimitBytes]
	}
	return strings.TrimSpace(version)
}

func checkTesseractLanguages(
	ctx context.Context,
	runner Runner,
	status ToolStatus,
	required []string,
	platform Platform,
) ToolStatus {
	resolved := ResolvedTool{Name: status.Name, Path: status.Path}
	result, _ := runner.Run(ctx, probeCommand(resolved, []string{"--list-langs"}))

	available := parseTesseractLanguages(string(result.Stdout) + "\n" + string(result.Stderr))
	missing := missingLanguages(available, required)
	if len(missing) == 0 {
		return status
	}

	status.Status = StatusWarning
	status.Warnings = append(status.Warnings, content.Warning("tesseract_language_missing"))
	status.MissingLanguages = missing
	status.InstallHints = installHints(ToolTesseract, platform, "", missing)
	return status
}

func probeCommand(resolved ResolvedTool, args []string) Command {
	return Command{
		Tool:             resolved.Name,
		Path:             resolved.Path,
		Args:             args,
		StdoutLimitBytes: toolProbeOutputLimitBytes,
		StderrLimitBytes: toolProbeOutputLimitBytes,
	}
}

func parseTesseractLanguages(output string) map[string]struct{} {
	languages := make(map[string]struct{})
	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "list of available languages") {
			continue
		}
		languages[line] = struct{}{}
	}
	return languages
}

func missingLanguages(available map[string]struct{}, required []string) []string {
	missing := make([]string, 0)
	for _, language := range required {
		language = strings.TrimSpace(language)
		if _, ok := available[language]; !ok {
			missing = append(missing, language)
		}
	}
	return missing
}

func okStatus(resolved ResolvedTool) ToolStatus {
	return ToolStatus{
		Name:             resolved.Name,
		Status:           StatusOK,
		Path:             resolved.Path,
		Source:           resolved.Source,
		Warnings:         []content.Warning{},
		InstallHints:     []string{},
		MissingLanguages: []string{},
	}
}

func missingStatus(name ToolName, hints []string) ToolStatus {
	return ToolStatus{
		Name:             name,
		Status:           StatusMissing,
		Warnings:         []content.Warning{content.WarningToolMissing},
		InstallHints:     hints,
		MissingLanguages: []string{},
	}
}
