package oci_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/oci"
	"github.com/alnah/skixx/internal/tools"
)

const podmanInfo = `{"version":{"Version":"5.2.0"},"host":` +
	`{"security":{"rootless":true},"cgroupVersion":"v2","networkBackend":"netavark"}}`

const dockerInfo = `{"ServerVersion":"27","CgroupDriver":"v1","Plugins":{"Network":["bridge"]}}`

type ocRunner struct {
	handler func(tools.Command) (tools.Result, error)
}

func (runner *ocRunner) Run(ctx context.Context, command tools.Command) (tools.Result, error) {
	if err := ctx.Err(); err != nil {
		return tools.Result{}, err
	}
	return runner.handler(command)
}

func selectRuntime(
	t *testing.T,
	backend oci.Backend,
	platform string,
	infoJSON string,
	handler func(tools.Command) (tools.Result, error),
) oci.Runtime {
	t.Helper()
	config := oci.Config{
		Backend:  backend,
		Platform: platform,
		Runner: &ocRunner{handler: func(command tools.Command) (tools.Result, error) {
			if len(command.Args) > 0 && command.Args[0] == "info" {
				return tools.Result{Stdout: []byte(infoJSON)}, nil
			}
			if handler == nil {
				return tools.Result{}, nil
			}
			return handler(command)
		}},
	}
	if backend == oci.BackendPodman || (backend == "" && platform == "linux") {
		config.PodmanPath = "/usr/bin/podman"
	} else {
		config.DockerPath = "/usr/bin/docker"
	}
	runtime, _, err := oci.Select(context.Background(), config)
	if err != nil {
		t.Fatalf("Select() error = %v, want nil", err)
	}
	return runtime
}

func podmanRuntime(
	t *testing.T,
	handler func(tools.Command) (tools.Result, error),
) oci.Runtime {
	t.Helper()
	return selectRuntime(t, oci.BackendPodman, "linux", podmanInfo, handler)
}

func inspectWithStdout(t *testing.T, stdout string) (oci.ContainerState, error) {
	t.Helper()
	runtime := podmanRuntime(t, func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(stdout)}, nil
	})
	return runtime.InspectContainer(context.Background(), "id")
}

func TestSelectBackendResolutionMatrix(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := oci.Select(canceled, oci.Config{}); err == nil {
		t.Fatal("Select(canceled) error = nil, want error")
	}

	cases := []struct {
		backend  oci.Backend
		platform string
		info     string
		ok       bool
	}{
		{backend: oci.BackendAuto, platform: "linux", info: podmanInfo, ok: true},
		{backend: oci.BackendAuto, platform: "darwin", info: dockerInfo, ok: true},
		{backend: oci.BackendAuto, platform: "windows", info: dockerInfo, ok: true},
		{backend: oci.BackendAuto, platform: "plan9"},
		{backend: oci.BackendPodman, platform: "linux", info: podmanInfo, ok: true},
		{backend: oci.BackendPodman, platform: "darwin"},
		{backend: oci.BackendDocker, platform: "linux", info: dockerInfo, ok: true},
		{backend: oci.BackendDocker, platform: "plan9"},
		{backend: oci.Backend("unknown"), platform: "linux"},
	}
	for _, tc := range cases {
		t.Run(string(tc.backend)+"/"+tc.platform, func(t *testing.T) {
			runner := &ocRunner{handler: func(tools.Command) (tools.Result, error) {
				return tools.Result{Stdout: []byte(tc.info)}, nil
			}}
			config := oci.Config{Backend: tc.backend, Platform: tc.platform, Runner: runner}
			if tc.backend == oci.BackendPodman ||
				(tc.backend == oci.BackendAuto && tc.platform == "linux") {
				config.PodmanPath = "/usr/bin/podman"
			} else {
				config.DockerPath = "/usr/bin/docker"
			}
			_, _, err := oci.Select(context.Background(), config)
			if (err == nil) != tc.ok {
				t.Fatalf("Select(%q, %q) error = %v, want ok=%v", tc.backend, tc.platform, err, tc.ok)
			}
		})
	}
}

func TestSelectUnavailableBackends(t *testing.T) {
	if _, _, err := oci.Select(
		context.Background(),
		oci.Config{Platform: "plan9"},
	); !errors.Is(err, oci.ErrBackendUnsupported) {
		t.Fatalf("Select(unsupported platform) error = %v, want ErrBackendUnsupported", err)
	}
	emptyPath := oci.Config{Platform: "linux", LookPath: func(string) (string, error) {
		return "", nil
	}}
	if _, _, err := oci.Select(context.Background(), emptyPath); !errors.Is(err, oci.ErrBackendUnavailable) {
		t.Fatalf("Select(empty lookpath) error = %v, want ErrBackendUnavailable", err)
	}
	lookPathErr := oci.Config{Platform: "linux", LookPath: func(string) (string, error) {
		return "", errors.New("missing")
	}}
	if _, _, err := oci.Select(context.Background(), lookPathErr); !errors.Is(err, oci.ErrBackendUnavailable) {
		t.Fatalf("Select(lookpath error) error = %v, want ErrBackendUnavailable", err)
	}
}

func TestSelectDockerInfoBranches(t *testing.T) {
	docker := func(stdout string) (oci.Info, error) {
		_, info, err := oci.Select(context.Background(), oci.Config{
			Backend: oci.BackendDocker, Platform: "linux", DockerPath: "/docker",
			Runner: &ocRunner{handler: func(tools.Command) (tools.Result, error) {
				return tools.Result{Stdout: []byte(stdout)}, nil
			}},
		})
		return info, err
	}
	info, err := docker(`{"ServerVersion":"27","CgroupDriver":"v1","Rootless":true,` +
		`"Plugins":{"Network":["bridge"]}}`)
	if err != nil {
		t.Fatalf("Select(docker) error = %v", err)
	}
	if !info.Rootless || info.Version != "27" || info.CgroupVersion != "v1" ||
		info.NetworkBackend != "bridge" {
		t.Fatalf("Select(docker) info = %#v, want parsed fields", info)
	}
	info, err = docker(`{"Version":"2","CgroupVersion":"invalid",` +
		`"SecurityOptions":["name=rootless"],"Plugins":{}}`)
	if err != nil {
		t.Fatalf("Select(docker cgroup invalid) error = %v", err)
	}
	if !info.Rootless || info.CgroupVersion != "invalid" || info.NetworkBackend != "" {
		t.Fatalf("Select(docker cgroup invalid) info = %#v, want normalized fields", info)
	}
	info, err = docker(`{"ServerVersion":"27","SecurityOptions":"not-a-list"}`)
	if err != nil || info.Rootless {
		t.Fatalf("Select(docker non-list security) = (%#v, %v), want rootless false", info, err)
	}
	nullRunner := &ocRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(`null`)}, nil
	}}
	if _, _, err := oci.Select(context.Background(), oci.Config{
		Backend: oci.BackendPodman, Platform: "linux", PodmanPath: "/podman", Runner: nullRunner,
	}); err == nil {
		t.Fatal("Select(null info) error = nil, want error")
	}
}

func TestSelectPodmanInfoBranches(t *testing.T) {
	runner := &ocRunner{handler: func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 0 && command.Args[0] == "info" {
			return tools.Result{Stdout: []byte(podmanInfo)}, nil
		}
		return tools.Result{}, nil
	}}
	config := oci.Config{Platform: "linux", Runner: runner, LookPath: func(string) (string, error) {
		return "/usr/bin/podman", nil
	}}
	if _, _, err := oci.Select(context.Background(), config); err != nil {
		t.Fatalf("Select(podman) error = %v, want nil", err)
	}
	config.Runner = &ocRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(`{"version":{"Version":"1"},` +
			`"host":{"security":{"rootless":false},"cgroupVersion":"v2"}}`)}, nil
	}}
	if _, _, err := oci.Select(context.Background(), config); !errors.Is(err, oci.ErrNotRootless) {
		t.Fatalf("Select(rootful podman) error = %v, want ErrNotRootless", err)
	}
	config.Runner = &ocRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{}, errors.New("info failed")
	}}
	if _, _, err := oci.Select(context.Background(), config); err == nil {
		t.Fatal("Select(probe error) error = nil, want error")
	}
}

func TestRuntimeRejectsInvalidSpecs(t *testing.T) {
	runtime := podmanRuntime(t, nil)
	ctx := context.Background()
	if err := runtime.RemoveNetwork(ctx, " "); !errors.Is(err, oci.ErrInvalidSpec) {
		t.Fatalf("RemoveNetwork(blank) error = %v, want ErrInvalidSpec", err)
	}
	if _, err := runtime.CreateContainer(ctx, oci.ContainerSpec{}); !errors.Is(err, oci.ErrInvalidSpec) {
		t.Fatalf("CreateContainer(empty) error = %v, want ErrInvalidSpec", err)
	}
	if err := runtime.StartContainer(ctx, " "); !errors.Is(err, oci.ErrInvalidSpec) {
		t.Fatalf("StartContainer(blank) error = %v, want ErrInvalidSpec", err)
	}
	if _, err := runtime.InspectContainer(ctx, " "); !errors.Is(err, oci.ErrInvalidSpec) {
		t.Fatalf("InspectContainer(blank) error = %v, want ErrInvalidSpec", err)
	}
	if err := runtime.StopContainer(ctx, " ", 0); !errors.Is(err, oci.ErrInvalidSpec) {
		t.Fatalf("StopContainer(blank) error = %v, want ErrInvalidSpec", err)
	}
	if err := runtime.StopContainer(ctx, "id", -1); !errors.Is(err, oci.ErrInvalidSpec) {
		t.Fatalf("StopContainer(negative) error = %v, want ErrInvalidSpec", err)
	}
	if err := runtime.RemoveContainer(ctx, " "); !errors.Is(err, oci.ErrInvalidSpec) {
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
	if _, err := runtime.EnsureNetwork(ctx, oci.NetworkSpec{}); !errors.Is(err, oci.ErrInvalidSpec) {
		t.Fatalf("EnsureNetwork(empty) error = %v, want ErrInvalidSpec", err)
	}
}

func TestRuntimePropagatesCommandErrors(t *testing.T) {
	runtime := podmanRuntime(t, func(tools.Command) (tools.Result, error) {
		return tools.Result{}, errors.New("command failed")
	})
	ctx := context.Background()
	if _, err := runtime.CreateContainer(ctx, oci.ContainerSpec{Name: "n", Image: "i"}); err == nil {
		t.Fatal("CreateContainer(runner error) error = nil, want error")
	}
	if err := runtime.RemoveNetwork(ctx, "missing"); err == nil {
		t.Fatal("RemoveNetwork(runner error) error = nil, want error")
	}
	if err := runtime.RemoveContainer(ctx, "missing"); err == nil {
		t.Fatal("RemoveContainer(runner error) error = nil, want error")
	}
	if _, err := runtime.InspectContainer(ctx, "id"); err == nil {
		t.Fatal("InspectContainer(runner error) error = nil, want error")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := runtime.RemoveNetwork(canceled, "name"); !errors.Is(err, context.Canceled) {
		t.Fatalf("RemoveNetwork(canceled) error = %v, want context.Canceled", err)
	}
}

func TestEnsureNetworkConflictAndMountError(t *testing.T) {
	runtime := podmanRuntime(t, func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 1 && command.Args[0] == "network" && command.Args[1] == "inspect" {
			stdout := `{"Id":"net","Name":"","Labels":{"a":"b"},"Internal":false}`
			return tools.Result{Stdout: []byte(stdout)}, nil
		}
		return tools.Result{Stderr: []byte("bind source path does not exist")}, errors.New("mount failed")
	})
	_, err := runtime.EnsureNetwork(context.Background(), oci.NetworkSpec{
		Name: "skixx", Internal: true, Labels: map[string]string{"a": "b"},
	})
	if !errors.Is(err, oci.ErrNetworkConflict) {
		t.Fatalf("EnsureNetwork(internal mismatch) = %v, want ErrNetworkConflict", err)
	}
	spec := oci.ContainerSpec{Name: "n", Image: "i"}
	if _, err := runtime.CreateContainer(context.Background(), spec); !errors.Is(err, oci.ErrMountUnavailable) {
		t.Fatalf("CreateContainer(mount error) error = %v, want ErrMountUnavailable", err)
	}
}

func TestEnsureNetworkCreateAndRemoveBranches(t *testing.T) {
	emptyName := podmanRuntime(t, func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 1 && command.Args[0] == "network" && command.Args[1] == "inspect" {
			return tools.Result{Stdout: []byte(`{"Id":"net","Name":"","Labels":{}}`)}, nil
		}
		return tools.Result{}, nil
	})
	network, err := emptyName.EnsureNetwork(context.Background(), oci.NetworkSpec{Name: "skixx"})
	if err != nil || network.Name != "skixx" {
		t.Fatalf("EnsureNetwork(empty name) = (%#v, %v), want spec name", network, err)
	}

	createEmpty := podmanRuntime(t, func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 1 && command.Args[0] == "network" && command.Args[1] == "inspect" {
			return tools.Result{Stderr: []byte("network not found")}, errors.New("not found")
		}
		return tools.Result{}, nil
	})
	network, err = createEmpty.EnsureNetwork(context.Background(), oci.NetworkSpec{Name: "skixx"})
	if err != nil || network.ID != "skixx" {
		t.Fatalf("EnsureNetwork(empty create output) = (%#v, %v), want spec name ID", network, err)
	}
	removeNotFound := podmanRuntime(t, func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte("[]"), Stderr: []byte("no such network")}, errors.New("not found")
	})
	if err := removeNotFound.RemoveNetwork(context.Background(), "name"); err != nil {
		t.Fatalf("RemoveNetwork(not found) error = %v, want nil", err)
	}
}

func TestEnsureNetworkErrorAndCanceledBranches(t *testing.T) {
	notFound := podmanRuntime(t, func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 1 && command.Args[0] == "network" && command.Args[1] == "inspect" {
			return tools.Result{}, nil
		}
		return tools.Result{Stderr: []byte("network not found")}, errors.New("not found")
	})
	if _, err := notFound.EnsureNetwork(context.Background(), oci.NetworkSpec{Name: "skixx"}); err == nil {
		t.Fatal("EnsureNetwork(create error) error = nil, want error")
	}

	parseErr := podmanRuntime(t, func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 1 && command.Args[0] == "network" && command.Args[1] == "inspect" {
			return tools.Result{Stdout: []byte("not json")}, nil
		}
		return tools.Result{Stdout: []byte("not json")}, nil
	})
	if _, err := parseErr.EnsureNetwork(context.Background(), oci.NetworkSpec{Name: "skixx"}); err == nil {
		t.Fatal("EnsureNetwork(parse error) error = nil, want error")
	}
	if _, err := parseErr.InspectContainer(context.Background(), "id"); err == nil {
		t.Fatal("InspectContainer(parse error) error = nil, want error")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := parseErr.EnsureNetwork(ctx, oci.NetworkSpec{Name: "skixx"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("EnsureNetwork(canceled) error = %v, want context.Canceled", err)
	}
}

func TestNetworkInspectParsingViaPublicRuntime(t *testing.T) {
	networkCases := []struct {
		name string
		json string
		spec oci.NetworkSpec
		want oci.Network
	}{
		{
			name: "object with labels and internal",
			json: `{"Id":"net1","Name":"skixx","Labels":{"a":"b"},"Internal":true}`,
			spec: oci.NetworkSpec{Name: "skixx", Labels: map[string]string{"a": "b"}, Internal: true},
			want: oci.Network{ID: "net1", Name: "skixx"},
		},
		{
			name: "array lowercase and string labels",
			json: `[{"id":"net2","name":"other","labels":"env=test,bad,=ignored","internal":false}]`,
			spec: oci.NetworkSpec{Name: "skixx", Labels: map[string]string{"env": "test"}},
			want: oci.Network{ID: "net2", Name: "other"},
		},
		{
			name: "missing labels",
			json: `{"Id":"net3","Name":"skixx"}`,
			spec: oci.NetworkSpec{Name: "skixx"},
			want: oci.Network{ID: "net3", Name: "skixx"},
		},
	}
	for _, tc := range networkCases {
		t.Run(tc.name, func(t *testing.T) {
			runtime := podmanRuntime(t, func(command tools.Command) (tools.Result, error) {
				if len(command.Args) > 1 &&
					command.Args[0] == "network" && command.Args[1] == "inspect" {
					return tools.Result{Stdout: []byte(tc.json)}, nil
				}
				return tools.Result{}, nil
			})
			got, err := runtime.EnsureNetwork(context.Background(), tc.spec)
			if err != nil || got != tc.want {
				t.Fatalf("EnsureNetwork() = (%#v, %v), want %#v", got, err, tc.want)
			}
		})
	}
}

func TestContainerInspectParsingViaPublicRuntime(t *testing.T) {
	stateJSON := `{"Id":"c1","Name":"/browser",` +
		`"Labels":"role=browser,profile=work","Config":{"Labels":{"nested":"yes"}},` +
		`"State":{"Running":true,"StartedAt":"2026-12-21T10:00:00Z"},` +
		`"HostConfig":{"PortBindings":` +
		`{"9222/tcp":[{"HostIp":"127.0.0.1","HostPort":"1234"}]}},` +
		`"NetworkSettings":{"Ports":{"9222/tcp":[{"HostIp":"127.0.0.1","HostPort":"1234"}],` +
		`"443":[{"HostIP":"127.0.0.1","HostPort":"8443"}]}}}`
	runtime := podmanRuntime(t, func(command tools.Command) (tools.Result, error) {
		if len(command.Args) > 1 && command.Args[0] == "ps" {
			return tools.Result{Stdout: []byte(`[{"Id":"a"},{"Id":"b"}]`)}, nil
		}
		return tools.Result{Stdout: []byte(stateJSON)}, nil
	})
	state, err := runtime.InspectContainer(context.Background(), "c1")
	if err != nil {
		t.Fatalf("InspectContainer() error = %v", err)
	}
	wantStart := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	if state.ID != "c1" || state.Name != "browser" || !state.Running ||
		!state.StartedAt.Equal(wantStart) {
		t.Fatalf("InspectContainer() = %#v, want parsed fields", state)
	}
	if state.Labels["nested"] != "yes" {
		t.Fatalf("InspectContainer().Labels = %#v, want nested label", state.Labels)
	}
	if len(state.Ports) != 2 {
		t.Fatalf("InspectContainer().Ports = %#v, want two deduplicated ports", state.Ports)
	}

	for _, raw := range rangeNames() {
		_, err := inspectWithStdout(t, raw)
		if err != nil {
			t.Fatalf("InspectContainer(%q) error = %v, want nil", raw, err)
		}
	}
	for _, raw := range []string{"[]", "null", "not json", "[invalid"} {
		if _, err := inspectWithStdout(t, raw); err == nil {
			t.Fatalf("InspectContainer(%q) error = nil, want error", raw)
		}
	}
}

func rangeNames() []string {
	return []string{
		`{"Id":"x","State":"running","Names":["/one","/two"]}`,
		`{"Id":"x","State":"stopped","Names":"/single"}`,
	}
}

func TestContainerListParsingViaPublicRuntime(t *testing.T) {
	listCases := []struct {
		name      string
		stdout    string
		wantCount int
		wantErr   bool
	}{
		{name: "array", stdout: `[{"Id":"a"},{"Id":"b"}]`, wantCount: 2},
		{name: "lines", stdout: "{\"Id\":\"a\"}\n\n{\"Id\":\"b\"}\n", wantCount: 2},
		{name: "blank", stdout: "  ", wantCount: 0},
		{name: "bad line", stdout: "{} junk", wantErr: true},
		{name: "bad array element", stdout: `[[]]`, wantErr: true},
		{name: "bad array", stdout: `[invalid`, wantErr: true},
	}
	for _, tc := range listCases {
		t.Run("list/"+tc.name, func(t *testing.T) {
			runtime := podmanRuntime(t, func(tools.Command) (tools.Result, error) {
				return tools.Result{Stdout: []byte(tc.stdout)}, nil
			})
			states, err := runtime.ListContainers(context.Background(), oci.LabelSelector{})
			if (err != nil) != tc.wantErr {
				t.Fatalf("ListContainers() error = %v, wantErr=%v", err, tc.wantErr)
			}
			if err == nil && len(states) != tc.wantCount {
				t.Fatalf("ListContainers() len = %d, want %d", len(states), tc.wantCount)
			}
		})
	}
}

func TestContainerPortParsingViaPublicRuntime(t *testing.T) {
	portsJSON := `{"HostConfig":{"PortBindings":{"bad":[],"80":"not-list",` +
		`"443/tcp":[{"HostIp":"127.0.0.1","HostPort":"8443"},"not-map"]}}}`
	portsState, err := inspectWithStdout(t, portsJSON)
	if err != nil || len(portsState.Ports) != 1 || portsState.Ports[0].ContainerPort != 443 ||
		portsState.Ports[0].HostPort != 8443 || portsState.Ports[0].Protocol != "tcp" {
		t.Fatalf("InspectContainer(ports) = (%#v, %v), want one 443/tcp binding", portsState, err)
	}
	nonMapJSON := `{"HostConfig":{"PortBindings":"not-a-map"},` +
		`"State":{"StartedAt":"invalid"}}`
	nonMapState, err := inspectWithStdout(t, nonMapJSON)
	if err != nil || len(nonMapState.Ports) != 0 || !nonMapState.StartedAt.IsZero() {
		t.Fatalf("InspectContainer(non-map/invalid time) = (%#v, %v), want zero", nonMapState, err)
	}
}

func TestContainerPortSortingViaPublicRuntime(t *testing.T) {
	sortJSON := `{"HostConfig":{"PortBindings":{"80/tcp":` +
		`[{"HostIp":"b","HostPort":"2"},{"HostIp":"a","HostPort":"3"},` +
		`{"HostIp":"a","HostPort":"1"}],"80/udp":[{"HostIp":"a","HostPort":"1"}]}}}`
	sortedState, err := inspectWithStdout(t, sortJSON)
	if err != nil || len(sortedState.Ports) != 4 {
		t.Fatalf("InspectContainer(sorted ports) = (%#v, %v), want 4 bindings", sortedState, err)
	}
	got := sortedState.Ports
	if got[0].Protocol != "tcp" || got[0].HostIP != "a" || got[0].HostPort != 1 ||
		got[1].HostPort != 3 || got[2].HostIP != "b" || got[3].Protocol != "udp" {
		t.Fatalf("InspectContainer(sorted ports) = %#v, want sorted bindings", got)
	}
}

func TestContainerLabelParsingViaPublicRuntime(t *testing.T) {
	labelRuntime := podmanRuntime(t, func(command tools.Command) (tools.Result, error) {
		if command.Args[0] == "ps" {
			return tools.Result{Stdout: []byte(`[{"Id":"c1","Labels":"a=1"}]`)}, nil
		}
		if strings.Contains(strings.Join(command.Args, " "), "c1") {
			return tools.Result{Stdout: []byte(
				`{"Id":"c1","Names":[],"Labels":12,"State":{"Running":true,"StartedAt":""}}`,
			)}, nil
		}
		return tools.Result{}, nil
	})
	labeled, err := labelRuntime.InspectContainer(context.Background(), "c1")
	if err != nil || labeled.Name != "" || len(labeled.Labels) != 0 ||
		!labeled.Running || !labeled.StartedAt.IsZero() {
		t.Fatalf("InspectContainer(labels/empty names) = (%#v, %v), want tolerant state", labeled, err)
	}
	listLabeled, err := labelRuntime.ListContainers(context.Background(), nil)
	if err != nil || len(listLabeled) != 1 || listLabeled[0].Labels["a"] != "1" {
		t.Fatalf("ListContainers(string labels) = (%#v, %v), want a=1 label", listLabeled, err)
	}
}
