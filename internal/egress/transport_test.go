package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"sync"
	"testing"
)

type scriptedResolver struct {
	answers [][]netip.Addr
	calls   int
}

func (resolver *scriptedResolver) LookupNetIP(ctx context.Context, _, _ string) ([]netip.Addr, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resolver.calls++
	index := resolver.calls - 1
	if index >= len(resolver.answers) {
		index = len(resolver.answers) - 1
	}
	return resolver.answers[index], nil
}

func TestGuardedClientRejectsDNSRebindingAtDial(t *testing.T) {
	resolver := &scriptedResolver{answers: [][]netip.Addr{
		{netip.MustParseAddr("93.184.216.34")},
		{netip.MustParseAddr("127.0.0.1")},
	}}
	policy := DefaultPolicy()
	policy.Resolver = resolver

	var mu sync.Mutex
	var dials []string
	base := &http.Transport{
		DialContext: func(_ context.Context, _, address string) (net.Conn, error) {
			mu.Lock()
			dials = append(dials, address)
			mu.Unlock()
			return nil, errors.New("unexpected dial")
		},
	}
	client := GuardedClient(&http.Client{Transport: base}, policy)

	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://rebind.test/", nil)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	response, err := client.Do(request)
	if response != nil {
		_ = response.Body.Close()
	}
	if !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("Do() error = %v, want ErrBlockedDestination", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(dials) != 0 {
		t.Fatalf("dial addresses = %v, want none", dials)
	}
	if resolver.calls < 2 {
		t.Fatalf("resolver calls = %d, want validation and dial resolution", resolver.calls)
	}
}

func TestGuardedClientRejectsUnpinnedTransport(t *testing.T) {
	base := &fakeRoundTripper{}
	client := GuardedClient(&http.Client{Transport: base}, DefaultPolicy())

	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://93.184.216.34/", nil)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	response, err := client.Do(request)
	if response != nil {
		_ = response.Body.Close()
	}
	if !errors.Is(err, ErrUnpinnedTransport) {
		t.Fatalf("Do() error = %v, want ErrUnpinnedTransport", err)
	}
	if base.calls != 0 {
		t.Fatalf("base calls = %d, want 0 before rejection", base.calls)
	}
}

func TestGuardedClientDisablesEnvironmentProxy(t *testing.T) {
	base := &http.Transport{Proxy: http.ProxyFromEnvironment}
	client := GuardedClient(&http.Client{Transport: base}, DefaultPolicy())

	guarded, ok := client.Transport.(GuardTransport)
	if !ok {
		t.Fatalf("GuardedClient() transport = %T, want GuardTransport", client.Transport)
	}
	pinned, ok := guarded.pinned.(*http.Transport)
	if !ok {
		t.Fatalf("GuardedClient() pinned transport = %T, want *http.Transport", guarded.pinned)
	}
	if pinned.Proxy != nil {
		t.Fatal("GuardedClient() kept a proxy resolver, want proxy disabled")
	}
	if base.Proxy == nil {
		t.Fatal("GuardedClient() mutated base transport proxy")
	}
}

func TestGuardedClientDialsValidatedAddress(t *testing.T) {
	policy := DefaultPolicy()
	policy.Resolver = &scriptedResolver{answers: [][]netip.Addr{
		{netip.MustParseAddr("93.184.216.34")},
	}}
	dialErr := errors.New("test dial stop")

	var dialAddress string
	base := &http.Transport{
		DialContext: func(_ context.Context, _, address string) (net.Conn, error) {
			dialAddress = address
			return nil, dialErr
		},
	}
	client := GuardedClient(&http.Client{Transport: base}, policy)

	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://example.test/", nil)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	response, err := client.Do(request)
	if response != nil {
		_ = response.Body.Close()
	}
	if !errors.Is(err, dialErr) {
		t.Fatalf("Do() error = %v, want dial error", err)
	}
	if dialAddress != "93.184.216.34:80" {
		t.Fatalf("dial address = %q, want validated IP address", dialAddress)
	}
}

func TestGuardedClientPreservesHostHeaderWhileDialingValidatedAddress(t *testing.T) {
	var hostHeader string
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		hostHeader = request.Host
		writer.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	serverURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatalf("parse server URL: %v", err)
	}
	policy := *TestPolicy()
	policy.Resolver = &scriptedResolver{answers: [][]netip.Addr{
		{netip.MustParseAddr("127.0.0.1")},
	}}
	client := GuardedClient(&http.Client{}, policy)

	target := "http://example.test:" + serverURL.Port() + "/"
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, target, nil)
	if err != nil {
		t.Fatalf("NewRequest(%q) error = %v", target, err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("Do(%q) error = %v", target, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", response.StatusCode)
	}
	wantHost := "example.test:" + serverURL.Port()
	if hostHeader != wantHost {
		t.Fatalf("Host header = %q, want %q", hostHeader, wantHost)
	}
}

func TestValidatedDialContextRejectsMalformedAddress(t *testing.T) {
	dial := validatedDialContext(*TestPolicy(), func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("unexpected dial")
	})
	if _, err := dial(context.Background(), "tcp", "bad-address"); err == nil {
		t.Fatal("validatedDialContext(bad address) error = nil, want error")
	}
}
