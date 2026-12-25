package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

type obscuraEngineFactory struct {
	descriptor EngineDescriptor
}

func newObscuraEngineFactory(descriptor EngineDescriptor) EngineFactory {
	descriptor.Limitations = append([]string(nil), descriptor.Limitations...)
	return obscuraEngineFactory{descriptor: descriptor}
}

func (factory obscuraEngineFactory) Descriptor() EngineDescriptor {
	descriptor := factory.descriptor
	descriptor.Limitations = append([]string(nil), descriptor.Limitations...)
	return descriptor
}

func (factory obscuraEngineFactory) NewStatelessConnection(
	ctx context.Context,
	options EngineConnectionOptions,
) (StatelessConnection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	config := defaultPoolConfig()
	config.engine = EngineObscura
	config.browserBin = options.BrowserBin
	config.noSandbox = options.NoSandbox
	config.proxyURL = options.ProxyURL
	config.requestPolicy = options.Policy
	config.blockedResources = options.Blocked
	config.egressPolicy = options.EgressPolicy
	config.userDataDirOverride = options.DataDir
	config.processGuard = options.ProcessGuard
	worker, err := newObscuraWorker(ctx, config)
	if err != nil {
		return nil, err
	}
	return &obscuraStatelessConnection{worker: worker}, nil
}

func (factory obscuraEngineFactory) NewPersistentLauncher(
	ctx context.Context,
	_ EngineLaunchOptions,
) (PersistentLauncher, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf(
		"launch persistent Obscura browser: %w",
		capabilityUnsupportedError(EngineObscura, CapabilityPersistentSessions),
	)
}

func (factory obscuraEngineFactory) NewPersistentConnector(
	options EngineConnectOptions,
) (PersistentConnector, error) {
	if options.Engine != "" && options.Engine != EngineObscura {
		return nil, fmt.Errorf(
			"connect %q with obscura factory: %w",
			options.Engine,
			ErrEngineUnavailable,
		)
	}
	return nil, fmt.Errorf(
		"connect persistent Obscura browser: %w",
		capabilityUnsupportedError(EngineObscura, CapabilityPersistentSessions),
	)
}

type obscuraStatelessConnection struct {
	worker *obscuraWorker
}

func (connection *obscuraStatelessConnection) OpenStatelessPage(
	ctx context.Context,
	request PageRequest,
) (LoadedPage, error) {
	return connection.worker.OpenPage(ctx, request)
}

func (connection *obscuraStatelessConnection) CaptureScreenshot(
	ctx context.Context,
	request ScreenshotRequest,
) ([]byte, error) {
	return connection.worker.CaptureScreenshot(ctx, request)
}

func (connection *obscuraStatelessConnection) CapturePDF(
	ctx context.Context,
	request PDFRequest,
) ([]byte, error) {
	return connection.worker.CapturePDF(ctx, request)
}

func (connection *obscuraStatelessConnection) Close(context.Context) error {
	if connection == nil || connection.worker == nil {
		return nil
	}
	return connection.worker.Close()
}

type obscuraWorker struct {
	connection     *obscuraConnection
	pid            int
	tempProfileDir string
	closeOnce      sync.Once
	closeErr       error
}

func newObscuraWorker(ctx context.Context, config poolConfig) (*obscuraWorker, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dataDir := config.userDataDir()
	tempProfileDir := ""
	if strings.TrimSpace(dataDir) == "" {
		dir, err := os.MkdirTemp("", "skixx-obscura-profile-*")
		if err != nil {
			return nil, fmt.Errorf("create Obscura profile directory: %w", err)
		}
		dataDir = dir
		tempProfileDir = dir
	}
	cleanup := func(cause error) error {
		if tempProfileDir != "" {
			_ = os.RemoveAll(tempProfileDir)
		}
		return cause
	}
	launcher := obscuraLauncher{
		allowPrivateNetwork: config.egressPolicy != nil && config.egressPolicy.AllowsPrivateNetwork(),
		proxyURL:            config.proxyURL,
		guard:               config.processGuard,
	}
	result, err := launcher.LaunchBrowser(ctx, LaunchRequest{
		Engine:     EngineObscura,
		DataDir:    dataDir,
		BrowserBin: config.browserBin,
		NoSandbox:  config.noSandbox,
	})
	if err != nil {
		return nil, cleanup(err)
	}
	connector := obscuraWorkerConnector{
		RequestPolicy: config.requestPolicy,
		EgressPolicy:  config.egressPolicy,
		Blocked:       config.blockedResources,
	}
	rawConnection, err := connector.ConnectBrowser(ctx, result.DebugURL)
	if err != nil {
		_ = DefaultTerminateProcess(result.BrowserPID)
		return nil, cleanup(fmt.Errorf("connect Obscura worker: %w", err))
	}
	connection, ok := rawConnection.(*obscuraConnection)
	if !ok {
		_ = rawConnection.Close(ctx)
		_ = DefaultTerminateProcess(result.BrowserPID)
		return nil, cleanup(errors.New("connect Obscura worker: unexpected connection type"))
	}
	return &obscuraWorker{
		connection:     connection,
		pid:            result.BrowserPID,
		tempProfileDir: tempProfileDir,
	}, nil
}

func (worker *obscuraWorker) OpenPage(ctx context.Context, request PageRequest) (LoadedPage, error) {
	return worker.connection.OpenStatelessPage(ctx, request)
}

func (worker *obscuraWorker) CaptureScreenshot(
	ctx context.Context,
	request ScreenshotRequest,
) ([]byte, error) {
	return worker.connection.CaptureScreenshot(ctx, request)
}

func (worker *obscuraWorker) CapturePDF(ctx context.Context, request PDFRequest) ([]byte, error) {
	return worker.connection.CapturePDF(ctx, request)
}

func (worker *obscuraWorker) Close() error {
	if worker == nil {
		return nil
	}
	worker.closeOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		closeErr := worker.connection.Close(ctx)
		var terminateErr error
		if worker.pid > 0 {
			terminateErr = DefaultTerminateProcess(worker.pid)
		}
		var cleanupErr error
		if worker.tempProfileDir != "" {
			cleanupErr = os.RemoveAll(worker.tempProfileDir)
		}
		worker.closeErr = errors.Join(closeErr, terminateErr, cleanupErr)
	})
	return worker.closeErr
}

type obscuraUnsupportedLauncher struct{}

func (obscuraUnsupportedLauncher) LaunchBrowser(
	context.Context,
	LaunchRequest,
) (LaunchResult, error) {
	return LaunchResult{}, fmt.Errorf(
		"launch persistent Obscura browser: %w",
		capabilityUnsupportedError(EngineObscura, CapabilityPersistentSessions),
	)
}

type obscuraUnsupportedConnector struct{}

func (obscuraUnsupportedConnector) ConnectBrowser(
	context.Context,
	string,
) (BrowserConnection, error) {
	return nil, fmt.Errorf(
		"connect persistent Obscura browser: %w",
		capabilityUnsupportedError(EngineObscura, CapabilityPersistentSessions),
	)
}

var _ Worker = (*obscuraWorker)(nil)
var _ pdfWorker = (*obscuraWorker)(nil)
var _ StatelessConnection = (*obscuraStatelessConnection)(nil)
var _ pdfWorker = (*obscuraStatelessConnection)(nil)
var _ EngineFactory = obscuraEngineFactory{}
