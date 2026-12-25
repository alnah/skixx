package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/cli"
)

type failingEngineBrowser struct {
	cli.BrowserService
	err error
}

func (fake failingEngineBrowser) ListPages(
	context.Context,
	browser.SessionRequest,
) ([]browser.PageInfo, error) {
	return nil, fake.err
}

func TestBrowserEngineErrorCatalogAndGuidance(t *testing.T) {
	tests := []struct {
		code      string
		err       error
		wantExit  int
		hintParts []string
	}{
		{
			code:      "browser_engine_unknown",
			err:       errors.Join(errors.New("select engine"), browser.ErrEngineUnknown),
			wantExit:  exitInvalidArgument,
			hintParts: []string{"moli", "obscura", "chrome"},
		},
		{
			code:      "browser_engine_not_installed",
			err:       errors.Join(errors.New("resolve binary"), browser.ErrEngineNotInstalled),
			wantExit:  exitLocalFailure,
			hintParts: []string{"install", "select"},
		},
		{
			code:      "browser_engine_unavailable",
			err:       errors.Join(errors.New("launch engine"), browser.ErrEngineUnavailable),
			wantExit:  exitLocalFailure,
			hintParts: []string{"runtime", "image"},
		},
		{
			code: "browser_capability_unsupported",
			err: &browser.CapabilityUnsupportedError{
				Engine:     browser.EngineObscura,
				Capability: browser.CapabilityDownload,
			},
			wantExit:  exitInvalidArgument,
			hintParts: []string{"skixx browser engines", "web fetch --raw"},
		},
		{
			code:      "browser_engine_profile_mismatch",
			err:       errors.Join(errors.New("load state"), browser.ErrEngineProfileMismatch),
			wantExit:  exitLocalFailure,
			hintParts: []string{"engine", "profile"},
		},
	}

	catalog := cli.ErrorCatalog()
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			found := false
			for _, info := range catalog {
				if info.Code != tt.code {
					continue
				}
				found = true
				if strings.TrimSpace(info.Description) == "" {
					t.Fatalf("catalog description for %q is empty", tt.code)
				}
			}
			if !found {
				t.Fatalf("ErrorCatalog missing %q", tt.code)
			}

			if got := cli.ExitCode(tt.err); got != tt.wantExit {
				t.Fatalf("ExitCode(%q) = %d, want %d", tt.code, got, tt.wantExit)
			}

			document, stderr, runErr := executeEngineFailure(t, tt.err)
			if runErr == nil {
				t.Fatal("execute browser page list error = nil, want JSON error")
			}
			if got := cli.ExitCode(runErr); got != tt.wantExit {
				t.Fatalf("CLI ExitCode(%q) = %d, want %d", tt.code, got, tt.wantExit)
			}
			if strings.TrimSpace(stderr) == "" || document.Error.Code != tt.code {
				t.Fatalf("error.code = %q, want %q; stderr = %q", document.Error.Code, tt.code, stderr)
			}
			if strings.TrimSpace(document.Error.Hint) == "" {
				t.Fatalf("error.hint for %q is empty", tt.code)
			}
			if strings.TrimSpace(document.Error.Docs) == "" {
				t.Fatalf("error.docs for %q is empty", tt.code)
			}
			lowerHint := strings.ToLower(document.Error.Hint)
			for _, part := range tt.hintParts {
				if !strings.Contains(lowerHint, strings.ToLower(part)) {
					t.Fatalf("hint %q does not contain %q", document.Error.Hint, part)
				}
			}
		})
	}
}

func executeEngineFailure(t *testing.T, failure error) (engineErrorDocument, string, error) {
	t.Helper()
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command := cli.NewRootCommand(cli.Dependencies{
		Browser: failingEngineBrowser{err: failure},
	})
	command.SetOut(&stdout)
	command.SetErr(&stderr)
	command.SetArgs([]string{"browser", "page", "list"})
	runErr := command.Execute()
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty stdout on failure", stdout.String())
	}
	var document engineErrorDocument
	if err := json.Unmarshal(stderr.Bytes(), &document); err != nil {
		t.Fatalf("decode error document %q: %v", stderr.String(), err)
	}
	return document, stderr.String(), runErr
}

type engineErrorDocument struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Hint    string `json:"hint"`
		Docs    string `json:"docs"`
	} `json:"error"`
}

const (
	exitInvalidArgument = 2
	exitLocalFailure    = 3
)
