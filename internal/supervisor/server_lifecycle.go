package supervisor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/alnah/skixx/internal/browser"
)

const defaultFirstUseReapCooldown = 30 * time.Second

// Reap runs one persistent browser lifecycle pass.
func (server *Server) Reap(ctx context.Context) (browser.ReapReport, error) {
	return server.ReapWithOptions(ctx, browser.ReapOptions{All: true})
}

// ReapWithOptions runs one lifecycle pass; dry-run suppresses mutations.
func (server *Server) ReapWithOptions(
	ctx context.Context,
	options browser.ReapOptions,
) (browser.ReapReport, error) {
	server.browserMu.Lock()
	defer server.browserMu.Unlock()

	report := browser.ReapReport{}
	if server.closed.Load() {
		return report, nil
	}
	var errs []error
	now := server.clock()
	for _, key := range sortedBrowserServiceKeys(server.browsers) {
		service := server.browsers[key]
		var value browser.ReapReport
		var err error
		if options.DryRun {
			value, err = service.ReapAll(ctx, browser.ReapOptions{DryRun: true})
		} else {
			value, err = service.Reap(ctx, now)
		}
		report.Add(value)
		if err != nil {
			errs = append(errs, fmt.Errorf("reap browser %s/%s: %w", key.Local, key.Global, err))
		}
	}
	for _, key := range sortedManagerKeys(server.managers) {
		value, err := server.managers[key].ReapWithOptions(ctx, now, options)
		report.Add(value)
		if err != nil {
			errs = append(errs, fmt.Errorf("reap profile browser %s/%s: %w", key.Local, key.Global, err))
		}
	}
	server.logReapReport("periodic", report, errors.Join(errs...))
	return report, errors.Join(errs...)
}

func (server *Server) reapContainerProfile(
	ctx context.Context,
	metadata requestMetadata,
	profile string,
	engine browser.Engine,
	options browser.ReapOptions,
) (browser.ReapReport, error) {
	dirs, err := resolveStateDirs(metadata)
	if err != nil {
		return browser.ReapReport{}, err
	}
	key := browserServiceKey{Local: dirs.Local, Global: dirs.Global, Engine: engine}

	server.browserMu.Lock()
	defer server.browserMu.Unlock()
	if server.closed.Load() {
		return browser.ReapReport{}, nil
	}
	manager := server.managers[key]
	if manager == nil {
		manager = server.newProfileManager(server.managerOptions(dirs))
		if manager == nil {
			return browser.ReapReport{}, errors.New("browser manager unavailable")
		}
		server.managers[key] = manager
	}
	options.Profile = profile
	return manager.ReapWithOptions(ctx, server.clock(), options)
}

func (server *Server) logReapReport(trigger string, report browser.ReapReport, err error) {
	for _, decision := range report.Decisions {
		server.logReapDecision(trigger, decision)
	}
	if report.ClosedPages != 0 || report.ClosedSessions != 0 || report.ClosedBrowsers != 0 ||
		report.RemovedStates != 0 || report.RemovedLifecycles != 0 || report.RemovedProxies != 0 ||
		report.RemovedNetworks != 0 || report.KilledProcesses != 0 ||
		report.Skipped != 0 || report.Failed != 0 {
		server.logger.Info("browser reaper completed",
			"trigger", trigger,
			"closed_pages", report.ClosedPages,
			"closed_sessions", report.ClosedSessions,
			"closed_browsers", report.ClosedBrowsers,
			"removed_states", report.RemovedStates,
			"removed_lifecycles", report.RemovedLifecycles,
			"removed_proxies", report.RemovedProxies,
			"removed_networks", report.RemovedNetworks,
			"killed_processes", report.KilledProcesses,
			"skipped", report.Skipped,
			"failed", report.Failed,
		)
	}
	if err != nil {
		server.logger.Warn("browser reaper failed", "trigger", trigger)
	}
}

func (server *Server) logReapDecision(trigger string, decision browser.ReapDecision) {
	attributes := []any{
		"trigger", trigger,
		"action", decision.Action,
		"reason", decision.Reason,
		"scope", decision.Scope,
	}
	if decision.ProfileName != "" {
		attributes = append(attributes, "profile", decision.ProfileName)
	}
	if decision.SessionName != "" {
		attributes = append(attributes, "session", decision.SessionName)
	}
	if decision.PageID != "" {
		attributes = append(attributes, "page_id", decision.PageID)
	}
	if decision.ContainerID != "" {
		attributes = append(attributes, "container_id", decision.ContainerID)
	}
	if decision.Network != "" {
		attributes = append(attributes, "network", decision.Network)
	}
	if decision.PID > 0 {
		attributes = append(attributes, "pid", decision.PID)
	}
	if decision.Owned {
		attributes = append(attributes, "owned", true)
	}
	if decision.Age > 0 {
		attributes = append(attributes, "age_ms", decision.Age.Milliseconds())
	}
	server.logger.Info("browser reaper decision", attributes...)
}

// Idle reports whether the daemon can stop after the given inactivity.
func (server *Server) Idle(timeout time.Duration) bool {
	if server.activeCalls.Load() != 0 {
		return false
	}
	server.activityMu.Lock()
	lastActivity := server.lastActivity
	server.activityMu.Unlock()
	if server.clock().Sub(lastActivity) < timeout {
		return false
	}
	return server.activeBrowsers() == 0
}

// Shutdown signals a graceful daemon stop and returns immediately. The daemon
// process then closes browser resources and removes its runtime file.
func (server *Server) Shutdown(context.Context) error {
	server.requestShutdown()
	return nil
}

// Close releases browser resources owned by the server. It is safe to call
// more than once, and browser shutdown is bounded by defaultServerTimeout.
func (server *Server) Close() error {
	server.closeOnce.Do(func() {
		server.cancelCalls()
		server.closed.Store(true)
		server.browserMu.Lock()
		ctx, cancel := context.WithTimeout(context.Background(), defaultServerTimeout)
		defer cancel()
		var errs []error
		for _, key := range sortedBrowserServiceKeys(server.browsers) {
			if err := server.browsers[key].Shutdown(ctx); err != nil {
				errs = append(errs, fmt.Errorf("close browser %s/%s: %w", key.Local, key.Global, err))
			}
		}
		clear(server.browsers)
		managers := make([]*browser.ProfileManager, 0, len(server.managers))
		for _, key := range sortedManagerKeys(server.managers) {
			manager := server.managers[key]
			managers = append(managers, manager)
			if err := manager.Shutdown(ctx); err != nil {
				errs = append(errs, fmt.Errorf("close profile browser %s/%s: %w", key.Local, key.Global, err))
			}
		}
		clear(server.managers)
		server.browserMu.Unlock()
		for _, engine := range sortedEngineKeys(server.pools) {
			if pool := server.pools[engine]; pool != nil {
				errs = append(errs, pool.Close())
			}
		}
		for _, manager := range managers {
			if err := manager.RemoveUnusedNetworks(ctx); err != nil {
				errs = append(errs, fmt.Errorf("remove browser networks: %w", err))
			}
		}
		server.closeErr = errors.Join(errs...)
	})
	return server.closeErr
}

func (server *Server) done() <-chan struct{} {
	return server.shutdownCh
}

func (server *Server) requestShutdown() {
	server.shutdownOnce.Do(func() {
		close(server.shutdownCh)
	})
}

func (server *Server) callContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(server.callCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
	}
}

func (server *Server) beginCall() {
	server.activeCalls.Add(1)
	server.activityMu.Lock()
	server.lastActivity = server.clock()
	server.activityMu.Unlock()
}

func (server *Server) endCall() {
	server.activeCalls.Add(-1)
}

func (server *Server) activeBrowsers() int {
	server.browserMu.Lock()
	defer server.browserMu.Unlock()
	active := 0
	for _, service := range server.browsers {
		active += service.ActiveBrowsers()
	}
	for _, manager := range server.managers {
		active += manager.ActiveBrowsers()
	}
	return active
}

func sortedEngineKeys(pools map[browser.Engine]*browser.Pool) []browser.Engine {
	engines := make([]browser.Engine, 0, len(pools))
	for engine := range pools {
		engines = append(engines, engine)
	}
	slices.Sort(engines)
	return engines
}

func sortedManagerKeys(managers map[browserServiceKey]*browser.ProfileManager) []browserServiceKey {
	keys := make([]browserServiceKey, 0, len(managers))
	for key := range managers {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].Local != keys[j].Local {
			return keys[i].Local < keys[j].Local
		}
		return keys[i].Global < keys[j].Global
	})
	return keys
}
