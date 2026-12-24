// Package webfetch orchestrates URL fetching into normalized content packs.
package webfetch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/egress"
	"github.com/alnah/skixx/internal/extract"
	"github.com/alnah/skixx/internal/httpdownload"
)

// ErrBrowserFetcherRequired reports that browser mode was requested without a browser dependency.
var ErrBrowserFetcherRequired = errors.New("browser_fetcher_required")

// Downloader is the bounded HTTP acquisition dependency used by Fetcher.
type Downloader interface {
	Download(context.Context, httpdownload.Request) (httpdownload.Response, error)
}

// BrowserFetcher is the rendered-page acquisition dependency used by browser mode.
type BrowserFetcher interface {
	FetchRenderedPage(context.Context, BrowserRequest) (BrowserResponse, error)
}

// Options configures a Fetcher.
type Options struct {
	Downloader     Downloader
	BrowserFetcher BrowserFetcher
	Extractor      extract.Extractor
	Fallback       extract.Extractor
}

// Request describes one user-facing fetch operation.
type Request struct {
	URL         string
	UseBrowser  bool
	IncludeText bool
	Extractor   extract.Mode
	MaxBytes    int64
	Timeout     time.Duration
	Engine      browser.Engine
}

// BrowserRequest describes one rendered-page fetch operation.
type BrowserRequest struct {
	URL      string
	MaxBytes int64
	Timeout  time.Duration
	Engine   browser.Engine
}

// BrowserResponse contains rendered page HTML, the navigation status, and the
// measured render phases. A BrowserFetcher reports the render phases; the
// fetcher derives Spawn from the call time, so a zero Total attributes the
// whole call to Spawn.
type BrowserResponse struct {
	URL         string
	ContentType string
	HTML        string
	Status      int
	Timings     RenderTimings
}

type pageContent struct {
	source      string
	url         string
	contentType string
	body        []byte
}

// Fetcher fetches URLs through HTTP or browser primitives and normalizes the result.
type Fetcher struct {
	downloader     Downloader
	browserFetcher BrowserFetcher
	extractor      extract.Extractor
	fallback       extract.Extractor
	cache          httpdownload.Cache
	textBudget     TextBudget
}

// New creates a Fetcher using default bounded HTTP download when no downloader is provided.
func New(options Options) *Fetcher {
	downloader := options.Downloader
	if downloader == nil {
		downloader = httpdownload.New(httpdownload.Options{})
	}
	extractor := options.Extractor
	if extractor == nil {
		extractor = extract.Visible{}
	}
	fallback := options.Fallback
	if fallback == nil {
		fallback = extract.Visible{}
	}

	return &Fetcher{
		downloader:     downloader,
		browserFetcher: options.BrowserFetcher,
		extractor:      extractor,
		fallback:       fallback,
		textBudget:     TextBudget{Bytes: TextBudgetBytes},
	}
}

// Fetch returns a normalized content pack for request.URL.
//
// A browser-rendered egress refusal page is reported as
// egress.ErrBlockedDestination instead of content.
func (fetcher *Fetcher) Fetch(ctx context.Context, request Request) (content.Pack, error) {
	if request.UseBrowser {
		return fetcher.fetchBrowser(ctx, request)
	}

	return fetcher.fetchHTTP(ctx, request)
}

// FetchRaw returns the exact server body and content type for request.URL.
// It performs one bounded HTTP download, never extracts text, and leaves the
// body and content type empty on failure while preserving downloader sentinel
// errors.
func (fetcher *Fetcher) FetchRaw(ctx context.Context, request Request) ([]byte, string, error) {
	response, _, err := fetcher.download(ctx, request)
	if err != nil {
		return nil, "", err
	}

	return response.Bytes, response.ContentType, nil
}

// SetTextBudget replaces the ceiling applied to the extracted text of every
// later item. A non-positive budget keeps the current ceiling, so a caller
// never disables the bound by accident.
func (fetcher *Fetcher) SetTextBudget(budget int) {
	if budget > 0 {
		fetcher.textBudget.Bytes = budget
	}
}

func (fetcher *Fetcher) fetchHTTP(ctx context.Context, request Request) (content.Pack, error) {
	response, status, err := fetcher.download(ctx, request)
	if err != nil {
		return content.Pack{}, err
	}

	item, err := fetcher.normalizeHTTPItem(ctx, request, response)
	if err != nil {
		return content.Pack{}, fmt.Errorf("fetch %s: %w", request.URL, err)
	}
	if status != cacheNone {
		item.Metadata["cache"] = string(status)
	}

	return packWithItem(item), nil
}

func (fetcher *Fetcher) fetchBrowser(ctx context.Context, request Request) (content.Pack, error) {
	if fetcher.browserFetcher == nil {
		return content.Pack{}, fmt.Errorf("fetch %s: %w", request.URL, ErrBrowserFetcherRequired)
	}

	started := time.Now()
	response, err := fetcher.browserFetcher.FetchRenderedPage(ctx, BrowserRequest{
		URL:      request.URL,
		MaxBytes: request.MaxBytes,
		Timeout:  request.Timeout,
		Engine:   request.Engine,
	})
	if err != nil {
		return content.Pack{}, fmt.Errorf("fetch %s: %w", request.URL, err)
	}
	response.Timings = response.Timings.attributed(time.Since(started))

	page := newBrowserPage(request.URL, response)
	if isBlockedDestinationBody(ctx, page.body) {
		return content.Pack{}, fmt.Errorf(
			"fetch %s: %w: rendered page reports a blocked destination",
			request.URL,
			egress.ErrBlockedDestination,
		)
	}

	item, err := fetcher.normalizePage(ctx, request, page)
	if err != nil {
		return content.Pack{}, fmt.Errorf("fetch %s: %w", request.URL, err)
	}
	item.Metadata["status"] = response.Status
	item.Metadata["timings"] = response.Timings.metadata()

	return packWithItem(item), nil
}

func (fetcher *Fetcher) normalizeHTTPItem(
	ctx context.Context,
	request Request,
	response httpdownload.Response,
) (content.Item, error) {
	page := pageContent{
		source:      "http",
		url:         finalURL(request.URL, response.URL),
		contentType: response.ContentType,
		body:        response.Bytes,
	}

	if isHTML(response.ContentType) {
		return fetcher.normalizePage(ctx, request, page)
	}

	warnings := fileWarnings(request)

	return content.Item{
		Kind:     content.KindFile,
		URL:      page.url,
		Metadata: pageMetadata(page),
		Warnings: warnings,
	}, nil
}

// fileWarnings reports why a non-HTML file yielded no text. --text asks for
// extracted text, which the file kind cannot provide, so the warning tells the
// caller to read the artifact instead. Without --text the file stays silent.
func fileWarnings(request Request) []content.Warning {
	if !request.IncludeText {
		return []content.Warning{}
	}

	return []content.Warning{content.WarningTextUnsupported}
}

// newBrowserPage converts a rendered response into a page ready for normalization.
func newBrowserPage(requestURL string, response BrowserResponse) pageContent {
	contentType := response.ContentType
	if contentType == "" {
		contentType = "text/html"
	}
	return pageContent{
		source:      "browser",
		url:         finalURL(requestURL, response.URL),
		contentType: contentType,
		body:        []byte(response.HTML),
	}
}

func (fetcher *Fetcher) normalizePage(
	ctx context.Context,
	request Request,
	page pageContent,
) (content.Item, error) {
	return fetcher.pageItem(ctx, page.body, page.url, request, pageMetadata(page))
}

func pageMetadata(page pageContent) map[string]any {
	return map[string]any{
		"source":       page.source,
		"final_url":    page.url,
		"content_type": page.contentType,
		"bytes":        int64(len(page.body)),
	}
}

// pageItem builds one page item from a single visible parse plus optional text
// extraction. When extraction yields text, the item publishes the shared text
// accounting; a cut also sets truncated and appends the truncated warning.
func (fetcher *Fetcher) pageItem(
	ctx context.Context,
	htmlBody []byte,
	url string,
	request Request,
	metadata map[string]any,
) (content.Item, error) {
	visible, err := extractVisiblePage(ctx, htmlBody, url)
	if err != nil {
		return content.Item{}, fmt.Errorf("extract page structure: %w", err)
	}

	item := content.Item{
		Kind:     content.KindPage,
		URL:      url,
		Title:    visible.Title,
		Links:    toContentLinks(visible.Links),
		Metadata: metadata,
		Warnings: pageWarnings(url, htmlBody, visible.Text),
	}
	if !request.IncludeText {
		return item, nil
	}
	if emptyExtractedText(visible.Text) {
		return item, nil
	}

	extraction, err := fetcher.extractText(
		ctx,
		extract.Request{HTML: htmlBody, URL: url, MaxBytes: request.MaxBytes},
		visible,
		request.Extractor,
	)
	if err != nil {
		return content.Item{}, err
	}
	item.Text = extraction.result.Text
	sourceBytes := len(item.Text)
	budget := fetcher.textBudget
	bounded, truncated := boundText(item.Text, budget.Bytes)
	item.Text = bounded
	if truncated {
		budget.TruncatedAt = len(bounded)
	}
	content.PublishTextAccounting(item.Metadata, content.TextAccounting{
		TextBytes:   len(bounded),
		SourceBytes: sourceBytes,
		BudgetBytes: budget.Bytes,
		TruncatedAt: budget.TruncatedAt,
	})
	if truncated {
		item.Truncated = true
		item.Warnings = append(item.Warnings, content.WarningTruncated)
	}
	if !emptyExtractedText(extraction.result.Title) {
		item.Title = extraction.result.Title
	}
	mergeExtractorMetadata(item.Metadata, extraction.result.Metadata, extraction.extractorName)

	return item, nil
}

func packWithItem(item content.Item) content.Pack {
	warnings := []content.Warning{}
	if item.Truncated {
		warnings = append(warnings, content.WarningTruncated)
	}

	return content.Pack{
		Type:     content.TypeContentPack,
		Items:    []content.Item{item},
		Warnings: warnings,
	}
}

func finalURL(requestURL string, responseURL string) string {
	if responseURL != "" {
		return responseURL
	}
	return requestURL
}

func isHTML(contentType string) bool {
	return strings.EqualFold(strings.TrimSpace(contentType), "text/html")
}
