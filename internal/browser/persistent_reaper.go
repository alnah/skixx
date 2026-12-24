package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"time"
)

// Reap closes expired pages, sessions, and browsers.
func (service *PersistentService) Reap(ctx context.Context, now time.Time) (ReapReport, error) {
	var report ReapReport
	var errs []error

	for _, scope := range []string{"local", "global"} {
		if err := service.restoreStateScope(ctx, scope); err != nil {
			errs = append(errs, fmt.Errorf("restore browser %s: %w", scope, err))
		}
	}
	for _, scope := range sortedBrowserScopes(service.browsers) {
		scopeReport, err := service.reapScope(ctx, scope, now)
		report.Add(scopeReport)
		if err != nil {
			errs = append(errs, err)
		}
		if persistErr := service.persistLifecycle(scope); persistErr != nil {
			errs = append(errs, persistErr)
		}
	}
	if len(service.browsers) == 0 {
		errs = append(errs, service.closeLauncher(ctx))
	}
	return report, errors.Join(errs...)
}

func (service *PersistentService) restoreStateScope(ctx context.Context, scope string) error {
	if _, ok := service.browsers[scope]; ok {
		return nil
	}
	lifecycle, err := service.loadLifecycle(scope)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	state, err := service.loadState(scope)
	if errors.Is(err, os.ErrNotExist) {
		return service.removeLifecycle(scope)
	}
	if err != nil {
		return err
	}
	state.Scope = scope
	if state.InstanceID != lifecycle.InstanceID {
		return nil
	}
	connection, err := service.connectionFor(ctx, scope, state.DebugURL)
	if err != nil {
		return nil //nolint:nilerr // A missing CDP connection is handled by the maintenance command.
	}
	if err := service.ensureInstanceState(&state); err != nil {
		return err
	}
	return service.restoreLifecycle(ctx, state, connection)
}

func (service *PersistentService) reapScope(
	ctx context.Context,
	scope string,
	now time.Time,
) (ReapReport, error) {
	var report ReapReport
	record := service.browsers[scope]
	if record == nil {
		return report, nil
	}
	connection, ok := service.cachedConnection(scope)
	if !ok {
		return report, nil
	}
	state, err := service.loadState(scope)
	if err != nil || state.DebugURL != connection.DebugURL {
		service.invalidateConnection(scope)
		return report, nil //nolint:nilerr // Missing state invalidates the cache.
	}

	sessionReport, failed, sessionErr := service.reapSessions(ctx, connection.Connection, record, now)
	report.ClosedPages += sessionReport.ClosedPages
	report.ClosedSessions += sessionReport.ClosedSessions
	report.Decisions = append(report.Decisions, sessionReport.Decisions...)
	if failed {
		return report, sessionErr
	}
	if record.LastUsed.IsZero() || now.Sub(record.LastUsed) < service.lifecycle.BrowserIdle {
		return report, sessionErr
	}

	closed, closeErr := service.closeAllSessions(ctx, connection.Connection, record)
	report.ClosedPages += closed
	if closeErr != nil {
		return report, errors.Join(sessionErr, closeErr)
	}
	if state.Owned {
		if closeErr := service.closeIdleBrowser(ctx, state, connection.Connection); closeErr != nil {
			return report, errors.Join(sessionErr, closeErr)
		}
		report.Decisions = append(report.Decisions, ReapDecision{
			Action:      "close_browser",
			Reason:      "browser_idle",
			Scope:       scope,
			ContainerID: state.ContainerID,
			PID:         state.BrowserPID,
			Owned:       true,
		})
	} else if disconnectErr := disconnectConnection(ctx, connection.Connection); disconnectErr != nil {
		return report, errors.Join(sessionErr, disconnectErr)
	}
	if !state.Owned {
		report.Decisions = append(report.Decisions, ReapDecision{
			Action: "disconnect_browser",
			Reason: "browser_idle",
			Scope:  scope,
		})
		_ = service.removeLifecycle(scope)
	}
	service.invalidateConnection(scope)
	service.deleteBrowser(scope)
	report.ClosedBrowsers++
	return report, sessionErr
}

func (service *PersistentService) closeIdleBrowser(
	ctx context.Context,
	state persistentBrowserState,
	connection BrowserConnection,
) error {
	scope := state.Scope
	if isContainerState(state) {
		if disconnectErr := disconnectConnection(ctx, connection); disconnectErr != nil {
			return disconnectErr
		}
		if closeErr := service.stopContainerBrowser(ctx, state); closeErr != nil {
			return closeErr
		}
	} else if closeErr := connection.Close(ctx); closeErr != nil {
		return closeErr
	}
	if removeErr := service.removeState(scope); removeErr != nil {
		return removeErr
	}
	return service.removeLifecycle(scope)
}

func (service *PersistentService) reapSessions(
	ctx context.Context,
	connection BrowserConnection,
	record *browserRecord,
	now time.Time,
) (ReapReport, bool, error) {
	var report ReapReport
	var errs []error
	failed := false

	for _, key := range sortedSessionKeys(record.Sessions) {
		session, found, syncErr := service.syncSessionPages(ctx, record.Scope, connection, key, now)
		if syncErr != nil {
			errs = append(errs, syncErr)
			failed = true
			continue
		}
		if !found {
			continue
		}

		pageReport, pageErr := service.reapIdlePages(ctx, connection, key, session, now)
		report.ClosedPages += pageReport.ClosedPages
		report.Decisions = append(report.Decisions, pageReport.Decisions...)
		if pageErr != nil {
			errs = append(errs, pageErr)
			failed = true
		}
		if now.Sub(session.LastUsed) < service.lifecycle.SessionIdle &&
			now.Sub(session.CreatedAt) < service.lifecycle.SessionMax {
			continue
		}

		closed, closeErr := service.closeSession(ctx, connection, key, session)
		report.ClosedPages += closed
		reason := "session_idle"
		if now.Sub(session.CreatedAt) >= service.lifecycle.SessionMax {
			reason = "session_max_age"
		}
		report.Decisions = append(report.Decisions, ReapDecision{
			Action:      "close_session",
			Reason:      reason,
			Scope:       key.Scope,
			ProfileName: key.ProfileName,
			SessionName: key.SessionName,
			Age:         now.Sub(session.LastUsed),
		})
		if closeErr != nil {
			errs = append(errs, closeErr)
			failed = true
			continue
		}
		delete(record.Sessions, key)
		report.ClosedSessions++
	}
	return report, failed, errors.Join(errs...)
}

func (service *PersistentService) reapIdlePages(
	ctx context.Context,
	connection BrowserConnection,
	key persistentSessionKey,
	session *sessionRecord,
	now time.Time,
) (ReapReport, error) {
	var report ReapReport
	var errs []error
	for _, pageID := range sortedPageIDs(session.Pages) {
		page := session.Pages[pageID]
		if page == nil || now.Sub(page.LastUsed) < service.lifecycle.PageIdle {
			continue
		}
		if closeErr := service.closePage(ctx, connection, key, pageID); closeErr != nil {
			errs = append(errs, closeErr)
			continue
		}
		report.ClosedPages++
		report.Decisions = append(report.Decisions, ReapDecision{
			Action:      "close_page",
			Reason:      "page_idle",
			Scope:       key.Scope,
			ProfileName: key.ProfileName,
			SessionName: key.SessionName,
			PageID:      pageID,
			Age:         now.Sub(page.LastUsed),
		})
	}
	return report, errors.Join(errs...)
}

func (service *PersistentService) closeSession(
	ctx context.Context,
	connection BrowserConnection,
	key persistentSessionKey,
	session *sessionRecord,
) (int, error) {
	closed := 0
	var errs []error
	for _, pageID := range sortedPageIDs(session.Pages) {
		if err := service.closePage(ctx, connection, key, pageID); err != nil {
			errs = append(errs, err)
			continue
		}
		closed++
	}
	return closed, errors.Join(errs...)
}

func (service *PersistentService) closeAllSessions(
	ctx context.Context,
	connection BrowserConnection,
	record *browserRecord,
) (int, error) {
	closed := 0
	var errs []error
	for _, key := range sortedSessionKeys(record.Sessions) {
		session := record.Sessions[key]
		count, err := service.closeSession(ctx, connection, key, session)
		closed += count
		if err != nil {
			errs = append(errs, err)
			continue
		}
		delete(record.Sessions, key)
	}
	return closed, errors.Join(errs...)
}

func sortedBrowserScopes(records map[string]*browserRecord) []string {
	scopes := make([]string, 0, len(records))
	for scope := range records {
		scopes = append(scopes, scope)
	}
	sort.Strings(scopes)
	return scopes
}

func sortedSessionKeys(records map[persistentSessionKey]*sessionRecord) []persistentSessionKey {
	keys := make([]persistentSessionKey, 0, len(records))
	for key := range records {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].ProfileName != keys[j].ProfileName {
			return keys[i].ProfileName < keys[j].ProfileName
		}
		return keys[i].SessionName < keys[j].SessionName
	})
	return keys
}
