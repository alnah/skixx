package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
)

// browserCommand describes one executable browser subcommand.
//
// profile, when non-nil, binds --profile and validates it before any other
// flag check. validate rejects invalid flag values or combinations before any
// service call; nil skips validation. scope is non-nil for commands that honor
// the state scope flag; commands that publish it only to refuse it leave it
// nil. interaction is non-nil for destructive commands that need
// explicit approval. approval reports whether the command may prompt for
// approval without being destructive; both read the global --yes flag.
// navigationURL marks commands whose first argument is a page navigation target.
type browserCommand struct {
	id            CommandID
	use           string
	short         string
	args          int
	expectation   string
	argsRule      func([]string) error
	profile       *string
	validate      func(*cobra.Command) error
	navigationURL bool
	scope         func() string
	interaction   *interactionFlags
	approval      bool
	flags         func(*cobra.Command)
	run           func(context.Context, []string) (any, error)
}

// addBrowserCommand wires the browser command groups below root.
func addBrowserCommand(root *cobra.Command, rootOptions *rootFlags, deps *Dependencies, catalog *Catalog) {
	browserCmd := newCommandGroup("browser", "Run browser operations")
	browserCmd.PersistentFlags().StringVar(
		&rootOptions.Runtime.BrowserEngine,
		browserEngineFlagName,
		rootOptions.Runtime.BrowserEngine,
		browserEngineFlagUsage,
	)
	browserCmd.AddCommand(
		newBrowserEnginesCommand(rootOptions, deps.resolveBrowserEngines, catalog),
		newBrowserSessionGroup(rootOptions, deps.resolveBrowserSession, catalog),
		newBrowserPageGroup(rootOptions, deps.resolveBrowserPage, catalog),
		newBrowserInteractGroup(rootOptions, deps.resolveBrowserInteraction, catalog),
		newBrowserCaptureGroup(rootOptions, deps.resolveBrowserCapture, catalog),
		newBrowserInspectGroup(rootOptions, deps.resolveBrowserInspection, catalog),
		newBrowserMaintenanceGroup(rootOptions, deps.resolveBrowserMaintenance, catalog),
	)
	root.AddCommand(browserCmd)
}

// newBrowserCommand builds one leaf browser command from its descriptor.
func newBrowserCommand(
	rootOptions *rootFlags,
	catalog *Catalog,
	config browserCommand,
) *cobra.Command {
	cmd := &cobra.Command{
		Use:   config.use,
		Short: config.short,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runBrowserCommand(cmd, rootOptions, config, args)
		},
	}
	if config.profile != nil {
		cmd.Flags().StringVar(config.profile, browserProfileFlagName, "", browserProfileFlagUsage)
	}
	if config.flags != nil {
		config.flags(cmd)
	}
	if config.interaction != nil {
		addInteractionFlags(cmd, config.interaction)
	}
	attachCommandSpec(catalog, cmd, newBrowserCommandSpec(config.id))
	return cmd
}

// runBrowserCommand validates one browser invocation, enforces approval, and runs its operation.
// Positional arguments, flags, and navigation targets are rejected before any service call.
func runBrowserCommand(
	cmd *cobra.Command,
	options *rootFlags,
	config browserCommand,
	args []string,
) error {
	if err := validateBrowserCommandInput(config, args); err != nil {
		return err
	}
	if config.profile != nil {
		if err := validateBrowserProfileName(cmd, *config.profile); err != nil {
			return err
		}
	}
	if config.validate != nil {
		if err := config.validate(cmd); err != nil {
			return err
		}
	}
	if err := validateBrowserNavigation(config, args); err != nil {
		return err
	}
	if config.scope != nil {
		if _, err := parseBrowserScope(config.scope()); err != nil {
			return err
		}
	}

	ctx, cancel := commandContext(cmd, options)
	defer cancel()

	if config.approval {
		ctx = options.Terminal.approveContext(ctx)
	}
	if config.interaction != nil {
		if err := options.Terminal.requireApproval(config.interaction.DryRun, browserCommandLabel(config.id)); err != nil {
			return err
		}
	}

	payload, err := config.run(ctx, args)
	if err != nil {
		if _, ok := errors.AsType[*commandError](err); ok {
			return err
		}
		return fmt.Errorf("%s: %w", browserCommandLabel(config.id), err)
	}
	return renderResult(cmd, options.Output, payload)
}

// browserCommandLabel returns the error prefix of one browser command ID.
func browserCommandLabel(id CommandID) string {
	return strings.ReplaceAll(string(id), ".", " ")
}

// validateBrowserNavigation checks the first positional URL of commands that
// navigate. A URL-less capture targets the active page, so it skips the check.
func validateBrowserNavigation(config browserCommand, args []string) error {
	if !config.navigationURL || len(args) == 0 {
		return nil
	}
	return browser.ValidateNavigationURL(args[0])
}

// optionalBrowserURLRule accepts no URL or one URL, so a capture can target the
// active page instead of navigating a new one.
func optionalBrowserURLRule(id CommandID, args []string) error {
	if len(args) > 1 {
		return newInvalidArgumentsError(
			fmt.Errorf("%s accepts at most one URL", browserCommandLabel(id)),
		)
	}
	return nil
}

// firstBrowserURL returns the optional URL argument, or an empty string.
func firstBrowserURL(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// requireBrowserArguments rejects an unexpected positional argument count.
func requireBrowserArguments(id CommandID, args []string, count int, expectation string) error {
	if len(args) == count {
		return nil
	}
	if expectation == "" {
		expectation = "no positional arguments"
	}
	return newInvalidArgumentsError(
		fmt.Errorf("%s accepts %s", browserCommandLabel(id), expectation),
	)
}

// validateBrowserCommandInput rejects unexpected positional arguments, using the
// custom rule of commands whose target may be a flag.
func validateBrowserCommandInput(config browserCommand, args []string) error {
	if config.argsRule != nil {
		return config.argsRule(args)
	}
	return requireBrowserArguments(config.id, args, config.args, config.expectation)
}
