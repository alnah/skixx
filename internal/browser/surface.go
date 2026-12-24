package browser

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/alnah/skixx/internal/httpdownload"
	"github.com/alnah/skixx/internal/limits"
)

type persistentPageWorker interface {
	OpenPersistentPage(context.Context, OpenPageRequest) (PageInfo, error)
	ListPersistentPages(context.Context, SessionRequest) ([]PageInfo, error)
	SwitchPersistentPage(context.Context, PageSelection) (PageInfo, error)
	ClosePersistentPage(context.Context, PageSelection) error
}

type interactiveWorker interface {
	Click(context.Context, InteractionRequest) error
	Input(context.Context, InputRequest) error
	Wait(context.Context, WaitRequest) error
}

type accessibleWorker interface {
	AccessibilityTree(context.Context, AccessibilityRequest) (AccessibilityTree, error)
}

type downloadWorker interface {
	CaptureDownload(context.Context, DownloadRequest) (CapturedDownload, error)
}

type metadataWorker interface {
	ResponseMetadata(context.Context, ResponseMetadataRequest) (ResponseMetadata, error)
}

type pdfWorker interface {
	CapturePDF(context.Context, PDFRequest) ([]byte, error)
}

type manualChallengeWorker interface {
	DetectManualChallenge(context.Context, ManualChallengeRequest) (ManualChallengeResult, error)
}

func requirePersistentPageWorker(worker Worker, engine Engine) (persistentPageWorker, error) {
	persistentWorker, ok := worker.(persistentPageWorker)
	if !ok {
		return nil, workerCapabilityError(engine, CapabilityPersistentPages, "persistent pages")
	}
	return persistentWorker, nil
}

func requireInteractiveWorker(worker Worker, engine Engine) (interactiveWorker, error) {
	interactive, ok := worker.(interactiveWorker)
	if !ok {
		return nil, workerCapabilityError(engine, CapabilityInteraction, "interactions")
	}
	return interactive, nil
}

func requireAccessibleWorker(worker Worker, engine Engine) (accessibleWorker, error) {
	accessible, ok := worker.(accessibleWorker)
	if !ok {
		return nil, workerCapabilityError(engine, CapabilityAccessibility, "accessibility")
	}
	return accessible, nil
}

func requireDownloadWorker(worker Worker, engine Engine) (downloadWorker, error) {
	downloads, ok := worker.(downloadWorker)
	if !ok {
		return nil, workerCapabilityError(engine, CapabilityDownload, "downloads")
	}
	return downloads, nil
}

func requireMetadataWorker(worker Worker, engine Engine) (metadataWorker, error) {
	metadata, ok := worker.(metadataWorker)
	if !ok {
		return nil, workerCapabilityError(engine, CapabilityResponseMetadata, "response metadata")
	}
	return metadata, nil
}

func requirePDFWorker(worker Worker, engine Engine) (pdfWorker, error) {
	pdf, ok := worker.(pdfWorker)
	if !ok {
		return nil, workerCapabilityError(engine, CapabilityPDF, "pdf capture")
	}
	return pdf, nil
}

func requireManualChallengeWorker(worker Worker, engine Engine) (manualChallengeWorker, error) {
	challenge, ok := worker.(manualChallengeWorker)
	if !ok {
		return nil, workerCapabilityError(engine, CapabilityManualChallenge, "manual challenge detection")
	}
	return challenge, nil
}

func writeBrowserFile(path string, data []byte, label string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("create %s directory: %w", label, err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", label, err)
	}
	return nil
}

func writeBrowserCaptureFile(path string, data []byte, label string, maxBytes int64) error {
	if err := rejectOversizedCapture(data, label, maxBytes); err != nil {
		return err
	}
	return writeBrowserFile(path, data, label)
}

func readBrowserCapture(reader io.Reader, label string, maxBytes int64) ([]byte, error) {
	maxBytes = browserCaptureMaxBytes(maxBytes)
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if err := rejectOversizedCapture(data, label, maxBytes); err != nil {
		return nil, err
	}
	return data, nil
}

func rejectOversizedCapture(data []byte, label string, maxBytes int64) error {
	maxBytes = browserCaptureMaxBytes(maxBytes)
	size := int64(len(data))
	if size <= maxBytes {
		return nil
	}
	return fmt.Errorf("%s capture %d bytes over %d bytes: %w", label, size, maxBytes, httpdownload.ErrFileTooLarge)
}

func browserCaptureMaxBytes(maxBytes int64) int64 {
	if maxBytes > 0 {
		return maxBytes
	}
	return limits.DefaultMaxBytes
}

func downloadBytes(value any) ([]byte, error) {
	switch typed := value.(type) {
	case []byte:
		return typed, nil
	case string:
		return []byte(typed), nil
	case nil:
		return nil, nil
	default:
		return nil, fmt.Errorf("download bytes have unsupported type %T", value)
	}
}
