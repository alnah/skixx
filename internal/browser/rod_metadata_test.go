package browser

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alnah/skixx/internal/egress"
)

func TestResponseMetadataProbeUsesBoundedHTTPProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("metadata method = %s, want GET", r.Method)
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Probe", "ok")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "metadata body is intentionally ignored")
	}))
	defer server.Close()

	got, err := probeResponseMetadata(
		context.Background(),
		server.URL+"/probe",
		egress.TestPolicy(),
	)
	if err != nil {
		t.Fatalf("probeResponseMetadata() error = %v, want nil", err)
	}
	if got.URL != server.URL+"/probe" {
		t.Fatalf("metadata URL = %q, want probe URL", got.URL)
	}
	if got.Status != http.StatusAccepted {
		t.Fatalf("metadata status = %d, want %d", got.Status, http.StatusAccepted)
	}
	if got.ContentType != "text/plain; charset=utf-8" {
		t.Fatalf("metadata content type = %q, want text/plain", got.ContentType)
	}
	if values := got.Headers["X-Probe"]; len(values) != 1 || values[0] != "ok" {
		t.Fatalf("metadata headers = %#v, want X-Probe", got.Headers)
	}
}

func TestResponseMetadataProbeReportsRequestErrors(t *testing.T) {
	_, err := probeResponseMetadata(context.Background(), "http://[::1", nil)
	if err == nil {
		t.Fatal("probeResponseMetadata(invalid URL) error = nil, want error")
	}
}
