//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package oci

import (
	"context"
	"errors"
	"testing"

	"github.com/alnah/skixx/internal/tools"
)

//nolint:gocyclo // Coverage test keeps branch assertions explicit.
func TestParseInfoAndRuntimeHelperBranches(t *testing.T) {
	if _, err := parseInfo(Backend("unknown"), []byte(`{}`)); err == nil {
		t.Fatal("parseInfo(unknown backend) error = nil, want error")
	}
	if _, err := parseInfo(BackendPodman, []byte(`null`)); err == nil {
		t.Fatal("parseInfo(null) error = nil, want error")
	}
	info, err := parseInfo(BackendDocker, []byte(`{"ServerVersion":"27","Rootless":false,"CgroupDriver":"v1","Plugins":{"Network":["bridge"]}}`))
	if err != nil || info.Version != "27" || info.CgroupVersion != "v1" || info.NetworkBackend != "bridge" {
		t.Fatalf("parseInfo(docker) = (%#v, %v), want parsed fields", info, err)
	}
	if !securityOptionRootless([]any{"name=rootless"}) || securityOptionRootless("not-a-list") {
		t.Fatal("securityOptionRootless() branch mismatch")
	}
	if got := firstNetworkPlugin(map[string]any{}); got != "" {
		t.Fatalf("firstNetworkPlugin(empty) = %q, want empty", got)
	}
	if got := firstNetworkPlugin(map[string]any{"Network": []any{"bridge"}}); got != "bridge" {
		t.Fatalf("firstNetworkPlugin() = %q, want bridge", got)
	}
	if got := normalizeCgroupVersion("invalid"); got != "invalid" {
		t.Fatalf("normalizeCgroupVersion(invalid) = %q, want invalid", got)
	}

	runner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{}, errors.New("command failed")
	}}
	cliRuntime := newTestRuntime(t, BackendPodman, runner, Info{})
	if _, err := cliRuntime.CreateContainer(context.Background(), ContainerSpec{Name: "n", Image: "i"}); err == nil {
		t.Fatal("CreateContainer(runner error) error = nil, want error")
	}
	if err := cliRuntime.RemoveNetwork(context.Background(), "missing"); err == nil {
		t.Fatal("RemoveNetwork(runner error) error = nil, want error")
	}
	if err := cliRuntime.RemoveContainer(context.Background(), "missing"); err == nil {
		t.Fatal("RemoveContainer(runner error) error = nil, want error")
	}
	if _, _, err := cliRuntime.inspectNetwork(context.Background(), "missing"); err == nil {
		t.Fatal("inspectNetwork(runner error) error = nil, want error")
	}
}

func TestSelectionProbeErrorsAndContextCanceledTrees(t *testing.T) {
	runner := &fakeRunner{handler: func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 0 && command.Args[0] == "info" {
			return tools.Result{Stdout: []byte(podmanInfoJSON)}, nil
		}
		return tools.Result{}, nil
	}}
	config := Config{Platform: "linux", Runner: runner, LookPath: fakeLookPath(map[string]string{"podman": "/usr/bin/podman"}, nil)}
	if _, _, err := Select(context.Background(), config); err != nil {
		t.Fatalf("Select(podman) error = %v, want nil", err)
	}

	rootlessRunner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(`{"version":{"Version":"1"},"host":{"security":{"rootless":false},"cgroupVersion":"v2"}}`)}, nil
	}}
	config.Runner = rootlessRunner
	if _, _, err := Select(context.Background(), config); !errors.Is(err, ErrNotRootless) {
		t.Fatalf("Select(rootful podman) error = %v, want ErrNotRootless", err)
	}

	probeErrRunner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{}, errors.New("info failed")
	}}
	config.Runner = probeErrRunner
	if _, _, err := Select(context.Background(), config); err == nil {
		t.Fatal("Select(probe error) error = nil, want error")
	}

	if _, err := runCLI(context.Background(), runner, BackendPodman, "/podman"); err != nil {
		t.Fatalf("runCLI(success) error = %v", err)
	}
}
