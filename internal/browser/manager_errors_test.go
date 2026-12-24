package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

type errorProfileLauncher struct {
	err error
}

func (launcher *errorProfileLauncher) LaunchBrowser(context.Context, LaunchRequest) (LaunchResult, error) {
	return LaunchResult{}, launcher.err
}

func TestManagerDefaultsAndNormalization(t *testing.T) {
	manager := NewManager(ManagerOptions{})
	if manager.stateDirs.Local == "" || manager.stateDirs.Global == "" {
		t.Fatalf("NewManager(default) state dirs = %#v, want defaults", manager.stateDirs)
	}
	if manager.options.Isolation != IsolationContainer {
		t.Fatalf("NewManager(default) isolation = %q, want container", manager.options.Isolation)
	}
	if manager.options.Image != DefaultBrowserImage {
		t.Fatalf("NewManager(default) image = %q, want %q", manager.options.Image, DefaultBrowserImage)
	}
	if key := normalizeInstanceKey(InstanceKey{Scope: "auto"}); key.Scope != "local" || key.Profile != "default" {
		t.Fatalf("normalizeInstanceKey(auto) = %#v, want local/default", key)
	}
}

func TestManagerReportsMigrationLaunchAndListErrors(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	t.Run("migration failure blocks ensure and service lookup", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		writeTestState(t, dirs.Local, map[string]any{"debug_url": "ws://legacy"})
		target := filepath.Join(dirs.Local, profileRootName, ProfileHash("default"))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			t.Fatalf("create profile root: %v", err)
		}
		if err := os.WriteFile(target, []byte("file"), 0o600); err != nil {
			t.Fatalf("write blocking profile target: %v", err)
		}
		manager := NewManager(ManagerOptions{StateDirs: dirs, Isolation: IsolationHost})
		if _, err := manager.Ensure(ctx, InstanceKey{Scope: "local"}); err == nil {
			t.Fatal("Ensure(migration failure) error = nil, want migration error")
		}
		if service := manager.ServiceForProfile("default"); service != nil {
			t.Fatalf("ServiceForProfile(migration failure) = %#v, want nil", service)
		}
	})
	t.Run("launch failure", func(t *testing.T) {
		manager := NewManager(ManagerOptions{
			StateDirs: newTestStateDirs(t),
			Isolation: IsolationHost,
			ServiceOptions: PersistentServiceOptions{
				Launcher: &errorProfileLauncher{err: errors.New("launch failed")},
			},
		})
		if _, err := manager.Ensure(ctx, InstanceKey{Scope: "local", Profile: "research"}); err == nil {
			t.Fatal("Ensure(launch failure) error = nil, want launch error")
		}
	})
	t.Run("list errors and auto scope", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		browser := newFakePersistentBrowser()
		manager := NewManager(ManagerOptions{
			StateDirs: dirs,
			Isolation: IsolationHost,
			ServiceOptions: PersistentServiceOptions{
				Launcher:  &profileLauncher{},
				Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://research": browser}),
			},
		})
		if _, err := manager.Ensure(ctx, InstanceKey{
			Scope: "local", Profile: "research", Engine: EngineChrome,
		}); err != nil {
			t.Fatalf("Ensure(list error fixture) error = %v", err)
		}
		instances, err := manager.List(ctx, "auto")
		if err != nil || len(instances) != 1 {
			t.Fatalf("List(auto) = %#v, %v, want one local instance", instances, err)
		}
		if manager.ActiveBrowsers() != 1 {
			t.Fatalf("ActiveBrowsers() = %d, want 1", manager.ActiveBrowsers())
		}
		profileDir := filepath.Join(dirs.Local, profileRootName, ProfileHash("research"), string(EngineChrome))
		profileState := filepath.Join(profileDir, persistentStateFileName)
		if err := os.WriteFile(profileState, []byte("{"), 0o600); err != nil {
			t.Fatalf("corrupt profile state: %v", err)
		}
		if _, err := manager.List(ctx, "local"); !errors.Is(err, ErrBrowserStateCorrupt) {
			t.Fatalf("List(corrupt profile) error = %v, want ErrBrowserStateCorrupt", err)
		}
	})
}

func TestManagerReusesAndLocatesProfileServices(t *testing.T) {
	dirs := newTestStateDirs(t)
	manager := NewManager(ManagerOptions{StateDirs: dirs, Isolation: IsolationHost})
	first := manager.ServiceForProfile("research")
	second := manager.ServiceForProfile("research")
	if first == nil || first != second {
		t.Fatal("ServiceForProfile() did not reuse tracked service")
	}
	if err := manager.Stop(context.Background(), InstanceKey{Scope: "local", Profile: "missing"}); err != nil {
		t.Fatalf("Stop(untracked) error = %v, want nil", err)
	}
	globalDirs, err := ProfileStateDirs(dirs, "global-profile", EngineMoli)
	if err != nil {
		t.Fatalf("ProfileStateDirs(global-profile) error = %v", err)
	}
	writeTestState(t, globalDirs.Global, map[string]any{"debug_url": "ws://global"})
	service := manager.ServiceForProfile("global-profile")
	if service == nil {
		t.Fatal("ServiceForProfile(global state) = nil")
	}
	if service.stateDirs.Global != globalDirs.Global {
		t.Fatalf("ServiceForProfile(global state) dirs = %#v, want %#v", service.stateDirs, globalDirs)
	}
}

func TestManagerInstanceIncludesRuntimeInfo(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dirs := newTestStateDirs(t)
	runtime := &fakeOCIRuntime{info: oci.Info{Backend: oci.BackendDocker, Version: "27"}}
	manager := NewManager(ManagerOptions{
		StateDirs: dirs,
		Isolation: IsolationHost,
		Runtime:   runtime,
		ServiceOptions: PersistentServiceOptions{
			Launcher:  &profileLauncher{},
			Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://default": newFakePersistentBrowser()}),
		},
	})
	instance, err := manager.Ensure(ctx, InstanceKey{Scope: "auto"})
	if err != nil {
		t.Fatalf("Ensure(runtime info) error = %v", err)
	}
	if instance.Key.Scope != "local" || instance.Key.Profile != "default" {
		t.Fatalf("Ensure(auto) key = %#v, want local/default", instance.Key)
	}
	if instance.Runtime.Backend != oci.BackendDocker {
		t.Fatalf("Ensure(auto) runtime = %#v, want docker backend", instance.Runtime)
	}
}

func TestManagerShutdownReportsServiceFailure(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	dirs := newTestStateDirs(t)
	browser := newFakePersistentBrowser()
	browser.closeErr = errors.New("close failed")
	manager := NewManager(ManagerOptions{
		StateDirs: dirs,
		Isolation: IsolationHost,
		ServiceOptions: PersistentServiceOptions{
			Launcher:         &profileLauncher{},
			Connector:        newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://research": browser}),
			TerminateProcess: func(int) error { return errors.New("terminate failed") },
		},
	})
	if _, err := manager.Ensure(ctx, InstanceKey{Scope: "local", Profile: "research"}); err != nil {
		t.Fatalf("Ensure(shutdown failure fixture) error = %v", err)
	}
	if err := manager.Shutdown(ctx); err == nil {
		t.Fatal("Shutdown(service failure) error = nil, want shutdown error")
	}
}
