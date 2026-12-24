//nolint:lll // Test fixtures keep protocol tables explicit.
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLifecycleRestoresPageTimestampsAfterServiceRestart(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	browser := newLifecycleBrowser()
	options := lifecycleTestOptions()
	options.PageIdle = 30 * time.Minute
	options.SessionIdle = 24 * time.Hour
	options.BrowserIdle = 24 * time.Hour
	service, dirs, connector := newLifecycleService(t, clock, options, browser, true)

	if _, err := service.OpenPage(ctx, OpenPageRequest{URL: "https://example.test/persisted"}); err != nil {
		t.Fatalf("OpenPage() error = %v, want nil", err)
	}
	lifecyclePath := filepath.Join(dirs.Local, "lifecycle.json")
	if _, err := os.Stat(lifecyclePath); err != nil {
		t.Fatalf("lifecycle after OpenPage error = %v, want file", err)
	}

	clock.Advance(31 * time.Minute)
	restarted := NewPersistentService(PersistentServiceOptions{
		StateDirs: dirs,
		Connector: connector,
		Clock:     clock.Now,
		Lifecycle: options,
	})
	report, err := restarted.Reap(ctx, clock.Now())
	if err != nil {
		t.Fatalf("Reap(restarted) error = %v, want nil", err)
	}
	if report.ClosedPages != 1 {
		t.Fatalf("Reap(restarted) pages = %d, want 1", report.ClosedPages)
	}
	if len(browser.pages) != 0 {
		t.Fatalf("pages after restart reap = %#v, want none", browser.pages)
	}
}

func TestLifecycleUsesTheStateInstanceID(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	browser := newLifecycleBrowser()
	service, dirs, _ := newLifecycleService(t, clock, lifecycleTestOptions(), browser, true)

	if _, err := service.OpenPage(ctx, OpenPageRequest{URL: "https://example.test/instance"}); err != nil {
		t.Fatalf("OpenPage() error = %v, want nil", err)
	}

	state := readTestState(t, dirs.Local)
	lifecycle := readTestLifecycle(t, dirs.Local)
	stateID, _ := state["instance_id"].(string)
	lifecycleID, _ := lifecycle["instance_id"].(string)
	if stateID == "" {
		t.Fatal("state instance_id is empty, want browser instance ID")
	}
	if lifecycleID != stateID {
		t.Fatalf("lifecycle instance_id = %q, want %q", lifecycleID, stateID)
	}
}

func TestLifecycleDoesNotPersistPageURL(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	browser := newLifecycleBrowser()
	service, dirs, _ := newLifecycleService(t, clock, lifecycleTestOptions(), browser, true)

	if _, err := service.OpenPage(ctx, OpenPageRequest{URL: "https://example.test/secret"}); err != nil {
		t.Fatalf("OpenPage() error = %v, want nil", err)
	}
	data, err := os.ReadFile(filepath.Join(dirs.Local, "lifecycle.json"))
	if err != nil {
		t.Fatalf("read lifecycle: %v", err)
	}
	if strings.Contains(string(data), "https://") || strings.Contains(string(data), "debug_url") {
		t.Fatalf("lifecycle contains connection or page URL data: %s", data)
	}
}

func TestLifecycleCorruptReturnsStableError(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	browser := newLifecycleBrowser()
	service, dirs, _ := newLifecycleService(t, clock, lifecycleTestOptions(), browser, true)

	writeTestState(t, dirs.Local, map[string]any{
		"debug_url":   "ws://lifecycle",
		"owned":       true,
		"instance_id": "test-instance",
	})
	if err := os.WriteFile(filepath.Join(dirs.Local, "lifecycle.json"), []byte("{"), 0o600); err != nil {
		t.Fatalf("write corrupt lifecycle: %v", err)
	}
	if _, err := service.OpenPage(ctx, OpenPageRequest{URL: "https://example.test/corrupt"}); !errors.Is(err, ErrBrowserLifecycleCorrupt) {
		t.Fatalf("OpenPage(corrupt lifecycle) error = %v, want ErrBrowserLifecycleCorrupt", err)
	}
}

func TestLifecycleUnsupportedVersionReturnsStableError(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	browser := newLifecycleBrowser()
	service, dirs, _ := newLifecycleService(t, clock, lifecycleTestOptions(), browser, true)

	writeTestState(t, dirs.Local, map[string]any{
		"debug_url":   "ws://lifecycle",
		"owned":       true,
		"instance_id": "test-instance",
	})
	data := []byte(`{"version":99,"instance_id":"test-instance","browser":{"created_at":"2026-05-02T12:00:00Z","last_used":"2026-05-02T12:00:00Z","sessions":[]}}`)
	if err := os.WriteFile(filepath.Join(dirs.Local, "lifecycle.json"), data, 0o600); err != nil {
		t.Fatalf("write unsupported lifecycle: %v", err)
	}
	if _, err := service.OpenPage(ctx, OpenPageRequest{URL: "https://example.test/version"}); !errors.Is(err, ErrBrowserLifecycleUnsupported) {
		t.Fatalf("OpenPage(unsupported lifecycle) error = %v, want ErrBrowserLifecycleUnsupported", err)
	}
}

func TestStopRemovesLifecycle(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	browser := newLifecycleBrowser()
	service, dirs, _ := newLifecycleService(t, clock, lifecycleTestOptions(), browser, true)

	if _, err := service.OpenPage(ctx, OpenPageRequest{URL: "https://example.test/stop"}); err != nil {
		t.Fatalf("OpenPage() error = %v, want nil", err)
	}
	lifecyclePath := filepath.Join(dirs.Local, "lifecycle.json")
	if _, err := os.Stat(lifecyclePath); err != nil {
		t.Fatalf("lifecycle before Stop error = %v, want file", err)
	}
	if _, err := service.Stop(ctx, StopRequest{Scope: "local"}); err != nil {
		t.Fatalf("Stop() error = %v, want nil", err)
	}
	if _, err := os.Stat(lifecyclePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lifecycle after Stop error = %v, want removed", err)
	}
}

func TestReapReportIncludesPageDecision(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	browser := newLifecycleBrowser()
	browser.pages = pageRange(1)
	options := lifecycleTestOptions()
	options.PageIdle = 30 * time.Minute
	service, _, _ := newLifecycleService(t, clock, options, browser, true)

	if _, err := service.ListPages(ctx, SessionRequest{}); err != nil {
		t.Fatalf("ListPages() error = %v, want nil", err)
	}
	clock.Advance(31 * time.Minute)
	report, err := service.Reap(ctx, clock.Now())
	if err != nil {
		t.Fatalf("Reap() error = %v, want nil", err)
	}
	if len(report.Decisions) != 1 {
		t.Fatalf("Reap decisions = %#v, want one decision", report.Decisions)
	}
	decision := report.Decisions[0]
	if decision.Action != "close_page" || decision.Reason != "page_idle" || decision.PageID != "page-1" {
		t.Fatalf("Reap decision = %#v, want close_page/page_idle/page-1", decision)
	}
}

func readTestLifecycle(t *testing.T, dir string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "lifecycle.json")) //nolint:gosec // Test reads a temporary lifecycle file.
	if err != nil {
		t.Fatalf("read lifecycle: %v", err)
	}
	var lifecycle map[string]any
	if err := json.Unmarshal(data, &lifecycle); err != nil {
		t.Fatalf("decode lifecycle %s: %v", data, err)
	}
	return lifecycle
}

func TestStartPersistsProcessIdentity(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	startedAt := clock.Now().UTC()
	dirs := newTestStateDirs(t)
	browser := newFakePersistentBrowser()
	launcher := &fakePersistentLauncher{result: LaunchResult{
		DebugURL:   "ws://owned",
		BrowserPID: 4242,
	}}
	connector := newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://owned": browser})
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: dirs,
		Launcher:  launcher,
		Connector: connector,
		Clock:     clock.Now,
		InspectProcess: func(pid int) (ProcessIdentity, error) {
			if pid != 4242 {
				t.Fatalf("InspectProcess(%d), want 4242", pid)
			}
			return ProcessIdentity{StartedAt: startedAt, Executable: "/opt/chrome"}, nil
		},
	})

	if _, err := service.Start(ctx, StartRequest{Scope: "local"}); err != nil {
		t.Fatalf("Start() error = %v, want nil", err)
	}
	state := readTestState(t, dirs.Local)
	if state["instance_id"] == "" {
		t.Fatal("state instance_id is empty, want browser instance ID")
	}
	if state["executable"] != "/opt/chrome" {
		t.Fatalf("state executable = %#v, want /opt/chrome", state["executable"])
	}
	started, ok := state["process_started_at"].(string)
	if !ok || started == "" {
		t.Fatalf("state process_started_at = %#v, want timestamp", state["process_started_at"])
	}
}
