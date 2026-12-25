package browser

import (
	"context"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

type profileLauncher struct {
	calls    int
	requests []LaunchRequest
}

func (launcher *profileLauncher) LaunchBrowser(ctx context.Context, request LaunchRequest) (LaunchResult, error) {
	if err := ctx.Err(); err != nil {
		return LaunchResult{}, err
	}
	launcher.calls++
	launcher.requests = append(launcher.requests, request)
	return LaunchResult{DebugURL: "ws://" + request.Profile, BrowserPID: 1000 + launcher.calls}, nil
}

//nolint:gocyclo // Test keeps profile, migration, list and shutdown assertions explicit.
func TestManagerIsolatesProfilesAndMigratesState(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	dirs := newTestStateDirs(t)
	legacy := map[string]any{
		"debug_url":   "ws://legacy",
		"owned":       true,
		"instance_id": "legacy-instance",
	}
	writeTestState(t, dirs.Local, legacy)
	if err := os.WriteFile(filepath.Join(dirs.Local, persistentLifecycleFileName), []byte("legacy"), 0o600); err != nil {
		t.Fatalf("write legacy lifecycle: %v", err)
	}

	launcher := &profileLauncher{}
	connector := newFakePersistentConnector(map[string]*fakePersistentBrowser{
		"ws://default":  newFakePersistentBrowser(),
		"ws://research": newFakePersistentBrowser(),
	})
	manager := NewManager(ManagerOptions{
		StateDirs: dirs,
		Isolation: IsolationHost,
		ServiceOptions: PersistentServiceOptions{
			Launcher:  launcher,
			Connector: connector,
		},
	})

	instance, err := manager.Ensure(ctx, InstanceKey{
		Scope: "local", Profile: "default", Engine: EngineChrome,
	})
	if err != nil {
		t.Fatalf("Ensure(default) error = %v", err)
	}
	if instance.Key.Profile != "default" || instance.DebugURL != "ws://default" || instance.Isolation != IsolationHost {
		t.Fatalf("Ensure(default) = %#v", instance)
	}
	if launcher.calls != 1 || launcher.requests[0].Profile != "default" {
		t.Fatalf("launcher requests = %#v", launcher.requests)
	}

	defaultState := filepath.Join(chromeProfileDirs(dirs, "default").Local, persistentStateFileName)
	if _, statErr := os.Stat(defaultState); statErr != nil {
		t.Fatalf("default profile state missing: %v", statErr)
	}
	legacyPath := filepath.Join(dirs.Local, persistentStateFileName)
	legacyData, err := os.ReadFile(legacyPath) //nolint:gosec // Test path is controlled.
	if err != nil || string(legacyData) == "" {
		t.Fatalf("legacy state removed or unreadable: %v", err)
	}
	migratedLifecycle := filepath.Join(chromeProfileDirs(dirs, "default").Local, persistentLifecycleFileName)
	if _, statErr := os.Stat(migratedLifecycle); statErr != nil {
		t.Fatalf("default profile lifecycle missing: %v", statErr)
	}

	if _, err = manager.Ensure(ctx, InstanceKey{
		Scope: "local", Profile: "research", Engine: EngineChrome,
	}); err != nil {
		t.Fatalf("Ensure(research) error = %v", err)
	}
	if launcher.calls != 2 || launcher.requests[1].Profile != "research" {
		t.Fatalf("launcher requests after research = %#v", launcher.requests)
	}
	researchState := filepath.Join(chromeProfileDirs(dirs, "research").Local, persistentStateFileName)
	if _, statErr := os.Stat(researchState); statErr != nil {
		t.Fatalf("research profile state missing: %v", statErr)
	}
	if ProfileHash("default") == ProfileHash("research") {
		t.Fatal("profile hashes collide")
	}

	instances, err := manager.List(ctx, "local")
	if err != nil || len(instances) != 2 {
		t.Fatalf("List() = %#v, %v", instances, err)
	}

	if err := manager.Stop(ctx, InstanceKey{Scope: "local", Profile: "research"}); err != nil {
		t.Fatalf("Stop(research) error = %v", err)
	}
	if err := manager.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
}

func TestProfileStateDirsAndLegacyMigration(t *testing.T) {
	base := newTestStateDirs(t)
	dirs, err := ProfileStateDirs(base, "research", EngineChrome)
	if err != nil {
		t.Fatalf("ProfileStateDirs() error = %v", err)
	}
	if dirs.Local == base.Local || dirs.Global == base.Global {
		t.Fatalf("ProfileStateDirs() did not isolate roots: %#v", dirs)
	}
	if filepath.Base(dirs.Local) != string(EngineChrome) ||
		filepath.Base(filepath.Dir(dirs.Local)) != ProfileHash("research") {
		t.Fatalf("profile engine dir = %q", dirs.Local)
	}

	statePath := filepath.Join(base.Local, persistentStateFileName)
	if writeErr := writeFileAtomic(statePath, []byte(`{"debug_url":"ws://legacy"}`), 0o600); writeErr != nil {
		t.Fatalf("write legacy state: %v", writeErr)
	}
	if migrateErr := MigrateLegacyProfile(base); migrateErr != nil {
		t.Fatalf("MigrateLegacyProfile() error = %v", migrateErr)
	}
	target := filepath.Join(chromeProfileDirs(base, "default").Local, persistentStateFileName)
	data, err := os.ReadFile(target) //nolint:gosec // Test path is controlled.
	if err != nil || string(data) != `{"debug_url":"ws://legacy"}` {
		t.Fatalf("migrated state = %q, %v", data, err)
	}
	if migrateErr := MigrateLegacyProfile(base); migrateErr != nil {
		t.Fatalf("MigrateLegacyProfile(idempotent) error = %v", migrateErr)
	}
}

//nolint:gocyclo // Test keeps security invariant assertions explicit.
func TestContainerLauncherBuildsHardenedContainer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		info: oci.Info{Backend: oci.BackendDocker, Version: "27", Rootless: true},
		containerState: oci.ContainerState{
			ID:      "container-id",
			Running: true,
			Ports:   []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime:        runtime,
		Image:          "skixx/browser:test",
		NetworkName:    "skixx-internal",
		SeccompProfile: "/etc/skixx/seccomp.json",
		HTTPClient:     server.Client(),
		CDPTimeout:     time.Second,
		ProxyProbe:     func(context.Context, string, int) error { return nil },
	})
	result, err := launcher.LaunchBrowser(ctx, LaunchRequest{
		Scope: "local", Profile: "research", InstanceID: "instance-12345678", DataDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("LaunchBrowser() error = %v", err)
	}
	if result.ContainerID != "container-id" || result.DebugURL == "" || result.Isolation != IsolationContainer {
		t.Fatalf("LaunchBrowser() = %#v", result)
	}
	if len(runtime.networkSpecs) != 2 || !runtime.networkSpecs[0].Internal || runtime.networkSpecs[1].Internal {
		t.Fatalf("network specs = %#v", runtime.networkSpecs)
	}
	if len(runtime.containerSpecs) != 2 {
		t.Fatalf("container specs = %#v", runtime.containerSpecs)
	}
	proxySpec := runtime.containerSpecs[0]
	if proxySpec.Labels["skixx.role"] != "egress-proxy" || len(proxySpec.Networks) != 2 ||
		!containsAny(strings.Join(proxySpec.Networks, " "), "skixx-internal") ||
		!containsAny(strings.Join(proxySpec.Networks, " "), "skixx-external") {
		t.Fatalf("proxy spec = %#v", proxySpec)
	}
	spec := runtime.containerSpecs[1]
	if spec.ReadOnly != true || spec.PidsLimit != 512 || len(spec.CapDrop) != 1 || spec.CapDrop[0] != "ALL" {
		t.Fatalf("container security = %#v", spec)
	}
	if len(spec.CapAdd) != 1 || spec.CapAdd[0] != "SYS_CHROOT" {
		t.Fatalf("container capabilities = %#v", spec.CapAdd)
	}
	if spec.UserNS != "keep-id" || spec.User != "1000:1000" || len(spec.Networks) != 1 {
		t.Fatalf("container identity = %#v", spec)
	}
	proxyName := egressProxyName(LaunchRequest{Scope: "local", Profile: "research"})
	if !containsAny(strings.Join(spec.Command, " "), "--proxy-server=http://"+proxyName+":8080") {
		t.Fatalf("browser proxy command = %#v", spec.Command)
	}
	if len(spec.Publish) != 0 {
		t.Fatalf("container publish = %#v, want no host CDP port", spec.Publish)
	}
	if len(spec.NetworkAliases) != 0 {
		t.Fatalf("container aliases = %#v, want container-name relay target", spec.NetworkAliases)
	}
	if spec.Labels["skixx.managed"] != "true" || spec.Labels["skixx.profile"] != "research" {
		t.Fatalf("container labels = %#v", spec.Labels)
	}
	if len(spec.SecurityOpts) < 2 || !matchString(spec.SecurityOpts, "no-new-privileges") ||
		!matchString(spec.SecurityOpts, "seccomp=/etc/skixx/seccomp.json") {
		t.Fatalf("container security opts = %#v", spec.SecurityOpts)
	}
	if len(spec.Tmpfs) != 4 || spec.ShmSize <= 0 {
		t.Fatalf("container tmpfs/shm = %#v", spec)
	}
	for _, tmpfs := range spec.Tmpfs {
		if tmpfs.Size <= 0 || tmpfs.Destination == "" {
			t.Fatalf("unbounded tmpfs = %#v", tmpfs)
		}
	}
	for _, mount := range spec.Mounts {
		if containsAny(mount.Source, "docker.sock", "podman.sock") {
			t.Fatalf("runtime socket mount = %#v", mount)
		}
	}
	for _, network := range spec.Networks {
		if network == "host" {
			t.Fatalf("host network = %#v", spec.Networks)
		}
	}
	for _, arg := range spec.Command {
		if containsAny(arg, "--no-sandbox", "--network=host", "--privileged") {
			t.Fatalf("forbidden browser arg = %q", arg)
		}
	}
	if len(spec.Publish) != 0 {
		t.Fatalf("CDP publish = %#v, want relay only", spec.Publish)
	}
}

func containsAny(value string, parts ...string) bool {
	for _, part := range parts {
		if strings.Contains(value, part) {
			return true
		}
	}
	return false
}

func serverPort(t *testing.T, server *httptest.Server) int {
	t.Helper()
	address, ok := server.Listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("server address = %T, want TCP", server.Listener.Addr())
	}
	return address.Port
}

func matchString(values []string, want string) bool {
	return slices.Contains(values, want)
}

func TestProfileManagerReapAndShutdownCloseLauncher(t *testing.T) {
	launcher := &closingPersistentLauncher{}
	manager := NewManager(ManagerOptions{
		StateDirs: newTestStateDirs(t), Isolation: IsolationContainer,
		ServiceOptions: PersistentServiceOptions{Launcher: launcher},
	})
	service := manager.ServiceForProfile("research")
	if service == nil {
		t.Fatal("ServiceForProfile() = nil")
	}
	if _, err := manager.Reap(context.Background(), time.Now()); err != nil {
		t.Fatalf("Reap() error = %v", err)
	}
	if launcher.closes != 1 {
		t.Fatalf("Reap closer calls = %d, want 1", launcher.closes)
	}
	if err := manager.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	if launcher.closes != 2 {
		t.Fatalf("Shutdown closer calls = %d, want 2", launcher.closes)
	}
}

func TestProfileManagersCloseOnlyOwnProxy(t *testing.T) {
	first := &closingPersistentLauncher{}
	second := &closingPersistentLauncher{}
	firstManager := NewManager(ManagerOptions{
		StateDirs: newTestStateDirs(t), Isolation: IsolationContainer,
		ServiceOptions: PersistentServiceOptions{Launcher: first},
	})
	secondManager := NewManager(ManagerOptions{
		StateDirs: newTestStateDirs(t), Isolation: IsolationContainer,
		ServiceOptions: PersistentServiceOptions{Launcher: second},
	})
	if firstManager.ServiceForProfile("research") == nil || secondManager.ServiceForProfile("research") == nil {
		t.Fatal("ServiceForProfile() returned nil")
	}
	if err := firstManager.Stop(context.Background(), InstanceKey{Scope: "local", Profile: "research"}); err != nil {
		t.Fatalf("firstManager.Stop() error = %v", err)
	}
	if first.closes != 1 || second.closes != 0 {
		t.Fatalf("closer calls first=%d second=%d, want 1/0", first.closes, second.closes)
	}
}

func TestManagerPropagatesProcessGuard(t *testing.T) {
	guard := &containerGuardRecorder{}
	containerManager := NewManager(ManagerOptions{
		StateDirs: newTestStateDirs(t), Isolation: IsolationContainer, ProcessGuard: guard,
		ServiceFactory: func(options PersistentServiceOptions) *PersistentService {
			if options.ProcessGuard != guard {
				t.Fatal("container service options missing process guard")
			}
			launcher, ok := options.Launcher.(*ContainerLauncher)
			if !ok || launcher.guard != guard {
				t.Fatalf("container launcher guard = %T, want propagated guard", options.Launcher)
			}
			return NewPersistentService(options)
		},
	})
	if containerManager.ServiceForProfile("default") == nil {
		t.Fatal("container ServiceForProfile() = nil")
	}

	hostManager := NewManager(ManagerOptions{
		StateDirs: newTestStateDirs(t), Isolation: IsolationHost, ProcessGuard: guard,
		ServiceFactory: func(options PersistentServiceOptions) *PersistentService {
			if options.ProcessGuard != guard {
				t.Fatal("host service options missing process guard")
			}
			service := NewPersistentService(options)
			launcher, ok := service.launcher.(chromeLauncher)
			if !ok || launcher.guard != guard {
				t.Fatalf("host launcher guard = %T, want propagated guard", service.launcher)
			}
			return service
		},
	})
	if hostManager.ServiceForProfile("default", EngineChrome) == nil {
		t.Fatal("host ServiceForProfile() = nil")
	}
}

func TestManagerDefaultsContainerImage(t *testing.T) {
	dirs := StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	var got string
	manager := NewManager(ManagerOptions{
		StateDirs: dirs,
		Isolation: IsolationContainer,
		ServiceFactory: func(options PersistentServiceOptions) *PersistentService {
			launcher, ok := options.Launcher.(*ContainerLauncher)
			if !ok {
				t.Fatalf("launcher = %T, want *ContainerLauncher", options.Launcher)
			}
			got = launcher.image
			return NewPersistentService(options)
		},
	})
	if service := manager.ServiceForProfile("default"); service == nil {
		t.Fatal("ServiceForProfile() = nil")
	}
	if got != "" {
		t.Fatalf("default image override = %q, want engine-resolved default", got)
	}
}

func chromeProfileDirs(base StateDirs, profile string) StateDirs {
	dirs, err := ProfileStateDirs(base, profile, EngineChrome)
	if err != nil {
		panic(err)
	}
	return dirs
}
