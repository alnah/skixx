package browser

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type callbackLauncher struct {
	result LaunchResult
	before func()
}

func (launcher *callbackLauncher) LaunchBrowser(context.Context, LaunchRequest) (LaunchResult, error) {
	if launcher.before != nil {
		launcher.before()
	}
	return launcher.result, nil
}

func TestStaleContainerStateStopsContainer(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeContainerState(t, dirs.Local)
	runtime := &fakeOCIRuntime{}
	launcher := &fakePersistentLauncher{result: LaunchResult{
		DebugURL: "ws://new", ContainerID: "new-container", Isolation: IsolationContainer,
	}}
	connector := newFakePersistentConnector(map[string]*fakePersistentBrowser{
		"ws://new": newFakePersistentBrowser(),
	})
	terminated := 0
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: dirs, Runtime: runtime, Isolation: IsolationContainer,
		Launcher: launcher, Connector: connector, ContainerStopTimeout: time.Second,
		TerminateProcess: func(int) error { terminated++; return nil },
	})
	if _, err := service.Start(context.Background(), StartRequest{Scope: "local", Profile: "research"}); err != nil {
		t.Fatalf("Start(stale container) error = %v", err)
	}
	if terminated != 0 {
		t.Fatalf("host terminate calls = %d, want 0", terminated)
	}
	if len(runtime.stopped) != 1 || runtime.stopped[0] != "container-id" {
		t.Fatalf("stale container stopped = %#v", runtime.stopped)
	}
	if len(runtime.removed) != 1 || runtime.removed[0] != "container-id" {
		t.Fatalf("stale container removed = %#v", runtime.removed)
	}
}

func TestSaveStateFailureCleansContainer(t *testing.T) {
	dirs := newTestStateDirs(t)
	launcher := &callbackLauncher{
		result: LaunchResult{DebugURL: "ws://new", ContainerID: "new-container", Isolation: IsolationContainer},
		before: func() {
			if err := os.MkdirAll(filepath.Join(dirs.Local, persistentStateFileName), 0o700); err != nil {
				t.Errorf("create state file blocker: %v", err)
			}
		},
	}
	runtime := &fakeOCIRuntime{}
	terminated := 0
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: dirs, Runtime: runtime, Isolation: IsolationContainer, Launcher: launcher,
		Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{
			"ws://new": newFakePersistentBrowser(),
		}),
		ContainerStopTimeout: time.Second,
		TerminateProcess:     func(int) error { terminated++; return nil },
	})
	if _, err := service.Start(context.Background(), StartRequest{Scope: "local", Profile: "research"}); err == nil {
		t.Fatal("Start(save state failure) error = nil, want error")
	}
	if terminated != 0 || len(runtime.stopped) != 1 || len(runtime.removed) != 1 {
		t.Fatalf("save failure cleanup terminated=%d stopped=%#v removed=%#v", terminated, runtime.stopped, runtime.removed)
	}
}

func TestPersistLifecycleFailureCleansContainer(t *testing.T) {
	dirs := newTestStateDirs(t)
	if err := os.MkdirAll(filepath.Join(dirs.Local, persistentLifecycleFileName), 0o700); err != nil {
		t.Fatalf("create lifecycle blocker: %v", err)
	}
	launcher := &callbackLauncher{result: LaunchResult{
		DebugURL: "ws://new", ContainerID: "new-container", Isolation: IsolationContainer,
	}}
	runtime := &fakeOCIRuntime{}
	terminated := 0
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: dirs, Runtime: runtime, Isolation: IsolationContainer, Launcher: launcher,
		Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{
			"ws://new": newFakePersistentBrowser(),
		}),
		ContainerStopTimeout: time.Second,
		TerminateProcess:     func(int) error { terminated++; return nil },
	})
	if _, err := service.Start(context.Background(), StartRequest{Scope: "local", Profile: "research"}); err == nil {
		t.Fatal("Start(persist lifecycle failure) error = nil, want error")
	}
	if terminated != 0 || len(runtime.stopped) != 1 || len(runtime.removed) != 1 {
		t.Fatalf("lifecycle cleanup terminated=%d stopped=%#v removed=%#v",
			terminated, runtime.stopped, runtime.removed)
	}
}

func TestHostStaleStateStillUsesPIDTermination(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeTestState(t, dirs.Local, map[string]any{
		"debug_url": "ws://dead", "chrome_pid": 1234, "owned": true, "instance_id": "host-instance",
	})
	launcher := &fakePersistentLauncher{result: LaunchResult{DebugURL: "ws://new", BrowserPID: 5678}}
	connector := newFakePersistentConnector(map[string]*fakePersistentBrowser{"ws://new": newFakePersistentBrowser()})
	runtime := &fakeOCIRuntime{}
	terminated := 0
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: dirs, Isolation: IsolationHost, Runtime: runtime,
		Launcher: launcher, Connector: connector,
		TerminateProcess: func(pid int) error {
			terminated++
			if pid != 1234 {
				t.Fatalf("terminate pid = %d, want 1234", pid)
			}
			return nil
		},
	})
	if _, err := service.Start(context.Background(), StartRequest{Scope: "local"}); err != nil {
		t.Fatalf("Start(host stale) error = %v", err)
	}
	if terminated != 1 || len(runtime.stopped) != 0 || len(runtime.removed) != 0 {
		t.Fatalf("host cleanup terminated=%d runtime=%#v", terminated, runtime)
	}
}
