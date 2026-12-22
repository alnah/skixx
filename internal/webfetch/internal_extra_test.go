//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package webfetch

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type coverageBrowserFetcher struct {
	response BrowserResponse
	err      error
}

func (fetcher coverageBrowserFetcher) FetchRenderedPage(context.Context, BrowserRequest) (BrowserResponse, error) {
	return fetcher.response, fetcher.err
}

func TestFetchBrowserErrorAndEmptyContentTypeBranches(t *testing.T) {
	fetcher := New(Options{})
	if _, err := fetcher.Fetch(context.Background(), Request{URL: "https://example.test", UseBrowser: true}); !errors.Is(err, ErrBrowserFetcherRequired) {
		t.Fatalf("Fetch(no browser fetcher) error = %v, want ErrBrowserFetcherRequired", err)
	}

	fetcher = New(Options{BrowserFetcher: coverageBrowserFetcher{err: errors.New("render failed")}})
	if _, err := fetcher.Fetch(context.Background(), Request{URL: "https://example.test", UseBrowser: true}); err == nil ||
		!strings.Contains(err.Error(), "render failed") {
		t.Fatalf("Fetch(browser error) error = %v, want render failed", err)
	}

	page := newBrowserPage("https://example.test", BrowserResponse{HTML: "<html><body>text</body></html>"})
	if page.contentType != "text/html" {
		t.Fatalf("newBrowserPage(empty content type) = %q, want text/html", page.contentType)
	}
}
