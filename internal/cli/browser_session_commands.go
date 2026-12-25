package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
)

const (
	browserSessionStartID   CommandID = "browser.session.start"
	browserSessionStopID    CommandID = "browser.session.stop"
	browserSessionStatusID  CommandID = "browser.session.status"
	browserSessionConnectID CommandID = "browser.session.connect"
)

// newBrowserSessionGroup builds the browser session command group.
func newBrowserSessionGroup(
	rootOptions *rootFlags,
	resolve func() BrowserSessionService,
	catalog *Catalog,
) *cobra.Command {
	group := newCommandGroup("session", "Manage the persistent browser session")
	group.AddCommand(
		newBrowserSessionStartCommand(rootOptions, resolve, catalog),
		newBrowserSessionStopCommand(rootOptions, resolve, catalog),
		newBrowserSessionStatusCommand(rootOptions, resolve, catalog),
		newBrowserSessionConnectCommand(rootOptions, resolve, catalog),
	)
	return group
}

func newBrowserSessionStartCommand(
	rootOptions *rootFlags,
	resolve func() BrowserSessionService,
	catalog *Catalog,
) *cobra.Command {
	var profile string
	scope := browserScopeLocal
	var show bool
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:      browserSessionStartID,
		use:     "start",
		short:   "Start a persistent browser",
		profile: &profile,
		scope:   func() string { return scope },
		flags: func(cmd *cobra.Command) {
			addBrowserScopeFlagDefault(cmd, &scope, browserScopeLocal)
			cmd.Flags().BoolVar(&show, "show", false, "show browser window")
		},
		run: func(ctx context.Context, _ []string) (any, error) {
			status, err := resolve().Start(ctx, browser.StartRequest{
				Scope: scope, Profile: profile, Show: show, Engine: selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			return browserStatusResult(status), nil
		},
	})
}

func newBrowserSessionStopCommand(
	rootOptions *rootFlags,
	resolve func() BrowserSessionService,
	catalog *Catalog,
) *cobra.Command {
	var profile string
	interaction := interactionFlags{}
	scope := browserScopeAuto
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:          browserSessionStopID,
		use:         "stop",
		short:       "Stop a persistent browser",
		profile:     &profile,
		scope:       func() string { return scope },
		interaction: &interaction,
		flags: func(cmd *cobra.Command) {
			addBrowserScopeFlag(cmd, &scope)
		},
		run: func(ctx context.Context, _ []string) (any, error) {
			if interaction.DryRun {
				return browserStatusDryRunResult(scope, profile), nil
			}
			status, err := resolve().Stop(ctx, browser.StopRequest{
				Scope: scope, Profile: profile, Engine: selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			return browserStatusResult(status), nil
		},
	})
}

func newBrowserSessionStatusCommand(
	rootOptions *rootFlags,
	resolve func() BrowserSessionService,
	catalog *Catalog,
) *cobra.Command {
	var profile string
	scope := browserScopeAuto
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:      browserSessionStatusID,
		use:     "status",
		short:   "Show persistent browser status",
		profile: &profile,
		scope:   func() string { return scope },
		flags: func(cmd *cobra.Command) {
			addBrowserScopeFlag(cmd, &scope)
		},
		run: func(ctx context.Context, _ []string) (any, error) {
			status, err := resolve().Status(ctx, browser.StatusRequest{
				Scope: scope, Profile: profile, Engine: selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			return browserStatusResult(status), nil
		},
	})
}

func newBrowserSessionConnectCommand(
	rootOptions *rootFlags,
	resolve func() BrowserSessionService,
	catalog *Catalog,
) *cobra.Command {
	scope := browserScopeAuto
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:          browserSessionConnectID,
		use:         "connect <host:port>",
		short:       "Connect to an external browser",
		args:        1,
		expectation: "exactly one host:port",
		scope:       func() string { return scope },
		flags: func(cmd *cobra.Command) {
			addBrowserScopeFlag(cmd, &scope)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			status, err := resolve().Connect(ctx, browser.ConnectRequest{
				Scope: scope, HostPort: args[0], Engine: selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			return browserStatusResult(status), nil
		},
	})
}
