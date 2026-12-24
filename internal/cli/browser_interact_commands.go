package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
)

const (
	browserInteractClickID CommandID = "browser.interact.click"
	browserInteractTypeID  CommandID = "browser.interact.type"
	browserInteractWaitID  CommandID = "browser.interact.wait"
)

// newBrowserInteractGroup builds the browser interaction command group.
func newBrowserInteractGroup(
	rootOptions *rootFlags,
	resolve func() BrowserInteractionService,
	catalog *Catalog,
) *cobra.Command {
	group := newCommandGroup("interact", "Interact with browser elements")
	group.AddCommand(
		newBrowserInteractClickCommand(rootOptions, resolve, catalog),
		newBrowserInteractTypeCommand(rootOptions, resolve, catalog),
		newBrowserInteractWaitCommand(rootOptions, resolve, catalog),
	)
	return group
}

func newBrowserInteractClickCommand(
	rootOptions *rootFlags,
	resolve func() BrowserInteractionService,
	catalog *Catalog,
) *cobra.Command {
	var pageID string
	var host string
	var a11yID string
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:          browserInteractClickID,
		use:         "click [selector]",
		short:       "Click a browser element",
		argsRule:    func(args []string) error { return requireClickTarget(args, a11yID) },
		expectation: "exactly one selector",
		approval:    true,
		flags: func(cmd *cobra.Command) {
			addBrowserPageIDFlag(cmd, &pageID)
			addBrowserHostFlag(cmd, &host)
			addBrowserA11yIDFlag(cmd, &a11yID)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			request := browser.InteractionRequest{
				PageID: pageID, A11yID: a11yID, Host: host,
				Engine: selectedRequestEngine(rootOptions),
			}
			if len(args) > 0 {
				request.Selector = args[0]
			}
			if err := resolve().Click(ctx, request); err != nil {
				return nil, err
			}
			return browserOperationResult(), nil
		},
	})
}

func newBrowserInteractTypeCommand(
	rootOptions *rootFlags,
	resolve func() BrowserInteractionService,
	catalog *Catalog,
) *cobra.Command {
	var pageID string
	var host string
	var a11yID string
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:          browserInteractTypeID,
		use:         "type [selector] <text>",
		short:       "Type text into a browser element",
		argsRule:    func(args []string) error { return requireInputTarget(args, a11yID) },
		expectation: "selector and text",
		approval:    true,
		flags: func(cmd *cobra.Command) {
			addBrowserPageIDFlag(cmd, &pageID)
			addBrowserHostFlag(cmd, &host)
			addBrowserA11yIDFlag(cmd, &a11yID)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			request := browser.InputRequest{
				PageID: pageID, A11yID: a11yID, Host: host,
				Engine: selectedRequestEngine(rootOptions),
			}
			if len(args) > 1 {
				request.Selector = args[0]
				request.Text = args[1]
			} else {
				request.Text = args[0]
			}
			if err := resolve().Input(ctx, request); err != nil {
				return nil, err
			}
			return browserOperationResult(), nil
		},
	})
}

// requireClickTarget accepts exactly one selector, or no selector when
// --a11y-id names the target.
func requireClickTarget(args []string, a11yID string) error {
	if strings.TrimSpace(a11yID) != "" {
		if len(args) == 0 {
			return nil
		}
		return newInvalidArgumentsError(fmt.Errorf(
			"%s accepts no selector with --%s",
			browserCommandLabel(browserInteractClickID),
			browserA11yIDFlagName,
		))
	}
	return requireBrowserArguments(browserInteractClickID, args, 1, "exactly one selector or --"+browserA11yIDFlagName)
}

// requireInputTarget accepts selector and text, or text alone when --a11y-id
// names the target.
func requireInputTarget(args []string, a11yID string) error {
	if strings.TrimSpace(a11yID) != "" {
		if len(args) == 1 {
			return nil
		}
		return newInvalidArgumentsError(fmt.Errorf(
			"%s accepts exactly one text with --%s",
			browserCommandLabel(browserInteractTypeID),
			browserA11yIDFlagName,
		))
	}
	return requireBrowserArguments(
		browserInteractTypeID,
		args,
		2,
		"selector and text, or --"+browserA11yIDFlagName+" and text",
	)
}

func newBrowserInteractWaitCommand(
	rootOptions *rootFlags,
	resolve func() BrowserInteractionService,
	catalog *Catalog,
) *cobra.Command {
	flags := waitFlags{state: string(browser.WaitAttached)}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:          browserInteractWaitID,
		use:         "wait <selector>",
		short:       "Wait for a browser selector",
		args:        1,
		expectation: "exactly one selector",
		validate: func(*cobra.Command) error {
			return flags.validate()
		},
		flags: func(cmd *cobra.Command) {
			cmd.Flags().StringVar(&flags.state, "state", flags.state, browserWaitStateUsage())
			addBrowserPageIDFlag(cmd, &flags.pageID)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			request := browser.WaitRequest{
				PageID: flags.pageID, Selector: args[0], State: browser.WaitState(flags.state),
				Engine: selectedRequestEngine(rootOptions),
			}
			if err := resolve().Wait(ctx, request); err != nil {
				return nil, nameWaitFailure(ctx, request, err)
			}
			return browserOperationResult(), nil
		},
	})
}

// waitFlags holds the wait command flags and validates its closed state set.
type waitFlags struct {
	pageID string
	state  string
}

// validate reports an invalid wait state and names every accepted state.
func (flags waitFlags) validate() error {
	if slices.Contains(browserWaitStates, flags.state) {
		return nil
	}
	return newInvalidArgumentsError(fmt.Errorf(
		"invalid wait state %q: accepted values are %s",
		flags.state,
		strings.Join(browserWaitStates, ", "),
	))
}

// nameWaitFailure names a wait failure the way click and type name theirs. A
// wait that ends on a caller deadline or a client timeout reports
// selector_not_found and keeps context.DeadlineExceeded visible; explicit
// cancellation and unrelated failures pass through unchanged.
func nameWaitFailure(ctx context.Context, request browser.WaitRequest, cause error) error {
	ctxErr := ctx.Err()
	if errors.Is(ctxErr, context.Canceled) || errors.Is(cause, context.Canceled) {
		return cause
	}
	if errors.Is(ctxErr, context.DeadlineExceeded) || errors.Is(cause, context.DeadlineExceeded) {
		return browser.NewSelectorWaitError(ctx, request.Selector, request.State, cause)
	}
	return cause
}
