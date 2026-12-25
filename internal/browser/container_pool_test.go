package browser

import (
	"context"
	"errors"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/alnah/skixx/internal/oci"
)

//nolint:gocyclo // Test keeps launch, use, policy and close invariants explicit.
func TestContainerPoolWorkerLaunchesUsesAndClosesContainer(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	connection := &fakeContainerBrowserConnection{}
	connector := &fakeContainerConnector{connection: connection}
	pool := NewPool(1,
		WithContainerPool(ContainerPoolOptions{
			Runtime:    runtime,
			DataRoot:   t.TempDir(),
			Connector:  connector,
			ProxyProbe: func(context.Context, string, int) error { return nil },
		}),
	)
	t.Cleanup(func() { _ = pool.Close() })

	worker, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	if _, callErr := worker.OpenPage(context.Background(), PageRequest{URL: "https://example.test"}); callErr != nil {
		t.Fatalf("OpenPage() error = %v", callErr)
	}
	if _, callErr := worker.CaptureScreenshot(
		context.Background(), ScreenshotRequest{URL: "https://example.test"},
	); callErr != nil {
		t.Fatalf("CaptureScreenshot() error = %v", callErr)
	}
	pdf, ok := worker.(pdfWorker)
	if !ok {
		t.Fatal("worker does not implement pdfWorker")
	}
	if _, callErr := pdf.CapturePDF(context.Background(), PDFRequest{URL: "https://example.test"}); callErr != nil {
		t.Fatalf("CapturePDF() error = %v", callErr)
	}
	metadata, ok := worker.(metadataWorker)
	if !ok {
		t.Fatal("worker does not implement metadataWorker")
	}
	if _, callErr := metadata.ResponseMetadata(
		context.Background(), ResponseMetadataRequest{URL: "https://example.test"},
	); callErr != nil {
		t.Fatalf("ResponseMetadata() error = %v", callErr)
	}
	if connection.openStateless != 1 || connection.screenshots != 1 ||
		connection.pdfs != 1 || connection.metadata != 1 {
		t.Fatalf("connection calls = %#v", connection)
	}
	if len(runtime.containerSpecs) != 2 {
		t.Fatalf("container specs = %#v, want proxy and browser", runtime.containerSpecs)
	}
	if runtime.containerSpecs[1].Labels["skixx.role"] != "browser" {
		t.Fatalf("browser labels = %#v", runtime.containerSpecs[1].Labels)
	}
	if runtime.containerSpecs[1].Image != "localhost/skixx/browser-moli:latest" {
		t.Fatalf("browser image = %q, want Moli default", runtime.containerSpecs[1].Image)
	}
	if !hasSecurityOptPrefix(runtime.containerSpecs[1].SecurityOpts, "seccomp=") {
		t.Fatalf("browser security opts = %#v", runtime.containerSpecs[1].SecurityOpts)
	}

	if closeErr := pool.Close(); closeErr != nil {
		t.Fatalf("Pool.Close() error = %v", closeErr)
	}
	if connection.closes != 1 {
		t.Fatalf("closes = %d, want 1", connection.closes)
	}
	if !containsString(runtime.removed, "container-id") || !containsString(runtime.removed, "proxy-id") {
		t.Fatalf("removed = %#v, want browser and proxy", runtime.removed)
	}
	if len(connector.urls) != 1 {
		t.Fatalf("connector urls = %#v", connector.urls)
	}
	parsed, err := url.Parse(connector.urls[0])
	if err != nil || parsed.Hostname() != "127.0.0.1" || parsed.Port() == "" {
		t.Fatalf("connector url = %q, want relay loopback", connector.urls[0])
	}
}

func TestContainerPoolDoesNotFallbackToHostWithoutRuntime(t *testing.T) {
	pool := NewPool(1, WithContainerPool(ContainerPoolOptions{}))
	_, err := pool.Acquire(context.Background())
	if !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("Acquire(no runtime) error = %v, want ErrContainerLaunch", err)
	}
}

type containerGuardRecorder struct {
	mu                 sync.Mutex
	trackedPIDs        []int
	untrackedPIDs      []int
	trackedContainers  map[string]string
	untrackedContainer []string
}

func (guard *containerGuardRecorder) TrackProcess(pid int) {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	guard.trackedPIDs = append(guard.trackedPIDs, pid)
}

func (guard *containerGuardRecorder) UntrackProcess(pid int) {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	guard.untrackedPIDs = append(guard.untrackedPIDs, pid)
}

func (guard *containerGuardRecorder) TrackContainer(id, runtimePath string, backend oci.Backend) {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	if guard.trackedContainers == nil {
		guard.trackedContainers = make(map[string]string)
	}
	guard.trackedContainers[id] = runtimePath + ":" + string(backend)
}

func (guard *containerGuardRecorder) UntrackContainer(id string) {
	guard.mu.Lock()
	defer guard.mu.Unlock()
	guard.untrackedContainer = append(guard.untrackedContainer, id)
}

func TestContainerPoolTracksAndUntracksContainersWithGuard(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	guard := &containerGuardRecorder{}
	pool := NewPool(1,
		WithProcessGuard(guard),
		WithContainerPool(ContainerPoolOptions{
			Runtime:    runtime,
			DataRoot:   t.TempDir(),
			Connector:  &fakeContainerConnector{connection: &fakeContainerBrowserConnection{}},
			ProxyProbe: func(context.Context, string, int) error { return nil },
		}),
	)
	worker, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	if worker == nil {
		t.Fatal("Acquire() worker = nil")
	}
	guard.mu.Lock()
	tracked := make(map[string]string, len(guard.trackedContainers))
	maps.Copy(tracked, guard.trackedContainers)
	guard.mu.Unlock()
	for _, id := range []string{"container-id", "proxy-id"} {
		if tracked[id] != "/usr/bin/podman:podman" {
			t.Fatalf("tracked container %q = %q, want runtime path and backend", id, tracked[id])
		}
	}
	if err := pool.Close(); err != nil {
		t.Fatalf("Pool.Close() error = %v", err)
	}
	guard.mu.Lock()
	untracked := append([]string(nil), guard.untrackedContainer...)
	guard.mu.Unlock()
	for _, id := range []string{"container-id", "proxy-id"} {
		if !containsString(untracked, id) {
			t.Fatalf("untracked containers = %#v, missing %q", untracked, id)
		}
	}
}

func TestContainerPoolConnectorFailureCleansContainerAndProxy(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	pool := NewPool(1,
		WithContainerPool(ContainerPoolOptions{
			Runtime:    runtime,
			DataRoot:   t.TempDir(),
			Connector:  &fakeContainerConnector{err: errFakeRuntime},
			ProxyProbe: func(context.Context, string, int) error { return nil },
		}),
	)
	t.Cleanup(func() { _ = pool.Close() })
	if _, err := pool.Acquire(context.Background()); !errors.Is(err, errFakeRuntime) {
		t.Fatalf("Acquire(connector failure) error = %v", err)
	}
	if !containsString(runtime.removed, "container-id") || !containsString(runtime.removed, "proxy-id") {
		t.Fatalf("removed = %#v, want cleanup", runtime.removed)
	}
}

func TestContainerPoolAssignsUniqueProfilesAndSeccomp(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	pool := NewPool(2,
		WithContainerPool(ContainerPoolOptions{
			Runtime:    runtime,
			DataRoot:   t.TempDir(),
			Connector:  &fakeContainerConnector{connection: &fakeContainerBrowserConnection{}},
			ProxyProbe: func(context.Context, string, int) error { return nil },
		}),
	)
	t.Cleanup(func() { _ = pool.Close() })
	first, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatalf("first Acquire() error = %v", err)
	}
	second, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatalf("second Acquire() error = %v", err)
	}
	_ = first
	_ = second
	if len(runtime.containerSpecs) != 4 {
		t.Fatalf("container specs = %#v, want two proxies and two browsers", runtime.containerSpecs)
	}
	profiles := make(map[string]struct{})
	for _, spec := range runtime.containerSpecs {
		if spec.Labels["skixx.role"] == "browser" {
			profiles[spec.Labels["skixx.profile"]] = struct{}{}
		}
	}
	if len(profiles) != 2 {
		t.Fatalf("browser profiles = %#v, want two", profiles)
	}
	for _, spec := range runtime.containerSpecs {
		if spec.Labels["skixx.role"] == "browser" && !hasSecurityOptPrefix(spec.SecurityOpts, "seccomp=") {
			t.Fatalf("browser security opts = %#v", spec.SecurityOpts)
		}
	}
}

type fakeContainerConnector struct {
	connection containerBrowserConnection
	err        error
	urls       []string
}

func (connector *fakeContainerConnector) ConnectBrowser(_ context.Context, url string) (BrowserConnection, error) {
	connector.urls = append(connector.urls, url)
	if connector.err != nil {
		return nil, connector.err
	}
	return connector.connection, nil
}

type fakeContainerBrowserConnection struct {
	openStateless int
	screenshots   int
	pdfs          int
	metadata      int
	closes        int
	disconnects   int
	closeErr      error
}

func (connection *fakeContainerBrowserConnection) OpenStatelessPage(
	context.Context, PageRequest,
) (LoadedPage, error) {
	connection.openStateless++
	return LoadedPage{URL: "https://example.test", HTML: "<html></html>"}, nil
}

func (connection *fakeContainerBrowserConnection) CaptureScreenshot(
	context.Context, ScreenshotRequest,
) ([]byte, error) {
	connection.screenshots++
	return []byte("png"), nil
}

func (connection *fakeContainerBrowserConnection) CapturePDF(context.Context, PDFRequest) ([]byte, error) {
	connection.pdfs++
	return []byte("%PDF"), nil
}

func (connection *fakeContainerBrowserConnection) ResponseMetadata(
	context.Context, ResponseMetadataRequest,
) (ResponseMetadata, error) {
	connection.metadata++
	return ResponseMetadata{Status: 200}, nil
}

func (connection *fakeContainerBrowserConnection) OpenPage(context.Context, OpenPageRequest) (PageInfo, error) {
	return PageInfo{}, nil
}
func (connection *fakeContainerBrowserConnection) ListPages(context.Context, SessionRequest) ([]PageInfo, error) {
	return nil, nil
}
func (connection *fakeContainerBrowserConnection) SwitchPage(context.Context, PageSelection) (PageInfo, error) {
	return PageInfo{}, nil
}
func (connection *fakeContainerBrowserConnection) ClosePage(context.Context, PageSelection) error {
	return nil
}
func (connection *fakeContainerBrowserConnection) Click(context.Context, InteractionRequest) error {
	return nil
}
func (connection *fakeContainerBrowserConnection) Input(context.Context, InputRequest) error {
	return nil
}
func (connection *fakeContainerBrowserConnection) Wait(context.Context, WaitRequest) error {
	return nil
}
func (connection *fakeContainerBrowserConnection) AccessibilityTree(
	context.Context, AccessibilityRequest,
) (AccessibilityTree, error) {
	return AccessibilityTree{}, nil
}
func (connection *fakeContainerBrowserConnection) DetectManualChallenge(
	context.Context, ManualChallengeRequest,
) (ManualChallengeResult, error) {
	return ManualChallengeResult{}, nil
}
func (connection *fakeContainerBrowserConnection) Ping(context.Context) error { return nil }
func (connection *fakeContainerBrowserConnection) Close(context.Context) error {
	connection.closes++
	return connection.closeErr
}
func (connection *fakeContainerBrowserConnection) Disconnect(context.Context) error {
	connection.disconnects++
	return nil
}

func hasSecurityOptPrefix(options []string, prefix string) bool {
	for _, option := range options {
		if len(option) >= len(prefix) && option[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

var _ containerBrowserConnection = (*fakeContainerBrowserConnection)(nil)

type statelessOnlyContainerConnection struct {
	closes int
}

func (connection *statelessOnlyContainerConnection) Ping(context.Context) error { return nil }
func (connection *statelessOnlyContainerConnection) Disconnect(context.Context) error {
	return nil
}
func (connection *statelessOnlyContainerConnection) Close(context.Context) error {
	connection.closes++
	return nil
}
func (connection *statelessOnlyContainerConnection) OpenStatelessPage(
	context.Context, PageRequest,
) (LoadedPage, error) {
	return LoadedPage{URL: "https://example.test", HTML: "<html></html>", Status: 200}, nil
}
func (connection *statelessOnlyContainerConnection) CaptureScreenshot(
	context.Context, ScreenshotRequest,
) ([]byte, error) {
	return []byte("PNG"), nil
}

type statelessOnlyConnector struct {
	connection BrowserConnection
}

func (connector statelessOnlyConnector) ConnectBrowser(context.Context, string) (BrowserConnection, error) {
	return connector.connection, nil
}

func TestContainerPoolAcceptsStatelessOnlyConnection(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	connection := &statelessOnlyContainerConnection{}
	pool := NewPool(1, WithContainerPool(ContainerPoolOptions{
		Runtime:    runtime,
		DataRoot:   t.TempDir(),
		Connector:  statelessOnlyConnector{connection: connection},
		ProxyProbe: func(context.Context, string, int) error { return nil },
	}))
	t.Cleanup(func() { _ = pool.Close() })

	worker, err := pool.Acquire(context.Background())
	if err != nil {
		t.Fatalf("Acquire() error = %v, want stateless connection accepted", err)
	}
	if _, err := worker.OpenPage(context.Background(), PageRequest{URL: "https://example.test"}); err != nil {
		t.Fatalf("OpenPage() error = %v", err)
	}
	if _, err := worker.CaptureScreenshot(
		context.Background(), ScreenshotRequest{URL: "https://example.test"},
	); err != nil {
		t.Fatalf("CaptureScreenshot() error = %v", err)
	}
	metadata, ok := worker.(metadataWorker)
	if !ok {
		t.Fatal("worker does not implement metadataWorker")
	}
	if _, err := metadata.ResponseMetadata(
		context.Background(), ResponseMetadataRequest{URL: "https://example.test"},
	); !errors.Is(err, ErrCapabilityUnsupported) {
		t.Fatalf("ResponseMetadata(unsupported) error = %v, want ErrCapabilityUnsupported", err)
	}
	pdf, ok := worker.(pdfWorker)
	if !ok {
		t.Fatal("worker does not implement pdfWorker")
	}
	if _, err := pdf.CapturePDF(
		context.Background(), PDFRequest{URL: "https://example.test"},
	); !errors.Is(err, ErrCapabilityUnsupported) {
		t.Fatalf("CapturePDF(unsupported) error = %v, want ErrCapabilityUnsupported", err)
	}
	if err := pool.Close(); err != nil {
		t.Fatalf("Pool.Close() error = %v", err)
	}
	if connection.closes != 1 {
		t.Fatalf("connection closes = %d, want 1", connection.closes)
	}
}

func TestContainerPoolConnectorCarriesReadOnlyPolicy(t *testing.T) {
	connector := containerPoolConnector(poolConfig{
		engine:        EngineChrome,
		requestPolicy: ReadOnlyRequestPolicy(),
	})
	value := reflect.ValueOf(connector)
	if value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	policyField := value.FieldByName("RequestPolicy")
	if !policyField.IsValid() || !policyField.CanInterface() {
		t.Fatalf("connector = %T, missing readable RequestPolicy", connector)
	}
	policy, ok := policyField.Interface().(RequestPolicy)
	if !ok || policy.Mode != ModeReadOnly {
		t.Fatalf("connector policy = %v, want readonly", policyField.Interface())
	}
}

func TestContainerPoolLaunchFailureDoesNotFallbackToHost(t *testing.T) {
	runtime := &fakeOCIRuntime{ensureErr: errFakeRuntime}
	pool := NewPool(1, WithContainerPool(ContainerPoolOptions{
		Runtime: runtime, DataRoot: t.TempDir(),
		Connector: &fakeContainerConnector{connection: &fakeContainerBrowserConnection{}},
	}))
	t.Cleanup(func() { _ = pool.Close() })
	if _, err := pool.Acquire(context.Background()); !errors.Is(err, ErrContainerLaunch) {
		t.Fatalf("Acquire(launch failure) error = %v, want ErrContainerLaunch", err)
	}
	if len(runtime.containers) != 0 {
		t.Fatalf("containers = %#v, host fallback suspected", runtime.containers)
	}
}

func TestContainerPoolIncompatibleConnectorCleansUp(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	pool := NewPool(1, WithContainerPool(ContainerPoolOptions{
		Runtime: runtime, DataRoot: t.TempDir(),
		Connector:  &fakeContainerConnector{},
		ProxyProbe: func(context.Context, string, int) error { return nil },
	}))
	t.Cleanup(func() { _ = pool.Close() })
	if _, err := pool.Acquire(context.Background()); !errors.Is(err, ErrCapabilityUnsupported) {
		t.Fatalf("Acquire(incompatible connector) error = %v, want ErrCapabilityUnsupported", err)
	}
	if !containsString(runtime.removed, "container-id") || !containsString(runtime.removed, "proxy-id") {
		t.Fatalf("removed = %#v, want cleanup", runtime.removed)
	}
}

func TestContainerPoolCloseJoinsWorkerErrors(t *testing.T) {
	server := newBrowserVersionServer(t, "ws://debug")
	runtime := &fakeOCIRuntime{
		removeErr: errFakeRuntime,
		containerState: oci.ContainerState{
			ID: "container-id", Running: true,
			Ports: []oci.PortBinding{{HostIP: "127.0.0.1", HostPort: serverPort(t, server), ContainerPort: 9222}},
		},
	}
	pool := NewPool(1, WithContainerPool(ContainerPoolOptions{
		Runtime: runtime, DataRoot: t.TempDir(),
		Connector: &fakeContainerConnector{connection: &fakeContainerBrowserConnection{
			closeErr: errFakeRuntime,
		}},
		ProxyProbe: func(context.Context, string, int) error { return nil },
	}))
	if _, err := pool.Acquire(context.Background()); err != nil {
		t.Fatalf("Acquire() error = %v", err)
	}
	if err := pool.Close(); !errors.Is(err, errFakeRuntime) {
		t.Fatalf("Pool.Close() error = %v, want worker error", err)
	}
	if !containsString(runtime.removed, "container-id") || !containsString(runtime.removed, "proxy-id") {
		t.Fatalf("removed = %#v, want attempted cleanup", runtime.removed)
	}
}

func TestContainerPoolStateDirAndRootFailure(t *testing.T) {
	dir, err := containerPoolStateDir("", "profile")
	if err != nil {
		t.Fatalf("containerPoolStateDir(temp) error = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if dir == "" {
		t.Fatal("containerPoolStateDir(temp) = empty")
	}
	rootFile := filepath.Join(t.TempDir(), "root-file")
	if err := os.WriteFile(rootFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write root file: %v", err)
	}
	if _, err := containerPoolStateDir(rootFile, "profile"); err == nil {
		t.Fatal("containerPoolStateDir(file root) error = nil")
	}
}
