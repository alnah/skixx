package podcast

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/config"
	"github.com/alnah/skixx/internal/httpclient"
)

func TestTranscriptParserAndTimedTextBranches(t *testing.T) {
	if _, err := parseTranscriptText(context.Background(), "application/json", []byte("{")); err == nil {
		t.Fatal("parseTranscriptText(invalid json) error = nil, want error")
	}
	got := timedTranscriptText("WEBVTT\n\nfirst cue\n00:00:01 --> 00:00:02\nsecond line\n\nthird cue")
	if strings.Contains(got, "first cue") || !strings.Contains(got, "second line") || !strings.Contains(got, "third cue") {
		t.Fatalf("timedTranscriptText() = %q, want cue text without index", got)
	}
	if got := timedTranscriptText("00:00:01 --> 00:00:02\nonly cue"); got != "only cue" {
		t.Fatalf("timedTranscriptText(timing only) = %q, want only cue", got)
	}
	if blocks := transcriptBlocks("no trailing newline"); len(blocks) != 1 {
		t.Fatalf("transcriptBlocks(no newline) = %#v, want one block", blocks)
	}
}

type podcastCoverageTransport func(*http.Request) (*http.Response, error)

func (fn podcastCoverageTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestPodcastClientErrorBranches(t *testing.T) {
	if got := NewClient(Config{}).baseURL; got != defaultPodcastIndexBaseURL {
		t.Fatalf("NewClient(default).baseURL = %q, want %q", got, defaultPodcastIndexBaseURL)
	}

	client := NewClient(Config{
		BaseURL: "http://[::1",
		Credentials: config.Credentials{
			PodcastIndexAPIKey:    "key",
			PodcastIndexAPISecret: "secret",
		},
	})
	if _, err := client.fetch(context.Background(), "/search", nil); err == nil {
		t.Fatal("fetch(bad base URL) error = nil, want request error")
	}

	transportErr := NewClient(Config{
		BaseURL: "http://example.test",
		Credentials: config.Credentials{
			PodcastIndexAPIKey:    "key",
			PodcastIndexAPISecret: "secret",
		},
		HTTPClient: httpclient.New(httpclient.Options{
			Attempts: 1,
			HTTPClient: &http.Client{Transport: podcastCoverageTransport(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("network failed")
			})},
		}),
	})
	if _, err := transportErr.fetch(context.Background(), "/search", nil); err == nil {
		t.Fatal("fetch(transport error) error = nil, want error")
	}

	readErr := NewClient(Config{
		BaseURL: "http://example.test",
		Credentials: config.Credentials{
			PodcastIndexAPIKey:    "key",
			PodcastIndexAPISecret: "secret",
		},
		HTTPClient: httpclient.New(httpclient.Options{
			Attempts: 1,
			HTTPClient: &http.Client{Transport: podcastCoverageTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(errorReader{}),
				}, nil
			})},
		}),
	})
	if _, err := readErr.fetch(context.Background(), "/search", nil); err == nil {
		t.Fatal("fetch(body read error) error = nil, want error")
	}

	if got := scrubSecrets("hello secret", "", "secret"); got != "hello [redacted]" {
		t.Fatalf("scrubSecrets() = %q, want redacted", got)
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }
