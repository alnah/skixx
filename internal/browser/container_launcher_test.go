package browser

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

func TestContainerLauncherRejectsInvalidOptions(t *testing.T) {
	ctx := context.Background()
	_, err := NewContainerLauncher(ContainerLauncherOptions{}).LaunchBrowser(ctx, LaunchRequest{})
	if !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("LaunchBrowser(nil runtime) error = %v, want ErrContainerLaunch", err)
	}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: &fakeOCIRuntime{}, Image: "image", SeccompProfile: "/tmp/seccomp.json",
	})
	if _, err := launcher.LaunchBrowser(ctx, LaunchRequest{}); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("LaunchBrowser(empty data dir) error = %v, want ErrContainerLaunch", err)
	}
}

func TestContainerLauncherFailurePaths(t *testing.T) {
	tests := []struct {
		name    string
		runtime *fakeOCIRuntime
	}{
		{name: "network", runtime: &fakeOCIRuntime{ensureErr: errFakeRuntime}},
		{name: "create", runtime: &fakeOCIRuntime{createErr: errFakeRuntime}},
		{name: "start", runtime: &fakeOCIRuntime{startErr: errFakeRuntime}},
		{name: "inspect", runtime: &fakeOCIRuntime{inspectErr: errFakeRuntime}},
		{name: "missing port", runtime: &fakeOCIRuntime{containerState: oci.ContainerState{ID: "container-id"}}},
		{name: "non-loopback port", runtime: &fakeOCIRuntime{containerState: oci.ContainerState{
			ID: "container-id", Ports: []oci.PortBinding{{HostIP: "0.0.0.0", HostPort: 1234, ContainerPort: 9222}},
		}}},
		{name: "info", runtime: &fakeOCIRuntime{infoErr: errFakeRuntime, containerState: oci.ContainerState{
			ID: "container-id", Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: 1, ContainerPort: 9222}},
		}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			launcher := NewContainerLauncher(ContainerLauncherOptions{
				Runtime: tt.runtime, Image: "image", SeccompProfile: "/tmp/seccomp.json",
				CDPTimeout: 10 * time.Millisecond,
				ProxyProbe: func(context.Context, string, int) error { return nil },
			})
			_, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
				Scope: "local", Profile: "default", InstanceID: "instance-id", DataDir: t.TempDir(),
			})
			if !errors.Is(err, ErrContainerLaunch) {
				t.Fatalf("LaunchBrowser() error = %v, want ErrContainerLaunch", err)
			}
			if tt.name == "start" || tt.name == "inspect" || tt.name == "missing port" ||
				tt.name == "non-loopback port" || tt.name == "info" {
				if len(tt.runtime.removed) != 1 {
					t.Fatalf("cleanup removed = %#v, want container removal", tt.runtime.removed)
				}
			}
		})
	}
}

func TestContainerLauncherCDPValidation(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "status", status: http.StatusServiceUnavailable, body: `{}`},
		{name: "invalid JSON", status: http.StatusOK, body: `{`},
		{name: "missing URL", status: http.StatusOK, body: `{}`},
		{name: "oversized", status: http.StatusOK, body: string(make([]byte, maxDebuggerVersionBytes+1))},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()
			launcher := NewContainerLauncher(ContainerLauncherOptions{
				Runtime: &fakeOCIRuntime{}, HTTPClient: server.Client(), CDPTimeout: time.Millisecond,
			})
			port := serverPort(t, server)
			if _, err := launcher.fetchDebugURL(context.Background(), "127.0.0.1", port); err == nil {
				t.Fatalf("fetchDebugURL(%s) error = nil, want error", tt.name)
			}
			if _, err := launcher.waitForCDP(context.Background(), "127.0.0.1", port); err == nil {
				t.Fatalf("waitForCDP(%s) error = nil, want timeout", tt.name)
			}
		})
	}
}

func TestCDPPortAndContainerName(t *testing.T) {
	if _, _, err := cdpPort(oci.ContainerState{}); err == nil {
		t.Fatal("cdpPort(missing) error = nil, want error")
	}
	if name := containerName(LaunchRequest{Scope: "local", Profile: "research"}); name == "" {
		t.Fatal("containerName() empty, want stable name")
	}
}

func TestContainerLauncherReusesLabeledEgressProxy(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		listStates: []oci.ContainerState{{
			ID: "proxy-id", Name: "skixx-egress-proxy", Running: true,
			Labels: map[string]string{"skixx.managed": "true", "skixx.role": "egress-proxy"},
			Ports: []oci.PortBinding{
				{HostIP: "127.0.0.1", HostPort: 18080, ContainerPort: 8080},
				{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9223},
			},
		}},
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: runtime, Image: "image", SeccompProfile: "/tmp/seccomp.json",
		HTTPClient: server.Client(),
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		Scope: "local", Profile: "default", InstanceID: "instance-id", DataDir: t.TempDir(),
	}); err != nil {
		t.Fatalf("LaunchBrowser(reuse proxy) error = %v", err)
	}
	if len(runtime.containerSpecs) != 1 || runtime.containerSpecs[0].Labels["skixx.role"] == "egress-proxy" {
		t.Fatalf("container specs = %#v, want browser only", runtime.containerSpecs)
	}
}

func TestContainerLauncherProxyFailureCleansProxy(t *testing.T) {
	runtime := &fakeOCIRuntime{startErr: errFakeRuntime}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: runtime, Image: "image", SeccompProfile: "/tmp/seccomp.json",
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		Scope: "local", Profile: "default", InstanceID: "instance-id", DataDir: t.TempDir(),
	}); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("LaunchBrowser(proxy failure) error = %v", err)
	}
	if len(runtime.removed) != 1 || runtime.removed[0] != "proxy-id" {
		t.Fatalf("removed = %#v, want proxy cleanup", runtime.removed)
	}
	if len(runtime.containerSpecs) != 1 {
		t.Fatalf("container specs = %#v, want proxy only", runtime.containerSpecs)
	}
}

//nolint:gocyclo // Test keeps proxy security invariants explicit.
func TestContainerLauncherProxySpecIsHardened(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: runtime, Image: "browser", SeccompProfile: "/tmp/seccomp.json",
		HTTPClient: server.Client(),
		ProxyEnv:   map[string]string{"SKIXX_EGRESS_ALLOW_HOSTS": "example.org"},
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		Scope: "local", Profile: "default", InstanceID: "instance-id", DataDir: t.TempDir(),
	}); err != nil {
		t.Fatalf("LaunchBrowser() error = %v", err)
	}
	if len(runtime.containerSpecs) != 2 {
		t.Fatalf("container specs = %#v, want proxy and browser", runtime.containerSpecs)
	}
	proxy := runtime.containerSpecs[0]
	if !proxy.ReadOnly || proxy.PidsLimit != egressProxyPidsLimit || len(proxy.CapDrop) != 1 ||
		proxy.CapDrop[0] != "ALL" || len(proxy.SecurityOpts) < 2 || len(proxy.Mounts) != 0 {
		t.Fatalf("proxy security = %#v", proxy)
	}
	if len(proxy.Networks) != 2 {
		t.Fatalf("proxy networks = %#v", proxy.Networks)
	}
	if len(proxy.Publish) != 2 || proxy.Publish[0].HostIP != "127.0.0.1" ||
		proxy.Publish[0].ContainerPort != egressProxyPort ||
		proxy.Publish[1].HostIP != "127.0.0.1" ||
		proxy.Publish[1].ContainerPort != egressRelayPort {
		t.Fatalf("proxy publish = %#v", proxy.Publish)
	}
	if proxy.Env["SKIXX_CDP_RELAY_TARGET"] != containerName(LaunchRequest{
		Scope: "local", Profile: "default", InstanceID: "instance-id",
	})+":9222" {
		t.Fatalf("proxy relay env = %#v", proxy.Env)
	}
	if proxy.Labels["skixx.role"] != "egress-proxy" || proxy.Labels["skixx.managed"] != "true" {
		t.Fatalf("proxy labels = %#v", proxy.Labels)
	}
	if proxy.Env["SKIXX_EGRESS_ALLOW_HOSTS"] != "example.org" {
		t.Fatalf("proxy env = %#v", proxy.Env)
	}
}

func TestEgressProxyEnsureErrorsAndStoppedReuse(t *testing.T) {
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: &fakeOCIRuntime{ensureErrors: []error{nil, errFakeRuntime}},
		Image:   "image", SeccompProfile: "/tmp/seccomp.json",
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		DataDir: t.TempDir(), InstanceID: "id",
	}); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("LaunchBrowser(external network error) error = %v", err)
	}

	runtime := &fakeOCIRuntime{
		listStates: []oci.ContainerState{{
			ID: "stopped-proxy", Name: "skixx-egress-proxy", Running: false,
			Labels: map[string]string{"skixx.managed": "true", "skixx.role": "egress-proxy"},
		}},
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: 1, ContainerPort: 9222}},
		},
	}
	server := newBrowserVersionServer(t, "ws://debug")
	runtime.containerState.Ports = []oci.PortBinding{{
		HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222,
	}}
	launcher = NewContainerLauncher(ContainerLauncherOptions{
		Runtime: runtime, Image: "image", SeccompProfile: "/tmp/seccomp.json",
		HTTPClient: server.Client(), ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		DataDir: t.TempDir(), InstanceID: "id",
	}); err != nil {
		t.Fatalf("LaunchBrowser(stopped proxy) error = %v", err)
	}
	if len(runtime.removed) != 1 || runtime.removed[0] != "stopped-proxy" {
		t.Fatalf("removed = %#v, want stopped proxy removed", runtime.removed)
	}
}

func TestEgressProxyProbeErrorsCleanup(t *testing.T) {
	runtime := &fakeOCIRuntime{}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: runtime, Image: "image", SeccompProfile: "/tmp/seccomp.json",
		ProxyProbe: func(context.Context, string, int) error { return errFakeRuntime },
	})
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		DataDir: t.TempDir(), InstanceID: "id",
	}); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("LaunchBrowser(probe error) error = %v", err)
	}
	if len(runtime.removed) != 1 || runtime.removed[0] != "proxy-id" {
		t.Fatalf("removed = %#v, want proxy cleanup", runtime.removed)
	}
}

func TestProxyPortValidation(t *testing.T) {
	if _, _, err := proxyPort(oci.ContainerState{}); err == nil {
		t.Fatal("proxyPort(missing) error = nil")
	}
	badHostState := oci.ContainerState{Ports: []oci.PortBinding{{
		HostIP: "0.0.0.0", HostPort: 1, ContainerPort: 8080,
	}}}
	if _, _, err := proxyPort(badHostState); err == nil {
		t.Fatal("proxyPort(non-loopback) error = nil")
	}
	defaultHostState := oci.ContainerState{Ports: []oci.PortBinding{{
		HostPort: 1, ContainerPort: 8080,
	}}}
	if _, host, err := proxyPort(defaultHostState); err != nil || host != "127.0.0.1" {
		t.Fatalf("proxyPort(default host) = %q, %v", host, err)
	}
}

func TestEgressProxyValidationAndProbe(t *testing.T) {
	launcher := &ContainerLauncher{}
	request := LaunchRequest{Scope: "local", Profile: "default"}
	if _, err := launcher.ensureEgressProxy(context.Background(), request); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("ensureEgressProxy(nil runtime) error = %v", err)
	}
	launcher = &ContainerLauncher{runtime: &fakeOCIRuntime{}}
	if _, err := launcher.ensureEgressProxy(context.Background(), request); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("ensureEgressProxy(empty image) error = %v", err)
	}

	listErr := &fakeOCIRuntime{listErr: errFakeRuntime}
	launcher = NewContainerLauncher(ContainerLauncherOptions{
		Runtime: listErr, Image: "image", SeccompProfile: "/tmp/seccomp.json",
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	if _, err := launcher.ensureEgressProxy(context.Background(), request); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("ensureEgressProxy(list error) error = %v", err)
	}

	noPort := &fakeOCIRuntime{proxyState: oci.ContainerState{ID: "proxy-id", Running: true}}
	launcher = NewContainerLauncher(ContainerLauncherOptions{
		Runtime: noPort, Image: "image", SeccompProfile: "/tmp/seccomp.json",
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	if _, err := launcher.ensureEgressProxy(context.Background(), request); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("ensureEgressProxy(no port) error = %v", err)
	}
	if len(noPort.removed) != 1 {
		t.Fatalf("proxy cleanup removed = %#v", noPort.removed)
	}

	launcher = NewContainerLauncher(ContainerLauncherOptions{CDPTimeout: time.Millisecond})
	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("TCP listener unavailable: %v", err)
	}
	defer func() { _ = listener.Close() }()
	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address = %T, want TCP", listener.Addr())
	}
	port := tcpAddr.Port
	if err := launcher.waitProxyPort(context.Background(), oci.ContainerState{
		Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: port, ContainerPort: 8080}},
	}); err != nil {
		t.Fatalf("waitProxyPort(listening) error = %v", err)
	}
	if err := launcher.waitProxyPort(context.Background(), oci.ContainerState{
		Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: 1, ContainerPort: 8080}},
	}); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("waitProxyPort(closed) error = %v, want timeout", err)
	}
}

func TestEgressProxyNameIsProfileSpecific(t *testing.T) {
	first := egressProxyName(LaunchRequest{Scope: "local", Profile: "research"})
	second := egressProxyName(LaunchRequest{Scope: "local", Profile: "default"})
	if first == second {
		t.Fatalf("proxy names collide: %q", first)
	}
	if first == defaultEgressProxyName {
		t.Fatalf("proxy name = global default %q", first)
	}
}

func TestContainerLauncherCloseRemovesOwnedProxy(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: runtime, Image: "image", SeccompProfile: "/tmp/seccomp.json",
		HTTPClient: server.Client(), ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		Scope: "local", Profile: "research", InstanceID: "id", DataDir: t.TempDir(),
	}); err != nil {
		t.Fatalf("LaunchBrowser() error = %v", err)
	}
	if err := launcher.Close(context.Background()); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	if len(runtime.stopped) != 1 || runtime.stopped[0] != "proxy-id" ||
		len(runtime.removed) != 1 || runtime.removed[0] != "proxy-id" {
		t.Fatalf("proxy cleanup stopped=%#v removed=%#v", runtime.stopped, runtime.removed)
	}
	if err := launcher.Close(context.Background()); err != nil {
		t.Fatalf("Close(idempotent) error = %v", err)
	}
}

type closingPersistentLauncher struct {
	fakePersistentLauncher
	closes int
}

func (launcher *closingPersistentLauncher) Close(context.Context) error {
	launcher.closes++
	return nil
}

func TestPersistentServiceShutdownAndStopCloseLauncher(t *testing.T) {
	launcher := &closingPersistentLauncher{}
	service := NewPersistentService(PersistentServiceOptions{
		StateDirs: newTestStateDirs(t), Launcher: launcher, Isolation: IsolationContainer,
	})
	if err := service.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	if launcher.closes != 1 {
		t.Fatalf("Shutdown closer calls = %d, want 1", launcher.closes)
	}
	if _, err := service.Stop(context.Background(), StopRequest{Scope: "local"}); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	if launcher.closes != 2 {
		t.Fatalf("Stop closer calls = %d, want 2", launcher.closes)
	}
}

func TestContainerLauncherRecreatesProxyWithoutRelay(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		listStates: []oci.ContainerState{{
			ID: "legacy-proxy", Name: "skixx-egress-local-legacy", Running: true,
			Labels: map[string]string{"skixx.managed": "true", "skixx.role": "egress-proxy"},
			Ports:  []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: 18080, ContainerPort: 8080}},
		}},
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: runtime, Image: "image", SeccompProfile: "/tmp/seccomp.json",
		HTTPClient: server.Client(),
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		Scope: "local", Profile: "default", InstanceID: "instance-id", DataDir: t.TempDir(),
	}); err != nil {
		t.Fatalf("LaunchBrowser(legacy proxy) error = %v", err)
	}
	if !containsString(runtime.removed, "legacy-proxy") {
		t.Fatalf("removed = %#v, want legacy proxy removed", runtime.removed)
	}
	if len(runtime.containerSpecs) != 2 {
		t.Fatalf("container specs = %#v, want new proxy and browser", runtime.containerSpecs)
	}

	badRelay := oci.ContainerState{
		ID: "bad-relay", Running: true,
		Ports: []oci.PortBinding{{HostIP: "0.0.0.0", HostPort: 9223, ContainerPort: 9223}},
	}
	if _, _, err := proxyRelayPort(badRelay); err == nil {
		t.Fatal("proxyRelayPort(non-loopback) error = nil")
	}
}

func TestRelayDebugURLAndPortValidation(t *testing.T) {
	got, err := relayDebugURL("ws://0.0.0.0:9222/devtools/browser/id", "127.0.0.1", 65000)
	if err != nil || got != "ws://127.0.0.1:65000/devtools/browser/id" {
		t.Fatalf("relayDebugURL() = %q, %v", got, err)
	}
	if _, err := relayDebugURL("http://127.0.0.1:9222", "127.0.0.1", 1); err == nil {
		t.Fatal("relayDebugURL(http) error = nil")
	}
	if _, _, err := proxyRelayPort(oci.ContainerState{}); err == nil {
		t.Fatal("proxyRelayPort(missing) error = nil")
	}
}

func TestContainerLauncherBuildsMoliSpec(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: runtime, Image: "moli-image", SeccompProfile: "/tmp/seccomp.json",
		HTTPClient: server.Client(),
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	dataDir := t.TempDir()
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		Scope: "local", Profile: "research", Engine: EngineMoli,
		InstanceID: "instance-id", DataDir: dataDir,
	}); err != nil {
		t.Fatalf("LaunchBrowser(moli) error = %v", err)
	}
	if len(runtime.containerSpecs) != 2 {
		t.Fatalf("container specs = %#v, want proxy and Moli browser", runtime.containerSpecs)
	}
	spec := runtime.containerSpecs[1]
	if spec.Image != "moli-image" || spec.Labels["skixx.engine"] != string(EngineMoli) {
		t.Fatalf("Moli spec = %#v", spec)
	}
	command := strings.Join(spec.Command, " ")
	for _, want := range []string{
		"serve", "--host 127.0.0.1", "--port 9222", "--lazy", "--resource",
		"--profile-dir /home/skixx/moli-profile", "--http-proxy http://",
	} {
		if !strings.Contains(command, want) {
			t.Fatalf("Moli command = %q, missing %q", command, want)
		}
	}
	if !containsAny(command, ":8080") {
		t.Fatalf("Moli command = %q, missing egress proxy port", command)
	}
	destinations := map[string]string{}
	for _, mount := range spec.Mounts {
		destinations[mount.Destination] = mount.Source
	}
	if destinations["/home/skixx/moli-profile"] != dataDir {
		t.Fatalf("Moli profile mount = %#v", destinations)
	}
	if destinations["/home/skixx/downloads"] == "" {
		t.Fatalf("Moli downloads mount = %#v", destinations)
	}
}
