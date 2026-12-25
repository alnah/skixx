package supervisor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/alnah/skixx/internal/browser"
)

// Client talks to the local Skixx daemon.
type Client struct {
	options ClientOptions

	mu         sync.Mutex
	endpoint   *Endpoint
	httpClient *http.Client
}

// NewClient creates a daemon client.
func NewClient(options ClientOptions) *Client {
	if options.RuntimeDir == "" {
		options.RuntimeDir = DefaultRuntimeDir()
	}
	return &Client{options: options}
}

// Health returns the daemon health, starting the daemon when necessary.
func (client *Client) Health(ctx context.Context) (Health, error) {
	if err := ctx.Err(); err != nil {
		return Health{}, err
	}

	client.mu.Lock()
	defer client.mu.Unlock()
	return client.ensureLocked(ctx)
}

// Shutdown asks the daemon to stop and waits until its runtime file is gone,
// which happens only after browser resources close. It is idempotent: a
// missing runtime file, or one left by a dead daemon, is treated as stopped,
// and a daemon that is already stopping is awaited instead of reported as
// unavailable. It returns the context error when canceled and
// ErrDaemonUnavailable when the shutdown budget expires.
func (client *Client) Shutdown(ctx context.Context) error {
	client.mu.Lock()
	defer client.mu.Unlock()

	runtime, err := ReadRuntime(client.options.RuntimeDir)
	if errors.Is(err, os.ErrNotExist) {
		client.clearEndpointLocked()
		return nil
	}
	if err != nil {
		client.forgetRuntimeLocked()
		return nil
	}

	client.setEndpointLocked(runtime)
	callErr := client.callLocked(ctx, MethodShutdown, nil)
	if errors.Is(callErr, ErrDaemonAuth) {
		return callErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	// A failed shutdown call is expected when the daemon is already stopping:
	// it closes its listener before browser resources finish closing. Keep
	// waiting for the runtime file instead of removing it and reporting a
	// premature stop. A dead daemon leaves a stale runtime file, so drop it.
	if callErr != nil && !processAlive(runtime.PID) {
		client.forgetRuntimeLocked()
		return nil
	}
	return client.waitStoppedLocked(ctx)
}

// waitStoppedLocked waits until the daemon removes its runtime file, which it
// does only after closing browser resources. It returns nil once the file is
// gone, the context error when canceled, and ErrDaemonUnavailable after the
// shutdown budget.
func (client *Client) waitStoppedLocked(ctx context.Context) error {
	deadline := time.Now().Add(defaultShutdownWait)
	for {
		_, statErr := os.Stat(RuntimePath(client.options.RuntimeDir))
		if errors.Is(statErr, os.ErrNotExist) {
			client.clearEndpointLocked()
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: shutdown timed out", ErrDaemonUnavailable)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// Close releases idle HTTP connections.
func (client *Client) Close() error {
	client.mu.Lock()
	defer client.mu.Unlock()
	client.clearEndpointLocked()
	return nil
}

func (client *Client) ensureLocked(ctx context.Context) (Health, error) {
	for range daemonProbeAttempts {
		health, found, retry, err := client.probeLocked(ctx)
		if err == nil && found {
			return health, nil
		}
		if retry {
			continue
		}
		if err != nil && isDaemonIdentityError(err) {
			return Health{}, err
		}
		break
	}
	return client.startDaemonLocked(ctx)
}

func (client *Client) probeLocked(ctx context.Context) (Health, bool, bool, error) {
	if client.endpoint != nil {
		health, err := client.healthLocked(ctx)
		if err == nil {
			return health, true, false, nil
		}
		if isDaemonIdentityError(err) {
			if client.replaceChangedEndpointLocked() {
				return Health{}, false, true, nil
			}
			if client.endpointRuntimeDeadLocked() {
				client.clearEndpointLocked()
				return Health{}, false, false, nil
			}
			return Health{}, false, false, err
		}
		client.clearEndpointLocked()
	}

	runtime, err := ReadRuntime(client.options.RuntimeDir)
	if err != nil {
		//nolint:nilerr // Missing or corrupt runtime means there is no daemon to probe.
		return Health{}, false, false, nil
	}
	client.setEndpointLocked(runtime)
	health, healthErr := client.healthLocked(ctx)
	if healthErr == nil {
		return health, true, false, nil
	}
	if isDaemonIdentityError(healthErr) {
		if client.replaceChangedEndpointLocked() {
			return Health{}, false, true, nil
		}
		if !processAlive(runtime.PID) {
			client.clearEndpointLocked()
			return Health{}, false, false, nil
		}
		return Health{}, false, false, healthErr
	}
	client.clearEndpointLocked()
	return Health{}, false, false, healthErr
}

func (client *Client) startDaemonLocked(ctx context.Context) (Health, error) {
	if client.options.CommandFunc == nil {
		return Health{}, fmt.Errorf("%w: no daemon command configured", ErrDaemonUnavailable)
	}
	spec := DaemonSpec{
		RuntimeDir:             client.options.RuntimeDir,
		Version:                client.options.Version,
		BrowserBin:             client.options.BrowserBin,
		BrowserEngine:          client.options.BrowserEngine,
		BrowserBackend:         client.options.BrowserBackend,
		BrowserIsolation:       client.options.BrowserIsolation,
		BrowserMode:            client.options.BrowserMode,
		BrowserApprovalHosts:   client.options.BrowserApprovalHosts,
		BrowserCriticalActions: client.options.BrowserCriticalActions,
		BrowserAllowHosts:      client.options.BrowserAllowHosts,
		BrowserAllowPorts:      client.options.BrowserAllowPorts,
		BrowserImage:           client.options.BrowserImage,
		BrowserSeccompProfile:  client.options.BrowserSeccompProfile,
	}
	if startErr := client.options.CommandFunc(ctx, spec); startErr != nil {
		return Health{}, fmt.Errorf("%w: %w", ErrDaemonUnavailable, startErr)
	}
	return client.waitForDaemonLocked(ctx)
}

func (client *Client) replaceChangedEndpointLocked() bool {
	current, err := ReadRuntime(client.options.RuntimeDir)
	if err != nil {
		return false
	}
	if client.endpoint != nil &&
		current.Token == client.endpoint.Token &&
		current.Address == client.endpoint.Address {
		return false
	}
	client.setEndpointLocked(current)
	return true
}

func (client *Client) endpointRuntimeDeadLocked() bool {
	current, err := ReadRuntime(client.options.RuntimeDir)
	if err != nil {
		return true
	}
	return !processAlive(current.PID)
}

func (client *Client) waitForDaemonLocked(ctx context.Context) (Health, error) {
	deadline := time.Now().Add(defaultHealthTimeout)
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Health{}, ctxErr
		}

		runtime, err := ReadRuntime(client.options.RuntimeDir)
		if err == nil {
			client.setEndpointLocked(runtime)
			health, healthErr := client.healthLocked(ctx)
			if healthErr == nil {
				return health, nil
			}
			if isDaemonIdentityError(healthErr) && processAlive(runtime.PID) {
				return Health{}, healthErr
			}
			client.clearEndpointLocked()
		}

		if time.Now().After(deadline) {
			return Health{}, fmt.Errorf("%w: daemon did not become ready", ErrDaemonUnavailable)
		}
		select {
		case <-ctx.Done():
			return Health{}, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (client *Client) healthLocked(ctx context.Context) (Health, error) {
	var health Health
	if err := client.callLocked(ctx, MethodHealth, &health); err != nil {
		return Health{}, err
	}
	if client.options.Version != "" && health.Version != client.options.Version {
		return Health{}, fmt.Errorf(
			"%w: daemon %q, client %q",
			ErrDaemonVersion,
			health.Version,
			client.options.Version,
		)
	}
	if !client.options.IgnoreDaemonConfig && health.BrowserMode != "" {
		desired := normalizedBrowserMode(client.options.BrowserMode)
		if health.BrowserMode != desired {
			return Health{}, fmt.Errorf(
				"%w: daemon browser.mode %q, client %q: run \"skixx daemon stop --yes\" to reload configuration",
				ErrDaemonConfig,
				health.BrowserMode,
				desired,
			)
		}
	}
	return health, nil
}

// FetchRenderedPage fetches one rendered page through the daemon.
func (client *Client) FetchRenderedPage(
	ctx context.Context,
	request browser.PageRequest,
) (browser.LoadedPage, error) {
	client.mu.Lock()
	defer client.mu.Unlock()

	if _, err := client.ensureLocked(ctx); err != nil {
		return browser.LoadedPage{}, err
	}

	var result FetchRenderedResult
	if err := client.callWithParamsLocked(ctx, MethodFetchRendered, FetchRenderedParams{
		URL:       request.URL,
		MaxBytes:  request.MaxBytes,
		Headers:   request.Headers,
		UserAgent: request.UserAgent,
		Engine:    string(request.Engine),
	}, &result); err != nil {
		return browser.LoadedPage{}, err
	}
	return browser.LoadedPage{
		URL:     result.URL,
		HTML:    result.HTML,
		Status:  result.Status,
		Timings: result.Timings,
	}, nil
}
func (client *Client) setEndpointLocked(runtime Runtime) {
	endpoint := &Endpoint{
		Network: runtime.Network,
		Address: runtime.Address,
		Token:   runtime.Token,
	}
	if client.endpoint != nil && *client.endpoint == *endpoint {
		return
	}
	client.endpoint = endpoint
	if client.httpClient != nil {
		client.httpClient.CloseIdleConnections()
	}
	client.httpClient = client.newHTTPClientLocked()
}

func (client *Client) forgetRuntimeLocked() {
	client.clearEndpointLocked()
	removeRuntime(client.options.RuntimeDir)
}

func (client *Client) clearEndpointLocked() {
	if client.httpClient != nil {
		client.httpClient.CloseIdleConnections()
	}
	client.endpoint = nil
	client.httpClient = nil
}

func (client *Client) newHTTPClientLocked() *http.Client {
	if client.options.HTTPClient != nil {
		return client.options.HTTPClient
	}
	endpoint := client.endpoint
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if endpoint == nil {
				return nil, fmt.Errorf("%w: missing endpoint", ErrDaemonUnavailable)
			}
			return (&net.Dialer{}).DialContext(ctx, endpoint.Network, endpoint.Address)
		},
		DisableKeepAlives: true,
	}
	return &http.Client{Transport: transport, Timeout: 30 * time.Second}
}
