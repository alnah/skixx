package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/egress"
	"github.com/alnah/skixx/internal/httpdownload"
	"github.com/alnah/skixx/internal/supervisor"
	"github.com/alnah/skixx/internal/ytdlp"
)

// errorDocument is the JSON failure document written to standard error.
// Hint and docs are omitted when the CLI has no guidance; warnings is always present.
type errorDocument struct {
	Type     string            `json:"type"`
	Error    errorDocumentBody `json:"error"`
	Warnings []string          `json:"warnings"`
}

type errorDocumentBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Docs    string `json:"docs,omitempty"`
}

type commandError struct {
	cause        error
	code         string
	message      string
	hint         string
	docs         string
	writeContext string
}

func (err *commandError) Error() string {
	return err.cause.Error()
}

func (err *commandError) Unwrap() error {
	return err.cause
}

type renderedCommandError struct {
	cause error
}

func (err renderedCommandError) Error() string {
	return err.cause.Error()
}

func (err renderedCommandError) Unwrap() error {
	return err.cause
}
func newCommandError(code string, message string, cause error, writeContext string) error {
	hint, docs := commandErrorGuidance(code)
	return &commandError{
		cause:        cause,
		code:         code,
		message:      message,
		hint:         hint,
		docs:         docs,
		writeContext: writeContext,
	}
}

// newCommandErrorWithHint builds a command error whose hint depends on the
// failing value, keeping the code default docs.
func newCommandErrorWithHint(code string, message string, cause error, hint string, writeContext string) error {
	_, docs := commandErrorGuidance(code)
	return &commandError{
		cause:        cause,
		code:         code,
		message:      message,
		hint:         hint,
		docs:         docs,
		writeContext: writeContext,
	}
}

// commandErrorGuidance returns the hint and docs for a command error code, or
// empty strings when the code carries no guidance.
func commandErrorGuidance(code string) (string, string) {
	if hint, docs, found := browserEngineErrorGuidance(code); found {
		return hint, docs
	}
	switch code {
	case codeInvalidArguments:
		return `run "skixx --help" to review command usage`, "skixx help"
	case codeUnknownCommand:
		return `run "skixx --help" to list available commands`, "skixx help"
	case codeApprovalRequired:
		return "rerun with --yes to approve the destructive action", "skixx help"
	case codePolicyDenied:
		return "review browser.mode and browser.approval_hosts, then rerun with " +
			"--yes when the mode requires approval", "skixx help browser"
	case codeBrowserStateUnavailable:
		return `run "skixx browser session start" to launch the persistent browser`, "skixx help browser session start"
	case codeBrowserIsolationUnavailable:
		return supervisor.BrowserIsolationHint, "skixx help config"
	case codeDaemonConfigMismatch:
		return `run "skixx daemon stop --yes" to reload browser.mode, then retry`,
			"skixx help daemon stop"
	case codeEgressBlocked:
		return "verify the URL and the allowed egress destinations, then retry", "skixx help web fetch"
	case codePageLimit:
		return `close a page with "skixx browser page close <page-id>", then retry`, "skixx help browser page close"
	case codeRateLimited:
		return "retry later: the upstream provider is throttling requests", "skixx help youtube subtitles"
	case codeCommandFailed:
		return "rerun with --verbose to inspect the cause and failing step", "skixx help"
	default:
		return "", ""
	}
}

// browserEngineErrorGuidance returns guidance for engine selection and capability errors.
func browserEngineErrorGuidance(code string) (string, string, bool) {
	switch code {
	case codeBrowserEngineUnknown:
		return "select one of moli, obscura, or chrome with browser.engine or --engine", "skixx help config", true
	case codeBrowserEngineNotInstalled:
		return "install the engine binary or select another engine with --engine", "skixx help config", true
	case codeBrowserEngineUnavailable:
		return "check the engine binary, container runtime, and image, then rerun with --verbose",
			"skixx help browser", true
	case codeBrowserCapabilityUnsupported:
		return `run "skixx browser engines" to review engine capabilities`, "skixx help browser", true
	case codeBrowserEngineProfileMismatch:
		return "use the engine that owns this profile or choose a new profile name",
			"skixx help browser session start", true
	default:
		return "", "", false
	}
}

// capabilityErrorGuidance returns guidance specific to the missing capability.
func capabilityErrorGuidance(capabilityErr *browser.CapabilityUnsupportedError) string {
	switch capabilityErr.Capability {
	case browser.CapabilityDownload:
		return `run "skixx browser engines" to review capabilities, or use "web fetch --raw" ` +
			`for direct downloads`
	case browser.CapabilityPersistentSessions,
		browser.CapabilityPersistentPages,
		browser.CapabilityInteraction,
		browser.CapabilityAccessibility,
		browser.CapabilityCurrentCapture,
		browser.CapabilityManualChallenge,
		browser.CapabilityResponseMetadata:
		return `select an engine that supports this capability with --engine moli or --engine chrome; ` +
			`run "skixx browser engines" to review`
	case browser.CapabilityHeadful:
		return `rerun without --show, or select an engine that supports visible windows with --engine chrome`
	default:
		return `select an engine that supports this capability; ` +
			`run "skixx browser engines" to review`
	}
}

func renderCommandErrors(command *cobra.Command, output *outputFlags, cleanup func() error) {
	if command.RunE != nil {
		run := command.RunE
		command.RunE = func(cmd *cobra.Command, args []string) error {
			runErr := run(cmd, args)
			cleanupErr := cleanup()
			if runErr != nil {
				return renderCommandError(cmd, *output, errors.Join(runErr, cleanupErr))
			}
			return nil
		}
	}

	for _, child := range command.Commands() {
		renderCommandErrors(child, output, cleanup)
	}
}

// renderCommandError writes one JSON error document to standard error and
// marks err as rendered, so a wrapped handler does not write it twice.
func renderCommandError(cmd *cobra.Command, output outputFlags, err error) error {
	if _, ok := errors.AsType[renderedCommandError](err); ok {
		return err
	}

	code, message, hint, docs, writeContext := commandErrorFields(err)
	document := errorDocument{
		Type: "error",
		Error: errorDocumentBody{
			Code:    code,
			Message: message,
			Hint:    hint,
			Docs:    docs,
		},
		Warnings: []string{},
	}
	if writeErr := writeJSON(cmd.ErrOrStderr(), output.Pretty, document); writeErr != nil {
		return fmt.Errorf("%s: %w", writeContext, writeErr)
	}

	return renderedCommandError{cause: err}
}

// commandErrorMappings maps sentinel errors to their stable error document code.
var commandErrorMappings = []struct {
	err          error
	code         string
	writeContext string
}{
	{
		err:          egress.ErrBlockedDestination,
		code:         codeEgressBlocked,
		writeContext: "write egress error",
	},
	{
		err:          httpdownload.ErrFileTooLarge,
		code:         codeFileTooLarge,
		writeContext: "write download error",
	},
	{
		err:          browser.ErrEngineUnknown,
		code:         codeBrowserEngineUnknown,
		writeContext: "write browser engine error",
	},
	{
		err:          browser.ErrEngineNotInstalled,
		code:         codeBrowserEngineNotInstalled,
		writeContext: "write browser engine error",
	},
	{
		err:          browser.ErrEngineUnavailable,
		code:         codeBrowserEngineUnavailable,
		writeContext: "write browser engine error",
	},
	{
		err:          browser.ErrCapabilityUnsupported,
		code:         codeBrowserCapabilityUnsupported,
		writeContext: "write browser capability error",
	},
	{
		err:          browser.ErrEngineProfileMismatch,
		code:         codeBrowserEngineProfileMismatch,
		writeContext: "write browser engine profile error",
	},
	{
		err:          browser.ErrBrowserStateUnavailable,
		code:         codeBrowserStateUnavailable,
		writeContext: "write browser state error",
	},
	{
		err:          browser.ErrBrowserStateCorrupt,
		code:         codeBrowserStateCorrupt,
		writeContext: "write browser state error",
	},
	{
		err:          browser.ErrBrowserLifecycleCorrupt,
		code:         codeBrowserLifecycleCorrupt,
		writeContext: "write browser lifecycle error",
	},
	{
		err:          browser.ErrBrowserLifecycleUnsupported,
		code:         codeBrowserLifecycleUnsupported,
		writeContext: "write browser lifecycle error",
	},
	{
		err:          browser.ErrSelectorNotFound,
		code:         codeSelectorNotFound,
		writeContext: "write selector error",
	},
	{
		err:          browser.ErrElementNotInteractive,
		code:         codeElementNotInteractive,
		writeContext: "write interaction error",
	},
	{
		err:          browser.ErrDownloadTimeout,
		code:         codeDownloadTimeout,
		writeContext: "write download timeout error",
	},
	{
		err:          browser.ErrPageNotFound,
		code:         codePageNotFound,
		writeContext: "write page not found error",
	},
	{
		err:          browser.ErrPageLimit,
		code:         codePageLimit,
		writeContext: "write page limit error",
	},
	{
		err:          ytdlp.ErrFileTooLarge,
		code:         codeFileTooLarge,
		writeContext: "write yt-dlp error",
	},
	{
		err:          ytdlp.ErrFormatUnavailable,
		code:         codeFormatUnavailable,
		writeContext: "write yt-dlp error",
	},
	{
		err:          ytdlp.ErrVideoUnavailable,
		code:         codeVideoUnavailable,
		writeContext: "write yt-dlp error",
	},
	{
		err:          ytdlp.ErrRateLimited,
		code:         codeRateLimited,
		writeContext: "write yt-dlp error",
	},
	{
		err:          ytdlp.ErrSubtitlesMissing,
		code:         codeSubtitlesMissing,
		writeContext: "write yt-dlp error",
	},
}

func commandErrorFields(err error) (string, string, string, string, string) {
	if commandErr, ok := errors.AsType[*commandError](err); ok {
		return commandErr.code, commandErr.message, commandErr.hint, commandErr.docs, commandErr.writeContext
	}
	if capabilityErr, ok := errors.AsType[*browser.CapabilityUnsupportedError](err); ok {
		hint := capabilityErrorGuidance(capabilityErr)
		if customHint := browser.ErrorHint(err); customHint != "" {
			hint = customHint
		}
		message := dedupeSentinelLabel(err.Error(), browser.ErrCapabilityUnsupported.Error())
		return codeBrowserCapabilityUnsupported, message, hint, "skixx help browser", "write browser capability error"
	}
	if code, label, ok := daemonErrorMapping(err); ok {
		hint, docs := errorGuidanceWithHint(err, code)
		return code, dedupeSentinelLabel(err.Error(), label), hint, docs, "write daemon error"
	}
	for _, mapping := range commandErrorMappings {
		if !errors.Is(err, mapping.err) {
			continue
		}
		hint, docs := errorGuidanceWithHint(err, mapping.code)
		return mapping.code, dedupeSentinelLabel(err.Error(), mapping.err.Error()), hint, docs, mapping.writeContext
	}

	hint, docs := errorGuidanceWithHint(err, codeCommandFailed)
	return codeCommandFailed, err.Error(), hint, docs, "write command error"
}

// errorGuidanceWithHint prefers a structured hint carried by err over the
// generic guidance for code.
func errorGuidanceWithHint(err error, code string) (string, string) {
	hint, docs := commandErrorGuidance(code)
	if customHint := browser.ErrorHint(err); customHint != "" {
		hint = customHint
	}
	return hint, docs
}

// writeJSON encodes one JSON value followed by a newline, indented when pretty is set.
func writeJSON(writer io.Writer, pretty bool, value any) error {
	encoder := json.NewEncoder(writer)
	if pretty {
		encoder.SetIndent("", "  ")
	}
	if err := encoder.Encode(value); err != nil {
		return fmt.Errorf("encode JSON: %w", err)
	}
	return nil
}
