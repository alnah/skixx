package httpdownload_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/egress"
	"github.com/alnah/skixx/internal/httpdownload"
)

// Retry contract: Options carries Attempts, RetryBase, and RetryMax. Attempts
// is the total number of tries, so zero and one both mean a single attempt.
// Retryable statuses and transient network errors are retried; Retry-After is
// honored; exhaustion reports the last status, and a rejected status never
// writes to the destination.

func TestDownloadRetriesTransientHTTPStatuses(t *testing.T) {
	statuses := []int{
		http.StatusRequestTimeout,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout,
	}

	for _, status := range statuses {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var hits atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if hits.Add(1) == 1 {
					w.WriteHeader(status)
					return
				}
				w.Header().Set("Content-Type", "text/plain")
				writeHTTPBody(t, w, "retried body")
			}))
			defer server.Close()

			downloader := newRetryDownloader(server.Client(), httpdownload.Options{
				Attempts:  2,
				RetryBase: time.Millisecond,
				RetryMax:  2 * time.Millisecond,
			})
			got, err := downloader.Download(context.Background(), httpdownload.Request{
				URL:     server.URL,
				Timeout: 5 * time.Second,
			})
			if err != nil {
				t.Fatalf("Download(status %d then 200) error = %v, want nil", status, err)
			}
			if string(got.Bytes) != "retried body" {
				t.Fatalf("Download(status %d then 200) body = %q, want retried body", status, got.Bytes)
			}
			if hits.Load() != 2 {
				t.Fatalf("Download(status %d then 200) hits = %d, want 2", status, hits.Load())
			}
		})
	}
}

func TestDownloadRetriesTransientNetworkErrors(t *testing.T) {
	transport := &flakyRetryTransport{
		failures: 1,
		err:      &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET},
	}
	downloader := newRetryDownloader(&http.Client{Transport: transport}, httpdownload.Options{
		Attempts:  2,
		RetryBase: time.Millisecond,
		RetryMax:  2 * time.Millisecond,
	})

	got, err := downloader.Download(context.Background(), httpdownload.Request{
		URL:     "https://example.test/file",
		Timeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("Download(ECONNRESET then 200) error = %v, want nil", err)
	}
	if string(got.Bytes) != "retried body" {
		t.Fatalf("Download(ECONNRESET then 200) body = %q, want retried body", got.Bytes)
	}
	if transport.hits.Load() != 2 {
		t.Fatalf("Download(ECONNRESET then 200) hits = %d, want 2", transport.hits.Load())
	}
}

func TestDownloadStopsAfterExactAttemptsOnPersistentStatus(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	downloader := newRetryDownloader(server.Client(), httpdownload.Options{
		Attempts:  3,
		RetryBase: time.Millisecond,
		RetryMax:  2 * time.Millisecond,
	})
	_, err := downloader.Download(context.Background(), httpdownload.Request{
		URL:     server.URL,
		Timeout: 5 * time.Second,
	})
	if !errors.Is(err, httpdownload.ErrHTTPStatus) {
		t.Fatalf("Download(persistent 503) error = %v, want ErrHTTPStatus", err)
	}
	if hits.Load() != 3 {
		t.Fatalf("Download(persistent 503) hits = %d, want exactly 3 attempts", hits.Load())
	}
}

func TestDownloadDoesNotRetryPermanentHTTPStatus(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		http.Error(w, "gone", http.StatusNotFound)
	}))
	defer server.Close()

	downloader := newRetryDownloader(server.Client(), httpdownload.Options{
		Attempts:  3,
		RetryBase: time.Millisecond,
		RetryMax:  2 * time.Millisecond,
	})
	_, err := downloader.Download(context.Background(), httpdownload.Request{
		URL:     server.URL,
		Timeout: 5 * time.Second,
	})
	if !errors.Is(err, httpdownload.ErrHTTPStatus) {
		t.Fatalf("Download(HTTP 404) error = %v, want ErrHTTPStatus", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("Download(HTTP 404) hits = %d, want 1", hits.Load())
	}
}

func TestDownloadWithoutRetriesUsesSingleAttempt(t *testing.T) {
	for _, attempts := range []int{0, 1} {
		t.Run(strconv.Itoa(attempts), func(t *testing.T) {
			var hits atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits.Add(1)
				w.WriteHeader(http.StatusInternalServerError)
			}))
			defer server.Close()

			downloader := newRetryDownloader(server.Client(), httpdownload.Options{Attempts: attempts})
			_, err := downloader.Download(context.Background(), httpdownload.Request{
				URL:     server.URL,
				Timeout: 5 * time.Second,
			})
			if !errors.Is(err, httpdownload.ErrHTTPStatus) {
				t.Fatalf("Download(attempts %d) error = %v, want ErrHTTPStatus", attempts, err)
			}
			if hits.Load() != 1 {
				t.Fatalf("Download(attempts %d) hits = %d, want 1", attempts, hits.Load())
			}
		})
	}
}

func TestDownloadToWriterLeavesNoPartialBodyAfterExhaustedRetries(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusServiceUnavailable)
		writeHTTPBody(t, w, "partial payload")
	}))
	defer server.Close()

	downloader := newRetryDownloader(server.Client(), httpdownload.Options{
		Attempts:  2,
		RetryBase: time.Millisecond,
		RetryMax:  2 * time.Millisecond,
	})
	var destination bytes.Buffer
	_, err := downloader.DownloadToWriter(
		context.Background(),
		httpdownload.Request{URL: server.URL, Timeout: 5 * time.Second},
		&destination,
	)
	if !errors.Is(err, httpdownload.ErrHTTPStatus) {
		t.Fatalf("DownloadToWriter(persistent 503) error = %v, want ErrHTTPStatus", err)
	}
	if hits.Load() != 2 {
		t.Fatalf("DownloadToWriter(persistent 503) hits = %d, want exactly 2 attempts", hits.Load())
	}
	if destination.Len() != 0 {
		t.Fatalf("DownloadToWriter(persistent 503) wrote %d bytes, want 0", destination.Len())
	}
}

func TestDownloadHonorsRetryAfterHeader(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		writeHTTPBody(t, w, "retried body")
	}))
	defer server.Close()

	downloader := newRetryDownloader(server.Client(), httpdownload.Options{
		Attempts:  2,
		RetryBase: time.Millisecond,
		RetryMax:  2 * time.Millisecond,
	})
	start := time.Now()
	got, err := downloader.Download(context.Background(), httpdownload.Request{
		URL:     server.URL,
		Timeout: 5 * time.Second,
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Download(429 Retry-After then 200) error = %v, want nil", err)
	}
	if string(got.Bytes) != "retried body" {
		t.Fatalf("Download(429 Retry-After then 200) body = %q, want retried body", got.Bytes)
	}
	if hits.Load() != 2 {
		t.Fatalf("Download(429 Retry-After then 200) hits = %d, want 2", hits.Load())
	}
	if elapsed < 900*time.Millisecond {
		t.Fatalf("Download(429 Retry-After 1s) elapsed = %s, want at least 900ms", elapsed)
	}
}

func TestDownloadRetriesDoNotBypassEgressGuard(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	_, err := httpdownload.New(httpdownload.Options{
		Attempts: 3, RetryBase: time.Millisecond, RetryMax: 2 * time.Millisecond,
	}).Download(context.Background(), httpdownload.Request{URL: server.URL, Timeout: 5 * time.Second})
	if !errors.Is(err, egress.ErrBlockedDestination) {
		t.Fatalf("Download(loopback with retries) error = %v, want ErrBlockedDestination", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("Download(loopback with retries) hits = %d, want 0", hits.Load())
	}
}

func newRetryDownloader(client *http.Client, options httpdownload.Options) *httpdownload.Downloader {
	options.HTTPClient = client
	options.Policy = egress.TestPolicy()
	return httpdownload.New(options)
}

type flakyRetryTransport struct {
	failures int32
	err      error
	hits     atomic.Int32
}

func (transport *flakyRetryTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if transport.hits.Add(1) <= transport.failures {
		return nil, transport.err
	}

	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/plain"}},
		Body:       io.NopCloser(strings.NewReader("retried body")),
		Request:    request,
	}, nil
}
