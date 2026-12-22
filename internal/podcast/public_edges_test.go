package podcast_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/config"
	"github.com/alnah/skixx/internal/egress"
	"github.com/alnah/skixx/internal/httpclient"
	"github.com/alnah/skixx/internal/podcast"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestPodcastClientPublicErrorBranches(t *testing.T) {
	var requestedURL string
	client := podcast.NewClient(podcast.Config{
		Credentials: config.Credentials{
			PodcastIndexAPIKey:    "key",
			PodcastIndexAPISecret: "secret",
		},
		HTTPClient: httpclient.New(httpclient.Options{
			Attempts: 1,
			HTTPClient: &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				requestedURL = request.URL.String()
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(`{"status":"true","feeds":[],"count":0}`)),
				}, nil
			})},
		}),
	})
	if _, err := client.Search(context.Background(), podcast.SearchOptions{Query: "query"}); err != nil {
		t.Fatalf("Search(default base URL) error = %v, want nil", err)
	}
	if !strings.HasPrefix(requestedURL, "https://api.podcastindex.org/api/1.0/search/byterm?") {
		t.Fatalf("Search(default base URL) requested %q, want Podcast Index default", requestedURL)
	}

	badURL := podcast.NewClient(podcast.Config{
		BaseURL: "http://[::1",
		Credentials: config.Credentials{
			PodcastIndexAPIKey:    "key",
			PodcastIndexAPISecret: "secret",
		},
	})
	if _, err := badURL.Search(context.Background(), podcast.SearchOptions{Query: "query"}); err == nil {
		t.Fatal("Search(bad base URL) error = nil, want error")
	}

	transportErr := podcast.NewClient(podcast.Config{
		BaseURL: "http://example.test",
		Credentials: config.Credentials{
			PodcastIndexAPIKey:    "key",
			PodcastIndexAPISecret: "secret",
		},
		HTTPClient: httpclient.New(httpclient.Options{
			Attempts: 1,
			HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("network failed")
			})},
		}),
	})
	if _, err := transportErr.Search(context.Background(), podcast.SearchOptions{Query: "query"}); err == nil {
		t.Fatal("Search(transport error) error = nil, want error")
	}

	readErr := podcast.NewClient(podcast.Config{
		BaseURL: "http://example.test",
		Credentials: config.Credentials{
			PodcastIndexAPIKey:    "key",
			PodcastIndexAPISecret: "secret",
		},
		HTTPClient: httpclient.New(httpclient.Options{
			Attempts: 1,
			HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(errorReader{}),
				}, nil
			})},
		}),
	})
	if _, err := readErr.Search(context.Background(), podcast.SearchOptions{Query: "query"}); err == nil {
		t.Fatal("Search(body read error) error = nil, want error")
	}
}

func TestEpisodeTranscriptParsesEdgeBodies(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		wantText    string
		wantErr     bool
	}{
		{
			name:        "vtt without trailing newline",
			contentType: "text/vtt",
			body:        "WEBVTT\n\nfirst cue\n00:00:01 --> 00:00:02\nsecond line\n\nthird cue",
			wantText:    "second line\nthird cue",
		},
		{
			name:        "timing only block",
			contentType: "text/vtt",
			body:        "00:00:01 --> 00:00:02\nonly cue",
			wantText:    "only cue",
		},
		{
			name:        "invalid json",
			contentType: "application/json",
			body:        "{",
			wantErr:     true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/episodes/byguid":
					w.Header().Set("Content-Type", "application/json")
					payload := `{"status":"true","episode":{"id":9001,"feedId":101,` +
						`"guid":"episode-17","transcripts":[{"url":"` + server.URL +
						`/transcript","type":"` + tt.contentType + `","language":"fr"}]}}`
					_, _ = io.WriteString(w, payload)
				case "/transcript":
					w.Header().Set("Content-Type", tt.contentType)
					_, _ = io.WriteString(w, tt.body)
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			client := podcast.NewClient(podcast.Config{
				BaseURL: server.URL,
				Credentials: config.Credentials{
					PodcastIndexAPIKey:    "key",
					PodcastIndexAPISecret: "secret",
				},
				TranscriptHTTPClient: server.Client(),
				TranscriptPolicy:     egress.TestPolicy(),
			})
			document, err := client.EpisodeTranscript(context.Background(), podcast.TranscriptRequest{
				FeedID:      101,
				EpisodeGUID: "episode-17",
			})
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "parse json transcript") {
					t.Fatalf("EpisodeTranscript() error = %v, want parse json transcript", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("EpisodeTranscript() error = %v, want nil", err)
			}
			if document.Text != tt.wantText {
				t.Fatalf("EpisodeTranscript() text = %q, want %q", document.Text, tt.wantText)
			}
		})
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }
