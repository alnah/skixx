//go:build !windows

//nolint:gosec // Tests intentionally exercise read-only state directories.
package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

//nolint:gocyclo // Subtest matrix keeps failure paths explicit.
func TestPruneMaintenanceErrorPaths(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	t.Run("dry run keeps orphan lifecycle", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		writeMaintenanceLifecycle(t, dirs.Local)
		service := newMaintenanceService(t, dirs, clock)
		report, err := service.Prune(ctx, MaintenanceOptions{DryRun: true})
		if err != nil {
			t.Fatalf("Prune(dry-run orphan) error = %v, want nil", err)
		}
		if report.RemovedLifecycles != 0 || len(report.Decisions) == 0 || report.Decisions[0].Reason != "dry_run" {
			t.Fatalf("Prune(dry-run orphan) = %#v, want dry_run decision", report)
		}
		if _, err := os.Stat(filepath.Join(dirs.Local, persistentLifecycleFileName)); err != nil {
			t.Fatalf("orphan lifecycle after dry run error = %v, want kept", err)
		}
	})
	t.Run("corrupt orphan lifecycle", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		if err := os.MkdirAll(dirs.Local, 0o750); err != nil {
			t.Fatalf("create state dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dirs.Local, persistentLifecycleFileName), []byte("{"), 0o600); err != nil {
			t.Fatalf("write corrupt lifecycle: %v", err)
		}
		service := newMaintenanceService(t, dirs, clock)
		if _, err := service.Prune(ctx, MaintenanceOptions{}); !errors.Is(err, ErrBrowserLifecycleCorrupt) {
			t.Fatalf("Prune(corrupt orphan) error = %v, want lifecycle corrupt", err)
		}
	})
	t.Run("orphan lifecycle removal error", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		lifecycleDir := filepath.Join(dirs.Local, persistentLifecycleFileName)
		if err := os.MkdirAll(lifecycleDir, 0o750); err != nil {
			t.Fatalf("create lifecycle directory: %v", err)
		}
		if err := os.WriteFile(filepath.Join(lifecycleDir, "keep"), []byte("keep"), 0o600); err != nil {
			t.Fatalf("write lifecycle marker: %v", err)
		}
		service := newMaintenanceService(t, dirs, clock)
		if _, err := service.Prune(ctx, MaintenanceOptions{}); err == nil {
			t.Fatal("Prune(unremovable orphan) error = nil, want removal error")
		}
	})
	t.Run("dead state removal error", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		writeTestState(t, dirs.Local, map[string]any{
			"debug_url":   "ws://dead",
			"chrome_pid":  0,
			"owned":       true,
			"instance_id": "dead-instance",
		})
		if err := os.Chmod(dirs.Local, 0o500); err != nil {
			t.Fatalf("make state dir read-only: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(dirs.Local, 0o750) })
		service := newMaintenanceService(t, dirs, clock)
		if _, err := service.Prune(ctx, MaintenanceOptions{}); err == nil {
			t.Fatal("Prune(read-only dead state) error = nil, want removal error")
		}
	})
	t.Run("dead lifecycle removal error", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		writeTestState(t, dirs.Local, map[string]any{
			"debug_url":   "ws://dead",
			"chrome_pid":  0,
			"owned":       true,
			"instance_id": "dead-instance",
		})
		lifecycleDir := filepath.Join(dirs.Local, persistentLifecycleFileName)
		if err := os.MkdirAll(lifecycleDir, 0o750); err != nil {
			t.Fatalf("create lifecycle directory: %v", err)
		}
		if err := os.WriteFile(filepath.Join(lifecycleDir, "keep"), []byte("keep"), 0o600); err != nil {
			t.Fatalf("write lifecycle marker: %v", err)
		}
		service := newMaintenanceService(t, dirs, clock)
		if _, err := service.Prune(ctx, MaintenanceOptions{}); err == nil {
			t.Fatal("Prune(unremovable lifecycle) error = nil, want removal error")
		}
	})
}

func TestMaintainExternalStateConnectsAndReaps(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	t.Run("dry run", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		writeTestState(t, dirs.Local, map[string]any{
			"debug_url":  "ws://external",
			"chrome_pid": 4242,
			"owned":      false,
		})
		service := NewPersistentService(PersistentServiceOptions{
			StateDirs: dirs,
			Clock:     clock.Now,
			Connector: newLifecycleConnector(nil),
		})
		report, err := service.Prune(ctx, MaintenanceOptions{DryRun: true})
		if err != nil {
			t.Fatalf("Prune(external dry-run) error = %v, want nil", err)
		}
		if len(report.Decisions) == 0 || report.Decisions[0].Reason != "dry_run" {
			t.Fatalf("Prune(external dry-run) = %#v, want dry_run decision", report)
		}
	})
	t.Run("connected external browser", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		browser := newFakePersistentBrowser()
		writeTestState(t, dirs.Local, map[string]any{
			"debug_url":   "ws://external",
			"chrome_pid":  4242,
			"owned":       false,
			"instance_id": "external-instance",
		})
		connector := newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://external": browser})
		service := NewPersistentService(PersistentServiceOptions{
			StateDirs: dirs,
			Clock:     clock.Now,
			Lifecycle: lifecycleTestOptions(),
			Connector: connector,
		})
		report, err := service.ReapAll(ctx, ReapOptions{})
		if err != nil {
			t.Fatalf("ReapAll(external connected) error = %v, want nil", err)
		}
		if report.Failed != 0 {
			t.Fatalf("ReapAll(external connected) = %#v, want no failures", report)
		}
		if browser.closed {
			t.Fatal("ReapAll(external connected) closed external browser")
		}
	})
	t.Run("connection failure removes dead external state", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		writeTestState(t, dirs.Local, map[string]any{
			"debug_url":   "ws://dead",
			"chrome_pid":  4242,
			"owned":       false,
			"instance_id": "dead-instance",
		})
		connector := newLifecycleConnector(nil)
		connector.failures["ws://dead"] = errors.New("connection refused")
		service := NewPersistentService(PersistentServiceOptions{
			StateDirs: dirs,
			Clock:     clock.Now,
			Connector: connector,
		})
		report, err := service.ReapAll(ctx, ReapOptions{})
		if err != nil {
			t.Fatalf("ReapAll(dead external) error = %v, want nil", err)
		}
		if report.RemovedStates != 1 {
			t.Fatalf("ReapAll(dead external) = %#v, want removed state", report)
		}
		if _, err := os.Stat(filepath.Join(dirs.Local, persistentStateFileName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dead external state after ReapAll error = %v, want removed", err)
		}
	})
}

func TestMaintainOwnedHostFailurePaths(t *testing.T) {
	ctx := context.Background()
	clock := newLifecycleClock()
	t.Run("terminate failure is reported", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		startedAt := clock.Now().UTC()
		writeTestState(t, dirs.Local, map[string]any{
			"debug_url":          "ws://stale",
			"chrome_pid":         4242,
			"owned":              true,
			"instance_id":        "stale-instance",
			"process_started_at": startedAt.Format(time.RFC3339Nano),
			"executable":         "/opt/chrome",
		})
		connector := newLifecycleConnector(nil)
		connector.failures["ws://stale"] = errors.New("cdp unavailable")
		service := NewPersistentService(PersistentServiceOptions{
			StateDirs: dirs,
			Clock:     clock.Now,
			Connector: connector,
			InspectProcess: func(int) (ProcessIdentity, error) {
				return ProcessIdentity{StartedAt: startedAt, Executable: "/opt/chrome"}, nil
			},
			TerminateProcess: func(int) error { return errors.New("terminate failed") },
		})
		report, err := service.ReapAll(ctx, ReapOptions{All: true})
		if err != nil {
			t.Fatalf("ReapAll(terminate failure) error = %v, want nil", err)
		}
		if report.Failed != 1 {
			t.Fatalf("ReapAll(terminate failure) = %#v, want one failure", report)
		}
	})
	t.Run("inspect failure marks process dead", func(t *testing.T) {
		service := NewPersistentService(PersistentServiceOptions{
			InspectProcess: func(int) (ProcessIdentity, error) {
				return ProcessIdentity{}, errors.New("inspect failed")
			},
		})
		status := service.processState(persistentBrowserState{
			BrowserPID:       4242,
			ProcessStartedAt: clock.Now(),
			Executable:       "/opt/chrome",
		})
		if status.Alive || status.Verified {
			t.Fatalf("processState(inspect failure) = %#v, want dead", status)
		}
	})
	t.Run("persist lifecycle failure is reported", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		writeTestState(t, dirs.Local, map[string]any{
			"debug_url":   "ws://owned",
			"chrome_pid":  4242,
			"owned":       true,
			"instance_id": "owned-instance",
		})
		browser := newFakePersistentBrowser()
		service := NewPersistentService(PersistentServiceOptions{
			StateDirs: dirs,
			Clock:     clock.Now,
			Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://owned": browser}),
		})
		service.cacheConnection("local", "ws://owned", browser)
		service.restored["local"] = "owned-instance"
		service.ensureBrowser("local", clock.Now(), true)
		if err := os.Chmod(dirs.Local, 0o500); err != nil {
			t.Fatalf("make state dir read-only: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(dirs.Local, 0o750) })
		report, err := service.ReapAll(ctx, ReapOptions{})
		if err == nil {
			t.Fatal("ReapAll(persist failure) error = nil, want persist error")
		}
		if report.Failed != 1 {
			t.Fatalf("ReapAll(persist failure) = %#v, want one failure", report)
		}
	})
	t.Run("verified kill removal errors", func(t *testing.T) {
		startedAt := clock.Now().UTC()
		newService := func(dirs StateDirs) *PersistentService {
			connector := newLifecycleConnector(nil)
			connector.failures["ws://stale"] = errors.New("cdp unavailable")
			return NewPersistentService(PersistentServiceOptions{
				StateDirs: dirs,
				Clock:     clock.Now,
				Connector: connector,
				InspectProcess: func(int) (ProcessIdentity, error) {
					return ProcessIdentity{StartedAt: startedAt, Executable: "/opt/chrome"}, nil
				},
				TerminateProcess: func(int) error { return nil },
			})
		}
		t.Run("state removal", func(t *testing.T) {
			dirs := newTestStateDirs(t)
			writeTestState(t, dirs.Local, map[string]any{
				"debug_url":          "ws://stale",
				"chrome_pid":         4242,
				"owned":              true,
				"instance_id":        "stale-instance",
				"process_started_at": startedAt.Format(time.RFC3339Nano),
				"executable":         "/opt/chrome",
			})
			if err := os.Chmod(dirs.Local, 0o500); err != nil {
				t.Fatalf("make state dir read-only: %v", err)
			}
			t.Cleanup(func() { _ = os.Chmod(dirs.Local, 0o750) })
			report, err := newService(dirs).ReapAll(ctx, ReapOptions{All: true})
			if err == nil || report.Failed != 1 {
				t.Fatalf("ReapAll(state removal) report=%#v err=%v, want failure", report, err)
			}
		})
		t.Run("lifecycle removal", func(t *testing.T) {
			dirs := newTestStateDirs(t)
			writeTestState(t, dirs.Local, map[string]any{
				"debug_url":          "ws://stale",
				"chrome_pid":         4242,
				"owned":              true,
				"instance_id":        "stale-instance",
				"process_started_at": startedAt.Format(time.RFC3339Nano),
				"executable":         "/opt/chrome",
			})
			lifecycleDir := filepath.Join(dirs.Local, persistentLifecycleFileName)
			if err := os.MkdirAll(lifecycleDir, 0o750); err != nil {
				t.Fatalf("create lifecycle directory: %v", err)
			}
			if err := os.WriteFile(filepath.Join(lifecycleDir, "keep"), []byte("keep"), 0o600); err != nil {
				t.Fatalf("write lifecycle marker: %v", err)
			}
			report, err := newService(dirs).ReapAll(ctx, ReapOptions{All: true})
			if err == nil || report.Failed != 1 {
				t.Fatalf("ReapAll(lifecycle removal) report=%#v err=%v, want failure", report, err)
			}
		})
	})
}

// TestProcessStateRejectsReusedPID requires a new process with the same PID but
// a different start time or executable to stay unverified.
func TestProcessStateRejectsReusedPID(t *testing.T) {
	startedAt := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		identity ProcessIdentity
	}{
		{
			name:     "different start",
			identity: ProcessIdentity{StartedAt: startedAt.Add(time.Second), Executable: "/opt/chrome"},
		},
		{name: "different executable", identity: ProcessIdentity{StartedAt: startedAt, Executable: "/usr/bin/other"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := NewPersistentService(PersistentServiceOptions{
				InspectProcess: func(int) (ProcessIdentity, error) { return test.identity, nil },
			})
			status := service.processState(persistentBrowserState{
				BrowserPID:       4242,
				ProcessStartedAt: startedAt,
				Executable:       "/opt/chrome",
			})
			if !status.Alive || status.Verified {
				t.Fatalf("processState(reused pid) = %#v, want alive but unverified", status)
			}
		})
	}
}
