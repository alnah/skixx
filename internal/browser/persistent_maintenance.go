package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// Prune removes dead browser state and lifecycle files and expires inactive
// pages across local and global scopes. It never kills a browser process, and
// the report carries MaintenanceModePrune.
func (service *PersistentService) Prune(ctx context.Context, options MaintenanceOptions) (ReapReport, error) {
	return service.runMaintenance(MaintenanceModePrune, func(scope string) (ReapReport, error) {
		return service.maintainScope(ctx, scope, options.DryRun, false)
	})
}

// ReapAll runs one maintenance pass per scope. With options.All it also kills
// verified stale owned browsers; the report carries MaintenanceModeReap.
func (service *PersistentService) ReapAll(ctx context.Context, options ReapOptions) (ReapReport, error) {
	return service.runMaintenance(MaintenanceModeReap, func(scope string) (ReapReport, error) {
		return service.maintainScope(ctx, scope, options.DryRun, options.All)
	})
}

// runMaintenance runs run for the local and global scopes, merges the reports,
// stamps the merged report with mode, and joins per-scope errors.
func (service *PersistentService) runMaintenance(
	mode MaintenanceMode,
	run func(scope string) (ReapReport, error),
) (ReapReport, error) {
	var report ReapReport
	var errs []error
	for _, scope := range []string{"local", "global"} {
		scopeReport, err := run(scope)
		report.Add(scopeReport)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s browser %s: %w", mode, scope, err))
		}
	}
	return report.WithMode(mode), errors.Join(errs...)
}

// maintainScope runs one maintenance pass over one scope. A missing state file
// leaves only an orphan lifecycle to prune; allowKill extends the pass from
// orphan state removal to verified stale owned process kills.
func (service *PersistentService) maintainScope(
	ctx context.Context,
	scope string,
	dryRun bool,
	allowKill bool,
) (ReapReport, error) {
	var report ReapReport
	state, err := service.loadState(scope)
	if errors.Is(err, os.ErrNotExist) {
		return service.pruneOrphanLifecycle(scope, dryRun)
	}
	if err != nil {
		return report, err
	}
	state.Scope = scope
	return service.maintainState(ctx, state, dryRun, allowKill)
}

// maintainState dispatches one loaded state to the container, dead, external,
// or owned host path that owns its maintenance.
func (service *PersistentService) maintainState(
	ctx context.Context,
	state persistentBrowserState,
	dryRun bool,
	allowKill bool,
) (ReapReport, error) {
	scope := state.Scope
	if isContainerState(state) {
		return service.maintainContainerState(ctx, state, dryRun, allowKill)
	}
	status := service.processState(state)
	if !status.Alive {
		return service.removeDeadState(scope, state, dryRun)
	}
	if !state.Owned {
		return service.maintainExternalState(ctx, state, dryRun)
	}
	return service.maintainOwnedHostState(ctx, state, status, dryRun, allowKill)
}

// maintainOwnedHostState maintains one live owned host browser: it reaps through
// CDP when reachable, otherwise skips or kills according to allowKill and the
// verified process identity.
func (service *PersistentService) maintainOwnedHostState(
	ctx context.Context,
	state persistentBrowserState,
	status processStatus,
	dryRun bool,
	allowKill bool,
) (ReapReport, error) {
	var report ReapReport
	scope := state.Scope
	if dryRun {
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "skip", Reason: "dry_run", Scope: scope, PID: state.BrowserPID, Owned: true,
		})
		return report, nil
	}
	connection, connectErr := service.connectionFor(ctx, scope, state.DebugURL)
	if connectErr == nil {
		return service.reapConnectedHostState(ctx, state, connection)
	}
	if !allowKill {
		report.Skipped++
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "skip", Reason: "cdp_unavailable", Scope: scope, PID: state.BrowserPID, Owned: true,
		})
		return report, nil
	}
	if !status.Verified {
		report.Skipped++
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "skip", Reason: "identity_mismatch", Scope: scope, PID: state.BrowserPID, Owned: true,
		})
		return report, nil
	}
	if err := service.terminateOwned(ctx, state.BrowserPID); err != nil {
		report.Failed++
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "fail", Reason: "terminate_failed", Scope: scope, PID: state.BrowserPID, Owned: true,
		})
		return report, nil //nolint:nilerr // Per-resource failure is reported in the maintenance result.
	}
	report.KilledProcesses++
	report.Decisions = append(report.Decisions, ReapDecision{
		Action: "kill_process", Reason: "cdp_unavailable", Scope: scope, PID: state.BrowserPID, Owned: true,
	})
	if err := service.removeState(scope); err != nil {
		report.Failed++
		return report, err
	}
	if err := service.removeLifecycle(scope); err != nil {
		report.Failed++
		return report, err
	}
	report.RemovedStates++
	report.RemovedLifecycles++
	service.invalidateConnection(scope)
	service.deleteBrowser(scope)
	return report, nil
}

// reapConnectedHostState restores the lifecycle from a reachable owned browser,
// reaps expired resources, and persists the result.
func (service *PersistentService) reapConnectedHostState(
	ctx context.Context,
	state persistentBrowserState,
	connection BrowserConnection,
) (ReapReport, error) {
	var report ReapReport
	scope := state.Scope
	if err := service.ensureInstanceState(&state); err != nil {
		return report, err
	}
	if err := service.restoreLifecycle(ctx, state, connection); err != nil {
		return report, err
	}
	scopeReport, reapErr := service.reapScope(ctx, scope, service.clock())
	report.Add(scopeReport)
	if persistErr := service.persistLifecycle(scope); persistErr != nil {
		report.Failed++
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "fail", Reason: "lifecycle_persist", Scope: scope, PID: state.BrowserPID, Owned: true,
		})
		if reapErr == nil {
			reapErr = persistErr
		}
	}
	return report, reapErr
}

// maintainExternalState maintains one live browser Skixx does not own: it reaps
// through CDP when reachable and otherwise removes the dead state.
func (service *PersistentService) maintainExternalState(
	ctx context.Context,
	state persistentBrowserState,
	dryRun bool,
) (ReapReport, error) {
	var report ReapReport
	scope := state.Scope
	if dryRun {
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "skip",
			Reason: "dry_run",
			Scope:  scope,
			PID:    state.BrowserPID,
		})
		return report, nil
	}
	connection, err := service.connectionFor(ctx, scope, state.DebugURL)
	if err != nil {
		return service.removeDeadState(scope, state, dryRun)
	}
	if err := service.ensureInstanceState(&state); err != nil {
		return report, err
	}
	if err := service.restoreLifecycle(ctx, state, connection); err != nil {
		return report, err
	}
	scopeReport, reapErr := service.reapScope(ctx, scope, service.clock())
	report.Add(scopeReport)
	if persistErr := service.persistLifecycle(scope); persistErr != nil {
		return report, persistErr
	}
	return report, reapErr
}

// removeDeadState removes state and lifecycle files for a browser whose process
// is gone, or reports the planned removal during a dry run.
func (service *PersistentService) removeDeadState(
	scope string,
	state persistentBrowserState,
	dryRun bool,
) (ReapReport, error) {
	var report ReapReport
	if dryRun {
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "remove_state",
			Reason: "dry_run",
			Scope:  scope,
			PID:    state.BrowserPID,
			Owned:  state.Owned,
		})
		return report, nil
	}
	if err := service.removeState(scope); err != nil {
		return report, err
	}
	if err := service.removeLifecycle(scope); err != nil {
		return report, err
	}
	report.RemovedStates++
	report.RemovedLifecycles++
	report.Decisions = append(report.Decisions, ReapDecision{
		Action: "remove_state",
		Reason: "process_dead",
		Scope:  scope,
		PID:    state.BrowserPID,
		Owned:  state.Owned,
	})
	service.invalidateConnection(scope)
	service.deleteBrowser(scope)
	return report, nil
}

// pruneOrphanLifecycle removes a lifecycle file left without a state file, or
// reports the planned removal during a dry run.
func (service *PersistentService) pruneOrphanLifecycle(
	scope string,
	dryRun bool,
) (ReapReport, error) {
	var report ReapReport
	_, err := service.loadLifecycle(scope)
	if errors.Is(err, os.ErrNotExist) {
		return report, nil
	}
	if err != nil {
		return report, err
	}
	if dryRun {
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "remove_lifecycle",
			Reason: "dry_run",
			Scope:  scope,
		})
		return report, nil
	}
	if err := service.removeLifecycle(scope); err != nil {
		return report, err
	}
	report.RemovedLifecycles++
	report.Decisions = append(report.Decisions, ReapDecision{
		Action: "remove_lifecycle",
		Reason: "state_missing",
		Scope:  scope,
	})
	return report, nil
}

// processStatus reports whether a recorded browser process is alive and whether
// it still matches its recorded start time and executable.
type processStatus struct {
	Alive    bool
	Verified bool
}

// processState inspects the recorded browser process. A process without recorded
// identity counts as alive but unverified.
func (service *PersistentService) processState(state persistentBrowserState) processStatus {
	if state.BrowserPID <= 0 {
		return processStatus{}
	}
	if state.ProcessStartedAt.IsZero() || state.Executable == "" {
		return processStatus{Alive: true}
	}
	identity, err := service.inspectProcess(state.BrowserPID)
	if err != nil {
		return processStatus{}
	}
	return processStatus{
		Alive:    true,
		Verified: identity.StartedAt.Equal(state.ProcessStartedAt) && identity.Executable == state.Executable,
	}
}
