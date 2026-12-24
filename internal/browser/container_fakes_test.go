package browser

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

type fakeOCIRuntime struct {
	mu sync.Mutex

	info             oci.Info
	infoErr          error
	ensureErr        error
	ensureErrors     []error
	listErr          error
	createErr        error
	startErr         error
	inspectErr       error
	stopErr          error
	removeErr        error
	networkRemoveErr error
	networkSpecs     []oci.NetworkSpec
	containerSpecs   []oci.ContainerSpec
	containers       []oci.Container
	started          []string
	stopped          []string
	removed          []string
	inspected        []string
	networks         []string
	containerState   oci.ContainerState
	proxyState       oci.ContainerState
	listStates       []oci.ContainerState
	states           map[string]oci.ContainerState
}

func (runtime *fakeOCIRuntime) Info(context.Context) (oci.Info, error) {
	return runtime.info, runtime.infoErr
}

func (runtime *fakeOCIRuntime) EnsureNetwork(_ context.Context, spec oci.NetworkSpec) (oci.Network, error) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	runtime.networkSpecs = append(runtime.networkSpecs, spec)
	if len(runtime.ensureErrors) > 0 {
		err := runtime.ensureErrors[0]
		runtime.ensureErrors = runtime.ensureErrors[1:]
		if err != nil {
			return oci.Network{}, err
		}
	}
	if runtime.ensureErr != nil {
		return oci.Network{}, runtime.ensureErr
	}
	return oci.Network{ID: "network-id", Name: spec.Name}, nil
}

func (runtime *fakeOCIRuntime) RemoveNetwork(_ context.Context, name string) error {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	runtime.networks = append(runtime.networks, name)
	return runtime.networkRemoveErr
}

func (runtime *fakeOCIRuntime) ListContainers(context.Context, oci.LabelSelector) ([]oci.ContainerState, error) {
	return runtime.listStates, runtime.listErr
}

func (runtime *fakeOCIRuntime) CreateContainer(_ context.Context, spec oci.ContainerSpec) (oci.Container, error) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	runtime.containerSpecs = append(runtime.containerSpecs, spec)
	if runtime.createErr != nil {
		return oci.Container{}, runtime.createErr
	}
	container := oci.Container{ID: "container-id", Name: spec.Name}
	if spec.Labels["skixx.role"] == "egress-proxy" {
		container.ID = "proxy-id"
		if runtime.proxyState.ID == "" {
			relayPort := 18081
			if len(runtime.containerState.Ports) > 0 {
				relayPort = runtime.containerState.Ports[0].HostPort
			}
			runtime.proxyState = oci.ContainerState{
				ID: "proxy-id", Name: spec.Name, Running: true,
				Ports: []oci.PortBinding{
					{HostIP: "127.0.0.1", HostPort: 18080, ContainerPort: 8080},
					{HostIP: "127.0.0.1", HostPort: relayPort, ContainerPort: 9223},
				},
			}
		}
	}
	if runtime.states == nil {
		runtime.states = make(map[string]oci.ContainerState)
	}
	runtime.states[container.ID] = runtime.containerFor(container.ID)
	runtime.containers = append(runtime.containers, container)
	return container, nil
}

func (runtime *fakeOCIRuntime) containerFor(id string) oci.ContainerState {
	if id == "proxy-id" {
		return runtime.proxyState
	}
	return runtime.containerState
}

func (runtime *fakeOCIRuntime) StartContainer(_ context.Context, id string) error {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	runtime.started = append(runtime.started, id)
	return runtime.startErr
}

func (runtime *fakeOCIRuntime) InspectContainer(_ context.Context, id string) (oci.ContainerState, error) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	runtime.inspected = append(runtime.inspected, id)
	if id == "proxy-id" {
		return runtime.proxyState, runtime.inspectErr
	}
	return runtime.containerState, runtime.inspectErr
}

func (runtime *fakeOCIRuntime) StopContainer(_ context.Context, id string, _ time.Duration) error {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	runtime.stopped = append(runtime.stopped, id)
	return runtime.stopErr
}

func (runtime *fakeOCIRuntime) RemoveContainer(_ context.Context, id string) error {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	runtime.removed = append(runtime.removed, id)
	return runtime.removeErr
}

func (runtime *fakeOCIRuntime) ContainerCleanupInfo() (string, oci.Backend, bool) {
	return "/usr/bin/podman", oci.BackendPodman, true
}

var _ oci.Runtime = (*fakeOCIRuntime)(nil)

var errFakeRuntime = errors.New("fake runtime error")
