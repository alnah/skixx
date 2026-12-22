//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package oci

import (
	"context"
	"errors"
	"testing"

	"github.com/alnah/skixx/internal/tools"
)

func TestSelectAndBackendResolutionErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Select(ctx, Config{}); err == nil {
		t.Fatal("Select(canceled) error = nil, want error")
	}

	cases := []struct {
		backend  Backend
		platform string
		ok       bool
	}{
		{backend: BackendAuto, platform: "linux", ok: true},
		{backend: BackendAuto, platform: "darwin", ok: true},
		{backend: BackendAuto, platform: "windows", ok: true},
		{backend: BackendAuto, platform: "plan9"},
		{backend: BackendPodman, platform: "linux", ok: true},
		{backend: BackendPodman, platform: "darwin"},
		{backend: BackendDocker, platform: "linux", ok: true},
		{backend: BackendDocker, platform: "plan9"},
		{backend: Backend("unknown"), platform: "linux"},
	}
	for _, tc := range cases {
		_, err := selectBackend(tc.backend, tc.platform)
		if (err == nil) != tc.ok {
			t.Errorf("selectBackend(%q, %q) error = %v, want ok=%v", tc.backend, tc.platform, err, tc.ok)
		}
	}

	if _, _, err := Select(context.Background(), Config{Platform: "plan9"}); !errors.Is(err, ErrBackendUnsupported) {
		t.Fatalf("Select(unsupported platform) error = %v, want ErrBackendUnsupported", err)
	}

	if path, err := resolvePath(Config{PodmanPath: "/podman"}, BackendPodman); err != nil || path != "/podman" {
		t.Fatalf("resolvePath(podman) = (%q, %v), want /podman", path, err)
	}
	if path, err := resolvePath(Config{DockerPath: "/docker"}, BackendDocker); err != nil || path != "/docker" {
		t.Fatalf("resolvePath(docker) = (%q, %v), want /docker", path, err)
	}
	if _, err := resolvePath(Config{}, Backend("invalid")); !errors.Is(err, ErrBackendUnsupported) {
		t.Fatalf("resolvePath(invalid) error = %v, want ErrBackendUnsupported", err)
	}
	if _, err := lookupPath(func(string) (string, error) { return "", nil }, "docker"); !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("lookupPath(empty) error = %v, want ErrBackendUnavailable", err)
	}
	if _, err := lookupPath(func(string) (string, error) { return "", errors.New("missing") }, "docker"); !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("lookupPath(error) error = %v, want ErrBackendUnavailable", err)
	}
}

func TestCLIRuntimeValidationBranches(t *testing.T) {
	runner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(`[]`)}, nil
	}}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{Backend: BackendPodman})
	ctx := context.Background()
	if err := runtime.RemoveNetwork(ctx, " "); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("RemoveNetwork(blank) error = %v, want ErrInvalidSpec", err)
	}
	if _, err := runtime.CreateContainer(ctx, ContainerSpec{}); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("CreateContainer(empty) error = %v, want ErrInvalidSpec", err)
	}
	if err := runtime.StartContainer(ctx, " "); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("StartContainer(blank) error = %v, want ErrInvalidSpec", err)
	}
	if _, err := runtime.InspectContainer(ctx, " "); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("InspectContainer(blank) error = %v, want ErrInvalidSpec", err)
	}
	if err := runtime.StopContainer(ctx, " ", 0); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("StopContainer(blank) error = %v, want ErrInvalidSpec", err)
	}
	if err := runtime.StopContainer(ctx, "id", -1); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("StopContainer(negative) error = %v, want ErrInvalidSpec", err)
	}
	if err := runtime.RemoveContainer(ctx, " "); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("RemoveContainer(blank) error = %v, want ErrInvalidSpec", err)
	}
	if _, err := runtime.Info(ctx); err != nil {
		t.Fatalf("Info() error = %v, want nil", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := runtime.Info(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Info(canceled) error = %v, want context.Canceled", err)
	}
	if _, err := runtime.EnsureNetwork(ctx, NetworkSpec{}); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("EnsureNetwork(empty) error = %v, want ErrInvalidSpec", err)
	}
	_, err := runCLI(canceled, runner, BackendPodman, "/podman")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("runCLI(canceled) error = %v, want context.Canceled", err)
	}
	if _, err := runCLI(ctx, runner, BackendPodman, " "); !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("runCLI(empty path) error = %v, want ErrBackendUnavailable", err)
	}
}

func TestParseHelpersCoverRemainingBranches(t *testing.T) {
	if firstMap(nil, nil) != nil {
		t.Fatal("firstMap(nil, nil) != nil, want nil")
	}
	if _, err := parseContainerList([]byte(`[[]]`)); err == nil {
		t.Fatal("parseContainerList(array element error) error = nil, want error")
	}
	if _, err := decodeFirstObject([]byte(`[invalid`)); err == nil {
		t.Fatal("decodeFirstObject(bad array) error = nil, want error")
	}
	if got := parsePortMap("not-a-map"); got != nil {
		t.Fatalf("parsePortMap(string) = %#v, want nil", got)
	}
	raw := map[string]any{"Names": []any{}, "Labels": map[string]any{"a": "1"}}
	if got := containerName(raw); got != "" {
		t.Fatalf("containerName(empty names) = %q, want empty", got)
	}
	if got := containerLabels(map[string]any{"Labels": "a=1"}); got["a"] != "1" {
		t.Fatalf("containerLabels(string) = %#v, want a=1", got)
	}
	if got := labelsValue(12); len(got) != 0 {
		t.Fatalf("labelsValue(number) = %#v, want empty", got)
	}
}

func TestEnsureNetworkConflictAndErrors(t *testing.T) {
	runner := &fakeRunner{handler: func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 1 && command.Args[0] == "network" && command.Args[1] == "inspect" {
			return tools.Result{Stdout: []byte(`{"Id":"net","Name":"","Labels":{"a":"b"},"Internal":false}`)}, nil
		}
		return tools.Result{}, nil
	}}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	network, err := runtime.EnsureNetwork(context.Background(), NetworkSpec{Name: "skixx", Internal: true, Labels: map[string]string{"a": "b"}})
	if !errors.Is(err, ErrNetworkConflict) {
		t.Fatalf("EnsureNetwork(internal mismatch) = (%#v, %v), want ErrNetworkConflict", network, err)
	}
	runner.handler = func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(`{"Id":"net","Name":"","Labels":{}}`)}, nil
	}
	network, err = runtime.EnsureNetwork(context.Background(), NetworkSpec{Name: "skixx"})
	if err != nil || network.Name != "skixx" {
		t.Fatalf("EnsureNetwork(empty name) = (%#v, %v), want spec name", network, err)
	}

	runner.handler = func(tools.Command) (tools.Result, error) {
		return tools.Result{Stderr: []byte("bind source path does not exist")}, errors.New("mount failed")
	}
	if _, err := runtime.CreateContainer(context.Background(), testContainerSpec()); !errors.Is(err, ErrMountUnavailable) {
		t.Fatalf("CreateContainer(mount error) error = %v, want ErrMountUnavailable", err)
	}
	runner.handler = func(tools.Command) (tools.Result, error) { return tools.Result{}, errors.New("inspect failed") }
	if _, err := runtime.InspectContainer(context.Background(), "id"); err == nil {
		t.Fatal("InspectContainer(runner error) error = nil, want error")
	}

	runner.handler = func(tools.Command) (tools.Result, error) { return tools.Result{Stdout: []byte("not json")}, nil }
	if _, _, err := runtime.inspectNetwork(context.Background(), "name"); err == nil {
		t.Fatal("inspectNetwork(parse error) error = nil, want error")
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	runner.handler = nil
	if _, _, err := runtime.inspectNetwork(canceled, "name"); !errors.Is(err, context.Canceled) {
		t.Fatalf("inspectNetwork(canceled) error = %v, want context.Canceled", err)
	}
}

func TestEnsureNetworkCreateErrorAndDefaultID(t *testing.T) {
	runner := &fakeRunner{handler: func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 1 && command.Args[0] == "network" && command.Args[1] == "inspect" {
			return tools.Result{Stderr: []byte("network not found")}, errors.New("not found")
		}
		return tools.Result{}, errors.New("create failed")
	}}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	if _, err := runtime.EnsureNetwork(context.Background(), NetworkSpec{Name: "skixx"}); err == nil {
		t.Fatal("EnsureNetwork(create error) error = nil, want error")
	}
	runner.handler = func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 1 && command.Args[0] == "network" && command.Args[1] == "inspect" {
			return tools.Result{Stderr: []byte("network not found")}, errors.New("not found")
		}
		return tools.Result{}, nil
	}
	network, err := runtime.EnsureNetwork(context.Background(), NetworkSpec{Name: "skixx"})
	if err != nil || network.ID != "skixx" {
		t.Fatalf("EnsureNetwork(empty create output) = (%#v, %v), want spec name ID", network, err)
	}
	runner.handler = func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte("[]"), Stderr: []byte("no such network")}, errors.New("not found")
	}
	if err := runtime.RemoveNetwork(context.Background(), "name"); err != nil {
		t.Fatalf("RemoveNetwork(not found) error = %v, want nil", err)
	}
}
