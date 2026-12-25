package browser

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"testing"

	"github.com/alnah/skixx/internal/oci"
)

func TestDefaultSeccompProfileWritesStableOwnerOnlyFile(t *testing.T) {
	stateDir := t.TempDir()
	path, err := DefaultSeccompProfile(stateDir)
	if err != nil {
		t.Fatalf("DefaultSeccompProfile() error = %v", err)
	}
	if path != filepath.Join(stateDir, defaultSeccompFileName) {
		t.Fatalf("DefaultSeccompProfile() path = %q", path)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat seccomp profile: %v", err)
	}
	if goruntime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("seccomp mode = %o, want 600", info.Mode().Perm())
	}
	data, err := os.ReadFile(path) //nolint:gosec // Test path is under t.TempDir.
	if err != nil {
		t.Fatalf("read seccomp profile: %v", err)
	}
	if !bytes.Contains(data, []byte(`"defaultAction"`)) || !bytes.Contains(data, []byte(`SCMP_ACT_ALLOW`)) {
		t.Fatalf("seccomp profile content = %q", data)
	}
	again, err := DefaultSeccompProfile(stateDir)
	if err != nil {
		t.Fatalf("DefaultSeccompProfile(again) error = %v", err)
	}
	if again != path {
		t.Fatalf("DefaultSeccompProfile(again) = %q, want stable %q", again, path)
	}
}

func TestDefaultSeccompProfileRejectsEmptyStateDir(t *testing.T) {
	if _, err := DefaultSeccompProfile(""); err == nil {
		t.Fatal("DefaultSeccompProfile(empty) error = nil, want error")
	}
}

func TestContainerLauncherUsesDefaultSeccompProfile(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		containerState: fakeContainerState(serverPort(t, server)),
	}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: runtime, Image: "image", HTTPClient: server.Client(),
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	dataDir := filepath.Join(t.TempDir(), "profile", "chrome-data")
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		Scope: "local", Profile: "default", InstanceID: "id", DataDir: dataDir,
	}); err != nil {
		t.Fatalf("LaunchBrowser(default seccomp) error = %v", err)
	}
	if len(runtime.containerSpecs) != 2 {
		t.Fatalf("container specs = %#v, want proxy and browser", runtime.containerSpecs)
	}
	seccompPath := filepath.Join(filepath.Dir(dataDir), defaultSeccompFileName)
	for _, spec := range runtime.containerSpecs {
		if !hasSecurityOpt(spec.SecurityOpts, "seccomp="+seccompPath) {
			t.Fatalf("security opts = %#v, want %q", spec.SecurityOpts, "seccomp="+seccompPath)
		}
	}
	if info, err := os.Stat(seccompPath); err != nil ||
		(goruntime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("default seccomp stat = %#v, %v", info, err)
	}
}

func TestContainerLauncherFailsWhenDefaultSeccompCannotBeWritten(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: &fakeOCIRuntime{}, Image: "image",
	})
	_, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		DataDir: filepath.Join(blocker, "chrome-data"),
	})
	if !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("LaunchBrowser(seccomp write failure) error = %v, want ErrContainerLaunch", err)
	}
}

func fakeContainerState(port int) oci.ContainerState {
	return oci.ContainerState{
		ID: "container-id", Running: true,
		Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: port, ContainerPort: 9222}},
	}
}

func hasSecurityOpt(opts []string, want string) bool {
	return slices.Contains(opts, want)
}

func TestContainerLauncherDefaultImage(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{containerState: fakeContainerState(serverPort(t, server))}
	launcher := NewContainerLauncher(ContainerLauncherOptions{
		Runtime: runtime, HTTPClient: server.Client(),
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	dataDir := filepath.Join(t.TempDir(), "profile", "chrome-data")
	if _, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		Scope: "local", Profile: "default", Engine: EngineMoli, InstanceID: "id", DataDir: dataDir,
	}); err != nil {
		t.Fatalf("LaunchBrowser(default image) error = %v", err)
	}
	for _, spec := range runtime.containerSpecs {
		if spec.Labels["skixx.role"] == "egress-proxy" {
			continue
		}
		if spec.Image != "localhost/skixx/browser-moli:latest" {
			t.Fatalf("image = %q, want Moli default image", spec.Image)
		}
	}
}

func TestContainerLauncherImageFailure(t *testing.T) {
	runtime := &fakeOCIRuntime{createErr: errFakeRuntime}
	launcher := NewContainerLauncher(ContainerLauncherOptions{Runtime: runtime})
	_, err := launcher.LaunchBrowser(context.Background(), LaunchRequest{
		DataDir: filepath.Join(t.TempDir(), "chrome-data"),
	})
	if !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("LaunchBrowser(image failure) error = %v, want ErrContainerLaunch", err)
	}
	if len(runtime.containerSpecs) == 0 {
		t.Fatal("container specs = nil, want attempted browser launch")
	}
}
