package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Start launches an owned browser unless current state is still running.
func (service *PersistentService) Start(ctx context.Context, request StartRequest) (BrowserStatus, error) {
	if request.Show {
		if err := service.requireCapability(CapabilityHeadful); err != nil {
			return BrowserStatus{}, err
		}
	}
	if err := service.requireCapability(CapabilityPersistentSessions); err != nil {
		return BrowserStatus{}, err
	}
	scope := service.resolveScope(request.Scope)
	profile := normalizedBrowserProfile(request.Profile)
	state, readErr := service.loadState(scope)
	switch {
	case readErr == nil:
		if status, done, err := service.resumeBrowser(ctx, scope, state); done {
			status.Profile = profile
			return status, err
		}
	case errors.Is(readErr, os.ErrNotExist):
		if err := service.missingStateProfileOwnership(normalizedScope(request.Scope) == "auto", scope); err != nil {
			return BrowserStatus{}, err
		}
		service.invalidateConnection(scope)
	case !errors.Is(readErr, ErrBrowserStateCorrupt):
		return BrowserStatus{}, readErr
	default:
		service.invalidateConnection(scope)
	}
	status, err := service.launchBrowser(ctx, scope, profile, request.Show)
	status.Profile = profile
	return status, err
}

// missingStateProfileOwnership refuses to launch when another engine owns the
// same profile in the requested scope. Auto scope checks local and global state.
func (service *PersistentService) missingStateProfileOwnership(auto bool, scope string) error {
	if auto {
		for _, candidate := range []string{"local", "global"} {
			if err := service.profileOwnershipError(candidate); err != nil {
				return err
			}
		}
		return nil
	}
	return service.profileOwnershipError(scope)
}

func (service *PersistentService) resumeBrowser(
	ctx context.Context,
	scope string,
	state persistentBrowserState,
) (BrowserStatus, bool, error) {
	connection, connectErr := service.connectAndCache(ctx, scope, state.DebugURL)
	if connectErr == nil {
		if err := service.ensureInstanceState(&state); err != nil {
			return BrowserStatus{}, true, err
		}
		if err := service.restoreLifecycle(ctx, state, connection); err != nil {
			return BrowserStatus{}, true, err
		}
		service.touchBrowser(scope, service.clock(), state.Owned)
		if err := service.persistLifecycle(scope); err != nil {
			return BrowserStatus{}, true, err
		}
		return state.status("running"), true, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return BrowserStatus{}, true, ctxErr
	}
	service.invalidateConnection(scope)
	if state.Owned {
		if isContainerState(state) {
			if err := service.stopContainerBrowser(ctx, state); err != nil {
				return BrowserStatus{}, true, err
			}
		} else if err := service.terminateOwned(ctx, state.BrowserPID); err != nil {
			return BrowserStatus{}, true, err
		}
	}
	return BrowserStatus{}, false, nil
}

type readyConnection interface {
	ValidateReady(context.Context) error
}

// validatePersistentConnection checks page readiness when the connection
// supports it, falling back to Ping for lighter test and connector seams.
func validatePersistentConnection(ctx context.Context, connection BrowserConnection) error {
	if ready, ok := connection.(readyConnection); ok {
		return ready.ValidateReady(ctx)
	}
	return connection.Ping(ctx)
}

func (service *PersistentService) launchBrowser(
	ctx context.Context,
	scope string,
	profile string,
	show bool,
) (BrowserStatus, error) {
	instanceID, err := newBrowserInstanceID()
	if err != nil {
		return BrowserStatus{}, fmt.Errorf("create browser instance: %w", err)
	}
	dataDir := filepath.Join(service.stateDir(scope), profileDataDirName(service.engine))
	if service.engine != EngineChrome {
		if mkdirErr := os.MkdirAll(dataDir, 0o700); mkdirErr != nil {
			return BrowserStatus{}, fmt.Errorf("create browser data directory: %w", mkdirErr)
		}
	}
	result, err := service.launcher.LaunchBrowser(ctx, LaunchRequest{
		Scope:      scope,
		Profile:    profile,
		Engine:     service.engine,
		InstanceID: instanceID,
		DataDir:    dataDir,
		Show:       show,
		BrowserBin: service.browserBin,
		NoSandbox:  service.noSandbox,
	})
	if err != nil {
		return BrowserStatus{}, fmt.Errorf("launch persistent browser: %w", err)
	}
	isolation := result.Isolation
	if isolation == "" {
		isolation = service.isolation
	}
	state := persistentBrowserState{
		Engine:      service.engine,
		Scope:       scope,
		Profile:     profile,
		Isolation:   isolation,
		ContainerID: result.ContainerID,
		DebugURL:    result.DebugURL,
		BrowserPID:  result.BrowserPID,
		Owned:       true,
		DataDir:     dataDir,
		InstanceID:  instanceID,
	}
	if identity, identityErr := service.inspectProcess(result.BrowserPID); identityErr == nil {
		state.ProcessStartedAt = identity.StartedAt.UTC()
		state.Executable = identity.Executable
	}
	connection, connectErr := service.connectAndCache(ctx, scope, state.DebugURL)
	if connectErr == nil {
		attachConnectionDiagnostics(connection, result.diagnostics)
		if validateErr := validatePersistentConnection(ctx, connection); validateErr != nil {
			connectErr = fmt.Errorf("validate %s connection: %w", engineLabel(service.engine), validateErr)
		}
	}
	if connectErr != nil && (service.engine == EngineChrome || connection != nil) {
		connectErr = fmt.Errorf("%w: %w", ErrEngineUnavailable, connectErr)
		connectErr = appendChromeDiagnostics(connectErr, result.stderrOutput(), service.engine == EngineChrome)
		abortErr := service.abortNewBrowser(ctx, scope, state, connection, connectErr)
		return BrowserStatus{}, errors.Join(connectErr, abortErr)
	}
	if saveErr := service.saveState(state); saveErr != nil {
		return BrowserStatus{}, errors.Join(saveErr, service.abortNewBrowser(ctx, scope, state, connection, connectErr))
	}
	service.resetBrowser(scope, service.clock(), true)
	service.setScopeDiagnostics(scope, result.diagnostics)
	service.browsers[scope].InstanceID = instanceID
	if err := service.persistLifecycle(scope); err != nil {
		_ = service.abortNewBrowser(ctx, scope, state, connection, connectErr)
		return BrowserStatus{}, err
	}
	return state.status("running"), nil
}

func (service *PersistentService) abortNewBrowser(
	ctx context.Context,
	scope string,
	state persistentBrowserState,
	connection BrowserConnection,
	connectErr error,
) error {
	service.invalidateConnection(scope)
	service.deleteBrowser(scope)
	var errs []error
	if connection != nil {
		if connectErr == nil {
			errs = append(errs, connection.Close(ctx))
		} else {
			errs = append(errs, connection.Disconnect(ctx))
		}
	}
	if isContainerState(state) {
		errs = append(errs, service.stopContainerBrowser(ctx, state))
	} else if connectErr != nil {
		errs = append(errs, service.terminateOwned(ctx, state.BrowserPID))
	}
	return errors.Join(errs...)
}

// Stop clears state and closes only owned browsers.
func (service *PersistentService) Stop(ctx context.Context, request StopRequest) (BrowserStatus, error) {
	if err := service.requireCapability(CapabilityPersistentSessions); err != nil {
		return BrowserStatus{}, err
	}
	scope := service.resolveScope(request.Scope)
	profile := normalizedBrowserProfile(request.Profile)
	state, err := service.loadState(scope)
	if errors.Is(err, os.ErrNotExist) {
		status, stopErr := service.stopMissingBrowser(scope)
		status.Profile = profile
		if closeErr := service.closeLauncher(ctx); closeErr != nil {
			return status, errors.Join(stopErr, closeErr)
		}
		return status, stopErr
	}
	if err != nil {
		return BrowserStatus{}, err
	}
	if err := service.closeStoppedBrowser(ctx, scope, state); err != nil {
		return BrowserStatus{}, err
	}
	if err := service.removeStoppedState(scope); err != nil {
		return BrowserStatus{}, err
	}
	status := state.status("stopped")
	status.Scope = scope
	status.Profile = profile
	if closeErr := service.closeLauncher(ctx); closeErr != nil {
		return status, closeErr
	}
	return status, nil
}

func (service *PersistentService) stopMissingBrowser(scope string) (BrowserStatus, error) {
	service.invalidateConnection(scope)
	service.deleteBrowser(scope)
	if err := service.removeLifecycle(scope); err != nil {
		return BrowserStatus{}, err
	}
	return BrowserStatus{Status: "stopped", Engine: service.engine, Scope: scope}, nil
}

func (service *PersistentService) closeStoppedBrowser(
	ctx context.Context,
	scope string,
	state persistentBrowserState,
) error {
	if isContainerState(state) && state.Owned {
		return service.closeContainerBrowser(ctx, state)
	}
	connection, connected := service.cachedConnection(scope)
	if !connected || connection.DebugURL != state.DebugURL {
		if cached, err := service.connectionFor(ctx, scope, state.DebugURL); err == nil {
			connection = cachedBrowserConnection{DebugURL: state.DebugURL, Connection: cached}
			connected = true
		}
	}
	if !state.Owned {
		if !connected {
			return nil
		}
		if err := disconnectConnection(ctx, connection.Connection); err != nil {
			return fmt.Errorf("disconnect external browser: %w", err)
		}
		return nil
	}
	if !connected {
		return service.terminateOwned(ctx, state.BrowserPID)
	}
	closeErr := connection.Connection.Close(ctx)
	if closeErr == nil {
		return service.terminateOwned(ctx, state.BrowserPID)
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("close owned browser: %w", ctxErr)
	}
	termErr := service.terminateOwned(ctx, state.BrowserPID)
	if termErr != nil {
		return errors.Join(fmt.Errorf("close owned browser: %w", closeErr), termErr)
	}
	return nil
}

func (service *PersistentService) removeStoppedState(scope string) error {
	if err := service.removeState(scope); err != nil {
		return err
	}
	if err := service.removeLifecycle(scope); err != nil {
		return err
	}
	service.invalidateConnection(scope)
	service.deleteBrowser(scope)
	return nil
}

// Status reports the persistent browser state for a request scope.
//
// Explicit scopes report missing, running, or stale state without returning an
// error for missing or stale state. The auto scope prefers a running local
// browser, then a running global browser, and otherwise reports local state.
func (service *PersistentService) Status(ctx context.Context, request StatusRequest) (BrowserStatus, error) {
	if err := service.requireCapability(CapabilityPersistentSessions); err != nil {
		return BrowserStatus{}, err
	}
	if normalizedScope(request.Scope) == "auto" {
		return service.autoStatus(ctx, request.Profile)
	}
	return service.scopeStatus(ctx, normalizedScope(request.Scope), request.Profile)
}

// autoStatus resolves the auto scope by probing local state first, then global.
// A running browser wins; when neither runs, local state is reported. A local
// error is returned only when global state does not provide a running browser.
func (service *PersistentService) autoStatus(ctx context.Context, profile string) (BrowserStatus, error) {
	localStatus, localErr := service.scopeStatus(ctx, "local", profile)
	if localErr == nil && localStatus.Status == "running" {
		return localStatus, nil
	}
	globalStatus, globalErr := service.scopeStatus(ctx, "global", profile)
	if globalErr == nil && globalStatus.Status == "running" {
		return globalStatus, nil
	}
	if localErr != nil {
		return BrowserStatus{}, localErr
	}
	return localStatus, nil
}

// scopeStatus reports state for one explicit scope. Missing and stale state are
// reported as statuses; other state load errors are returned. The requested
// profile overrides the profile stored in state.
func (service *PersistentService) scopeStatus(
	ctx context.Context,
	scope string,
	profile string,
) (BrowserStatus, error) {
	profile = normalizedBrowserProfile(profile)
	state, err := service.loadState(scope)
	if errors.Is(err, os.ErrNotExist) {
		return BrowserStatus{
			Status:  "missing",
			Engine:  service.engine,
			Scope:   scope,
			Profile: profile,
		}, nil
	}
	if err != nil {
		return BrowserStatus{}, err
	}
	connection, connectErr := service.connectionFor(ctx, scope, state.DebugURL)
	if connectErr == nil {
		if pingErr := connection.Ping(ctx); pingErr == nil {
			return newStateStatus(state, "running", profile), nil
		}
		_ = disconnectConnection(ctx, connection)
	}
	service.invalidateConnection(scope)
	return newStateStatus(state, "stale", profile), nil
}

// newStateStatus builds a status report from loaded state and an explicit profile.
func newStateStatus(state persistentBrowserState, status string, profile string) BrowserStatus {
	result := state.status(status)
	result.Profile = profile
	return result
}

// Connect validates and stores an external browser debugger endpoint.
func (service *PersistentService) Connect(ctx context.Context, request ConnectRequest) (BrowserStatus, error) {
	if err := service.requireCapability(CapabilityPersistentSessions); err != nil {
		return BrowserStatus{}, err
	}
	if err := service.allow(ctx, ActionConnect, policyHostFromHostPort(request.HostPort)); err != nil {
		return BrowserStatus{}, err
	}
	scope := service.resolveScope(request.Scope)
	debugURL, err := service.lookupDebuggerURL(ctx, request.HostPort)
	if err != nil {
		return BrowserStatus{}, err
	}
	connection, err := service.connector.ConnectBrowser(ctx, debugURL)
	if err != nil {
		return BrowserStatus{}, fmt.Errorf("connect external browser: %w", err)
	}
	if oldState, readErr := service.loadState(scope); readErr == nil {
		if closeErr := service.closeStateBrowser(ctx, oldState); closeErr != nil {
			_ = disconnectConnection(ctx, connection)
			return BrowserStatus{}, closeErr
		}
	}
	instanceID, err := newBrowserInstanceID()
	if err != nil {
		_ = disconnectConnection(ctx, connection)
		return BrowserStatus{}, fmt.Errorf("create browser instance: %w", err)
	}
	state := persistentBrowserState{
		Engine:     service.engine,
		Scope:      scope,
		DebugURL:   debugURL,
		Owned:      false,
		InstanceID: instanceID,
		UpdatedAt:  service.clock().UTC(),
	}
	if err := service.saveState(state); err != nil {
		_ = disconnectConnection(ctx, connection)
		service.invalidateConnection(scope)
		return BrowserStatus{}, err
	}
	service.cacheConnection(scope, debugURL, connection)
	service.resetBrowser(scope, service.clock(), false)
	service.browsers[scope].InstanceID = instanceID
	if err := service.removeLifecycle(scope); err != nil {
		return BrowserStatus{}, err
	}
	return state.status("running"), nil
}
