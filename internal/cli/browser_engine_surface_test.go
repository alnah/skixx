package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/cli"
	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/webfetch"
)

type surfaceBrowser struct {
	cli.BrowserService
	lastRequest any
	calls       int
	err         error
}

func (fake *surfaceBrowser) Start(_ context.Context, request browser.StartRequest) (browser.BrowserStatus, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.BrowserStatus{}, fake.err
	}
	return browser.BrowserStatus{Status: "running"}, nil
}

func (fake *surfaceBrowser) Stop(_ context.Context, request browser.StopRequest) (browser.BrowserStatus, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.BrowserStatus{}, fake.err
	}
	return browser.BrowserStatus{Status: "stopped"}, nil
}

func (fake *surfaceBrowser) Status(_ context.Context, request browser.StatusRequest) (browser.BrowserStatus, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.BrowserStatus{}, fake.err
	}
	return browser.BrowserStatus{Status: "running"}, nil
}

func (fake *surfaceBrowser) Connect(_ context.Context, request browser.ConnectRequest) (browser.BrowserStatus, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.BrowserStatus{}, fake.err
	}
	return browser.BrowserStatus{Status: "running"}, nil
}

func (fake *surfaceBrowser) OpenPage(_ context.Context, request browser.OpenPageRequest) (browser.PageInfo, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.PageInfo{}, fake.err
	}
	return browser.PageInfo{ID: "page-1", URL: request.URL, Active: true}, nil
}

func (fake *surfaceBrowser) ListPages(_ context.Context, request browser.SessionRequest) ([]browser.PageInfo, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return nil, fake.err
	}
	return []browser.PageInfo{}, nil
}

func (fake *surfaceBrowser) SwitchPage(_ context.Context, request browser.PageSelection) (browser.PageInfo, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.PageInfo{}, fake.err
	}
	return browser.PageInfo{ID: request.PageID, Active: true}, nil
}

func (fake *surfaceBrowser) ClosePage(_ context.Context, request browser.PageSelection) error {
	fake.lastRequest = request
	fake.calls++
	return fake.err
}

func (fake *surfaceBrowser) Click(_ context.Context, request browser.InteractionRequest) error {
	fake.lastRequest = request
	fake.calls++
	return fake.err
}

func (fake *surfaceBrowser) Input(_ context.Context, request browser.InputRequest) error {
	fake.lastRequest = request
	fake.calls++
	return fake.err
}

func (fake *surfaceBrowser) Wait(_ context.Context, request browser.WaitRequest) error {
	fake.lastRequest = request
	fake.calls++
	return fake.err
}

func (fake *surfaceBrowser) ResponseMetadata(
	_ context.Context,
	request browser.ResponseMetadataRequest,
) (browser.ResponseMetadata, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.ResponseMetadata{}, fake.err
	}
	return browser.ResponseMetadata{URL: request.URL, Status: 200}, nil
}

func (fake *surfaceBrowser) AccessibilityTree(
	_ context.Context,
	request browser.AccessibilityRequest,
) (browser.AccessibilityTree, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.AccessibilityTree{}, fake.err
	}
	return browser.AccessibilityTree{Nodes: []browser.AccessibilityNode{}}, nil
}

func (fake *surfaceBrowser) DetectManualChallenge(
	_ context.Context,
	request browser.ManualChallengeRequest,
) (browser.ManualChallengeResult, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.ManualChallengeResult{}, fake.err
	}
	return browser.ManualChallengeResult{Warnings: []content.Warning{}}, nil
}

func (fake *surfaceBrowser) Screenshot(_ context.Context, request browser.ScreenshotRequest) error {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return fake.err
	}
	return os.WriteFile(request.Path, []byte("png"), 0o600)
}

func (fake *surfaceBrowser) PDF(_ context.Context, request browser.PDFRequest) error {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return fake.err
	}
	return os.WriteFile(request.Path, []byte("pdf"), 0o600)
}

func (fake *surfaceBrowser) Download(
	_ context.Context,
	request browser.DownloadRequest,
) (browser.CapturedDownload, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.CapturedDownload{}, fake.err
	}
	if err := os.WriteFile(request.Path, []byte("data"), 0o600); err != nil {
		return browser.CapturedDownload{}, err
	}
	return browser.CapturedDownload{Path: request.Path, Bytes: 4, ContentType: "application/octet-stream"}, nil
}

func (fake *surfaceBrowser) Prune(
	_ context.Context,
	request browser.MaintenanceOptions,
) (browser.ReapReport, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.ReapReport{}, fake.err
	}
	return browser.ReapReport{}, nil
}

func (fake *surfaceBrowser) ReapAll(
	_ context.Context,
	request browser.ReapOptions,
) (browser.ReapReport, error) {
	fake.lastRequest = request
	fake.calls++
	if fake.err != nil {
		return browser.ReapReport{}, fake.err
	}
	return browser.ReapReport{}, nil
}

type surfaceWebFetch struct {
	request    webfetch.Request
	rawBody    string
	rawCalls   int
	fetchCalls int
}

func (fake *surfaceWebFetch) Fetch(_ context.Context, request webfetch.Request) (content.Pack, error) {
	fake.request = request
	fake.fetchCalls++
	return content.Pack{Type: content.TypeContentPack, Items: []content.Item{}, Warnings: []content.Warning{}}, nil
}

func (fake *surfaceWebFetch) FetchRaw(_ context.Context, request webfetch.Request) ([]byte, string, error) {
	fake.request = request
	fake.rawCalls++
	return []byte(fake.rawBody), "text/plain", nil
}

func executeSurfaceCLI(t *testing.T, deps cli.Dependencies, args ...string) (string, string, error) {
	t.Helper()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := cli.NewRootCommand(deps)
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

func reflectionEngine(t *testing.T, value any) browser.Engine {
	t.Helper()
	reflectValue := reflect.ValueOf(value)
	field := reflectValue.FieldByName("Engine")
	if !field.IsValid() {
		t.Fatalf("%T has no Engine field, want selected browser engine", value)
	}
	return browser.Engine(field.String())
}

func TestBrowserEnginesListsDescriptorsAndResolvedBinaries(t *testing.T) {
	binDir := t.TempDir()
	moliPath := writeSurfaceExecutable(t, filepath.Join(binDir, "moli"))
	obscuraPath := writeSurfaceExecutable(t, filepath.Join(binDir, "obscura"))
	secret := "surface-secret-token-value"
	t.Setenv("PATH", binDir)
	t.Setenv("SKIXX_BROWSER_BIN", "")
	t.Setenv("ROD_BROWSER_BIN", "")
	t.Setenv("OPENAI_API_KEY", secret)

	stdout, stderr, err := executeSurfaceCLI(t, cli.Dependencies{}, "browser", "engines")
	if err != nil {
		t.Fatalf("browser engines error = %v\nstderr: %s", err, stderr)
	}
	if stderr != "" {
		t.Fatalf("browser engines stderr = %q, want empty", stderr)
	}
	if strings.Contains(stdout, secret) {
		t.Fatalf("browser engines output leaks secret: %s", stdout)
	}
	if strings.Contains(stdout, "profiles/") || strings.Contains(stdout, "state.json") {
		t.Fatalf("browser engines output exposes host state path: %s", stdout)
	}
	document := decodeSurfaceEngineDocument(t, stdout)
	assertSurfaceEngineDocument(t, document, moliPath, obscuraPath)
}

type surfaceEngineDocument struct {
	Type    string `json:"type"`
	Default string `json:"default"`
	Engines []struct {
		Engine       string          `json:"engine"`
		Default      bool            `json:"default"`
		Capabilities map[string]bool `json:"capabilities"`
		Limitations  []string        `json:"limitations"`
		Path         string          `json:"path"`
	} `json:"engines"`
}

func decodeSurfaceEngineDocument(t *testing.T, stdout string) surfaceEngineDocument {
	t.Helper()
	var document surfaceEngineDocument
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("decode browser engines JSON %q: %v", stdout, err)
	}
	return document
}

func assertSurfaceEngineDocument(t *testing.T, document surfaceEngineDocument, moliPath, obscuraPath string) {
	t.Helper()
	if document.Type != "browser_engines" || document.Default != "moli" {
		t.Fatalf("browser engines document = %#v, want type browser_engines and default moli", document)
	}
	if len(document.Engines) != 3 {
		t.Fatalf("browser engines count = %d, want 3", len(document.Engines))
	}
	wantOrder := []string{"moli", "obscura", "chrome"}
	for index, engine := range wantOrder {
		if document.Engines[index].Engine != engine {
			t.Fatalf("engine[%d] = %q, want %q", index, document.Engines[index].Engine, engine)
		}
		if len(document.Engines[index].Limitations) == 0 {
			t.Fatalf("engine %q has no limitations", engine)
		}
	}
	if !document.Engines[0].Default || !document.Engines[0].Capabilities["persistent_sessions"] {
		t.Fatalf("moli descriptor = %#v, want default with persistent sessions", document.Engines[0])
	}
	if document.Engines[1].Capabilities["persistent_sessions"] || !document.Engines[1].Capabilities["screenshot"] {
		t.Fatalf("obscura capabilities = %#v, want stateless only", document.Engines[1].Capabilities)
	}
	if document.Engines[0].Path != moliPath || document.Engines[1].Path != obscuraPath {
		t.Fatalf("resolved paths = %q, %q, want %q, %q", document.Engines[0].Path,
			document.Engines[1].Path, moliPath, obscuraPath)
	}
}

func writeSurfaceExecutable(t *testing.T, path string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	//nolint:gosec // Test fixture must be executable for PATH resolution.
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write executable %s: %v", path, err)
	}
	return path
}

func TestBrowserEngineFlagWorksOnEveryBrowserCommand(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{name: "session start", args: []string{"browser", "session", "start", "--scope", "local"}},
		{name: "session stop", args: []string{"browser", "session", "stop", "--yes"}},
		{name: "session status", args: []string{"browser", "session", "status"}},
		{name: "session connect", args: []string{"browser", "session", "connect", "127.0.0.1:9222"}},
		{name: "page open", args: []string{"browser", "page", "open", "https://example.test", "--yes"}},
		{name: "page list", args: []string{"browser", "page", "list"}},
		{name: "page select", args: []string{"browser", "page", "select", "page-1"}},
		{name: "page close", args: []string{"browser", "page", "close", "page-1", "--yes"}},
		{name: "interact click", args: []string{"browser", "interact", "click", "button", "--yes"}},
		{name: "interact type", args: []string{"browser", "interact", "type", "input", "hello", "--yes"}},
		{name: "interact wait", args: []string{"browser", "interact", "wait", "main"}},
		{name: "inspect accessibility", args: []string{"browser", "inspect", "accessibility"}},
		{name: "inspect challenge", args: []string{"browser", "inspect", "challenge"}},
		{name: "inspect metadata", args: []string{"browser", "inspect", "metadata", "https://example.test"}},
		{name: "capture screenshot", args: []string{"browser", "capture", "screenshot", "https://example.test", "--yes"}},
		{name: "capture pdf", args: []string{"browser", "capture", "pdf", "https://example.test", "--yes"}},
		{name: "capture download", args: []string{"browser", "capture", "download", "#file", "--yes"}},
		{name: "maintenance prune", args: []string{"browser", "maintenance", "prune", "--yes"}},
		{name: "maintenance reap", args: []string{"browser", "maintenance", "reap", "--all", "--yes"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fake := &surfaceBrowser{}
			args := append([]string{}, test.args...)
			if strings.HasPrefix(test.name, "capture ") {
				args = append(args, "--output-file", filepath.Join(t.TempDir(), "artifact.bin"))
			}
			args = append(args, "--engine", "chrome")
			_, stderr, err := executeSurfaceCLI(t, cli.Dependencies{Browser: fake}, args...)
			if err != nil {
				t.Fatalf("execute %q: %v\nstderr: %s", strings.Join(args, " "), err, stderr)
			}
			if fake.calls != 1 {
				t.Fatalf("%s browser calls = %d, want 1", test.name, fake.calls)
			}
			if got := reflectionEngine(t, fake.lastRequest); got != browser.EngineChrome {
				t.Fatalf("%s request engine = %q, want chrome", test.name, got)
			}
		})
	}
}

func TestBrowserEngineFlagOverridesConfigForOneInvocation(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, []byte(`{"browser":{"engine":"chrome"}}`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	fake := &surfaceBrowser{}
	_, stderr, err := executeSurfaceCLI(t, cli.Dependencies{Browser: fake},
		"--config", configPath, "browser", "session", "status", "--engine", "moli")
	if err != nil {
		t.Fatalf("status with engine override: %v\nstderr: %s", err, stderr)
	}
	if got := reflectionEngine(t, fake.lastRequest); got != browser.EngineMoli {
		t.Fatalf("override request engine = %q, want moli", got)
	}
	fake2 := &surfaceBrowser{}
	_, stderr, err = executeSurfaceCLI(t, cli.Dependencies{Browser: fake2},
		"--config", configPath, "browser", "session", "status")
	if err != nil {
		t.Fatalf("status with config engine: %v\nstderr: %s", err, stderr)
	}
	if got := reflectionEngine(t, fake2.lastRequest); got != browser.EngineChrome {
		t.Fatalf("config request engine = %q, want chrome", got)
	}
}

func TestUnknownBrowserEngineFailsBeforeDaemonCall(t *testing.T) {
	fake := &surfaceBrowser{}
	stdout, stderr, err := executeSurfaceCLI(t, cli.Dependencies{Browser: fake},
		"browser", "page", "list", "--engine", "firefox")
	if err == nil {
		t.Fatal("unknown engine error = nil, want browser_engine_unknown")
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	if fake.calls != 0 {
		t.Fatalf("browser calls = %d, want 0 before engine validation", fake.calls)
	}
	var document struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if decodeErr := json.Unmarshal([]byte(stderr), &document); decodeErr != nil {
		t.Fatalf("decode error JSON %q: %v", stderr, decodeErr)
	}
	if document.Error.Code != "browser_engine_unknown" {
		t.Fatalf("error code = %q, want browser_engine_unknown", document.Error.Code)
	}
}

func TestWebFetchRenderCarriesEngineAndRawNeedsNoBrowser(t *testing.T) {
	fetcher := &surfaceWebFetch{rawBody: "raw-body"}
	_, stderr, err := executeSurfaceCLI(t, cli.Dependencies{WebFetch: fetcher},
		"web", "fetch", "--render", "--engine", "obscura", "https://example.test/page")
	if err != nil {
		t.Fatalf("web fetch --render --engine error = %v\nstderr: %s", err, stderr)
	}
	if !fetcher.request.UseBrowser {
		t.Fatal("render request UseBrowser = false, want true")
	}
	if got := reflectionEngine(t, fetcher.request); got != browser.EngineObscura {
		t.Fatalf("render request engine = %q, want obscura", got)
	}

	rawFetcher := &surfaceWebFetch{rawBody: "raw-body"}
	stdout, stderr, err := executeSurfaceCLI(t, cli.Dependencies{WebFetch: rawFetcher},
		"web", "fetch", "--raw", "--output", "-", "--engine", "obscura", "https://example.test/file")
	if err != nil {
		t.Fatalf("web fetch --raw --engine error = %v\nstderr: %s", err, stderr)
	}
	if stdout != "raw-body" {
		t.Fatalf("raw stdout = %q, want raw-body", stdout)
	}
	if rawFetcher.fetchCalls != 0 || rawFetcher.rawCalls != 1 {
		t.Fatalf("raw calls = fetch:%d raw:%d, want fetch 0 raw 1", rawFetcher.fetchCalls, rawFetcher.rawCalls)
	}
}

func TestObscuraDownloadCapabilityErrorHintsWebFetchRaw(t *testing.T) {
	fake := &surfaceBrowser{err: &browser.CapabilityUnsupportedError{
		Engine:     browser.EngineObscura,
		Capability: browser.CapabilityDownload,
	}}
	_, stderr, err := executeSurfaceCLI(t, cli.Dependencies{Browser: fake},
		"browser", "capture", "download", "#file", "--yes",
		"--output-file", filepath.Join(t.TempDir(), "file.bin"), "--engine", "obscura")
	if err == nil {
		t.Fatal("download on obscura error = nil, want browser_capability_unsupported")
	}
	if got := reflectionEngine(t, fake.lastRequest); got != browser.EngineObscura {
		t.Fatalf("download request engine = %q, want obscura", got)
	}
	var raw struct {
		Error struct {
			Code string `json:"code"`
			Hint string `json:"hint"`
		} `json:"error"`
	}
	if decodeErr := json.Unmarshal([]byte(stderr), &raw); decodeErr != nil {
		t.Fatalf("decode error JSON %q: %v", stderr, decodeErr)
	}
	if raw.Error.Code != "browser_capability_unsupported" {
		t.Fatalf("error code = %q, want browser_capability_unsupported", raw.Error.Code)
	}
	if !strings.Contains(strings.ToLower(raw.Error.Hint), "web fetch --raw") {
		t.Fatalf("error hint = %q, want web fetch --raw", raw.Error.Hint)
	}
	if !errors.Is(err, browser.ErrCapabilityUnsupported) {
		t.Fatalf("error = %v, want ErrCapabilityUnsupported wrapped", err)
	}
}

func TestToolsCheckProbesConfiguredAndRequestedEngine(t *testing.T) {
	binDir := t.TempDir()
	moliPath := writeSurfaceExecutable(t, filepath.Join(binDir, "moli"))
	chromePath := writeSurfaceExecutable(t, filepath.Join(binDir, "chromium"))
	t.Setenv("PATH", binDir)
	t.Setenv("SKIXX_BROWSER_BIN", "")
	t.Setenv("ROD_BROWSER_BIN", "")
	t.Setenv("SKIXX_TRAFILATURA_PYTHON", filepath.Join(t.TempDir(), "missing-python"))

	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, []byte(`{"browser":{"engine":"moli"}}`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	configured := runSurfaceToolsCheck(t, "--config", configPath, "tools", "check", "--tool", "browser")
	assertSurfaceBrowserTool(t, configured, "ok", moliPath)

	t.Setenv("SKIXX_BROWSER_BIN", chromePath)
	requested := runSurfaceToolsCheck(t, "tools", "check", "--tool", "browser", "--engine", "chrome")
	assertSurfaceBrowserTool(t, requested, "ok", chromePath)

	t.Setenv("PATH", t.TempDir())
	t.Setenv("SKIXX_BROWSER_BIN", "")
	missing := runSurfaceToolsCheck(t, "tools", "check", "--tool", "browser", "--engine", "obscura")
	assertSurfaceBrowserTool(t, missing, "missing", "")
	hints := strings.ToLower(strings.Join(missing.InstallHints, "\n"))
	if !strings.Contains(hints, "obscura") || !strings.Contains(hints, "skixx_browser_bin") {
		t.Fatalf("obscura install hints = %q, want obscura and SKIXX_BROWSER_BIN", hints)
	}
}

type surfaceToolStatus struct {
	Tool         string   `json:"tool"`
	Status       string   `json:"status"`
	Path         string   `json:"path"`
	InstallHints []string `json:"install_hints"`
}

func runSurfaceToolsCheck(t *testing.T, args ...string) surfaceToolStatus {
	t.Helper()
	stdout, stderr, err := executeSurfaceCLI(t, cli.Dependencies{}, args...)
	if err != nil {
		t.Fatalf("execute %q: %v\nstderr: %s", strings.Join(args, " "), err, stderr)
	}
	var report struct {
		Tools []surfaceToolStatus `json:"tools"`
	}
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("decode tools check JSON %q: %v", stdout, err)
	}
	if len(report.Tools) != 1 {
		t.Fatalf("tools check items = %d, want 1: %s", len(report.Tools), stdout)
	}
	return report.Tools[0]
}

func assertSurfaceBrowserTool(
	t *testing.T,
	status surfaceToolStatus,
	wantStatus string,
	wantPath string,
) {
	t.Helper()
	if status.Tool != "browser" || status.Status != wantStatus || status.Path != wantPath {
		t.Fatalf("browser tool status = %#v, want browser %s at %q", status, wantStatus, wantPath)
	}
}

func TestToolsCheckAcceptsLegacyChromiumInputAlias(t *testing.T) {
	binDir := t.TempDir()
	moliPath := writeSurfaceExecutable(t, filepath.Join(binDir, "moli"))
	chromePath := writeSurfaceExecutable(t, filepath.Join(binDir, "chromium"))
	_ = moliPath
	t.Setenv("PATH", binDir)
	t.Setenv("SKIXX_BROWSER_BIN", chromePath)
	t.Setenv("ROD_BROWSER_BIN", "")
	t.Setenv("SKIXX_TRAFILATURA_PYTHON", filepath.Join(t.TempDir(), "missing-python"))

	stdout, stderr, err := executeSurfaceCLI(t, cli.Dependencies{},
		"tools", "check", "--tool", "chromium", "--engine", "chrome")
	if err != nil {
		t.Fatalf("tools check legacy chromium alias: %v\nstderr: %s", err, stderr)
	}
	var report struct {
		Tools []struct {
			Tool   string `json:"tool"`
			Status string `json:"status"`
			Path   string `json:"path"`
		} `json:"tools"`
	}
	if decodeErr := json.Unmarshal([]byte(stdout), &report); decodeErr != nil {
		t.Fatalf("decode tools check JSON %q: %v", stdout, decodeErr)
	}
	if len(report.Tools) != 1 || report.Tools[0].Tool != "browser" ||
		report.Tools[0].Status != "ok" || report.Tools[0].Path != chromePath {
		t.Fatalf("legacy alias report = %#v, want browser ok at %q", report.Tools, chromePath)
	}
}

type surfaceEngineService struct {
	catalog cli.BrowserEngineCatalog
	err     error
}

func (service surfaceEngineService) Engines(context.Context) (cli.BrowserEngineCatalog, error) {
	return service.catalog, service.err
}

func TestBrowserEnginesUsesInjectedServiceAndPropagatesErrors(t *testing.T) {
	catalog := cli.BrowserEngineCatalog{
		Default: browser.EngineMoli,
		Engines: []cli.BrowserEngineInfo{{
			Engine:       browser.EngineMoli,
			Default:      true,
			Capabilities: browser.EngineCapabilities{StatelessPage: true},
			Limitations:  []string{"headless only"},
			Path:         "/opt/moli",
		}},
	}
	stdout, stderr, err := executeSurfaceCLI(t, cli.Dependencies{
		BrowserEngines: surfaceEngineService{catalog: catalog},
	}, "browser", "engines")
	if err != nil {
		t.Fatalf("injected browser engines error = %v\nstderr: %s", err, stderr)
	}
	document := decodeSurfaceEngineDocument(t, stdout)
	if document.Default != "moli" || len(document.Engines) != 1 || document.Engines[0].Path != "/opt/moli" {
		t.Fatalf("injected engines document = %#v, want moli at /opt/moli", document)
	}
	_, stderr, err = executeSurfaceCLI(t, cli.Dependencies{
		BrowserEngines: surfaceEngineService{err: errors.New("catalog unavailable")},
	}, "browser", "engines")
	if err == nil || !strings.Contains(stderr, "catalog unavailable") {
		t.Fatalf("browser engines service error = %v, stderr = %q, want catalog unavailable", err, stderr)
	}
}

func TestBrowserBinStaysScopedToConfiguredEngineOnOverrides(t *testing.T) {
	binDir := t.TempDir()
	moliPath := writeSurfaceExecutable(t, filepath.Join(binDir, "moli"))
	chromePath := writeSurfaceExecutable(t, filepath.Join(binDir, "chromium"))
	t.Setenv("PATH", binDir)
	t.Setenv("SKIXX_BROWSER_BIN", "")
	t.Setenv("ROD_BROWSER_BIN", "")
	configPath := filepath.Join(t.TempDir(), "config.json")
	body := fmt.Sprintf(`{"browser":{"engine":"chrome","bin":%q}}`, chromePath)
	if err := os.WriteFile(configPath, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	status := runSurfaceToolsCheck(t, "--config", configPath,
		"tools", "check", "--tool", "browser", "--engine", "moli")
	assertSurfaceBrowserTool(t, status, "ok", moliPath)

	stdout, stderr, err := executeSurfaceCLI(t, cli.Dependencies{},
		"--config", configPath, "browser", "engines", "--engine", "moli")
	if err != nil {
		t.Fatalf("browser engines with config bin and override: %v\nstderr: %s", err, stderr)
	}
	document := decodeSurfaceEngineDocument(t, stdout)
	paths := map[string]string{}
	for _, engine := range document.Engines {
		paths[engine.Engine] = engine.Path
	}
	if paths["moli"] != moliPath || paths["chrome"] != chromePath {
		t.Fatalf("engine paths = %#v, want moli %q and chrome %q", paths, moliPath, chromePath)
	}
}
