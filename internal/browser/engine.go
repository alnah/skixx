package browser

import (
	"errors"
	"fmt"
)

// Engine identifies one supported browser engine.
type Engine string

const (
	// EngineMoli selects Moli, the default browser engine.
	EngineMoli Engine = "moli"
	// EngineObscura selects Obscura for stateless stealth work.
	EngineObscura Engine = "obscura"
	// EngineChrome selects Chrome or Chromium for compatibility.
	EngineChrome Engine = "chrome"
)

// DefaultEngine is the browser engine used when configuration omits one.
const DefaultEngine = EngineMoli

// Capability identifies one browser operation class.
type Capability string

const (
	// CapabilityStatelessPage loads a page without a persistent session.
	CapabilityStatelessPage Capability = "stateless_page"
	// CapabilityScreenshot captures a screenshot of a URL or persistent page.
	CapabilityScreenshot Capability = "screenshot"
	// CapabilityPDF captures a PDF of a URL or persistent page.
	CapabilityPDF Capability = "pdf"
	// CapabilityResponseMetadata reads response metadata for a URL or page.
	CapabilityResponseMetadata Capability = "response_metadata"
	// CapabilityPersistentSessions starts, stops, and connects browser sessions.
	CapabilityPersistentSessions Capability = "persistent_sessions"
	// CapabilityPersistentPages manages pages in a persistent session.
	CapabilityPersistentPages Capability = "persistent_pages"
	// CapabilityInteraction clicks, types, and waits on a persistent page.
	CapabilityInteraction Capability = "interaction"
	// CapabilityAccessibility reads the accessibility tree of a persistent page.
	CapabilityAccessibility Capability = "accessibility"
	// CapabilityDownload captures a browser-triggered download.
	CapabilityDownload Capability = "download"
	// CapabilityCurrentCapture captures the active persistent page without reload.
	CapabilityCurrentCapture Capability = "current_capture"
	// CapabilityManualChallenge detects a challenge on a persistent page.
	CapabilityManualChallenge Capability = "manual_challenge"
	// CapabilityRequestPolicy applies browser request policy and interception.
	CapabilityRequestPolicy Capability = "request_policy"
	// CapabilityHeadful starts a visible browser window.
	CapabilityHeadful Capability = "headful"
)

var (
	// ErrEngineUnknown reports an engine name outside the supported set.
	ErrEngineUnknown = errors.New("browser engine unknown")
	// ErrEngineNotInstalled reports a missing engine executable or installation.
	ErrEngineNotInstalled = errors.New("browser engine not installed")
	// ErrEngineUnavailable reports an engine that failed to start or become ready.
	ErrEngineUnavailable = errors.New("browser engine unavailable")
	// ErrCapabilityUnsupported reports a capability absent from the selected engine.
	ErrCapabilityUnsupported = errors.New("browser capability unsupported")
	// ErrEngineProfileMismatch reports state owned by a different engine.
	ErrEngineProfileMismatch = errors.New("browser engine profile mismatch")
)

// CapabilityUnsupportedError names the engine and missing capability.
type CapabilityUnsupportedError struct {
	Engine     Engine
	Capability Capability
}

// Error returns a message naming the engine and capability.
func (err *CapabilityUnsupportedError) Error() string {
	return fmt.Sprintf("engine %s does not support capability %s", err.Engine, err.Capability)
}

// Unwrap returns ErrCapabilityUnsupported for errors.Is matching.
func (err *CapabilityUnsupportedError) Unwrap() error {
	return ErrCapabilityUnsupported
}

// EngineCapabilities declares which capability classes an engine supports.
type EngineCapabilities struct {
	StatelessPage      bool `json:"stateless_page"`
	Screenshot         bool `json:"screenshot"`
	PDF                bool `json:"pdf"`
	ResponseMetadata   bool `json:"response_metadata"`
	PersistentSessions bool `json:"persistent_sessions"`
	PersistentPages    bool `json:"persistent_pages"`
	Interaction        bool `json:"interaction"`
	Accessibility      bool `json:"accessibility"`
	Download           bool `json:"download"`
	CurrentCapture     bool `json:"current_capture"`
	ManualChallenge    bool `json:"manual_challenge"`
	RequestPolicy      bool `json:"request_policy"`
	Headful            bool `json:"headful"`
}

// Has reports whether capability is supported.
func (caps EngineCapabilities) Has(capability Capability) bool {
	switch capability {
	case CapabilityStatelessPage:
		return caps.StatelessPage
	case CapabilityScreenshot:
		return caps.Screenshot
	case CapabilityPDF:
		return caps.PDF
	case CapabilityResponseMetadata:
		return caps.ResponseMetadata
	case CapabilityPersistentSessions:
		return caps.PersistentSessions
	case CapabilityPersistentPages:
		return caps.PersistentPages
	case CapabilityInteraction:
		return caps.Interaction
	case CapabilityAccessibility:
		return caps.Accessibility
	case CapabilityDownload:
		return caps.Download
	case CapabilityCurrentCapture:
		return caps.CurrentCapture
	case CapabilityManualChallenge:
		return caps.ManualChallenge
	case CapabilityRequestPolicy:
		return caps.RequestPolicy
	case CapabilityHeadful:
		return caps.Headful
	default:
		return false
	}
}

// EngineDescriptor publishes one engine and its capabilities.
type EngineDescriptor struct {
	Engine       Engine             `json:"engine"`
	Default      bool               `json:"default"`
	Capabilities EngineCapabilities `json:"capabilities"`
	Limitations  []string           `json:"limitations,omitempty"`
	Image        string             `json:"image,omitempty"`
}

// EngineRegistry describes supported engines and enforces capabilities.
type EngineRegistry interface {
	Default() Engine
	Descriptor(Engine) (EngineDescriptor, error)
	Factory(Engine) (EngineFactory, error)
	List() []EngineDescriptor
	Require(Engine, Capability) error
}

func requireEngineCapability(engine Engine, capability Capability) error {
	return NewEngineRegistry().Require(normalizedProfileEngine(engine), capability)
}
