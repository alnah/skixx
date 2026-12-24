package cli

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

// browserTreePaths lists every public browser command path of the target tree.
var browserTreePaths = [][]string{
	{"browser", "engines"},
	{"browser", "session", "start"},
	{"browser", "session", "stop"},
	{"browser", "session", "status"},
	{"browser", "session", "connect"},
	{"browser", "page", "open"},
	{"browser", "page", "list"},
	{"browser", "page", "select"},
	{"browser", "page", "close"},
	{"browser", "interact", "click"},
	{"browser", "interact", "type"},
	{"browser", "interact", "wait"},
	{"browser", "capture", "screenshot"},
	{"browser", "capture", "pdf"},
	{"browser", "capture", "download"},
	{"browser", "inspect", "accessibility"},
	{"browser", "inspect", "challenge"},
	{"browser", "inspect", "metadata"},
	{"browser", "maintenance", "prune"},
	{"browser", "maintenance", "reap"},
}

// browserScopedPaths lists browser commands that carry the state scope flag.
var browserScopedPaths = [][]string{
	{"browser", "session", "start"},
	{"browser", "session", "stop"},
	{"browser", "session", "status"},
	{"browser", "session", "connect"},
	{"browser", "page", "open"},
	{"browser", "page", "list"},
	{"browser", "page", "select"},
	{"browser", "page", "close"},
	{"browser", "maintenance", "prune"},
	{"browser", "maintenance", "reap"},
}

func TestBrowserCommandTreeRegistration(t *testing.T) {
	root := NewRootCommand(defaultTestDependencies())

	for _, path := range browserTreePaths {
		t.Run(strings.Join(path, " "), func(t *testing.T) {
			command, _, err := root.Find(path)
			if err != nil {
				t.Fatalf("find browser command %v: %v", path, err)
			}

			wantPath := "skixx " + strings.Join(path, " ")
			if command.CommandPath() != wantPath {
				t.Fatalf("command path = %q, want %q", command.CommandPath(), wantPath)
			}

			wantID := strings.Join(path, ".")
			if got := command.Annotations[commandIDAnnotation]; got != wantID {
				t.Fatalf("%s command ID annotation = %q, want %q", wantPath, got, wantID)
			}
		})
	}
}

func TestBrowserScopeFlagReplacesLocalAndGlobalFlags(t *testing.T) {
	root := NewRootCommand(defaultTestDependencies())

	for _, path := range browserScopedPaths {
		t.Run(strings.Join(path, " "), func(t *testing.T) {
			command, _, err := root.Find(path)
			if err != nil {
				t.Fatalf("find browser command %v: %v", path, err)
			}
			if !commandFlagExists(command, "scope") {
				t.Fatalf("%s exposes no --scope flag", command.CommandPath())
			}
			for _, legacy := range []string{"local", "global"} {
				if commandFlagExists(command, legacy) {
					t.Fatalf("%s still exposes --%s, want --scope only", command.CommandPath(), legacy)
				}
			}
		})
	}
}

func TestBrowserSessionCommandsRouteScope(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		assert func(*testing.T, *fakeBrowser)
	}{
		{
			name: "start local",
			args: []string{
				"browser", "session", "start",
				"--scope", "local", "--profile", "alexis", "--show",
			},
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.StartRequest{Scope: "local", Profile: "alexis", Show: true}
				if !reflect.DeepEqual(fake.start, want) {
					t.Fatalf("start request = %#v, want %#v", fake.start, want)
				}
			},
		},
		{
			name: "stop global",
			args: []string{
				"browser", "session", "stop",
				"--scope", "global", "--profile", "alexis", "--yes",
			},
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.StopRequest{Scope: "global", Profile: "alexis"}
				if !reflect.DeepEqual(fake.stop, want) {
					t.Fatalf("stop request = %#v, want %#v", fake.stop, want)
				}
			},
		},
		{
			name: "status auto",
			args: []string{
				"browser", "session", "status",
				"--scope", "auto", "--profile", "alexis",
			},
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.StatusRequest{Scope: "auto", Profile: "alexis"}
				if !reflect.DeepEqual(fake.status, want) {
					t.Fatalf("status request = %#v, want %#v", fake.status, want)
				}
			},
		},
		{
			name: "status default auto",
			args: []string{"browser", "session", "status"},
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				if fake.status.Scope != "auto" {
					t.Fatalf("default status scope = %q, want auto", fake.status.Scope)
				}
			},
		},
		{
			name: "connect local",
			args: []string{
				"browser", "session", "connect", "127.0.0.1:9222",
				"--scope", "local",
			},
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.ConnectRequest{Scope: "local", HostPort: "127.0.0.1:9222"}
				if !reflect.DeepEqual(fake.connect, want) {
					t.Fatalf("connect request = %#v, want %#v", fake.connect, want)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()

			stdout, stderr, err := harness.execute(tt.args...)
			if err != nil {
				t.Fatalf("execute %q: %v\nstderr: %s", strings.Join(tt.args, " "), err, stderr)
			}
			assertJSONType(t, stdout, "browser_status")
			tt.assert(t, harness.browser)
		})
	}
}

func TestBrowserScopeRejectsUnknownValue(t *testing.T) {
	assertBrowserCommandSucceeds(t, "browser", "session", "start", "--scope", "auto")

	harness := newCommandHarness()
	stdout, stderr, err := harness.execute("browser", "session", "start", "--scope", "everywhere")
	if err == nil {
		t.Fatal("execute browser session start --scope everywhere: error = nil, want invalid arguments")
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty stdout", stdout)
	}
	document := decodeSingleJSONErrorDocument(t, stderr)
	if document.Error.Code != "invalid_arguments" {
		t.Fatalf("error.code = %q, want invalid_arguments", document.Error.Code)
	}
	if !strings.Contains(document.Error.Message, "everywhere") {
		t.Fatalf("error.message = %q, want rejected scope value", document.Error.Message)
	}
	if harness.browser.start.Scope != "" {
		t.Fatalf("start request = %#v, want no provider call", harness.browser.start)
	}
}

func TestBrowserScopeRejectsLegacyLocalAndGlobalFlags(t *testing.T) {
	for _, legacy := range []string{"--local", "--global"} {
		t.Run(legacy, func(t *testing.T) {
			assertBrowserCommandSucceeds(t, "browser", "session", "status", "--scope", "auto")

			harness := newCommandHarness()
			stdout, stderr, err := harness.execute("browser", "session", "status", legacy)
			if err == nil {
				t.Fatalf("execute browser session status %s: error = nil, want invalid arguments", legacy)
			}
			if stdout != "" {
				t.Fatalf("stdout = %q, want empty stdout", stdout)
			}
			document := decodeSingleJSONErrorDocument(t, stderr)
			if document.Error.Code != "invalid_arguments" {
				t.Fatalf("error.code = %q, want invalid_arguments", document.Error.Code)
			}
			if harness.browser.status.Scope != "" {
				t.Fatalf("status request = %#v, want no provider call", harness.browser.status)
			}
		})
	}
}

func TestBrowserPageCommandsRouteRequests(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantType string
		assert   func(*testing.T, *fakeBrowser)
	}{
		{
			name: "open",
			args: []string{
				"browser", "page", "open", "https://example.test",
				"--profile", "alexis", "--session", "research",
			},
			wantType: "browser_page",
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.OpenPageRequest{
					URL:         "https://example.test",
					ProfileName: "alexis",
					SessionName: "research",
				}
				if !reflect.DeepEqual(fake.open, want) {
					t.Fatalf("open request = %#v, want %#v", fake.open, want)
				}
			},
		},
		{
			name: "list",
			args: []string{
				"browser", "page", "list",
				"--profile", "alexis", "--session", "research",
			},
			wantType: "browser_pages",
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.SessionRequest{ProfileName: "alexis", SessionName: "research"}
				if !reflect.DeepEqual(fake.pages, want) {
					t.Fatalf("pages request = %#v, want %#v", fake.pages, want)
				}
			},
		},
		{
			name: "select",
			args: []string{
				"browser", "page", "select", "page-2",
				"--profile", "alexis", "--session", "research",
			},
			wantType: "browser_page",
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				assertPageSelection(t, fake.page, "page-2")
			},
		},
		{
			name: "close",
			args: []string{
				"browser", "page", "close", "page-2",
				"--profile", "alexis", "--session", "research",
				"--yes",
			},
			wantType: "browser_operation",
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				assertPageSelection(t, fake.closePage, "page-2")
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()

			stdout, stderr, err := harness.execute(tt.args...)
			if err != nil {
				t.Fatalf("execute %q: %v\nstderr: %s", strings.Join(tt.args, " "), err, stderr)
			}
			assertJSONType(t, stdout, tt.wantType)
			tt.assert(t, harness.browser)
		})
	}
}

func TestBrowserInteractCommandsRouteRequests(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		assert func(*testing.T, *fakeBrowser)
	}{
		{
			name: "click",
			args: []string{
				"browser", "interact", "click", "#accept",
				"--page", "page-2", "--host", "127.0.0.1:9222",
			},
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.InteractionRequest{
					PageID:   "page-2",
					Selector: "#accept",
					Host:     "127.0.0.1:9222",
				}
				if !reflect.DeepEqual(fake.click, want) {
					t.Fatalf("click request = %#v, want %#v", fake.click, want)
				}
			},
		},
		{
			name: "type",
			args: []string{
				"browser", "interact", "type", "textarea", "hello",
				"--page", "page-2", "--host", "127.0.0.1:9222",
			},
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.InputRequest{
					PageID:   "page-2",
					Selector: "textarea",
					Text:     "hello",
					Host:     "127.0.0.1:9222",
				}
				if !reflect.DeepEqual(fake.input, want) {
					t.Fatalf("type request = %#v, want %#v", fake.input, want)
				}
			},
		},
		{
			name: "wait visible",
			args: []string{
				"browser", "interact", "wait", ".ready",
				"--page", "page-2", "--state", "visible",
			},
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.WaitRequest{
					PageID:   "page-2",
					Selector: ".ready",
					State:    browser.WaitVisible,
				}
				if !reflect.DeepEqual(fake.wait, want) {
					t.Fatalf("wait request = %#v, want %#v", fake.wait, want)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()

			stdout, stderr, err := harness.execute(tt.args...)
			if err != nil {
				t.Fatalf("execute %q: %v\nstderr: %s", strings.Join(tt.args, " "), err, stderr)
			}
			assertJSONType(t, stdout, "browser_operation")
			tt.assert(t, harness.browser)
		})
	}
}

func TestBrowserInteractWaitRejectsUnknownState(t *testing.T) {
	assertBrowserCommandSucceeds(
		t,
		"browser", "interact", "wait", ".ready", "--page", "page-2", "--state", "visible",
	)

	harness := newCommandHarness()
	stdout, stderr, err := harness.execute("browser", "interact", "wait", ".ready", "--state", "detached")
	if err == nil {
		t.Fatal("execute browser interact wait --state detached: error = nil, want invalid arguments")
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty stdout", stdout)
	}
	document := decodeSingleJSONErrorDocument(t, stderr)
	if document.Error.Code != "invalid_arguments" {
		t.Fatalf("error.code = %q, want invalid_arguments", document.Error.Code)
	}
	if !strings.Contains(document.Error.Message, "detached") {
		t.Fatalf("error.message = %q, want rejected wait state", document.Error.Message)
	}
	if harness.browser.wait.Selector != "" {
		t.Fatalf("wait request = %#v, want no provider call", harness.browser.wait)
	}
}

func TestBrowserCaptureCommandsRouteOutputFile(t *testing.T) {
	t.Run("screenshot", func(t *testing.T) {
		harness := newCommandHarness()
		outputPath := filepath.Join(t.TempDir(), "shot.png")

		stdout, stderr, err := harness.execute(
			"browser", "capture", "screenshot", "https://example.test",
			"--output-file", outputPath, "--full-page",
		)
		if err != nil {
			t.Fatalf("execute browser capture screenshot: %v\nstderr: %s", err, stderr)
		}
		assertArtifactManifest(t, stdout, wantArtifact{Path: outputPath, ContentType: "image/png"})

		request := harness.browser.screenshot
		if request.Path != outputPath {
			t.Fatalf("screenshot path = %q, want %q", request.Path, outputPath)
		}
		if request.URL != "https://example.test" {
			t.Fatalf("screenshot URL = %q, want https://example.test", request.URL)
		}
		if !request.FullPage {
			t.Fatalf("screenshot request = %#v, want full page", request)
		}
	})

	t.Run("pdf", func(t *testing.T) {
		harness := newCommandHarness()
		outputPath := filepath.Join(t.TempDir(), "page.pdf")

		stdout, stderr, err := harness.execute(
			"browser", "capture", "pdf", "https://example.test",
			"--output-file", outputPath,
		)
		if err != nil {
			t.Fatalf("execute browser capture pdf: %v\nstderr: %s", err, stderr)
		}
		assertArtifactManifest(t, stdout, wantArtifact{Path: outputPath, ContentType: "application/pdf"})

		request := harness.browser.pdf
		if request.Path != outputPath {
			t.Fatalf("pdf path = %q, want %q", request.Path, outputPath)
		}
		if request.URL != "https://example.test" {
			t.Fatalf("pdf URL = %q, want https://example.test", request.URL)
		}
	})

	t.Run("download", func(t *testing.T) {
		harness := newCommandHarness()
		outputPath := filepath.Join(t.TempDir(), "file.bin")

		stdout, stderr, err := harness.execute(
			"browser", "capture", "download", "a.save",
			"--output-file", outputPath, "--page", "page-2",
		)
		if err != nil {
			t.Fatalf("execute browser capture download: %v\nstderr: %s", err, stderr)
		}
		assertArtifactManifest(t, stdout, wantArtifact{Path: outputPath, ContentType: "application/pdf"})

		request := harness.browser.download
		if request.Path != outputPath {
			t.Fatalf("download path = %q, want %q", request.Path, outputPath)
		}
		if request.Selector != "a.save" {
			t.Fatalf("download selector = %q, want a.save", request.Selector)
		}
		if request.PageID != "page-2" {
			t.Fatalf("download page = %q, want page-2", request.PageID)
		}
	})
}

func TestBrowserInspectCommandsRouteRequests(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantType string
		assert   func(*testing.T, *fakeBrowser)
	}{
		{
			name: "accessibility",
			args: []string{
				"browser", "inspect", "accessibility",
				"--max-depth", "3", "--profile", "alexis", "--session", "research", "--page", "page-2",
			},
			wantType: "browser_accessibility_tree",
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.AccessibilityRequest{
					ProfileName: "alexis",
					SessionName: "research",
					PageID:      "page-2",
					MaxDepth:    3,
				}
				if !reflect.DeepEqual(fake.ax, want) {
					t.Fatalf("accessibility request = %#v, want %#v", fake.ax, want)
				}
			},
		},
		{
			name: "challenge",
			args: []string{
				"browser", "inspect", "challenge",
				"--profile", "alexis", "--session", "research", "--page", "page-2",
			},
			wantType: "browser_challenge",
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.ManualChallengeRequest{
					ProfileName: "alexis",
					SessionName: "research",
					PageID:      "page-2",
				}
				if !reflect.DeepEqual(fake.challenge, want) {
					t.Fatalf("challenge request = %#v, want %#v", fake.challenge, want)
				}
			},
		},
		{
			name: "metadata",
			args: []string{
				"browser", "inspect", "metadata", "https://example.test",
				"--max-header-bytes", "2048",
			},
			wantType: "browser_response_metadata",
			assert: func(t *testing.T, fake *fakeBrowser) {
				t.Helper()
				want := browser.ResponseMetadataRequest{URL: "https://example.test", MaxHeaderBytes: 2048}
				if !reflect.DeepEqual(fake.metadata, want) {
					t.Fatalf("metadata request = %#v, want %#v", fake.metadata, want)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()

			stdout, stderr, err := harness.execute(tt.args...)
			if err != nil {
				t.Fatalf("execute %q: %v\nstderr: %s", strings.Join(tt.args, " "), err, stderr)
			}
			assertJSONType(t, stdout, tt.wantType)
			tt.assert(t, harness.browser)
		})
	}
}

func TestBrowserMaintenanceCommandsRouteFlags(t *testing.T) {
	t.Run("prune", func(t *testing.T) {
		harness := newCommandHarness()

		stdout, stderr, err := harness.execute(
			"browser", "maintenance", "prune",
			"--profile", "alexis", "--dry-run", "--strict",
		)
		if err != nil {
			t.Fatalf("execute browser maintenance prune: %v\nstderr: %s", err, stderr)
		}
		assertJSONType(t, stdout, "browser_prune")

		want := browser.MaintenanceOptions{Profile: "alexis", DryRun: true}
		if !reflect.DeepEqual(harness.browser.pruneOptions, want) {
			t.Fatalf("prune options = %#v, want %#v", harness.browser.pruneOptions, want)
		}
	})

	t.Run("reap", func(t *testing.T) {
		harness := newCommandHarness()

		stdout, stderr, err := harness.execute(
			"browser", "maintenance", "reap",
			"--profile", "alexis", "--all", "--dry-run", "--strict",
		)
		if err != nil {
			t.Fatalf("execute browser maintenance reap: %v\nstderr: %s", err, stderr)
		}
		assertJSONType(t, stdout, "browser_reap")

		want := browser.ReapOptions{All: true, DryRun: true, Profile: "alexis"}
		if !reflect.DeepEqual(harness.browser.reapOptions, want) {
			t.Fatalf("reap options = %#v, want %#v", harness.browser.reapOptions, want)
		}
	})
}

func TestBrowserLegacyCommandPathsAreAbsent(t *testing.T) {
	legacy := [][]string{
		{"browser", "start"},
		{"browser", "open", "https://example.test"},
		{"browser", "pages"},
		{"browser", "page", "page-2"},
		{"browser", "close-page", "page-2"},
		{"browser", "click", "#accept"},
		{"browser", "input", "textarea", "hello"},
		{"browser", "wait", ".ready"},
		{"browser", "screenshot", "https://example.test", "shot.png"},
		{"browser", "pdf", "https://example.test", "page.pdf"},
		{"browser", "download", "a.save", "file.bin"},
		{"browser", "metadata", "https://example.test"},
		{"browser", "ax-tree"},
		{"browser", "challenge"},
		{"browser", "prune"},
		{"browser", "reap"},
	}

	for _, args := range legacy {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			harness := newCommandHarness()

			_, _, err := harness.execute(args...)
			if err == nil {
				t.Fatalf("execute legacy path %q: error = nil, want command not found", strings.Join(args, " "))
			}
		})
	}
}

func TestSchemaExposesBrowserCommandIDs(t *testing.T) {
	harness := newCommandHarness()

	stdout, stderr, err := harness.execute("schema")
	if err != nil {
		t.Fatalf("execute schema: %v\nstderr: %s", err, stderr)
	}

	var document schemaDocument
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("decode schema JSON: %v", err)
	}

	var got []string
	for _, command := range document.Commands {
		id := string(command.ID)
		if strings.HasPrefix(id, "browser.") {
			got = append(got, id)
		}
	}

	want := make([]string, 0, len(browserTreePaths))
	for _, path := range browserTreePaths {
		want = append(want, strings.Join(path, "."))
	}
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Fatalf("schema browser command IDs = %v, want %v", got, want)
	}
}

// assertBrowserCommandSucceeds proves a browser command path exists and runs.
func assertBrowserCommandSucceeds(t *testing.T, args ...string) {
	t.Helper()

	harness := newCommandHarness()
	if _, stderr, err := harness.execute(args...); err != nil {
		t.Fatalf("execute %q: %v\nstderr: %s", strings.Join(args, " "), err, stderr)
	}
}
