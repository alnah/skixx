package supervisor

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

type coverageRuntime struct {
	info       oci.Info
	infoErr    error
	calls      int
	network    oci.Network
	container  oci.Container
	state      oci.ContainerState
	containers []oci.ContainerState
	err        error
}

func (runtime *coverageRuntime) Info(context.Context) (oci.Info, error) {
	runtime.calls++
	return runtime.info, runtime.infoErr
}

func (runtime *coverageRuntime) EnsureNetwork(context.Context, oci.NetworkSpec) (oci.Network, error) {
	runtime.calls++
	return runtime.network, runtime.err
}

func (runtime *coverageRuntime) RemoveNetwork(context.Context, string) error {
	runtime.calls++
	return runtime.err
}

func (runtime *coverageRuntime) ListContainers(context.Context, oci.LabelSelector) ([]oci.ContainerState, error) {
	runtime.calls++
	return runtime.containers, runtime.err
}

func (runtime *coverageRuntime) CreateContainer(context.Context, oci.ContainerSpec) (oci.Container, error) {
	runtime.calls++
	return runtime.container, runtime.err
}

func (runtime *coverageRuntime) StartContainer(context.Context, string) error {
	runtime.calls++
	return runtime.err
}

func (runtime *coverageRuntime) InspectContainer(context.Context, string) (oci.ContainerState, error) {
	runtime.calls++
	return runtime.state, runtime.err
}

func (runtime *coverageRuntime) StopContainer(context.Context, string, time.Duration) error {
	runtime.calls++
	return runtime.err
}

func (runtime *coverageRuntime) RemoveContainer(context.Context, string) error {
	runtime.calls++
	return runtime.err
}

func TestLazyRuntimeSelectCachesSuccessAndFailure(t *testing.T) {
	selected := &coverageRuntime{info: oci.Info{Backend: oci.BackendPodman}}
	selectCalls := 0
	runtime := &lazyOCIRuntime{selectRuntime: func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
		selectCalls++
		return selected, oci.Info{}, nil
	}}

	first, err := runtime.Select(context.Background())
	if err != nil || first != selected {
		t.Fatalf("Select() = (%v, %v), want selected runtime", first, err)
	}
	second, err := runtime.Select(context.Background())
	if err != nil || second != selected || selectCalls != 1 {
		t.Fatalf("Select(cached) calls = %d, runtime = %v, err = %v", selectCalls, second, err)
	}
}

func TestLazyRuntimeSelectionErrorsAndContextRetry(t *testing.T) {
	contextErr := errors.New("context canceled")
	selectCalls := 0
	selected := &coverageRuntime{}
	runtime := &lazyOCIRuntime{selectRuntime: func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
		selectCalls++
		if selectCalls == 1 {
			return nil, oci.Info{}, context.Canceled
		}
		if selectCalls == 2 {
			return nil, oci.Info{}, contextErr
		}
		return selected, oci.Info{}, nil
	}}

	if _, err := runtime.Select(context.Background()); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("Select(canceled) error = %v, want ErrBrowserIsolationUnavailable", err)
	}
	if _, err := runtime.Select(context.Background()); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("Select(non-context error) error = %v, want ErrBrowserIsolationUnavailable", err)
	}
	if _, err := runtime.Select(context.Background()); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("Select(cached error) error = %v, want cached failure", err)
	}
	if selectCalls != 2 {
		t.Fatalf("select calls = %d, want 2 because context errors are not cached", selectCalls)
	}
}

func TestLazyRuntimeRejectsNilSelectedRuntime(t *testing.T) {
	runtime := &lazyOCIRuntime{selectRuntime: func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
		return nil, oci.Info{}, nil
	}}
	if _, err := runtime.Info(context.Background()); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("Info(nil runtime) error = %v, want ErrBrowserIsolationUnavailable", err)
	}
}

//nolint:gocyclo // Coverage test keeps branch assertions explicit.
func TestLazyRuntimeForwardsEveryRuntimeMethod(t *testing.T) {
	selected := &coverageRuntime{
		info:       oci.Info{Backend: oci.BackendDocker, Version: "1"},
		network:    oci.Network{ID: "net", Name: "name"},
		container:  oci.Container{ID: "container"},
		state:      oci.ContainerState{ID: "state"},
		containers: []oci.ContainerState{{ID: "listed"}},
	}
	runtime := &lazyOCIRuntime{selectRuntime: func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
		return selected, oci.Info{}, nil
	}}
	ctx := context.Background()

	info, err := runtime.Info(ctx)
	if err != nil || info.Backend != oci.BackendDocker {
		t.Fatalf("Info() = (%#v, %v), want backend", info, err)
	}
	network, err := runtime.EnsureNetwork(ctx, oci.NetworkSpec{Name: "name"})
	if err != nil || network.ID != "net" {
		t.Fatalf("EnsureNetwork() = (%#v, %v), want network", network, err)
	}
	if callErr := runtime.RemoveNetwork(ctx, "name"); callErr != nil {
		t.Fatalf("RemoveNetwork() error = %v", err)
	}
	containers, err := runtime.ListContainers(ctx, oci.LabelSelector{})
	if err != nil || len(containers) != 1 {
		t.Fatalf("ListContainers() = (%#v, %v), want one container", containers, err)
	}
	container, err := runtime.CreateContainer(ctx, oci.ContainerSpec{Name: "container"})
	if err != nil || container.ID != "container" {
		t.Fatalf("CreateContainer() = (%#v, %v), want container", container, err)
	}
	if callErr := runtime.StartContainer(ctx, "container"); callErr != nil {
		t.Fatalf("StartContainer() error = %v", callErr)
	}
	state, err := runtime.InspectContainer(ctx, "container")
	if err != nil || state.ID != "state" {
		t.Fatalf("InspectContainer() = (%#v, %v), want state", state, err)
	}
	if err := runtime.StopContainer(ctx, "container", time.Second); err != nil {
		t.Fatalf("StopContainer() error = %v", err)
	}
	if err := runtime.RemoveContainer(ctx, "container"); err != nil {
		t.Fatalf("RemoveContainer() error = %v", err)
	}
	if selected.calls != 9 {
		t.Fatalf("forwarded calls = %d, want 9", selected.calls)
	}
}

func TestLazyRuntimeForwardsErrorsFromResolution(t *testing.T) {
	runtime := &lazyOCIRuntime{selectRuntime: func(context.Context, oci.Config) (oci.Runtime, oci.Info, error) {
		return nil, oci.Info{}, errors.New("runtime unavailable")
	}}
	ctx := context.Background()
	if _, err := runtime.Info(ctx); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("Info() error = %v, want isolation unavailable", err)
	}
	if _, err := runtime.EnsureNetwork(ctx, oci.NetworkSpec{}); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("EnsureNetwork() error = %v, want isolation unavailable", err)
	}
	if err := runtime.RemoveNetwork(ctx, "name"); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("RemoveNetwork() error = %v, want isolation unavailable", err)
	}
	if _, err := runtime.ListContainers(ctx, oci.LabelSelector{}); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("ListContainers() error = %v, want isolation unavailable", err)
	}
	if _, err := runtime.CreateContainer(ctx, oci.ContainerSpec{}); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("CreateContainer() error = %v, want isolation unavailable", err)
	}
	if err := runtime.StartContainer(ctx, "id"); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("StartContainer() error = %v, want isolation unavailable", err)
	}
	if _, err := runtime.InspectContainer(ctx, "id"); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("InspectContainer() error = %v, want isolation unavailable", err)
	}
	if err := runtime.StopContainer(ctx, "id", time.Second); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("StopContainer() error = %v, want isolation unavailable", err)
	}
	if err := runtime.RemoveContainer(ctx, "id"); !errors.Is(err, ErrBrowserIsolationUnavailable) {
		t.Fatalf("RemoveContainer() error = %v, want isolation unavailable", err)
	}
}
