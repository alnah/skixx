package egress

import (
	"context"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"testing"
	"time"
)

func TestDefaultPolicyAllowsPublicDestinations(t *testing.T) {
	policy := DefaultPolicy()
	resolver := &fakeResolver{addrs: []netip.Addr{netip.MustParseAddr("93.184.216.34")}}
	policy.Resolver = resolver

	if _, err := policy.ValidateURL(context.Background(), "https://example.test/page"); err != nil {
		t.Fatalf("ValidateURL(public host) error = %v, want nil", err)
	}
	if resolver.calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", resolver.calls)
	}
	if _, err := policy.ValidateURL(context.Background(), "http://93.184.216.34/"); err != nil {
		t.Fatalf("ValidateURL(public IP) error = %v, want nil", err)
	}
	if err := policy.ValidateHost(context.Background(), "93.184.216.34"); err != nil {
		t.Fatalf("ValidateHost(public IP) error = %v, want nil", err)
	}
}

func TestPolicyRejectsSchemesUserinfoAndMissingHost(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want error
	}{
		{name: "file scheme", url: "file:///etc/passwd", want: ErrBlockedDestination},
		{name: "ftp scheme", url: "ftp://example.org/file", want: ErrBlockedDestination},
		{name: "empty scheme", url: "", want: ErrBlockedDestination},
		//nolint:gosec // G101: controlled fixture intentionally exercises userinfo rejection.
		{name: "userinfo", url: "http://user:pass@example.org/", want: ErrBlockedDestination},
		{name: "missing host", url: "http:///missing-host", want: ErrBlockedDestination},
		{name: "malformed URL", url: "http://[::1", want: ErrInvalidDestination},
		{name: "invalid port", url: "http://example.org:99999/", want: ErrInvalidDestination},
	}

	policy := DefaultPolicy()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := policy.ValidateURL(context.Background(), tt.url)
			if !errors.Is(err, tt.want) {
				t.Fatalf("ValidateURL(%q) error = %v, want %v", tt.url, err, tt.want)
			}
		})
	}
}

func TestPolicyRejectsForbiddenAddresses(t *testing.T) {
	tests := []struct {
		name string
		url  string
	}{
		{name: "IPv4 loopback", url: "http://127.0.0.1/"},
		{name: "IPv6 loopback", url: "http://[::1]/"},
		{name: "IPv4 private 10", url: "http://10.0.0.1/"},
		{name: "IPv4 private 172", url: "http://172.16.0.1/"},
		{name: "IPv4 private 192", url: "http://192.168.0.1/"},
		{name: "IPv4 link local metadata", url: "http://169.254.169.254/latest/meta-data/"},
		{name: "IPv6 link local", url: "http://[fe80::1]/"},
		{name: "IPv6 ULA", url: "http://[fd00::1]/"},
		{name: "CGNAT", url: "http://100.64.0.1/"},
		{name: "IPv4 broadcast", url: "http://255.255.255.255/"},
		{name: "IPv4 multicast", url: "http://224.0.0.1/"},
		{name: "IPv6 multicast", url: "http://[ff02::1]/"},
		{name: "IPv4-mapped IPv6 loopback", url: "http://[::ffff:127.0.0.1]/"},
		{name: "IPv4-mapped IPv6 private", url: "http://[::ffff:10.0.0.1]/"},
		{name: "NAT64", url: "http://[64:ff9b::7f00:1]/"},
		{name: "NAT64 local use", url: "http://[64:ff9b:1::7f00:1]/"},
		{name: "IPv6 documentation", url: "http://[2001:db8::1]/"},
		{name: "IPv6 documentation 3fff", url: "http://[3fff::1]/"},
	}

	policy := DefaultPolicy()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := policy.ValidateURL(context.Background(), tt.url)
			if !errors.Is(err, ErrBlockedDestination) {
				t.Fatalf("ValidateURL(%q) error = %v, want ErrBlockedDestination", tt.url, err)
			}
		})
	}
}

func TestPolicyRejectsHostnameResolvingToPrivateAddress(t *testing.T) {
	policy := DefaultPolicy()
	resolver := &fakeResolver{addrs: []netip.Addr{
		netip.MustParseAddr("93.184.216.34"),
		netip.MustParseAddr("10.0.0.1"),
	}}
	policy.Resolver = resolver

	_, err := policy.ValidateURL(context.Background(), "https://mixed.test/")
	if !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("ValidateURL(mixed resolution) error = %v, want ErrBlockedDestination", err)
	}
	if resolver.calls != 1 {
		t.Fatalf("resolver calls = %d, want 1", resolver.calls)
	}
}

func TestPolicyHostAllowlist(t *testing.T) {
	policy := DefaultPolicy()
	policy.AllowHosts = []string{"Example.ORG."}
	resolver := &fakeResolver{addrs: []netip.Addr{netip.MustParseAddr("93.184.216.34")}}
	policy.Resolver = resolver

	if _, err := policy.ValidateURL(context.Background(), "https://example.org/page"); err != nil {
		t.Fatalf("ValidateURL(allowed host) error = %v, want nil", err)
	}
	blockedURL := "https://other.org/page"
	if _, err := policy.ValidateURL(context.Background(), blockedURL); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("ValidateURL(blocked host) error = %v, want ErrBlockedDestination", err)
	}
}

func TestPolicyPorts(t *testing.T) {
	resolver := &fakeResolver{addrs: []netip.Addr{netip.MustParseAddr("93.184.216.34")}}
	policy := DefaultPolicy()
	policy.Resolver = resolver

	allowedURLs := []string{
		"http://example.test/",
		"https://example.test/",
		"http://example.test:80/",
		"https://example.test:443/",
	}
	for _, url := range allowedURLs {
		if _, err := policy.ValidateURL(context.Background(), url); err != nil {
			t.Fatalf("ValidateURL(%q) error = %v, want nil", url, err)
		}
	}
	blockedPort := "http://example.test:22/"
	if _, err := policy.ValidateURL(context.Background(), blockedPort); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("ValidateURL(port 22) error = %v, want ErrBlockedDestination", err)
	}

	custom := DefaultPolicy()
	custom.AllowPorts = []int{8080}
	custom.Resolver = resolver
	if _, err := custom.ValidateURL(context.Background(), "http://example.test:8080/"); err != nil {
		t.Fatalf("ValidateURL(custom port) error = %v, want nil", err)
	}
}

func TestPolicyValidateHostAllowAll(t *testing.T) {
	policy := TestPolicy()
	if err := policy.ValidateHost(context.Background(), "127.0.0.1"); err != nil {
		t.Fatalf("ValidateHost(TestPolicy) error = %v", err)
	}
	if err := policy.ValidateHost(context.Background(), ""); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("ValidateHost(empty TestPolicy) error = %v, want ErrBlockedDestination", err)
	}
}

func TestPolicyContextPriority(t *testing.T) {
	policy := DefaultPolicy()
	resolver := &fakeResolver{}
	policy.Resolver = resolver

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := policy.ValidateURL(ctx, "http://10.0.0.1/"); !errors.Is(err, context.Canceled) {
		t.Fatalf("ValidateURL(canceled) error = %v, want context.Canceled", err)
	}
	if resolver.calls != 0 {
		t.Fatalf("resolver calls = %d, want 0 on canceled context", resolver.calls)
	}
}

func TestTestPolicyAllowsLoopbackForFixtures(t *testing.T) {
	policy := TestPolicy()
	if _, err := policy.ValidateURL(context.Background(), "http://127.0.0.1:45678/"); err != nil {
		t.Fatalf("ValidateURL(TestPolicy loopback) error = %v, want nil", err)
	}
	if _, err := policy.ValidateURL(context.Background(), "http://10.0.0.1:45678/"); err != nil {
		t.Fatalf("ValidateURL(TestPolicy private) error = %v, want nil", err)
	}
}

func TestGuardTransportValidatesBeforeBase(t *testing.T) {
	base := &fakeRoundTripper{}
	transport := GuardTransport{Base: base, Policy: *TestPolicy()}

	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://93.184.216.34/", nil)
	if err != nil {
		t.Fatalf("NewRequest(allowed) error = %v", err)
	}
	response, err := transport.RoundTrip(request)
	if err != nil {
		t.Fatalf("RoundTrip(allowed) error = %v, want nil", err)
	}
	_ = response.Body.Close()
	if base.calls != 1 {
		t.Fatalf("base calls = %d, want 1", base.calls)
	}

	blocked, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "file:///etc/passwd", nil)
	if err != nil {
		t.Fatalf("NewRequest(blocked) error = %v", err)
	}
	roundTripResponse, roundTripErr := transport.RoundTrip(blocked)
	if !errors.Is(roundTripErr, ErrBlockedDestination) {
		t.Fatalf("RoundTrip(blocked) error = %v, want ErrBlockedDestination", roundTripErr)
	}
	if roundTripResponse != nil {
		_ = roundTripResponse.Body.Close()
	}
	if base.calls != 1 {
		t.Fatalf("base calls after blocked request = %d, want 1", base.calls)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	canceled, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://93.184.216.34/", nil)
	if err != nil {
		t.Fatalf("NewRequest(canceled) error = %v", err)
	}
	roundTripResponse, roundTripErr = transport.RoundTrip(canceled)
	if !errors.Is(roundTripErr, context.Canceled) {
		t.Fatalf("RoundTrip(canceled) error = %v, want context.Canceled", roundTripErr)
	}
	if roundTripResponse != nil {
		_ = roundTripResponse.Body.Close()
	}
	if base.calls != 1 {
		t.Fatalf("base calls after canceled request = %d, want 1", base.calls)
	}
}

type fakeResolver struct {
	addrs []netip.Addr
	err   error
	calls int
}

func (resolver *fakeResolver) LookupNetIP(ctx context.Context, _, _ string) ([]netip.Addr, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	resolver.calls++
	if resolver.err != nil {
		return nil, resolver.err
	}
	return resolver.addrs, nil
}

type fakeRoundTripper struct {
	calls int
}

func (transport *fakeRoundTripper) RoundTrip(*http.Request) (*http.Response, error) {
	transport.calls++
	return &http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody, Header: make(http.Header)}, nil
}

func TestPolicyValidateHostFailures(t *testing.T) {
	policy := DefaultPolicy()
	if err := policy.ValidateHost(context.Background(), ""); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("ValidateHost(empty) error = %v, want ErrBlockedDestination", err)
	}

	policy.Resolver = &fakeResolver{err: errors.New("dns unavailable")}
	if err := policy.ValidateHost(context.Background(), "broken.test"); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("ValidateHost(resolver error) error = %v, want ErrBlockedDestination", err)
	}

	policy.Resolver = &fakeResolver{}
	if err := policy.ValidateHost(context.Background(), "empty.test"); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("ValidateHost(no addresses) error = %v, want ErrBlockedDestination", err)
	}

	policy.Resolver = &fakeResolver{addrs: []netip.Addr{netip.MustParseAddr("10.0.0.1")}}
	if err := policy.ValidateHost(context.Background(), "private.test"); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("ValidateHost(private resolution) error = %v, want ErrBlockedDestination", err)
	}
}

func TestPolicyDefaultsPortsWhenAllowPortsIsEmpty(t *testing.T) {
	policy := Policy{Resolver: &fakeResolver{addrs: []netip.Addr{netip.MustParseAddr("93.184.216.34")}}}
	if _, err := policy.ValidateURL(context.Background(), "https://example.test/"); err != nil {
		t.Fatalf("ValidateURL(default ports) error = %v, want nil", err)
	}
}

func TestPolicyOrDefault(t *testing.T) {
	if policy := PolicyOrDefault(nil); len(policy.AllowPorts) != 2 || policy.Resolver == nil {
		t.Fatalf("PolicyOrDefault(nil) = %#v, want default policy", policy)
	}

	custom := DefaultPolicy()
	custom.AllowHosts = []string{"example.org"}
	if policy := PolicyOrDefault(&custom); len(policy.AllowHosts) != 1 || policy.AllowHosts[0] != "example.org" {
		t.Fatalf("PolicyOrDefault(custom) = %#v, want custom policy", policy)
	}
}

func TestGuardedClientPreservesClientSettings(t *testing.T) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar.New() error = %v", err)
	}
	baseTransport := &fakeRoundTripper{}
	redirectErr := errors.New("redirect stopped")
	base := &http.Client{
		Transport: baseTransport,
		Timeout:   3 * time.Second,
		Jar:       jar,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return redirectErr
		},
	}

	client := GuardedClient(base, DefaultPolicy())
	if client == base {
		t.Fatal("GuardedClient() returned original client, want copy")
	}
	if client.Timeout != base.Timeout || client.Jar != base.Jar {
		t.Fatalf("GuardedClient() lost client settings: %#v", client)
	}
	guarded, ok := client.Transport.(GuardTransport)
	if !ok || guarded.Base != baseTransport {
		t.Fatalf("GuardedClient() transport = %#v, want GuardTransport over base", client.Transport)
	}
	request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://93.184.216.34/", nil)
	if err != nil {
		t.Fatalf("NewRequest() error = %v", err)
	}
	if err := client.CheckRedirect(request, nil); !errors.Is(err, redirectErr) {
		t.Fatalf("GuardedClient() CheckRedirect error = %v, want preserved function", err)
	}
	if base.Transport != baseTransport {
		t.Fatal("GuardedClient() mutated base transport")
	}
}

func TestGuardedClientUsesDefaultClientWhenNil(t *testing.T) {
	client := GuardedClient(nil, DefaultPolicy())
	if client == nil {
		t.Fatal("GuardedClient(nil) = nil, want client")
		return
	}
	guarded, ok := client.Transport.(GuardTransport)
	if !ok || guarded.Base != http.DefaultTransport {
		t.Fatalf("GuardedClient(nil) transport = %#v, want default transport", client.Transport)
	}
}
