package browser

import (
	"context"
)

// resolveCapturePage connects to the stored browser, resolves the target page,
// and returns its live URL. An empty PageID resolves and repairs the active
// page; a vanished explicit id reports ErrPageNotFound.
func (service *PersistentService) resolveCapturePage(
	ctx context.Context,
	capture CaptureRequest,
) (persistentBrowserState, BrowserConnection, PageSelection, string, error) {
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return persistentBrowserState{}, nil, PageSelection{}, "", err
	}
	key := newPersistentSessionKey(state.Scope, capture.ProfileName, capture.SessionName)
	pageID, err := service.targetPageID(ctx, connection, key, &state, capture.PageID)
	if err != nil {
		return persistentBrowserState{}, nil, PageSelection{}, "", err
	}
	selection := PageSelection{
		ProfileName: capture.ProfileName,
		SessionName: capture.SessionName,
		PageID:      pageID,
	}
	pages, err := service.listPagesForOperation(ctx, state.Scope, connection, selectionSession(selection))
	if err != nil {
		return persistentBrowserState{}, nil, PageSelection{}, "", err
	}
	return state, connection, selection, pageURLByID(pages, pageID), nil
}

// pageURLByID returns the URL tracked for pageID, or an empty string when the
// page is not listed.
func pageURLByID(pages []PageInfo, pageID string) string {
	for _, page := range pages {
		if page.ID == pageID {
			return page.URL
		}
	}
	return ""
}

// finishCurrentCapture records the capture use in the lifecycle.
func (service *PersistentService) finishCurrentCapture(
	state persistentBrowserState,
	selection PageSelection,
) error {
	service.touchRequestPage(state, selection.ProfileName, selection.SessionName, selection.PageID)
	return service.persistLifecycle(state.Scope)
}

func (service *PersistentService) screenshotCurrent(
	ctx context.Context,
	request ScreenshotRequest,
) error {
	if err := service.requireCapability(CapabilityCurrentCapture); err != nil {
		return err
	}
	state, connection, selection, pageURL, err := service.resolveCapturePage(ctx, request.CaptureRequest)
	if err != nil {
		return err
	}
	if allowErr := service.allow(ctx, ActionScreenshot, policyHostFromURL(pageURL)); allowErr != nil {
		return allowErr
	}
	capture, err := requireCurrentCaptureConnection(connection, service.engine)
	if err != nil {
		return err
	}
	image, captureErr := capture.CaptureCurrentScreenshot(ctx, selection, request)
	if captureErr != nil {
		return captureErr
	}
	if err := writeBrowserCaptureFile(request.Path, image, "screenshot", request.MaxBytes); err != nil {
		return err
	}
	return service.finishCurrentCapture(state, selection)
}

func (service *PersistentService) pdfCurrent(ctx context.Context, request PDFRequest) error {
	if err := service.requireCapability(CapabilityCurrentCapture); err != nil {
		return err
	}
	state, connection, selection, pageURL, err := service.resolveCapturePage(ctx, request.CaptureRequest)
	if err != nil {
		return err
	}
	if allowErr := service.allow(ctx, ActionPDF, policyHostFromURL(pageURL)); allowErr != nil {
		return allowErr
	}
	capture, err := requireCurrentCaptureConnection(connection, service.engine)
	if err != nil {
		return err
	}
	pdf, captureErr := capture.CaptureCurrentPDF(ctx, selection, request)
	if captureErr != nil {
		return captureErr
	}
	if err := writeBrowserCaptureFile(request.Path, pdf, "pdf", request.MaxBytes); err != nil {
		return err
	}
	return service.finishCurrentCapture(state, selection)
}

func (service *PersistentService) metadataCurrent(
	ctx context.Context,
	request ResponseMetadataRequest,
) (ResponseMetadata, error) {
	if err := service.requireCapability(CapabilityCurrentCapture); err != nil {
		return ResponseMetadata{}, err
	}
	state, connection, selection, _, err := service.resolveCapturePage(ctx, request.CaptureRequest)
	if err != nil {
		return ResponseMetadata{}, err
	}
	capture, err := requireCurrentCaptureConnection(connection, service.engine)
	if err != nil {
		return ResponseMetadata{}, err
	}
	metadata, captureErr := capture.CurrentResponseMetadata(ctx, selection, request)
	if captureErr != nil {
		return ResponseMetadata{}, captureErr
	}
	metadata = normalizeResponseMetadata(metadata, request)
	if err := service.finishCurrentCapture(state, selection); err != nil {
		return ResponseMetadata{}, err
	}
	return metadata, nil
}
