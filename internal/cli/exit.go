package cli

import (
	"errors"
	"io/fs"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
	"github.com/alnah/skixx/internal/extract"
	"github.com/alnah/skixx/internal/supervisor"
	"github.com/alnah/skixx/internal/tools"
	"github.com/alnah/skixx/internal/ytdlp"
)

// ErrNegativeResult reports a completed command whose result is negative.
var ErrNegativeResult = errors.New("negative result")

// Stable command error codes shared by error documents and help guidance.
const (
	codeInvalidArguments             = "invalid_arguments"
	codeUnknownCommand               = "unknown_command"
	codeCommandFailed                = "command_failed"
	codeApprovalRequired             = "approval_required"
	codePolicyDenied                 = "policy_denied"
	codeEgressBlocked                = "egress_blocked"
	codeFileTooLarge                 = "file_too_large"
	codeBrowserStateUnavailable      = "browser_state_unavailable"
	codeBrowserIsolationUnavailable  = "browser_isolation_unavailable"
	codeBrowserCapabilityUnsupported = "browser_capability_unsupported"
	codeBrowserEngineNotInstalled    = "browser_engine_not_installed"
	codeBrowserEngineProfileMismatch = "browser_engine_profile_mismatch"
	codeBrowserEngineUnavailable     = "browser_engine_unavailable"
	codeBrowserEngineUnknown         = "browser_engine_unknown"
	codeDaemonConfigMismatch         = "daemon_config_mismatch"
	codeBrowserStateCorrupt          = "browser_state_corrupt"
	codeBrowserLifecycleCorrupt      = "browser_lifecycle_corrupt"
	codeBrowserLifecycleUnsupported  = "browser_lifecycle_unsupported"
	codeSelectorNotFound             = "selector_not_found"
	codeElementNotInteractive        = "element_not_interactive"
	codeDownloadTimeout              = "download_timeout"
	codePageNotFound                 = "page_not_found"
	codePageLimit                    = "page_limit_reached"
	codeFormatUnavailable            = "format_unavailable"
	codeVideoUnavailable             = "video_unavailable"
	codeRateLimited                  = "rate_limited"
	codeSubtitlesMissing             = "subtitles_missing"
)

// Stable process exit statuses returned by ExitCode.
const (
	exitSuccess         = 0
	exitNegativeResult  = 1
	exitInvalidArgument = 2
	exitLocalFailure    = 3
	exitRemoteFailure   = 4
	exitPolicyRefused   = 5
)

// ExitCode maps one command error to a stable process exit status.
//
// Classification is ordered: negative result, invalid arguments, policy
// refusal, local failure, then remote failure. Unknown failures default to the
// remote failure status.
func ExitCode(err error) int {
	if err == nil {
		return exitSuccess
	}
	if errors.Is(err, ErrNegativeResult) ||
		errors.Is(err, tools.ErrMissingRequiredTools) ||
		errors.Is(err, browser.ErrSelectorNotFound) ||
		errors.Is(err, browser.ErrElementNotInteractive) ||
		errors.Is(err, browser.ErrDownloadTimeout) ||
		errors.Is(err, browser.ErrPageNotFound) ||
		errors.Is(err, browser.ErrPageLimit) ||
		errors.Is(err, ytdlp.ErrFormatUnavailable) ||
		errors.Is(err, ytdlp.ErrVideoUnavailable) ||
		errors.Is(err, ytdlp.ErrSubtitlesMissing) {
		return exitNegativeResult
	}
	if isInvalidArguments(err) {
		return exitInvalidArgument
	}
	if isPolicyRefusal(err) {
		return exitPolicyRefused
	}
	if isLocalFailure(err) {
		return exitLocalFailure
	}
	return exitRemoteFailure
}

func isInvalidArguments(err error) bool {
	if errors.Is(err, ErrUnknownCommand) ||
		errors.Is(err, browser.ErrEngineUnknown) ||
		errors.Is(err, browser.ErrCapabilityUnsupported) {
		return true
	}
	commandErr, ok := errors.AsType[*commandError](err)
	return ok && isArgumentErrorCode(commandErr.code)
}

// isArgumentErrorCode reports whether code identifies a caller mistake.
func isArgumentErrorCode(code string) bool {
	return code == codeInvalidArguments ||
		code == codeUnknownCommand ||
		code == codeBrowserCapabilityUnsupported ||
		code == codeBrowserEngineUnknown
}

func isPolicyRefusal(err error) bool {
	commandErr, ok := errors.AsType[*commandError](err)
	if ok && commandErr.code == codeApprovalRequired {
		return true
	}
	return errors.Is(err, browser.ErrPolicyDenied) ||
		errors.Is(err, browser.ErrApprovalRequired) ||
		errors.Is(err, egress.ErrBlockedDestination) ||
		errors.Is(err, audit.ErrApprovalNotTTY) ||
		errors.Is(err, audit.ErrApprovalDenied)
}

// isLocalInputFailure reports whether err stems from a local input path that is
// missing, unreadable, or not a regular file. fs.ErrInvalid covers a non-regular
// path reported by a service adapter, and errLocalInputUnavailable covers one
// rejected by the CLI. Causes match through wrapping, so a wrapped os error
// stays local even with added context.
func isLocalInputFailure(err error) bool {
	return errors.Is(err, fs.ErrNotExist) ||
		errors.Is(err, fs.ErrPermission) ||
		errors.Is(err, fs.ErrInvalid) ||
		errors.Is(err, errLocalInputUnavailable)
}

// isLocalErrorCode reports whether code identifies a local engine failure.
func isLocalErrorCode(code string) bool {
	return code == codeBrowserEngineNotInstalled ||
		code == codeBrowserEngineUnavailable ||
		code == codeBrowserEngineProfileMismatch
}

// isLocalFailure reports whether err stems from local state: a local input path,
// other filesystem access, browser or daemon state, or an unavailable local
// tool.
func isLocalFailure(err error) bool {
	if commandErr, ok := errors.AsType[*commandError](err); ok && isLocalErrorCode(commandErr.code) {
		return true
	}
	return isLocalInputFailure(err) ||
		errors.Is(err, errArtifactDestinationUnavailable) ||
		isLocalSentinelFailure(err)
}

func isLocalSentinelFailure(err error) bool {
	for _, sentinel := range []error{
		browser.ErrBrowserStateUnavailable,
		browser.ErrBrowserStateCorrupt,
		browser.ErrBrowserLifecycleCorrupt,
		browser.ErrBrowserLifecycleUnsupported,
		browser.ErrBrowserMissing,
		browser.ErrEngineNotInstalled,
		browser.ErrEngineUnavailable,
		browser.ErrEngineProfileMismatch,
		extract.ErrUnavailable,
		supervisor.ErrDaemonConfig,
		supervisor.ErrDaemonUnavailable,
		audit.ErrUnavailable,
	} {
		if errors.Is(err, sentinel) {
			return true
		}
	}
	return false
}
