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
	client, err := cdp.Dial(ctx, cdp.DialOptions{URL: debugURL, CallTimeout: moliCallTimeout})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("connect Moli CDP: %w: %w", ErrEngineUnavailable, err)
	}
	connection := &moliConnection{
		client:        client,
		requestPolicy: connector.RequestPolicy,
		egressPolicy:  connector.EgressPolicy,
		blocked:       connector.Blocked,
		pages:         make(map[string]*moliPage),
		sessions:      make(map[string]*moliSession),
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
	client        *cdp.Client
	requestPolicy RequestPolicy
	egressPolicy  *egress.Policy
	blocked       ResourceSet

	mu        sync.Mutex
	hydrateMu sync.Mutex
	pages     map[string]*moliPage
	sessions  map[string]*moliSession

	downloadMu           sync.Mutex
	downloadHostDir      string
	downloadContainerDir string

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

// Ping verifies the Moli browser CDP connection.
func (connection *moliConnection) Ping(ctx context.Context) error {
	if connection == nil || connection.client == nil {
		return errors.New("moli browser connection unavailable")
	}
	if err := connection.client.Call(ctx, "", "Browser.getVersion", map[string]any{}, nil); err != nil {
		return fmt.Errorf("ping Moli browser: %w", err)
	}
	return nil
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
		_ = connection.client.Call(closeCtx, "", "Browser.close", map[string]any{}, nil)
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
		if event.Method == "Fetch.requestPaused" {
			connection.handleFetchPaused(event)
		}
	}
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
		_ = connection.client.Call(ctx, event.SessionID, "Fetch.failRequest", map[string]any{
			"requestId": params.RequestID, "errorReason": "BlockedByClient",
		}, nil)
		return
	}
	_ = connection.client.Call(ctx, event.SessionID, "Fetch.continueRequest", map[string]any{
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
	err := connection.client.Call(ctx, "", "Target.createTarget", map[string]any{}, &created)
	if err != nil {
		return moliPage{}, fmt.Errorf("create Moli target: %w", err)
	}
	if strings.TrimSpace(created.TargetID) == "" {
		return moliPage{}, errors.New("create Moli target: missing targetId")
	}
	return connection.attachMoliTarget(ctx, created.TargetID)
}

func (connection *moliConnection) attachMoliTarget(ctx context.Context, targetID string) (moliPage, error) {
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	err := connection.client.Call(ctx, "", "Target.attachToTarget", map[string]any{
		"targetId": targetID, "flatten": true,
	}, &attached)
	if err != nil {
		return moliPage{}, fmt.Errorf("attach Moli target %q: %w", targetID, err)
	}
	if strings.TrimSpace(attached.SessionID) == "" {
		return moliPage{}, fmt.Errorf("attach Moli target %q: missing sessionId", targetID)
	}
	return moliPage{targetID: targetID, sessionID: attached.SessionID}, nil
}

func (connection *moliConnection) configureMoliPage(
	ctx context.Context,
	page moliPage,
	headers map[string]string,
	userAgent string,
) error {
	if len(headers) > 0 {
		if err := connection.client.Call(ctx, page.sessionID, "Network.setExtraHTTPHeaders", map[string]any{
			"headers": headers,
		}, nil); err != nil {
			return fmt.Errorf("set Moli headers: %w", err)
		}
	}
	if strings.TrimSpace(userAgent) != "" {
		if err := connection.client.Call(ctx, page.sessionID, "Network.setUserAgentOverride", map[string]any{
			"userAgent": userAgent,
		}, nil); err != nil {
			return fmt.Errorf("set Moli user agent: %w", err)
		}
	}
	if patterns := blockedURLPatterns(connection.blocked); len(patterns) > 0 {
		_ = connection.client.Call(ctx, page.sessionID, "Network.enable", map[string]any{}, nil)
		if err := connection.client.Call(ctx, page.sessionID, "Network.setBlockedURLs", map[string]any{
			"urls": patterns,
		}, nil); err != nil {
			return fmt.Errorf("set Moli blocked URLs: %w", err)
		}
	}
	if connection.requestPolicy.Mode != ModeReadOnly {
		return nil
	}
	if err := connection.client.Call(ctx, "", "Browser.setDownloadBehavior", map[string]any{
		"behavior": "deny",
	}, nil); err != nil {
		return fmt.Errorf("deny Moli downloads: %w", err)
	}
	if err := connection.client.Call(
		ctx,
		page.sessionID,
		"Page.addScriptToEvaluateOnNewDocument",
		map[string]any{"source": readOnlyWebSocketBlockScript},
		nil,
	); err != nil {
		return fmt.Errorf("block Moli websockets: %w", err)
	}
	if err := connection.client.Call(ctx, page.sessionID, "Fetch.enable", map[string]any{
		"patterns": []map[string]string{{"urlPattern": "*"}},
	}, nil); err != nil {
		return fmt.Errorf("enable Moli fetch policy: %w", err)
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
	if err := connection.client.Call(ctx, page.sessionID, "Page.navigate", map[string]any{
		"url": rawURL,
	}, &result); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("navigate Moli page %s: %w", rawURL, err)
	}
	if strings.TrimSpace(result.ErrorText) != "" {
		return fmt.Errorf("navigate Moli page %s: %s", rawURL, result.ErrorText)
	}
	return nil
}

func (connection *moliConnection) waitForMoliLoad(ctx context.Context, page moliPage) error {
	const loadExpression = `new Promise(resolve => {
		if (document.readyState === "complete") { resolve(true); return; }
		window.addEventListener("load", () => resolve(true), { once: true });
	})`
	_, err := connection.evalValue(ctx, page.sessionID, loadExpression)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return nil //nolint:nilerr // Navigation succeeded; best-effort wait for engines that lack execution.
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
	err := connection.client.Call(ctx, sessionID, "Runtime.evaluate", map[string]any{
		"expression": expression, "returnByValue": true, "awaitPromise": true,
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
		return "", fmt.Errorf("read Moli rendered html: %w", err)
	}
	return html, nil
}

func (connection *moliConnection) pageStatus(ctx context.Context, sessionID string) int {
	status, err := connection.evalInt(ctx, sessionID, navigationStatusScript)
	if err != nil {
		return 0
	}
	return status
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
