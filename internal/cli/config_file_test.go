package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/extract"
	"github.com/alnah/skixx/internal/limits"
	"github.com/alnah/skixx/internal/pdf2txt"
	"github.com/alnah/skixx/internal/webfetch"
	"github.com/alnah/skixx/internal/websearch"
)

func TestConfigLimitAppliesToSearchCommands(t *testing.T) {
	configPath := writeCLIConfigFile(t, `{"limits": {"limit": 13}}`)

	tests := []struct {
		name   string
		args   []string
		assert func(*testing.T, *commandHarness)
	}{
		{
			name: "web search",
			args: []string{"--config", configPath, "web", "search", "skixx"},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				if harness.webSearch.options.Count != 13 {
					t.Fatalf("web search count = %d, want config limit", harness.webSearch.options.Count)
				}
			},
		},
		{
			name: "youtube search",
			args: []string{"--config", configPath, "youtube", "search", "skixx"},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				if harness.youtube.search.MaxResults != 13 {
					t.Fatalf("youtube limit = %d, want config limit", harness.youtube.search.MaxResults)
				}
			},
		},
		{
			name: "podcast search",
			args: []string{"--config", configPath, "podcast", "search", "skixx"},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				if harness.podcast.search.MaxResults != 13 {
					t.Fatalf("podcast search limit = %d, want config limit", harness.podcast.search.MaxResults)
				}
			},
		},
		{
			name: "podcast episodes",
			args: []string{"--config", configPath, "podcast", "episodes", "--feed-id", "42"},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				if harness.podcast.episodes.MaxResults != 13 {
					t.Fatalf("podcast episodes limit = %d, want config limit", harness.podcast.episodes.MaxResults)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()
			stdout, stderr, err := harness.execute(tt.args...)
			if err != nil {
				t.Fatalf("execute command: %v\nstderr: %s", err, stderr)
			}
			assertContentPackJSON(t, stdout)
			tt.assert(t, harness)
		})
	}
}

func TestConfigMaxBytesAppliesToBoundedAcquisitionCommands(t *testing.T) {
	configPath := writeCLIConfigFile(t, `{"limits": {"max_bytes": 8192}}`)
	podcastOutputPath := filepath.Join(t.TempDir(), "episode.mp3")
	screenshotPath := filepath.Join(t.TempDir(), "shot.png")
	pdfPath := filepath.Join(t.TempDir(), "page.pdf")

	tests := []struct {
		name   string
		args   []string
		assert func(*testing.T, *commandHarness)
	}{
		{
			name: "fetch",
			args: []string{"--config", configPath, "web", "fetch", "https://example.test"},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := webfetch.Request{
					URL:         "https://example.test",
					IncludeText: true,
					Extractor:   extract.ModeAuto,
					MaxBytes:    8192,
				}
				if !reflect.DeepEqual(harness.webFetch.request, want) {
					t.Fatalf("fetch request = %#v, want %#v", harness.webFetch.request, want)
				}
			},
		},
		{
			name: "podcast audio",
			args: []string{
				"--config", configPath,
				"podcast", "audio", "https://feed.test/rss.xml", "episode-guid",
				"--output-file", podcastOutputPath,
			},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				if harness.podcastAudio.toFileCalls != 1 {
					t.Fatalf("DownloadEpisodeAudioToFile calls = %d, want 1", harness.podcastAudio.toFileCalls)
				}
				if harness.podcastAudio.toFileRequest.MaxBytes != 8192 {
					t.Fatalf("podcast audio max bytes = %d, want config max_bytes", harness.podcastAudio.toFileRequest.MaxBytes)
				}
			},
		},
		{
			name: "pdf2txt",
			args: []string{"--config", configPath, "pdf", "extract-text", "paper.pdf"},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := pdf2txt.Options{MaxTextBytes: limits.DefaultMaxTextBytes}
				if !reflect.DeepEqual(harness.pdf.options, want) {
					t.Fatalf("pdf2txt options = %#v, want %#v", harness.pdf.options, want)
				}
			},
		},
		{
			name: "browser screenshot",
			args: []string{
				"--config", configPath,
				"browser", "capture", "screenshot", "https://example.test",
				"--output-file", screenshotPath,
			},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.ScreenshotRequest{
					URL:      "https://example.test",
					Path:     screenshotPath,
					Scale:    browser.DefaultScreenshotScale,
					MaxBytes: 8192,
				}
				if !reflect.DeepEqual(harness.browser.screenshot, want) {
					t.Fatalf("screenshot request = %#v, want %#v", harness.browser.screenshot, want)
				}
			},
		},
		{
			name: "browser pdf",
			args: []string{
				"--config", configPath,
				"browser", "capture", "pdf", "https://example.test",
				"--output-file", pdfPath,
			},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.PDFRequest{URL: "https://example.test", Path: pdfPath, MaxBytes: 8192}
				if !reflect.DeepEqual(harness.browser.pdf, want) {
					t.Fatalf("browser PDF request = %#v, want %#v", harness.browser.pdf, want)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()
			stdout, stderr, err := harness.execute(tt.args...)
			if err != nil {
				t.Fatalf("execute command: %v\nstderr: %s", err, stderr)
			}
			if isArtifactOutputCommand(tt.name) {
				assertArtifactManifestPresent(t, stdout)
			} else {
				assertContentPackJSON(t, stdout)
			}
			tt.assert(t, harness)
		})
	}
}

func TestConfigTimeoutCreatesCommandContextDeadline(t *testing.T) {
	configPath := writeCLIConfigFile(t, `{"limits": {"timeout": "4s"}}`)
	harness := newCommandHarness()
	started := time.Now()

	stdout, stderr, err := harness.execute("--config", configPath, "web", "search", "skixx")
	if err != nil {
		t.Fatalf("execute search command: %v\nstderr: %s", err, stderr)
	}
	assertContentPackJSON(t, stdout)
	assertContextDeadlineNear(t, harness.webSearch.hadDeadline, harness.webSearch.deadline, started, 4*time.Second)
}

func TestConfigFlagPrecedence(t *testing.T) {
	tests := []struct {
		name   string
		config string
		args   []string
		assert func(*testing.T, *commandHarness, time.Time)
	}{
		{
			name:   "limit flag overrides config",
			config: `{"limits": {"limit": 13}}`,
			args:   []string{"--limit", "5", "web", "search", "skixx"},
			assert: func(t *testing.T, harness *commandHarness, _ time.Time) {
				t.Helper()
				if harness.webSearch.options.Count != 5 {
					t.Fatalf("web search count = %d, want flag limit", harness.webSearch.options.Count)
				}
			},
		},
		{
			name:   "max bytes flag overrides config",
			config: `{"limits": {"max_bytes": 8192}}`,
			args:   []string{"--max-bytes", "1024", "web", "fetch", "https://example.test"},
			assert: func(t *testing.T, harness *commandHarness, _ time.Time) {
				t.Helper()
				if harness.webFetch.request.MaxBytes != 1024 {
					t.Fatalf("fetch max bytes = %d, want flag max-bytes", harness.webFetch.request.MaxBytes)
				}
			},
		},
		{
			name:   "timeout flag overrides config",
			config: `{"limits": {"timeout": "20s"}}`,
			args:   []string{"--timeout", "1s", "web", "search", "skixx"},
			assert: func(t *testing.T, harness *commandHarness, started time.Time) {
				t.Helper()
				assertContextDeadlineNear(t, harness.webSearch.hadDeadline, harness.webSearch.deadline, started, time.Second)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()
			configPath := writeCLIConfigFile(t, tt.config)
			args := append([]string{"--config", configPath}, tt.args...)
			started := time.Now()

			stdout, stderr, err := harness.execute(args...)
			if err != nil {
				t.Fatalf("execute command: %v\nstderr: %s", err, stderr)
			}
			assertContentPackJSON(t, stdout)
			tt.assert(t, harness, started)
		})
	}
}

func TestConfigRetryValuesFeedDefaultDependencyAssemblyWithoutFlags(t *testing.T) {
	configPath := writeCLIConfigFile(t, `{
		"limits": {
			"retries": 2,
			"retry_base": "250ms",
			"retry_max": "2s"
		}
	}`)

	got, factoryCalled := executeWithDefaultDependencyFactory(t,
		"--config", configPath,
		"tools", "check",
	)

	if !factoryCalled {
		t.Fatal("default dependency factory was not called")
	}
	if got.Limits.Retries != 2 {
		t.Fatalf("default dependency retries = %d, want config retries", got.Limits.Retries)
	}
	if got.Limits.RetryBase != 250*time.Millisecond {
		t.Fatalf("default dependency retry base = %v, want config retry_base", got.Limits.RetryBase)
	}
	if got.Limits.RetryMax != 2*time.Second {
		t.Fatalf("default dependency retry max = %v, want config retry_max", got.Limits.RetryMax)
	}
}

func TestConfigValuesFeedDefaultDependencyAssembly(t *testing.T) {
	configPath := writeCLIConfigFile(t, `{
		"browser": {"bin": "/opt/skixx/chrome"},
		"limits": {
			"timeout": "9s",
			"limit": 13,
			"max_bytes": 8192,
			"retries": 1,
			"retry_base": "250ms",
			"retry_max": "2s"
		}
	}`)

	got, factoryCalled := executeWithDefaultDependencyFactory(t,
		"--config", configPath,
		"--retries", "5",
		"--retry-base", "1s",
		"--retry-max", "4s",
		"tools", "check",
	)
	if !factoryCalled {
		t.Fatal("default dependency factory was not called")
	}
	if got.BrowserBin != "/opt/skixx/chrome" {
		t.Fatalf("default dependency browser bin = %q, want config browser.bin", got.BrowserBin)
	}
	wantLimits := limits.Options{
		Timeout:   9 * time.Second,
		Limit:     13,
		MaxBytes:  8192,
		Retries:   5,
		RetryBase: time.Second,
		RetryMax:  4 * time.Second,
	}
	if !reflect.DeepEqual(got.Limits, wantLimits) {
		t.Fatalf("default dependency limits = %#v, want %#v", got.Limits, wantLimits)
	}
}

func TestConfigLoadErrorsRenderStableJSON(t *testing.T) {
	missingPath := filepath.Join(t.TempDir(), "missing.json")
	invalidPath := writeCLIConfigFile(t, `{"limits": {"timeout": "soon"}}`)
	unknownPath := writeCLIConfigFile(t, `{"limits": {"count": 10}}`)
	secretPath := writeCLIConfigFile(t, `{"openai_api_key": "must-not-load"}`)
	malformedPath := writeCLIConfigFile(t, `{"limits":`)

	tests := []struct {
		name               string
		path               string
		wantMessageParts   []string
		forbidMessageParts []string
	}{
		{name: "missing", path: missingPath, wantMessageParts: []string{"load config", missingPath}},
		{name: "invalid duration", path: invalidPath, wantMessageParts: []string{"load config", "timeout"}},
		{
			name:             "unknown field",
			path:             unknownPath,
			wantMessageParts: []string{"load config", "unsupported config field", "count"},
		},
		{
			name:               "secret field",
			path:               secretPath,
			wantMessageParts:   []string{"load config", "unsupported config field", "openai_api_key"},
			forbidMessageParts: []string{"must-not-load"},
		},
		{name: "malformed JSON", path: malformedPath, wantMessageParts: []string{"load config"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()
			stdout, stderr, err := harness.execute("--config", tt.path, "web", "search", "skixx")
			if err == nil {
				t.Fatal("execute command error = nil, want config load error")
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want empty stdout for config load error", stdout)
			}

			document := decodeSingleJSONErrorDocument(t, stderr)
			if document.Error.Code != "invalid_arguments" {
				t.Fatalf("error.code = %q, want invalid_arguments", document.Error.Code)
			}
			for _, part := range tt.wantMessageParts {
				if !strings.Contains(document.Error.Message, part) {
					t.Fatalf("error.message = %q, want it to contain %q", document.Error.Message, part)
				}
			}
			for _, part := range tt.forbidMessageParts {
				if strings.Contains(document.Error.Message, part) {
					t.Fatalf("error.message = %q, want it to omit %q", document.Error.Message, part)
				}
			}
			if document.Warnings == nil {
				t.Fatal("warnings = nil, want empty array")
			}
			if len(document.Warnings) != 0 {
				t.Fatalf("warnings = %#v, want empty array", document.Warnings)
			}
		})
	}
}

func TestConfigDoesNotAffectCommandsWhenFlagIsAbsent(t *testing.T) {
	harness := newCommandHarness()

	stdout, stderr, err := harness.execute("web", "search", "skixx")
	if err != nil {
		t.Fatalf("execute search command without config: %v\nstderr: %s", err, stderr)
	}
	assertContentPackJSON(t, stdout)
	if harness.webSearch.options != (websearch.Options{Query: "skixx", Count: limits.DefaultLimit}) {
		t.Fatalf("websearch options = %#v, want documented default limit without config override", harness.webSearch.options)
	}
}

func isArtifactOutputCommand(name string) bool {
	switch name {
	case "browser screenshot", "browser pdf", "podcast audio":
		return true
	default:
		return false
	}
}

func assertContextDeadlineNear(
	t *testing.T,
	hadDeadline bool,
	deadline time.Time,
	started time.Time,
	want time.Duration,
) {
	t.Helper()

	if !hadDeadline {
		t.Fatal("context deadline missing")
	}
	got := deadline.Sub(started)
	if got < want-500*time.Millisecond || got > want+500*time.Millisecond {
		t.Fatalf("context deadline after %v, want near %v", got, want)
	}
}

func executeWithDefaultDependencyFactory(t *testing.T, args ...string) (defaultDependencyOptions, bool) {
	t.Helper()

	var got defaultDependencyOptions
	factoryCalled := false
	previousFactory := defaultDependencyFactory
	defaultDependencyFactory = func(options defaultDependencyOptions) defaultDependencySet {
		factoryCalled = true
		got = options
		return defaultDependencySet{Dependencies: defaultTestDependencies()}
	}
	t.Cleanup(func() { defaultDependencyFactory = previousFactory })

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := NewRootCommand(Dependencies{})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)

	if err := cmd.Execute(); err != nil {
		t.Fatalf("execute command with default dependency seam: %v\nstderr: %s", err, stderr.String())
	}
	return got, factoryCalled
}

func writeCLIConfigFile(t *testing.T, body string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "skixx.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write CLI config fixture: %v", err)
	}
	return path
}

// TestConfigMaxTextBytesAppliesToPDFExtractText requires the extracted-text
// ceiling to govern PDF text, independently from the downloaded-body ceiling.
func TestConfigMaxTextBytesAppliesToPDFExtractText(t *testing.T) {
	configPath := writeCLIConfigFile(t, `{"limits": {"max_bytes": 8192, "max_text_bytes": 4096}}`)
	harness := newCommandHarness()

	_, stderr, err := harness.execute("--config", configPath, "pdf", "extract-text", "paper.pdf")
	if err != nil {
		t.Fatalf("execute pdf extract-text: %v\nstderr: %s", err, stderr)
	}
	if got := harness.pdf.options.MaxTextBytes; got != 4096 {
		t.Fatalf("pdf max text bytes = %d, want config max_text_bytes 4096", got)
	}
}

func TestBrowserEngineOverrideDoesNotBecomeDaemonDefault(t *testing.T) {
	got, called := executeWithDefaultDependencyFactory(t,
		"browser", "session", "status", "--engine", "obscura",
	)
	if !called {
		t.Fatal("default dependency factory was not called")
	}
	if got.DaemonBrowserEngine != string(browser.DefaultEngine) {
		t.Fatalf("daemon browser engine = %q, want default %q", got.DaemonBrowserEngine, browser.DefaultEngine)
	}
	if got.BrowserEngine != "obscura" {
		t.Fatalf("request browser engine = %q, want obscura", got.BrowserEngine)
	}
}

func TestBrowserEngineOverrideKeepsConfiguredDaemonEngine(t *testing.T) {
	configPath := writeCLIConfigFile(t, `{"browser":{"engine":"chrome"}}`)
	got, called := executeWithDefaultDependencyFactory(t,
		"--config", configPath, "browser", "session", "status", "--engine", "moli",
	)
	if !called {
		t.Fatal("default dependency factory was not called")
	}
	if got.DaemonBrowserEngine != "chrome" {
		t.Fatalf("daemon browser engine = %q, want configured chrome", got.DaemonBrowserEngine)
	}
	if got.BrowserEngine != "moli" {
		t.Fatalf("request browser engine = %q, want override moli", got.BrowserEngine)
	}
}
