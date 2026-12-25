package browser

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/alnah/skixx/internal/egress"
)

func TestResponseMetadataProbeBlocksIPv4LoopbackWithoutRequest(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	_, err := probeResponseMetadata(context.Background(), server.URL, nil)
	if !errors.Is(err, egress.ErrBlockedDestination) {
		t.Fatalf("ResponseMetadata(IPv4 loopback) error = %v, want ErrBlockedDestination", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("ResponseMetadata(IPv4 loopback) server hits = %d, want 0", hits.Load())
	}
}

func TestResponseMetadataProbeBlocksIPv6LoopbackWithoutRequest(t *testing.T) {
	var hits atomic.Int64
	server := newBrowserIPv6LoopbackServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	_, err := probeResponseMetadata(context.Background(), server.URL, nil)
	if !errors.Is(err, egress.ErrBlockedDestination) {
		t.Fatalf("ResponseMetadata(IPv6 loopback) error = %v, want ErrBlockedDestination", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("ResponseMetadata(IPv6 loopback) server hits = %d, want 0", hits.Load())
	}
}

func TestResponseMetadataProbeLoopbackHonorsCanceledContext(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := probeResponseMetadata(ctx, server.URL, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("ResponseMetadata(canceled loopback) error = %v, want context.Canceled", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("ResponseMetadata(canceled loopback) server hits = %d, want 0", hits.Load())
	}
}

func TestResponseMetadataProbeTestPolicyAllowsLoopbackProbe(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer server.Close()

	metadata, err := probeResponseMetadata(context.Background(), server.URL, egress.TestPolicy())
	if err != nil {
		t.Fatalf("ResponseMetadata(TestPolicy loopback) error = %v, want nil", err)
	}
	if metadata.Status != http.StatusAccepted {
		t.Fatalf("ResponseMetadata(TestPolicy loopback) status = %d, want %d", metadata.Status, http.StatusAccepted)
	}
	if hits.Load() != 1 {
		t.Fatalf("ResponseMetadata(TestPolicy loopback) server hits = %d, want 1", hits.Load())
	}
}

func newBrowserIPv6LoopbackServer(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp6", "[::1]:0")
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	server := httptest.NewUnstartedServer(handler)
	server.Listener = listener
	server.Start()
	return server
}
