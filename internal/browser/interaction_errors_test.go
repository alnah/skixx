package browser

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// TestSelectorNotFoundErrorNamesSelectorAndExpectedState pins the contract of
// a failed selector lookup or state wait: the error carries ErrSelectorNotFound,
// the selector, the expected state, and the original cause.
func TestSelectorNotFoundErrorNamesSelectorAndExpectedState(t *testing.T) {
	tests := []struct {
		name     string
		selector string
		expected string
		cause    error
	}{
		{
			name:     "click lookup",
			selector: "#accept",
			expected: "interactable",
			cause:    errors.New("element not found"),
		},
		{
			name:     "input lookup",
			selector: "textarea[name=body]",
			expected: "writable",
			cause:    errors.New("element not found"),
		},
		{
			name:     "wait attached",
			selector: ".ready",
			expected: "attached",
			cause:    errors.New("element not found"),
		},
		{
			name:     "wait visible",
			selector: ".ready",
			expected: "visible",
			cause:    errors.New("element not found"),
		},
		{
			name:     "lookup timed out before the caller deadline",
			selector: "#late",
			expected: "visible",
			cause:    context.DeadlineExceeded,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := newSelectorNotFoundError(context.Background(), tt.selector, tt.expected, tt.cause)
			if !errors.Is(err, ErrSelectorNotFound) {
				t.Fatalf("error = %v, want ErrSelectorNotFound", err)
			}
			if !errors.Is(err, tt.cause) {
				t.Fatalf("error = %v, want cause %v preserved", err, tt.cause)
			}
			if !strings.Contains(err.Error(), tt.selector) {
				t.Fatalf("error = %q, want selector %q named", err, tt.selector)
			}
			if !strings.Contains(err.Error(), tt.expected) {
				t.Fatalf("error = %q, want expected state %q named", err, tt.expected)
			}
		})
	}
}

// TestElementNotInteractiveErrorNamesSelectorAndExpectedState pins the contract
// of an element action failure: the error carries ErrElementNotInteractive, the
// selector, the expected state, and the original cause.
func TestElementNotInteractiveErrorNamesSelectorAndExpectedState(t *testing.T) {
	tests := []struct {
		name     string
		selector string
		expected string
		cause    error
	}{
		{
			name:     "click blocked element",
			selector: "#covered",
			expected: "interactable",
			cause:    errors.New("element not interactable"),
		},
		{
			name:     "input blocked element",
			selector: "#locked",
			expected: "writable",
			cause:    errors.New("element not interactable"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := newElementNotInteractiveError(context.Background(), tt.selector, tt.expected, tt.cause)
			if !errors.Is(err, ErrElementNotInteractive) {
				t.Fatalf("error = %v, want ErrElementNotInteractive", err)
			}
			if !errors.Is(err, tt.cause) {
				t.Fatalf("error = %v, want cause %v preserved", err, tt.cause)
			}
			if !strings.Contains(err.Error(), tt.selector) {
				t.Fatalf("error = %q, want selector %q named", err, tt.selector)
			}
			if !strings.Contains(err.Error(), tt.expected) {
				t.Fatalf("error = %q, want expected state %q named", err, tt.expected)
			}
		})
	}
}

// TestInteractionErrorsPreserveCallerCancellation requires a canceled or
// expired caller context to win over any interaction classification.
func TestInteractionErrorsPreserveCallerCancellation(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Minute))
	defer cancelExpired()

	tests := []struct {
		name string
		ctx  context.Context
		want error
	}{
		{name: "canceled", ctx: canceled, want: context.Canceled},
		{name: "expired", ctx: expired, want: context.DeadlineExceeded},
	}
	builders := []struct {
		name  string
		build func(context.Context, string, string, error) error
	}{
		{name: "selector not found", build: newSelectorNotFoundError},
		{name: "element not interactive", build: newElementNotInteractiveError},
	}

	for _, tt := range tests {
		for _, builder := range builders {
			t.Run(tt.name+"/"+builder.name, func(t *testing.T) {
				err := builder.build(tt.ctx, "#target", "interactable", errors.New("element not found"))
				if !errors.Is(err, tt.want) {
					t.Fatalf("error = %v, want %v preserved", err, tt.want)
				}
				if errors.Is(err, ErrSelectorNotFound) {
					t.Fatalf("error = %v, want no ErrSelectorNotFound on caller cancellation", err)
				}
				if errors.Is(err, ErrElementNotInteractive) {
					t.Fatalf("error = %v, want no ErrElementNotInteractive on caller cancellation", err)
				}
			})
		}
	}
}
