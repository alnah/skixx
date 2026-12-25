package oci

import (
	"context"
	"errors"
	"reflect"
	goruntime "runtime"
	"slices"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/tools"
)

func TestBuildCreateArgsPodmanSecurityInvariants(t *testing.T) {
	runtime := newTestRuntime(t, BackendPodman, &fakeRunner{}, Info{})
	args, err := runtime.buildCreateArgs(testContainerSpec())
	if err != nil {
		t.Fatalf("buildCreateArgs() error = %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"create --name skixx-browser-default",
		"--read-only",
		"--read-only-tmpfs=false",
		"--pids-limit 512",
		"--cap-drop ALL",
		"--security-opt no-new-privileges",
		"--security-opt seccomp=/etc/skixx/seccomp.json",
		"--userns keep-id",
		"--init",
		"--shm-size 1024",
		"--label skixx.managed=true",
		"--label skixx.scope=local",
		"--env A=1",
		"--env B=2",
		"--network skixx-internal",
		"--publish 127.0.0.1::9222/tcp",
		"--mount type=volume,source=skixx-profile,destination=/home/skixx",
		"--tmpfs /tmp:rw,size=4096",
		"skixx/browser:test --headless",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("podman args %q missing %q", joined, want)
		}
	}
	for _, forbidden := range []string{
		"--privileged", "--network=host", "--no-sandbox",
		"podman.sock", "docker.sock", "--user 1000:1000",
	} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("podman args %q contain forbidden %q", joined, forbidden)
		}
	}
}

func TestBuildCreateArgsDockerOmitsUnsupportedFlags(t *testing.T) {
	runtime := newTestRuntime(t, BackendDocker, &fakeRunner{}, Info{})
	args, err := runtime.buildCreateArgs(testContainerSpec())
	if err != nil {
		t.Fatalf("buildCreateArgs() error = %v", err)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "--userns") || strings.Contains(joined, "--read-only-tmpfs") {
		t.Fatalf("docker args %q contain podman-only flags", joined)
	}
	if !strings.Contains(joined, "--read-only") || !strings.Contains(joined, "--pids-limit 512") {
		t.Fatalf("docker args %q missing security flags", joined)
	}
}

func TestBuildCreateArgsPorts(t *testing.T) {
	tests := []struct {
		name    string
		binding PortBinding
		want    string
	}{
		{name: "random host port", binding: PortBinding{ContainerPort: 9222}, want: "127.0.0.1::9222/tcp"},
		{name: "host port one", binding: PortBinding{HostPort: 1, ContainerPort: 1}, want: "127.0.0.1:1:1/tcp"},
		{
			name:    "max ports",
			binding: PortBinding{HostPort: 65535, ContainerPort: 65535, Protocol: "udp"},
			want:    "127.0.0.1:65535:65535/udp",
		},
		{
			name:    "IPv6 loopback",
			binding: PortBinding{HostIP: "::1", HostPort: 8080, ContainerPort: 80},
			want:    "[::1]:8080:80/tcp",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validatePortBinding(tt.binding); err != nil {
				t.Fatalf("validatePortBinding() error = %v", err)
			}
			if got := formatPortBinding(tt.binding); got != tt.want {
				t.Fatalf("formatPortBinding() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildCreateArgsUsesEnvFileWithoutInlineSecret(t *testing.T) {
	spec := testContainerSpec()
	spec.Env = map[string]string{"HOME": "/home/skixx"}
	spec.EnvFile = "/tmp/skixx-secret.env"
	runtime := newTestRuntime(t, BackendPodman, &fakeRunner{}, Info{})
	args, err := runtime.buildCreateArgs(spec)
	if err != nil {
		t.Fatalf("buildCreateArgs(env file) error = %v", err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--env-file /tmp/skixx-secret.env") {
		t.Fatalf("podman env-file args = %q, want --env-file path", joined)
	}
	if strings.Contains(joined, "SECRET=") {
		t.Fatalf("podman env-file args = %q, leaked secret", joined)
	}
}

func TestBuildCreateArgsRejectsInvalidEnvFile(t *testing.T) {
	spec := testContainerSpec()
	spec.Env = map[string]string{"HOME": "/home/skixx"}
	spec.EnvFile = "bad\nenv"
	runtime := newTestRuntime(t, BackendPodman, &fakeRunner{}, Info{})
	if _, err := runtime.buildCreateArgs(spec); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("buildCreateArgs(invalid env file) error = %v, want ErrInvalidSpec", err)
	}
}

func TestBuildCreateArgsRejectsUnsafeSpecs(t *testing.T) {
	base := testContainerSpec()
	tests := []struct {
		name string
		edit func(*ContainerSpec)
	}{
		{name: "empty name", edit: func(spec *ContainerSpec) { spec.Name = "" }},
		{name: "empty image", edit: func(spec *ContainerSpec) { spec.Image = "" }},
		{name: "invalid name", edit: func(spec *ContainerSpec) { spec.Name = "bad name" }},
		{name: "negative pids", edit: func(spec *ContainerSpec) { spec.PidsLimit = -1 }},
		{name: "negative shm", edit: func(spec *ContainerSpec) { spec.ShmSize = -1 }},
		{name: "host user namespace", edit: func(spec *ContainerSpec) { spec.UserNS = "host" }},
		{name: "host network", edit: func(spec *ContainerSpec) { spec.Networks = []string{"host"} }},
		{name: "container network", edit: func(spec *ContainerSpec) { spec.Networks = []string{"container:abc"} }},
		{name: "empty network", edit: func(spec *ContainerSpec) { spec.Networks = []string{""} }},
		{name: "insecure seccomp", edit: func(spec *ContainerSpec) { spec.SecurityOpts = []string{"seccomp=unconfined"} }},
		{name: "label disable", edit: func(spec *ContainerSpec) { spec.SecurityOpts = []string{"label=disable"} }},
		{name: "public host IP", edit: func(spec *ContainerSpec) {
			spec.Publish[0].HostIP = "0.0.0.0"
		}},
		{name: "negative host port", edit: func(spec *ContainerSpec) { spec.Publish[0].HostPort = -1 }},
		{name: "host port too high", edit: func(spec *ContainerSpec) { spec.Publish[0].HostPort = 65536 }},
		{name: "container port zero", edit: func(spec *ContainerSpec) { spec.Publish[0].ContainerPort = 0 }},
		{name: "container port too high", edit: func(spec *ContainerSpec) { spec.Publish[0].ContainerPort = 65536 }},
		{name: "invalid protocol", edit: func(spec *ContainerSpec) { spec.Publish[0].Protocol = "sctp" }},
		{name: "bad mount type", edit: func(spec *ContainerSpec) { spec.Mounts[0].Type = "tmpfs" }},
		{name: "empty mount source", edit: func(spec *ContainerSpec) { spec.Mounts[0].Source = "" }},
		{name: "docker socket mount", edit: func(spec *ContainerSpec) { spec.Mounts[0].Source = "/var/run/docker.sock" }},
		{name: "podman socket mount", edit: func(spec *ContainerSpec) { spec.Mounts[0].Source = "/run/podman/podman.sock" }},
		{name: "comma mount", edit: func(spec *ContainerSpec) { spec.Mounts[0].Source = "/a,b" }},
		{name: "relative tmpfs", edit: func(spec *ContainerSpec) { spec.Tmpfs[0].Destination = "tmp" }},
		{name: "zero tmpfs size", edit: func(spec *ContainerSpec) { spec.Tmpfs[0].Size = 0 }},
		{name: "comma tmpfs", edit: func(spec *ContainerSpec) { spec.Tmpfs[0].Destination = "/tmp,x" }},
		{name: "bad env key", edit: func(spec *ContainerSpec) { spec.Env[""] = "x" }},
		{name: "bad label key", edit: func(spec *ContainerSpec) { spec.Labels[""] = "x" }},
		{name: "control in command", edit: func(spec *ContainerSpec) { spec.Command = []string{"bad\x00arg"} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := base
			spec.Env = map[string]string{"A": "1"}
			spec.Labels = map[string]string{"skixx.managed": "true"}
			spec.Publish = []PortBinding{{HostIP: "127.0.0.1", ContainerPort: 80}}
			spec.Mounts = []Mount{{Type: "volume", Source: "profile", Destination: "/data"}}
			spec.Tmpfs = []Tmpfs{{Destination: "/tmp", Size: 1024}}
			spec.Command = []string{"run"}
			tt.edit(&spec)
			runtime := newTestRuntime(t, BackendPodman, &fakeRunner{}, Info{})
			if _, err := runtime.buildCreateArgs(spec); !errors.Is(err, ErrInvalidSpec) {
				t.Fatalf("buildCreateArgs() error = %v, want ErrInvalidSpec", err)
			}
		})
	}
}

func TestCreateContainerAndErrors(t *testing.T) {
	runner := &fakeRunner{handler: func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte("container-id\n")}, nil
	}}
	runtime := newTestRuntime(t, BackendPodman, runner, Info{})
	container, err := runtime.CreateContainer(context.Background(), testContainerSpec())
	if err != nil {
		t.Fatalf("CreateContainer() error = %v", err)
	}
	if container.ID != "container-id" || container.Name != testContainerSpec().Name {
		t.Fatalf("CreateContainer() = %#v", container)
	}

	emptyRuntime := newTestRuntime(t, BackendPodman, &fakeRunner{}, Info{})
	_, err = emptyRuntime.CreateContainer(context.Background(), testContainerSpec())
	if !errors.Is(err, ErrInvalidOutput) {
		t.Fatalf("CreateContainer(empty id) error = %v, want ErrInvalidOutput", err)
	}
}

func TestFormatHelpers(t *testing.T) {
	mount := Mount{Type: "bind", Source: "/a", Destination: "/b", ReadOnly: true}
	if got := formatMount(mount); got != "type=bind,source=/a,destination=/b,readonly" {
		t.Fatalf("formatMount() = %q", got)
	}
	if got := formatTmpfs(Tmpfs{Destination: "/tmp", Size: 10}); got != "/tmp:rw,size=10" {
		t.Fatalf("formatTmpfs() = %q", got)
	}
	if got := sortedKeys(map[string]string{"b": "", "a": ""}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("sortedKeys() = %#v", got)
	}
}

func TestBuildCreateArgsDockerBindUsesVolumeFlag(t *testing.T) {
	runtime := newTestRuntime(t, BackendDocker, &fakeRunner{}, Info{})
	runtime.platform = "darwin"
	spec := testContainerSpec()
	spec.Mounts = []Mount{{Type: "bind", Source: "/host/profile", Destination: "/home/skixx/chrome-data", ReadOnly: true}}
	args, err := runtime.buildCreateArgs(spec)
	if err != nil {
		t.Fatalf("buildCreateArgs() error = %v", err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-v /host/profile:/home/skixx/chrome-data:ro") {
		t.Fatalf("docker bind args = %q, want -v", joined)
	}
	if strings.Contains(joined, "--mount type=bind") {
		t.Fatalf("docker bind args = %q, want no --mount bind", joined)
	}
}

func TestBuildCreateArgsDockerWindowsAndPodmanKeepMount(t *testing.T) {
	for _, tt := range []struct {
		backend  Backend
		platform string
	}{
		{backend: BackendDocker, platform: "windows"},
		{backend: BackendPodman, platform: "linux"},
	} {
		t.Run(string(tt.backend)+"/"+tt.platform, func(t *testing.T) {
			runtime := newTestRuntime(t, tt.backend, &fakeRunner{}, Info{})
			runtime.platform = tt.platform
			spec := testContainerSpec()
			spec.Mounts = []Mount{{Type: "bind", Source: "/host/profile", Destination: "/home/skixx/chrome-data"}}
			args, err := runtime.buildCreateArgs(spec)
			if err != nil {
				t.Fatalf("buildCreateArgs() error = %v", err)
			}
			joined := strings.Join(args, " ")
			if !strings.Contains(joined, "--mount type=bind,source=/host/profile,destination=/home/skixx/chrome-data") {
				t.Fatalf("args = %q, want --mount bind", joined)
			}
			if strings.Contains(joined, "-v /host/profile") {
				t.Fatalf("args = %q, want no Docker -v", joined)
			}
		})
	}
}

func TestFormatDockerVolumeMount(t *testing.T) {
	mount := Mount{Type: "bind", Source: "/host/profile", Destination: "/home/skixx/chrome-data", ReadOnly: true}
	if got := formatDockerVolumeMount(mount); got != "/host/profile:/home/skixx/chrome-data:ro" {
		t.Fatalf("formatDockerVolumeMount() = %q", got)
	}
	mount.ReadOnly = false
	if got := formatDockerVolumeMount(mount); got != "/host/profile:/home/skixx/chrome-data" {
		t.Fatalf("formatDockerVolumeMount(rw) = %q", got)
	}
}

func TestBuildCreateArgsNetworkAliases(t *testing.T) {
	runtime := newTestRuntime(t, BackendDocker, &fakeRunner{}, Info{})
	spec := testContainerSpec()
	spec.NetworkAliases = []string{"browser"}
	args, err := runtime.buildCreateArgs(spec)
	if err != nil {
		t.Fatalf("buildCreateArgs() error = %v", err)
	}
	if !strings.Contains(strings.Join(args, " "), "--network-alias browser") {
		t.Fatalf("args = %v, want network alias", args)
	}
	spec.NetworkAliases = []string{"bad alias"}
	if _, err := runtime.buildCreateArgs(spec); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("buildCreateArgs(bad alias) error = %v, want ErrInvalidSpec", err)
	}
}

func TestCreateArgsCapAddAndDockerBindMount(t *testing.T) {
	runtime := &cliRuntime{backend: BackendDocker}
	args := runtime.appendCreateSecurityArgs(nil, ContainerSpec{CapAdd: []string{"NET_BIND_SERVICE"}})
	if !slices.Contains(args, "--cap-add") || !slices.Contains(args, "NET_BIND_SERVICE") {
		t.Fatalf("appendCreateSecurityArgs() = %#v, want cap-add", args)
	}
	wantVolumeMount := goruntime.GOOS != "windows"
	if got := runtime.usesDockerVolumeMount(Mount{Type: "bind"}); got != wantVolumeMount {
		t.Fatalf("usesDockerVolumeMount(default platform) = %v, want %v on %s", got, wantVolumeMount, goruntime.GOOS)
	}
	runtime.platform = "windows"
	if runtime.usesDockerVolumeMount(Mount{Type: "bind"}) {
		t.Fatal("usesDockerVolumeMount(windows) = true, want false")
	}
}
