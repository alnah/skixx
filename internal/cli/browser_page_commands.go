package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
)

const (
	browserPageOpenID   CommandID = "browser.page.open"
	browserPageListID   CommandID = "browser.page.list"
	browserPageSelectID CommandID = "browser.page.select"
	browserPageCloseID  CommandID = "browser.page.close"
)

// newBrowserPageGroup builds the browser page command group.
func newBrowserPageGroup(rootOptions *rootFlags, resolve func() BrowserPageService, catalog *Catalog) *cobra.Command {
	group := newCommandGroup("page", "Manage browser pages")
	group.AddCommand(
		newBrowserPageOpenCommand(rootOptions, resolve, catalog),
		newBrowserPageListCommand(rootOptions, resolve, catalog),
		newBrowserPageSelectCommand(rootOptions, resolve, catalog),
		newBrowserPageCloseCommand(rootOptions, resolve, catalog),
	)
	return group
}

func newBrowserPageOpenCommand(
	rootOptions *rootFlags,
	resolve func() BrowserPageService,
	catalog *Catalog,
) *cobra.Command {
	flags := browserSessionFlags{}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:            browserPageOpenID,
		validate:      rejectBrowserScope(browserPageOpenID),
		use:           "open <url>",
		short:         "Open a persistent browser page",
		args:          1,
		expectation:   "exactly one URL",
		navigationURL: true,
		profile:       &flags.Profile,
		approval:      true,
		flags: func(cmd *cobra.Command) {
			addRejectedBrowserScopeFlag(cmd)
			addBrowserSessionFlags(cmd, &flags)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			page, err := resolve().OpenPage(ctx, browser.OpenPageRequest{
				URL:         args[0],
				ProfileName: flags.Profile,
				SessionName: flags.Session,
				Engine:      selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			return browserPageResult(page), nil
		},
	})
}

func newBrowserPageListCommand(
	rootOptions *rootFlags,
	resolve func() BrowserPageService,
	catalog *Catalog,
) *cobra.Command {
	flags := browserSessionFlags{}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:       browserPageListID,
		validate: rejectBrowserScope(browserPageListID),
		use:      "list",
		short:    "List browser pages",
		profile:  &flags.Profile,
		flags: func(cmd *cobra.Command) {
			addRejectedBrowserScopeFlag(cmd)
			addBrowserSessionFlags(cmd, &flags)
		},
		run: func(ctx context.Context, _ []string) (any, error) {
			pages, err := resolve().ListPages(ctx, browser.SessionRequest{
				ProfileName: flags.Profile,
				SessionName: flags.Session,
				Engine:      selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			return browserPagesResult(pages), nil
		},
	})
}

func newBrowserPageSelectCommand(
	rootOptions *rootFlags,
	resolve func() BrowserPageService,
	catalog *Catalog,
) *cobra.Command {
	flags := browserSessionFlags{}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:          browserPageSelectID,
		validate:    rejectBrowserScope(browserPageSelectID),
		use:         "select <page-id>",
		short:       "Select the active browser page",
		args:        1,
		expectation: "exactly one page ID",
		profile:     &flags.Profile,
		flags: func(cmd *cobra.Command) {
			addRejectedBrowserScopeFlag(cmd)
			addBrowserSessionFlags(cmd, &flags)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			page, err := resolve().SwitchPage(ctx, pageSelection(flags, args[0], selectedRequestEngine(rootOptions)))
			if err != nil {
				return nil, err
			}
			return browserPageResult(page), nil
		},
	})
}

func newBrowserPageCloseCommand(
	rootOptions *rootFlags,
	resolve func() BrowserPageService,
	catalog *Catalog,
) *cobra.Command {
	flags := browserSessionFlags{}
	interaction := interactionFlags{}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:          browserPageCloseID,
		validate:    rejectBrowserScope(browserPageCloseID),
		use:         "close <page-id>",
		short:       "Close a browser page",
		args:        1,
		expectation: "exactly one page ID",
		profile:     &flags.Profile,
		interaction: &interaction,
		flags: func(cmd *cobra.Command) {
			addRejectedBrowserScopeFlag(cmd)
			addBrowserSessionFlags(cmd, &flags)
		},
		run: func(ctx context.Context, args []string) (any, error) {
			if interaction.DryRun {
				return browserOperationDryRunResult(), nil
			}
			if err := resolve().ClosePage(ctx, pageSelection(flags, args[0], selectedRequestEngine(rootOptions))); err != nil {
				return nil, err
			}
			return browserOperationResult(), nil
		},
	})
}
