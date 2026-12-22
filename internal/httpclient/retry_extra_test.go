package httpclient

import (
	"net/http"
	"testing"
	"time"
)

func TestRetryPolicyHelpersCoverBoundaries(t *testing.T) {
	policy := retryPolicy{
		attempts: 3,
		base:     time.Second,
		factor:   2,
		max:      3 * time.Second,
	}
	if delay := policy.delay(0, 500*time.Millisecond); delay != 500*time.Millisecond {
		t.Fatalf("delay(retry-after) = %s, want 500ms", delay)
	}
	if delay := policy.delay(1, -1); delay != 2*time.Second {
		t.Fatalf("delay(backoff) = %s, want 2s", delay)
	}
	policy.jitter = func(time.Duration) time.Duration { return time.Second }
	if delay := policy.delay(0, -1); delay != time.Second {
		t.Fatalf("delay(jitter) = %s, want 1s", delay)
	}
	if delay := policy.backoff(3); delay != 3*time.Second {
		t.Fatalf("backoff(max) = %s, want 3s", delay)
	}

	for _, resp := range []*http.Response{nil, {Body: nil}, {Body: http.NoBody}} {
		policy.closeRetryBody(resp)
	}
	if got := retryAfterDelay(nil); got != -1 {
		t.Fatalf("retryAfterDelay(nil) = %s, want -1", got)
	}
	if got := retryAfterDelay(&http.Response{Header: http.Header{}}); got != -1 {
		t.Fatalf("retryAfterDelay(empty) = %s, want -1", got)
	}
	if got := retryAfterDelay(&http.Response{Header: http.Header{"Retry-After": []string{"-1"}}}); got != 0 {
		t.Fatalf("retryAfterDelay(negative) = %s, want 0", got)
	}
	if got := retryAfterDelay(&http.Response{Header: http.Header{"Retry-After": []string{"invalid"}}}); got != -1 {
		t.Fatalf("retryAfterDelay(invalid) = %s, want -1", got)
	}
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
	if got := retryAfterDelay(&http.Response{Header: http.Header{"Retry-After": []string{past}}}); got != 0 {
		t.Fatalf("retryAfterDelay(past date) = %s, want 0", got)
	}
	future := time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)
	if got := retryAfterDelay(&http.Response{Header: http.Header{"Retry-After": []string{future}}}); got <= 0 {
		t.Fatalf("retryAfterDelay(future date) = %s, want positive", got)
	}

	if got := defaultJitter(0); got != 0 {
		t.Fatalf("defaultJitter(0) = %s, want 0", got)
	}
	if got := defaultJitter(time.Nanosecond); got != time.Nanosecond {
		t.Fatalf("defaultJitter(ns) = %s, want ns", got)
	}
	if isRetryableError(http.ErrServerClosed) {
		t.Fatal("isRetryableError(non-net) = true, want false")
	}
}
