package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
)

const (
	browserMaintenancePruneID CommandID = "browser.maintenance.prune"
	browserMaintenanceReapID  CommandID = "browser.maintenance.reap"
)

// newBrowserMaintenanceGroup builds the browser maintenance command group.
func newBrowserMaintenanceGroup(
	rootOptions *rootFlags,
	resolve func() BrowserMaintenanceService,
	catalog *Catalog,
) *cobra.Command {
	group := newCommandGroup("maintenance", "Maintain browser state")
	group.AddCommand(
		newBrowserMaintenancePruneCommand(rootOptions, resolve, catalog),
		newBrowserMaintenanceReapCommand(rootOptions, resolve, catalog),
	)
	return group
}

// newBrowserMaintenancePruneCommand builds the non-killing maintenance command.
func newBrowserMaintenancePruneCommand(
	rootOptions *rootFlags,
	resolve func() BrowserMaintenanceService,
	catalog *Catalog,
) *cobra.Command {
	var profile string
	var strict bool
	interaction := interactionFlags{}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:          browserMaintenancePruneID,
		validate:    rejectBrowserScope(browserMaintenancePruneID),
		use:         "prune",
		short:       "Remove dead browser state and expired pages",
		profile:     &profile,
		interaction: &interaction,
		flags: func(cmd *cobra.Command) {
			addRejectedBrowserScopeFlag(cmd)
			cmd.Flags().BoolVar(&strict, "strict", false, "fail when a resource cannot be maintained")
		},
		run: func(ctx context.Context, _ []string) (any, error) {
			report, err := resolve().Prune(ctx, browser.MaintenanceOptions{
				Profile: profile,
				DryRun:  interaction.DryRun,
				Engine:  selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			if err := browserMaintenanceFailure(browserMaintenancePruneID, strict, report.Failed); err != nil {
				return nil, err
			}
			return browserPruneResult(report, interaction.DryRun), nil
		},
	})
}

// newBrowserMaintenanceReapCommand builds the killing maintenance command. It
// requires --all so a kill pass is always explicit.
func newBrowserMaintenanceReapCommand(
	rootOptions *rootFlags,
	resolve func() BrowserMaintenanceService,
	catalog *Catalog,
) *cobra.Command {
	var all bool
	var strict bool
	var profile string
	interaction := interactionFlags{}
	return newBrowserCommand(rootOptions, catalog, browserCommand{
		id:          browserMaintenanceReapID,
		validate:    validateReapInvocation(&all),
		use:         "reap",
		short:       "Close expired resources and kill verified stale browsers",
		profile:     &profile,
		interaction: &interaction,
		flags: func(cmd *cobra.Command) {
			addRejectedBrowserScopeFlag(cmd)
			cmd.Flags().BoolVar(&all, "all", false, "reap all scopes and kill verified stale owned browsers")
			cmd.Flags().BoolVar(&strict, "strict", false, "fail when a resource cannot be maintained")
		},
		run: func(ctx context.Context, _ []string) (any, error) {
			report, err := resolve().ReapAll(ctx, browser.ReapOptions{
				All:     all,
				DryRun:  interaction.DryRun,
				Profile: profile,
				Engine:  selectedRequestEngine(rootOptions),
			})
			if err != nil {
				return nil, err
			}
			if err := browserMaintenanceFailure(browserMaintenanceReapID, strict, report.Failed); err != nil {
				return nil, err
			}
			return browserReapResult(report, interaction.DryRun), nil
		},
	})
}

// validateReapInvocation rejects a scoped reap and a reap without --all.
func validateReapInvocation(all *bool) func(*cobra.Command) error {
	return func(cmd *cobra.Command) error {
		if err := rejectBrowserScope(browserMaintenanceReapID)(cmd); err != nil {
			return err
		}
		return validateReapOptions(browser.ReapOptions{All: *all})
	}
}

// validateReapOptions rejects reap without --all: prune is the non-killing
// maintenance form, so a kill pass must be explicit.
func validateReapOptions(options browser.ReapOptions) error {
	if options.All {
		return nil
	}
	return newInvalidArgumentsError(fmt.Errorf(
		"%s requires --all; use %s for non-killing maintenance",
		browserCommandLabel(browserMaintenanceReapID),
		browserCommandLabel(browserMaintenancePruneID),
	))
}

// browserMaintenanceFailure turns failed resources into a strict-run error.
// Without --strict, per-resource failures stay in the maintenance report.
func browserMaintenanceFailure(id CommandID, strict bool, failed int) error {
	if !strict || failed == 0 {
		return nil
	}
	return newBrowserMaintenanceError(id, failed)
}

// newBrowserMaintenanceError reports failed resources from a strict maintenance run.
func newBrowserMaintenanceError(id CommandID, failed int) error {
	label := browserCommandLabel(id)
	return newCommandError(
		"maintenance_failed",
		fmt.Sprintf("%s failed for %d resource(s)", label, failed),
		errors.New(label+" failed"),
		"write command error",
	)
}
