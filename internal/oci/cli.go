package oci

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/tools"
)

const (
	commandOutputBytes = 1 << 20
	commandErrorBytes  = 64 << 10
)

type cliRuntime struct {
	backend  Backend
	path     string
	runner   tools.Runner
	info     Info
	platform string
}

func newCLIRuntime(backend Backend, path string, runner tools.Runner, info Info) *cliRuntime {
	return &cliRuntime{
		backend: backend, path: path, runner: runner, info: info,
		platform: runtime.GOOS,
	}
}

// Info reports the probed runtime identity without another CLI call.
func (runtime *cliRuntime) Info(ctx context.Context) (Info, error) {
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	return runtime.info, nil
}

// ContainerCleanupInfo reports the runtime CLI used by the process guard.
func (runtime *cliRuntime) ContainerCleanupInfo() (string, Backend, bool) {
	if runtime == nil || strings.TrimSpace(runtime.path) == "" {
		return "", "", false
	}
	return runtime.path, runtime.backend, true
}

// EnsureNetwork creates a network or reuses one with matching labels.
func (runtime *cliRuntime) EnsureNetwork(ctx context.Context, spec NetworkSpec) (Network, error) {
	if err := validateNetworkSpec(spec); err != nil {
		return Network{}, err
	}
	network, found, err := runtime.inspectNetwork(ctx, spec.Name)
	if err != nil {
		return Network{}, err
	}
	if found {
		if labelErr := matchLabels(spec.Labels, network.labels); labelErr != nil {
			return Network{}, labelErr
		}
		if network.internal != nil && *network.internal != spec.Internal {
			return Network{}, fmt.Errorf("%w: internal flag mismatch", ErrNetworkConflict)
		}
		name := network.name
		if name == "" {
			name = spec.Name
		}
		return Network{ID: network.id, Name: name}, nil
	}

	result, err := runtime.run(ctx, buildNetworkCreateArgs(spec)...)
	if err != nil {
		return Network{}, err
	}
	id := strings.TrimSpace(string(result.Stdout))
	if id == "" {
		id = spec.Name
	}
	return Network{ID: id, Name: spec.Name}, nil
}

// RemoveNetwork removes one network. Missing networks are already removed.
func (runtime *cliRuntime) RemoveNetwork(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%w: network name is empty", ErrInvalidSpec)
	}
	result, err := runtime.run(ctx, "network", "rm", name)
	if err != nil {
		if isNotFound(result, err) {
			return nil
		}
		return err
	}
	return nil
}

// ListContainers lists containers matching the label selector.
func (runtime *cliRuntime) ListContainers(ctx context.Context, selector LabelSelector) ([]ContainerState, error) {
	args := []string{"ps", "-a"}
	for _, key := range sortedKeys(selector) {
		args = append(args, "--filter", "label="+key+"="+selector[key])
	}
	args = append(args, "--format", "json")
	result, err := runtime.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	return parseContainerList(result.Stdout)
}

// CreateContainer creates one container from spec.
func (runtime *cliRuntime) CreateContainer(ctx context.Context, spec ContainerSpec) (Container, error) {
	args, err := runtime.buildCreateArgs(spec)
	if err != nil {
		return Container{}, err
	}
	result, err := runtime.run(ctx, args...)
	if err != nil {
		if isMountSourceUnavailable(result) {
			return Container{}, fmt.Errorf("%w: %w", ErrMountUnavailable, err)
		}
		return Container{}, err
	}
	id := strings.TrimSpace(string(result.Stdout))
	if id == "" {
		return Container{}, fmt.Errorf("%w: create returned no container ID", ErrInvalidOutput)
	}
	return Container{ID: id, Name: spec.Name}, nil
}

// StartContainer starts a created container.
func (runtime *cliRuntime) StartContainer(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: container ID is empty", ErrInvalidSpec)
	}
	_, err := runtime.run(ctx, "start", id)
	return err
}

// InspectContainer returns tolerant container state.
func (runtime *cliRuntime) InspectContainer(ctx context.Context, id string) (ContainerState, error) {
	if strings.TrimSpace(id) == "" {
		return ContainerState{}, fmt.Errorf("%w: container ID is empty", ErrInvalidSpec)
	}
	result, err := runtime.run(ctx, "container", "inspect", "--format", "json", id)
	if err != nil {
		return ContainerState{}, err
	}
	return parseContainerState(result.Stdout)
}

// StopContainer stops a container with a bounded timeout.
func (runtime *cliRuntime) StopContainer(ctx context.Context, id string, timeout time.Duration) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: container ID is empty", ErrInvalidSpec)
	}
	if timeout < 0 {
		return fmt.Errorf("%w: stop timeout must be non-negative", ErrInvalidSpec)
	}
	// Sub-second positive timeouts round up to one second, matching CLI granularity.
	args := []string{"stop"}
	if timeout > 0 {
		seconds := int(timeout / time.Second)
		if seconds == 0 {
			seconds = 1
		}
		args = append(args, "--time", strconv.Itoa(seconds))
	}
	args = append(args, id)
	_, err := runtime.run(ctx, args...)
	return err
}

// RemoveContainer removes one container. Missing containers are already removed.
func (runtime *cliRuntime) RemoveContainer(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: container ID is empty", ErrInvalidSpec)
	}
	result, err := runtime.run(ctx, "rm", id)
	if err != nil {
		if isNotFound(result, err) {
			return nil
		}
		return err
	}
	return nil
}

func (runtime *cliRuntime) run(ctx context.Context, args ...string) (tools.Result, error) {
	return runCLI(ctx, runtime.runner, runtime.backend, runtime.path, args...)
}

func runCLI(
	ctx context.Context,
	runner tools.Runner,
	backend Backend,
	path string,
	args ...string,
) (tools.Result, error) {
	if err := ctx.Err(); err != nil {
		return tools.Result{ExitCode: -1}, err
	}
	if strings.TrimSpace(path) == "" {
		return tools.Result{ExitCode: -1}, fmt.Errorf("%w: empty executable path", ErrBackendUnavailable)
	}
	result, err := runner.Run(ctx, tools.Command{
		Tool:             tools.ToolName(backend),
		Path:             path,
		Args:             args,
		StdoutLimitBytes: commandOutputBytes,
		StderrLimitBytes: commandErrorBytes,
	})
	if err != nil {
		return result, fmt.Errorf("%w: %w", ErrCommandFailed, err)
	}
	if result.ExitCode != 0 {
		return result, fmt.Errorf("%w: %s exited %d", ErrCommandFailed, backend, result.ExitCode)
	}
	return result, nil
}

func (runtime *cliRuntime) inspectNetwork(ctx context.Context, name string) (networkRecord, bool, error) {
	result, err := runCLI(
		ctx, runtime.runner, runtime.backend, runtime.path,
		"network", "inspect", "--format", "json", name,
	)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return networkRecord{}, false, err
		}
		if isNotFound(result, err) {
			return networkRecord{}, false, nil
		}
		return networkRecord{}, false, err
	}
	record, parseErr := parseNetwork(result.Stdout)
	if parseErr != nil {
		return networkRecord{}, false, parseErr
	}
	return record, true, nil
}

func isMountSourceUnavailable(result tools.Result) bool {
	text := strings.ToLower(string(result.Stderr) + " " + string(result.Stdout))
	return strings.Contains(text, "bind source path does not exist") ||
		strings.Contains(text, "mount source path does not exist")
}

func isNotFound(result tools.Result, err error) bool {
	text := strings.ToLower(string(result.Stderr) + " " + string(result.Stdout))
	if err != nil {
		text += " " + strings.ToLower(err.Error())
	}
	for _, marker := range []string{"no such", "not found", "does not exist", "no network with name"} {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}
