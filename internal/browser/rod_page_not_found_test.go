package browser

import (
	"errors"
	"strings"
	"testing"
)

// TestPageNotFoundErrorReportsErrPageNotFound pins the core selection
// contract: a missing page id returns ErrPageNotFound and the error names both
// the requested id and the fallback page when known.
func TestPageNotFoundErrorReportsErrPageNotFound(t *testing.T) {
	err := pageNotFoundError("page-gone", "page-2")
	if !errors.Is(err, ErrPageNotFound) {
		t.Fatalf("pageNotFoundError(missing) error = %v, want ErrPageNotFound", err)
	}
	for _, want := range []string{"page-gone", "page-2"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("pageNotFoundError(missing) error = %q, want %q named", err, want)
		}
	}
}

// TestPageNotFoundErrorWithoutFallback pins the empty fallback contract.
func TestPageNotFoundErrorWithoutFallback(t *testing.T) {
	err := pageNotFoundError("page-gone", "")
	if !errors.Is(err, ErrPageNotFound) {
		t.Fatalf("pageNotFoundError(no fallback) error = %v, want ErrPageNotFound", err)
	}
	if !strings.Contains(err.Error(), "page-gone") || strings.Contains(err.Error(), "fallback") {
		t.Fatalf("pageNotFoundError(no fallback) error = %q, want only id named", err)
	}
}

// TestActiveMoliPageIDHandlesStaleActiveIndex pins the stale active index
// contract: an out-of-range active index returns an empty id instead of
// panicking or naming an unrelated page.
func TestActiveMoliPageIDHandlesStaleActiveIndex(t *testing.T) {
	session := &moliSession{
		pages:  []string{"page-1"},
		active: 7,
	}
	if got := activeMoliPageID(session); got != "" {
		t.Fatalf("activeMoliPageID(stale) = %q, want empty", got)
	}
	if got := activeMoliPageID(&moliSession{active: -1}); got != "" {
		t.Fatalf("activeMoliPageID(empty) = %q, want empty", got)
	}
	session.active = 0
	if got := activeMoliPageID(session); got != "page-1" {
		t.Fatalf("activeMoliPageID(active) = %q, want page-1", got)
	}
}
