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

type moliEngineFactory struct {
	descriptor EngineDescriptor
}

func newMoliEngineFactory(descriptor EngineDescriptor) EngineFactory {
	descriptor.Limitations = append([]string(nil), descriptor.Limitations...)
	return moliEngineFactory{descriptor: descriptor}
}

func (factory moliEngineFactory) Descriptor() EngineDescriptor {
	descriptor := factory.descriptor
	descriptor.Limitations = append([]string(nil), descriptor.Limitations...)
	return descriptor
}

func (factory moliEngineFactory) NewStatelessConnection(
	ctx context.Context,
	options EngineConnectionOptions,
) (StatelessConnection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	config := defaultPoolConfig()
	config.engine = EngineMoli
	config.browserBin = options.BrowserBin
	config.noSandbox = options.NoSandbox
	config.proxyURL = options.ProxyURL
	config.requestPolicy = options.Policy
	config.blockedResources = options.Blocked
	config.egressPolicy = options.EgressPolicy
	config.userDataDirOverride = options.DataDir
	config.processGuard = options.ProcessGuard
	worker, err := newMoliWorker(ctx, config)
	if err != nil {
		return nil, err
	}
	return &moliStatelessConnection{worker: worker}, nil
}

func (factory moliEngineFactory) NewPersistentLauncher(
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
	return moliLauncher{guard: options.ProcessGuard}, nil
}

func (factory moliEngineFactory) NewPersistentConnector(
	options EngineConnectOptions,
) (PersistentConnector, error) {
	if options.Engine != "" && options.Engine != EngineMoli {
		return nil, fmt.Errorf("connect %q with moli factory: %w", options.Engine, ErrEngineUnavailable)
	}
	return moliPersistentConnector{RequestPolicy: options.Policy}, nil
}

type moliStatelessConnection struct {
	worker *moliWorker
}

func (connection *moliStatelessConnection) OpenStatelessPage(
	ctx context.Context,
	request PageRequest,
) (LoadedPage, error) {
	return connection.worker.OpenPage(ctx, request)
}

func (connection *moliStatelessConnection) CaptureScreenshot(
	ctx context.Context,
	request ScreenshotRequest,
) ([]byte, error) {
	return connection.worker.CaptureScreenshot(ctx, request)
}

func (connection *moliStatelessConnection) ResponseMetadata(
	ctx context.Context,
	request ResponseMetadataRequest,
) (ResponseMetadata, error) {
	return connection.worker.ResponseMetadata(ctx, request)
}

func (connection *moliStatelessConnection) CapturePDF(
	ctx context.Context,
	request PDFRequest,
) ([]byte, error) {
	return connection.worker.CapturePDF(ctx, request)
}

func (connection *moliStatelessConnection) Close(context.Context) error {
	if connection == nil || connection.worker == nil {
		return nil
	}
	return connection.worker.Close()
}

type moliWorker struct {
	connection     *moliConnection
	pid            int
	tempProfileDir string
	closeOnce      sync.Once
	closeErr       error
}

func newMoliWorker(ctx context.Context, config poolConfig) (*moliWorker, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dataDir := config.userDataDir()
	tempProfileDir := ""
	if strings.TrimSpace(dataDir) == "" {
		dir, err := os.MkdirTemp("", "skixx-moli-profile-*")
		if err != nil {
			return nil, fmt.Errorf("create Moli profile directory: %w", err)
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
	launcher := moliLauncher{guard: config.processGuard}
	result, err := launcher.LaunchBrowser(ctx, LaunchRequest{
		Engine:     EngineMoli,
		DataDir:    dataDir,
		BrowserBin: config.browserBin,
		NoSandbox:  config.noSandbox,
	})
	if err != nil {
		return nil, cleanup(err)
	}
	connector := moliPersistentConnector{
		RequestPolicy: config.requestPolicy,
		EgressPolicy:  config.egressPolicy,
		Blocked:       config.blockedResources,
	}
	rawConnection, err := connector.ConnectBrowser(ctx, result.DebugURL)
	if err != nil {
		_ = DefaultTerminateProcess(result.BrowserPID)
		return nil, cleanup(fmt.Errorf("connect Moli worker: %w", err))
	}
	connection, ok := rawConnection.(*moliConnection)
	if !ok {
		_ = rawConnection.Close(ctx)
		_ = DefaultTerminateProcess(result.BrowserPID)
		return nil, cleanup(errors.New("connect Moli worker: unexpected connection type"))
	}
	return &moliWorker{
		connection:     connection,
		pid:            result.BrowserPID,
		tempProfileDir: tempProfileDir,
	}, nil
}

func (worker *moliWorker) OpenPage(ctx context.Context, request PageRequest) (LoadedPage, error) {
	return worker.connection.OpenStatelessPage(ctx, request)
}

func (worker *moliWorker) CaptureScreenshot(
	ctx context.Context,
	request ScreenshotRequest,
) ([]byte, error) {
	return worker.connection.CaptureScreenshot(ctx, request)
}

func (worker *moliWorker) CapturePDF(ctx context.Context, request PDFRequest) ([]byte, error) {
	return worker.connection.CapturePDF(ctx, request)
}

func (worker *moliWorker) ResponseMetadata(
	ctx context.Context,
	request ResponseMetadataRequest,
) (ResponseMetadata, error) {
	return worker.connection.ResponseMetadata(ctx, request)
}

func (worker *moliWorker) OpenPersistentPage(
	ctx context.Context,
	request OpenPageRequest,
) (PageInfo, error) {
	return worker.connection.OpenPage(ctx, request)
}

func (worker *moliWorker) ListPersistentPages(
	ctx context.Context,
	request SessionRequest,
) ([]PageInfo, error) {
	return worker.connection.ListPages(ctx, request)
}

func (worker *moliWorker) SwitchPersistentPage(
	ctx context.Context,
	request PageSelection,
) (PageInfo, error) {
	return worker.connection.SwitchPage(ctx, request)
}

func (worker *moliWorker) ClosePersistentPage(ctx context.Context, request PageSelection) error {
	return worker.connection.ClosePage(ctx, request)
}

func (worker *moliWorker) Click(ctx context.Context, request InteractionRequest) error {
	return worker.connection.Click(ctx, request)
}

func (worker *moliWorker) Input(ctx context.Context, request InputRequest) error {
	return worker.connection.Input(ctx, request)
}

func (worker *moliWorker) Wait(ctx context.Context, request WaitRequest) error {
	return worker.connection.Wait(ctx, request)
}

func (worker *moliWorker) AccessibilityTree(
	ctx context.Context,
	request AccessibilityRequest,
) (AccessibilityTree, error) {
	return worker.connection.AccessibilityTree(ctx, request)
}

func (worker *moliWorker) CaptureDownload(
	ctx context.Context,
	request DownloadRequest,
) (CapturedDownload, error) {
	return worker.connection.Download(ctx, request)
}

func (worker *moliWorker) DetectManualChallenge(
	ctx context.Context,
	request ManualChallengeRequest,
) (ManualChallengeResult, error) {
	return worker.connection.DetectManualChallenge(ctx, request)
}

func (worker *moliWorker) Close() error {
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

var _ Worker = (*moliWorker)(nil)
var _ pdfWorker = (*moliWorker)(nil)
var _ metadataWorker = (*moliWorker)(nil)
var _ persistentPageWorker = (*moliWorker)(nil)
var _ interactiveWorker = (*moliWorker)(nil)
var _ accessibleWorker = (*moliWorker)(nil)
var _ downloadWorker = (*moliWorker)(nil)
var _ manualChallengeWorker = (*moliWorker)(nil)
var _ StatelessConnection = (*moliStatelessConnection)(nil)
var _ metadataConnection = (*moliStatelessConnection)(nil)
var _ pdfConnection = (*moliStatelessConnection)(nil)
var _ EngineFactory = moliEngineFactory{}
