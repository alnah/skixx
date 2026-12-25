package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/oci"
)

const (
	persistentStateFileName = "state.json"
	persistentChromeDirName = "chrome-data"
	defaultVersionTimeout   = 5 * time.Second
	maxDebuggerVersionBytes = 64 * 1024
)

// PersistentLauncher launches an owned persistent browser process.
type PersistentLauncher interface {
	LaunchBrowser(context.Context, LaunchRequest) (LaunchResult, error)
}

// PersistentLauncherCloser releases launcher-owned resources such as a proxy sidecar.
type PersistentLauncherCloser interface {
	Close(context.Context) error
}

// PersistentConnector reconnects to a browser debug WebSocket URL.
type PersistentConnector interface {
	ConnectBrowser(context.Context, string) (BrowserConnection, error)
}

// StatelessBrowserService runs URL-scoped browser operations.
type StatelessBrowserService interface {
	ResponseMetadata(context.Context, ResponseMetadataRequest) (ResponseMetadata, error)
	Screenshot(context.Context, ScreenshotRequest) error
	PDF(context.Context, PDFRequest) error
}

// PersistentServiceOptions configures the persistent browser service.
type PersistentServiceOptions struct {
	Engine               Engine
	StateDirs            StateDirs
	Launcher             PersistentLauncher
	Connector            PersistentConnector
	HTTPClient           *http.Client
	Clock                func() time.Time
	Stateless            StatelessBrowserService
	BrowserBin           string
	NoSandbox            bool
	Lifecycle            LifecycleOptions
	TerminateProcess     func(int) error
	InspectProcess       func(pid int) (ProcessIdentity, error)
	Runtime              oci.Runtime
	Isolation            Isolation
	Policy               RequestPolicy
	ContainerStopTimeout time.Duration
	ProcessGuard         ProcessGuard
	Logger               *slog.Logger
}

// PersistentService stores short-lived CLI browser state and reconnects per command.
type PersistentService struct {
	engine               Engine
	stateDirs            StateDirs
	launcher             PersistentLauncher
	connector            PersistentConnector
	httpClient           *http.Client
	clock                func() time.Time
	stateless            StatelessBrowserService
	browserBin           string
	noSandbox            bool
	lifecycle            LifecycleOptions
	terminateProcess     func(int) error
	inspectProcess       func(pid int) (ProcessIdentity, error)
	runtime              oci.Runtime
	isolation            Isolation
	policy               RequestPolicy
	containerStopTimeout time.Duration
	logger               *slog.Logger
	browsers             map[string]*browserRecord
	connections          map[string]cachedBrowserConnection
	restored             map[string]string
	diagnostics          map[string]*processOutputTail
}

// NewPersistentService creates a service for cross-process browser commands.
func NewPersistentService(options PersistentServiceOptions) *PersistentService {
	stateDirs := options.StateDirs
	if stateDirs.Local == "" || stateDirs.Global == "" {
		stateDirs = defaultStateDirs()
	}
	service := &PersistentService{
		engine:               normalizedProfileEngine(options.Engine),
		stateDirs:            stateDirs,
		launcher:             options.Launcher,
		connector:            options.Connector,
		httpClient:           options.HTTPClient,
		clock:                options.Clock,
		stateless:            options.Stateless,
		browserBin:           options.BrowserBin,
		noSandbox:            options.NoSandbox,
		lifecycle:            options.Lifecycle.withDefaults(),
		terminateProcess:     options.TerminateProcess,
		inspectProcess:       options.InspectProcess,
		runtime:              options.Runtime,
		isolation:            options.Isolation,
		policy:               options.Policy,
		containerStopTimeout: options.ContainerStopTimeout,
		logger:               options.Logger,
		browsers:             make(map[string]*browserRecord),
		connections:          make(map[string]cachedBrowserConnection),
		restored:             make(map[string]string),
		diagnostics:          make(map[string]*processOutputTail),
	}
	if service.inspectProcess == nil {
		service.inspectProcess = defaultInspectProcess
	}
	if service.launcher == nil {
		service.launcher = defaultPersistentLauncher(service.engine, options.ProcessGuard)
	}
	if service.connector == nil {
		service.connector = defaultPersistentConnector(service.engine, service.policy)
	}
	if service.httpClient == nil {
		service.httpClient = &http.Client{Timeout: defaultVersionTimeout}
	}
	if service.clock == nil {
		service.clock = time.Now
	}
	if service.isolation == "" {
		service.isolation = IsolationHost
	}
	if service.containerStopTimeout <= 0 {
		service.containerStopTimeout = 10 * time.Second
	}
	if service.logger == nil {
		service.logger = slog.New(slog.DiscardHandler)
	}
	return service
}

func defaultPersistentLauncher(engine Engine, guard ProcessGuard) PersistentLauncher {
	switch normalizedProfileEngine(engine) {
	case EngineMoli:
		return moliLauncher{guard: guard}
	case EngineObscura:
		return obscuraUnsupportedLauncher{}
	default:
		return chromeLauncher{guard: guard}
	}
}

func defaultPersistentConnector(engine Engine, policy RequestPolicy) PersistentConnector {
	switch normalizedProfileEngine(engine) {
	case EngineMoli:
		return moliPersistentConnector{RequestPolicy: policy}
	case EngineObscura:
		return obscuraUnsupportedConnector{}
	default:
		return chromePersistentConnector{RequestPolicy: policy}
	}
}

func (service *PersistentService) requireCapability(capability Capability) error {
	return requireEngineCapability(service.engine, capability)
}

// ResponseMetadata captures network response metadata for one URL, or for the
// selected persistent page when request.URL is empty.
func (service *PersistentService) ResponseMetadata(
	ctx context.Context,
	request ResponseMetadataRequest,
) (ResponseMetadata, error) {
	if request.URL == "" {
		return service.metadataCurrent(ctx, request)
	}
	if err := service.requireCapability(CapabilityResponseMetadata); err != nil {
		return ResponseMetadata{}, err
	}
	if service.stateless == nil {
		return ResponseMetadata{}, fmt.Errorf(
			"browser response metadata unavailable: %w",
			capabilityUnsupportedError(service.engine, CapabilityResponseMetadata),
		)
	}
	return service.stateless.ResponseMetadata(ctx, request)
}

// Screenshot captures one URL, or the selected persistent page when
// request.URL is empty, without reloading the live page.
func (service *PersistentService) Screenshot(ctx context.Context, request ScreenshotRequest) error {
	if request.URL == "" {
		return service.screenshotCurrent(ctx, request)
	}
	if err := service.requireCapability(CapabilityScreenshot); err != nil {
		return err
	}
	if err := service.allow(ctx, ActionScreenshot, policyHostFromURL(request.URL)); err != nil {
		return err
	}
	if service.stateless == nil {
		return fmt.Errorf(
			"browser screenshot unavailable: %w",
			capabilityUnsupportedError(service.engine, CapabilityScreenshot),
		)
	}
	return service.stateless.Screenshot(ctx, request)
}

// PDF captures one URL, or the selected persistent page when request.URL is
// empty, without reloading the live page.
func (service *PersistentService) PDF(ctx context.Context, request PDFRequest) error {
	if request.URL == "" {
		return service.pdfCurrent(ctx, request)
	}
	if err := service.requireCapability(CapabilityPDF); err != nil {
		return err
	}
	if err := service.allow(ctx, ActionPDF, policyHostFromURL(request.URL)); err != nil {
		return err
	}
	if service.stateless == nil {
		return fmt.Errorf(
			"browser pdf unavailable: %w",
			capabilityUnsupportedError(service.engine, CapabilityPDF),
		)
	}
	return service.stateless.PDF(ctx, request)
}

func (service *PersistentService) connectFromState(
	ctx context.Context,
) (persistentBrowserState, BrowserConnection, error) {
	scope := service.resolveScope("auto")
	state, err := service.loadState(scope)
	if errors.Is(err, os.ErrNotExist) {
		return persistentBrowserState{}, nil, ErrBrowserStateUnavailable
	}
	if err != nil {
		return persistentBrowserState{}, nil, fmt.Errorf("%w: %w", ErrBrowserStateUnavailable, err)
	}
	connection, err := service.connectionFor(ctx, state.Scope, state.DebugURL)
	if err != nil {
		connectErr := fmt.Errorf("%w: %w", ErrBrowserStateUnavailable, err)
		if service.engine == EngineChrome {
			connectErr = appendChromeDiagnostics(
				connectErr, service.scopeDiagnosticsOutput(state.Scope), true,
			)
		}
		return persistentBrowserState{}, nil, connectErr
	}
	service.configureConnectionDownloads(connection, state.DataDir)
	if err := service.ensureInstanceState(&state); err != nil {
		return persistentBrowserState{}, nil, err
	}
	if err := service.restoreLifecycle(ctx, state, connection); err != nil {
		return persistentBrowserState{}, nil, err
	}
	return state, connection, nil
}

func (service *PersistentService) lookupDebuggerURL(ctx context.Context, hostPort string) (string, error) {
	host, port, err := net.SplitHostPort(hostPort)
	if err != nil || strings.TrimSpace(host) == "" || strings.TrimSpace(port) == "" {
		return "", fmt.Errorf("browser connect requires host:port")
	}
	endpoint := url.URL{Scheme: "http", Host: hostPort, Path: "/json/version"}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return "", fmt.Errorf("create browser version request: %w", err)
	}
	response, err := service.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch browser version: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", fmt.Errorf("fetch browser version: status %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxDebuggerVersionBytes+1))
	if err != nil {
		return "", fmt.Errorf("read browser version: %w", err)
	}
	if len(data) > maxDebuggerVersionBytes {
		return "", fmt.Errorf("read browser version: response over %d bytes", maxDebuggerVersionBytes)
	}
	var payload struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", fmt.Errorf("decode browser version: %w", err)
	}
	if strings.TrimSpace(payload.WebSocketDebuggerURL) == "" {
		return "", errors.New("browser version missing webSocketDebuggerUrl")
	}
	return payload.WebSocketDebuggerURL, nil
}

func (service *PersistentService) markActivePage(pages []PageInfo, activeID string) {
	if activeID == "" {
		return
	}
	for index := range pages {
		pages[index].Active = pages[index].ID == activeID
	}
}

// resolveScope maps auto to local state when it exists, then global state when
// it exists, and otherwise to local state so a fresh session never writes into
// the user home directory by default.
func (service *PersistentService) resolveScope(scope string) string {
	scope = normalizedScope(scope)
	if scope != "auto" {
		return scope
	}
	if stateFileExists(service.stateDir("local")) {
		return "local"
	}
	if stateFileExists(service.stateDir("global")) {
		return "global"
	}
	return "local"
}

func (service *PersistentService) stateDir(scope string) string {
	if normalizedScope(scope) == "global" {
		return service.stateDirs.Global
	}
	return service.stateDirs.Local
}

func (service *PersistentService) loadState(scope string) (persistentBrowserState, error) {
	scope = normalizedScope(scope)
	path := filepath.Join(service.stateDir(scope), persistentStateFileName)
	data, err := os.ReadFile(path) //nolint:gosec // State path is scoped by configured Skixx state directories.
	if err != nil {
		return persistentBrowserState{}, err
	}
	var state persistentBrowserState
	if err := json.Unmarshal(data, &state); err != nil {
		return persistentBrowserState{}, fmt.Errorf("%w: %w", ErrBrowserStateCorrupt, err)
	}
	var legacy struct {
		BrowserPID int `json:"chrome_pid"`
	}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return persistentBrowserState{}, fmt.Errorf("%w: %w", ErrBrowserStateCorrupt, err)
	}
	if state.BrowserPID == 0 && legacy.BrowserPID != 0 {
		state.BrowserPID = legacy.BrowserPID
	}
	if state.Engine == "" {
		state.Engine = service.engine
	}
	if state.Engine != service.engine {
		return persistentBrowserState{}, fmt.Errorf(
			"load browser state for engine %q: state belongs to engine %q: %w",
			service.engine,
			state.Engine,
			ErrEngineProfileMismatch,
		)
	}
	if strings.TrimSpace(state.DebugURL) == "" {
		return persistentBrowserState{}, fmt.Errorf("%w: missing debug URL", ErrBrowserStateCorrupt)
	}
	state.Scope = scope
	state.Profile = normalizedBrowserProfile(state.Profile)
	if state.Isolation == "" {
		state.Isolation = IsolationHost
	}
	return state, nil
}

func (service *PersistentService) saveState(state persistentBrowserState) error {
	if state.Engine == "" {
		state.Engine = service.engine
	}
	state.Scope = normalizedScope(state.Scope)
	state.UpdatedAt = service.clock().UTC()
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode browser state: %w", err)
	}
	path := filepath.Join(service.stateDir(state.Scope), persistentStateFileName)
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf("replace browser state: %w", err)
	}
	return nil
}

// saveActivePageID saves state with pageID as its active page.
func (service *PersistentService) saveActivePageID(state persistentBrowserState, pageID string) error {
	state.ActivePageID = pageID
	return service.saveState(state)
}

func (service *PersistentService) removeState(scope string) error {
	err := os.Remove(filepath.Join(service.stateDir(scope), persistentStateFileName))
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("remove browser state: %w", err)
}

type persistentBrowserState struct {
	Engine           Engine    `json:"engine"`
	Scope            string    `json:"-"`
	Profile          string    `json:"profile,omitempty"`
	Isolation        Isolation `json:"isolation,omitempty"`
	ContainerID      string    `json:"container_id,omitempty"`
	DebugURL         string    `json:"debug_url"`
	BrowserPID       int       `json:"browser_pid,omitempty"`
	Owned            bool      `json:"owned"`
	DataDir          string    `json:"data_dir,omitempty"`
	ActivePageID     string    `json:"active_page_id,omitempty"`
	InstanceID       string    `json:"instance_id,omitempty"`
	ProcessStartedAt time.Time `json:"process_started_at"`
	Executable       string    `json:"executable,omitempty"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func (state persistentBrowserState) status(status string) BrowserStatus {
	return BrowserStatus{
		Status:       status,
		Engine:       normalizedProfileEngine(state.Engine),
		Scope:        state.Scope,
		Profile:      state.Profile,
		Isolation:    state.Isolation,
		ContainerID:  state.ContainerID,
		DebugURL:     state.DebugURL,
		BrowserPID:   state.BrowserPID,
		Owned:        state.Owned,
		DataDir:      state.DataDir,
		ActivePageID: state.ActivePageID,
	}
}

func (service *PersistentService) closeLauncher(ctx context.Context) error {
	closer, ok := service.launcher.(PersistentLauncherCloser)
	if !ok {
		return nil
	}
	return closer.Close(ctx)
}

func (service *PersistentService) persistAction(scope string) {
	if err := service.persistLifecycle(scope); err != nil {
		service.logger.Warn("browser lifecycle persist failed after action", "scope", scope)
	}
}
