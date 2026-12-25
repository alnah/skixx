package supervisor

import (
	"errors"
	"strings"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
)

// newCallError maps one handler error to the wire error returned to callers.
// Chromium navigation failures keep only the net::ERR_ code, so raw CDP dumps
// never leak through the daemon reply.
func newCallError(err error) *CallError {
	code := callErrorCode(err)
	message := err.Error()
	if code == CodeNavigationFailed {
		message = "navigation failed: " + chromiumNetworkCode(message)
	}
	callErr := &CallError{Code: code, Message: message, Hint: browser.ErrorHint(err)}
	if code == CodeBrowserCapabilityUnsupported {
		if capabilityErr, ok := errors.AsType[*browser.CapabilityUnsupportedError](err); ok {
			callErr.Engine = string(capabilityErr.Engine)
			callErr.Capability = string(capabilityErr.Capability)
		}
	}
	return callErr
}

// chromiumNetworkCode returns the first Chromium net::ERR_ code in message, for
// example "net::ERR_TUNNEL_CONNECTION_FAILED", or the empty string when message
// carries none.
func chromiumNetworkCode(message string) string {
	const prefix = "net::ERR_"
	start := strings.Index(message, prefix)
	if start < 0 {
		return ""
	}
	code := message[start:]
	end := len(prefix)
	for end < len(code) && isNetworkCodeByte(code[end]) {
		end++
	}
	return code[:end]
}

// isNetworkCodeByte reports whether character can follow the net::ERR_ prefix
// in a Chromium network error name: uppercase ASCII letter, digit, or
// underscore.
func isNetworkCodeByte(character byte) bool {
	switch {
	case character == '_':
		return true
	case character >= 'A' && character <= 'Z':
		return true
	case character >= '0' && character <= '9':
		return true
	default:
		return false
	}
}

// callErrorCode maps a handler error to its daemon wire code. Dedicated
// sentinels win over the generic failure code; corrupt state is checked before
// unavailable state because connectFromState wraps the former in the latter.
func callErrorCode(err error) string {
	switch {
	case errors.Is(err, errMethodNotFound):
		return CodeMethodNotFound
	case errors.Is(err, errInvalidParams):
		return CodeProtocolError
	case errors.Is(err, egress.ErrBlockedDestination):
		return CodeEgressBlocked
	}
	if code, ok := sentinelCallErrorCode(err); ok {
		return code
	}
	if chromiumNetworkCode(err.Error()) != "" {
		return CodeNavigationFailed
	}
	return CodeMethodFailed
}

// sentinelCallErrorCode maps a dedicated browser or audit sentinel to its wire
// code. Rules are matched in declaration order.
func sentinelCallErrorCode(err error) (string, bool) {
	for _, rule := range callErrorSentinelRules {
		if errors.Is(err, rule.sentinel) {
			return rule.code, true
		}
	}
	return "", false
}

// callErrorSentinelRule maps one handler sentinel to its daemon wire code.
type callErrorSentinelRule struct {
	sentinel error
	code     string
}

// callErrorSentinelRules lists the sentinel rules in match order. Corrupt state
// precedes unavailable state because connectFromState wraps the former in the
// latter; isolation unavailable precedes browser state unavailable for the same
// reason.
var callErrorSentinelRules = [...]callErrorSentinelRule{
	{sentinel: browser.ErrPolicyDenied, code: CodePolicyDenied},
	{sentinel: browser.ErrApprovalRequired, code: CodeApprovalRequired},
	{sentinel: browser.ErrEngineUnknown, code: CodeBrowserEngineUnknown},
	{sentinel: browser.ErrEngineNotInstalled, code: CodeBrowserEngineNotInstalled},
	{sentinel: browser.ErrCapabilityUnsupported, code: CodeBrowserCapabilityUnsupported},
	{sentinel: browser.ErrEngineProfileMismatch, code: CodeBrowserEngineProfileMismatch},
	{sentinel: browser.ErrEngineUnavailable, code: CodeBrowserEngineUnavailable},
	{sentinel: audit.ErrUnavailable, code: CodeAuditUnavailable},
	{sentinel: ErrBrowserIsolationUnavailable, code: CodeBrowserIsolationUnavailable},
	{sentinel: browser.ErrBrowserStateCorrupt, code: CodeBrowserStateCorrupt},
	{sentinel: browser.ErrBrowserStateUnavailable, code: CodeBrowserStateUnavailable},
	{sentinel: browser.ErrBrowserLifecycleCorrupt, code: CodeBrowserLifecycleCorrupt},
	{sentinel: browser.ErrBrowserLifecycleUnsupported, code: CodeBrowserLifecycleUnsupported},
	{sentinel: browser.ErrSelectorNotFound, code: CodeSelectorNotFound},
	{sentinel: browser.ErrElementNotInteractive, code: CodeElementNotInteractive},
	{sentinel: browser.ErrDownloadTimeout, code: CodeDownloadTimeout},
	{sentinel: browser.ErrPageNotFound, code: CodePageNotFound},
	{sentinel: browser.ErrPageLimit, code: CodePageLimit},
}
