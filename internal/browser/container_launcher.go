package browser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

const (
	defaultContainerCDPTimeout  = 30 * time.Second
	defaultContainerStopTimeout = 10 * time.Second
	defaultContainerNetwork     = "skixx-internal"
	defaultEgressNetwork        = "skixx-external"
	defaultEgressProxyImage     = "localhost/skixx/egress:latest"
	defaultEgressProxyName      = "skixx-egress-proxy"
	egressProxyPort             = 8080
	egressRelayPort             = 9223
	egressProxyPidsLimit        = 128
	egressProxyTmpBytes         = int64(16 << 20)
	containerCDPPort            = 9222
	containerShmBytes           = int64(1 << 30)
	containerTmpBytes           = int64(64 << 20)
	containerConfigBytes        = int64(16 << 20)
	containerCacheBytes         = int64(64 << 20)
)

// ContainerLauncherOptions configures hardened browser container launches.
type ContainerLauncherOptions struct {
	Runtime             oci.Runtime
	Image               string
	NetworkName         string
	SeccompProfile      string
	ProxyImage          string
	ProxyNetworkName    string
	ProxySeccompProfile string
	ProxyEnv            map[string]string
	HTTPClient          *http.Client
	CDPTimeout          time.Duration
	StopTimeout         time.Duration
	ProxyProbe          func(context.Context, string, int) error
	ProcessGuard        ProcessGuard
}

// ContainerLauncher launches one browser container per profile.
type ContainerLauncher struct {
	runtime          oci.Runtime
	image            string
	networkName      string
	seccompProfile   string
	proxyImage       string
	proxyNetworkName string
	proxySeccomp     string
	proxyEnv         map[string]string
	httpClient       *http.Client
	cdpTimeout       time.Duration
	stopTimeout      time.Duration
	proxyProbe       func(context.Context, string, int) error
	proxy            egressProxy
	proxyMu          sync.Mutex
	seccompMu        sync.Mutex
	authMu           sync.Mutex
	authTokens       map[string]string
	guard            ProcessGuard
	trackMu          sync.Mutex
	tracked          map[string]struct{}
}

// NewContainerLauncher creates a container-backed persistent launcher.
func NewContainerLauncher(options ContainerLauncherOptions) *ContainerLauncher {
	networkName := strings.TrimSpace(options.NetworkName)
	if networkName == "" {
		networkName = defaultContainerNetwork
	}
	image := strings.TrimSpace(options.Image)
	proxyImage := strings.TrimSpace(options.ProxyImage)
	if proxyImage == "" {
		proxyImage = defaultEgressProxyImage
	}
	proxyNetwork := strings.TrimSpace(options.ProxyNetworkName)
	if proxyNetwork == "" {
		proxyNetwork = defaultEgressNetwork
	}
	proxySeccomp := strings.TrimSpace(options.ProxySeccompProfile)
	if proxySeccomp == "" {
		proxySeccomp = options.SeccompProfile
	}
	httpClient := options.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 2 * time.Second}
	}
	cdpTimeout := options.CDPTimeout
	if cdpTimeout <= 0 {
		cdpTimeout = defaultContainerCDPTimeout
	}
	stopTimeout := options.StopTimeout
	if stopTimeout <= 0 {
		stopTimeout = defaultContainerStopTimeout
	}
	return &ContainerLauncher{
		runtime:          options.Runtime,
		image:            image,
		networkName:      networkName,
		seccompProfile:   options.SeccompProfile,
		proxyImage:       proxyImage,
		proxyNetworkName: proxyNetwork,
		proxySeccomp:     proxySeccomp,
		proxyEnv:         options.ProxyEnv,
		httpClient:       httpClient,
		cdpTimeout:       cdpTimeout,
		stopTimeout:      stopTimeout,
		proxyProbe:       options.ProxyProbe,
		authTokens:       make(map[string]string),
		guard:            options.ProcessGuard,
		tracked:          make(map[string]struct{}),
	}
}

// LaunchBrowser creates, starts, and waits for a browser container.
func (launcher *ContainerLauncher) LaunchBrowser(
	ctx context.Context,
	request LaunchRequest,
) (LaunchResult, error) {
	if launcher.runtime == nil {
		return LaunchResult{}, fmt.Errorf("%w: runtime unavailable", ErrContainerLaunch)
	}
	engine, err := containerRequestEngine(request.Engine)
	if err != nil {
		return LaunchResult{}, err
	}
	request.Engine = engine
	if strings.TrimSpace(request.DataDir) == "" {
		return LaunchResult{}, fmt.Errorf("%w: data directory is empty", ErrContainerLaunch)
	}
	downloadDir, dirErr := prepareLaunchDirectories(request.DataDir)
	if dirErr != nil {
		return LaunchResult{}, dirErr
	}
	if err = launcher.resolveSeccomp(request); err != nil {
		return LaunchResult{}, err
	}
	if err = ctx.Err(); err != nil {
		return LaunchResult{}, err
	}

	launcher.proxyMu.Lock()
	proxy, err := launcher.ensureEgressProxy(ctx, request)
	if err == nil {
		launcher.proxy = proxy
	}
	launcher.proxyMu.Unlock()
	if err != nil {
		return LaunchResult{}, err
	}
	launcher.trackContainer(proxy.container.ID)
	cdpToken, err := containerCDPTokenFor(request)
	if err != nil {
		return LaunchResult{}, err
	}
	container, debugURL, err := launcher.startBrowserContainer(ctx, request, proxy, cdpToken)
	if err != nil {
		return LaunchResult{}, err
	}
	if cdpToken != "" {
		launcher.setCDPToken(container.ID, cdpToken)
	}
	return LaunchResult{
		DebugURL:      debugURL,
		ContainerID:   container.ID,
		ContainerName: container.Name,
		Isolation:     IsolationContainer,
		DownloadDir:   downloadDir,
	}, nil
}

func containerRequestEngine(engine Engine) (Engine, error) {
	switch engine {
	case "":
		return EngineChrome, nil
	case EngineMoli, EngineObscura, EngineChrome:
		return engine, nil
	default:
		return "", fmt.Errorf("browser container engine %q: %w", engine, ErrEngineUnknown)
	}
}

func (launcher *ContainerLauncher) imageFor(engine Engine) string {
	if image := strings.TrimSpace(launcher.image); image != "" {
		return image
	}
	return DefaultImageForEngine(engine)
}

func containerCDPTokenFor(request LaunchRequest) (string, error) {
	if request.Engine != EngineObscura {
		return "", nil
	}
	token, err := newContainerCDPToken()
	if err != nil {
		return "", fmt.Errorf("%w: create CDP token: %w", ErrContainerLaunch, err)
	}
	return token, nil
}

func writeBrowserEnvFile(token string) (string, error) {
	if strings.TrimSpace(token) == "" {
		return "", nil
	}
	file, err := os.CreateTemp("", "skixx-browser-env-*")
	if err != nil {
		return "", fmt.Errorf("create env file: %w", err)
	}
	path := file.Name()
	if _, err := file.WriteString("OBSCURA_CDP_TOKEN=" + token + "\n"); err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return "", fmt.Errorf("write env file: %w", err)
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("close env file: %w", err)
	}
	return path, nil
}

func (launcher *ContainerLauncher) startBrowserContainer(
	ctx context.Context,
	request LaunchRequest,
	proxy egressProxy,
	cdpToken string,
) (oci.Container, string, error) {
	envFile, err := writeBrowserEnvFile(cdpToken)
	if err != nil {
		return oci.Container{}, "", fmt.Errorf("%w: write CDP env file: %w", ErrContainerLaunch, err)
	}
	spec := launcher.containerSpec(request, proxy.name)
	spec.EnvFile = envFile
	container, err := launcher.createContainer(ctx, spec)
	if envFile != "" {
		_ = os.Remove(envFile)
	}
	if err != nil {
		return oci.Container{}, "", fmt.Errorf("%w: create container: %w", ErrContainerLaunch, err)
	}
	launcher.trackContainer(container.ID)
	cleanup := func(cause error) (oci.Container, string, error) {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), launcher.stopTimeout)
		defer cancel()
		stopErr := launcher.runtime.StopContainer(cleanupCtx, container.ID, launcher.stopTimeout)
		removeErr := launcher.runtime.RemoveContainer(cleanupCtx, container.ID)
		if removeErr == nil {
			launcher.untrackContainer(container.ID)
		}
		launcher.clearCDPToken(container.ID)
		return oci.Container{}, "", errors.Join(cause, stopErr, removeErr)
	}
	if startErr := launcher.runtime.StartContainer(ctx, container.ID); startErr != nil {
		return cleanup(fmt.Errorf("%w: start container: %w", ErrContainerLaunch, startErr))
	}
	if _, inspectErr := launcher.runtime.InspectContainer(ctx, container.ID); inspectErr != nil {
		return cleanup(fmt.Errorf("%w: inspect container: %w", ErrContainerLaunch, inspectErr))
	}
	debugURL, err := launcher.waitForCDP(ctx, proxy.relayHost, proxy.relayPort, cdpToken)
	if err != nil {
		return cleanup(fmt.Errorf("%w: wait for CDP relay: %w", ErrContainerLaunch, err))
	}
	debugURL, err = relayDebugURL(debugURL, proxy.relayHost, proxy.relayPort)
	if err != nil {
		return cleanup(fmt.Errorf("%w: rewrite CDP relay URL: %w", ErrContainerLaunch, err))
	}
	if _, infoErr := launcher.runtime.Info(ctx); infoErr != nil {
		return cleanup(fmt.Errorf("%w: inspect runtime: %w", ErrContainerLaunch, infoErr))
	}
	return container, debugURL, nil
}

func relayDebugURL(raw string, host string, port int) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "ws" && parsed.Scheme != "wss" {
		return "", fmt.Errorf("unsupported CDP scheme %q", parsed.Scheme)
	}
	parsed.Host = net.JoinHostPort(host, strconv.Itoa(port))
	if parsed.Path == "" {
		parsed.Path = "/"
	}
	return parsed.String(), nil
}

func prepareLaunchDirectories(dataDir string) (string, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return "", fmt.Errorf("%w: create data directory: %w", ErrContainerLaunch, err)
	}
	removeStaleChromeLocks(dataDir)
	downloadDir := filepath.Join(filepath.Dir(dataDir), "downloads")
	if err := os.MkdirAll(downloadDir, 0o700); err != nil {
		return "", fmt.Errorf("%w: create download directory: %w", ErrContainerLaunch, err)
	}
	return downloadDir, nil
}

func removeStaleChromeLocks(dataDir string) {
	for _, name := range []string{"SingletonLock", "SingletonCookie", "SingletonSocket"} {
		_ = os.Remove(filepath.Join(dataDir, name))
	}
}

func (launcher *ContainerLauncher) createContainer(ctx context.Context, spec oci.ContainerSpec) (oci.Container, error) {
	const attempts = 20
	for attempt := 0; ; attempt++ {
		container, err := launcher.runtime.CreateContainer(ctx, spec)
		if err == nil || !errors.Is(err, oci.ErrMountUnavailable) || attempt >= attempts-1 {
			return container, err
		}
		select {
		case <-ctx.Done():
			return oci.Container{}, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (launcher *ContainerLauncher) resolveSeccomp(request LaunchRequest) error {
	launcher.seccompMu.Lock()
	defer launcher.seccompMu.Unlock()
	if strings.TrimSpace(launcher.seccompProfile) != "" {
		return nil
	}
	path, err := DefaultSeccompProfile(filepath.Dir(request.DataDir))
	if err != nil {
		return err
	}
	launcher.seccompProfile = path
	if strings.TrimSpace(launcher.proxySeccomp) == "" {
		launcher.proxySeccomp = path
	}
	return nil
}

func (launcher *ContainerLauncher) containerSpec(
	request LaunchRequest,
	proxyName string,
) oci.ContainerSpec {
	switch request.Engine {
	case EngineMoli:
		return launcher.moliContainerSpec(request, proxyName)
	case EngineObscura:
		return launcher.obscuraContainerSpec(request, proxyName)
	default:
		if request.Engine == "" {
			request.Engine = EngineChrome
		}
		return launcher.chromeContainerSpec(request, proxyName)
	}
}

func (launcher *ContainerLauncher) chromeContainerSpec(request LaunchRequest, proxyName string) oci.ContainerSpec {
	labels := map[string]string{
		"skixx.managed":     "true",
		"skixx.role":        "browser",
		"skixx.network":     launcher.networkName,
		"skixx.scope":       normalizedScope(request.Scope),
		"skixx.profile":     normalizedBrowserProfile(request.Profile),
		"skixx.engine":      string(EngineChrome),
		"skixx.instance_id": request.InstanceID,
		"skixx.isolation":   string(IsolationContainer),
	}
	securityOpts := []string{"no-new-privileges"}
	if launcher.seccompProfile != "" {
		securityOpts = append(securityOpts, "seccomp="+launcher.seccompProfile)
	}
	return oci.ContainerSpec{
		Name:  containerName(request),
		Image: launcher.imageFor(EngineChrome),
		Command: []string{
			"--headless=new",
			"--disable-gpu",
			"--disable-breakpad",
			"--remote-debugging-address=0.0.0.0",
			"--remote-debugging-port=9222",
			"--user-data-dir=/home/skixx/chrome-data",
			"--no-first-run",
			"--proxy-server=http://" + proxyName + ":" + strconv.Itoa(egressProxyPort),
			"--proxy-bypass-list=<-loopback>",
		},
		Env:          map[string]string{"HOME": "/home/skixx"},
		Labels:       labels,
		User:         "1000:1000",
		UserNS:       "keep-id",
		ReadOnly:     true,
		PidsLimit:    512,
		CapDrop:      []string{"ALL"},
		CapAdd:       []string{"SYS_CHROOT"},
		SecurityOpts: securityOpts,
		Init:         true,
		ShmSize:      containerShmBytes,
		Networks:     []string{launcher.networkName},
		Mounts: []oci.Mount{
			{
				Type:        "bind",
				Source:      request.DataDir,
				Destination: "/home/skixx/chrome-data",
			},
			{
				Type:        "bind",
				Source:      filepath.Join(filepath.Dir(request.DataDir), "downloads"),
				Destination: "/home/skixx/downloads",
			},
		},
		Tmpfs: []oci.Tmpfs{
			{Destination: "/tmp", Size: containerTmpBytes},
			{Destination: "/dev/shm", Size: containerShmBytes},
			{Destination: "/home/skixx/.config", Size: containerConfigBytes},
			{Destination: "/home/skixx/.cache", Size: containerCacheBytes},
		},
	}
}

func (launcher *ContainerLauncher) moliContainerSpec(request LaunchRequest, proxyName string) oci.ContainerSpec {
	labels := map[string]string{
		"skixx.managed":     "true",
		"skixx.role":        "browser",
		"skixx.network":     launcher.networkName,
		"skixx.scope":       normalizedScope(request.Scope),
		"skixx.profile":     normalizedBrowserProfile(request.Profile),
		"skixx.engine":      string(EngineMoli),
		"skixx.instance_id": request.InstanceID,
		"skixx.isolation":   string(IsolationContainer),
	}
	securityOpts := []string{"no-new-privileges"}
	if launcher.seccompProfile != "" {
		securityOpts = append(securityOpts, "seccomp="+launcher.seccompProfile)
	}
	proxyURL := "http://" + proxyName + ":" + strconv.Itoa(egressProxyPort)
	return oci.ContainerSpec{
		Name:  containerName(request),
		Image: launcher.imageFor(EngineMoli),
		Command: []string{
			"serve",
			"--host", "127.0.0.1",
			"--port", "9222",
			"--lazy",
			"--resource",
			"--profile-dir", "/home/skixx/moli-profile",
			"--http-proxy", proxyURL,
		},
		Env:          map[string]string{"HOME": "/home/skixx"},
		Labels:       labels,
		User:         "1000:1000",
		UserNS:       "keep-id",
		ReadOnly:     true,
		PidsLimit:    512,
		CapDrop:      []string{"ALL"},
		CapAdd:       []string{"SYS_CHROOT"},
		SecurityOpts: securityOpts,
		Init:         true,
		ShmSize:      containerShmBytes,
		Networks:     []string{launcher.networkName},
		Mounts: []oci.Mount{
			{
				Type:        "bind",
				Source:      request.DataDir,
				Destination: "/home/skixx/moli-profile",
			},
			{
				Type:        "bind",
				Source:      filepath.Join(filepath.Dir(request.DataDir), "downloads"),
				Destination: "/home/skixx/downloads",
			},
		},
		Tmpfs: []oci.Tmpfs{
			{Destination: "/tmp", Size: containerTmpBytes},
			{Destination: "/dev/shm", Size: containerShmBytes},
			{Destination: "/home/skixx/.config", Size: containerConfigBytes},
			{Destination: "/home/skixx/.cache", Size: containerCacheBytes},
		},
	}
}

func (launcher *ContainerLauncher) obscuraContainerSpec(
	request LaunchRequest,
	proxyName string,
) oci.ContainerSpec {
	labels := map[string]string{
		"skixx.managed":     "true",
		"skixx.role":        "browser",
		"skixx.network":     launcher.networkName,
		"skixx.scope":       normalizedScope(request.Scope),
		"skixx.profile":     normalizedBrowserProfile(request.Profile),
		"skixx.engine":      string(EngineObscura),
		"skixx.instance_id": request.InstanceID,
		"skixx.isolation":   string(IsolationContainer),
	}
	securityOpts := []string{"no-new-privileges"}
	if launcher.seccompProfile != "" {
		securityOpts = append(securityOpts, "seccomp="+launcher.seccompProfile)
	}
	proxyURL := "http://" + proxyName + ":" + strconv.Itoa(egressProxyPort)
	command := []string{
		"serve",
		"--host", "0.0.0.0",
		"--port", "9222",
		"--stealth",
		"--storage-dir", "/home/skixx/obscura-storage",
		"--proxy", proxyURL,
	}
	if request.AllowPrivateNetwork {
		command = append(command, "--allow-private-network")
	}
	return oci.ContainerSpec{
		Name:         containerName(request),
		Image:        launcher.imageFor(EngineObscura),
		Command:      command,
		Env:          map[string]string{"HOME": "/home/skixx"},
		Labels:       labels,
		User:         "1000:1000",
		UserNS:       "keep-id",
		ReadOnly:     true,
		PidsLimit:    512,
		CapDrop:      []string{"ALL"},
		CapAdd:       []string{"SYS_CHROOT"},
		SecurityOpts: securityOpts,
		Init:         true,
		ShmSize:      containerShmBytes,
		Networks:     []string{launcher.networkName},
		Mounts: []oci.Mount{
			{
				Type:        "bind",
				Source:      request.DataDir,
				Destination: "/home/skixx/obscura-storage",
			},
		},
		Tmpfs: []oci.Tmpfs{
			{Destination: "/tmp", Size: containerTmpBytes},
			{Destination: "/dev/shm", Size: containerShmBytes},
			{Destination: "/home/skixx/.config", Size: containerConfigBytes},
			{Destination: "/home/skixx/.cache", Size: containerCacheBytes},
		},
	}
}

func newContainerCDPToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func (launcher *ContainerLauncher) setCDPToken(containerID string, token string) {
	if containerID == "" || token == "" {
		return
	}
	launcher.authMu.Lock()
	defer launcher.authMu.Unlock()
	if launcher.authTokens == nil {
		launcher.authTokens = make(map[string]string)
	}
	launcher.authTokens[containerID] = token
}

func (launcher *ContainerLauncher) takeCDPToken(containerID string) string {
	if containerID == "" {
		return ""
	}
	launcher.authMu.Lock()
	defer launcher.authMu.Unlock()
	token := launcher.authTokens[containerID]
	delete(launcher.authTokens, containerID)
	return token
}

func (launcher *ContainerLauncher) clearCDPToken(containerID string) {
	if containerID == "" {
		return
	}
	launcher.authMu.Lock()
	defer launcher.authMu.Unlock()
	delete(launcher.authTokens, containerID)
}

func containerName(request LaunchRequest) string {
	instance := request.InstanceID
	if len(instance) > 8 {
		instance = instance[:8]
	}
	if instance == "" {
		instance = "unknown"
	}
	return "skixx-browser-" + normalizedScope(request.Scope) + "-" + ProfileHash(request.Profile)[:12] + "-" + instance
}

func cdpPort(state oci.ContainerState) (int, string, error) {
	for _, binding := range state.Ports {
		if binding.ContainerPort != containerCDPPort || binding.HostPort <= 0 {
			continue
		}
		hostIP := binding.HostIP
		if hostIP == "" {
			hostIP = "127.0.0.1"
		}
		if !isLoopbackHost(hostIP) {
			return 0, "", fmt.Errorf("CDP published on non-loopback host %q", hostIP)
		}
		return binding.HostPort, hostIP, nil
	}
	return 0, "", fmt.Errorf("CDP port %d not published", containerCDPPort)
}

func isLoopbackHost(host string) bool {
	parsed := net.ParseIP(host)
	return parsed != nil && parsed.IsLoopback()
}

func (launcher *ContainerLauncher) waitForCDP(
	ctx context.Context,
	host string,
	port int,
	tokens ...string,
) (string, error) {
	deadline := time.Now().Add(launcher.cdpTimeout)
	for {
		debugURL, err := launcher.fetchDebugURL(ctx, host, port, tokens...)
		if err == nil {
			return debugURL, nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("timeout after %s: %w", launcher.cdpTimeout, err)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (launcher *ContainerLauncher) fetchDebugURL(
	ctx context.Context,
	host string,
	port int,
	tokens ...string,
) (string, error) {
	endpoint := "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/json/version"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	if len(tokens) > 0 {
		if token := strings.TrimSpace(tokens[0]); token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
	}
	response, err := launcher.httpClient.Do(request)
	if err != nil {
		return "", err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", fmt.Errorf("version status %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxDebuggerVersionBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxDebuggerVersionBytes {
		return "", fmt.Errorf("version response exceeds %d bytes", maxDebuggerVersionBytes)
	}
	var payload struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", err
	}
	if strings.TrimSpace(payload.WebSocketDebuggerURL) == "" {
		return "", errors.New("missing webSocketDebuggerUrl")
	}
	return payload.WebSocketDebuggerURL, nil
}
