package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/content"
)

// CaptureScreenshot captures one URL as PNG bytes.
func (connection *moliConnection) CaptureScreenshot(
	ctx context.Context,
	request ScreenshotRequest,
) ([]byte, error) {
	var image []byte
	err := connection.withStatelessMoliPage(ctx, PageRequest{
		URL: request.URL, Headers: request.Headers, UserAgent: request.UserAgent,
	}, func(page moliPage) error {
		captured, err := connection.captureMoliScreenshot(ctx, page, request)
		if err != nil {
			return err
		}
		image = captured
		return nil
	})
	return image, err
}

// CapturePDF captures one URL as PDF bytes.
func (connection *moliConnection) CapturePDF(
	ctx context.Context,
	request PDFRequest,
) ([]byte, error) {
	var pdf []byte
	err := connection.withStatelessMoliPage(ctx, PageRequest{URL: request.URL}, func(page moliPage) error {
		captured, err := connection.captureMoliPDF(ctx, page, request)
		if err != nil {
			return err
		}
		pdf = captured
		return nil
	})
	return pdf, err
}

// ResponseMetadata probes bounded network response metadata for one URL.
func (connection *moliConnection) ResponseMetadata(
	ctx context.Context,
	request ResponseMetadataRequest,
) (ResponseMetadata, error) {
	return probeResponseMetadata(ctx, request.URL, connection.egressPolicy)
}

// CaptureCurrentScreenshot captures the selected live page without reloading it.
func (connection *moliConnection) CaptureCurrentScreenshot(
	ctx context.Context,
	selection PageSelection,
	request ScreenshotRequest,
) ([]byte, error) {
	page, _, err := connection.selectedMoliPage(
		ctx, selection.ProfileName, selection.SessionName, selection.PageID,
	)
	if err != nil {
		return nil, err
	}
	return connection.captureMoliScreenshot(ctx, page, request)
}

// CaptureCurrentPDF captures the selected live page without reloading it.
func (connection *moliConnection) CaptureCurrentPDF(
	ctx context.Context,
	selection PageSelection,
	request PDFRequest,
) ([]byte, error) {
	page, _, err := connection.selectedMoliPage(
		ctx, selection.ProfileName, selection.SessionName, selection.PageID,
	)
	if err != nil {
		return nil, err
	}
	return connection.captureMoliPDF(ctx, page, request)
}

// CurrentResponseMetadata probes metadata for the selected live page URL.
func (connection *moliConnection) CurrentResponseMetadata(
	ctx context.Context,
	selection PageSelection,
	request ResponseMetadataRequest,
) (ResponseMetadata, error) {
	page, _, err := connection.selectedMoliPage(
		ctx, selection.ProfileName, selection.SessionName, selection.PageID,
	)
	if err != nil {
		return ResponseMetadata{}, err
	}
	pageURL := connection.pageURL(ctx, page)
	if strings.TrimSpace(pageURL) == "" {
		return ResponseMetadata{}, errors.New("current page has no URL")
	}
	request.URL = pageURL
	return connection.ResponseMetadata(ctx, request)
}

func (connection *moliConnection) captureMoliScreenshot(
	ctx context.Context,
	page moliPage,
	request ScreenshotRequest,
) ([]byte, error) {
	params := map[string]any{
		"format":      "png",
		"fromSurface": true,
	}
	if request.FullPage {
		params["captureBeyondViewport"] = true
	}
	scale := screenshotScale(request.Scale)
	if scale != DefaultScreenshotScale {
		metrics, err := connection.moliLayoutMetrics(ctx, page.sessionID)
		if err != nil {
			return nil, err
		}
		params["clip"] = map[string]any{
			"x": 0, "y": 0, "width": metrics.width, "height": metrics.height, "scale": scale,
		}
		params["captureBeyondViewport"] = true
	}
	var response struct {
		Data string `json:"data"`
	}
	if err := connection.client.Call(
		ctx, page.sessionID, "Page.captureScreenshot", params, &response,
	); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("capture Moli screenshot: %w", err)
	}
	return decodeEngineCapture(response.Data, "Moli screenshot", request.MaxBytes)
}

func (connection *moliConnection) moliLayoutMetrics(
	ctx context.Context,
	sessionID string,
) (struct{ width, height float64 }, error) {
	var result struct {
		CSSContentSize *struct {
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		} `json:"cssContentSize"`
	}
	if err := connection.client.Call(
		ctx, sessionID, "Page.getLayoutMetrics", map[string]any{}, &result,
	); err != nil {
		return struct{ width, height float64 }{}, fmt.Errorf("read page layout metrics: %w", err)
	}
	if result.CSSContentSize == nil {
		return struct{ width, height float64 }{}, errors.New("read page layout metrics: missing content size")
	}
	return struct{ width, height float64 }{
		width: result.CSSContentSize.Width, height: result.CSSContentSize.Height,
	}, nil
}

func (connection *moliConnection) captureMoliPDF(
	ctx context.Context,
	page moliPage,
	request PDFRequest,
) ([]byte, error) {
	var response struct {
		Data string `json:"data"`
	}
	if err := connection.client.Call(ctx, page.sessionID, "Page.printToPDF", map[string]any{
		"printBackground": true,
	}, &response); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("capture pdf: %w", err)
	}
	return decodeEngineCapture(response.Data, "Moli pdf", request.MaxBytes)
}

func decodeEngineCapture(data string, label string, maxBytes int64) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(data))
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", label, err)
	}
	if err := rejectOversizedCapture(decoded, label, maxBytes); err != nil {
		return nil, err
	}
	return decoded, nil
}

// Download clicks a selector and captures the downloaded file bytes.
func (connection *moliConnection) Download(
	ctx context.Context,
	request DownloadRequest,
) (CapturedDownload, error) {
	page, _, err := connection.selectedMoliPage(
		ctx, request.ProfileName, request.SessionName, request.PageID,
	)
	if err != nil {
		return CapturedDownload{}, err
	}
	hostDir, browserDir, cleanup, err := connection.prepareMoliDownloadDir()
	if err != nil {
		return CapturedDownload{}, err
	}
	defer cleanup()
	if err := connection.client.Call(ctx, "", "Browser.setDownloadBehavior", map[string]any{
		"behavior": "allow", "downloadPath": browserDir,
	}, nil); err != nil {
		return CapturedDownload{}, fmt.Errorf("configure browser download: %w", err)
	}
	if err := connection.clickMoliSelector(ctx, page, request.Selector); err != nil {
		return CapturedDownload{}, err
	}
	return waitForDownloadFile(ctx, hostDir, request.Selector, downloadWaitLimit(ctx))
}

func (connection *moliConnection) prepareMoliDownloadDir() (
	hostDir string,
	browserDir string,
	cleanup func(),
	err error,
) {
	connection.downloadMu.Lock()
	hostDir = connection.downloadHostDir
	containerDir := connection.downloadContainerDir
	connection.downloadMu.Unlock()
	cleanup = func() {}
	if hostDir == "" {
		hostDir, err = os.MkdirTemp("", "skixx-browser-download-*")
		if err != nil {
			return "", "", cleanup, fmt.Errorf("create download directory: %w", err)
		}
		cleanup = func() { _ = os.RemoveAll(hostDir) }
	} else {
		if err = os.MkdirAll(hostDir, 0o700); err != nil {
			return "", "", cleanup, fmt.Errorf("create download directory: %w", err)
		}
		if err = removeDownloadFiles(hostDir); err != nil {
			return "", "", cleanup, err
		}
	}
	browserDir = hostDir
	if containerDir != "" {
		browserDir = containerDir
	}
	return hostDir, browserDir, cleanup, nil
}

// DetectManualChallenge inspects the selected page for a manual challenge.
func (connection *moliConnection) DetectManualChallenge(
	ctx context.Context,
	request ManualChallengeRequest,
) (ManualChallengeResult, error) {
	page, _, err := connection.selectedMoliPage(
		ctx, request.ProfileName, request.SessionName, request.PageID,
	)
	if err != nil {
		return ManualChallengeResult{}, err
	}
	htmlText, err := connection.pageHTML(ctx, page.sessionID)
	if err != nil {
		return ManualChallengeResult{}, err
	}
	item, err := extractPageItem(LoadedPage{URL: page.url, HTML: htmlText})
	if err != nil {
		return ManualChallengeResult{}, err
	}
	lowerText := strings.ToLower(item.Text)
	if strings.Contains(lowerText, "captcha") || strings.Contains(lowerText, "verify you are human") {
		warnings := item.Warnings
		if !slices.Contains(warnings, content.WarningCaptchaPossible) {
			warnings = append(warnings, content.WarningCaptchaPossible)
		}
		return ManualChallengeResult{
			ManualRequired: true,
			Kind:           "captcha",
			Warnings:       warnings,
		}, nil
	}
	return ManualChallengeResult{Warnings: item.Warnings}, nil
}

func (connection *moliConnection) clickMoliSelector(
	ctx context.Context,
	page moliPage,
	selector string,
) error {
	quoted, err := json.Marshal(selector)
	if err != nil {
		return err
	}
	expression := `(() => {
		const el = document.querySelector(` + string(quoted) + `);
		if (!el) { return { found: false }; }
		if (typeof el.disabled === "boolean" && el.disabled) {
			return { found: true, clicked: false, error: "element disabled" };
		}
		el.scrollIntoView({ block: "center", inline: "center" });
		el.click();
		return { found: true, clicked: true };
	})()`
	raw, evalErr := connection.evaluate(ctx, page.sessionID, expression)
	if evalErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return newElementNotInteractiveError(ctx, selector, stateInteractable, evalErr)
	}
	var result struct {
		Found   bool   `json:"found"`
		Clicked bool   `json:"clicked"`
		Error   string `json:"error"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &result) == nil {
		if !result.Found {
			return newSelectorNotFoundError(
				ctx, selector, stateInteractable, errors.New("selector matched no element"),
			)
		}
		if !result.Clicked {
			cause := errors.New(result.Error)
			if result.Error == "" {
				cause = errors.New("element click failed")
			}
			return newElementNotInteractiveError(ctx, selector, stateInteractable, cause)
		}
	}
	return nil
}

// Click clicks a selector on the selected persistent page.
func (connection *moliConnection) Click(ctx context.Context, request InteractionRequest) error {
	page, _, err := connection.selectedMoliPage(
		ctx, request.ProfileName, request.SessionName, request.PageID,
	)
	if err != nil {
		return err
	}
	selector := strings.TrimSpace(request.Selector)
	if selector == "" {
		if target := strings.TrimSpace(request.A11yID); target != "" {
			return connection.actOnMoliAccessibilityNode(ctx, page, target, "click", true)
		}
		return newSelectorNotFoundError(
			ctx, request.Selector, stateInteractable, errors.New("selector is required"),
		)
	}
	return connection.clickMoliSelector(ctx, page, selector)
}

// Input writes text into a selector on the selected persistent page.
func (connection *moliConnection) Input(ctx context.Context, request InputRequest) error {
	page, _, err := connection.selectedMoliPage(
		ctx, request.ProfileName, request.SessionName, request.PageID,
	)
	if err != nil {
		return err
	}
	selector := strings.TrimSpace(request.Selector)
	if selector == "" {
		if target := strings.TrimSpace(request.A11yID); target != "" {
			return connection.inputMoliAccessibilityNode(ctx, page, target, request.Text)
		}
		return newSelectorNotFoundError(
			ctx, request.Selector, stateWritable, errors.New("selector is required"),
		)
	}
	quotedSelector, err := json.Marshal(selector)
	if err != nil {
		return err
	}
	quotedText, err := json.Marshal(request.Text)
	if err != nil {
		return err
	}
	expression := `(() => {
		const el = document.querySelector(` + string(quotedSelector) + `);
		if (!el) { return { found: false }; }
		if (el.disabled || el.readOnly) {
			return { found: true, written: false, error: "element is not writable" };
		}
		el.focus();
		el.value = ` + string(quotedText) + `;
		el.dispatchEvent(new Event("input", { bubbles: true }));
		el.dispatchEvent(new Event("change", { bubbles: true }));
		return { found: true, written: true };
	})()`
	raw, evalErr := connection.evaluate(ctx, page.sessionID, expression)
	if evalErr != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return newElementNotInteractiveError(ctx, selector, stateWritable, evalErr)
	}
	var result struct {
		Found   bool   `json:"found"`
		Written bool   `json:"written"`
		Error   string `json:"error"`
	}
	if len(raw) > 0 && json.Unmarshal(raw, &result) == nil {
		if !result.Found {
			return newSelectorNotFoundError(ctx, selector, stateWritable, errors.New("selector matched no element"))
		}
		if !result.Written {
			cause := errors.New(result.Error)
			if result.Error == "" {
				cause = errors.New("element input failed")
			}
			return newElementNotInteractiveError(ctx, selector, stateWritable, cause)
		}
	}
	return nil
}

// Wait blocks until the selector reaches the requested state or the context ends.
func (connection *moliConnection) Wait(ctx context.Context, request WaitRequest) error {
	page, _, err := connection.selectedMoliPage(
		ctx, request.ProfileName, request.SessionName, request.PageID,
	)
	if err != nil {
		return err
	}
	quoted, err := json.Marshal(request.Selector)
	if err != nil {
		return err
	}
	visibilityCheck := "true"
	if request.State == WaitVisible {
		visibilityCheck = `(() => {
			const rect = el.getBoundingClientRect();
			const style = getComputedStyle(el);
			return rect.width > 0 && rect.height > 0 &&
				style.visibility !== "hidden" && style.display !== "none";
		})()`
	}
	expression := `(() => {
		const el = document.querySelector(` + string(quoted) + `);
		if (!el) { return false; }
		return ` + visibilityCheck + `;
	})()`
	for {
		found, evalErr := connection.evalBool(ctx, page.sessionID, expression)
		if evalErr == nil && found {
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return NewSelectorWaitError(ctx, request.Selector, request.State, ctxErr)
		}
		if evalErr != nil && !isMoliTransientEvalError(evalErr) {
			return NewSelectorWaitError(ctx, request.Selector, request.State, evalErr)
		}
		select {
		case <-ctx.Done():
			return NewSelectorWaitError(ctx, request.Selector, request.State, ctx.Err())
		case <-time.After(moliWaitPollInterval):
		}
	}
}

func isMoliTransientEvalError(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "context") ||
		strings.Contains(err.Error(), "timeout"))
}

func parseAccessibilityNodeID(raw string) (int64, error) {
	target := strings.TrimSpace(raw)
	if target == "" {
		return 0, errors.New("accessibility id is required")
	}
	parsed, err := strconv.ParseInt(target, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("accessibility id is not a decimal backend DOM node id: %w", err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("accessibility id must be a positive backend DOM node id: %d", parsed)
	}
	return parsed, nil
}

func (connection *moliConnection) actOnMoliAccessibilityNode(
	ctx context.Context,
	page moliPage,
	id string,
	action string,
	_ bool,
) error {
	backendID, err := parseAccessibilityNodeID(id)
	if err != nil {
		return newAccessibilityTargetError(ctx, id, stateInteractable, err)
	}
	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := connection.client.Call(ctx, page.sessionID, "DOM.resolveNode", map[string]any{
		"backendNodeId": backendID,
	}, &resolved); err != nil {
		return newAccessibilityTargetError(ctx, id, stateInteractable, err)
	}
	if strings.TrimSpace(resolved.Object.ObjectID) == "" {
		return newAccessibilityTargetError(
			ctx, id, stateInteractable, errors.New("DOM.resolveNode returned no object"),
		)
	}
	var outcome struct {
		Result struct {
			Value struct {
				Detached bool   `json:"detached"`
				Error    string `json:"error"`
			} `json:"value"`
		} `json:"result"`
	}
	function := `function() {
		if (!this.isConnected) { return { detached: true }; }
		if (typeof this.disabled === "boolean" && this.disabled) {
			return { error: "element disabled" };
		}
		this.scrollIntoView({ block: "center", inline: "center" });
		this.` + action + `();
		return { ok: true };
	}`
	if err := connection.client.Call(ctx, page.sessionID, "Runtime.callFunctionOn", map[string]any{
		"objectId":            resolved.Object.ObjectID,
		"functionDeclaration": function,
		"returnByValue":       true,
		"userGesture":         true,
	}, &outcome); err != nil {
		return newAccessibilityActionError(ctx, id, stateInteractable, err)
	}
	if outcome.Result.Value.Detached {
		return newAccessibilityTargetError(
			ctx, id, stateInteractable, errors.New("element is detached from the document"),
		)
	}
	if outcome.Result.Value.Error != "" {
		return newAccessibilityActionError(ctx, id, stateInteractable, errors.New(outcome.Result.Value.Error))
	}
	return nil
}

func (connection *moliConnection) inputMoliAccessibilityNode(
	ctx context.Context,
	page moliPage,
	id string,
	text string,
) error {
	backendID, err := parseAccessibilityNodeID(id)
	if err != nil {
		return newAccessibilityTargetError(ctx, id, stateWritable, err)
	}
	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := connection.client.Call(ctx, page.sessionID, "DOM.resolveNode", map[string]any{
		"backendNodeId": backendID,
	}, &resolved); err != nil {
		return newAccessibilityTargetError(ctx, id, stateWritable, err)
	}
	if strings.TrimSpace(resolved.Object.ObjectID) == "" {
		return newAccessibilityTargetError(
			ctx, id, stateWritable, errors.New("DOM.resolveNode returned no object"),
		)
	}
	var outcome struct {
		Result struct {
			Value struct {
				Detached bool   `json:"detached"`
				Error    string `json:"error"`
			} `json:"value"`
		} `json:"result"`
	}
	function := `function(text) {
		if (!this.isConnected) { return { detached: true }; }
		if (this.disabled || this.readOnly) {
			return { error: "element is not writable" };
		}
		this.focus();
		this.value = text;
		this.dispatchEvent(new Event("input", { bubbles: true }));
		this.dispatchEvent(new Event("change", { bubbles: true }));
		return { ok: true };
	}`
	if err := connection.client.Call(ctx, page.sessionID, "Runtime.callFunctionOn", map[string]any{
		"objectId":            resolved.Object.ObjectID,
		"functionDeclaration": function,
		"arguments":           []map[string]any{{"value": text}},
		"returnByValue":       true,
		"userGesture":         true,
	}, &outcome); err != nil {
		return newAccessibilityActionError(ctx, id, stateWritable, err)
	}
	if outcome.Result.Value.Detached {
		return newAccessibilityTargetError(
			ctx, id, stateWritable, errors.New("element is detached from the document"),
		)
	}
	if outcome.Result.Value.Error != "" {
		return newAccessibilityActionError(ctx, id, stateWritable, errors.New(outcome.Result.Value.Error))
	}
	return nil
}
