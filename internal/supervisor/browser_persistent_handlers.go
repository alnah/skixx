package supervisor

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/alnah/skixx/internal/browser"
)

func (server *Server) handleBrowserStart(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserStartParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	var status browser.BrowserStatus
	err = server.useBrowserProfile(metadata, params.Profile, true, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			status, runErr = service.Start(ctx, browser.StartRequest{
				Scope: params.Scope, Profile: params.Profile, Show: params.Show, Engine: engine,
			})
			return runErr
		})
	if err != nil {
		return nil, err
	}
	server.metrics.sessionsStarted.Add(1)
	return marshalResult(newBrowserStatusResult(status))
}

func (server *Server) handleBrowserStop(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserStopParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	var status browser.BrowserStatus
	err = server.useBrowserProfile(metadata, params.Profile, false, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			status, runErr = service.Stop(ctx, browser.StopRequest{
				Scope: params.Scope, Profile: params.Profile, Engine: engine,
			})
			return runErr
		})
	if err != nil {
		return nil, err
	}
	server.metrics.sessionsStopped.Add(1)
	return marshalResult(newBrowserStatusResult(status))
}

func (server *Server) handleBrowserStatus(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserStatusParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	var status browser.BrowserStatus
	err = server.useBrowserProfile(metadata, params.Profile, false, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			status, runErr = service.Status(ctx, browser.StatusRequest{
				Scope: params.Scope, Profile: params.Profile, Engine: engine,
			})
			return runErr
		})
	if err != nil {
		return nil, err
	}
	return marshalResult(newBrowserStatusResult(status))
}

func (server *Server) handleBrowserConnect(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserConnectParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.HostPort) == "" {
		return nil, fmt.Errorf("%w: host_port is required", errInvalidParams)
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	var status browser.BrowserStatus
	err = server.useBrowserProfile(metadata, "", true, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			status, runErr = service.Connect(ctx, browser.ConnectRequest{
				Scope:    params.Scope,
				HostPort: params.HostPort,
				Engine:   engine,
			})
			return runErr
		})
	if err != nil {
		return nil, err
	}
	return marshalResult(newBrowserStatusResult(status))
}

func (server *Server) handleBrowserOpen(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserOpenParams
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
	var page browser.PageInfo
	err = server.useBrowserProfile(metadata, params.ProfileName, true, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			page, runErr = service.OpenPage(ctx, browser.OpenPageRequest{
				ProfileName: params.ProfileName,
				SessionName: params.SessionName,
				URL:         params.URL,
				Headers:     params.Headers,
				UserAgent:   params.UserAgent,
				Engine:      engine,
			})
			return runErr
		})
	if err != nil {
		return nil, err
	}
	server.metrics.pagesOpened.Add(1)
	return marshalResult(newBrowserPageResult(page))
}

func (server *Server) handleBrowserPages(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserSessionParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	var pages []browser.PageInfo
	err = server.useBrowserProfile(metadata, params.ProfileName, true, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			pages, runErr = service.ListPages(ctx, browser.SessionRequest{
				ProfileName: params.ProfileName,
				SessionName: params.SessionName,
				Engine:      engine,
			})
			return runErr
		})
	if err != nil {
		return nil, err
	}
	result := make([]BrowserPageResult, 0, len(pages))
	for _, page := range pages {
		result = append(result, newBrowserPageResult(page))
	}
	return marshalResult(result)
}

func (server *Server) handleBrowserSwitch(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserSelectionParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	var page browser.PageInfo
	err = server.useBrowserProfile(metadata, params.ProfileName, true, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			page, runErr = service.SwitchPage(ctx, browser.PageSelection{
				ProfileName: params.ProfileName,
				SessionName: params.SessionName,
				PageID:      params.PageID,
				Engine:      engine,
			})
			return runErr
		})
	if err != nil {
		return nil, err
	}
	return marshalResult(newBrowserPageResult(page))
}

func (server *Server) handleBrowserClosePage(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserSelectionParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	err = server.useBrowserProfile(metadata, params.ProfileName, true, engine,
		func(service *browser.PersistentService) error {
			return service.ClosePage(ctx, browser.PageSelection{
				ProfileName: params.ProfileName,
				SessionName: params.SessionName,
				PageID:      params.PageID,
				Engine:      engine,
			})
		})
	if err != nil {
		return nil, err
	}
	server.metrics.pagesClosed.Add(1)
	return marshalResult(struct{}{})
}

func (server *Server) handleBrowserClick(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserInteractionParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.Selector) == "" && strings.TrimSpace(params.A11yID) == "" {
		return nil, fmt.Errorf("%w: selector or a11y_id is required", errInvalidParams)
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	err = server.useBrowserProfile(metadata, params.ProfileName, true, engine,
		func(service *browser.PersistentService) error {
			return service.Click(ctx, browser.InteractionRequest{
				ProfileName: params.ProfileName,
				SessionName: params.SessionName,
				PageID:      params.PageID,
				Selector:    params.Selector,
				A11yID:      params.A11yID,
				Host:        params.Host,
				Engine:      engine,
			})
		})
	if err != nil {
		return nil, err
	}
	return marshalResult(struct{}{})
}

func (server *Server) handleBrowserInput(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserInputParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.Selector) == "" && strings.TrimSpace(params.A11yID) == "" {
		return nil, fmt.Errorf("%w: selector or a11y_id is required", errInvalidParams)
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	err = server.useBrowserProfile(metadata, params.ProfileName, true, engine,
		func(service *browser.PersistentService) error {
			return service.Input(ctx, browser.InputRequest{
				ProfileName: params.ProfileName,
				SessionName: params.SessionName,
				PageID:      params.PageID,
				Selector:    params.Selector,
				A11yID:      params.A11yID,
				Text:        params.Text,
				Host:        params.Host,
				Engine:      engine,
			})
		})
	if err != nil {
		return nil, err
	}
	return marshalResult(struct{}{})
}

func (server *Server) handleBrowserWait(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserWaitParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.Selector) == "" {
		return nil, fmt.Errorf("%w: selector is required", errInvalidParams)
	}
	state := browser.WaitState(params.State)
	if state != browser.WaitAttached && state != browser.WaitVisible {
		return nil, fmt.Errorf("%w: invalid wait state", errInvalidParams)
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	err = server.useBrowserProfile(metadata, params.ProfileName, true, engine,
		func(service *browser.PersistentService) error {
			return service.Wait(ctx, browser.WaitRequest{
				ProfileName: params.ProfileName,
				SessionName: params.SessionName,
				PageID:      params.PageID,
				Selector:    params.Selector,
				State:       state,
				Engine:      engine,
			})
		})
	if err != nil {
		return nil, err
	}
	return marshalResult(struct{}{})
}

func (server *Server) handleBrowserAccessibility(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserAccessibilityParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	var tree browser.AccessibilityTree
	err = server.useBrowserProfile(metadata, params.ProfileName, true, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			tree, runErr = service.AccessibilityTree(ctx, browser.AccessibilityRequest{
				ProfileName: params.ProfileName,
				SessionName: params.SessionName,
				PageID:      params.PageID,
				MaxDepth:    params.MaxDepth,
				Engine:      engine,
			})
			return runErr
		})
	if err != nil {
		return nil, err
	}
	return marshalResult(newBrowserAccessibilityResult(tree))
}

func (server *Server) handleBrowserChallenge(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserChallengeParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	var challenge browser.ManualChallengeResult
	err = server.useBrowserProfile(metadata, params.ProfileName, true, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			challenge, runErr = service.DetectManualChallenge(ctx, browser.ManualChallengeRequest{
				ProfileName: params.ProfileName,
				SessionName: params.SessionName,
				PageID:      params.PageID,
				Engine:      engine,
			})
			return runErr
		})
	if err != nil {
		return nil, err
	}
	return marshalResult(newBrowserChallengeResult(challenge))
}

func (server *Server) handleBrowserDownload(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserDownloadParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	if strings.TrimSpace(params.Selector) == "" {
		return nil, fmt.Errorf("%w: selector is required", errInvalidParams)
	}
	displayPath := params.Path
	absolutePath, err := resolveClientPath(metadata.CWD, params.Path)
	if err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	var captured browser.CapturedDownload
	err = server.useBrowserProfile(metadata, params.ProfileName, true, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			captured, runErr = service.Download(ctx, browser.DownloadRequest{
				ProfileName: params.ProfileName,
				SessionName: params.SessionName,
				PageID:      params.PageID,
				Selector:    params.Selector,
				Path:        absolutePath,
				Host:        params.Host,
				Engine:      engine,
			})
			return runErr
		})
	if err != nil {
		return nil, err
	}
	bytes, err := capturedByteCount(captured.Bytes)
	if err != nil {
		return nil, err
	}
	return marshalResult(BrowserDownloadResult{
		Path:        displayPath,
		Bytes:       bytes,
		ContentType: captured.ContentType,
	})
}

func (server *Server) handleBrowserPrune(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserMaintenanceParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	engineFilter := browser.Engine("")
	if strings.TrimSpace(params.Engine) != "" {
		engineFilter = engine
	}
	var report browser.ReapReport
	if server.browserIsolation == browser.IsolationContainer {
		report, err = server.reapContainerProfile(ctx, metadata, params.Profile, engine, browser.ReapOptions{
			DryRun:  params.DryRun,
			Profile: params.Profile,
			Engine:  engineFilter,
		})
	} else {
		err = server.useBrowserProfile(metadata, params.Profile, false, engine,
			func(service *browser.PersistentService) error {
				var runErr error
				report, runErr = service.Prune(ctx, browser.MaintenanceOptions{
					Profile: params.Profile, DryRun: params.DryRun, Engine: engine,
				})
				return runErr
			})
	}
	if err != nil {
		return nil, err
	}
	server.metrics.recordReap(params.DryRun)
	server.logReapReport("manual", report, nil)
	return marshalResult(newBrowserMaintenanceResult(report))
}

func (server *Server) handleBrowserReap(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserMaintenanceParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	if !params.All {
		return nil, fmt.Errorf(
			"%w: browser.reap requires all=true; use browser.prune for non-killing maintenance",
			errInvalidParams,
		)
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	engineFilter := browser.Engine("")
	if strings.TrimSpace(params.Engine) != "" {
		engineFilter = engine
	}
	var report browser.ReapReport
	if server.browserIsolation == browser.IsolationContainer {
		report, err = server.reapContainerProfile(ctx, metadata, params.Profile, engine, browser.ReapOptions{
			All:     params.All,
			DryRun:  params.DryRun,
			Profile: params.Profile,
			Engine:  engineFilter,
		})
	} else {
		err = server.useBrowserProfile(metadata, params.Profile, false, engine,
			func(service *browser.PersistentService) error {
				var runErr error
				report, runErr = service.ReapAll(ctx, browser.ReapOptions{
					All:    params.All,
					DryRun: params.DryRun,
					Engine: engine,
				})
				return runErr
			})
	}
	if err != nil {
		return nil, err
	}
	server.metrics.recordReap(params.DryRun)
	server.logReapReport("manual", report, nil)
	return marshalResult(newBrowserMaintenanceResult(report))
}
