package supervisor

import "sync/atomic"

// SessionMetricsSnapshot is the JSON shape of daemon session counters.
type SessionMetricsSnapshot struct {
	SessionsStarted uint64 `json:"sessions_started"`
	SessionsStopped uint64 `json:"sessions_stopped"`
	PagesOpened     uint64 `json:"pages_opened"`
	PagesClosed     uint64 `json:"pages_closed"`
	// Reaps counts successful non-dry manual browser.prune and browser.reap commands.
	Reaps  uint64 `json:"reaps"`
	Errors uint64 `json:"errors"`
}

// SessionMetrics holds process-local daemon counters. They reset on restart.
type SessionMetrics struct {
	sessionsStarted atomic.Uint64
	sessionsStopped atomic.Uint64
	pagesOpened     atomic.Uint64
	pagesClosed     atomic.Uint64
	reaps           atomic.Uint64
	errors          atomic.Uint64
}

// recordReap counts one successful non-dry manual maintenance command.
func (metrics *SessionMetrics) recordReap(dryRun bool) {
	if !dryRun {
		metrics.reaps.Add(1)
	}
}

// Snapshot returns a consistent-enough point-in-time copy for status output.
func (metrics *SessionMetrics) Snapshot() SessionMetricsSnapshot {
	return SessionMetricsSnapshot{
		SessionsStarted: metrics.sessionsStarted.Load(),
		SessionsStopped: metrics.sessionsStopped.Load(),
		PagesOpened:     metrics.pagesOpened.Load(),
		PagesClosed:     metrics.pagesClosed.Load(),
		Reaps:           metrics.reaps.Load(),
		Errors:          metrics.errors.Load(),
	}
}
