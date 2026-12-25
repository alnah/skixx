package browser

import (
	"context"
	"errors"
	"time"
)

// OpenPage opens request.URL in the stored persistent browser and returns the
// active page. When the session already tracks a page whose URL matches after
// normalization, OpenPage reuses that page instead of opening a new one and
// switches to it unless it is already active. A new page is recorded in the
// lifecycle before the active page is saved.
func (service *PersistentService) OpenPage(ctx context.Context, request OpenPageRequest) (PageInfo, error) {
	if err := service.requireCapability(CapabilityPersistentPages); err != nil {
		return PageInfo{}, err
	}
	if err := ValidateNavigationURL(request.URL); err != nil {
		return PageInfo{}, err
	}
	if err := service.allow(ctx, ActionOpen, policyHostFromURL(request.URL)); err != nil {
		return PageInfo{}, err
	}
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return PageInfo{}, err
	}
	pageConn, err := requirePageConnection(connection, service.engine)
	if err != nil {
		return PageInfo{}, err
	}
	now := service.clock()
	record := service.ensureBrowser(state.Scope, now, state.Owned)
	key := newPersistentSessionKey(state.Scope, request.ProfileName, request.SessionName)
	session, _, syncErr := service.syncSessionPages(ctx, state.Scope, connection, key, now)
	if syncErr != nil {
		return PageInfo{}, syncErr
	}
	service.ensureSession(record, key, now)

	if page, reused := findReusablePage(session, request.URL, state.ActivePageID); reused {
		return service.activateReusedPage(ctx, state, pageConn, key, page, now)
	}
	if limitErr := service.checkPageLimit(session); limitErr != nil {
		return PageInfo{}, limitErr
	}

	page, err := pageConn.OpenPage(ctx, request)
	if err != nil {
		return PageInfo{}, err
	}
	service.recordPage(state.Scope, key, page, now)
	if err := service.persistLifecycle(state.Scope); err != nil {
		rollbackErr := service.closePage(ctx, connection, key, page.ID)
		return PageInfo{}, errors.Join(err, rollbackErr)
	}
	if err := service.saveActivePageID(state, page.ID); err != nil {
		return PageInfo{}, err
	}
	return page, nil
}

// findReusablePage returns the tracked session page whose URL matches rawURL
// after normalizePageURL. It prefers the active page and reports whether that
// page is active. The returned page keeps its tracked URL.
func findReusablePage(session *sessionRecord, rawURL string, activePageID string) (PageInfo, bool) {
	if session == nil {
		return PageInfo{}, false
	}
	target := normalizePageURL(rawURL)
	pageIDs := sortedPageIDs(session.Pages)
	if session.Pages[activePageID] != nil {
		pageIDs = append([]string{activePageID}, pageIDs...)
	}
	for _, pageID := range pageIDs {
		page := session.Pages[pageID]
		if normalizePageURL(page.URL) == target {
			return PageInfo{ID: pageID, URL: page.URL, Active: pageID == activePageID}, true
		}
	}
	return PageInfo{}, false
}

// activateReusedPage returns an already active page unchanged. Any other
// reused page is switched, recorded in the lifecycle, and saved as active.
func (service *PersistentService) activateReusedPage(
	ctx context.Context,
	state persistentBrowserState,
	connection pageConnection,
	key persistentSessionKey,
	page PageInfo,
	now time.Time,
) (PageInfo, error) {
	if page.Active {
		return page, nil
	}
	switched, err := connection.SwitchPage(ctx, PageSelection{
		ProfileName: key.ProfileName,
		SessionName: key.SessionName,
		PageID:      page.ID,
	})
	if err != nil {
		return PageInfo{}, err
	}
	return service.activatePage(state, key, switched, now)
}

// activatePage records page in the lifecycle, persists it, and saves it as the
// active page of state. It does not switch the browser.
func (service *PersistentService) activatePage(
	state persistentBrowserState,
	key persistentSessionKey,
	page PageInfo,
	now time.Time,
) (PageInfo, error) {
	service.recordPage(state.Scope, key, page, now)
	if err := service.persistLifecycle(state.Scope); err != nil {
		return PageInfo{}, err
	}
	if err := service.saveActivePageID(state, page.ID); err != nil {
		return PageInfo{}, err
	}
	return page, nil
}

// ListPages lists the pages tracked by the stored persistent browser. It
// synchronizes the lifecycle, marks exactly one active page, and saves the
// repaired active page id when the stored one was stale.
func (service *PersistentService) ListPages(ctx context.Context, request SessionRequest) ([]PageInfo, error) {
	if err := service.requireCapability(CapabilityPersistentPages); err != nil {
		return nil, err
	}
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return nil, err
	}
	now := service.clock()
	service.ensureBrowser(state.Scope, now, state.Owned)
	key := newPersistentSessionKey(state.Scope, request.ProfileName, request.SessionName)
	pages, err := service.listPagesForOperation(ctx, state.Scope, connection, request)
	if err != nil {
		return nil, err
	}
	pages = navigablePages(pages)
	if _, _, syncErr := service.syncSessionPages(ctx, state.Scope, connection, key, now); syncErr != nil {
		return nil, syncErr
	}
	if len(pages) > 0 {
		service.touchSession(state.Scope, key, now)
	}
	service.touchBrowser(state.Scope, now, state.Owned)
	if persistErr := service.persistLifecycle(state.Scope); persistErr != nil {
		return nil, persistErr
	}
	activeID, err := service.activePageForListing(pages, &state)
	if err != nil {
		return nil, err
	}
	service.markActivePage(pages, activeID)
	return pages, nil
}

// SwitchPage activates request.PageID in the browser, records it in the
// lifecycle, and saves it as the active page.
func (service *PersistentService) SwitchPage(ctx context.Context, request PageSelection) (PageInfo, error) {
	if err := service.requireCapability(CapabilityPersistentPages); err != nil {
		return PageInfo{}, err
	}
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return PageInfo{}, err
	}
	pageConn, err := requirePageConnection(connection, service.engine)
	if err != nil {
		return PageInfo{}, err
	}
	now := service.clock()
	service.ensureBrowser(state.Scope, now, state.Owned)
	key := newPersistentSessionKey(state.Scope, request.ProfileName, request.SessionName)
	if _, _, syncErr := service.syncSessionPages(ctx, state.Scope, connection, key, now); syncErr != nil {
		return PageInfo{}, syncErr
	}
	if rejectErr := service.rejectNonNavigablePage(ctx, connection, key, request.PageID); rejectErr != nil {
		return PageInfo{}, rejectErr
	}
	page, err := pageConn.SwitchPage(ctx, request)
	if err != nil {
		return PageInfo{}, err
	}
	return service.activatePage(state, key, page, now)
}

// ClosePage closes request.PageID, removes it from the lifecycle, and saves
// the page the browser reports active afterwards. An empty page id closes the
// resolved active page.
func (service *PersistentService) ClosePage(ctx context.Context, request PageSelection) error {
	if err := service.requireCapability(CapabilityPersistentPages); err != nil {
		return err
	}
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return err
	}
	pageConn, err := requirePageConnection(connection, service.engine)
	if err != nil {
		return err
	}
	now := service.clock()
	service.ensureBrowser(state.Scope, now, state.Owned)
	key := newPersistentSessionKey(state.Scope, request.ProfileName, request.SessionName)
	if request.PageID == "" {
		activePageID, resolveErr := service.resolveActivePage(ctx, connection, key, &state)
		if resolveErr != nil {
			return resolveErr
		}
		request.PageID = activePageID
	}
	if rejectErr := service.rejectNonNavigablePage(ctx, connection, key, request.PageID); rejectErr != nil {
		return rejectErr
	}
	if closeErr := pageConn.ClosePage(ctx, request); closeErr != nil {
		return closeErr
	}
	service.removePage(state.Scope, key, request.PageID)
	service.touchBrowser(state.Scope, now, state.Owned)
	if persistErr := service.persistLifecycle(state.Scope); persistErr != nil {
		return persistErr
	}
	pages, err := service.listPagesForOperation(ctx, state.Scope, connection, selectionSession(request))
	if err != nil {
		return err
	}
	return service.saveActivePageID(state, reportedActivePageID(pages))
}

// Click clicks a selector on the active or selected persistent page.
func (service *PersistentService) Click(ctx context.Context, request InteractionRequest) error {
	if err := service.requireCapability(CapabilityInteraction); err != nil {
		return err
	}
	if err := service.allow(ctx, ActionClick, request.Host); err != nil {
		return err
	}
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return err
	}
	interaction, err := requireInteractionConnection(connection, service.engine)
	if err != nil {
		return err
	}
	request.PageID = selectedPageID(request.PageID, state.ActivePageID)
	if err := interaction.Click(ctx, request); err != nil {
		return err
	}
	service.touchRequestPage(state, request.ProfileName, request.SessionName, request.PageID)
	service.persistAction(state.Scope)
	return nil
}

// Input types text into a selector on the active or selected persistent page.
func (service *PersistentService) Input(ctx context.Context, request InputRequest) error {
	if err := service.requireCapability(CapabilityInteraction); err != nil {
		return err
	}
	if err := service.allow(ctx, ActionInput, request.Host); err != nil {
		return err
	}
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return err
	}
	interaction, err := requireInteractionConnection(connection, service.engine)
	if err != nil {
		return err
	}
	request.PageID = selectedPageID(request.PageID, state.ActivePageID)
	if err := interaction.Input(ctx, request); err != nil {
		return err
	}
	service.touchRequestPage(state, request.ProfileName, request.SessionName, request.PageID)
	service.persistAction(state.Scope)
	return nil
}

// Wait waits for a selector on the active or selected persistent page.
func (service *PersistentService) Wait(ctx context.Context, request WaitRequest) error {
	if err := service.requireCapability(CapabilityInteraction); err != nil {
		return err
	}
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return err
	}
	interaction, err := requireInteractionConnection(connection, service.engine)
	if err != nil {
		return err
	}
	request.PageID = selectedPageID(request.PageID, state.ActivePageID)
	if err := interaction.Wait(ctx, request); err != nil {
		return err
	}
	service.touchRequestPage(state, request.ProfileName, request.SessionName, request.PageID)
	return service.persistLifecycle(state.Scope)
}

// AccessibilityTree extracts accessibility data from the active or selected
// persistent page, repairing a stale active page id first.
func (service *PersistentService) AccessibilityTree(
	ctx context.Context,
	request AccessibilityRequest,
) (AccessibilityTree, error) {
	if err := service.requireCapability(CapabilityAccessibility); err != nil {
		return AccessibilityTree{}, err
	}
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return AccessibilityTree{}, err
	}
	accessible, err := requireAccessibilityConnection(connection, service.engine)
	if err != nil {
		return AccessibilityTree{}, err
	}
	key := newPersistentSessionKey(state.Scope, request.ProfileName, request.SessionName)
	pageID, err := service.targetPageID(ctx, connection, key, &state, request.PageID)
	if err != nil {
		return AccessibilityTree{}, err
	}
	request.PageID = pageID
	tree, err := accessible.AccessibilityTree(ctx, request)
	if err != nil {
		return AccessibilityTree{}, err
	}
	service.touchRequestPage(state, request.ProfileName, request.SessionName, request.PageID)
	if err := service.persistLifecycle(state.Scope); err != nil {
		return AccessibilityTree{}, err
	}
	return tree, nil
}

// DetectManualChallenge reports manual challenge state for the active or
// selected persistent page, repairing a stale active page id first.
func (service *PersistentService) DetectManualChallenge(
	ctx context.Context,
	request ManualChallengeRequest,
) (ManualChallengeResult, error) {
	if err := service.requireCapability(CapabilityManualChallenge); err != nil {
		return ManualChallengeResult{}, err
	}
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return ManualChallengeResult{}, err
	}
	challenge, err := requireChallengeConnection(connection, service.engine)
	if err != nil {
		return ManualChallengeResult{}, err
	}
	key := newPersistentSessionKey(state.Scope, request.ProfileName, request.SessionName)
	pageID, err := service.targetPageID(ctx, connection, key, &state, request.PageID)
	if err != nil {
		return ManualChallengeResult{}, err
	}
	request.PageID = pageID
	result, err := challenge.DetectManualChallenge(ctx, request)
	if err != nil {
		return ManualChallengeResult{}, err
	}
	service.touchRequestPage(state, request.ProfileName, request.SessionName, request.PageID)
	if err := service.persistLifecycle(state.Scope); err != nil {
		return ManualChallengeResult{}, err
	}
	return result, nil
}

// Download captures a download from the active or selected persistent page.
func (service *PersistentService) Download(ctx context.Context, request DownloadRequest) (CapturedDownload, error) {
	if err := service.requireCapability(CapabilityDownload); err != nil {
		return CapturedDownload{}, err
	}
	if err := service.allow(ctx, ActionDownload, request.Host); err != nil {
		return CapturedDownload{}, err
	}
	state, connection, err := service.connectFromState(ctx)
	if err != nil {
		return CapturedDownload{}, err
	}
	downloader, err := requireDownloadConnection(connection, service.engine)
	if err != nil {
		return CapturedDownload{}, err
	}
	request.PageID = selectedPageID(request.PageID, state.ActivePageID)
	captured, err := downloader.Download(ctx, request)
	if err != nil {
		return CapturedDownload{}, err
	}
	service.touchRequestPage(state, request.ProfileName, request.SessionName, request.PageID)
	if persistErr := service.persistLifecycle(state.Scope); persistErr != nil {
		return CapturedDownload{}, persistErr
	}
	if captured.Path == request.Path {
		return captured, nil
	}
	data, err := downloadBytes(captured.Bytes)
	if err != nil {
		return CapturedDownload{}, err
	}
	if err := writeBrowserFile(request.Path, data, "download"); err != nil {
		return CapturedDownload{}, err
	}
	return CapturedDownload{Path: request.Path, Bytes: int64(len(data)), ContentType: captured.ContentType}, nil
}
