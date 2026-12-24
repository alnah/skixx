package browser

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/alnah/skixx/internal/browser/cdp"
)

const (
	maxProcessDiagnosticsBytes = 4096
	chromeSandboxHint          = "hint: if Chrome runs in a confined sandbox or container, set ROD_NO_SANDBOX=1"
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
	if len(text) > maxProcessDiagnosticsBytes {
		text = text[len(text)-maxProcessDiagnosticsBytes:]
	}
	return text
}

// appendChromeDiagnostics adds captured Chrome stderr and the sandbox hint to err.
func appendChromeDiagnostics(err error, output string, includeHint bool) error {
	if err == nil {
		return nil
	}
	detail := collapseProcessOutput(output)
	if detail != "" {
		err = fmt.Errorf("%w: stderr: %s", err, detail)
	}
	if includeHint && !strings.Contains(err.Error(), "ROD_NO_SANDBOX=1") {
		err = fmt.Errorf("%w: %s", err, chromeSandboxHint)
	}
	return err
}

// chromeConnectionError decorates a closed Chrome CDP transport with the
// sandbox hint, keeping protocol errors unchanged.
func chromeConnectionError(err error) error {
	if err == nil || strings.Contains(err.Error(), "ROD_NO_SANDBOX=1") {
		return err
	}
	if _, ok := errors.AsType[*cdp.ProtocolError](err); ok {
		return err
	}
	lower := strings.ToLower(err.Error())
	if !strings.Contains(lower, "read cdp message") &&
		!strings.Contains(lower, "cdp client closed") &&
		!strings.Contains(lower, "eof") &&
		!strings.Contains(lower, "broken pipe") &&
		!strings.Contains(lower, "connection reset") {
		return err
	}
	return fmt.Errorf("%w: %s", err, chromeSandboxHint)
}

// stderrOutput returns the captured Chrome stderr tail, if any.
func (result LaunchResult) stderrOutput() string {
	if result.diagnostics == nil {
		return ""
	}
	return result.diagnostics.String()
}
