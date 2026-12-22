package cli

import (
	"context"
	"strings"
	"testing"
)

func TestServeEgressProxyReportsListenError(t *testing.T) {
	t.Setenv("SKIXX_EGRESS_LISTEN", "127.0.0.1:99999")
	t.Setenv("SKIXX_CDP_RELAY_TARGET", "")

	//nolint:staticcheck // Verify the defensive nil-context fallback.
	err := serveEgressProxy(nil)
	if err == nil || !strings.Contains(err.Error(), "serve egress proxy") {
		t.Fatalf("serveEgressProxy() error = %v, want listen failure", err)
	}
}

func TestServeEgressProxyStopsOnCanceledContext(t *testing.T) {
	t.Setenv("SKIXX_EGRESS_LISTEN", "127.0.0.1:0")
	t.Setenv("SKIXX_CDP_RELAY_TARGET", "")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := serveEgressProxy(ctx); err != nil {
		t.Fatalf("serveEgressProxy(canceled) error = %v, want nil", err)
	}
}

func TestServeEgressProxyReportsRelayListenError(t *testing.T) {
	t.Setenv("SKIXX_EGRESS_LISTEN", "127.0.0.1:0")
	t.Setenv("SKIXX_CDP_RELAY_TARGET", "127.0.0.1:9222")
	t.Setenv("SKIXX_CDP_RELAY_LISTEN", "127.0.0.1:99999")

	err := serveEgressProxy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "listen cdp relay") {
		t.Fatalf("serveEgressProxy(relay error) error = %v, want relay listen failure", err)
	}
}

func TestServeEgressProxyReportsRelayServeError(t *testing.T) {
	t.Setenv("SKIXX_EGRESS_LISTEN", "127.0.0.1:0")
	t.Setenv("SKIXX_CDP_RELAY_TARGET", "invalid-target")
	t.Setenv("SKIXX_CDP_RELAY_LISTEN", "127.0.0.1:0")

	err := serveEgressProxy(context.Background())
	if err == nil || !strings.Contains(err.Error(), "cdp relay target") {
		t.Fatalf("serveEgressProxy(relay target) error = %v, want relay target failure", err)
	}
}
