package browser

import (
	"context"
	"errors"
	"strings"
)

// Discard removes worker from the pool, drops sessions pinned to it, closes it,
// and frees its slot so the next acquire can launch a replacement.
func (pool *Pool) Discard(worker Worker) {
	if pool == nil || worker == nil {
		return
	}
	if pool.removeWorker(worker) {
		_ = worker.Close()
	}
}

func (pool *Pool) removeWorker(worker Worker) bool {
	pool.mu.Lock()
	defer pool.mu.Unlock()
	removedFromWorkers := false
	for index, candidate := range pool.workers {
		if candidate == worker {
			pool.workers = append(pool.workers[:index], pool.workers[index+1:]...)
			removedFromWorkers = true
			break
		}
	}
	removedFromAvailable := false
	for index, candidate := range pool.available {
		if candidate == worker {
			pool.available = append(pool.available[:index], pool.available[index+1:]...)
			removedFromAvailable = true
			break
		}
	}
	for key, session := range pool.sessions {
		if session.worker == worker {
			delete(pool.sessions, key)
		}
	}
	if !removedFromWorkers && !removedFromAvailable {
		return false
	}
	if removedFromWorkers && pool.created > 0 {
		pool.created--
	}
	pool.notifyWaitersLocked()
	return true
}

// isFatalWorkerError reports whether err means the browser worker or its CDP
// transport is dead and must not be reused. Business failures and caller
// cancellation keep the worker.
func isFatalWorkerError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	for _, sentinel := range []error{
		ErrPolicyDenied,
		ErrApprovalRequired,
		ErrCapabilityUnsupported,
		ErrSelectorNotFound,
		ErrElementNotInteractive,
		ErrDownloadTimeout,
		ErrPageNotFound,
		ErrPageLimit,
		ErrEngineUnknown,
		ErrEngineNotInstalled,
		ErrEngineProfileMismatch,
	} {
		if errors.Is(err, sentinel) {
			return false
		}
	}
	if errors.Is(err, ErrEngineUnavailable) {
		return true
	}
	lower := strings.ToLower(err.Error())
	for _, fragment := range []string{
		"read cdp message",
		"cdp client closed",
		"eof",
		"broken pipe",
		"connection reset",
		"connection refused",
		"websocket closed",
	} {
		if strings.Contains(lower, fragment) {
			return true
		}
	}
	return false
}
