package egress

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestGuardTransportFallbackAndPinnedDialBranches(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()

	policy := *TestPolicy()
	transport := GuardTransport{Base: &http.Transport{}, Policy: policy}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, target.URL, nil)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	response, err := transport.RoundTrip(request)
	if err != nil {
		t.Fatalf("GuardTransport.direct RoundTrip() error = %v, want nil", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}

	called := false
	base := roundTripFunc(func(*http.Request) (*http.Response, error) {
		called = true
		return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil
	})
	transport = GuardTransport{Base: base, Policy: policy}
	response, err = transport.RoundTrip(request)
	if err != nil || !called || response.StatusCode != http.StatusNoContent {
		t.Fatalf("GuardTransport.custom RoundTrip() = (%#v, %v, called=%v), want delegated", response, err, called)
	}
	_ = response.Body.Close()

	dial := validatedDialContext(policy, func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("unexpected dial")
	})
	if _, err := dial(context.Background(), "tcp", "bad-address"); err == nil {
		t.Fatal("validatedDialContext(bad address) error = nil, want error")
	}

	selected := &Policy{allowAll: true, Resolver: &fakeResolver{addrs: []netip.Addr{netip.MustParseAddr("127.0.0.1")}}}
	if _, err := selected.ResolveHost(context.Background(), "host"); err != nil {
		t.Fatalf("ResolveHost(allowAll) error = %v, want nil", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}
