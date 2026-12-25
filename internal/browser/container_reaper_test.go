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

func TestStopStopsAndRemovesContainer(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeContainerState(t, dirs.Local)
	runtime := &fakeOCIRuntime{}
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs:            dirs,
		Runtime:              runtime,
		Isolation:            IsolationContainer,
		ContainerStopTimeout: time.Second,
	})

	status, err := service.Stop(context.Background(), StopRequest{Scope: "local", Profile: "research"})
	if err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if status.ContainerID != "container-id" || status.Isolation != IsolationContainer {
		t.Fatalf("Stop() = %#v", status)
	}
	if len(runtime.stopped) != 1 || runtime.stopped[0] != "container-id" {
		t.Fatalf("stopped = %#v", runtime.stopped)
	}
	if len(runtime.removed) != 1 || runtime.removed[0] != "container-id" {
		t.Fatalf("removed = %#v", runtime.removed)
	}
	if _, err := os.Stat(filepath.Join(dirs.Local, persistentStateFileName)); !os.IsNotExist(err) {
		t.Fatalf("state after Stop error = %v, want removed", err)
	}
}

func TestShutdownStopsContainer(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeContainerState(t, dirs.Local)
	runtime := &fakeOCIRuntime{}
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs:            dirs,
		Runtime:              runtime,
		Isolation:            IsolationContainer,
		ContainerStopTimeout: time.Second,
	})
	if err := service.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	if len(runtime.stopped) != 1 || len(runtime.removed) != 1 {
		t.Fatalf("shutdown runtime = %#v %#v", runtime.stopped, runtime.removed)
	}
}

func TestReaperStopsOnlyVerifiedContainer(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeContainerState(t, dirs.Local)
	runtime := &fakeOCIRuntime{containerState: oci.ContainerState{
		ID:      "container-id",
		Running: true,
		Labels: map[string]string{
			"skixx.managed":     "true",
			"skixx.scope":       "local",
			"skixx.profile":     "research",
			"skixx.engine":      string(EngineMoli),
			"skixx.instance_id": "instance-id",
		},
	}}
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs:            dirs,
		Runtime:              runtime,
		Isolation:            IsolationContainer,
		ContainerStopTimeout: time.Second,
		Connector:            newFakePersistentConnector(nil),
	})
	report, err := service.ReapAll(context.Background(), ReapOptions{All: true})
	if err != nil {
		t.Fatalf("ReapAll() error = %v", err)
	}
	if report.KilledProcesses != 1 || len(runtime.stopped) != 1 || len(runtime.removed) != 1 {
		t.Fatalf("ReapAll() report=%#v stopped=%#v removed=%#v", report, runtime.stopped, runtime.removed)
	}
	if len(report.Decisions) == 0 || report.Decisions[0].ContainerID != "container-id" {
		t.Fatalf("ReapAll() decisions = %#v", report.Decisions)
	}
	if _, err := os.Stat(filepath.Join(dirs.Local, persistentStateFileName)); !os.IsNotExist(err) {
		t.Fatalf("state after reap error = %v, want removed", err)
	}
}

func TestReaperNeverStopsUnlabeledContainer(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeContainerState(t, dirs.Local)
	runtime := &fakeOCIRuntime{containerState: oci.ContainerState{
		ID:      "container-id",
		Running: true,
		Labels:  map[string]string{"skixx.managed": "true"},
	}}
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs:            dirs,
		Runtime:              runtime,
		Isolation:            IsolationContainer,
		ContainerStopTimeout: time.Second,
		Connector:            newFakePersistentConnector(nil),
	})
	report, err := service.ReapAll(context.Background(), ReapOptions{All: true})
	if err != nil {
		t.Fatalf("ReapAll(unlabeled) error = %v", err)
	}
	if len(runtime.stopped) != 0 || len(runtime.removed) != 0 {
		t.Fatalf("unlabeled container touched: %#v %#v", runtime.stopped, runtime.removed)
	}
	if report.Skipped != 1 {
		t.Fatalf("ReapAll(unlabeled) skipped = %d, want 1", report.Skipped)
	}
	if _, err := os.Stat(filepath.Join(dirs.Local, persistentStateFileName)); err != nil {
		t.Fatalf("state after skipped reap = %v, want preserved", err)
	}
}

func writeContainerState(t *testing.T, dir string) {
	t.Helper()
	writeTestState(t, dir, map[string]any{
		"engine":       string(EngineMoli),
		"profile":      "research",
		"isolation":    string(IsolationContainer),
		"container_id": "container-id",
		"debug_url":    "ws://dead",
		"owned":        true,
		"instance_id":  "instance-id",
	})
}

func TestReaperRemovesStoppedVerifiedContainer(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeContainerState(t, dirs.Local)
	runtime := &fakeOCIRuntime{containerState: oci.ContainerState{
		ID:     "container-id",
		Labels: verifiedContainerLabels(),
	}}
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: dirs, Runtime: runtime, Isolation: IsolationContainer,
		ContainerStopTimeout: time.Second,
	})
	report, err := service.ReapAll(context.Background(), ReapOptions{All: true})
	if err != nil || report.ClosedBrowsers != 1 || len(runtime.removed) != 1 {
		t.Fatalf("ReapAll(stopped) report=%#v err=%v removed=%#v", report, err, runtime.removed)
	}
}

func TestReaperDryRunDoesNotTouchContainer(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeContainerState(t, dirs.Local)
	runtime := &fakeOCIRuntime{containerState: oci.ContainerState{
		ID: "container-id", Running: true, Labels: verifiedContainerLabels(),
	}}
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: dirs, Runtime: runtime, Isolation: IsolationContainer,
		ContainerStopTimeout: time.Second,
	})
	report, err := service.ReapAll(context.Background(), ReapOptions{All: true, DryRun: true})
	if err != nil || len(runtime.stopped) != 0 || len(runtime.removed) != 0 {
		t.Fatalf("ReapAll(dry-run) report=%#v err=%v runtime=%#v", report, err, runtime)
	}
	if len(report.Decisions) == 0 || report.Decisions[0].Reason != "dry_run" {
		t.Fatalf("ReapAll(dry-run) decisions = %#v", report.Decisions)
	}
}

func TestContainerStopFailuresAreReported(t *testing.T) {
	dirs := newTestStateDirs(t)
	writeContainerState(t, dirs.Local)
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: dirs, Isolation: IsolationContainer, ContainerStopTimeout: time.Second,
	})
	if _, err := service.Stop(context.Background(), StopRequest{Scope: "local"}); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("Stop(no runtime) error = %v, want ErrContainerLaunch", err)
	}
	runtime := &fakeOCIRuntime{stopErr: errFakeRuntime}
	service = NewPersistentService(PersistentServiceOptions{
		StateDirs: dirs, Runtime: runtime, Isolation: IsolationContainer, ContainerStopTimeout: time.Second,
	})
	if _, err := service.Stop(context.Background(), StopRequest{Scope: "local"}); err == nil {
		t.Fatal("Stop(stop error) error = nil, want error")
	}
}

func verifiedContainerLabels() map[string]string {
	return map[string]string{
		"skixx.managed":     "true",
		"skixx.scope":       "local",
		"skixx.profile":     "research",
		"skixx.engine":      string(EngineMoli),
		"skixx.instance_id": "instance-id",
	}
}

func TestReaperSkipsContainerWithWrongOrMissingEngineLabel(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		engine string
		want   string
	}{
		{name: "mismatched engine", engine: string(EngineChrome)},
		{name: "missing engine", engine: ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			dirs := newTestStateDirs(t)
			writeContainerState(t, dirs.Local)
			labels := verifiedContainerLabels()
			if testCase.engine == "" {
				delete(labels, "skixx.engine")
			} else {
				labels["skixx.engine"] = testCase.engine
			}
			runtime := &fakeOCIRuntime{containerState: oci.ContainerState{
				ID: "container-id", Running: true, Labels: labels,
			}}
			service := NewPersistentService(PersistentServiceOptions{
				StateDirs:            dirs,
				Runtime:              runtime,
				Isolation:            IsolationContainer,
				ContainerStopTimeout: time.Second,
				Connector:            newFakePersistentConnector(nil),
			})
			report, err := service.ReapAll(context.Background(), ReapOptions{All: true})
			if err != nil {
				t.Fatalf("ReapAll() error = %v", err)
			}
			if len(runtime.stopped) != 0 || len(runtime.removed) != 0 {
				t.Fatalf("engine-mismatched container touched: stopped=%#v removed=%#v", runtime.stopped, runtime.removed)
			}
			if report.Skipped != 1 || len(report.Decisions) == 0 ||
				report.Decisions[0].Reason != "identity_mismatch" {
				t.Fatalf("ReapAll() report = %#v, want identity_mismatch skip", report)
			}
		})
	}
}
