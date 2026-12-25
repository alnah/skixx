package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/alnah/skixx/internal/browser/cdp"
	"github.com/alnah/skixx/internal/egress"
)

const (
	obscuraCallTimeout      = 30 * time.Second
	obscuraFetchCallTimeout = 5 * time.Second
)

// obscuraWorkerConnector connects a stateless Obscura worker over shared CDP.
type obscuraWorkerConnector struct {
	RequestPolicy RequestPolicy
	EgressPolicy  *egress.Policy
	Blocked       ResourceSet
	AuthToken     string
}

// ConnectBrowser opens one Obscura CDP connection, optionally with bearer auth.
func (connector obscuraWorkerConnector) ConnectBrowser(
	ctx context.Context,
	debugURL string,
) (BrowserConnection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	header := http.Header{}
	if token := strings.TrimSpace(connector.AuthToken); token != "" {
		header.Set("Authorization", "Bearer "+token)
	}
	client, err := cdp.Dial(ctx, cdp.DialOptions{
		URL:         debugURL,
		Header:      header,
		CallTimeout: obscuraCallTimeout,
	})
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("connect Obscura CDP: %w: %w", ErrEngineUnavailable, err)
	}
	connection := &obscuraConnection{
		client:        client,
		requestPolicy: connector.RequestPolicy,
		egressPolicy:  connector.EgressPolicy,
		blocked:       connector.Blocked,
	}
	connection.wg.Add(1)
	go connection.eventLoop()
	return connection, nil
}

type obscuraPage struct {
	targetID  string
	sessionID string
}

// obscuraConnection implements the shared stateless CDP capability interfaces.
type obscuraConnection struct {
	client        *cdp.Client
	requestPolicy RequestPolicy
	egressPolicy  *egress.Policy
	blocked       ResourceSet

	closeOnce      sync.Once
	closeErr       error
	disconnectOnce sync.Once
	disconnectErr  error
	wg             sync.WaitGroup
}

var _ BrowserConnection = (*obscuraConnection)(nil)
var _ StatelessConnection = (*obscuraConnection)(nil)
var _ pdfConnection = (*obscuraConnection)(nil)

// Ping verifies the Obscura browser CDP connection.
func (connection *obscuraConnection) Ping(ctx context.Context) error {
	if connection == nil || connection.client == nil {
		return errors.New("obscura browser connection unavailable")
	}
	if err := connection.client.Call(ctx, "", "Browser.getVersion", map[string]any{}, nil); err != nil {
		return fmt.Errorf("ping Obscura browser: %w", err)
	}
	return nil
}

// Close requests browser shutdown and disconnects the CDP transport.
func (connection *obscuraConnection) Close(ctx context.Context) error {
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

// Disconnect closes the shared CDP client and joins its event goroutine.
func (connection *obscuraConnection) Disconnect(context.Context) error {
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

func (connection *obscuraConnection) eventLoop() {
	defer connection.wg.Done()
	for event := range connection.client.Events() {
		if event.Method == "Fetch.requestPaused" {
			connection.handleFetchPaused(event)
		}
	}
}

func (connection *obscuraConnection) handleFetchPaused(event cdp.Event) {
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
	ctx, cancel := context.WithTimeout(context.Background(), obscuraFetchCallTimeout)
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

func (connection *obscuraConnection) newObscuraPage(ctx context.Context) (obscuraPage, error) {
	var created struct {
		TargetID string `json:"targetId"`
	}
	err := connection.client.Call(ctx, "", "Target.createTarget", map[string]any{
		"url": "about:blank",
	}, &created)
	if err != nil {
		return obscuraPage{}, fmt.Errorf("create Obscura target: %w", err)
	}
	if strings.TrimSpace(created.TargetID) == "" {
		return obscuraPage{}, errors.New("create Obscura target: missing targetId")
	}
	return connection.attachObscuraTarget(ctx, created.TargetID)
}

func (connection *obscuraConnection) attachObscuraTarget(
	ctx context.Context,
	targetID string,
) (obscuraPage, error) {
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	err := connection.client.Call(ctx, "", "Target.attachToTarget", map[string]any{
		"targetId": targetID, "flatten": true,
	}, &attached)
	if err != nil {
		return obscuraPage{}, fmt.Errorf("attach Obscura target %q: %w", targetID, err)
	}
	if strings.TrimSpace(attached.SessionID) == "" {
		return obscuraPage{}, fmt.Errorf("attach Obscura target %q: missing sessionId", targetID)
	}
	return obscuraPage{targetID: targetID, sessionID: attached.SessionID}, nil
}

func (connection *obscuraConnection) configureObscuraPage(
	ctx context.Context,
	page obscuraPage,
	headers map[string]string,
	userAgent string,
) error {
	if len(headers) > 0 {
		if err := connection.client.Call(ctx, page.sessionID, "Network.setExtraHTTPHeaders", map[string]any{
			"headers": headers,
		}, nil); err != nil {
			return fmt.Errorf("set Obscura headers: %w", err)
		}
	}
	if strings.TrimSpace(userAgent) != "" {
		if err := connection.client.Call(ctx, page.sessionID, "Network.setUserAgentOverride", map[string]any{
			"userAgent": userAgent,
		}, nil); err != nil {
			return fmt.Errorf("set Obscura user agent: %w", err)
		}
	}
	if patterns := blockedURLPatterns(connection.blocked); len(patterns) > 0 {
		_ = connection.client.Call(ctx, page.sessionID, "Network.enable", map[string]any{}, nil)
		if err := connection.client.Call(ctx, page.sessionID, "Network.setBlockedURLs", map[string]any{
			"urls": patterns,
		}, nil); err != nil {
			return fmt.Errorf("set Obscura blocked URLs: %w", err)
		}
	}
	if connection.requestPolicy.Mode != ModeReadOnly {
		return nil
	}
	if err := connection.client.Call(ctx, "", "Browser.setDownloadBehavior", map[string]any{
		"behavior": "deny",
	}, nil); err != nil {
		return fmt.Errorf("deny Obscura downloads: %w", err)
	}
	if err := connection.client.Call(
		ctx,
		page.sessionID,
		"Page.addScriptToEvaluateOnNewDocument",
		map[string]any{"source": readOnlyWebSocketBlockScript},
		nil,
	); err != nil {
		return fmt.Errorf("block Obscura websockets: %w", err)
	}
	if err := connection.client.Call(ctx, page.sessionID, "Fetch.enable", map[string]any{
		"patterns": []map[string]string{{"urlPattern": "*"}},
	}, nil); err != nil {
		return fmt.Errorf("enable Obscura fetch policy: %w", err)
	}
	return nil
}

func (connection *obscuraConnection) navigateObscuraPage(
	ctx context.Context,
	page obscuraPage,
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
		return fmt.Errorf("navigate Obscura page %s: %w", rawURL, err)
	}
	if strings.TrimSpace(result.ErrorText) != "" {
		return fmt.Errorf("navigate Obscura page %s: %s", rawURL, result.ErrorText)
	}
	return nil
}

func (connection *obscuraConnection) waitForObscuraLoad(ctx context.Context, page obscuraPage) error {
	const loadExpression = `new Promise(resolve => {
		if (document.readyState === "complete") { resolve(true); return; }
		window.addEventListener("load", () => resolve(true), { once: true });
	})`
	_, err := connection.evaluate(ctx, page.sessionID, loadExpression)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		return nil //nolint:nilerr // Navigation succeeded; best-effort wait for engines that lack execution.
	}
	return nil
}

func (connection *obscuraConnection) evaluate(
	ctx context.Context,
	sessionID string,
	expression string,
) (json.RawMessage, error) {
	var response struct {
		Result struct {
			Value json.RawMessage `json:"value"`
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

func (connection *obscuraConnection) evalString(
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

func (connection *obscuraConnection) evalInt(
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

func (connection *obscuraConnection) pageHTML(ctx context.Context, sessionID string) (string, error) {
	html, err := connection.evalString(ctx, sessionID, `document.documentElement.outerHTML`)
	if err != nil {
		return "", fmt.Errorf("read Obscura rendered html: %w", err)
	}
	return html, nil
}

func (connection *obscuraConnection) pageStatus(ctx context.Context, sessionID string) int {
	status, err := connection.evalInt(ctx, sessionID, navigationStatusScript)
	if err != nil {
		return 0
	}
	return status
}
