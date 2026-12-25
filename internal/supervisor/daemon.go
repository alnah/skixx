package supervisor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/oci"
	"github.com/alnah/skixx/internal/processguard"
)

const (
	defaultReadHeaderTimeout = 5 * time.Second
	defaultHTTPIdleTimeout   = 60 * time.Second
	defaultDaemonIdleTimeout = 5 * time.Minute
	defaultReapInterval      = 30 * time.Second
	defaultReapTimeout       = 30 * time.Second
)

type daemonProcess struct {
	runtimeDir     string
	lock           *runtimeLock
	listener       net.Listener
	httpServer     *http.Server
	server         *Server
	serveErr       chan error
	cancelRequests context.CancelFunc
	cancelReaper   context.CancelFunc
	logFile        *LogFile
	processGuard   *processguard.Client
}

// Run starts a daemon and blocks until its context or a shutdown request.
func Run(ctx context.Context, options RunOptions) (runErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}

	daemon, err := startDaemon(ctx, options)
	if err != nil {
		return err
	}
	defer func() {
		runErr = errors.Join(runErr, daemon.close())
	}()
	return daemon.wait(ctx)
}

// selectContainerRuntime returns the container runtime for isolation, or nil
// when the browser runs on the host. An explicit options.OCIRuntime bypasses
// selection; otherwise selection is deferred to the first browser command so a
// missing runtime never blocks daemon startup.
func selectContainerRuntime(options RunOptions, isolation browser.Isolation) oci.Runtime {
	if isolation != browser.IsolationContainer {
		return nil
	}
	if options.OCIRuntime != nil {
		return options.OCIRuntime
	}
	selectRuntime := options.OCISelect
	if selectRuntime == nil {
		selectRuntime = oci.Select
	}
	return &lazyOCIRuntime{
		selectRuntime: selectRuntime,
		config: oci.Config{
			Backend: oci.Backend(options.BrowserBackend),
		},
	}
}

//nolint:gocyclo // Startup keeps lock, listener, runtime, server and reaper setup sequentially explicit.
func startDaemon(ctx context.Context, options RunOptions) (*daemonProcess, error) {
	runtimeDir := strings.TrimSpace(options.RuntimeDir)
	if runtimeDir == "" {
		runtimeDir = defaultRuntimeDir()
	}
	if err := prepareRuntimeDir(runtimeDir); err != nil {
		return nil, err
	}

	runtimeLock, err := acquireRuntimeLock(runtimeDir)
	if err != nil {
		return nil, err
	}

	logFile, logger, err := openDaemonLogger(options)
	if err != nil {
		_ = runtimeLock.Close()
		return nil, err
	}

	listener, network, address, err := listen(ctx, runtimeDir)
	if err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		_ = runtimeLock.Close()
		return nil, err
	}

	daemon := &daemonProcess{
		runtimeDir: runtimeDir,
		lock:       runtimeLock,
		listener:   listener,
		logFile:    logFile,
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = daemon.close()
		}
	}()

	if options.ProcessGuard {
		executable, executableErr := os.Executable()
		if executableErr != nil {
			return nil, fmt.Errorf("resolve process guard executable: %w", executableErr)
		}
		guard, guardErr := processguard.Start(executable, processguard.GuardArgs()...)
		if guardErr != nil {
			return nil, fmt.Errorf("start process guard: %w", guardErr)
		}
		daemon.processGuard = guard
	}
	var browserGuard browser.ProcessGuard
	if daemon.processGuard != nil {
		browserGuard = daemon.processGuard
	}

	token, err := newToken()
	if err != nil {
		return nil, err
	}
	startedAt := time.Now().UTC()
	policy := requestPolicyForConfig(options.BrowserMode, options.BrowserApprovalHosts, options.BrowserCriticalActions)
	proxyEnv := proxyEnvironmentForConfig(options.BrowserAllowHosts, options.BrowserAllowPorts)
	auditRecorder := options.Audit
	if auditRecorder == nil {
		auditDir := strings.TrimSpace(options.AuditDir)
		if auditDir == "" {
			auditDir = audit.DefaultDir()
		}
		recorder, auditErr := audit.NewFileRecorder(audit.FileRecorderOptions{Dir: auditDir})
		if auditErr != nil {
			return nil, fmt.Errorf("create audit recorder: %w", auditErr)
		}
		auditRecorder = recorder
	}
	isolation := browser.Isolation(options.BrowserIsolation)
	if isolation == "" {
		isolation = browser.IsolationHost
	}
	containerRuntime := selectContainerRuntime(options, isolation)
	browserImage := strings.TrimSpace(options.BrowserImage)
	engine := browser.Engine(strings.TrimSpace(options.BrowserEngine))
	if engine == "" {
		engine = browser.DefaultEngine
	}
	pools := options.Pools
	if len(pools) == 0 && options.Pool != nil {
		pools = map[browser.Engine]*browser.Pool{engine: options.Pool}
	}
	if len(pools) == 0 {
		pools = newDaemonPools(
			options, isolation, engine, policy, proxyEnv, browserImage, containerRuntime, browserGuard,
		)
	}
	server := NewServer(ServerOptions{
		Version:                options.Version,
		Token:                  token,
		StartedAt:              startedAt,
		Lifecycle:              options.Lifecycle,
		Logger:                 logger,
		Pools:                  pools,
		BrowserBin:             options.BrowserBin,
		BrowserEngine:          options.BrowserEngine,
		BrowserBackend:         options.BrowserBackend,
		BrowserIsolation:       isolation,
		BrowserImage:           browserImage,
		BrowserSeccompProfile:  options.BrowserSeccompProfile,
		BrowserMode:            options.BrowserMode,
		BrowserApprovalHosts:   options.BrowserApprovalHosts,
		BrowserCriticalActions: options.BrowserCriticalActions,
		Policy:                 policy,
		Audit:                  auditRecorder,
		ProxyEnv:               proxyEnv,
		Runtime:                containerRuntime,
		ProcessGuard:           browserGuard,
	})
	daemon.server = server
	httpServer, cancelRequests := newDaemonHTTPServer(server.Handler())
	daemon.cancelRequests = cancelRequests

	runtime := Runtime{
		Version:   options.Version,
		PID:       os.Getpid(),
		Network:   network,
		Address:   address,
		Token:     token,
		StartedAt: startedAt,
	}
	if err := writeRuntime(runtimeDir, runtime); err != nil {
		return nil, err
	}
	if logger != nil {
		logger.Info("daemon started",
			"runtime_dir", runtimeDir,
			"network", network,
			"address", address,
		)
	}

	daemon.httpServer = httpServer
	daemon.serveErr = make(chan error, 1)
	go func() {
		daemon.serveErr <- httpServer.Serve(listener)
	}()

	idleTimeout := options.IdleTimeout
	if idleTimeout <= 0 {
		idleTimeout = defaultDaemonIdleTimeout
	}
	reapInterval := options.ReapInterval
	if reapInterval <= 0 {
		reapInterval = defaultReapInterval
	}
	reaperCtx, cancelReaper := context.WithCancel(ctx)
	daemon.cancelReaper = cancelReaper
	go daemon.reapLoop(reaperCtx, reapInterval, idleTimeout)

	cleanup = false
	return daemon, nil
}

func newDaemonPools(
	options RunOptions,
	isolation browser.Isolation,
	defaultEngine browser.Engine,
	policy browser.RequestPolicy,
	proxyEnv map[string]string,
	browserImage string,
	containerRuntime oci.Runtime,
	processGuard browser.ProcessGuard,
) map[browser.Engine]*browser.Pool {
	descriptors := browser.NewEngineRegistry().List()
	pools := make(map[browser.Engine]*browser.Pool, len(descriptors))
	for _, descriptor := range descriptors {
		engine := descriptor.Engine
		if isolation == browser.IsolationContainer {
			pools[engine] = browser.NewPool(
				browser.ResolvePoolSize(0),
				browser.WithEngine(engine),
				browser.WithRequestPolicy(policy),
				browser.WithProcessGuard(processGuard),
				browser.WithContainerPool(browser.ContainerPoolOptions{
					Runtime:             containerRuntime,
					Image:               browserImage,
					SeccompProfile:      options.BrowserSeccompProfile,
					ProxyEnv:            proxyEnv,
					ProxySeccompProfile: options.BrowserSeccompProfile,
				}),
			)
			continue
		}
		browserBin := ""
		if engine == defaultEngine {
			browserBin = options.BrowserBin
		}
		pools[engine] = browser.NewPool(
			browser.ResolvePoolSize(0),
			browser.WithEngine(engine),
			browser.WithBrowserBin(browserBin),
			browser.WithRequestPolicy(policy),
			browser.WithProcessGuard(processGuard),
		)
	}
	return pools
}

// newDaemonHTTPServer builds the daemon HTTP server and cancels active
// requests when shutdown starts.
func newDaemonHTTPServer(handler http.Handler) (*http.Server, context.CancelFunc) {
	requestCtx, cancelRequests := context.WithCancel(context.Background())
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: defaultReadHeaderTimeout,
		IdleTimeout:       defaultHTTPIdleTimeout,
		BaseContext: func(net.Listener) context.Context {
			return requestCtx
		},
	}
	httpServer.RegisterOnShutdown(cancelRequests)
	return httpServer, cancelRequests
}

// wait blocks until the daemon stops serving, then shuts down the HTTP server
// within defaultServerTimeout. On a serve error it returns before that
// shutdown.
func (daemon *daemonProcess) wait(ctx context.Context) error {
	reason := "shutdown"
	var serveErr error
	select {
	case <-ctx.Done():
		reason = "context"
	case <-daemon.server.done():
	case err := <-daemon.serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			reason = "serve_error"
			serveErr = fmt.Errorf("serve daemon: %w", err)
		}
	}
	daemon.server.logger.Info("daemon stopping", "reason", reason)
	if serveErr != nil {
		return serveErr
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), defaultServerTimeout)
	defer cancel()
	if err := daemon.httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown daemon: %w", err)
	}
	return nil
}

// close shuts down the HTTP server, closes browser resources, then removes the
// runtime file so clients observe stopped only after resources are released.
func (daemon *daemonProcess) close() error {
	if daemon.cancelReaper != nil {
		daemon.cancelReaper()
	}
	if daemon.cancelRequests != nil {
		daemon.cancelRequests()
	}
	var closeErr error
	if daemon.server != nil {
		closeErr = daemon.server.Close()
		daemon.server.logger.Info("daemon stopped")
	}
	if daemon.processGuard != nil {
		closeErr = errors.Join(closeErr, daemon.processGuard.Close())
	}
	// Publish the stopped state only after browser resources are closed.
	removeRuntime(daemon.runtimeDir)
	closeErr = errors.Join(closeErr, daemon.closeResources())
	return closeErr
}

func (daemon *daemonProcess) reapLoop(ctx context.Context, interval time.Duration, idleTimeout time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reapCtx, cancel := context.WithTimeout(ctx, defaultReapTimeout)
			report, err := daemon.server.Reap(reapCtx)
			cancel()
			if err != nil {
				daemon.server.logger.Warn("reap browser lifecycle", "error", err)
			}
			if report.ClosedPages != 0 || report.ClosedSessions != 0 || report.ClosedBrowsers != 0 ||
				report.RemovedProxies != 0 || report.RemovedNetworks != 0 {
				daemon.server.logger.Info("reaped browser lifecycle",
					"pages", report.ClosedPages,
					"sessions", report.ClosedSessions,
					"browsers", report.ClosedBrowsers,
					"proxies", report.RemovedProxies,
					"networks", report.RemovedNetworks,
				)
			}
			if daemon.server.Idle(idleTimeout) {
				daemon.server.requestShutdown()
				return
			}
		}
	}
}

func (daemon *daemonProcess) closeResources() error {
	var errs []error
	if daemon.listener != nil {
		if err := daemon.listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			errs = append(errs, err)
		}
	}
	if daemon.lock != nil {
		if err := daemon.lock.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if daemon.logFile != nil {
		if err := daemon.logFile.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// DefaultRuntimeDir returns the per-user daemon runtime directory.
func DefaultRuntimeDir() string {
	return defaultRuntimeDir()
}

func defaultRuntimeDir() string {
	return filepath.Join(defaultSkixxDir(), "run")
}

func proxyEnvironmentForConfig(hosts []string, ports []int) map[string]string {
	env := map[string]string{}
	if len(hosts) > 0 {
		env["SKIXX_EGRESS_ALLOW_HOSTS"] = strings.Join(hosts, ",")
	}
	if len(ports) > 0 {
		values := make([]string, 0, len(ports))
		for _, port := range ports {
			values = append(values, strconv.Itoa(port))
		}
		env["SKIXX_EGRESS_ALLOW_PORTS"] = strings.Join(values, ",")
	}
	if len(env) == 0 {
		return nil
	}
	return env
}
