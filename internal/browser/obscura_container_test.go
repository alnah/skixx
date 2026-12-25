package browser_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/oci"
)

type obscuraFakeRuntime struct {
	mu              sync.Mutex
	specs           []oci.ContainerSpec
	envFileContents map[string]string
	envFileModes    map[string]os.FileMode
	proxyState      oci.ContainerState
	browserState    oci.ContainerState
}

func (runtime *obscuraFakeRuntime) Info(context.Context) (oci.Info, error) {
	return oci.Info{}, nil
}

func (runtime *obscuraFakeRuntime) EnsureNetwork(
	context.Context,
	oci.NetworkSpec,
) (oci.Network, error) {
	return oci.Network{ID: "network-id", Name: "skixx-internal"}, nil
}

func (runtime *obscuraFakeRuntime) RemoveNetwork(context.Context, string) error {
	return nil
}

func (runtime *obscuraFakeRuntime) ListContainers(
	context.Context,
	oci.LabelSelector,
) ([]oci.ContainerState, error) {
	return nil, nil
}

func (runtime *obscuraFakeRuntime) CreateContainer(
	_ context.Context,
	spec oci.ContainerSpec,
) (oci.Container, error) {
	envContent := ""
	var envMode os.FileMode
	if spec.EnvFile != "" {
		info, statErr := os.Stat(spec.EnvFile)
		if statErr != nil {
			return oci.Container{}, fmt.Errorf("stat env file: %w", statErr)
		}
		envMode = info.Mode().Perm()
		data, err := os.ReadFile(spec.EnvFile)
		if err != nil {
			return oci.Container{}, fmt.Errorf("read env file: %w", err)
		}
		envContent = string(data)
	}
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	runtime.specs = append(runtime.specs, spec)
	if runtime.envFileContents == nil {
		runtime.envFileContents = make(map[string]string)
		runtime.envFileModes = make(map[string]os.FileMode)
	}
	runtime.envFileContents[spec.Name] = envContent
	runtime.envFileModes[spec.Name] = envMode
	if spec.Labels["skixx.role"] == "egress-proxy" {
		return oci.Container{ID: "proxy-id", Name: spec.Name}, nil
	}
	return oci.Container{ID: "browser-id", Name: spec.Name}, nil
}

func (runtime *obscuraFakeRuntime) StartContainer(context.Context, string) error {
	return nil
}

func (runtime *obscuraFakeRuntime) InspectContainer(
	_ context.Context,
	id string,
) (oci.ContainerState, error) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	if id == "proxy-id" {
		return runtime.proxyState, nil
	}
	return runtime.browserState, nil
}

func (runtime *obscuraFakeRuntime) StopContainer(context.Context, string, time.Duration) error {
	return nil
}

func (runtime *obscuraFakeRuntime) RemoveContainer(context.Context, string) error {
	return nil
}

func (runtime *obscuraFakeRuntime) specCount() int {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	return len(runtime.specs)
}

func (runtime *obscuraFakeRuntime) browserSpec() (oci.ContainerSpec, bool) {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	for _, spec := range runtime.specs {
		if spec.Labels["skixx.role"] == "browser" {
			return spec, true
		}
	}
	return oci.ContainerSpec{}, false
}

func (runtime *obscuraFakeRuntime) browserEnvFileMode() os.FileMode {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	for _, spec := range runtime.specs {
		if spec.Labels["skixx.role"] == "browser" {
			return runtime.envFileModes[spec.Name]
		}
	}
	return 0
}

func (runtime *obscuraFakeRuntime) browserToken() string {
	runtime.mu.Lock()
	defer runtime.mu.Unlock()
	for _, spec := range runtime.specs {
		if spec.Labels["skixx.role"] != "browser" {
			continue
		}
		for line := range strings.SplitSeq(runtime.envFileContents[spec.Name], "\n") {
			if token, ok := strings.CutPrefix(line, "OBSCURA_CDP_TOKEN="); ok {
				return token
			}
		}
	}
	return ""
}

func obscuraTestServerPort(t *testing.T, server *httptest.Server) int {
	t.Helper()
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse server URL %q: %v", server.URL, err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatalf("parse server port %q: %v", parsed.Port(), err)
	}
	return port
}

func newObscuraFakeRuntime(t *testing.T, server *httptest.Server) *obscuraFakeRuntime {
	t.Helper()
	port := obscuraTestServerPort(t, server)
	return &obscuraFakeRuntime{
		proxyState: oci.ContainerState{
			ID: "proxy-id", Name: "skixx-egress-proxy", Running: true,
			Ports: []oci.PortBinding{
				{HostIP: "127.0.0.1", HostPort: 18080, ContainerPort: 8080},
				{HostIP: "127.0.0.1", HostPort: port, ContainerPort: 9223},
			},
		},
		browserState: oci.ContainerState{
			ID: "browser-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: port, ContainerPort: 9222}},
		},
	}
}

//nolint:gocyclo // Test keeps container security and token invariants explicit.
func TestObscuraContainerLauncherHardensSpecAndKeepsTokenSecret(t *testing.T) {
	var authMu sync.Mutex
	authHeader := ""
	versionServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		authMu.Lock()
		authHeader = request.Header.Get("Authorization")
		authMu.Unlock()
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"webSocketDebuggerUrl":"ws://127.0.0.1:1/devtools/browser"}`))
	}))
	defer versionServer.Close()
	runtime := newObscuraFakeRuntime(t, versionServer)
	launcher := browser.NewContainerLauncher(browser.ContainerLauncherOptions{
		Runtime: runtime, Image: "obscura-image", SeccompProfile: "/tmp/seccomp.json",
		HTTPClient: versionServer.Client(),
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	dataDir := t.TempDir()
	result, err := launcher.LaunchBrowser(context.Background(), browser.LaunchRequest{
		Engine: browser.EngineObscura, Scope: "local", Profile: "research",
		InstanceID: "instance-id", DataDir: dataDir,
	})
	if err != nil {
		t.Fatalf("LaunchBrowser(obscura) error = %v", err)
	}
	spec, found := runtime.browserSpec()
	if !found {
		t.Fatal("browser container spec not found")
	}
	token := runtime.browserToken()
	if len(token) < 32 {
		t.Fatalf("OBSCURA_CDP_TOKEN length = %d, want at least 32", len(token))
	}
	if spec.Env["OBSCURA_CDP_TOKEN"] != "" {
		t.Fatal("Obscura container env exposes CDP token")
	}
	if strings.TrimSpace(spec.EnvFile) == "" {
		t.Fatal("Obscura container spec has no env file")
	}
	if _, statErr := os.Stat(spec.EnvFile); !os.IsNotExist(statErr) {
		t.Fatalf("env file still exists after launch: %v", statErr)
	}
	if goruntime.GOOS != "windows" && runtime.browserEnvFileMode() != 0o600 {
		t.Fatalf("env file mode = %#o, want 0600", runtime.browserEnvFileMode())
	}
	for _, value := range spec.Env {
		if strings.Contains(value, token) {
			t.Fatal("Obscura container env exposes CDP token")
		}
	}
	if spec.Labels["skixx.engine"] != string(browser.EngineObscura) {
		t.Fatalf("engine label = %q, want obscura", spec.Labels["skixx.engine"])
	}
	command := strings.Join(spec.Command, " ")
	for _, want := range []string{
		"serve", "--host 0.0.0.0", "--port 9222", "--stealth",
		"--storage-dir /home/skixx/obscura-storage", "--proxy http://", ":8080",
	} {
		if !strings.Contains(command, want) {
			t.Fatalf("Obscura container command = %q, missing %q", command, want)
		}
	}
	if strings.Contains(command, token) {
		t.Fatal("Obscura container command exposes CDP token")
	}
	for key, value := range spec.Labels {
		if strings.Contains(value, token) {
			t.Fatalf("Obscura container label %q exposes CDP token", key)
		}
	}
	if len(spec.Publish) != 0 {
		t.Fatalf("Obscura browser container publishes ports: %#v", spec.Publish)
	}
	if !spec.ReadOnly || spec.User != "1000:1000" || spec.PidsLimit != 512 ||
		len(spec.CapDrop) != 1 || spec.CapDrop[0] != "ALL" ||
		!containsObscuraString(spec.SecurityOpts, "no-new-privileges") ||
		!containsObscuraPrefix(spec.SecurityOpts, "seccomp=") ||
		len(spec.Networks) != 1 || spec.Networks[0] != "skixx-internal" {
		t.Fatalf("Obscura container security spec = %#v", spec)
	}
	destinations := map[string]string{}
	for _, mount := range spec.Mounts {
		destinations[mount.Destination] = mount.Source
	}
	if destinations["/home/skixx/obscura-storage"] != dataDir {
		t.Fatalf("Obscura storage mount = %#v, want %q", destinations, dataDir)
	}
	authMu.Lock()
	gotAuth := authHeader
	authMu.Unlock()
	if gotAuth != "Bearer "+token {
		t.Fatalf("discovery Authorization = %q, want bearer token", gotAuth)
	}
	for _, rendered := range []string{result.DebugURL, fmt.Sprintf("%#v", result)} {
		if strings.Contains(rendered, token) {
			t.Fatal("Obscura launch result exposes CDP token")
		}
	}
}

func TestObscuraContainerLaunchErrorDoesNotExposeToken(t *testing.T) {
	var authMu sync.Mutex
	authHeader := ""
	versionServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		authMu.Lock()
		authHeader = request.Header.Get("Authorization")
		authMu.Unlock()
		http.Error(writer, "unauthorized", http.StatusUnauthorized)
	}))
	defer versionServer.Close()
	runtime := newObscuraFakeRuntime(t, versionServer)
	launcher := browser.NewContainerLauncher(browser.ContainerLauncherOptions{
		Runtime: runtime, Image: "obscura-image", SeccompProfile: "/tmp/seccomp.json",
		HTTPClient: versionServer.Client(), CDPTimeout: 20 * time.Millisecond,
		ProxyProbe: func(context.Context, string, int) error { return nil },
	})
	_, err := launcher.LaunchBrowser(context.Background(), browser.LaunchRequest{
		Engine: browser.EngineObscura, Scope: "local", Profile: "research",
		InstanceID: "instance-id", DataDir: t.TempDir(),
	})
	if !errors.Is(err, browser.ErrContainerLaunch) {
		t.Fatalf("LaunchBrowser(401) error = %v, want ErrContainerLaunch", err)
	}
	spec, found := runtime.browserSpec()
	if !found {
		t.Fatal("browser container spec not found")
	}
	token := runtime.browserToken()
	if len(token) < 32 {
		t.Fatalf("OBSCURA_CDP_TOKEN length = %d, want at least 32", len(token))
	}
	if spec.Env["OBSCURA_CDP_TOKEN"] != "" || strings.TrimSpace(spec.EnvFile) == "" {
		t.Fatalf("Obscura container env = %#v, env file = %q", spec.Env, spec.EnvFile)
	}
	if strings.Contains(err.Error(), token) {
		t.Fatal("Obscura launch error exposes CDP token")
	}
	authMu.Lock()
	gotAuth := authHeader
	authMu.Unlock()
	if gotAuth != "Bearer "+token {
		t.Fatalf("discovery Authorization = %q, want bearer token", gotAuth)
	}
}

type obscuraContainerConnection struct {
	openCalls       int
	screenshotCalls int
	pdfCalls        int
}

func (connection *obscuraContainerConnection) Ping(context.Context) error  { return nil }
func (connection *obscuraContainerConnection) Close(context.Context) error { return nil }
func (connection *obscuraContainerConnection) Disconnect(context.Context) error {
	return nil
}

func (connection *obscuraContainerConnection) OpenStatelessPage(
	context.Context,
	browser.PageRequest,
) (browser.LoadedPage, error) {
	connection.openCalls++
	return browser.LoadedPage{URL: "https://example.test", HTML: "<html></html>", Status: 200}, nil
}

func (connection *obscuraContainerConnection) CaptureScreenshot(
	context.Context,
	browser.ScreenshotRequest,
) ([]byte, error) {
	connection.screenshotCalls++
	return []byte("PNG"), nil
}

func (connection *obscuraContainerConnection) CapturePDF(
	context.Context,
	browser.PDFRequest,
) ([]byte, error) {
	connection.pdfCalls++
	return []byte("%PDF"), nil
}

type obscuraContainerConnector struct {
	connection browser.BrowserConnection
}

func (connector obscuraContainerConnector) ConnectBrowser(
	context.Context,
	string,
) (browser.BrowserConnection, error) {
	return connector.connection, nil
}

func TestObscuraContainerPoolRunsStatelessOperations(t *testing.T) {
	versionServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"webSocketDebuggerUrl":"ws://127.0.0.1:1/devtools/browser"}`))
	}))
	defer versionServer.Close()
	runtime := newObscuraFakeRuntime(t, versionServer)
	connection := &obscuraContainerConnection{}
	pool := browser.NewPool(
		1,
		browser.WithEngine(browser.EngineObscura),
		browser.WithContainerPool(browser.ContainerPoolOptions{
			Runtime: runtime, Image: "obscura-image", DataRoot: t.TempDir(),
			Connector:  obscuraContainerConnector{connection: connection},
			ProxyProbe: func(context.Context, string, int) error { return nil },
		}),
	)
	t.Cleanup(func() { _ = pool.Close() })
	worker, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	if _, openErr := worker.OpenPage(
		context.Background(), browser.PageRequest{URL: "https://example.test"},
	); openErr != nil {
		t.Fatalf("OpenPage() error = %v", openErr)
	}
	if _, shotErr := worker.CaptureScreenshot(
		context.Background(), browser.ScreenshotRequest{URL: "https://example.test"},
	); shotErr != nil {
		t.Fatalf("CaptureScreenshot() error = %v", shotErr)
	}
	pdfWorker, ok := worker.(interface {
		CapturePDF(context.Context, browser.PDFRequest) ([]byte, error)
	})
	if !ok {
		t.Fatal("container worker does not implement PDF capture")
	}
	if _, pdfErr := pdfWorker.CapturePDF(
		context.Background(), browser.PDFRequest{URL: "https://example.test"},
	); pdfErr != nil {
		t.Fatalf("CapturePDF() error = %v", pdfErr)
	}
	if connection.openCalls != 1 || connection.screenshotCalls != 1 || connection.pdfCalls != 1 {
		t.Fatalf("connection calls = %#v, want one of each stateless operation", connection)
	}
	spec, found := runtime.browserSpec()
	if !found || spec.Labels["skixx.engine"] != string(browser.EngineObscura) ||
		len(runtime.browserToken()) < 32 || spec.Env["OBSCURA_CDP_TOKEN"] != "" ||
		!strings.Contains(strings.Join(spec.Command, " "), "--stealth") {
		t.Fatalf("browser container spec = %#v", spec)
	}
	if runtime.specCount() != 2 {
		t.Fatalf("container specs = %d, want proxy and browser", runtime.specCount())
	}
}

func containsObscuraString(values []string, want string) bool {
	return slices.Contains(values, want)
}

func containsObscuraPrefix(values []string, prefix string) bool {
	for _, value := range values {
		if strings.HasPrefix(value, prefix) {
			return true
		}
	}
	return false
}

var _ oci.Runtime = (*obscuraFakeRuntime)(nil)
