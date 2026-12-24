package browser

import (
	"context"
	"errors"
	"time"

	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/oci"
)

// ErrBrowserMissing reports that no usable Chromium-compatible browser could be launched.
var ErrBrowserMissing = errors.New("browser missing")

// ErrPoolClosed reports that a browser worker was requested after pool shutdown.
var ErrPoolClosed = errors.New("browser pool closed")

// ErrBrowserStateUnavailable reports missing or unusable persistent browser
// state, including a stale page context or closed transport that survived one
// rehydration attempt. The underlying cause stays wrapped.
var ErrBrowserStateUnavailable = errors.New("browser state unavailable")

// ErrBrowserStateCorrupt reports unreadable persistent browser state.
var ErrBrowserStateCorrupt = errors.New("browser state corrupt")

// ErrBrowserLifecycleCorrupt reports unreadable persistent lifecycle state.
var ErrBrowserLifecycleCorrupt = errors.New("browser lifecycle corrupt")

// ErrBrowserLifecycleUnsupported reports an unsupported lifecycle schema.
var ErrBrowserLifecycleUnsupported = errors.New("browser lifecycle unsupported")

// ErrBrowserLifecyclePersist reports a failed lifecycle state write.
var ErrBrowserLifecyclePersist = errors.New("browser lifecycle persist")

// ErrBrowserIdentityUnavailable reports a process identity that cannot be verified.
var ErrBrowserIdentityUnavailable = errors.New("browser process identity unavailable")

// ErrContainerLaunch reports a failed browser container launch or identity check.
var ErrContainerLaunch = errors.New("browser container launch failed")

// ErrPolicyDenied reports an action denied by the browser policy.
var ErrPolicyDenied = errors.New("browser policy denied")

// ErrApprovalRequired reports an action that requires explicit approval.
var ErrApprovalRequired = errors.New("browser approval required")

// ErrSelectorNotFound reports a selector that never matched within the bounded
// click or input lookup, or within the caller wait window.
var ErrSelectorNotFound = errors.New("selector not found")

// ErrElementNotInteractive reports a matched selector that rejected the action.
var ErrElementNotInteractive = errors.New("element not interactive")

// ErrDownloadTimeout reports a clicked download target that produced no file
// within the caller wait window.
var ErrDownloadTimeout = errors.New("download timeout")

// ErrPageNotFound reports a page id that no longer exists in the browser session.
var ErrPageNotFound = errors.New("page not found")

// ErrPageLimit reports that a session already holds the maximum number of
// navigable pages.
var ErrPageLimit = errors.New("browser page limit reached")

// WorkerFactory creates a browser worker for a pool slot.
type WorkerFactory func(context.Context) (Worker, error)

// ConfiguredWorkerFactory creates a browser worker from resolved worker options.
type ConfiguredWorkerFactory func(context.Context, WorkerOptions) (Worker, error)

// Worker owns one browser instance and runs page-scoped browser operations.
type Worker interface {
	OpenPage(context.Context, PageRequest) (LoadedPage, error)
	CaptureScreenshot(context.Context, ScreenshotRequest) ([]byte, error)
	Close() error
}

// WorkerOptions is the exported worker creation configuration seam.
type WorkerOptions struct {
	BrowserBin       string
	NoSandbox        bool
	UserDataDir      string
	Headless         bool
	ProxyURL         string
	BlockedResources ResourceSet
	RequestPolicy    RequestPolicy
}

// Resource identifies a browser resource class that can be blocked.
type Resource uint8

const (
	// ResourceImages blocks common image resources.
	ResourceImages Resource = 1 << iota
	// ResourceFonts blocks common font resources.
	ResourceFonts
	// ResourceMedia blocks common audio and video resources.
	ResourceMedia
)

// ResourceSet stores browser resource block flags.
type ResourceSet uint8

// Has reports whether resource is enabled in the set.
func (set ResourceSet) Has(resource Resource) bool {
	return set&ResourceSet(resource) != 0
}

// Isolation identifies how a persistent browser runs.
type Isolation string

const (
	// IsolationContainer runs the browser in an OCI container.
	IsolationContainer Isolation = "container"
	// IsolationHost runs the browser directly on the host.
	IsolationHost Isolation = "host"
)

// InstanceKey identifies one persistent browser instance.
type InstanceKey struct {
	Scope   string
	Profile string
	Engine  Engine
}

// Instance describes one running persistent browser instance.
type Instance struct {
	Key         InstanceKey
	ContainerID string
	DebugURL    string
	ProxyURL    string
	Runtime     oci.Info
	Isolation   Isolation
	DownloadDir DownloadDir
}

// DownloadDir describes host and container download paths.
type DownloadDir struct {
	Host      string
	Container string
}

// Manager owns one persistent browser instance per profile.
type Manager interface {
	Ensure(context.Context, InstanceKey) (Instance, error)
	Stop(context.Context, InstanceKey) error
	List(context.Context, string) ([]Instance, error)
	Shutdown(context.Context) error
}

// PageRequest describes a rendered page fetch operation.
type PageRequest struct {
	URL       string
	MaxBytes  int64
	Headers   map[string]string
	UserAgent string
	Engine    Engine
}

// LoadedPage is the rendered HTML returned by a browser worker together with
// the navigation status and the measured load phases.
type LoadedPage struct {
	URL     string
	HTML    string
	Status  int
	Timings RenderTimings
}

// RenderTimings records the measured phases of one rendered page load.
// Navigation covers the document request through response headers, Wait covers
// the page load, and Body covers reading the rendered HTML. Total is wall-clock
// for the render and is at least the sum of the phases.
type RenderTimings struct {
	Navigation time.Duration `json:"navigation"`
	Wait       time.Duration `json:"wait"`
	Body       time.Duration `json:"body"`
	Total      time.Duration `json:"total"`
}

// Screenshot scale bounds. Scale 1 captures at full size, and lower values
// shrink the PNG so a heavy capture stays manageable.
const (
	MinScreenshotScale     = 0.1
	MaxScreenshotScale     = 1.0
	DefaultScreenshotScale = 1.0
)

// ValidScreenshotScale reports whether scale is inside the accepted capture
// range. Callers reject an invalid scale before a browser call, while a worker
// falls back to DefaultScreenshotScale for the same values.
func ValidScreenshotScale(scale float64) bool {
	return scale >= MinScreenshotScale && scale <= MaxScreenshotScale
}

// CaptureRequest selects the persistent page a URL-less capture targets.
// An empty PageID resolves the active page of the selected session.
type CaptureRequest struct {
	ProfileName string
	SessionName string
	PageID      string
	Engine      Engine
}

// ScreenshotRequest describes a rendered page screenshot operation. An empty
// URL captures CaptureRequest's page without reloading it.
type ScreenshotRequest struct {
	URL       string
	Path      string
	FullPage  bool
	Scale     float64 // Scale shrinks the capture; values outside the bounds fall back to 1.
	MaxBytes  int64
	Headers   map[string]string
	UserAgent string
	CaptureRequest
}

// StateDirs stores local and global persistent browser state roots.
type StateDirs struct {
	Local  string
	Global string
}

// MaintenanceOptions configures a non-killing browser maintenance pass.
// DryRun reports planned decisions without changing state.
type MaintenanceOptions struct {
	Profile string
	DryRun  bool
	Engine  Engine
}

// ReapOptions configures one maintenance pass. All also kills verified stale
// owned browsers; DryRun reports planned decisions without changing state.
type ReapOptions struct {
	All     bool
	DryRun  bool
	Profile string
	Engine  Engine
}

// ProcessIdentity identifies a launched browser process for safe reaping.
type ProcessIdentity struct {
	StartedAt  time.Time
	Executable string
}

// ReapDecision records one action taken or planned during a maintenance pass.
type ReapDecision struct {
	Action      string
	ContainerID string
	Network     string
	Reason      string
	Scope       string
	ProfileName string
	SessionName string
	PageID      string
	PID         int
	Owned       bool
	Age         time.Duration
}

// StartRequest describes a persistent browser launch request.
type StartRequest struct {
	Scope   string
	Profile string
	Show    bool
	Engine  Engine
}

// StopRequest describes a persistent browser stop request.
type StopRequest struct {
	Scope   string
	Profile string
	Engine  Engine
}

// StatusRequest describes a persistent browser status request.
type StatusRequest struct {
	Scope   string
	Profile string
	Engine  Engine
}

// ConnectRequest describes an external browser debugger connection request.
type ConnectRequest struct {
	Scope    string
	HostPort string
	Engine   Engine
}

// BrowserStatus describes persistent browser state for JSON output.
//
//nolint:revive // BrowserStatus is the explicit CLI JSON contract name.
type BrowserStatus struct {
	Status       string    `json:"status"`
	Engine       Engine    `json:"engine"`
	Scope        string    `json:"scope"`
	Profile      string    `json:"profile,omitempty"`
	Isolation    Isolation `json:"isolation,omitempty"`
	ContainerID  string    `json:"container_id,omitempty"`
	DebugURL     string    `json:"debug_url,omitempty"`
	BrowserPID   int       `json:"browser_pid,omitempty"`
	Owned        bool      `json:"owned"`
	DataDir      string    `json:"data_dir,omitempty"`
	ActivePageID string    `json:"active_page_id,omitempty"`
}

// LaunchRequest describes an owned persistent Chrome launch.
type LaunchRequest struct {
	Scope               string
	Profile             string
	Engine              Engine
	InstanceID          string
	DataDir             string
	Show                bool
	BrowserBin          string
	NoSandbox           bool
	AllowPrivateNetwork bool
}

// LaunchResult describes an owned persistent Chrome launch result.
type LaunchResult struct {
	DebugURL      string
	BrowserPID    int
	ContainerID   string
	ContainerName string
	Isolation     Isolation
	DownloadDir   string
	diagnostics   *processOutputTail
}

// OpenPageRequest describes a persistent session page open operation.
type OpenPageRequest struct {
	ProfileName string
	SessionName string
	URL         string
	Headers     map[string]string
	UserAgent   string
	Engine      Engine
}

// SessionRequest selects a persistent browser session.
type SessionRequest struct {
	ProfileName string
	SessionName string
	Engine      Engine
}

// PageSelection selects a persistent browser page.
type PageSelection struct {
	ProfileName string
	SessionName string
	PageID      string
	Engine      Engine
}

// PageInfo describes a persistent browser page for JSON output. Status is the
// HTTP status observed for the current navigation, and zero when unobserved.
type PageInfo struct {
	ID          string `json:"id"`
	URL         string `json:"url,omitempty"`
	Title       string `json:"title,omitempty"`
	Status      int    `json:"status,omitempty"`
	Active      bool   `json:"active"`
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
}

// InteractionRequest describes a manual browser click action. A11yID replaces
// Selector when it names an accessibility node id.
type InteractionRequest struct {
	ProfileName string
	SessionName string
	PageID      string
	Selector    string
	A11yID      string
	Host        string
	Engine      Engine
}

// InputRequest describes a selector text input action. A11yID replaces
// Selector when it names an accessibility node id.
type InputRequest struct {
	ProfileName string
	SessionName string
	PageID      string
	Selector    string
	A11yID      string
	Text        string
	Host        string
	Engine      Engine
}

// WaitState identifies a manual wait condition.
type WaitState string

const (
	// WaitAttached waits until a selector exists in the DOM, up to the caller deadline.
	WaitAttached WaitState = "attached"
	// WaitVisible waits until a selector is visible, up to the caller deadline.
	WaitVisible WaitState = "visible"
)

// WaitRequest describes a selector wait action bounded by the caller context.
type WaitRequest struct {
	ProfileName string
	SessionName string
	PageID      string
	Selector    string
	State       WaitState
	Engine      Engine
}

// AccessibilityRequest describes accessibility tree extraction. MaxDepth zero
// returns the full tree; a positive value caps the tree depth.
type AccessibilityRequest struct {
	ProfileName string
	SessionName string
	PageID      string
	MaxDepth    int
	Engine      Engine
}

// AccessibilityTree is a stable accessibility snapshot of unignored nodes.
type AccessibilityTree struct {
	Nodes []AccessibilityNode `json:"nodes"`
}

// AccessibilityBounds is an accessibility node rectangle in CSS pixels.
type AccessibilityBounds struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// AccessibilityNode is a stable accessibility node with optional identity,
// value, state, and bounds. ID is the decimal backend DOM node id, which also
// targets the node for click and input, or the AX node id when the backend id
// is absent, which does not. Bounds is the AX rect when the tree carries one,
// otherwise the DOM content rect, and nil when the node has no layout box.
type AccessibilityNode struct {
	ID     string               `json:"id,omitempty"`
	Role   string               `json:"role,omitempty"`
	Name   string               `json:"name,omitempty"`
	Value  string               `json:"value,omitempty"`
	State  AccessibilityState   `json:"state"`
	Bounds *AccessibilityBounds `json:"bounds,omitempty"`
}

// AccessibilityState holds the boolean accessibility properties that decide
// whether a node is actionable. A false field means the property is absent,
// false, or a tristate "mixed" value.
type AccessibilityState struct {
	Disabled  bool `json:"disabled,omitempty"`
	Checked   bool `json:"checked,omitempty"`
	Expanded  bool `json:"expanded,omitempty"`
	Selected  bool `json:"selected,omitempty"`
	Focused   bool `json:"focused,omitempty"`
	Required  bool `json:"required,omitempty"`
	Readonly  bool `json:"readonly,omitempty"`
	Multiline bool `json:"multiline,omitempty"`
}

// DownloadRequest describes a browser-session download capture.
type DownloadRequest struct {
	ProfileName string
	SessionName string
	PageID      string
	Selector    string
	Path        string
	Host        string
	Engine      Engine
}

// CapturedDownload describes a file written from browser download bytes.
type CapturedDownload struct {
	Path        string `json:"path"`
	Bytes       any    `json:"bytes"`
	ContentType string `json:"content_type,omitempty"`
}

// ResponseMetadataRequest describes network response metadata capture.
// MaxHeaderBytes bounds the returned header bytes; zero or negative keeps the
// default 4096-byte limit. An empty URL probes CaptureRequest's page URL.
type ResponseMetadataRequest struct {
	URL            string
	MaxHeaderBytes int
	CaptureRequest
}

// ResponseMetadata is bounded network response metadata for JSON output.
// BodyBytes reports the declared Content-Length when present, otherwise the
// bytes drained within the read bound. BodyTruncated is true only when the
// body exceeded the read bound without a declared length. Redirects lists the
// followed hop URLs in order, final URL included and initial URL excluded.
// ElapsedMS covers the whole exchange through the end of the body read, in
// milliseconds.
type ResponseMetadata struct {
	URL           string              `json:"url"`
	Status        int                 `json:"status,omitempty"`
	ContentType   string              `json:"content_type,omitempty"`
	Headers       map[string][]string `json:"headers,omitempty"`
	BodyBytes     int64               `json:"body_bytes,omitempty"`
	BodyTruncated bool                `json:"body_truncated,omitempty"`
	Redirects     []string            `json:"redirects,omitempty"`
	ElapsedMS     int64               `json:"elapsed_ms"`
}

// PDFRequest describes a browser PDF capture operation. An empty URL captures
// CaptureRequest's page without reloading it.
type PDFRequest struct {
	URL      string
	Path     string
	MaxBytes int64
	CaptureRequest
}

// ManualChallengeRequest selects a page for manual challenge detection.
type ManualChallengeRequest struct {
	ProfileName string
	SessionName string
	PageID      string
	Engine      Engine
}

// ManualChallengeResult reports challenge state without solving it.
type ManualChallengeResult struct {
	ManualRequired bool              `json:"manual_required"`
	Kind           string            `json:"kind,omitempty"`
	Solved         bool              `json:"solved"`
	Warnings       []content.Warning `json:"warnings"`
}
