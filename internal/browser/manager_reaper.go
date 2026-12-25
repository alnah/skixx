package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

const (
	managedTrueLabel = "true"
	browserRoleLabel = "browser"
	proxyRoleLabel   = "egress-proxy"
)

// Reap runs one lifecycle pass for every tracked profile.
func (manager *ProfileManager) Reap(ctx context.Context, now time.Time) (ReapReport, error) {
	return manager.ReapWithOptions(ctx, now, ReapOptions{All: true})
}

// RemoveUnusedNetworks removes managed networks when no managed container remains.
func (manager *ProfileManager) RemoveUnusedNetworks(ctx context.Context) error {
	if manager == nil || manager.options.Runtime == nil || manager.options.Isolation != IsolationContainer {
		return nil
	}
	_, err := manager.ReapWithOptions(ctx, time.Now(), ReapOptions{})
	return err
}

// ReapWithOptions runs one lifecycle and global container pass.
func (manager *ProfileManager) ReapWithOptions(
	ctx context.Context,
	now time.Time,
	options ReapOptions,
) (ReapReport, error) {
	manager.mu.Lock()
	defer manager.mu.Unlock()

	report := ReapReport{}
	var errs []error
	if strings.TrimSpace(options.Profile) != "" {
		options.Profile = normalizedBrowserProfile(options.Profile)
	}
	profile := options.Profile
	if !options.DryRun && options.All {
		for key, service := range manager.services {
			if profile != "" && key.Profile != profile {
				continue
			}
			if options.Engine != "" && key.Engine != options.Engine {
				continue
			}
			value, err := service.Reap(ctx, now)
			report.Add(value)
			if err != nil {
				errs = append(errs, fmt.Errorf("reap profile %q: %w", key.Profile, err))
			}
		}
	}
	runtimeReport, runtimeErr := manager.reapManagedContainers(ctx, now, options)
	report.Add(runtimeReport)
	if runtimeErr != nil {
		errs = append(errs, runtimeErr)
	}
	return report, errors.Join(errs...)
}

//nolint:gocyclo // Reaper keeps discovery, browser and proxy guardrails explicit.
func (manager *ProfileManager) reapManagedContainers(
	ctx context.Context,
	now time.Time,
	options ReapOptions,
) (ReapReport, error) {
	var report ReapReport
	if manager.options.Runtime == nil || manager.options.Isolation != IsolationContainer {
		return report, nil
	}
	states, err := manager.options.Runtime.ListContainers(ctx, oci.LabelSelector{
		"skixx.managed": managedTrueLabel,
	})
	if err != nil {
		report.Failed++
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "fail", Reason: "list_containers",
		})
		return report, fmt.Errorf("list managed containers: %w", err)
	}

	remaining := make(map[string]oci.ContainerState, len(states))
	for _, state := range states {
		if state.ID != "" && state.Labels["skixx.managed"] == managedTrueLabel {
			remaining[state.ID] = state
		}
	}
	ordered := sortedManagedContainers(remaining)

	for _, state := range ordered {
		if state.Labels["skixx.role"] != browserRoleLabel {
			continue
		}
		if options.Profile != "" &&
			strings.TrimSpace(state.Labels["skixx.profile"]) != strings.TrimSpace(options.Profile) {
			continue
		}
		key, ok := manager.containerKey(state.Labels)
		if !ok {
			report.Skipped++
			report.Decisions = append(report.Decisions, skipManagedDecision(state, "label_mismatch"))
			continue
		}
		if options.Engine != "" && key.Engine != options.Engine {
			continue
		}
		if options.Profile != "" && key.Profile != strings.TrimSpace(options.Profile) {
			continue
		}
		service := manager.serviceLocked(key)
		if service == nil {
			report.Failed++
			report.Decisions = append(report.Decisions, skipManagedDecision(state, "service_unavailable"))
			continue
		}
		if manager.reapBrowserContainer(ctx, service, key, state, now, options.All, options.DryRun, &report) {
			delete(remaining, state.ID)
		}
	}

	used := runningBrowserKeys(remaining)
	for _, state := range sortedManagedContainers(remaining) {
		if state.Labels["skixx.role"] != proxyRoleLabel {
			continue
		}
		if options.Profile != "" &&
			strings.TrimSpace(state.Labels["skixx.profile"]) != strings.TrimSpace(options.Profile) {
			continue
		}
		key, ok := manager.containerKey(state.Labels)
		if !ok || !manager.proxyNetworkMatches(state) {
			report.Skipped++
			report.Decisions = append(report.Decisions, skipManagedDecision(state, "label_mismatch"))
			continue
		}
		if options.Engine != "" && key.Engine != options.Engine {
			continue
		}
		if options.Profile != "" && key.Profile != strings.TrimSpace(options.Profile) {
			continue
		}
		if used[key] {
			report.Skipped++
			report.Decisions = append(report.Decisions, skipManagedDecision(state, "proxy_in_use"))
			continue
		}
		if manager.removeProxyContainer(ctx, key, state, options.DryRun, &report) {
			delete(remaining, state.ID)
		}
	}

	manager.removeUnusedNetworks(ctx, len(remaining), options.DryRun, &report)
	return report, nil
}

func (manager *ProfileManager) reapBrowserContainer(
	ctx context.Context,
	service *PersistentService,
	key InstanceKey,
	state oci.ContainerState,
	now time.Time,
	allowKill bool,
	dryRun bool,
	report *ReapReport,
) bool {
	persisted, stateErr := service.loadState(key.Scope)
	statePresent := stateErr == nil
	if stateErr != nil && !errors.Is(stateErr, os.ErrNotExist) {
		reason := "state_unreadable"
		if errors.Is(stateErr, ErrEngineProfileMismatch) {
			reason = "state_mismatch"
		}
		report.Skipped++
		report.Decisions = append(report.Decisions, skipManagedDecision(state, reason))
		return false
	}
	if statePresent {
		if persisted.ContainerID != state.ID ||
			normalizedBrowserProfile(persisted.Profile) != key.Profile ||
			normalizedProfileEngine(persisted.Engine) != key.Engine {
			report.Skipped++
			report.Decisions = append(report.Decisions, skipManagedDecision(state, "state_mismatch"))
			return false
		}
		if state.Running {
			report.Skipped++
			report.Decisions = append(report.Decisions, skipManagedDecision(state, "state_present"))
			return false
		}
		return manager.removeBrowserContainer(
			ctx, service, key, state, true, false, "container_stopped", dryRun, report,
		)
	}
	if !state.Running {
		return manager.removeBrowserContainer(
			ctx, service, key, state, false, true, "container_stopped", dryRun, report,
		)
	}
	age, ok := manager.orphanBrowserAge(service, key.Scope, state, now)
	if !ok || age < manager.orphanBrowserTTL() {
		report.Skipped++
		report.Decisions = append(report.Decisions, skipManagedDecision(state, "orphan_recent"))
		return false
	}
	if !allowKill {
		report.Skipped++
		report.Decisions = append(report.Decisions, skipManagedDecision(state, "not_allowed"))
		return false
	}
	return manager.removeBrowserContainer(
		ctx, service, key, state, false, true, "orphan_stale", dryRun, report,
	)
}

func (manager *ProfileManager) removeBrowserContainer(
	ctx context.Context,
	service *PersistentService,
	key InstanceKey,
	state oci.ContainerState,
	removeState bool,
	removeLifecycle bool,
	reason string,
	dryRun bool,
	report *ReapReport,
) bool {
	action := "remove_container"
	if state.Running {
		action = "stop_container"
	}
	if dryRun {
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: action, Reason: "dry_run", Scope: key.Scope, ProfileName: key.Profile,
			ContainerID: state.ID, Owned: true,
		})
		return true
	}
	if state.Running {
		if err := manager.options.Runtime.StopContainer(
			ctx, state.ID, service.containerStopTimeout,
		); err != nil {
			report.Failed++
			report.Decisions = append(report.Decisions, ReapDecision{
				Action: "fail", Reason: "container_stop", Scope: key.Scope, ProfileName: key.Profile,
				ContainerID: state.ID, Owned: true,
			})
			return false
		}
		report.KilledProcesses++
	}
	if err := manager.options.Runtime.RemoveContainer(ctx, state.ID); err != nil {
		report.Failed++
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "fail", Reason: "container_remove", Scope: key.Scope, ProfileName: key.Profile,
			ContainerID: state.ID, Owned: true,
		})
		return false
	}
	report.ClosedBrowsers++
	if removeState {
		if err := service.removeState(key.Scope); err != nil {
			report.Failed++
		}
	}
	if removeLifecycle {
		if err := service.removeLifecycle(key.Scope); err != nil {
			report.Failed++
		}
	}
	service.invalidateConnection(key.Scope)
	service.deleteBrowser(key.Scope)
	report.Decisions = append(report.Decisions, ReapDecision{
		Action: action, Reason: reason, Scope: key.Scope, ProfileName: key.Profile,
		ContainerID: state.ID, Owned: true,
	})
	return true
}

func (manager *ProfileManager) removeProxyContainer(
	ctx context.Context,
	key InstanceKey,
	state oci.ContainerState,
	dryRun bool,
	report *ReapReport,
) bool {
	if dryRun {
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "remove_container", Reason: "dry_run", Scope: key.Scope,
			ProfileName: key.Profile, ContainerID: state.ID, Network: state.Labels["skixx.network"],
			Owned: true,
		})
		return true
	}
	if state.Running {
		if err := manager.options.Runtime.StopContainer(
			ctx, state.ID, manager.containerStopTimeout(),
		); err != nil {
			report.Failed++
			report.Decisions = append(report.Decisions, ReapDecision{
				Action: "fail", Reason: "proxy_stop", Scope: key.Scope, ProfileName: key.Profile,
				ContainerID: state.ID, Owned: true,
			})
			return false
		}
	}
	if err := manager.options.Runtime.RemoveContainer(ctx, state.ID); err != nil {
		report.Failed++
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "fail", Reason: "proxy_remove", Scope: key.Scope, ProfileName: key.Profile,
			ContainerID: state.ID, Owned: true,
		})
		return false
	}
	if service := manager.services[key]; service != nil {
		if launcher, ok := service.launcher.(*ContainerLauncher); ok {
			launcher.forgetProxy(state.ID)
		}
	}
	report.RemovedProxies++
	report.Decisions = append(report.Decisions, ReapDecision{
		Action: "remove_container", Reason: "proxy_orphan", Scope: key.Scope,
		ProfileName: key.Profile, ContainerID: state.ID, Network: state.Labels["skixx.network"],
		Owned: true,
	})
	return true
}

func (manager *ProfileManager) removeUnusedNetworks(
	ctx context.Context,
	remaining int,
	dryRun bool,
	report *ReapReport,
) {
	if remaining > 0 || manager.options.Runtime == nil {
		return
	}
	for _, name := range manager.managedNetworkNames() {
		if dryRun {
			report.Decisions = append(report.Decisions, ReapDecision{
				Action: "remove_network", Reason: "dry_run", Network: name,
			})
			continue
		}
		if err := manager.options.Runtime.RemoveNetwork(ctx, name); err != nil {
			report.Failed++
			report.Decisions = append(report.Decisions, ReapDecision{
				Action: "fail", Reason: "remove_network", Network: name,
			})
			continue
		}
		report.RemovedNetworks++
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "remove_network", Reason: "unused", Network: name,
		})
	}
}

func (manager *ProfileManager) managedNetworkNames() []string {
	internal := strings.TrimSpace(manager.options.NetworkName)
	if internal == "" {
		internal = defaultContainerNetwork
	}
	external := strings.TrimSpace(manager.options.ProxyNetworkName)
	if external == "" {
		external = defaultEgressNetwork
	}
	if external == internal {
		return []string{internal}
	}
	return []string{internal, external}
}

func (manager *ProfileManager) containerKey(labels map[string]string) (InstanceKey, bool) {
	scope := strings.TrimSpace(labels["skixx.scope"])
	if scope != "local" && scope != "global" {
		return InstanceKey{}, false
	}
	profile := strings.TrimSpace(labels["skixx.profile"])
	if profile == "" || profile != normalizedBrowserProfile(profile) {
		return InstanceKey{}, false
	}
	engine := EngineChrome
	if raw := strings.TrimSpace(labels["skixx.engine"]); raw != "" {
		engine = Engine(raw)
	}
	if _, err := NewEngineRegistry().Descriptor(engine); err != nil {
		return InstanceKey{}, false
	}
	return InstanceKey{Scope: scope, Profile: profile, Engine: engine}, true
}

func (manager *ProfileManager) proxyNetworkMatches(state oci.ContainerState) bool {
	network := strings.TrimSpace(state.Labels["skixx.network"])
	if network == "" {
		return true
	}
	return network == manager.managedNetworkNames()[0]
}

func (manager *ProfileManager) orphanBrowserAge(
	service *PersistentService,
	scope string,
	state oci.ContainerState,
	now time.Time,
) (time.Duration, bool) {
	start := state.StartedAt
	lifecycle, err := service.loadLifecycle(scope)
	if err == nil && lifecycle.UpdatedAt.After(start) {
		start = lifecycle.UpdatedAt
	}
	if start.IsZero() {
		return 0, false
	}
	return now.Sub(start), true
}

func (manager *ProfileManager) containerStopTimeout() time.Duration {
	timeout := manager.options.ServiceOptions.ContainerStopTimeout
	if timeout <= 0 {
		return defaultContainerStopTimeout
	}
	return timeout
}

func (manager *ProfileManager) orphanBrowserTTL() time.Duration {
	return manager.options.ServiceOptions.Lifecycle.withDefaults().BrowserIdle
}

func runningBrowserKeys(states map[string]oci.ContainerState) map[InstanceKey]bool {
	used := make(map[InstanceKey]bool)
	for _, state := range states {
		if state.Labels["skixx.role"] != browserRoleLabel || !state.Running {
			continue
		}
		scope := strings.TrimSpace(state.Labels["skixx.scope"])
		profile := strings.TrimSpace(state.Labels["skixx.profile"])
		if (scope == "local" || scope == "global") && profile != "" {
			engine := EngineChrome
			if raw := strings.TrimSpace(state.Labels["skixx.engine"]); raw != "" {
				engine = Engine(raw)
			}
			used[InstanceKey{Scope: scope, Profile: profile, Engine: engine}] = true
		}
	}
	return used
}

func sortedManagedContainers(states map[string]oci.ContainerState) []oci.ContainerState {
	result := make([]oci.ContainerState, 0, len(states))
	for _, state := range states {
		result = append(result, state)
	}
	sort.Slice(result, func(i int, j int) bool {
		return result[i].ID < result[j].ID
	})
	return result
}

func skipManagedDecision(state oci.ContainerState, reason string) ReapDecision {
	return ReapDecision{
		Action: "skip", Reason: reason,
		Scope:       state.Labels["skixx.scope"],
		ProfileName: state.Labels["skixx.profile"],
		ContainerID: state.ID,
		Owned:       true,
	}
}
