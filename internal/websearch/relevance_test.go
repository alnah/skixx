package websearch_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/config"
	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/httpclient"
	"github.com/alnah/skixx/internal/websearch"
)

func TestSearchWebStrictFilterKeepsOrderedMatches(t *testing.T) {
	client := newSearchClient(t, `{
		"type":"search",
		"web":{"type":"search","results":[
			{"type":"search_result","title":"Alpha","url":"https://example.test/a","description":"beta"},
			{"type":"search_result","title":"Gamma","url":"https://example.test/g","description":"delta"},
			{"type":"search_result","title":"BETA","url":"https://example.test/b","description":"alpha"}
		]}
	}`)

	pack, err := client.SearchWeb(context.Background(), websearch.Options{
		Query:  "alpha, BETA!",
		Strict: true,
	})
	if err != nil {
		t.Fatalf("SearchWeb(strict) error = %v, want nil", err)
	}
	if len(pack.Items) != 2 {
		t.Fatalf("SearchWeb(strict) items len = %d, want 2", len(pack.Items))
	}
	if pack.Items[0].Title != "Alpha" || pack.Items[1].Title != "BETA" {
		t.Fatalf("SearchWeb(strict) items = %#v, want provider order", pack.Items)
	}

	all, err := client.SearchWeb(context.Background(), websearch.Options{Query: "---", Strict: true})
	if err != nil {
		t.Fatalf("SearchWeb(punctuation query) error = %v, want nil", err)
	}
	if len(all.Items) != 3 {
		t.Fatalf("SearchWeb(punctuation query) items len = %d, want unfiltered 3", len(all.Items))
	}

	unicodeClient := newSearchClient(t, `{
		"type":"search",
		"web":{"type":"search","results":[
			{"type":"search_result","title":"Été 42","url":"https://example.test/u","description":""}
		]}
	}`)
	unicodePack, err := unicodeClient.SearchWeb(context.Background(), websearch.Options{
		Query:  "Été 42",
		Strict: true,
	})
	if err != nil {
		t.Fatalf("SearchWeb(unicode) error = %v, want nil", err)
	}
	if len(unicodePack.Items) != 1 {
		t.Fatalf("SearchWeb(unicode) items len = %d, want 1", len(unicodePack.Items))
	}

	miss, err := client.SearchWeb(context.Background(), websearch.Options{Query: "missing", Strict: true})
	if err != nil {
		t.Fatalf("SearchWeb(no match) error = %v, want nil", err)
	}
	if len(miss.Items) != 0 {
		t.Fatalf("SearchWeb(no match) items len = %d, want 0", len(miss.Items))
	}
}

func TestLowRelevanceWarningCases(t *testing.T) {
	if got := websearch.LowRelevanceWarning(nil, ""); got != "" {
		t.Fatalf("LowRelevanceWarning(empty) = %q, want empty", got)
	}
	if got := websearch.LowRelevanceWarning(nil, "alpha"); got != "" {
		t.Fatalf("LowRelevanceWarning(no items) = %q, want empty", got)
	}
	if got := websearch.LowRelevanceWarning([]content.Item{{Title: " "}}, "alpha"); got != "" {
		t.Fatalf("LowRelevanceWarning(no text) = %q, want empty", got)
	}
	if got := websearch.LowRelevanceWarning([]content.Item{{Title: "alpha", Text: "beta"}}, "alpha beta"); got != "" {
		t.Fatalf("LowRelevanceWarning(match) = %q, want empty", got)
	}
	miss := websearch.LowRelevanceWarning([]content.Item{{Title: "alpha"}}, "alpha beta")
	if miss != content.WarningLowRelevance {
		t.Fatalf("LowRelevanceWarning(miss) = %q, want low_relevance", miss)
	}
}

func newSearchClient(t *testing.T, body string) *websearch.Client {
	t.Helper()
	return websearch.NewClient(websearch.Config{
		Credentials: config.Credentials{BraveAPIKey: "test-key"},
		BaseURL:     "https://search.example.test",
		HTTPClient: httpclient.New(httpclient.Options{
			Attempts: 1,
			HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			})},
		}),
	})
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}
