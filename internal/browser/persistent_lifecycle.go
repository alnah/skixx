package browser

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"time"
)

// Default persistent browser lifecycle limits.
const (
	DefaultBrowserIdle = 15 * time.Minute
	DefaultSessionIdle = 15 * time.Minute
	DefaultSessionMax  = 2 * time.Hour
	DefaultPageIdle    = 30 * time.Minute
	DefaultMaxPages    = 8
)

// LifecycleOptions configures persistent browser reaping.
type LifecycleOptions struct {
	BrowserIdle time.Duration
	SessionIdle time.Duration
	SessionMax  time.Duration
	PageIdle    time.Duration
	MaxPages    int
}

func (options LifecycleOptions) withDefaults() LifecycleOptions {
	if options.BrowserIdle <= 0 {
		options.BrowserIdle = DefaultBrowserIdle
	}
	if options.SessionIdle <= 0 {
		options.SessionIdle = DefaultSessionIdle
	}
	if options.SessionMax <= 0 {
		options.SessionMax = DefaultSessionMax
	}
	if options.PageIdle <= 0 {
		options.PageIdle = DefaultPageIdle
	}
	if options.MaxPages <= 0 {
		options.MaxPages = DefaultMaxPages
	}
	return options
}

// MaintenanceMode names the maintenance contract a report belongs to.
type MaintenanceMode string

// Maintenance modes: prune never kills a process, reap kills verified stale
// owned processes.
const (
	MaintenanceModePrune MaintenanceMode = "prune"
	MaintenanceModeReap  MaintenanceMode = "reap"
)

// ReapReport records one maintenance pass: its contract in Mode, the resource
// counters it changed or skipped, and one decision per resource.
type ReapReport struct {
	Mode              MaintenanceMode
	ClosedPages       int
	ClosedSessions    int
	ClosedBrowsers    int
	RemovedStates     int
	RemovedLifecycles int
	RemovedProxies    int
	RemovedNetworks   int
	KilledProcesses   int
	Skipped           int
	Failed            int
	Decisions         []ReapDecision
}

// WithMode returns a copy of report stamped with mode. Counters and decisions
// are unchanged, so a consumer can tell prune and reap reports apart without
// inspecting decisions.
func (report ReapReport) WithMode(mode MaintenanceMode) ReapReport {
	report.Mode = mode
	return report
}

// PruneOnly returns the report restricted to prune work: it clears
// KilledProcesses and drops process decisions, because prune removes orphan
// state, lifecycle files, proxies, and networks but never kills a browser
// process. Other counters and decisions stay as recorded.
func (report ReapReport) PruneOnly() ReapReport {
	report.KilledProcesses = 0
	decisions := make([]ReapDecision, 0, len(report.Decisions))
	for _, decision := range report.Decisions {
		if isProcessDecision(decision) {
			continue
		}
		decisions = append(decisions, decision)
	}
	report.Decisions = decisions
	return report
}

// isProcessDecision reports whether decision is owned by reap: process kills,
// container stops, and process skips or failures. State, lifecycle, proxy,
// network, and page decisions stay in the prune report.
func isProcessDecision(decision ReapDecision) bool {
	switch decision.Action {
	case "kill_process", "stop_container":
		return true
	case "skip", "fail":
		return decision.Reason == "cdp_unavailable" ||
			decision.Reason == "identity_mismatch" ||
			decision.Reason == "terminate_failed"
	}
	return false
}

// Add merges other's counters and decisions into report. Mode is left
// untouched, so the caller stamps it with WithMode.
func (report *ReapReport) Add(other ReapReport) {
	report.ClosedPages += other.ClosedPages
	report.ClosedSessions += other.ClosedSessions
	report.ClosedBrowsers += other.ClosedBrowsers
	report.RemovedStates += other.RemovedStates
	report.RemovedLifecycles += other.RemovedLifecycles
	report.RemovedProxies += other.RemovedProxies
	report.RemovedNetworks += other.RemovedNetworks
	report.KilledProcesses += other.KilledProcesses
	report.Skipped += other.Skipped
	report.Failed += other.Failed
	report.Decisions = append(report.Decisions, other.Decisions...)
}

type cachedBrowserConnection struct {
	DebugURL   string
	Connection BrowserConnection
}

type persistentSessionKey struct {
	Scope       string
	ProfileName string
	SessionName string
}

func newPersistentSessionKey(scope string, profileName string, sessionName string) persistentSessionKey {
	return persistentSessionKey{
		Scope:       scope,
		ProfileName: profileName,
		SessionName: sessionName,
	}
}

type browserRecord struct {
	Scope      string
	InstanceID string
	Owned      bool
	CreatedAt  time.Time
	LastUsed   time.Time
	Sessions   map[persistentSessionKey]*sessionRecord
}

type sessionRecord struct {
	CreatedAt time.Time
	LastUsed  time.Time
	Pages     map[string]*pageRecord
}

type pageRecord struct {
	URL       string
	CreatedAt time.Time
	LastUsed  time.Time
}

// ActiveBrowsers returns the number of tracked browser scopes.
func (service *PersistentService) ActiveBrowsers() int {
	return len(service.browsers)
}

func (service *PersistentService) ensureBrowser(scope string, now time.Time, owned bool) *browserRecord {
	record := service.browsers[scope]
	if record != nil {
		record.Owned = owned
		return record
	}
	record = &browserRecord{
		Scope:     scope,
		Owned:     owned,
		CreatedAt: now,
		LastUsed:  now,
		Sessions:  make(map[persistentSessionKey]*sessionRecord),
	}
	service.browsers[scope] = record
	return record
}

func (service *PersistentService) touchBrowser(scope string, now time.Time, owned bool) {
	record := service.ensureBrowser(scope, now, owned)
	record.LastUsed = now
}

func (service *PersistentService) resetBrowser(scope string, now time.Time, owned bool) {
	service.browsers[scope] = &browserRecord{
		Scope:     scope,
		Owned:     owned,
		CreatedAt: now,
		LastUsed:  now,
		Sessions:  make(map[persistentSessionKey]*sessionRecord),
	}
	delete(service.diagnostics, scope)
}

func (service *PersistentService) deleteBrowser(scope string) {
	delete(service.browsers, scope)
	delete(service.diagnostics, scope)
}

func (service *PersistentService) setScopeDiagnostics(scope string, tail *processOutputTail) {
	if service.diagnostics == nil {
		service.diagnostics = make(map[string]*processOutputTail)
	}
	service.diagnostics[scope] = tail
}

func (service *PersistentService) scopeDiagnosticsOutput(scope string) string {
	return service.diagnostics[scope].String()
}

func (service *PersistentService) attachScopeDiagnostics(scope string, connection BrowserConnection) {
	tail := service.diagnostics[scope]
	if tail == nil {
		return
	}
	attachConnectionDiagnostics(connection, tail)
}

func attachConnectionDiagnostics(connection BrowserConnection, tail *processOutputTail) {
	if tail == nil {
		return
	}
	if target, ok := connection.(interface{ setProcessDiagnostics(*processOutputTail) }); ok {
		target.setProcessDiagnostics(tail)
	}
}

func (service *PersistentService) ensureSession(
	record *browserRecord,
	key persistentSessionKey,
	now time.Time,
) *sessionRecord {
	session := record.Sessions[key]
	if session != nil {
		return session
	}
	session = &sessionRecord{
		CreatedAt: now,
		LastUsed:  now,
		Pages:     make(map[string]*pageRecord),
	}
	record.Sessions[key] = session
	return session
}

func (service *PersistentService) syncSessionPages(
	ctx context.Context,
	scope string,
	connection BrowserConnection,
	key persistentSessionKey,
	now time.Time,
) (*sessionRecord, bool, error) {
	record := service.browsers[scope]
	if record == nil {
		return nil, false, nil
	}
	pages, err := service.listPagesForOperation(ctx, scope, connection, sessionRequest(key))
	if err != nil {
		return nil, false, err
	}
	pages = navigablePages(pages)
	if len(pages) == 0 {
		delete(record.Sessions, key)
		return nil, false, nil
	}
	session := service.ensureSession(record, key, now)
	seen := make(map[string]bool, len(pages))
	for _, page := range pages {
		seen[page.ID] = true
		entry := session.Pages[page.ID]
		if entry == nil {
			entry = &pageRecord{
				URL:       page.URL,
				CreatedAt: now,
				LastUsed:  now,
			}
			session.Pages[page.ID] = entry
			continue
		}
		entry.URL = page.URL
	}
	for pageID := range session.Pages {
		if !seen[pageID] {
			delete(session.Pages, pageID)
		}
	}
	return session, true, nil
}

func (service *PersistentService) recordPage(
	scope string,
	key persistentSessionKey,
	page PageInfo,
	now time.Time,
) {
	record := service.browsers[scope]
	if record == nil {
		return
	}
	session := service.ensureSession(record, key, now)
	entry := session.Pages[page.ID]
	if entry == nil {
		session.Pages[page.ID] = &pageRecord{
			URL:       page.URL,
			CreatedAt: now,
			LastUsed:  now,
		}
	} else {
		entry.URL = page.URL
		entry.LastUsed = now
	}
	session.LastUsed = now
	record.LastUsed = now
}

func (service *PersistentService) touchSession(scope string, key persistentSessionKey, now time.Time) {
	record := service.browsers[scope]
	if record == nil {
		return
	}
	session := service.ensureSession(record, key, now)
	session.LastUsed = now
	record.LastUsed = now
}

func (service *PersistentService) touchRequestPage(
	state persistentBrowserState,
	profileName string,
	sessionName string,
	pageID string,
) {
	service.touchPage(
		state.Scope,
		newPersistentSessionKey(state.Scope, profileName, sessionName),
		pageID,
		service.clock(),
	)
}

func (service *PersistentService) touchPage(
	scope string,
	key persistentSessionKey,
	pageID string,
	now time.Time,
) {
	service.touchSession(scope, key, now)
	record := service.browsers[scope]
	if record == nil {
		return
	}
	session := record.Sessions[key]
	if session == nil {
		return
	}
	page := session.Pages[pageID]
	if page != nil {
		page.LastUsed = now
	}
}

func (service *PersistentService) removePage(scope string, key persistentSessionKey, pageID string) {
	record := service.browsers[scope]
	if record == nil {
		return
	}
	session := record.Sessions[key]
	if session == nil {
		return
	}
	delete(session.Pages, pageID)
	if len(session.Pages) == 0 {
		delete(record.Sessions, key)
	}
}

// checkPageLimit reports ErrPageLimit when session already tracks the maximum
// number of navigable pages. Only navigable pages are tracked, so internal
// targets never consume the budget. A refused open closes no existing page, so
// the session stays untouched.
func (service *PersistentService) checkPageLimit(session *sessionRecord) error {
	limit := service.lifecycle.MaxPages
	if session == nil || len(session.Pages) < limit {
		return nil
	}
	return fmt.Errorf("%w: limit %d pages", ErrPageLimit, limit)
}

func (service *PersistentService) closePage(
	ctx context.Context,
	connection BrowserConnection,
	key persistentSessionKey,
	pageID string,
) error {
	pageConn, err := requirePageConnection(connection, service.engine)
	if err != nil {
		return err
	}
	if err := pageConn.ClosePage(ctx, PageSelection{
		ProfileName: key.ProfileName,
		SessionName: key.SessionName,
		PageID:      pageID,
	}); err != nil {
		return err
	}
	service.removePage(key.Scope, key, pageID)
	return nil
}

func (service *PersistentService) cachedConnection(scope string) (cachedBrowserConnection, bool) {
	connection, ok := service.connections[scope]
	return connection, ok
}

func (service *PersistentService) cacheConnection(
	scope string,
	debugURL string,
	connection BrowserConnection,
) {
	service.connections[scope] = cachedBrowserConnection{
		DebugURL:   debugURL,
		Connection: connection,
	}
}

func (service *PersistentService) connectAndCache(
	ctx context.Context,
	scope string,
	debugURL string,
) (BrowserConnection, error) {
	connection, err := service.connector.ConnectBrowser(ctx, debugURL)
	if err != nil {
		return nil, err
	}
	service.attachScopeDiagnostics(scope, connection)
	service.cacheConnection(scope, debugURL, connection)
	return connection, nil
}

func (service *PersistentService) connectionFor(
	ctx context.Context,
	scope string,
	debugURL string,
) (BrowserConnection, error) {
	if cached, ok := service.connections[scope]; ok && cached.DebugURL == debugURL {
		return cached.Connection, nil
	}
	return service.connectAndCache(ctx, scope, debugURL)
}

func (service *PersistentService) configureConnectionDownloads(
	connection BrowserConnection,
	dataDir string,
) {
	if service.isolation != IsolationContainer || dataDir == "" {
		return
	}
	if setter, ok := connection.(interface{ SetDownloadDir(string, string) }); ok {
		setter.SetDownloadDir(filepath.Join(filepath.Dir(dataDir), "downloads"), "/home/skixx/downloads")
	}
}

func (service *PersistentService) invalidateConnection(scope string) {
	delete(service.connections, scope)
}

func disconnectConnection(ctx context.Context, connection BrowserConnection) error {
	return connection.Disconnect(ctx)
}

func sortedPageIDs(pages map[string]*pageRecord) []string {
	ids := make([]string, 0, len(pages))
	for id := range pages {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		left, right := pages[ids[i]], pages[ids[j]]
		if !left.LastUsed.Equal(right.LastUsed) {
			return left.LastUsed.Before(right.LastUsed)
		}
		if !left.CreatedAt.Equal(right.CreatedAt) {
			return left.CreatedAt.Before(right.CreatedAt)
		}
		return ids[i] < ids[j]
	})
	return ids
}
