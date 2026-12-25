package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
)

const (
	browserEngineFlagName  = "engine"
	browserEngineFlagUsage = "browser engine: moli, obscura, chrome"
	browserScopeAuto       = "auto"
	browserScopeLocal      = "local"
	browserScopeGlobal     = "global"
)

// browserScopeRefusal explains why a command publishes --scope without
// honoring it. Help text, schema description, and refusal error share it.
const browserScopeRefusal = "state scope applies to browser session commands"

// Accessibility node target flag name and usage.
const (
	browserA11yIDFlagName  = "a11y-id"
	browserA11yIDFlagUsage = "accessibility node id from browser inspect accessibility"
)

// browserA11yIDFieldName is the schema and wire name of the accessibility node
// target.
const browserA11yIDFieldName = "a11y_id"

// browserSessionFlags holds the profile, session, and page selection flags.
type browserSessionFlags struct {
	Profile string
	Session string
	PageID  string
}

// addBrowserScopeFlag registers the validated state scope flag with the auto default.
func addBrowserScopeFlag(cmd *cobra.Command, scope *string) {
	addBrowserScopeFlagDefault(cmd, scope, browserScopeAuto)
}

// addBrowserScopeFlagDefault registers the state scope flag with an explicit default.
func addBrowserScopeFlagDefault(cmd *cobra.Command, scope *string, defaultValue string) {
	cmd.Flags().StringVar(scope, "scope", defaultValue, "state scope: auto, local, global")
}

// addRejectedBrowserScopeFlag registers --scope on a command that refuses it.
// The flag stays visible so the refusal names the scope contract instead of
// leaving callers with an unknown flag.
func addRejectedBrowserScopeFlag(cmd *cobra.Command) {
	cmd.Flags().String("scope", browserScopeAuto, "not accepted: "+browserScopeRefusal)
}

// addBrowserSessionFlags registers the session selection flag. Profile-aware
// commands bind --profile through browserCommand.profile instead.
func addBrowserSessionFlags(cmd *cobra.Command, flags *browserSessionFlags) {
	cmd.Flags().StringVar(&flags.Session, "session", "", "browser session")
}

// addBrowserPageFlags registers session and page selection flags.
func addBrowserPageFlags(cmd *cobra.Command, flags *browserSessionFlags) {
	addBrowserSessionFlags(cmd, flags)
	addBrowserPageIDFlag(cmd, &flags.PageID)
}

// addBrowserPageIDFlag registers the page selection flag.
func addBrowserPageIDFlag(cmd *cobra.Command, pageID *string) {
	cmd.Flags().StringVar(pageID, "page", "", "browser page ID")
}

// addBrowserHostFlag registers the debugger host flag.
func addBrowserHostFlag(cmd *cobra.Command, host *string) {
	cmd.Flags().StringVar(host, "host", "", "browser host:port")
}

// addBrowserA11yIDFlag registers the accessibility node target flag.
func addBrowserA11yIDFlag(cmd *cobra.Command, a11yID *string) {
	cmd.Flags().StringVar(a11yID, browserA11yIDFlagName, "", browserA11yIDFlagUsage)
}

// selectedRequestEngine returns the engine selected for this invocation, or
// empty when the daemon default applies.
func selectedRequestEngine(options *rootFlags) browser.Engine {
	if options == nil || !options.browserEngineSelected {
		return ""
	}
	engine, err := parseBrowserEngine(options.Runtime.BrowserEngine)
	if err != nil {
		return browser.Engine(strings.TrimSpace(options.Runtime.BrowserEngine))
	}
	return engine
}

// parseBrowserEngine validates one browser engine value and returns it.
func parseBrowserEngine(raw string) (browser.Engine, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return browser.DefaultEngine, nil
	}
	engine := browser.Engine(value)
	if _, err := browser.NewEngineRegistry().Descriptor(engine); err != nil {
		return "", newCommandError(
			codeBrowserEngineUnknown,
			fmt.Sprintf("invalid browser engine %q", value),
			err,
			"write browser engine error",
		)
	}
	return engine, nil
}

// parseBrowserScope validates one state scope value and returns it.
func parseBrowserScope(scope string) (string, error) {
	switch scope {
	case browserScopeAuto, browserScopeLocal, browserScopeGlobal:
		return scope, nil
	default:
		return "", newInvalidArgumentsError(fmt.Errorf("invalid browser scope %q", scope))
	}
}

// validateBrowserScopeUsage rejects an explicit --scope on commands that never
// read it. Page commands follow the session of their profile and maintenance
// sweeps every scope, so accepting the flag would promise an effect it has not.
func validateBrowserScopeUsage(cmd *cobra.Command, id CommandID) error {
	if !cmd.Flags().Changed("scope") {
		return nil
	}
	return newInvalidArgumentsError(fmt.Errorf(
		"%s does not accept --scope: %s",
		browserCommandLabel(id),
		browserScopeRefusal,
	))
}

// rejectBrowserScope returns the validate hook of a command that publishes
// --scope only to refuse it.
func rejectBrowserScope(id CommandID) func(*cobra.Command) error {
	return func(cmd *cobra.Command) error { return validateBrowserScopeUsage(cmd, id) }
}

// captureSelectionFlagNames lists the persistent page selection flags that a
// URL-less capture accepts. A capture with a URL navigates a fresh stateless
// page, so it rejects them.
var captureSelectionFlagNames = []string{"profile", "session", "page"}

// validateCaptureSelection rejects persistent page selection on URL captures,
// which navigate a fresh stateless page instead of targeting the session.
func validateCaptureSelection(cmd *cobra.Command, id CommandID) error {
	if len(cmd.Flags().Args()) == 0 {
		return nil
	}
	for _, name := range captureSelectionFlagNames {
		if !cmd.Flags().Changed(name) {
			continue
		}
		return newInvalidArgumentsError(fmt.Errorf(
			"%s accepts --%s only without a URL",
			browserCommandLabel(id),
			name,
		))
	}
	return nil
}

// requireBrowserOutputFile rejects a missing --output-file artifact path.
func requireBrowserOutputFile(id CommandID, path string) error {
	if path == "" {
		return newInvalidArgumentsError(
			fmt.Errorf("%s requires --output-file", browserCommandLabel(id)),
		)
	}
	return nil
}

// captureRequest builds the persistent page selection carried by every capture
// request; a URL-less capture uses it to target the live page.
func captureRequest(flags browserSessionFlags, engine browser.Engine) browser.CaptureRequest {
	return browser.CaptureRequest{
		ProfileName: flags.Profile,
		SessionName: flags.Session,
		PageID:      flags.PageID,
		Engine:      engine,
	}
}

// pageSelection builds the page selection shared by page commands.
func pageSelection(flags browserSessionFlags, pageID string, engine browser.Engine) browser.PageSelection {
	return browser.PageSelection{
		ProfileName: flags.Profile,
		SessionName: flags.Session,
		PageID:      pageID,
		Engine:      engine,
	}
}
