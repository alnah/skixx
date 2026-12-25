package cli_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

type hintedEngineFailure struct {
	cause error
	hint  string
}

func (err *hintedEngineFailure) Error() string {
	return err.cause.Error()
}

func (err *hintedEngineFailure) Unwrap() error {
	return err.cause
}

func (err *hintedEngineFailure) Hint() string {
	return err.hint
}

func TestBrowserEngineUnavailableUsesStructuredHint(t *testing.T) {
	const hint = "if Chrome runs in a confined sandbox or container, set ROD_NO_SANDBOX=1; " +
		"inspect the daemon log for launch stderr"
	failure := &hintedEngineFailure{
		cause: fmt.Errorf(
			"%w: connect Chrome CDP: read cdp message: unexpected EOF",
			browser.ErrEngineUnavailable,
		),
		hint: hint,
	}
	document, stderr, runErr := executeEngineFailure(t, failure)
	if runErr == nil {
		t.Fatal("execute browser page list error = nil, want JSON error")
	}
	if document.Error.Code != "browser_engine_unavailable" {
		t.Fatalf("error.code = %q, want browser_engine_unavailable; stderr = %q", document.Error.Code, stderr)
	}
	if document.Error.Hint != hint {
		t.Fatalf("error.hint = %q, want %q", document.Error.Hint, hint)
	}
	if strings.Contains(document.Error.Message, "ROD_NO_SANDBOX=1") {
		t.Fatalf("error.message = %q, want hint outside message", document.Error.Message)
	}
}
