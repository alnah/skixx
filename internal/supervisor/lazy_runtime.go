package supervisor

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

// lazyOCIRuntime implements oci.Runtime by forwarding every call to the runtime
// selected on demand.
var _ oci.Runtime = (*lazyOCIRuntime)(nil)

// lazyOCIRuntime defers container runtime selection until the first browser
// command. A failed selection is cached and reported as
// ErrBrowserIsolationUnavailable, so the daemon keeps serving health while
// browser commands fail with an actionable isolation error.
type lazyOCIRuntime struct {
	mu            sync.Mutex
	selectRuntime func(context.Context, oci.Config) (oci.Runtime, oci.Info, error)
	config        oci.Config
	runtime       oci.Runtime
	err           error
}

// Select resolves the container runtime once and caches the outcome. It is safe
// for concurrent use, and concurrent callers serialize on the first selection.
// A context error is not cached, so a canceled first command does not poison
// later ones.
func (runtime *lazyOCIRuntime) Select(ctx context.Context) (oci.Runtime, error) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if runtime.runtime != nil {
		return runtime.runtime, nil
	}
	if runtime.err != nil && !isContextError(runtime.err) {
		return nil, runtime.err
	}

	selected, _, err := runtime.selectRuntime(ctx, runtime.config)
	if err != nil {
		selectionErr := fmt.Errorf("%w: %w", ErrBrowserIsolationUnavailable, err)
		if isContextError(err) {
			return nil, selectionErr
		}
		runtime.err = selectionErr
		return nil, runtime.err
	}
	runtime.runtime = selected
	return selected, nil
}

// isContextError reports whether err wraps a canceled or expired context.
func isContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// resolve returns the selected runtime or the cached selection error.
func (runtime *lazyOCIRuntime) resolve(ctx context.Context) (oci.Runtime, error) {
	selected, err := runtime.Select(ctx)
	if err != nil {
		return nil, err
	}
	if selected == nil {
		return nil, fmt.Errorf("%w: container runtime is nil", ErrBrowserIsolationUnavailable)
	}
	return selected, nil
}

// ContainerCleanupInfo reports the selected runtime cleanup CLI once selected.
func (runtime *lazyOCIRuntime) ContainerCleanupInfo() (string, oci.Backend, bool) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	provider, ok := runtime.runtime.(oci.CleanupProvider)
	if !ok {
		return "", "", false
	}
	return provider.ContainerCleanupInfo()
}

func (runtime *lazyOCIRuntime) Info(ctx context.Context) (oci.Info, error) {
	selected, err := runtime.resolve(ctx)
	if err != nil {
		return oci.Info{}, err
	}
	return selected.Info(ctx)
}

func (runtime *lazyOCIRuntime) EnsureNetwork(
	ctx context.Context,
	spec oci.NetworkSpec,
) (oci.Network, error) {
	selected, err := runtime.resolve(ctx)
	if err != nil {
		return oci.Network{}, err
	}
	return selected.EnsureNetwork(ctx, spec)
}

func (runtime *lazyOCIRuntime) RemoveNetwork(ctx context.Context, name string) error {
	selected, err := runtime.resolve(ctx)
	if err != nil {
		return err
	}
	return selected.RemoveNetwork(ctx, name)
}

func (runtime *lazyOCIRuntime) ListContainers(
	ctx context.Context,
	selector oci.LabelSelector,
) ([]oci.ContainerState, error) {
	selected, err := runtime.resolve(ctx)
	if err != nil {
		return nil, err
	}
	return selected.ListContainers(ctx, selector)
}

func (runtime *lazyOCIRuntime) CreateContainer(
	ctx context.Context,
	spec oci.ContainerSpec,
) (oci.Container, error) {
	selected, err := runtime.resolve(ctx)
	if err != nil {
		return oci.Container{}, err
	}
	return selected.CreateContainer(ctx, spec)
}

func (runtime *lazyOCIRuntime) StartContainer(ctx context.Context, id string) error {
	selected, err := runtime.resolve(ctx)
	if err != nil {
		return err
	}
	return selected.StartContainer(ctx, id)
}

func (runtime *lazyOCIRuntime) InspectContainer(
	ctx context.Context,
	id string,
) (oci.ContainerState, error) {
	selected, err := runtime.resolve(ctx)
	if err != nil {
		return oci.ContainerState{}, err
	}
	return selected.InspectContainer(ctx, id)
}

func (runtime *lazyOCIRuntime) StopContainer(
	ctx context.Context,
	id string,
	timeout time.Duration,
) error {
	selected, err := runtime.resolve(ctx)
	if err != nil {
		return err
	}
	return selected.StopContainer(ctx, id, timeout)
}

func (runtime *lazyOCIRuntime) RemoveContainer(ctx context.Context, id string) error {
	selected, err := runtime.resolve(ctx)
	if err != nil {
		return err
	}
	return selected.RemoveContainer(ctx, id)
}
