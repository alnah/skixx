package browser

import (
	"context"
	"fmt"
)

// BrowserConnection is the lifecycle surface shared by every persistent
// browser connection. Capabilities are optional narrow interfaces asserted by
// callers before use.
//
//nolint:revive // BrowserConnection is the explicit test and seam name for this API.
type BrowserConnection interface {
	Ping(context.Context) error
	Close(context.Context) error
	Disconnect(context.Context) error
}

// StatelessConnection runs URL-scoped rendered page operations and owns its
// worker resources.
type StatelessConnection interface {
	OpenStatelessPage(context.Context, PageRequest) (LoadedPage, error)
	CaptureScreenshot(context.Context, ScreenshotRequest) ([]byte, error)
	Close(context.Context) error
}

type pageConnection interface {
	OpenPage(context.Context, OpenPageRequest) (PageInfo, error)
	ListPages(context.Context, SessionRequest) ([]PageInfo, error)
	SwitchPage(context.Context, PageSelection) (PageInfo, error)
	ClosePage(context.Context, PageSelection) error
}

type interactionConnection interface {
	Click(context.Context, InteractionRequest) error
	Input(context.Context, InputRequest) error
	Wait(context.Context, WaitRequest) error
}

type accessibilityConnection interface {
	AccessibilityTree(context.Context, AccessibilityRequest) (AccessibilityTree, error)
}

type downloadConnection interface {
	Download(context.Context, DownloadRequest) (CapturedDownload, error)
}

type metadataConnection interface {
	ResponseMetadata(context.Context, ResponseMetadataRequest) (ResponseMetadata, error)
}

type pdfConnection interface {
	CapturePDF(context.Context, PDFRequest) ([]byte, error)
}

type currentCaptureConnection interface {
	CaptureCurrentScreenshot(context.Context, PageSelection, ScreenshotRequest) ([]byte, error)
	CaptureCurrentPDF(context.Context, PageSelection, PDFRequest) ([]byte, error)
	CurrentResponseMetadata(context.Context, PageSelection, ResponseMetadataRequest) (ResponseMetadata, error)
}

type challengeConnection interface {
	DetectManualChallenge(context.Context, ManualChallengeRequest) (ManualChallengeResult, error)
}

func capabilityUnsupportedError(engine Engine, capability Capability) error {
	return &CapabilityUnsupportedError{
		Engine:     normalizedProfileEngine(engine),
		Capability: capability,
	}
}

func connectionCapabilityError(
	engine Engine,
	capability Capability,
	label string,
) error {
	return fmt.Errorf(
		"persistent browser does not support %s: %w",
		label,
		capabilityUnsupportedError(engine, capability),
	)
}

func workerCapabilityError(
	engine Engine,
	capability Capability,
	label string,
) error {
	return fmt.Errorf(
		"browser worker does not support %s: %w",
		label,
		capabilityUnsupportedError(engine, capability),
	)
}

func requirePageConnection(connection BrowserConnection, engine Engine) (pageConnection, error) {
	target, ok := connection.(pageConnection)
	if !ok {
		return nil, connectionCapabilityError(engine, CapabilityPersistentPages, "persistent pages")
	}
	return target, nil
}

func requireInteractionConnection(
	connection BrowserConnection,
	engine Engine,
) (interactionConnection, error) {
	target, ok := connection.(interactionConnection)
	if !ok {
		return nil, connectionCapabilityError(engine, CapabilityInteraction, "interactions")
	}
	return target, nil
}

func requireAccessibilityConnection(
	connection BrowserConnection,
	engine Engine,
) (accessibilityConnection, error) {
	target, ok := connection.(accessibilityConnection)
	if !ok {
		return nil, connectionCapabilityError(engine, CapabilityAccessibility, "accessibility")
	}
	return target, nil
}

func requireDownloadConnection(
	connection BrowserConnection,
	engine Engine,
) (downloadConnection, error) {
	target, ok := connection.(downloadConnection)
	if !ok {
		return nil, connectionCapabilityError(engine, CapabilityDownload, "downloads")
	}
	return target, nil
}

func requireMetadataConnection(
	connection BrowserConnection,
	engine Engine,
) (metadataConnection, error) {
	target, ok := connection.(metadataConnection)
	if !ok {
		return nil, connectionCapabilityError(engine, CapabilityResponseMetadata, "response metadata")
	}
	return target, nil
}

func requirePDFConnection(connection BrowserConnection, engine Engine) (pdfConnection, error) {
	target, ok := connection.(pdfConnection)
	if !ok {
		return nil, connectionCapabilityError(engine, CapabilityPDF, "pdf capture")
	}
	return target, nil
}

func requireCurrentCaptureConnection(
	connection BrowserConnection,
	engine Engine,
) (currentCaptureConnection, error) {
	target, ok := connection.(currentCaptureConnection)
	if !ok {
		return nil, connectionCapabilityError(engine, CapabilityCurrentCapture, "current capture")
	}
	return target, nil
}

func requireChallengeConnection(
	connection BrowserConnection,
	engine Engine,
) (challengeConnection, error) {
	target, ok := connection.(challengeConnection)
	if !ok {
		return nil, connectionCapabilityError(engine, CapabilityManualChallenge, "manual challenge detection")
	}
	return target, nil
}

func requireStatelessConnection(
	connection BrowserConnection,
	engine Engine,
) (StatelessConnection, error) {
	target, ok := connection.(StatelessConnection)
	if !ok {
		return nil, connectionCapabilityError(engine, CapabilityStatelessPage, "stateless pages")
	}
	return target, nil
}
