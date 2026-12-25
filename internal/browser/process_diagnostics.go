package browser

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/alnah/skixx/internal/browser/cdp"
)

const (
	maxProcessDiagnosticsBytes        = 4096
	maxProcessDiagnosticsMessageBytes = 512
	processDiagnosticsTruncated       = "..."
	chromeSandboxHint                 = "if Chrome runs in a confined sandbox or container, set ROD_NO_SANDBOX=1; " +
		"inspect the daemon log for launch stderr"
)

// processOutputTail keeps a bounded tail of process diagnostics.
type processOutputTail struct {
	mu   sync.Mutex
	data []byte
}

// Write retains at most the last maxProcessDiagnosticsBytes written bytes.
func (tail *processOutputTail) Write(data []byte) (int, error) {
	if tail == nil {
		return len(data), nil
	}
	tail.mu.Lock()
	defer tail.mu.Unlock()
	tail.data = append(tail.data, data...)
	if len(tail.data) > maxProcessDiagnosticsBytes {
		tail.data = append([]byte(nil), tail.data[len(tail.data)-maxProcessDiagnosticsBytes:]...)
	}
	return len(data), nil
}

// String returns the bounded tail collapsed to one printable line.
func (tail *processOutputTail) String() string {
	if tail == nil {
		return ""
	}
	tail.mu.Lock()
	data := append([]byte(nil), tail.data...)
	tail.mu.Unlock()
	return collapseProcessOutput(string(data))
}

func collapseProcessOutput(output string) string {
	text := strings.Join(strings.Fields(output), " ")
	if len(text) <= maxProcessDiagnosticsMessageBytes {
		return text
	}
	suffixBytes := maxProcessDiagnosticsMessageBytes - len(processDiagnosticsTruncated)
	return processDiagnosticsTruncated + text[len(text)-suffixBytes:]
}

// ErrorHint returns the structured recovery hint carried by err, or the empty
// string when err has none.
func ErrorHint(err error) string {
	var provider hintProvider
	if errors.As(err, &provider) {
		return provider.Hint()
	}
	return ""
}

type hintProvider interface {
	Hint() string
}

type diagnosticHintError struct {
	cause error
	hint  string
}

func (err *diagnosticHintError) Error() string {
	return err.cause.Error()
}

func (err *diagnosticHintError) Unwrap() error {
	return err.cause
}

func (err *diagnosticHintError) Hint() string {
	return err.hint
}

// appendChromeDiagnostics adds captured Chrome stderr and a structured sandbox
// hint to err. The hint stays outside the error message so the CLI can publish
// it in the separate error hint field.
func appendChromeDiagnostics(err error, output string, includeHint bool) error {
	if err == nil {
		return nil
	}
	detail := collapseProcessOutput(output)
	if detail != "" && !strings.Contains(err.Error(), detail) {
		err = fmt.Errorf("%w: stderr: %s", err, detail)
	}
	if includeHint && ErrorHint(err) == "" {
		err = &diagnosticHintError{cause: err, hint: chromeSandboxHint}
	}
	return err
}

// chromeConnectionError classifies a closed Chrome CDP transport as an
// unavailable engine and attaches its sandbox hint, keeping protocol errors
// unchanged.
func chromeConnectionError(err error, output string) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*cdp.ProtocolError](err); ok {
		return err
	}
	if !errors.Is(err, ErrEngineUnavailable) && !isChromeTransportFailure(err) {
		return err
	}
	if !errors.Is(err, ErrEngineUnavailable) {
		err = fmt.Errorf("%w: %w", ErrEngineUnavailable, err)
	}
	return appendChromeDiagnostics(err, output, true)
}

// isChromeTransportFailure reports whether err describes a dead CDP transport
// or an unreachable Chrome process.
func isChromeTransportFailure(err error) bool {
	lower := strings.ToLower(err.Error())
	for _, fragment := range []string{
		"read cdp message",
		"cdp client closed",
		"eof",
		"broken pipe",
		"connection reset",
		"connection refused",
		"websocket closed",
		"dial cdp",
	} {
		if strings.Contains(lower, fragment) {
			return true
		}
	}
	return false
}

// stderrOutput returns the captured Chrome stderr tail, if any.
func (result LaunchResult) stderrOutput() string {
	if result.diagnostics == nil {
		return ""
	}
	return result.diagnostics.String()
}
