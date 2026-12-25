package oci

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/tools"
)

func TestEnsureNetworkReusesMatchingNetwork(t *testing.T) {
	runner := &fakeRunner{handler: func(command tools.Command) (tools.Result, error) {
		if command.Args[0] != "network" || command.Args[1] != "inspect" {
			t.Fatalf("unexpected command %v", command.Args)
		}
		return tools.Result{Stdout: []byte(
			`[{"Id":"network-id","Name":"skixx-internal","Internal":true,"Labels":{"skixx.managed":"true"}}]`,
		)}, nil
	}}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	network, err := runtime.EnsureNetwork(context.Background(), NetworkSpec{
		Name:     "skixx-internal",
		Internal: true,
		Labels:   map[string]string{"skixx.managed": "true"},
	})
	if err != nil {
		t.Fatalf("EnsureNetwork() error = %v", err)
	}
	if network.ID != "network-id" || network.Name != "skixx-internal" {
		t.Fatalf("EnsureNetwork() = %#v", network)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("EnsureNetwork() calls = %#v, want inspect only", runner.calls)
	}
}

func TestEnsureNetworkReusesPodmanLowercaseNetwork(t *testing.T) {
	runner := &fakeRunner{handler: func(command tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(
			`[{"id":"network-id","name":"skixx-internal","internal":true,"labels":{"skixx.managed":"true"}}]`,
		)}, nil
	}}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	network, err := runtime.EnsureNetwork(context.Background(), NetworkSpec{
		Name: "skixx-internal", Internal: true,
		Labels: map[string]string{"skixx.managed": "true"},
	})
	if err != nil {
		t.Fatalf("EnsureNetwork(podman lowercase) error = %v", err)
	}
	if network.ID != "network-id" || network.Name != "skixx-internal" {
		t.Fatalf("EnsureNetwork(podman lowercase) = %#v", network)
	}
}

func TestEnsureNetworkCreatesMissingInternalNetwork(t *testing.T) {
	runner := &fakeRunner{}
	runner.handler = func(command tools.Command) (tools.Result, error) {
		if command.Args[0] == "network" && command.Args[1] == "inspect" {
			return tools.Result{Stderr: []byte("no such network")}, errors.New("exit 1")
		}
		if command.Args[0] == "network" && command.Args[1] == "create" {
			return tools.Result{Stdout: []byte("created-id\n")}, nil
		}
		t.Fatalf("unexpected command %v", command.Args)
		return tools.Result{}, nil
	}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	network, err := runtime.EnsureNetwork(context.Background(), NetworkSpec{
		Name:     "skixx-internal",
		Internal: true,
		Labels:   map[string]string{"skixx.managed": "true"},
	})
	if err != nil {
		t.Fatalf("EnsureNetwork(create) error = %v", err)
	}
	if network.ID != "created-id" || network.Name != "skixx-internal" {
		t.Fatalf("EnsureNetwork(create) = %#v", network)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("EnsureNetwork(create) calls = %#v", runner.calls)
	}
	createArgs := strings.Join(runner.calls[1].Args, " ")
	if !strings.Contains(createArgs, "network create --internal --label skixx.managed=true skixx-internal") {
		t.Fatalf("network create args = %q", createArgs)
	}
}

func TestEnsureNetworkRejectsConflictsAndErrors(t *testing.T) {
	runner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(
			`[{"Id":"network-id","Name":"skixx-internal","Labels":{"skixx.managed":"false"}}]`,
		)}, nil
	}}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	_, err := runtime.EnsureNetwork(context.Background(), NetworkSpec{
		Name:   "skixx-internal",
		Labels: map[string]string{"skixx.managed": "true"},
	})
	if !errors.Is(err, ErrNetworkConflict) {
		t.Fatalf("EnsureNetwork(mismatch) error = %v, want ErrNetworkConflict", err)
	}

	errorRunner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{Stderr: []byte("daemon unavailable")}, errors.New("boom")
	}}
	errorRuntime := newTestRuntime(t, BackendPodman, errorRunner, Info{})
	_, err = errorRuntime.EnsureNetwork(context.Background(), NetworkSpec{Name: "skixx-internal"})
	if !errors.Is(err, ErrCommandFailed) {
		t.Fatalf("EnsureNetwork(inspect error) error = %v, want ErrCommandFailed", err)
	}

	if _, err := runtime.EnsureNetwork(context.Background(), NetworkSpec{}); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("EnsureNetwork(empty) error = %v, want ErrInvalidSpec", err)
	}
}

func TestRemoveNetwork(t *testing.T) {
	runner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{Stderr: []byte("no such network")}, errors.New("exit")
	}}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	if err := runtime.RemoveNetwork(context.Background(), "missing"); err != nil {
		t.Fatalf("RemoveNetwork(missing) error = %v, want nil", err)
	}
	if err := runtime.RemoveNetwork(context.Background(), ""); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("RemoveNetwork(empty) error = %v, want ErrInvalidSpec", err)
	}

	errorRunner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{}, errors.New("boom")
	}}
	if err := newTestRuntime(t, BackendPodman, errorRunner, Info{}).RemoveNetwork(
		context.Background(), "network",
	); !errors.Is(err, ErrCommandFailed) {
		t.Fatalf("RemoveNetwork(error) error = %v, want ErrCommandFailed", err)
	}
}

func TestListContainers(t *testing.T) {
	listJSON := `[
		{"Id":"one","Names":["/one"],"Labels":"skixx.managed=true","State":"running"},
		{"ID":"two","Name":"/two","Config":{"Labels":{"skixx.managed":"true"}},"State":{"Running":true}}
	]`
	runner := &fakeRunner{handler: func(command tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(listJSON)}, nil
	}}
	runtime := newTestRuntime(t, BackendDocker, runner, Info{})
	selector := LabelSelector{"skixx.scope": "local", "skixx.managed": "true"}
	states, err := runtime.ListContainers(context.Background(), selector)
	if err != nil {
		t.Fatalf("ListContainers() error = %v", err)
	}
	if len(states) != 2 || states[0].ID != "one" || states[1].ID != "two" {
		t.Fatalf("ListContainers() = %#v", states)
	}
	if states[0].Labels["skixx.managed"] != "true" || !states[0].Running || !states[1].Running {
		t.Fatalf("ListContainers() states = %#v", states)
	}
	args := strings.Join(runner.lastArgs(), " ")
	if !strings.Contains(args, "--filter label=skixx.managed=true") ||
		!strings.Contains(args, "--filter label=skixx.scope=local") {
		t.Fatalf("ListContainers() args = %q", args)
	}
}

func TestParseContainerListTolerant(t *testing.T) {
	lines, err := parseContainerList([]byte("{\"Id\":\"one\"}\n{\"Id\":\"two\"}\n"))
	if err != nil || len(lines) != 2 {
		t.Fatalf("parseContainerList(lines) = %#v, %v", lines, err)
	}
	empty, err := parseContainerList(nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("parseContainerList(empty) = %#v, %v", empty, err)
	}
	for _, invalid := range [][]byte{[]byte("{"), []byte("[")} {
		if _, err := parseContainerList(invalid); !errors.Is(err, ErrInvalidOutput) {
			t.Fatalf("parseContainerList(%q) error = %v, want ErrInvalidOutput", invalid, err)
		}
	}
}

func TestInspectContainerTolerant(t *testing.T) {
	inspectJSON := `[{
		"Id":"container-id",
		"Name":"/skixx-browser",
		"Config":{"Labels":{"skixx.managed":"true"}},
		"State":{"Running":true,"StartedAt":"2026-12-09T10:00:00Z"},
		"HostConfig":{"PortBindings":{"9222/tcp":[{"HostIp":"127.0.0.1","HostPort":"12345"}]}},
		"NetworkSettings":{"Ports":{"9222/tcp":[{"HostIp":"127.0.0.1","HostPort":"12345"}]}}
	}]`
	runner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(inspectJSON)}, nil
	}}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	state, err := runtime.InspectContainer(context.Background(), "container-id")
	if err != nil {
		t.Fatalf("InspectContainer() error = %v", err)
	}
	if state.ID != "container-id" || state.Name != "skixx-browser" || !state.Running {
		t.Fatalf("InspectContainer() = %#v", state)
	}
	if len(state.Ports) != 1 || state.Ports[0].HostPort != 12345 || state.Ports[0].ContainerPort != 9222 {
		t.Fatalf("InspectContainer() ports = %#v", state.Ports)
	}
	if state.Labels["skixx.managed"] != "true" || state.StartedAt.IsZero() {
		t.Fatalf("InspectContainer() labels/started = %#v", state)
	}

	missing, err := parseContainerState([]byte(`{"Id":"bare"}`))
	if err != nil || missing.ID != "bare" || missing.Running {
		t.Fatalf("parseContainerState(bare) = %#v, %v", missing, err)
	}
	if _, err := parseContainerState([]byte("[]")); !errors.Is(err, ErrInvalidOutput) {
		t.Fatalf("parseContainerState(empty array) error = %v, want ErrInvalidOutput", err)
	}
	if _, err := runtime.InspectContainer(context.Background(), ""); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("InspectContainer(empty) error = %v, want ErrInvalidSpec", err)
	}
}

func TestContainerLifecycleCommands(t *testing.T) {
	runner := &fakeRunner{}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	if err := runtime.StartContainer(context.Background(), "id"); err != nil {
		t.Fatalf("StartContainer() error = %v", err)
	}
	if err := runtime.StopContainer(context.Background(), "id", 10*time.Second); err != nil {
		t.Fatalf("StopContainer() error = %v", err)
	}
	if err := runtime.StopContainer(context.Background(), "id", 500*time.Millisecond); err != nil {
		t.Fatalf("StopContainer(subsecond) error = %v", err)
	}
	if err := runtime.StopContainer(context.Background(), "id", 0); err != nil {
		t.Fatalf("StopContainer(zero) error = %v", err)
	}
	if err := runtime.StopContainer(context.Background(), "id", -time.Second); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("StopContainer(negative) error = %v, want ErrInvalidSpec", err)
	}
	if err := runtime.StartContainer(context.Background(), ""); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("StartContainer(empty) error = %v, want ErrInvalidSpec", err)
	}

	if !strings.Contains(strings.Join(runner.calls[0].Args, " "), "start id") {
		t.Fatalf("start args = %#v", runner.calls[0].Args)
	}
	if !strings.Contains(strings.Join(runner.calls[1].Args, " "), "stop --time 10 id") {
		t.Fatalf("stop args = %#v", runner.calls[1].Args)
	}
	if !strings.Contains(strings.Join(runner.calls[2].Args, " "), "stop --time 1 id") {
		t.Fatalf("stop subsecond args = %#v", runner.calls[2].Args)
	}
	if !strings.Contains(strings.Join(runner.calls[3].Args, " "), "stop id") {
		t.Fatalf("stop zero args = %#v", runner.calls[3].Args)
	}

	if err := runtime.RemoveContainer(context.Background(), "id"); err != nil {
		t.Fatalf("RemoveContainer() error = %v", err)
	}
	if err := runtime.RemoveContainer(context.Background(), ""); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("RemoveContainer(empty) error = %v, want ErrInvalidSpec", err)
	}
}

func TestRemoveContainerMissingIsIdempotent(t *testing.T) {
	runner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{Stderr: []byte("No such container")}, errors.New("exit")
	}}
	runtime := newTestRuntime(t, BackendDocker, runner, Info{})
	if err := runtime.RemoveContainer(context.Background(), "missing"); err != nil {
		t.Fatalf("RemoveContainer(missing) error = %v, want nil", err)
	}
}

func TestCommandErrorsAndCanceledContext(t *testing.T) {
	runner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{}, errors.New("boom")
	}}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	if _, err := runtime.ListContainers(context.Background(), nil); !errors.Is(err, ErrCommandFailed) {
		t.Fatalf("ListContainers(error) error = %v, want ErrCommandFailed", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runtime.CreateContainer(ctx, testContainerSpec()); !errors.Is(err, context.Canceled) {
		t.Fatalf("CreateContainer(canceled) error = %v, want context.Canceled", err)
	}
}

func TestCLIRuntimeReportsCleanupCommand(t *testing.T) {
	runtime := newTestRuntime(t, BackendDocker, &fakeRunner{}, Info{})
	path, backend, ok := runtime.ContainerCleanupInfo()
	if !ok || path != "/usr/bin/docker" || backend != BackendDocker {
		t.Fatalf("ContainerCleanupInfo() = (%q, %q, %v), want docker path and backend", path, backend, ok)
	}
	var missing *cliRuntime
	if _, _, ok := missing.ContainerCleanupInfo(); ok {
		t.Fatal("nil runtime ContainerCleanupInfo() ok = true, want false")
	}
}
