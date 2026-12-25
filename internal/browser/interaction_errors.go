package browser

import (
	"context"
	"fmt"
)

// Expected element states named by interaction failures.
const (
	stateInteractable = "interactable"
	stateWritable     = "writable"
)

// newSelectorNotFoundError reports a selector that never matched within the
// bounded action lookup. A canceled or expired caller context wins over the
// sentinel so caller cancellation stays visible.
func newSelectorNotFoundError(ctx context.Context, selector string, expected string, cause error) error {
	return newInteractionError(ctx, ErrSelectorNotFound, selector, expected, cause)
}

// newElementNotInteractiveError reports a matched selector whose action failed.
// A canceled or expired caller context wins over the sentinel so caller
// cancellation stays visible.
func newElementNotInteractiveError(ctx context.Context, selector string, expected string, cause error) error {
	return newInteractionError(ctx, ErrElementNotInteractive, selector, expected, cause)
}

// newAccessibilityTargetError reports an accessibility id that resolved to no
// element. A canceled or expired caller context wins over the sentinel so
// caller cancellation stays visible.
func newAccessibilityTargetError(ctx context.Context, id string, expected string, cause error) error {
	return newAccessibilityInteractionError(ctx, ErrSelectorNotFound, id, expected, cause)
}

// newAccessibilityActionError reports a resolved accessibility element whose
// action failed. A canceled or expired caller context wins over the sentinel so
// caller cancellation stays visible.
func newAccessibilityActionError(ctx context.Context, id string, expected string, cause error) error {
	return newAccessibilityInteractionError(ctx, ErrElementNotInteractive, id, expected, cause)
}

func newAccessibilityInteractionError(
	ctx context.Context,
	sentinel error,
	id string,
	expected string,
	cause error,
) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("accessibility id %q: expected %s state: %w", id, expected, ctxErr)
	}
	return fmt.Errorf("accessibility id %q: expected %s state: %w: %w", id, expected, sentinel, cause)
}

func newInteractionError(ctx context.Context, sentinel error, selector string, expected string, cause error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("selector %q: expected %s state: %w", selector, expected, ctxErr)
	}
	return fmt.Errorf("selector %q: expected %s state: %w: %w", selector, expected, sentinel, cause)
}
