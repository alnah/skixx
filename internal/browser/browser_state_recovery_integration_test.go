//go:build browser

package browser

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestStaleAccessibilityIDAfterPageMutationReportsSelectorNotFound pins the
// stale accessibility id contract: an id that no longer resolves to an
// attached node is a selector failure, not an interaction failure. The error
// must name the id and fail before the caller deadline.
func TestStaleAccessibilityIDAfterPageMutationReportsSelectorNotFound(t *testing.T) {
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseMutation := func() {
		releaseOnce.Do(func() { close(release) })
	}
	t.Cleanup(releaseMutation)

	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mutate" {
			select {
			case <-release:
			case <-r.Context().Done():
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html>
<button id="pay">Pay now</button>
<script>
void fetch("/mutate").then(() => {
  document.getElementById("pay").remove();
  const marker = document.createElement("span");
  marker.id = "removed";
  document.body.append(marker);
});
</script>`))
	})
	pool := newBrowserPool(t)
	ctx := newBrowserTestContext(t, 30*time.Second)

	page, err := pool.OpenPage(ctx, OpenPageRequest{URL: server.URL + "/"})
	handleBrowserUnavailable(t, err)
	if err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	tree, err := pool.AccessibilityTree(ctx, AccessibilityRequest{PageID: page.ID})
	if err != nil {
		t.Fatalf("AccessibilityTree() error = %v", err)
	}
	button, found := findAccessibilityNode(tree, "button", "Pay now")
	if !found {
		t.Fatalf("accessibility tree = %#v, want button Pay now", tree.Nodes)
	}
	releaseMutation()
	if err := pool.Wait(ctx, WaitRequest{
		PageID:   page.ID,
		Selector: "#removed",
		State:    WaitAttached,
	}); err != nil {
		t.Fatalf("Wait(page mutation) error = %v", err)
	}

	clickCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	started := time.Now()
	err = pool.Click(clickCtx, InteractionRequest{PageID: page.ID, A11yID: button.ID})
	elapsed := time.Since(started)

	if !errors.Is(err, ErrSelectorNotFound) {
		t.Fatalf("Click(stale A11yID=%q) error = %v, want ErrSelectorNotFound", button.ID, err)
	}
	if errors.Is(err, ErrElementNotInteractive) {
		t.Fatalf("Click(stale A11yID=%q) error = %v, want no ErrElementNotInteractive", button.ID, err)
	}
	if !strings.Contains(err.Error(), button.ID) {
		t.Fatalf("Click(stale A11yID) error = %q, want it to name id %q", err, button.ID)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("Click(stale A11yID) took %s, want a fast selector failure", elapsed)
	}
}

// TestPersistentListPagesRecoversDesynchronizedActivePage pins the persistent
// listing contract against a real browser: a state file pointing at a dead
// page id still yields exactly one active live page, and the repaired id is
// saved.
func TestPersistentListPagesRecoversDesynchronizedActivePage(t *testing.T) {
	server := newBrowserTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><h1>` + r.URL.Path + `</h1>`))
	})
	stateDirs := newBrowserStateDirs(t)
	stateless := newBrowserPool(t)
	service := newRealPersistentService(t, stateDirs, InteractiveRequestPolicy(), stateless)
	ctx := newBrowserTestContext(t, 90*time.Second)

	if _, err := service.Start(ctx, StartRequest{Scope: "local", Profile: "research"}); err != nil {
		handleBrowserUnavailable(t, err)
		t.Fatalf("Start(real persistent browser) error = %v", err)
	}
	first, err := service.OpenPage(ctx, OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         server.URL + "/one",
	})
	if err != nil {
		t.Fatalf("OpenPage(first) error = %v", err)
	}
	second, err := service.OpenPage(ctx, OpenPageRequest{
		ProfileName: "research",
		SessionName: "live",
		URL:         server.URL + "/two",
	})
	if err != nil {
		t.Fatalf("OpenPage(second) error = %v", err)
	}
	if first.ID == second.ID {
		t.Fatalf("OpenPage page ids = %q/%q, want distinct pages", first.ID, second.ID)
	}

	stored := readTestState(t, stateDirs.Local)
	stored["active_page_id"] = "page-gone"
	writeTestState(t, stateDirs.Local, stored)

	pages, err := service.ListPages(ctx, SessionRequest{ProfileName: "research", SessionName: "live"})
	if err != nil {
		t.Fatalf("ListPages(desynchronized state) error = %v", err)
	}
	assertActivePage(t, pages, second.ID)

	stored = readTestState(t, stateDirs.Local)
	if stored["active_page_id"] != second.ID {
		t.Fatalf("stored active page id = %#v, want %q", stored["active_page_id"], second.ID)
	}
}
