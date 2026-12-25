//go:build !windows

package supervisor_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/supervisor"
)

type browserMaintenanceResult struct {
	Report struct {
		ClosedPages       int `json:"closed_pages"`
		RemovedStates     int `json:"removed_states"`
		RemovedLifecycles int `json:"removed_lifecycles"`
		KilledProcesses   int `json:"killed_processes"`
		Skipped           int `json:"skipped"`
		Failed            int `json:"failed"`
	} `json:"report"`
	Decisions []struct {
		Action string `json:"action"`
		Reason string `json:"reason"`
		Scope  string `json:"scope"`
	} `json:"decisions"`
	Warnings []string `json:"warnings"`
}

func TestServerBrowserPruneRemovesDeadStateAndReturnsDecisions(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	writeBrowserMaintenanceState(t, dirs, map[string]any{
		"debug_url":   "ws://dead",
		"chrome_pid":  0,
		"owned":       true,
		"instance_id": "dead-instance",
	})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(
			&browserTestLauncher{},
			newBrowserTestConnector(nil),
			nil,
		),
	})

	reply := callBrowserServer(t, httpServer, "browser.prune", map[string]any{"dry_run": false}, browserRequestMetadata(
		t, cwd, dirs.Local, dirs.Global,
	))
	if reply.Error != nil {
		t.Fatalf("browser.prune error = %#v, want nil", reply.Error)
	}
	result := decodeBrowserResult[browserMaintenanceResult](t, reply)
	if result.Report.RemovedStates != 1 {
		t.Fatalf("browser.prune report = %#v, want removed_states=1", result.Report)
	}
	if len(result.Decisions) != 1 || result.Decisions[0].Action != "remove_state" ||
		result.Decisions[0].Reason != "process_dead" {
		t.Fatalf("browser.prune decisions = %#v, want remove_state/process_dead", result.Decisions)
	}
	stateDir := hostProfileStateDir(t, dirs, "default", browser.DefaultEngine)
	if _, err := os.Stat(filepath.Join(stateDir, "state.json")); !os.IsNotExist(err) {
		t.Fatalf("state after browser.prune error = %v, want removed", err)
	}
}

func TestServerBrowserPruneLogsDecisionsWithoutSecrets(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	writeBrowserMaintenanceState(t, dirs, map[string]any{
		"debug_url":   "ws://secret-debug-url",
		"chrome_pid":  0,
		"owned":       true,
		"instance_id": "dead-instance",
	})
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		Logger: logger,
		PersistentServiceFactory: newBrowserTestFactory(
			&browserTestLauncher{},
			newBrowserTestConnector(nil),
			nil,
		),
	})

	reply := callBrowserServer(t, httpServer, "browser.prune", map[string]any{"dry_run": false}, browserRequestMetadata(
		t, cwd, dirs.Local, dirs.Global,
	))
	if reply.Error != nil {
		t.Fatalf("browser.prune error = %#v, want nil", reply.Error)
	}

	var decision map[string]any
	for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("decode daemon log %q: %v", line, err)
		}
		if entry["msg"] == "browser reaper decision" {
			decision = entry
			break
		}
	}
	if decision == nil {
		t.Fatalf("daemon log = %s, want a browser reaper decision", logs.String())
	}
	if decision["action"] != "remove_state" || decision["reason"] != "process_dead" ||
		decision["scope"] != "local" {
		t.Fatalf("reaper decision log = %#v, want remove_state/process_dead/local", decision)
	}
	if strings.Contains(logs.String(), "secret-debug-url") || strings.Contains(logs.String(), testToken) {
		t.Fatalf("daemon log contains secret data: %s", logs.String())
	}
}

func TestServerFirstUseReapHonorsCooldown(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connection := newBrowserTestConnection()
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": connection})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		Clock: func() time.Time { return now },
		Lifecycle: browser.LifecycleOptions{
			BrowserIdle: time.Hour,
			SessionIdle: time.Hour,
			SessionMax:  2 * time.Hour,
			PageIdle:    10 * time.Second,
		},
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	decodeBrowserResult[supervisor.BrowserStatusResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserStart, supervisor.BrowserStartParams{Scope: "local"}, headers,
	))
	decodeBrowserResult[supervisor.BrowserPageResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserOpen, supervisor.BrowserOpenParams{URL: "https://example.test/page"}, headers,
	))

	now = now.Add(20 * time.Second)
	pages := decodeBrowserResult[[]supervisor.BrowserPageResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserPages, supervisor.BrowserSessionParams{}, headers,
	))
	if len(pages) != 1 {
		t.Fatalf("pages after 20s = %#v, want one page before cooldown expires", pages)
	}

	now = now.Add(11 * time.Second)
	pages = decodeBrowserResult[[]supervisor.BrowserPageResult](t, callBrowserServer(
		t, httpServer, supervisor.MethodBrowserPages, supervisor.BrowserSessionParams{}, headers,
	))
	if len(pages) != 0 {
		t.Fatalf("pages after 31s = %#v, want first-use reaper to close idle page", pages)
	}
}

func writeBrowserMaintenanceState(t *testing.T, dirs browser.StateDirs, state map[string]any) {
	t.Helper()
	dir := hostProfileStateDir(t, dirs, "default", browser.DefaultEngine)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("create state dir: %v", err)
	}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), data, 0o600); err != nil {
		t.Fatalf("write state: %v", err)
	}
}

func TestServerBrowserReapRemovesDeadStateAndReturnsDecisions(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	writeBrowserMaintenanceState(t, dirs, map[string]any{
		"debug_url":   "ws://dead",
		"chrome_pid":  0,
		"owned":       true,
		"instance_id": "dead-instance",
	})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(
			&browserTestLauncher{},
			newBrowserTestConnector(nil),
			nil,
		),
	})

	reply := callBrowserServer(t, httpServer, "browser.reap", map[string]any{
		"all": true, "dry_run": false,
	}, browserRequestMetadata(t, cwd, dirs.Local, dirs.Global))
	if reply.Error != nil {
		t.Fatalf("browser.reap error = %#v, want nil", reply.Error)
	}
	result := decodeBrowserResult[browserMaintenanceResult](t, reply)
	if result.Report.RemovedStates != 1 {
		t.Fatalf("browser.reap report = %#v, want removed_states=1", result.Report)
	}
	if len(result.Decisions) != 1 || result.Decisions[0].Action != "remove_state" {
		t.Fatalf("browser.reap decisions = %#v, want remove_state", result.Decisions)
	}
}

func TestServerBrowserOpenMapsLifecycleCorruption(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	writeBrowserMaintenanceState(t, dirs, map[string]any{
		"debug_url":   "ws://owned",
		"chrome_pid":  4242,
		"owned":       true,
		"instance_id": "owned-instance",
	})
	stateDir := hostProfileStateDir(t, dirs, "default", browser.DefaultEngine)
	if err := os.MkdirAll(stateDir, 0o750); err != nil {
		t.Fatalf("create state dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "lifecycle.json"), []byte("{"), 0o600); err != nil {
		t.Fatalf("write corrupt lifecycle: %v", err)
	}
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connection := newBrowserTestConnection()
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": connection})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})

	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserOpen, supervisor.BrowserOpenParams{
		URL: "https://example.test/page",
	}, browserRequestMetadata(t, cwd, dirs.Local, dirs.Global))
	if reply.Error == nil || reply.Error.Code != "browser_lifecycle_corrupt" {
		t.Fatalf("browser.open corrupt lifecycle error = %#v, want browser_lifecycle_corrupt", reply.Error)
	}
}
