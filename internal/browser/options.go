package browser

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/alnah/skixx/internal/egress"
	"github.com/alnah/skixx/internal/oci"
)

// Option changes browser pool and worker creation behavior.
type Option func(*poolConfig)

type poolConfig struct {
	engine                  Engine
	workerFactory           WorkerFactory
	configuredWorkerFactory ConfiguredWorkerFactory
	browserBin              string
	noSandbox               bool
	profileRoot             string
	profileName             string
	headless                bool
	proxyURL                string
	blockedResources        ResourceSet
	egressPolicy            *egress.Policy
	requestPolicy           RequestPolicy
	containerPool           *ContainerPoolOptions
	containerSequence       *atomic.Int64
	userDataDirOverride     string
	processGuard            ProcessGuard
}

// ContainerPoolOptions configures containerized stateless pool workers.
type ContainerPoolOptions struct {
	// Runtime manages browser containers. A nil runtime fails worker creation
	// with ErrContainerLaunch.
	Runtime             oci.Runtime
	Image               string
	NetworkName         string
	SeccompProfile      string
	ProxyImage          string
	ProxyNetworkName    string
	ProxySeccompProfile string
	ProxyEnv            map[string]string
	ProxyProbe          func(context.Context, string, int) error
	DataRoot            string
	ProfilePrefix       string
	Connector           PersistentConnector
}

func defaultPoolConfig() poolConfig {
	return poolConfig{engine: DefaultEngine, headless: true}
}

// WithEngine selects the browser engine associated with pool operations.
func WithEngine(engine Engine) Option {
	return func(config *poolConfig) {
		config.engine = normalizedProfileEngine(engine)
	}
}

// WithWorkerFactory replaces the Rod worker factory, mainly for deterministic tests.
func WithWorkerFactory(factory WorkerFactory) Option {
	return func(config *poolConfig) {
		config.workerFactory = factory
	}
}

// WithConfiguredWorkerFactory replaces the Rod worker factory and receives exported options.
func WithConfiguredWorkerFactory(factory ConfiguredWorkerFactory) Option {
	return func(config *poolConfig) {
		config.configuredWorkerFactory = factory
	}
}

// WithBrowserBin uses an explicit Chromium-compatible browser binary.
func WithBrowserBin(path string) Option {
	return func(config *poolConfig) {
		config.browserBin = path
	}
}

// WithNoSandbox controls Chromium sandbox usage for CI or container environments.
func WithNoSandbox(noSandbox bool) Option {
	return func(config *poolConfig) {
		config.noSandbox = noSandbox
	}
}

// WithProfileRoot stores named browser profiles under root.
func WithProfileRoot(root string) Option {
	return func(config *poolConfig) {
		config.profileRoot = root
	}
}

// WithProfileName uses an isolated persistent user-data directory for name.
func WithProfileName(name string) Option {
	return func(config *poolConfig) {
		config.profileName = name
	}
}

// WithProxy configures a normal browser proxy server.
func WithProxy(proxyURL string) Option {
	return func(config *poolConfig) {
		config.proxyURL = proxyURL
	}
}

// WithEgressPolicy overrides browser HTTP metadata destination checks, mainly for tests.
func WithEgressPolicy(policy *egress.Policy) Option {
	return func(config *poolConfig) {
		config.egressPolicy = policy
	}
}

// WithContainerPool selects the hardened container worker factory.
func WithContainerPool(options ContainerPoolOptions) Option {
	return func(config *poolConfig) {
		config.containerPool = &options
	}
}

// WithRequestPolicy applies browser navigation policy to workers.
func WithRequestPolicy(policy RequestPolicy) Option {
	return func(config *poolConfig) {
		config.requestPolicy = policy
	}
}

// WithProcessGuard records launched browser processes and containers.
func WithProcessGuard(guard ProcessGuard) Option {
	return func(config *poolConfig) {
		config.processGuard = guard
	}
}

// WithBlockedResources blocks browser resource classes.
func WithBlockedResources(resources ...Resource) Option {
	return func(config *poolConfig) {
		for _, resource := range resources {
			config.blockedResources |= ResourceSet(resource)
		}
	}
}

func (config poolConfig) workerOptions() WorkerOptions {
	return WorkerOptions{
		BrowserBin:       config.browserBin,
		NoSandbox:        config.noSandbox,
		UserDataDir:      config.userDataDir(),
		Headless:         config.headless,
		ProxyURL:         config.proxyURL,
		BlockedResources: config.blockedResources,
		RequestPolicy:    config.requestPolicy,
	}
}

func (config poolConfig) userDataDir() string {
	if config.userDataDirOverride != "" {
		return config.userDataDirOverride
	}
	if config.profileRoot == "" || config.profileName == "" {
		return ""
	}
	return filepath.Join(config.profileRoot, "profiles", safeProfileName(config.profileName))
}

func safeProfileName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "default"
	}
	return strings.Map(func(char rune) rune {
		switch char {
		case '/', '\\', ':':
			return '_'
		default:
			return char
		}
	}, name)
}
