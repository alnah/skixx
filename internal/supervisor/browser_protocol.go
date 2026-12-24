package supervisor

const (
	// MethodBrowserStart launches or reuses a persistent browser.
	MethodBrowserStart = "browser.start"
	// MethodBrowserStop stops a persistent browser.
	MethodBrowserStop = "browser.stop"
	// MethodBrowserStatus reports persistent browser state.
	MethodBrowserStatus = "browser.status"
	// MethodBrowserConnect connects an external browser.
	MethodBrowserConnect = "browser.connect"
	// MethodBrowserOpen opens a persistent page.
	MethodBrowserOpen = "browser.open"
	// MethodBrowserPages lists persistent pages.
	MethodBrowserPages = "browser.pages"
	// MethodBrowserSwitch selects a persistent page.
	MethodBrowserSwitch = "browser.switch"
	// MethodBrowserClosePage closes a persistent page.
	MethodBrowserClosePage = "browser.close-page"
	// MethodBrowserClick clicks a persistent page selector.
	MethodBrowserClick = "browser.click"
	// MethodBrowserInput types into a persistent page selector.
	MethodBrowserInput = "browser.input"
	// MethodBrowserWait waits for a persistent page selector.
	MethodBrowserWait = "browser.wait"
	// MethodBrowserAccessibility extracts a persistent accessibility tree.
	MethodBrowserAccessibility = "browser.accessibility"
	// MethodBrowserChallenge detects a manual challenge.
	MethodBrowserChallenge = "browser.challenge"
	// MethodBrowserScreenshot captures a stateless screenshot.
	MethodBrowserScreenshot = "browser.screenshot"
	// MethodBrowserPDF captures a stateless PDF.
	MethodBrowserPDF = "browser.pdf"
	// MethodBrowserDownload captures a persistent download.
	MethodBrowserDownload = "browser.download"
	// MethodBrowserMetadata captures stateless response metadata.
	MethodBrowserMetadata = "browser.metadata"
	// MethodBrowserPrune removes dead browser state and expired pages.
	MethodBrowserPrune = "browser.prune"
	// MethodBrowserReap runs one reaper pass and may kill stale owned browsers.
	MethodBrowserReap = "browser.reap"

	// CodeBrowserIsolationUnavailable reports a browser command refused because
	// no usable container runtime is available.
	CodeBrowserIsolationUnavailable = "browser_isolation_unavailable"
	// CodeBrowserStateUnavailable reports missing or unusable browser state.
	CodeBrowserStateUnavailable = "browser_state_unavailable"
	// CodeBrowserStateCorrupt reports corrupt browser state.
	CodeBrowserStateCorrupt = "browser_state_corrupt"
	// CodeBrowserLifecycleCorrupt reports corrupt browser lifecycle state.
	CodeBrowserLifecycleCorrupt = "browser_lifecycle_corrupt"
	// CodeBrowserLifecycleUnsupported reports an unsupported lifecycle schema.
	CodeBrowserLifecycleUnsupported = "browser_lifecycle_unsupported"
	// CodePolicyDenied reports an action denied by browser policy.
	CodePolicyDenied = "policy_denied"
	// CodeApprovalRequired reports an action that needs approval.
	CodeApprovalRequired = "approval_required"
	// CodeAuditUnavailable reports an audit write failure.
	CodeAuditUnavailable = "audit_unavailable"
	// CodeSelectorNotFound reports a selector that never matched in time.
	CodeSelectorNotFound = "selector_not_found"
	// CodeElementNotInteractive reports a matched selector that rejected the action.
	CodeElementNotInteractive = "element_not_interactive"
	// CodePageNotFound reports a page id that no longer exists in the session.
	CodePageNotFound = "page_not_found"
	// CodePageLimit reports a session that already holds the maximum number of
	// navigable pages.
	CodePageLimit = "page_limit_reached"
	// CodeBrowserEngineUnknown reports an engine name outside the supported set.
	CodeBrowserEngineUnknown = "browser_engine_unknown"
	// CodeBrowserEngineNotInstalled reports a missing engine executable.
	CodeBrowserEngineNotInstalled = "browser_engine_not_installed"
	// CodeBrowserEngineUnavailable reports an engine that failed to start.
	CodeBrowserEngineUnavailable = "browser_engine_unavailable"
	// CodeBrowserCapabilityUnsupported reports a capability absent from the engine.
	CodeBrowserCapabilityUnsupported = "browser_capability_unsupported"
	// CodeBrowserEngineProfileMismatch reports state owned by another engine.
	CodeBrowserEngineProfileMismatch = "browser_engine_profile_mismatch"

	// BrowserIsolationHint names the explicit host escape hatch for machines
	// without a container runtime. It is shared by daemon health, daemon status,
	// and command error hints so the recovery path never drifts.
	BrowserIsolationHint = "set browser.isolation=host when no container runtime is available, then retry"
)

// BrowserReadiness describes whether the configured browser isolation can serve
// browser commands. Container isolation is ready only once the container
// runtime resolves, so a degraded browser is never hidden behind a running
// daemon. Reason carries the stable error code and Hint the recovery path when
// Ready is false.
type BrowserReadiness struct {
	Isolation string `json:"isolation"`
	Ready     bool   `json:"ready"`
	Reason    string `json:"reason,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

// BrowserStartParams describes a persistent browser start.
type BrowserStartParams struct {
	Scope   string `json:"scope,omitempty"`
	Profile string `json:"profile,omitempty"`
	Show    bool   `json:"show,omitempty"`
	Engine  string `json:"engine,omitempty"`
}

// BrowserStopParams describes a persistent browser stop.
type BrowserStopParams struct {
	Scope   string `json:"scope,omitempty"`
	Profile string `json:"profile,omitempty"`
	Engine  string `json:"engine,omitempty"`
}

// BrowserStatusParams describes a persistent browser status request.
type BrowserStatusParams struct {
	Scope   string `json:"scope,omitempty"`
	Profile string `json:"profile,omitempty"`
	Engine  string `json:"engine,omitempty"`
}

// BrowserConnectParams describes an external browser connection.
type BrowserConnectParams struct {
	Scope    string `json:"scope,omitempty"`
	HostPort string `json:"host_port"`
	Engine   string `json:"engine,omitempty"`
}

// BrowserOpenParams describes a persistent page open.
type BrowserOpenParams struct {
	ProfileName string            `json:"profile_name,omitempty"`
	SessionName string            `json:"session_name,omitempty"`
	URL         string            `json:"url"`
	Headers     map[string]string `json:"headers,omitempty"`
	UserAgent   string            `json:"user_agent,omitempty"`
	Engine      string            `json:"engine,omitempty"`
}

// BrowserSessionParams selects a persistent browser session.
type BrowserSessionParams struct {
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
	Engine      string `json:"engine,omitempty"`
}

// BrowserSelectionParams selects a persistent browser page.
type BrowserSelectionParams struct {
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
	PageID      string `json:"page_id,omitempty"`
	Engine      string `json:"engine,omitempty"`
}

// BrowserInteractionParams describes a persistent element action. A11yID
// replaces Selector when it names an accessibility node id.
type BrowserInteractionParams struct {
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
	PageID      string `json:"page_id,omitempty"`
	Selector    string `json:"selector"`
	A11yID      string `json:"a11y_id,omitempty"`
	Host        string `json:"host,omitempty"`
	Engine      string `json:"engine,omitempty"`
}

// BrowserInputParams describes a persistent text input. A11yID replaces
// Selector when it names an accessibility node id.
type BrowserInputParams struct {
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
	PageID      string `json:"page_id,omitempty"`
	Selector    string `json:"selector"`
	A11yID      string `json:"a11y_id,omitempty"`
	Text        string `json:"text"`
	Host        string `json:"host,omitempty"`
	Engine      string `json:"engine,omitempty"`
}

// BrowserWaitParams describes a persistent selector wait.
type BrowserWaitParams struct {
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
	PageID      string `json:"page_id,omitempty"`
	Selector    string `json:"selector"`
	State       string `json:"state"`
	Engine      string `json:"engine,omitempty"`
}

// BrowserAccessibilityParams describes accessibility extraction.
type BrowserAccessibilityParams struct {
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
	PageID      string `json:"page_id,omitempty"`
	MaxDepth    int    `json:"max_depth,omitempty"`
	Engine      string `json:"engine,omitempty"`
}

// BrowserChallengeParams describes manual challenge detection.
type BrowserChallengeParams struct {
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
	PageID      string `json:"page_id,omitempty"`
	Engine      string `json:"engine,omitempty"`
}

// BrowserDownloadParams describes a persistent download capture.
type BrowserDownloadParams struct {
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
	PageID      string `json:"page_id,omitempty"`
	Selector    string `json:"selector"`
	Path        string `json:"path"`
	Host        string `json:"host,omitempty"`
	Engine      string `json:"engine,omitempty"`
}

// BrowserScreenshotParams describes a screenshot. An empty URL captures the
// selected persistent page instead of a fresh page.
type BrowserScreenshotParams struct {
	URL         string            `json:"url,omitempty"`
	Path        string            `json:"path"`
	FullPage    bool              `json:"full_page,omitempty"`
	Scale       float64           `json:"scale,omitempty"`
	MaxBytes    int64             `json:"max_bytes,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	UserAgent   string            `json:"user_agent,omitempty"`
	ProfileName string            `json:"profile_name,omitempty"`
	SessionName string            `json:"session_name,omitempty"`
	PageID      string            `json:"page_id,omitempty"`
	Engine      string            `json:"engine,omitempty"`
}

// BrowserPDFParams describes a PDF capture. An empty URL prints the selected
// persistent page instead of a fresh page.
type BrowserPDFParams struct {
	URL         string `json:"url,omitempty"`
	Path        string `json:"path"`
	MaxBytes    int64  `json:"max_bytes,omitempty"`
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
	PageID      string `json:"page_id,omitempty"`
	Engine      string `json:"engine,omitempty"`
}

// BrowserMetadataParams describes response metadata capture. An empty URL
// probes the selected persistent page instead of a fresh page.
type BrowserMetadataParams struct {
	URL            string `json:"url,omitempty"`
	MaxHeaderBytes int    `json:"max_header_bytes,omitempty"`
	ProfileName    string `json:"profile_name,omitempty"`
	SessionName    string `json:"session_name,omitempty"`
	PageID         string `json:"page_id,omitempty"`
	Engine         string `json:"engine,omitempty"`
}

// BrowserMaintenanceParams describes one maintenance request. All is required
// for browser.reap and ignored by browser.prune.
type BrowserMaintenanceParams struct {
	Profile string `json:"profile,omitempty"`
	All     bool   `json:"all,omitempty"`
	DryRun  bool   `json:"dry_run,omitempty"`
	Engine  string `json:"engine,omitempty"`
}

// BrowserMaintenanceReport contains maintenance counters.
type BrowserMaintenanceReport struct {
	ClosedPages       int `json:"closed_pages"`
	ClosedSessions    int `json:"closed_sessions"`
	ClosedBrowsers    int `json:"closed_browsers"`
	RemovedStates     int `json:"removed_states"`
	RemovedLifecycles int `json:"removed_lifecycles"`
	RemovedProxies    int `json:"removed_proxies"`
	RemovedNetworks   int `json:"removed_networks"`
	KilledProcesses   int `json:"killed_processes"`
	Skipped           int `json:"skipped"`
	Failed            int `json:"failed"`
}

// BrowserMaintenanceDecision describes one maintenance action.
type BrowserMaintenanceDecision struct {
	Action      string `json:"action"`
	ContainerID string `json:"container_id,omitempty"`
	Network     string `json:"network,omitempty"`
	Reason      string `json:"reason"`
	Scope       string `json:"scope,omitempty"`
	ProfileName string `json:"profile,omitempty"`
	SessionName string `json:"session,omitempty"`
	PageID      string `json:"page_id,omitempty"`
	PID         int    `json:"pid,omitempty"`
	Owned       bool   `json:"owned,omitempty"`
	AgeMS       int64  `json:"age_ms,omitempty"`
}

// BrowserMaintenanceResult contains one maintenance report.
type BrowserMaintenanceResult struct {
	Report    BrowserMaintenanceReport     `json:"report"`
	Decisions []BrowserMaintenanceDecision `json:"decisions"`
	Warnings  []string                     `json:"warnings"`
}

// BrowserStatusResult describes persistent browser state.
type BrowserStatusResult struct {
	Status       string `json:"status"`
	Engine       string `json:"engine,omitempty"`
	Scope        string `json:"scope"`
	Profile      string `json:"profile,omitempty"`
	Isolation    string `json:"isolation,omitempty"`
	ContainerID  string `json:"container_id,omitempty"`
	DebugURL     string `json:"debug_url,omitempty"`
	BrowserPID   int    `json:"browser_pid,omitempty"`
	Owned        bool   `json:"owned"`
	DataDir      string `json:"data_dir,omitempty"`
	ActivePageID string `json:"active_page_id,omitempty"`
}

// BrowserPageResult describes one persistent page. Status is the HTTP status
// observed for the current navigation, and zero when unobserved.
type BrowserPageResult struct {
	ID          string `json:"id"`
	URL         string `json:"url,omitempty"`
	Title       string `json:"title,omitempty"`
	Status      int    `json:"status,omitempty"`
	Active      bool   `json:"active"`
	ProfileName string `json:"profile_name,omitempty"`
	SessionName string `json:"session_name,omitempty"`
}

// BrowserAccessibilityResult lists accessibility nodes in tree order.
type BrowserAccessibilityResult struct {
	Nodes []BrowserAccessibilityNode `json:"nodes"`
}

// BrowserAccessibilityNode is one accessibility node with optional identity,
// value, state, and bounds. ID is the decimal backend DOM node id, or the AX
// node id when the backend id is absent. Bounds is absent when the node has no
// rect bounds.
type BrowserAccessibilityNode struct {
	ID     string                      `json:"id,omitempty"`
	Role   string                      `json:"role,omitempty"`
	Name   string                      `json:"name,omitempty"`
	Value  string                      `json:"value,omitempty"`
	State  BrowserAccessibilityState   `json:"state"`
	Bounds *BrowserAccessibilityBounds `json:"bounds,omitempty"`
}

// BrowserAccessibilityState mirrors the boolean accessibility properties of a
// node on the wire.
type BrowserAccessibilityState struct {
	Disabled  bool `json:"disabled,omitempty"`
	Checked   bool `json:"checked,omitempty"`
	Expanded  bool `json:"expanded,omitempty"`
	Selected  bool `json:"selected,omitempty"`
	Focused   bool `json:"focused,omitempty"`
	Required  bool `json:"required,omitempty"`
	Readonly  bool `json:"readonly,omitempty"`
	Multiline bool `json:"multiline,omitempty"`
}

// BrowserAccessibilityBounds is an accessibility node rectangle in CSS pixels.
type BrowserAccessibilityBounds struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// BrowserChallengeResult reports manual challenge state.
type BrowserChallengeResult struct {
	ManualRequired bool     `json:"manual_required"`
	Kind           string   `json:"kind,omitempty"`
	Solved         bool     `json:"solved"`
	Warnings       []string `json:"warnings"`
}

// BrowserMetadataResult mirrors browser.ResponseMetadata on the wire, including
// body size, redirect hops, and elapsed milliseconds. The field layout must
// stay identical so the conversion helpers keep compiling.
type BrowserMetadataResult struct {
	URL           string              `json:"url"`
	Status        int                 `json:"status,omitempty"`
	ContentType   string              `json:"content_type,omitempty"`
	Headers       map[string][]string `json:"headers,omitempty"`
	BodyBytes     int64               `json:"body_bytes,omitempty"`
	BodyTruncated bool                `json:"body_truncated,omitempty"`
	Redirects     []string            `json:"redirects,omitempty"`
	ElapsedMS     int64               `json:"elapsed_ms"`
}

// BrowserDownloadResult contains a captured download summary.
type BrowserDownloadResult struct {
	Path        string `json:"path"`
	Bytes       int64  `json:"bytes"`
	ContentType string `json:"content_type,omitempty"`
}
