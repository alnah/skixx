package httpdownload_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/httpdownload"
)

// Status contract: HTTP 413 means the remote rejected the resource as too
// large and maps to ErrFileTooLarge, while other client errors such as 400
// keep ErrHTTPStatus. Chunked bodies without a usable Content-Length remain
// covered by TestDownloadStopsWhenStreamingBodyExceedsLimit.
func TestDownloadMapsPayloadTooLargeStatusToFileTooLarge(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		want        error
		notExpected error
	}{
		{
			name:        "413 payload too large",
			status:      http.StatusRequestEntityTooLarge,
			want:        httpdownload.ErrFileTooLarge,
			notExpected: httpdownload.ErrHTTPStatus,
		},
		{
			name:        "400 bad request",
			status:      http.StatusBadRequest,
			want:        httpdownload.ErrHTTPStatus,
			notExpected: httpdownload.ErrFileTooLarge,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var hits int
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits++
				http.Error(w, "rejected", tt.status)
			}))
			defer server.Close()

			_, err := newTestDownloader(server.Client()).Download(context.Background(), httpdownload.Request{
				URL:      server.URL,
				MaxBytes: 1024,
				Timeout:  time.Second,
			})
			if !errors.Is(err, tt.want) {
				t.Fatalf("Download(HTTP %d) error = %v, want %v", tt.status, err, tt.want)
			}
			if errors.Is(err, tt.notExpected) {
				t.Fatalf("Download(HTTP %d) error = %v, must not match %v", tt.status, err, tt.notExpected)
			}
			if hits != 1 {
				t.Fatalf("Download(HTTP %d) hits = %d, want 1", tt.status, hits)
			}
		})
	}
}
