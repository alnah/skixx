package httpclient_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/httpclient"
)

func TestRetryAfterHeaderBoundaries(t *testing.T) {
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
	future := time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)
	tests := []struct {
		name       string
		header     string
		wantDelay  time.Duration
		futureDate bool
	}{
		{name: "negative seconds", header: "-1", wantDelay: 0},
		{name: "invalid value falls back to backoff", header: "invalid", wantDelay: 10 * time.Millisecond},
		{name: "past date", header: past, wantDelay: 0},
		{name: "future date", header: future, futureDate: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sleeper := newFakeSleeper()
			transport := newSequenceTransport(
				retryAfterResponse(tt.header),
				response(http.StatusOK, "ok"),
			)
			client := httpclient.New(httpclient.Options{
				HTTPClient:  &http.Client{Transport: transport},
				Attempts:    2,
				RetryBase:   10 * time.Millisecond,
				RetryFactor: 2,
				RetryMax:    time.Second,
				Jitter:      httpclient.NoJitter,
				Sleeper:     sleeper,
			})
			resp, err := client.Do(newGETRequest(t, "https://api.example.test/retry-after"))
			if err != nil {
				t.Fatalf("Do() error = %v, want nil", err)
			}
			if closeErr := resp.Body.Close(); closeErr != nil {
				t.Fatalf("close response body: %v", closeErr)
			}

			delays := sleeper.delays()
			if len(delays) != 1 {
				t.Fatalf("retry delays = %v, want one delay", delays)
			}
			if tt.futureDate {
				if delays[0] <= 0 {
					t.Fatalf("future date delay = %s, want positive", delays[0])
				}
				return
			}
			if delays[0] != tt.wantDelay {
				t.Fatalf("retry delay = %s, want %s", delays[0], tt.wantDelay)
			}
		})
	}
}

func TestDoDoesNotRetryNonRetryableError(t *testing.T) {
	sleeper := newFakeSleeper()
	transport := newSequenceTransport(http.ErrServerClosed)
	client := newDeterministicClient(transport, sleeper)
	resp, err := client.Do(newGETRequest(t, "https://api.example.test/fail"))
	if resp != nil {
		if closeErr := resp.Body.Close(); closeErr != nil {
			t.Fatalf("close response body: %v", closeErr)
		}
	}
	if err == nil {
		t.Fatal("Do() error = nil, want non-retryable error")
	}
	if transport.calls() != 1 {
		t.Fatalf("round trips = %d, want 1", transport.calls())
	}
	assertRetryDelays(t, sleeper, nil)
}
