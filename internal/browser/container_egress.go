package browser

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

type egressProxy struct {
	name      string
	container oci.Container
	relayHost string
	relayPort int
}

//nolint:gocyclo // Proxy reuse, relay validation and cleanup stay explicit.
func (launcher *ContainerLauncher) ensureEgressProxy(ctx context.Context, request LaunchRequest) (egressProxy, error) {
	if launcher.runtime == nil {
		return egressProxy{}, fmt.Errorf("%w: runtime unavailable", ErrContainerLaunch)
	}
	if strings.TrimSpace(launcher.proxyImage) == "" {
		return egressProxy{}, fmt.Errorf("%w: egress proxy image is empty", ErrContainerLaunch)
	}
	if err := ctx.Err(); err != nil {
		return egressProxy{}, err
	}
	if _, err := launcher.runtime.EnsureNetwork(ctx, oci.NetworkSpec{
		Name: launcher.networkName, Internal: true,
		Labels: map[string]string{"skixx.managed": "true"},
	}); err != nil {
		return egressProxy{}, fmt.Errorf("%w: ensure internal network: %w", ErrContainerLaunch, err)
	}
	if _, err := launcher.runtime.EnsureNetwork(ctx, oci.NetworkSpec{
		Name: launcher.proxyNetworkName, Internal: false,
		Labels: map[string]string{"skixx.managed": "true"},
	}); err != nil {
		return egressProxy{}, fmt.Errorf("%w: ensure external network: %w", ErrContainerLaunch, err)
	}

	proxyName := egressProxyName(request)
	existing, err := launcher.runtime.ListContainers(ctx, oci.LabelSelector{
		"skixx.managed": "true",
		"skixx.role":    "egress-proxy",
		"skixx.network": launcher.networkName,
		"skixx.scope":   normalizedScope(request.Scope),
		"skixx.profile": normalizedBrowserProfile(request.Profile),
	})
	if err != nil {
		return egressProxy{}, fmt.Errorf("%w: list egress proxies: %w", ErrContainerLaunch, err)
	}
	for _, state := range existing {
		if !state.Running {
			_ = launcher.runtime.RemoveContainer(ctx, state.ID)
			continue
		}
		relayHost, relayPort, relayErr := proxyRelayPort(state)
		if relayErr != nil {
			if removeErr := launcher.runtime.RemoveContainer(ctx, state.ID); removeErr != nil {
				return egressProxy{}, fmt.Errorf("%w: remove legacy egress proxy: %w", ErrContainerLaunch, removeErr)
			}
			continue
		}
		if probeErr := launcher.waitProxyPort(ctx, state); probeErr != nil {
			return egressProxy{}, probeErr
		}
		name := state.Name
		if name == "" {
			name = proxyName
		}
		return egressProxy{
			name: name, container: oci.Container{ID: state.ID, Name: name},
			relayHost: relayHost, relayPort: relayPort,
		}, nil
	}

	spec := launcher.proxyContainerSpec(request)
	container, err := launcher.runtime.CreateContainer(ctx, spec)
	if err != nil {
		return egressProxy{}, fmt.Errorf("%w: create egress proxy: %w", ErrContainerLaunch, err)
	}
	cleanup := func(cause error) (egressProxy, error) {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), launcher.stopTimeout)
		defer cancel()
		stopErr := launcher.runtime.StopContainer(cleanupCtx, container.ID, launcher.stopTimeout)
		removeErr := launcher.runtime.RemoveContainer(cleanupCtx, container.ID)
		return egressProxy{}, errors.Join(cause, stopErr, removeErr)
	}
	if startErr := launcher.runtime.StartContainer(ctx, container.ID); startErr != nil {
		return cleanup(fmt.Errorf("%w: start egress proxy: %w", ErrContainerLaunch, startErr))
	}
	state, err := launcher.runtime.InspectContainer(ctx, container.ID)
	if err != nil {
		return cleanup(fmt.Errorf("%w: inspect egress proxy: %w", ErrContainerLaunch, err))
	}
	if probeErr := launcher.waitProxyPort(ctx, state); probeErr != nil {
		return cleanup(probeErr)
	}
	relayHost, relayPort, relayErr := proxyRelayPort(state)
	if relayErr != nil {
		return cleanup(fmt.Errorf("%w: %w", ErrContainerLaunch, relayErr))
	}
	return egressProxy{
		name: spec.Name, container: container,
		relayHost: relayHost, relayPort: relayPort,
	}, nil
}

func (launcher *ContainerLauncher) proxyContainerSpec(request LaunchRequest) oci.ContainerSpec {
	securityOpts := []string{"no-new-privileges"}
	if launcher.proxySeccomp != "" {
		securityOpts = append(securityOpts, "seccomp="+launcher.proxySeccomp)
	}
	return oci.ContainerSpec{
		Name:  egressProxyName(request),
		Image: launcher.proxyImage,
		Env:   proxyEnvironment(launcher.proxyEnv, containerName(request)+":9222"),
		Labels: map[string]string{
			"skixx.managed":   "true",
			"skixx.role":      "egress-proxy",
			"skixx.network":   launcher.networkName,
			"skixx.scope":     normalizedScope(request.Scope),
			"skixx.profile":   normalizedBrowserProfile(request.Profile),
			"skixx.engine":    string(normalizedProfileEngine(request.Engine)),
			"skixx.isolation": string(IsolationContainer),
		},
		User:         "1000:1000",
		UserNS:       "keep-id",
		ReadOnly:     true,
		PidsLimit:    egressProxyPidsLimit,
		CapDrop:      []string{"ALL"},
		SecurityOpts: securityOpts,
		Init:         true,
		Networks:     []string{launcher.networkName, launcher.proxyNetworkName},
		Publish: []oci.PortBinding{
			{
				HostIP: "127.0.0.1", HostPort: 0,
				ContainerPort: egressProxyPort, Protocol: "tcp",
			},
			{
				HostIP: "127.0.0.1", HostPort: 0,
				ContainerPort: egressRelayPort, Protocol: "tcp",
			},
		},
		Tmpfs: []oci.Tmpfs{{Destination: "/tmp", Size: egressProxyTmpBytes}},
	}
}

func egressProxyName(request LaunchRequest) string {
	return "skixx-egress-" + normalizedScope(request.Scope) + "-" + ProfileHash(request.Profile)[:12]
}

func proxyEnvironment(extra map[string]string, relayTarget string) map[string]string {
	env := map[string]string{
		"SKIXX_EGRESS_LISTEN":    "0.0.0.0:" + strconv.Itoa(egressProxyPort),
		"SKIXX_CDP_RELAY_LISTEN": "0.0.0.0:" + strconv.Itoa(egressRelayPort),
		"SKIXX_CDP_RELAY_TARGET": relayTarget,
	}
	maps.Copy(env, extra)
	return env
}

func (launcher *ContainerLauncher) waitProxyPort(ctx context.Context, state oci.ContainerState) error {
	hostPort, hostIP, err := proxyPort(state)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrContainerLaunch, err)
	}
	if launcher.proxyProbe != nil {
		if err := launcher.proxyProbe(ctx, hostIP, hostPort); err != nil {
			return fmt.Errorf("%w: egress proxy not ready: %w", ErrContainerLaunch, err)
		}
		return nil
	}
	deadline := time.Now().Add(launcher.cdpTimeout)
	for {
		conn, dialErr := (&net.Dialer{Timeout: time.Second}).DialContext(
			ctx, "tcp", net.JoinHostPort(hostIP, strconv.Itoa(hostPort)),
		)
		if dialErr == nil {
			_ = conn.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: egress proxy port timeout: %w", ErrContainerLaunch, dialErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func proxyRelayPort(state oci.ContainerState) (string, int, error) {
	for _, binding := range state.Ports {
		if binding.ContainerPort != egressRelayPort || binding.HostPort <= 0 {
			continue
		}
		hostIP := binding.HostIP
		if hostIP == "" {
			hostIP = "127.0.0.1"
		}
		if !isLoopbackHost(hostIP) {
			return "", 0, fmt.Errorf("CDP relay published on non-loopback host %q", hostIP)
		}
		return hostIP, binding.HostPort, nil
	}
	return "", 0, fmt.Errorf("CDP relay port %d not published", egressRelayPort)
}

func proxyPort(state oci.ContainerState) (int, string, error) {
	for _, binding := range state.Ports {
		if binding.ContainerPort != egressProxyPort || binding.HostPort <= 0 {
			continue
		}
		hostIP := binding.HostIP
		if hostIP == "" {
			hostIP = "127.0.0.1"
		}
		if !isLoopbackHost(hostIP) {
			return 0, "", fmt.Errorf("egress proxy published on non-loopback host %q", hostIP)
		}
		return binding.HostPort, hostIP, nil
	}
	return 0, "", fmt.Errorf("egress proxy port %d not published", egressProxyPort)
}

// forgetProxy drops ownership after another reaper removed the proxy.
func (launcher *ContainerLauncher) forgetProxy(containerID string) {
	if launcher == nil || containerID == "" {
		return
	}
	launcher.proxyMu.Lock()
	if launcher.proxy.container.ID == containerID {
		launcher.proxy = egressProxy{}
		launcher.proxyMu.Unlock()
		launcher.untrackContainer(containerID)
		return
	}
	launcher.proxyMu.Unlock()
}

// CloseBrowser stops and removes one browser container owned by this launcher.
func (launcher *ContainerLauncher) CloseBrowser(ctx context.Context, containerID string) error {
	if launcher == nil {
		return nil
	}
	launcher.clearCDPToken(containerID)
	if strings.TrimSpace(containerID) == "" {
		return fmt.Errorf("%w: container ID is empty", ErrContainerLaunch)
	}
	if launcher.runtime == nil {
		return fmt.Errorf("%w: runtime unavailable", ErrContainerLaunch)
	}
	stopErr := launcher.runtime.StopContainer(ctx, containerID, launcher.stopTimeout)
	removeErr := launcher.runtime.RemoveContainer(ctx, containerID)
	if removeErr == nil {
		launcher.untrackContainer(containerID)
	}
	return errors.Join(stopErr, removeErr)
}

// Close stops and removes the proxy owned by this launcher.
func (launcher *ContainerLauncher) Close(ctx context.Context) error {
	if launcher == nil {
		return nil
	}
	launcher.proxyMu.Lock()
	defer launcher.proxyMu.Unlock()
	if launcher.proxy.container.ID == "" {
		return nil
	}
	proxy := launcher.proxy
	launcher.proxy = egressProxy{}
	if launcher.runtime == nil {
		return fmt.Errorf("%w: runtime unavailable", ErrContainerLaunch)
	}
	stopErr := launcher.runtime.StopContainer(ctx, proxy.container.ID, launcher.stopTimeout)
	removeErr := launcher.runtime.RemoveContainer(ctx, proxy.container.ID)
	if removeErr == nil {
		launcher.untrackContainer(proxy.container.ID)
	}
	return errors.Join(stopErr, removeErr)
}
