package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/oci"
)

const (
	// CallPath is the single HTTP endpoint exposed by the daemon.
	CallPath = "/v1/call"

	// MethodHealth reports daemon liveness and version.
	MethodHealth = "daemon.health"
	// MethodShutdown asks the daemon to stop. The call returns before browser
	// resources finish closing; clients wait for the runtime file to disappear.
	MethodShutdown = "daemon.shutdown"
	// MethodFetchRendered fetches one rendered page through the daemon pool.
	MethodFetchRendered = "browser.fetch-rendered"

	// CodeProtocolError reports malformed or unsupported requests.
	CodeProtocolError = "daemon_protocol_error"
	// CodeMethodNotFound reports an unknown daemon method.
	CodeMethodNotFound = "method_not_found"
	// CodeMethodFailed reports a valid daemon method that failed.
	CodeMethodFailed = "daemon_method_failed"
	// CodeEgressBlocked reports a destination refused by egress policy instead
	// of the generic failure code.
	CodeEgressBlocked = "egress_blocked"
	// CodeUnauthorized reports a missing or invalid daemon token.
	CodeUnauthorized = "daemon_unauthorized"
	// CodeDownloadTimeout reports a browser download that produced no file
	// before the caller deadline.
	CodeDownloadTimeout = "download_timeout"
	// CodeNavigationFailed reports a Chromium navigation failure such as a
	// refused connection, DNS error, or failed tunnel.
	CodeNavigationFailed = "navigation_failed"

	daemonProbeAttempts = 2
	maxRequestBody      = 1 << 20
	maxResponseBody     = 64 << 20

	defaultHealthTimeout = 2 * time.Second
	// defaultShutdownWait bounds one client stop attempt, including the wait
	// for the daemon to remove its runtime file after browser resources close.
	defaultShutdownWait = 15 * time.Second
	// defaultServerTimeout bounds each daemon shutdown stage, such as closing
	// browser resources. It matches the client wait so a browser close that
	// fits the client budget is not cut short by the daemon; sequential stages
	// can still exceed one client attempt.
	defaultServerTimeout = 15 * time.Second
)

var (
	// ErrDaemonUnavailable reports that no daemon could be reached or started.
	ErrDaemonUnavailable = errors.New("daemon unavailable")
	// ErrDaemonVersion reports a client/daemon version mismatch.
	ErrDaemonVersion = errors.New("daemon version mismatch")
	// ErrDaemonConfig reports that the running daemon uses a different
	// browser.mode than the client configuration.
	ErrDaemonConfig = errors.New("daemon config mismatch")
	// ErrDaemonAuth reports a missing or invalid daemon token.
	ErrDaemonAuth = errors.New("daemon unauthorized")
	// ErrDaemonAlreadyRunning reports an existing daemon for the runtime directory.
	ErrDaemonAlreadyRunning = errors.New("daemon already running")
	// ErrDaemonProtocol reports a malformed daemon response.
	ErrDaemonProtocol = errors.New("daemon protocol error")
	// ErrDaemonMethod reports a valid daemon method that failed.
	ErrDaemonMethod = errors.New("daemon method failed")
	// ErrNavigationFailed reports a Chromium navigation failure.
	ErrNavigationFailed = errors.New("navigation failed")
	// ErrBrowserIsolationUnavailable reports a missing or unusable container
	// runtime. The daemon detects it lazily on the first browser command and keeps
	// running, so non-browser commands stay available.
	ErrBrowserIsolationUnavailable = errors.New("browser isolation unavailable")

	// DaemonSpecEnv carries the internal daemon spawn spec outside CLI arguments.
	DaemonSpecEnv = "SKIXX_DAEMON_SPEC"
)

// Runtime describes the durable endpoint and credentials of a running daemon.
type Runtime struct {
	Version   string    `json:"version"`
	PID       int       `json:"pid"`
	Network   string    `json:"network"`
	Address   string    `json:"address"`
	Token     string    `json:"token"`
	StartedAt time.Time `json:"started_at"`
}

// Health describes a live daemon. Browser reports the readiness of the
// configured browser isolation next to daemon liveness, so a running daemon
// never hides an unavailable browser.
type Health struct {
	Status         string                 `json:"status"`
	Version        string                 `json:"version"`
	PID            int                    `json:"pid"`
	StartedAt      time.Time              `json:"started_at"`
	ActiveBrowsers int                    `json:"active_browsers"`
	Metrics        SessionMetricsSnapshot `json:"metrics"`
	BrowserMode    string                 `json:"browser_mode,omitempty"`
	Browser        *BrowserReadiness      `json:"browser,omitempty"`
}

// Call is one daemon request.
type Call struct {
	Method        string          `json:"method"`
	Params        json.RawMessage `json:"params,omitempty"`
	ApprovalToken string          `json:"approval_token,omitempty"`
}

// Reply is one daemon response.
type Reply struct {
	Result json.RawMessage `json:"result,omitempty"`
	Error  *CallError      `json:"error,omitempty"`
}

// CallError is a structured daemon error. Engine and Capability carry the
// structured capability detail so clients keep capability-specific guidance.
type CallError struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Hint       string `json:"hint,omitempty"`
	Engine     string `json:"engine,omitempty"`
	Capability string `json:"capability,omitempty"`
}

// FetchRenderedParams describes one rendered-page request.
type FetchRenderedParams struct {
	URL       string            `json:"url"`
	MaxBytes  int64             `json:"max_bytes,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
	UserAgent string            `json:"user_agent,omitempty"`
	Engine    string            `json:"engine,omitempty"`
}

// FetchRenderedResult contains one rendered page with its navigation status and
// measured load phases.
type FetchRenderedResult struct {
	URL     string                `json:"url"`
	HTML    string                `json:"html"`
	Status  int                   `json:"status"`
	Timings browser.RenderTimings `json:"timings"`
}

// Endpoint identifies a daemon socket and bearer token.
type Endpoint struct {
	Network string
	Address string
	Token   string
}

// DaemonSpec describes how to start a daemon.
type DaemonSpec struct {
	RuntimeDir             string   `json:"runtime_dir,omitempty"`
	Version                string   `json:"version,omitempty"`
	BrowserBin             string   `json:"browser_bin,omitempty"`
	BrowserEngine          string   `json:"browser_engine,omitempty"`
	BrowserBackend         string   `json:"browser_backend,omitempty"`
	BrowserIsolation       string   `json:"browser_isolation,omitempty"`
	BrowserMode            string   `json:"browser_mode,omitempty"`
	BrowserApprovalHosts   []string `json:"browser_approval_hosts,omitempty"`
	BrowserCriticalActions []string `json:"browser_critical_actions,omitempty"`
	BrowserAllowHosts      []string `json:"browser_allow_hosts,omitempty"`
	BrowserAllowPorts      []int    `json:"browser_allow_ports,omitempty"`
	BrowserImage           string   `json:"browser_image,omitempty"`
	BrowserSeccompProfile  string   `json:"browser_seccomp_profile,omitempty"`
}

// ClientOptions configures a daemon client.
type ClientOptions struct {
	RuntimeDir             string
	Version                string
	BrowserBin             string
	BrowserEngine          string
	BrowserBackend         string
	BrowserIsolation       string
	BrowserMode            string
	BrowserApprovalHosts   []string
	BrowserCriticalActions []string
	BrowserAllowHosts      []string
	BrowserAllowPorts      []int
	BrowserImage           string
	BrowserSeccompProfile  string
	Executable             string
	WorkingDir             string
	StateDirs              browser.StateDirs
	Approver               audit.Approver
	HTTPClient             *http.Client
	CommandFunc            func(context.Context, DaemonSpec) error
	// IgnoreDaemonConfig skips the browser.mode compatibility check, so status
	// probes can report a live daemon regardless of its startup configuration.
	IgnoreDaemonConfig bool
}

// RunOptions configures a daemon process.
type RunOptions struct {
	RuntimeDir             string
	Version                string
	BrowserBin             string
	BrowserEngine          string
	BrowserBackend         string
	BrowserIsolation       string
	BrowserMode            string
	BrowserApprovalHosts   []string
	BrowserCriticalActions []string
	BrowserAllowHosts      []string
	BrowserAllowPorts      []int
	BrowserImage           string
	BrowserSeccompProfile  string
	AuditDir               string
	IdleTimeout            time.Duration
	ReapInterval           time.Duration
	Lifecycle              browser.LifecycleOptions
	Logger                 *slog.Logger
	LogPath                string
	LogMaxBytes            int64
	Pool                   *browser.Pool
	Pools                  map[browser.Engine]*browser.Pool
	Audit                  audit.Recorder
	// OCIRuntime bypasses container runtime selection when set.
	OCIRuntime oci.Runtime
	// OCISelect resolves the container runtime on the first browser command and
	// defaults to oci.Select.
	OCISelect func(context.Context, oci.Config) (oci.Runtime, oci.Info, error)
	// ProcessGuard starts the orphan cleanup guard for browser processes and
	// containers.
	ProcessGuard bool
}

// BrowserServiceFactory creates one persistent browser service.
type BrowserServiceFactory func(browser.PersistentServiceOptions) *browser.PersistentService

// ServerOptions configures a daemon HTTP server.
type ServerOptions struct {
	Version                  string
	Token                    string
	StartedAt                time.Time
	Clock                    func() time.Time
	Lifecycle                browser.LifecycleOptions
	Logger                   *slog.Logger
	Pool                     *browser.Pool
	Pools                    map[browser.Engine]*browser.Pool
	BrowserBin               string
	BrowserEngine            string
	BrowserBackend           string
	BrowserIsolation         browser.Isolation
	BrowserMode              string
	BrowserApprovalHosts     []string
	BrowserCriticalActions   []string
	BrowserAllowHosts        []string
	BrowserAllowPorts        []int
	ProxyEnv                 map[string]string
	BrowserImage             string
	BrowserSeccompProfile    string
	Policy                   browser.RequestPolicy
	Audit                    audit.Recorder
	Runtime                  oci.Runtime // manages containers; *lazyOCIRuntime defers selection
	ProcessGuard             browser.ProcessGuard
	PersistentServiceFactory BrowserServiceFactory
	ManagerFactory           func(browser.ManagerOptions) *browser.ProfileManager
}
