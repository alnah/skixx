package supervisor

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/alnah/skixx/internal/browser"
)

func (server *Server) handleBrowserScreenshot(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserScreenshotParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	path, err := resolveClientPath(metadata.CWD, params.Path)
	if err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	request := browser.ScreenshotRequest{
		URL:         params.URL,
		Path:        path,
		FullPage:    params.FullPage,
		Scale:       params.Scale,
		MaxBytes:    params.MaxBytes,
		Headers:     params.Headers,
		UserAgent:   params.UserAgent,
		ProfileName: params.ProfileName,
		SessionName: params.SessionName,
		PageID:      params.PageID,
		Engine:      engine,
	}
	if err := server.runBrowserCapture(metadata, params.ProfileName, params.URL, engine,
		func(service *browser.PersistentService) error {
			return service.Screenshot(ctx, request)
		},
		func(pool *browser.Pool) error {
			return pool.Screenshot(ctx, request)
		},
	); err != nil {
		return nil, err
	}
	return marshalResult(struct{}{})
}

func (server *Server) handleBrowserPDF(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserPDFParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	path, err := resolveClientPath(metadata.CWD, params.Path)
	if err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	request := browser.PDFRequest{
		URL:         params.URL,
		Path:        path,
		MaxBytes:    params.MaxBytes,
		ProfileName: params.ProfileName,
		SessionName: params.SessionName,
		PageID:      params.PageID,
		Engine:      engine,
	}
	if err := server.runBrowserCapture(metadata, params.ProfileName, params.URL, engine,
		func(service *browser.PersistentService) error {
			return service.PDF(ctx, request)
		},
		func(pool *browser.Pool) error {
			return pool.PDF(ctx, request)
		},
	); err != nil {
		return nil, err
	}
	return marshalResult(struct{}{})
}

func (server *Server) handleBrowserMetadata(
	ctx context.Context,
	metadata requestMetadata,
	raw json.RawMessage,
) (json.RawMessage, error) {
	var params BrowserMetadataParams
	if err := decodeParams(raw, &params); err != nil {
		return nil, err
	}
	engine, err := server.resolveBrowserEngine(params.Engine)
	if err != nil {
		return nil, err
	}
	request := browser.ResponseMetadataRequest{
		URL:            params.URL,
		MaxHeaderBytes: params.MaxHeaderBytes,
		ProfileName:    params.ProfileName,
		SessionName:    params.SessionName,
		PageID:         params.PageID,
		Engine:         engine,
	}
	var result browser.ResponseMetadata
	if err := server.runBrowserCapture(metadata, params.ProfileName, params.URL, engine,
		func(service *browser.PersistentService) error {
			var runErr error
			result, runErr = service.ResponseMetadata(ctx, request)
			return runErr
		},
		func(pool *browser.Pool) error {
			var runErr error
			result, runErr = pool.ResponseMetadata(ctx, request)
			return runErr
		},
	); err != nil {
		return nil, err
	}
	return marshalResult(newBrowserMetadataResult(result))
}

// runBrowserCapture routes one capture to the persistent service when url is
// empty, or to the stateless pool otherwise. A missing pool fails before the
// stateless operation runs.
func (server *Server) runBrowserCapture(
	metadata requestMetadata,
	profileName string,
	url string,
	engine browser.Engine,
	persistent func(*browser.PersistentService) error,
	stateless func(*browser.Pool) error,
) error {
	if strings.TrimSpace(url) == "" {
		return server.useBrowserProfile(metadata, profileName, true, engine, persistent)
	}
	pool, err := server.poolFor(engine)
	if err != nil {
		return err
	}
	return stateless(pool)
}
