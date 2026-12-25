package browser

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// pageContextRehydrator drops cached page handles so the next lookup rebuilds
// them from the live browser. The contract is local: browser targets stay open,
// and a rehydration error leaves the connection usable for the retry. A
// connection that caches no handle does not implement it and is simply retried.
type pageContextRehydrator interface {
	RehydratePageContexts(context.Context) error
}

// listPagesForOperation lists pages under the caller context. A first listing
// failure drops cached page handles and retries once, so a stale internal page
// context or a closed transport is not surfaced. A canceled caller context is
// returned untouched: it is neither retried nor relabeled as unavailable state.
// A stale failure that survives the retry invalidates the cached connection and
// is named ErrBrowserStateUnavailable with its cause wrapped; any other failure
// is returned unchanged.
func (service *PersistentService) listPagesForOperation(
	ctx context.Context,
	scope string,
	connection BrowserConnection,
	request SessionRequest,
) ([]PageInfo, error) {
	pageConn, err := requirePageConnection(connection, service.engine)
	if err != nil {
		return nil, err
	}
	pages, err := pageConn.ListPages(ctx, request)
	if err == nil {
		return pages, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	service.rehydratePageContexts(ctx, connection)
	pages, err = pageConn.ListPages(ctx, request)
	if err == nil {
		return pages, nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if !isStalePageContextError(err) {
		return nil, err
	}
	// The cached connection could not recover, so the next operation reconnects
	// instead of reusing a dead transport.
	service.invalidateConnection(scope)
	return nil, fmt.Errorf("%w: %w", ErrBrowserStateUnavailable, err)
}

// rehydratePageContexts drops cached page handles before one retry. The caller
// context stays the operation context, never a background one. A rehydration
// error is logged and ignored so the retry decides the operation outcome.
func (service *PersistentService) rehydratePageContexts(ctx context.Context, connection BrowserConnection) {
	rehydrator, ok := connection.(pageContextRehydrator)
	if !ok {
		return
	}
	if err := rehydrator.RehydratePageContexts(ctx); err != nil {
		service.logger.Debug("browser page context rehydration failed", "error", err)
	}
}

// isStalePageContextError reports whether err describes a canceled internal
// context or a closed transport. Caller cancellation is filtered out before
// this check, so a returned error here names recoverable connection state, not
// a user cancellation.
func isStalePageContextError(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "connection closed") ||
		strings.Contains(message, "websocket closed")
}
