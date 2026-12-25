package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/alnah/skixx/internal/browser/cdp"
	"github.com/alnah/skixx/internal/egress"
)

const (
	moliCallTimeout      = 30 * time.Second
	moliFetchCallTimeout = 5 * time.Second
	moliWaitPollInterval = 50 * time.Millisecond
)

// moliPersistentConnector connects a persistent Moli browser over shared CDP.
type moliPersistentConnector struct {
	RequestPolicy RequestPolicy
	EgressPolicy  *egress.Policy
	Blocked       ResourceSet
}

// ConnectBrowser opens one Moli browser CDP connection.
func (connector moliPersistentConnector) ConnectBrowser(
	ctx context.Context,
	debugURL string,
) (BrowserConnection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return connectSharedCDP(
		ctx,
		debugURL,
		EngineMoli,
		connector.RequestPolicy,
		connector.EgressPolicy,
		connector.Blocked,
		false,
	)
}

// connectSharedCDP opens the shared CDP connection used by Moli and Chrome.
func connectSharedCDP(
	ctx context.Context,
	debugURL string,
	engine Engine,
	requestPolicy RequestPolicy,
	egressPolicy *egress.Policy,
	blocked ResourceSet,
	browserWideFetch bool,
) (*moliConnection, error) {
	client, err := cdp.Dial(ctx, cdp.DialOptions{URL: debugURL, CallTimeout: moliCallTimeout})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		connectErr := fmt.Errorf("connect %s CDP: %w: %w", engineLabel(engine), ErrEngineUnavailable, err)
		if engine == EngineChrome {
			connectErr = chromeConnectionError(connectErr, "")
		}
		return nil, connectErr
	}
	connection := &moliConnection{
		engine:           engine,
		client:           client,
		requestPolicy:    requestPolicy,
		egressPolicy:     egressPolicy,
		blocked:          blocked,
		browserWideFetch: browserWideFetch,
		pages:            make(map[string]*moliPage),
		sessions:         make(map[string]*moliSession),
		documentStatus:   make(map[string]int),
	}
	connection.wg.Add(1)
	go connection.eventLoop()
	return connection, nil
}

type moliPage struct {
	targetID  string
	sessionID string
	url       string
	title     string
	status    int
}

type moliSession struct {
	pages  []string
	active int
}

// moliConnection implements the shared capability interfaces over CDP.
type moliConnection struct {
	engine        Engine
	client        *cdp.Client
	requestPolicy RequestPolicy
	egressPolicy  *egress.Policy
	blocked       ResourceSet

	mu             sync.Mutex
	hydrateMu      sync.Mutex
	pages          map[string]*moliPage
	sessions       map[string]*moliSession
	documentStatus map[string]int
	diagnostics    *processOutputTail

	downloadMu           sync.Mutex
	downloadHostDir      string
	downloadContainerDir string
	browserWideFetch     bool
	fetchOnce            sync.Once
	fetchErr             error

	closeOnce      sync.Once
	closeErr       error
	disconnectOnce sync.Once
	disconnectErr  error
	wg             sync.WaitGroup
}

var _ BrowserConnection = (*moliConnection)(nil)
var _ StatelessConnection = (*moliConnection)(nil)
var _ pageConnection = (*moliConnection)(nil)
var _ interactionConnection = (*moliConnection)(nil)
var _ accessibilityConnection = (*moliConnection)(nil)
var _ downloadConnection = (*moliConnection)(nil)
var _ metadataConnection = (*moliConnection)(nil)
var _ pdfConnection = (*moliConnection)(nil)
var _ currentCaptureConnection = (*moliConnection)(nil)
var _ challengeConnection = (*moliConnection)(nil)

// engineLabel returns the display name used in engine connection errors.
func engineLabel(engine Engine) string {
	switch engine {
	case EngineMoli:
		return "Moli"
	case EngineObscura:
		return "Obscura"
	case EngineChrome:
		return "Chrome"
	default:
		return string(engine)
	}
}

// call wraps CDP call errors with Chrome connection guidance.
func (connection *moliConnection) call(
	ctx context.Context,
	sessionID string,
	method string,
	params any,
	result any,
) error {
	err := connection.client.Call(ctx, sessionID, method, params, result)
	if err != nil && connection.engine == EngineChrome {
		return chromeConnectionError(err, connection.processDiagnosticsOutput())
	}
	return err
}

// setProcessDiagnostics retains launcher stderr for later Chrome operation
// failures on this connection.
func (connection *moliConnection) setProcessDiagnostics(tail *processOutputTail) {
	connection.mu.Lock()
	connection.diagnostics = tail
	connection.mu.Unlock()
}

func (connection *moliConnection) processDiagnosticsOutput() string {
	connection.mu.Lock()
	tail := connection.diagnostics
	connection.mu.Unlock()
	return tail.String()
}

// Ping verifies the browser CDP connection.
func (connection *moliConnection) Ping(ctx context.Context) error {
	if connection == nil || connection.client == nil {
		return errors.New("browser connection unavailable")
	}
	if err := connection.call(ctx, "", "Browser.getVersion", map[string]any{}, nil); err != nil {
		return fmt.Errorf("ping browser: %w", err)
	}
	return nil
}

// ValidateReady verifies browser-level CDP and a temporary page configured
// through the same network, page, and request-policy setup used before
// navigation. It catches renderer or sandbox failures that a browser-level Ping
// misses.
func (connection *moliConnection) ValidateReady(ctx context.Context) error {
	if err := connection.Ping(ctx); err != nil {
		return err
	}
	page, err := connection.newMoliPage(ctx)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), moliFetchCallTimeout)
		defer cancel()
		_ = connection.closeMoliTarget(closeCtx, page.targetID)
	}()
	return connection.configureMoliPage(ctx, page, nil, "")
}

// Close requests browser shutdown and disconnects the CDP transport.
func (connection *moliConnection) Close(ctx context.Context) error {
	if connection == nil {
		return nil
	}
	connection.closeOnce.Do(func() {
		closeCtx := ctx
		cancel := func() {}
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			closeCtx, cancel = context.WithTimeout(ctx, 2*time.Second)
		}
		_ = connection.call(closeCtx, "", "Browser.close", map[string]any{}, nil)
		cancel()
		connection.closeErr = connection.Disconnect(ctx)
	})
	return connection.closeErr
}

// Disconnect closes the shared CDP client and joins its adapter goroutine.
func (connection *moliConnection) Disconnect(context.Context) error {
	if connection == nil {
		return nil
	}
	connection.disconnectOnce.Do(func() {
		if connection.client != nil {
			connection.disconnectErr = connection.client.Close()
		}
		connection.wg.Wait()
	})
	return connection.disconnectErr
}

// SetDownloadDir configures host and container download directories.
func (connection *moliConnection) SetDownloadDir(hostDir string, containerDir string) {
	if connection == nil {
		return
	}
	connection.downloadMu.Lock()
	connection.downloadHostDir = hostDir
	connection.downloadContainerDir = containerDir
	connection.downloadMu.Unlock()
}

func (connection *moliConnection) eventLoop() {
	defer connection.wg.Done()
	for event := range connection.client.Events() {
		switch event.Method {
		case "Fetch.requestPaused":
			connection.wg.Add(1)
			go func(event cdp.Event) {
				defer connection.wg.Done()
				connection.handleFetchPaused(event)
			}(event)
		case "Network.responseReceived":
			connection.handleResponseReceived(event)
		}
	}
}

// handleResponseReceived records the main document HTTP status reported by the
// Network domain. Moli omits performance responseStatus, so this event keeps
// page status consistent with Chrome.
func (connection *moliConnection) handleResponseReceived(event cdp.Event) {
	if event.SessionID == "" {
		return
	}
	var params struct {
		Type     string `json:"type"`
		Response struct {
			Status int `json:"status"`
		} `json:"response"`
	}
	if err := json.Unmarshal(event.Params, &params); err != nil {
		return
	}
	if params.Type != "" && !strings.EqualFold(params.Type, "Document") {
		return
	}
	if params.Response.Status < 100 || params.Response.Status > 599 {
		return
	}
	connection.mu.Lock()
	if connection.documentStatus == nil {
		connection.documentStatus = make(map[string]int)
	}
	connection.documentStatus[event.SessionID] = params.Response.Status
	connection.mu.Unlock()
}

func (connection *moliConnection) clearDocumentStatus(sessionID string) {
	connection.mu.Lock()
	delete(connection.documentStatus, sessionID)
	connection.mu.Unlock()
}

func (connection *moliConnection) recordedDocumentStatus(sessionID string) int {
	connection.mu.Lock()
	defer connection.mu.Unlock()
	return connection.documentStatus[sessionID]
}

func (connection *moliConnection) handleFetchPaused(event cdp.Event) {
	var params struct {
		RequestID    string `json:"requestId"`
		ResourceType string `json:"resourceType"`
		Request      struct {
			URL    string `json:"url"`
			Method string `json:"method"`
		} `json:"request"`
	}
	if err := json.Unmarshal(event.Params, &params); err != nil || params.RequestID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), moliFetchCallTimeout)
	defer cancel()
	blocked := connection.requestPolicy.Mode == ModeReadOnly &&
		(blocksReadOnlyRequest(connection.requestPolicy, params.Request.Method, params.Request.URL) ||
			strings.EqualFold(params.ResourceType, "WebSocket"))
	if blocked {
		_ = connection.call(ctx, event.SessionID, "Fetch.failRequest", map[string]any{
			"requestId": params.RequestID, "errorReason": "BlockedByClient",
		}, nil)
		return
	}
	_ = connection.call(ctx, event.SessionID, "Fetch.continueRequest", map[string]any{
		"requestId": params.RequestID,
	}, nil)
}

func blocksReadOnlyRequest(policy RequestPolicy, method string, rawURL string) bool {
	decision := policy.AllowedMethod(method)
	if !decision.Allowed || decision.ApprovalRequired {
		return true
	}
	lowerURL := strings.ToLower(strings.TrimSpace(rawURL))
	return strings.HasPrefix(lowerURL, "ws://") || strings.HasPrefix(lowerURL, "wss://")
}

func (connection *moliConnection) newMoliPage(ctx context.Context) (moliPage, error) {
	var created struct {
		TargetID string `json:"targetId"`
	}
	err := connection.call(ctx, "", "Target.createTarget", map[string]any{
		"url": "about:blank",
	}, &created)
	if err != nil {
		return moliPage{}, fmt.Errorf("create page: %w", err)
	}
	if strings.TrimSpace(created.TargetID) == "" {
		return moliPage{}, errors.New("create page: missing targetId")
	}
	return connection.attachMoliTarget(ctx, created.TargetID)
}

func (connection *moliConnection) attachMoliTarget(ctx context.Context, targetID string) (moliPage, error) {
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	err := connection.call(ctx, "", "Target.attachToTarget", map[string]any{
		"targetId": targetID, "flatten": true,
	}, &attached)
	if err != nil {
		return moliPage{}, fmt.Errorf("attach target %q: %w", targetID, err)
	}
	if strings.TrimSpace(attached.SessionID) == "" {
		return moliPage{}, fmt.Errorf("attach target %q: missing sessionId", targetID)
	}
	return moliPage{targetID: targetID, sessionID: attached.SessionID}, nil
}

func (connection *moliConnection) configureMoliPage(
	ctx context.Context,
	page moliPage,
	headers map[string]string,
	userAgent string,
) error {
	if err := connection.configureNetworkDomain(ctx, page, headers, userAgent); err != nil {
		return err
	}
	if err := connection.call(ctx, page.sessionID, "Page.enable", map[string]any{}, nil); err != nil {
		return fmt.Errorf("enable page domain: %w", err)
	}
	if err := connection.configurePageReadOnly(ctx, page); err != nil {
		return err
	}
	if connection.requestPolicy.Mode != ModeReadOnly && connection.downloadContainerDir != "" {
		if err := connection.call(ctx, "", "Browser.setDownloadBehavior", map[string]any{
			"behavior": "allow", "downloadPath": connection.downloadContainerDir,
		}, nil); err != nil {
			return fmt.Errorf("enable browser downloads: %w", err)
		}
	}
	return nil
}

func (connection *moliConnection) configureNetworkDomain(
	ctx context.Context,
	page moliPage,
	headers map[string]string,
	userAgent string,
) error {
	patterns := blockedURLPatterns(connection.blocked)
	if err := connection.call(ctx, page.sessionID, "Network.enable", map[string]any{}, nil); err != nil {
		return fmt.Errorf("enable network domain: %w", err)
	}
	if len(headers) > 0 {
		if err := connection.call(ctx, page.sessionID, "Network.setExtraHTTPHeaders", map[string]any{
			"headers": headers,
		}, nil); err != nil {
			return fmt.Errorf("set headers: %w", err)
		}
	}
	if strings.TrimSpace(userAgent) != "" {
		if err := connection.call(ctx, page.sessionID, "Network.setUserAgentOverride", map[string]any{
			"userAgent": userAgent,
		}, nil); err != nil {
			return fmt.Errorf("set user agent: %w", err)
		}
	}
	if len(patterns) > 0 {
		if err := connection.call(ctx, page.sessionID, "Network.setBlockedURLs", map[string]any{
			"urls": patterns,
		}, nil); err != nil {
			return fmt.Errorf("set blocked URLs: %w", err)
		}
	}
	return nil
}

func (connection *moliConnection) configurePageReadOnly(ctx context.Context, page moliPage) error {
	if connection.requestPolicy.Mode != ModeReadOnly {
		return nil
	}
	if err := connection.call(ctx, "", "Browser.setDownloadBehavior", map[string]any{
		"behavior": "deny",
	}, nil); err != nil {
		return fmt.Errorf("deny downloads: %w", err)
	}
	if err := connection.call(
		ctx,
		page.sessionID,
		"Page.addScriptToEvaluateOnNewDocument",
		map[string]any{"source": readOnlyWebSocketBlockScript},
		nil,
	); err != nil {
		return fmt.Errorf("block websockets: %w", err)
	}
	params := map[string]any{"patterns": []map[string]string{{"urlPattern": "*"}}}
	if connection.browserWideFetch {
		connection.fetchOnce.Do(func() {
			connection.fetchErr = connection.call(ctx, "", "Fetch.enable", params, nil)
		})
		if connection.fetchErr != nil {
			return fmt.Errorf("enable fetch policy: %w", connection.fetchErr)
		}
		return nil
	}
	if err := connection.call(ctx, page.sessionID, "Fetch.enable", params, nil); err != nil {
		return fmt.Errorf("enable fetch policy: %w", err)
	}
	return nil
}

func (connection *moliConnection) navigateMoliPage(
	ctx context.Context,
	page moliPage,
	rawURL string,
) error {
	var result struct {
		ErrorText string `json:"errorText"`
	}
	connection.clearDocumentStatus(page.sessionID)
	if err := connection.call(ctx, page.sessionID, "Page.navigate", map[string]any{
		"url": rawURL,
	}, &result); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("navigate page %s: %w", rawURL, err)
	}
	if strings.TrimSpace(result.ErrorText) != "" {
		return fmt.Errorf("navigate page %s: %s", rawURL, result.ErrorText)
	}
	return nil
}

func (connection *moliConnection) waitForMoliLoad(ctx context.Context, page moliPage) error {
	const loadExpression = `new Promise(resolve => {
		if (document.readyState === "complete") { resolve(true); return; }
		window.addEventListener("load", () => resolve(true), { once: true });
	})`
	for attempt := range 10 {
		_, err := connection.evalValue(ctx, page.sessionID, loadExpression)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err == nil {
			return nil
		}
		if _, ok := errors.AsType[*cdp.ProtocolError](err); !ok {
			return nil
		}
		if attempt == 9 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Millisecond * 25):
		}
	}
	return nil
}

func (connection *moliConnection) evaluate(
	ctx context.Context,
	sessionID string,
	expression string,
) (json.RawMessage, error) {
	var response struct {
		Result struct {
			Type        string          `json:"type"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	err := connection.call(ctx, sessionID, "Runtime.evaluate", map[string]any{
		"expression": expression, "returnByValue": true, "awaitPromise": true, "userGesture": true,
	}, &response)
	if err != nil {
		return nil, err
	}
	if response.ExceptionDetails != nil {
		message := response.ExceptionDetails.Text
		if response.ExceptionDetails.Exception != nil && response.ExceptionDetails.Exception.Description != "" {
			message = response.ExceptionDetails.Exception.Description
		}
		if message == "" {
			message = "page script failed"
		}
		return nil, errors.New(message)
	}
	return response.Result.Value, nil
}

func (connection *moliConnection) evalValue(
	ctx context.Context,
	sessionID string,
	expression string,
) (json.RawMessage, error) {
	raw, err := connection.evaluate(ctx, sessionID, expression)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func (connection *moliConnection) evalString(
	ctx context.Context,
	sessionID string,
	expression string,
) (string, error) {
	raw, err := connection.evaluate(ctx, sessionID, expression)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return "", nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", err
	}
	return value, nil
}

func (connection *moliConnection) evalInt(
	ctx context.Context,
	sessionID string,
	expression string,
) (int, error) {
	raw, err := connection.evaluate(ctx, sessionID, expression)
	if err != nil {
		return 0, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return 0, nil
	}
	var number float64
	if err := json.Unmarshal(raw, &number); err != nil {
		return 0, err
	}
	return int(number), nil
}

func (connection *moliConnection) evalBool(
	ctx context.Context,
	sessionID string,
	expression string,
) (bool, error) {
	raw, err := connection.evaluate(ctx, sessionID, expression)
	if err != nil {
		return false, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return false, nil
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err == nil {
		return value, nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return false, err
	}
	return strings.EqualFold(text, "true"), nil
}

func (connection *moliConnection) pageHTML(ctx context.Context, sessionID string) (string, error) {
	html, err := connection.evalString(ctx, sessionID, `document.documentElement.outerHTML`)
	if err != nil {
		return "", fmt.Errorf("read rendered html: %w", err)
	}
	return html, nil
}

func (connection *moliConnection) pageStatus(ctx context.Context, sessionID string) int {
	status, err := connection.evalInt(ctx, sessionID, navigationStatusScript)
	if err == nil && status > 0 {
		return status
	}
	return connection.waitForDocumentStatus(ctx, sessionID)
}

// waitForDocumentStatus returns the Network.responseReceived document status,
// waiting briefly because the event and the load evaluation can race.
func (connection *moliConnection) waitForDocumentStatus(ctx context.Context, sessionID string) int {
	deadline := time.Now().Add(100 * time.Millisecond)
	for {
		if status := connection.recordedDocumentStatus(sessionID); status > 0 {
			return status
		}
		if time.Now().After(deadline) {
			return 0
		}
		select {
		case <-ctx.Done():
			return 0
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (connection *moliConnection) pageTitle(ctx context.Context, sessionID string) string {
	title, err := connection.evalString(ctx, sessionID, `document.title`)
	if err != nil {
		return ""
	}
	return title
}

func (connection *moliConnection) pageURL(ctx context.Context, page moliPage) string {
	rawURL, err := connection.evalString(ctx, page.sessionID, `location.href`)
	if err != nil || strings.TrimSpace(rawURL) == "" {
		return page.url
	}
	return rawURL
}

func (connection *moliConnection) readPageInfo(
	ctx context.Context,
	page *moliPage,
	profileName string,
	sessionName string,
	active bool,
) PageInfo {
	if rawURL := connection.pageURL(ctx, *page); rawURL != "" {
		page.url = rawURL
	}
	if title := connection.pageTitle(ctx, page.sessionID); title != "" {
		page.title = title
	}
	page.status = connection.pageStatus(ctx, page.sessionID)
	return PageInfo{
		ID:          page.targetID,
		URL:         page.url,
		Title:       page.title,
		Status:      page.status,
		Active:      active,
		ProfileName: profileName,
		SessionName: sessionName,
	}
}
