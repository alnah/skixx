package cli_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/cli"
	"github.com/alnah/skixx/internal/supervisor"
)

type defaultScopeBrowser struct {
	cli.BrowserService
	started browser.StartRequest
}

func (fake *defaultScopeBrowser) Start(
	_ context.Context,
	request browser.StartRequest,
) (browser.BrowserStatus, error) {
	fake.started = request
	return browser.BrowserStatus{Status: "running"}, nil
}

func TestBrowserSessionStartDefaultsToLocalScope(t *testing.T) {
	fake := &defaultScopeBrowser{}
	if _, stderr, err := executeSurfaceCLI(
		t, cli.Dependencies{Browser: fake}, "browser", "session", "start",
	); err != nil {
		t.Fatalf("browser session start error = %v\nstderr: %s", err, stderr)
	}
	if fake.started.Scope != "local" {
		t.Fatalf("default session start scope = %q, want local", fake.started.Scope)
	}
}

func TestCapabilityHintsMatchUnsupportedCapability(t *testing.T) {
	outputFile := filepath.Join(t.TempDir(), "file.bin")
	tests := []struct {
		name       string
		capability browser.Capability
		args       []string
		wantParts  []string
		notParts   []string
	}{
		{
			name:       "download",
			capability: browser.CapabilityDownload,
			args: []string{
				"browser", "capture", "download", "#file", "--yes",
				"--output-file", outputFile, "--engine", "obscura",
			},
			wantParts: []string{"web fetch --raw"},
		},
		{
			name:       "persistent sessions",
			capability: browser.CapabilityPersistentSessions,
			args:       []string{"browser", "session", "start", "--engine", "obscura"},
			wantParts:  []string{"moli", "chrome"},
			notParts:   []string{"web fetch --raw"},
		},
		{
			name:       "accessibility",
			capability: browser.CapabilityAccessibility,
			args:       []string{"browser", "inspect", "accessibility", "--engine", "obscura"},
			wantParts:  []string{"moli", "chrome"},
			notParts:   []string{"web fetch --raw"},
		},
		{
			name:       "headful",
			capability: browser.CapabilityHeadful,
			args:       []string{"browser", "session", "start", "--show", "--engine", "moli"},
			wantParts:  []string{"--show", "chrome"},
			notParts:   []string{"web fetch --raw"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := &surfaceBrowser{err: &browser.CapabilityUnsupportedError{
				Engine:     browser.EngineObscura,
				Capability: test.capability,
			}}
			_, stderr, err := executeSurfaceCLI(t, cli.Dependencies{Browser: fake}, test.args...)
			if err == nil {
				t.Fatal("command error = nil, want browser_capability_unsupported")
			}
			var document struct {
				Error struct {
					Code string `json:"code"`
					Hint string `json:"hint"`
				} `json:"error"`
			}
			if decodeErr := json.Unmarshal([]byte(stderr), &document); decodeErr != nil {
				t.Fatalf("decode error JSON %q: %v", stderr, decodeErr)
			}
			if document.Error.Code != "browser_capability_unsupported" {
				t.Fatalf("error code = %q, want browser_capability_unsupported", document.Error.Code)
			}
			lowerHint := strings.ToLower(document.Error.Hint)
			for _, part := range test.wantParts {
				if !strings.Contains(lowerHint, strings.ToLower(part)) {
					t.Fatalf("hint %q does not contain %q", document.Error.Hint, part)
				}
			}
			for _, part := range test.notParts {
				if strings.Contains(lowerHint, strings.ToLower(part)) {
					t.Fatalf("hint %q unexpectedly contains %q", document.Error.Hint, part)
				}
			}
		})
	}
}

func TestDaemonConfigMismatchCarriesRestartHint(t *testing.T) {
	fake := &surfaceBrowser{err: supervisor.ErrDaemonConfig}
	_, stderr, err := executeSurfaceCLI(
		t, cli.Dependencies{Browser: fake}, "browser", "session", "start",
	)
	if err == nil {
		t.Fatal("command error = nil, want daemon_config_mismatch")
	}
	var document struct {
		Error struct {
			Code string `json:"code"`
			Hint string `json:"hint"`
		} `json:"error"`
	}
	if decodeErr := json.Unmarshal([]byte(stderr), &document); decodeErr != nil {
		t.Fatalf("decode error JSON %q: %v", stderr, decodeErr)
	}
	if document.Error.Code != "daemon_config_mismatch" {
		t.Fatalf("error code = %q, want daemon_config_mismatch", document.Error.Code)
	}
	if !strings.Contains(strings.ToLower(document.Error.Hint), "daemon stop") {
		t.Fatalf("hint = %q, want daemon stop guidance", document.Error.Hint)
	}
}
