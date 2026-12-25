package browser

import (
	"context"
	"fmt"

	"github.com/alnah/skixx/internal/egress"
	"github.com/alnah/skixx/internal/oci"
)

// EngineFactory constructs engine-specific launchers, connectors, and
// stateless connections. Command behavior stays in shared browser services.
type EngineFactory interface {
	Descriptor() EngineDescriptor
	NewStatelessConnection(context.Context, EngineConnectionOptions) (StatelessConnection, error)
	NewPersistentLauncher(context.Context, EngineLaunchOptions) (PersistentLauncher, error)
	NewPersistentConnector(EngineConnectOptions) (PersistentConnector, error)
}

// EngineConnectionOptions configures one stateless connection.
type EngineConnectionOptions struct {
	Engine       Engine
	Isolation    Isolation
	BrowserBin   string
	NoSandbox    bool
	DataDir      string
	DownloadDir  string
	ProxyURL     string
	Policy       RequestPolicy
	Blocked      ResourceSet
	EgressPolicy *egress.Policy
	ProcessGuard ProcessGuard
}

// EngineLaunchOptions configures one persistent browser launcher.
type EngineLaunchOptions struct {
	Request      LaunchRequest
	Isolation    Isolation
	Runtime      oci.Runtime
	Image        string
	Seccomp      string
	ProxyName    string
	ProxyPort    int
	DownloadDir  string
	ProcessGuard ProcessGuard
}

// EngineConnectOptions configures one persistent browser connector.
type EngineConnectOptions struct {
	Engine Engine
	Policy RequestPolicy
}

type chromeEngineFactory struct {
	descriptor EngineDescriptor
}

func newChromeEngineFactory(descriptor EngineDescriptor) EngineFactory {
	descriptor.Limitations = append([]string(nil), descriptor.Limitations...)
	return chromeEngineFactory{descriptor: descriptor}
}

func (factory chromeEngineFactory) Descriptor() EngineDescriptor {
	descriptor := factory.descriptor
	descriptor.Limitations = append([]string(nil), descriptor.Limitations...)
	return descriptor
}

func (factory chromeEngineFactory) NewStatelessConnection(
	ctx context.Context,
	options EngineConnectionOptions,
) (StatelessConnection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	config := defaultPoolConfig()
	config.engine = EngineChrome
	config.browserBin = options.BrowserBin
	config.noSandbox = options.NoSandbox
	config.proxyURL = options.ProxyURL
	config.requestPolicy = options.Policy
	config.blockedResources = options.Blocked
	config.egressPolicy = options.EgressPolicy
	config.userDataDirOverride = options.DataDir
	config.processGuard = options.ProcessGuard
	worker, err := newChromeWorker(ctx, config)
	if err != nil {
		return nil, err
	}
	return &chromeStatelessConnection{worker: worker}, nil
}

func (factory chromeEngineFactory) NewPersistentLauncher(
	ctx context.Context,
	options EngineLaunchOptions,
) (PersistentLauncher, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if options.Isolation == IsolationContainer {
		return NewContainerLauncher(ContainerLauncherOptions{
			Runtime:        options.Runtime,
			Image:          options.Image,
			SeccompProfile: options.Seccomp,
			ProcessGuard:   options.ProcessGuard,
		}), nil
	}
	return chromeLauncher{guard: options.ProcessGuard}, nil
}

func (factory chromeEngineFactory) NewPersistentConnector(
	options EngineConnectOptions,
) (PersistentConnector, error) {
	if options.Engine != "" && options.Engine != EngineChrome {
		return nil, fmt.Errorf(
			"connect %q with chrome factory: %w",
			options.Engine,
			ErrEngineUnavailable,
		)
	}
	return chromePersistentConnector{RequestPolicy: options.Policy}, nil
}

type chromeStatelessConnection struct {
	worker *chromeWorker
}

func (connection *chromeStatelessConnection) OpenStatelessPage(
	ctx context.Context,
	request PageRequest,
) (LoadedPage, error) {
	return connection.worker.OpenPage(ctx, request)
}

func (connection *chromeStatelessConnection) CaptureScreenshot(
	ctx context.Context,
	request ScreenshotRequest,
) ([]byte, error) {
	return connection.worker.CaptureScreenshot(ctx, request)
}

func (connection *chromeStatelessConnection) ResponseMetadata(
	ctx context.Context,
	request ResponseMetadataRequest,
) (ResponseMetadata, error) {
	return connection.worker.ResponseMetadata(ctx, request)
}

func (connection *chromeStatelessConnection) CapturePDF(
	ctx context.Context,
	request PDFRequest,
) ([]byte, error) {
	return connection.worker.CapturePDF(ctx, request)
}

func (connection *chromeStatelessConnection) Close(context.Context) error {
	if connection == nil || connection.worker == nil {
		return nil
	}
	return connection.worker.Close()
}

var _ StatelessConnection = (*chromeStatelessConnection)(nil)
var _ metadataConnection = (*chromeStatelessConnection)(nil)
var _ pdfConnection = (*chromeStatelessConnection)(nil)
var _ EngineFactory = chromeEngineFactory{}
