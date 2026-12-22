package webfetch_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/webfetch"
)

type browserFetcher struct {
	response webfetch.BrowserResponse
	err      error
}

func (fetcher browserFetcher) FetchRenderedPage(
	context.Context,
	webfetch.BrowserRequest,
) (webfetch.BrowserResponse, error) {
	return fetcher.response, fetcher.err
}

func TestFetchBrowserErrorAndEmptyContentTypeBranches(t *testing.T) {
	fetcher := webfetch.New(webfetch.Options{})
	if _, err := fetcher.Fetch(context.Background(), webfetch.Request{
		URL:        "https://example.test",
		UseBrowser: true,
	}); !errors.Is(err, webfetch.ErrBrowserFetcherRequired) {
		t.Fatalf("Fetch(no browser fetcher) error = %v, want ErrBrowserFetcherRequired", err)
	}

	fetcher = webfetch.New(webfetch.Options{
		BrowserFetcher: browserFetcher{err: errors.New("render failed")},
	})
	if _, err := fetcher.Fetch(context.Background(), webfetch.Request{
		URL:        "https://example.test",
		UseBrowser: true,
	}); err == nil || !strings.Contains(err.Error(), "render failed") {
		t.Fatalf("Fetch(browser error) error = %v, want render failed", err)
	}

	fetcher = webfetch.New(webfetch.Options{
		BrowserFetcher: browserFetcher{response: webfetch.BrowserResponse{
			URL:  "https://example.test",
			HTML: "<html><body>text</body></html>",
		}},
	})
	pack, err := fetcher.Fetch(context.Background(), webfetch.Request{
		URL:        "https://example.test",
		UseBrowser: true,
	})
	if err != nil {
		t.Fatalf("Fetch(empty content type) error = %v, want nil", err)
	}
	if len(pack.Items) != 1 {
		t.Fatalf("Fetch(empty content type) items = %#v, want one item", pack.Items)
	}
	contentType, ok := pack.Items[0].Metadata["content_type"].(string)
	if !ok || contentType != "text/html" {
		t.Fatalf("Fetch(empty content type) content_type = (%q, %v), want text/html", contentType, ok)
	}
}
