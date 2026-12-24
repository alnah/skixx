package browser

import (
	"context"
	"fmt"
	"time"

	"github.com/alnah/skixx/internal/egress"
)

func (connection *moliConnection) storeMoliPage(page moliPage) {
	connection.mu.Lock()
	defer connection.mu.Unlock()
	stored := page
	connection.pages[page.targetID] = &stored
}

func (connection *moliConnection) cachedMoliPage(targetID string) (moliPage, bool) {
	connection.mu.Lock()
	defer connection.mu.Unlock()
	page, found := connection.pages[targetID]
	if !found || page == nil {
		return moliPage{}, false
	}
	return *page, true
}

func (connection *moliConnection) ensureSession(
	ctx context.Context,
	request SessionRequest,
	activePageID string,
) error {
	key := sessionKey(request.ProfileName, request.SessionName)
	connection.mu.Lock()
	_, exists := connection.sessions[key]
	connection.mu.Unlock()
	if exists {
		return nil
	}
	connection.hydrateMu.Lock()
	defer connection.hydrateMu.Unlock()
	connection.mu.Lock()
	_, exists = connection.sessions[key]
	connection.mu.Unlock()
	if exists {
		return nil
	}
	targets, err := connection.listMoliTargets(ctx)
	if err != nil {
		return err
	}
	session := &moliSession{active: -1}
	seen := make(map[string]bool)
	for _, target := range targets {
		if !navigablePageURL(target.URL) || seen[target.TargetID] {
			continue
		}
		seen[target.TargetID] = true
		page, found := connection.cachedMoliPage(target.TargetID)
		if !found {
			attached, attachErr := connection.attachMoliTarget(ctx, target.TargetID)
			if attachErr != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					return ctxErr
				}
				continue
			}
			attached.url = target.URL
			attached.title = target.Title
			attached.status = connection.pageStatus(ctx, attached.sessionID)
			connection.storeMoliPage(attached)
			page = attached
		}
		if page.url == "" {
			page.url = target.URL
		}
		if page.title == "" {
			page.title = target.Title
		}
		session.pages = append(session.pages, page.targetID)
		if page.targetID == activePageID {
			session.active = len(session.pages) - 1
		}
	}
	if session.active == -1 && len(session.pages) > 0 {
		session.active = 0
	}
	connection.mu.Lock()
	connection.sessions[key] = session
	connection.mu.Unlock()
	return nil
}

func (connection *moliConnection) listMoliTargets(ctx context.Context) ([]struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	URL      string `json:"url"`
	Title    string `json:"title"`
}, error) {
	var response struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			URL      string `json:"url"`
			Title    string `json:"title"`
		} `json:"targetInfos"`
	}
	if err := connection.client.Call(ctx, "", "Target.getTargets", map[string]any{}, &response); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("list Moli targets: %w", err)
	}
	targets := make([]struct {
		TargetID string `json:"targetId"`
		Type     string `json:"type"`
		URL      string `json:"url"`
		Title    string `json:"title"`
	}, 0, len(response.TargetInfos))
	for _, target := range response.TargetInfos {
		if target.Type != "" && target.Type != "page" && target.Type != "tab" {
			continue
		}
		targets = append(targets, target)
	}
	return targets, nil
}

func (connection *moliConnection) selectedMoliPage(
	ctx context.Context,
	profileName string,
	sessionName string,
	pageID string,
) (moliPage, int, error) {
	request := SessionRequest{ProfileName: profileName, SessionName: sessionName}
	if err := connection.ensureSession(ctx, request, pageID); err != nil {
		return moliPage{}, -1, err
	}
	key := sessionKey(profileName, sessionName)
	connection.mu.Lock()
	defer connection.mu.Unlock()
	session := connection.sessions[key]
	if session == nil {
		return moliPage{}, -1, fmt.Errorf("no active page in session: %w", ErrPageNotFound)
	}
	index := session.active
	if pageID != "" {
		index = -1
		for candidate, targetID := range session.pages {
			if targetID == pageID {
				index = candidate
				break
			}
		}
		if index == -1 {
			return moliPage{}, -1, pageNotFoundError(pageID, activeMoliPageID(session))
		}
	}
	if index < 0 || index >= len(session.pages) {
		return moliPage{}, -1, fmt.Errorf("no active page in session: %w", ErrPageNotFound)
	}
	page, found := connection.pages[session.pages[index]]
	if !found || page == nil {
		return moliPage{}, -1, fmt.Errorf("page %q not found: %w", session.pages[index], ErrPageNotFound)
	}
	return *page, index, nil
}

func activeMoliPageID(session *moliSession) string {
	if session == nil || session.active < 0 || session.active >= len(session.pages) {
		return ""
	}
	return session.pages[session.active]
}

func (connection *moliConnection) OpenPage(
	ctx context.Context,
	request OpenPageRequest,
) (PageInfo, error) {
	page, err := connection.newMoliPage(ctx)
	if err != nil {
		return PageInfo{}, err
	}
	if configErr := connection.configureMoliPage(ctx, page, request.Headers, request.UserAgent); configErr != nil {
		_ = connection.closeMoliTarget(context.Background(), page.targetID)
		return PageInfo{}, configErr
	}
	if navigateErr := connection.navigateMoliPage(ctx, page, request.URL); navigateErr != nil {
		_ = connection.closeMoliTarget(context.Background(), page.targetID)
		return PageInfo{}, navigateErr
	}
	if loadErr := connection.waitForMoliLoad(ctx, page); loadErr != nil {
		_ = connection.closeMoliTarget(context.Background(), page.targetID)
		return PageInfo{}, loadErr
	}
	if html, htmlErr := connection.pageHTML(ctx, page.sessionID); htmlErr == nil {
		if isBlockedDestinationBody([]byte(html)) {
			_ = connection.closeMoliTarget(context.Background(), page.targetID)
			return PageInfo{}, fmt.Errorf(
				"open page %s: %w: rendered page reports a blocked destination",
				request.URL,
				egress.ErrBlockedDestination,
			)
		}
	} else if ctxErr := ctx.Err(); ctxErr != nil {
		_ = connection.closeMoliTarget(context.Background(), page.targetID)
		return PageInfo{}, ctxErr
	}
	page.url = request.URL
	info := connection.readPageInfo(ctx, &page, request.ProfileName, request.SessionName, true)
	connection.storeMoliPage(page)
	key := sessionKey(request.ProfileName, request.SessionName)
	connection.mu.Lock()
	session := connection.sessions[key]
	if session == nil {
		session = &moliSession{active: -1}
		connection.sessions[key] = session
	}
	session.pages = append(session.pages, page.targetID)
	session.active = len(session.pages) - 1
	connection.mu.Unlock()
	return info, nil
}

func (connection *moliConnection) ListPages(
	ctx context.Context,
	request SessionRequest,
) ([]PageInfo, error) {
	if err := connection.ensureSession(ctx, request, ""); err != nil {
		return nil, err
	}
	key := sessionKey(request.ProfileName, request.SessionName)
	connection.mu.Lock()
	session := connection.sessions[key]
	if session == nil {
		connection.mu.Unlock()
		return []PageInfo{}, nil
	}
	pages := make([]PageInfo, 0, len(session.pages))
	for index, targetID := range session.pages {
		page, found := connection.pages[targetID]
		if !found || page == nil {
			continue
		}
		pages = append(pages, PageInfo{
			ID:          page.targetID,
			URL:         page.url,
			Title:       page.title,
			Status:      page.status,
			Active:      index == session.active,
			ProfileName: request.ProfileName,
			SessionName: request.SessionName,
		})
	}
	connection.mu.Unlock()
	return pages, nil
}

func (connection *moliConnection) SwitchPage(
	ctx context.Context,
	request PageSelection,
) (PageInfo, error) {
	page, _, err := connection.selectedMoliPage(ctx, request.ProfileName, request.SessionName, request.PageID)
	if err != nil {
		return PageInfo{}, err
	}
	if err := connection.client.Call(ctx, "", "Target.activateTarget", map[string]any{
		"targetId": page.targetID,
	}, nil); err != nil {
		return PageInfo{}, fmt.Errorf("activate Moli page: %w", err)
	}
	key := sessionKey(request.ProfileName, request.SessionName)
	connection.mu.Lock()
	session := connection.sessions[key]
	for index, targetID := range session.pages {
		if targetID == page.targetID {
			session.active = index
			break
		}
	}
	connection.mu.Unlock()
	return PageInfo{
		ID:          page.targetID,
		URL:         page.url,
		Title:       page.title,
		Status:      page.status,
		Active:      true,
		ProfileName: request.ProfileName,
		SessionName: request.SessionName,
	}, nil
}

func (connection *moliConnection) ClosePage(ctx context.Context, request PageSelection) error {
	page, index, err := connection.selectedMoliPage(ctx, request.ProfileName, request.SessionName, request.PageID)
	if err != nil {
		return err
	}
	if err := connection.closeMoliTarget(ctx, page.targetID); err != nil {
		return err
	}
	key := sessionKey(request.ProfileName, request.SessionName)
	connection.mu.Lock()
	delete(connection.pages, page.targetID)
	session := connection.sessions[key]
	if session != nil {
		remaining := make([]string, 0, len(session.pages)-1)
		for candidate, targetID := range session.pages {
			if candidate != index {
				remaining = append(remaining, targetID)
			}
		}
		session.pages = remaining
		switch {
		case len(session.pages) == 0:
			session.active = -1
		case index >= len(session.pages):
			session.active = len(session.pages) - 1
		default:
			session.active = index
		}
	}
	connection.mu.Unlock()
	return nil
}

func (connection *moliConnection) closeMoliTarget(ctx context.Context, targetID string) error {
	if targetID == "" {
		return nil
	}
	if err := connection.client.Call(ctx, "", "Target.closeTarget", map[string]any{
		"targetId": targetID,
	}, nil); err != nil {
		return fmt.Errorf("close Moli target %q: %w", targetID, err)
	}
	return nil
}

func (connection *moliConnection) RehydratePageContexts(context.Context) error {
	connection.mu.Lock()
	connection.pages = make(map[string]*moliPage)
	connection.sessions = make(map[string]*moliSession)
	connection.mu.Unlock()
	return nil
}

func (connection *moliConnection) OpenStatelessPage(
	ctx context.Context,
	request PageRequest,
) (LoadedPage, error) {
	started := time.Now()
	page, err := connection.newMoliPage(ctx)
	if err != nil {
		return LoadedPage{}, err
	}
	defer func() { _ = connection.closeMoliTarget(context.Background(), page.targetID) }()
	if configErr := connection.configureMoliPage(ctx, page, request.Headers, request.UserAgent); configErr != nil {
		return LoadedPage{}, configErr
	}
	navigationStarted := time.Now()
	if navigateErr := connection.navigateMoliPage(ctx, page, request.URL); navigateErr != nil {
		return LoadedPage{}, navigateErr
	}
	timings := RenderTimings{Navigation: time.Since(navigationStarted)}
	waitStarted := time.Now()
	if loadErr := connection.waitForMoliLoad(ctx, page); loadErr != nil {
		return LoadedPage{}, loadErr
	}
	timings.Wait = time.Since(waitStarted)
	bodyStarted := time.Now()
	html, err := connection.pageHTML(ctx, page.sessionID)
	if err != nil {
		return LoadedPage{}, err
	}
	timings.Body = time.Since(bodyStarted)
	status := connection.pageStatus(ctx, page.sessionID)
	timings.Total = time.Since(started)
	return LoadedPage{
		URL:     request.URL,
		HTML:    html,
		Status:  status,
		Timings: timings,
	}, nil
}

func (connection *moliConnection) withStatelessMoliPage(
	ctx context.Context,
	request PageRequest,
	action func(moliPage) error,
) error {
	page, err := connection.newMoliPage(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = connection.closeMoliTarget(context.Background(), page.targetID) }()
	if err := connection.configureMoliPage(ctx, page, request.Headers, request.UserAgent); err != nil {
		return err
	}
	if err := connection.navigateMoliPage(ctx, page, request.URL); err != nil {
		return err
	}
	if err := connection.waitForMoliLoad(ctx, page); err != nil {
		return err
	}
	return action(page)
}
