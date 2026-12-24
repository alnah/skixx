package browser

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// OpenStatelessPage loads one URL and returns its rendered HTML and status.
func (connection *obscuraConnection) OpenStatelessPage(
	ctx context.Context,
	request PageRequest,
) (LoadedPage, error) {
	if err := validateObscuraNavigation(ctx, request.URL, connection.egressPolicy); err != nil {
		return LoadedPage{}, err
	}
	started := time.Now()
	page, err := connection.newObscuraPage(ctx)
	if err != nil {
		return LoadedPage{}, err
	}
	defer connection.closeObscuraTarget(page.targetID)
	if configErr := connection.configureObscuraPage(
		ctx, page, request.Headers, request.UserAgent,
	); configErr != nil {
		return LoadedPage{}, configErr
	}
	navigationStarted := time.Now()
	if navigateErr := connection.navigateObscuraPage(ctx, page, request.URL); navigateErr != nil {
		return LoadedPage{}, navigateErr
	}
	timings := RenderTimings{Navigation: time.Since(navigationStarted)}
	waitStarted := time.Now()
	if loadErr := connection.waitForObscuraLoad(ctx, page); loadErr != nil {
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

// CaptureScreenshot captures one URL as PNG bytes.
func (connection *obscuraConnection) CaptureScreenshot(
	ctx context.Context,
	request ScreenshotRequest,
) ([]byte, error) {
	if err := validateObscuraNavigation(ctx, request.URL, connection.egressPolicy); err != nil {
		return nil, err
	}
	var image []byte
	err := connection.withStatelessObscuraPage(ctx, PageRequest{
		URL: request.URL, Headers: request.Headers, UserAgent: request.UserAgent,
	}, func(page obscuraPage) error {
		captured, err := connection.captureObscuraScreenshot(ctx, page, request)
		if err != nil {
			return err
		}
		image = captured
		return nil
	})
	return image, err
}

// CapturePDF captures one URL as raster PDF bytes.
func (connection *obscuraConnection) CapturePDF(
	ctx context.Context,
	request PDFRequest,
) ([]byte, error) {
	if err := validateObscuraNavigation(ctx, request.URL, connection.egressPolicy); err != nil {
		return nil, err
	}
	var pdf []byte
	err := connection.withStatelessObscuraPage(ctx, PageRequest{URL: request.URL}, func(page obscuraPage) error {
		captured, err := connection.captureObscuraPDF(ctx, page, request)
		if err != nil {
			return err
		}
		pdf = captured
		return nil
	})
	return pdf, err
}

func (connection *obscuraConnection) withStatelessObscuraPage(
	ctx context.Context,
	request PageRequest,
	action func(obscuraPage) error,
) error {
	page, err := connection.newObscuraPage(ctx)
	if err != nil {
		return err
	}
	defer connection.closeObscuraTarget(page.targetID)
	if err := connection.configureObscuraPage(ctx, page, request.Headers, request.UserAgent); err != nil {
		return err
	}
	if err := connection.navigateObscuraPage(ctx, page, request.URL); err != nil {
		return err
	}
	if err := connection.waitForObscuraLoad(ctx, page); err != nil {
		return err
	}
	return action(page)
}

func (connection *obscuraConnection) captureObscuraScreenshot(
	ctx context.Context,
	page obscuraPage,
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
		metrics, err := connection.obscuraLayoutMetrics(ctx, page.sessionID)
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
		return nil, fmt.Errorf("capture Obscura screenshot: %w", err)
	}
	return decodeEngineCapture(response.Data, "Obscura screenshot", request.MaxBytes)
}

func (connection *obscuraConnection) obscuraLayoutMetrics(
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
		return struct{ width, height float64 }{}, fmt.Errorf("read Obscura layout metrics: %w", err)
	}
	if result.CSSContentSize == nil {
		return struct{ width, height float64 }{}, errors.New("read Obscura layout metrics: missing content size")
	}
	return struct{ width, height float64 }{
		width: result.CSSContentSize.Width, height: result.CSSContentSize.Height,
	}, nil
}

func (connection *obscuraConnection) captureObscuraPDF(
	ctx context.Context,
	page obscuraPage,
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
		return nil, fmt.Errorf("capture Obscura pdf: %w", err)
	}
	return decodeEngineCapture(response.Data, "Obscura pdf", request.MaxBytes)
}

func (connection *obscuraConnection) closeObscuraTarget(targetID string) {
	if targetID == "" || connection == nil || connection.client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = connection.client.Call(ctx, "", "Target.closeTarget", map[string]any{
		"targetId": targetID,
	}, nil)
}
