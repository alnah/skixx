package supervisor

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/oci"
)

type methodHandler func(
	context.Context,
	requestMetadata,
	json.RawMessage,
) (json.RawMessage, error)

// Server serves the daemon protocol.
type Server struct {
	version           string
	token             string
	startedAt         time.Time
	clock             func() time.Time
	lifecycle         browser.LifecycleOptions
	logger            *slog.Logger
	pools             map[browser.Engine]*browser.Pool
	browserBin        string
	browserEngine     string
	browserMode       string
	browserImage      string
	browserSeccomp    string
	browserIsolation  browser.Isolation
	policy            browser.RequestPolicy
	audit             audit.Recorder
	proxyEnv          map[string]string
	runtime           oci.Runtime
	processGuard      browser.ProcessGuard
	newBrowserService BrowserServiceFactory
	newProfileManager func(browser.ManagerOptions) *browser.ProfileManager
	handlers          map[string]methodHandler

	browserMu sync.Mutex
	browsers  map[browserServiceKey]*browser.PersistentService
	managers  map[browserServiceKey]*browser.ProfileManager
	lastReap  map[browserServiceKey]time.Time

	approvalMu   sync.Mutex
	approvalSeen map[string]time.Time

	activityMu   sync.Mutex
	lastActivity time.Time
	activeCalls  atomic.Int64
	metrics      SessionMetrics

	closed    atomic.Bool
	closeOnce sync.Once
	closeErr  error

	callCtx     context.Context
	cancelCalls context.CancelFunc

	shutdownOnce sync.Once
	shutdownCh   chan struct{}
}

// NewServer creates a daemon protocol server.
func NewServer(options ServerOptions) *Server {
	clock := options.Clock
	if clock == nil {
		clock = time.Now
	}
	startedAt := options.StartedAt
	if startedAt.IsZero() {
		startedAt = clock()
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	isolation := options.BrowserIsolation
	if isolation == "" {
		isolation = browser.IsolationHost
	}
	factory := options.PersistentServiceFactory
	if factory == nil {
		factory = func(options browser.PersistentServiceOptions) *browser.PersistentService {
			if options.TerminateProcess == nil {
				options.TerminateProcess = browser.DefaultTerminateProcess
			}
			return browser.NewPersistentService(options)
		}
	}
	browserMode := normalizedBrowserMode(options.BrowserMode)
	if options.Policy.Mode != "" {
		browserMode = string(options.Policy.Mode)
	}
	callCtx, cancelCalls := context.WithCancel(context.Background())
	pools := make(map[browser.Engine]*browser.Pool, len(options.Pools)+1)
	for engine, pool := range options.Pools {
		if pool != nil {
			pools[engine] = pool
		}
	}
	server := &Server{
		version:           options.Version,
		token:             options.Token,
		startedAt:         startedAt,
		clock:             clock,
		lifecycle:         options.Lifecycle,
		logger:            logger,
		pools:             pools,
		browserBin:        options.BrowserBin,
		browserEngine:     options.BrowserEngine,
		browserMode:       browserMode,
		browserImage:      options.BrowserImage,
		browserSeccomp:    options.BrowserSeccompProfile,
		browserIsolation:  isolation,
		policy:            options.Policy,
		audit:             options.Audit,
		proxyEnv:          options.ProxyEnv,
		runtime:           options.Runtime,
		processGuard:      options.ProcessGuard,
		newBrowserService: factory,
		newProfileManager: options.ManagerFactory,
		browsers:          make(map[browserServiceKey]*browser.PersistentService),
		managers:          make(map[browserServiceKey]*browser.ProfileManager),
		lastReap:          make(map[browserServiceKey]time.Time),
		approvalSeen:      make(map[string]time.Time),
		handlers:          make(map[string]methodHandler),
		lastActivity:      startedAt,
		callCtx:           callCtx,
		cancelCalls:       cancelCalls,
		shutdownCh:        make(chan struct{}),
	}
	if options.Pool != nil {
		server.pools[server.browserEngineOrDefault()] = options.Pool
	}
	if server.newProfileManager == nil {
		server.newProfileManager = browser.NewManager
	}
	server.handlers[MethodHealth] = server.handleHealth
	server.handlers[MethodShutdown] = server.handleShutdown
	server.handlers[MethodFetchRendered] = server.handleFetchRendered
	server.registerBrowserHandlers()
	return server
}

// Handler returns the daemon HTTP handler.
func (server *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc(CallPath, server.handleCall)
	return mux
}

func (server *Server) handleCall(writer http.ResponseWriter, request *http.Request) {
	recorder := &statusRecorder{ResponseWriter: writer}
	writer = recorder
	started := server.clock()
	ctx, cancel := server.callContext(request.Context())
	defer cancel()
	var call Call
	errorCode := ""
	defer func() {
		server.logCall(call, recorder, errorCode, started)
	}()

	server.beginCall()
	defer server.endCall()
	if request.Method != http.MethodPost {
		writer.Header().Set("Allow", http.MethodPost)
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !server.authorized(request) {
		errorCode = CodeUnauthorized
		writeReply(writer, http.StatusUnauthorized, Reply{
			Error: &CallError{
				Code:    CodeUnauthorized,
				Message: "invalid daemon token",
			},
		})
		return
	}

	body := http.MaxBytesReader(writer, request.Body, maxRequestBody)
	defer func() { _ = body.Close() }()

	if err := json.NewDecoder(body).Decode(&call); err != nil {
		errorCode = CodeProtocolError
		status := http.StatusBadRequest
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			status = http.StatusRequestEntityTooLarge
		}
		writeReply(writer, status, Reply{
			Error: &CallError{
				Code:    CodeProtocolError,
				Message: err.Error(),
			},
		})
		return
	}
	if strings.TrimSpace(call.Method) == "" {
		errorCode = CodeProtocolError
		writeReply(writer, http.StatusBadRequest, Reply{
			Error: &CallError{
				Code:    CodeProtocolError,
				Message: "missing daemon method",
			},
		})
		return
	}

	metadata := requestMetadataFrom(request)
	ctx, err := server.preAudit(ctx, metadata, call)
	if err != nil {
		callErr := newCallError(err)
		errorCode = callErr.Code
		writeReply(writer, http.StatusOK, Reply{Error: callErr})
		return
	}
	result, err := server.dispatch(ctx, metadata, call)
	server.postAudit(ctx, metadata, call, started, err)
	if err != nil {
		callErr := newCallError(err)
		errorCode = callErr.Code
		writeReply(writer, http.StatusOK, Reply{Error: callErr})
		return
	}
	errorCode = ""
	writeReply(writer, http.StatusOK, Reply{Result: result})
}

func (server *Server) authorized(request *http.Request) bool {
	if server.token == "" {
		return false
	}
	const prefix = "Bearer "
	header := request.Header.Get("Authorization")
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, prefix))
	return subtle.ConstantTimeCompare([]byte(token), []byte(server.token)) == 1
}

func (server *Server) dispatch(
	ctx context.Context,
	metadata requestMetadata,
	call Call,
) (json.RawMessage, error) {
	handler, ok := server.handlers[call.Method]
	if !ok {
		return nil, fmt.Errorf("%w: %s", errMethodNotFound, call.Method)
	}
	if err := server.containerRuntimeError(ctx, call.Method); err != nil {
		server.metrics.errors.Add(1)
		return nil, err
	}
	result, err := handler(ctx, metadata, call.Params)
	if err != nil {
		server.metrics.errors.Add(1)
	}
	return result, err
}

// containerRuntimeError reports a failed deferred container runtime selection
// before a browser command reaches its handler, so callers get the isolation
// sentinel instead of a misleading browser state error. It only checks browser
// methods and the lazy runtime selected by the daemon, so injected runtimes stay
// untouched.
func (server *Server) containerRuntimeError(ctx context.Context, method string) error {
	if server.browserIsolation != browser.IsolationContainer {
		return nil
	}
	if !strings.HasPrefix(method, "browser.") {
		return nil
	}
	lazy, ok := server.runtime.(*lazyOCIRuntime)
	if !ok {
		return nil
	}
	_, err := lazy.Select(ctx)
	return err
}

func (server *Server) handleHealth(
	ctx context.Context,
	_ requestMetadata,
	_ json.RawMessage,
) (json.RawMessage, error) {
	return marshalResult(server.healthWithContext(ctx))
}

func (server *Server) handleShutdown(
	ctx context.Context,
	_ requestMetadata,
	_ json.RawMessage,
) (json.RawMessage, error) {
	server.requestShutdown()
	return marshalResult(server.healthWithContext(ctx))
}

func (server *Server) handleFetchRendered(
	ctx context.Context,
	_ requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params FetchRenderedParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.URL) == "" {
		return nil, fmt.Errorf("%w: url is required", errInvalidParams)
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	pool, err := server.poolFor(engine)
	if err != nil {
		return nil, err
	}

	page, err := pool.FetchRenderedPage(ctx, browser.PageRequest{
		URL:       params.URL,
		MaxBytes:  params.MaxBytes,
		Headers:   params.Headers,
		UserAgent: params.UserAgent,
		Engine:    engine,
	})
	if err != nil {
		return nil, fmt.Errorf("fetch rendered page: %w", err)
	}
	return marshalResult(FetchRenderedResult{
		URL:     page.URL,
		HTML:    page.HTML,
		Status:  page.Status,
		Timings: page.Timings,
	})
}

// health reports daemon health without a request deadline.
func (server *Server) health() Health {
	return server.healthWithContext(context.Background())
}

// healthWithContext reports daemon health and bounds the browser readiness
// probe by the caller context, so a slow container runtime cannot outlive the
// request.
func (server *Server) healthWithContext(ctx context.Context) Health {
	readiness := server.BrowserReadiness(ctx)
	return Health{
		Status:         "ok",
		Version:        server.version,
		PID:            os.Getpid(),
		StartedAt:      server.startedAt,
		ActiveBrowsers: server.activeBrowsers(),
		Metrics:        server.metrics.Snapshot(),
		BrowserMode:    server.browserMode,
		Browser:        &readiness,
	}
}

// BrowserReadiness reports the configured browser isolation and whether it can
// serve browser commands. Host isolation is always ready and never touches the
// container runtime. Container isolation resolves the deferred runtime, whose
// selection is cached, and reports an explicit degraded state with the
// isolation code and host hint when no container runtime is available. It never
// falls back to host on its own.
func (server *Server) BrowserReadiness(ctx context.Context) BrowserReadiness {
	readiness := BrowserReadiness{Isolation: string(server.browserIsolation), Ready: true}
	lazy, ok := server.runtime.(*lazyOCIRuntime)
	if server.browserIsolation != browser.IsolationContainer || !ok {
		return readiness
	}
	if _, err := lazy.Select(ctx); err != nil {
		return BrowserReadiness{
			Isolation: readiness.Isolation,
			Reason:    CodeBrowserIsolationUnavailable,
			Hint:      BrowserIsolationHint,
		}
	}
	return readiness
}
