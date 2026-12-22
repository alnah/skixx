package egress

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

const pinnedDialTimeout = 30 * time.Second

// GuardTransport validates every HTTP request, including redirect hops.
// GuardedClient pins dialing to the addresses already validated by the egress
// policy and rejects a base transport that cannot be pinned. TestPolicy keeps
// deterministic fake transports usable in fixtures.
type GuardTransport struct {
	Base   http.RoundTripper
	Policy Policy
	pinned http.RoundTripper
}

// RoundTrip validates the request destination before delegating to Base.
func (transport GuardTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if _, err := transport.Policy.ValidateURL(request.Context(), request.URL.String()); err != nil {
		return nil, err
	}
	roundTripper, err := transport.roundTripper()
	if err != nil {
		return nil, err
	}
	return roundTripper.RoundTrip(request)
}

func (transport GuardTransport) roundTripper() (http.RoundTripper, error) {
	if transport.pinned != nil {
		return transport.pinned, nil
	}
	base := transport.Base
	if base == nil {
		base = http.DefaultTransport
	}
	if httpTransport, ok := base.(*http.Transport); ok {
		return pinnedTransport(httpTransport, transport.Policy), nil
	}
	if transport.Policy.allowAll {
		return base, nil
	}
	return nil, fmt.Errorf("%w: %T", ErrUnpinnedTransport, base)
}

// GuardedClient copies base, preserves its settings, and guards its transport.
func GuardedClient(base *http.Client, policy Policy) *http.Client {
	if base == nil {
		base = http.DefaultClient
	}
	client := *base
	transport := client.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	guarded := GuardTransport{Base: transport, Policy: policy}
	if httpTransport, ok := transport.(*http.Transport); ok {
		guarded.pinned = pinnedTransport(httpTransport, policy)
	}
	client.Transport = guarded
	return &client
}

// pinnedTransport clones an HTTP transport and pins dialing to addresses
// validated by the egress policy. Proxying, including HTTP_PROXY and
// HTTPS_PROXY, and custom TLS dialers stay disabled because both would resolve
// the destination outside the policy check.
func pinnedTransport(base *http.Transport, policy Policy) *http.Transport {
	pinned := base.Clone()
	pinned.Proxy = nil
	pinned.DialTLSContext = nil
	//nolint:staticcheck // The deprecated fields can bypass destination pinning when cloned.
	pinned.DialTLS = nil
	//nolint:staticcheck // The deprecated dialer can bypass destination pinning when cloned.
	pinned.Dial = nil

	dial := pinned.DialContext
	if dial == nil {
		dialer := &net.Dialer{Timeout: pinnedDialTimeout, KeepAlive: pinnedDialTimeout}
		dial = dialer.DialContext
	}
	pinned.DialContext = validatedDialContext(policy, dial)
	return pinned
}

// validatedDialContext resolves and validates the destination immediately
// before dialing one of the returned addresses, so a second DNS answer cannot
// redirect the connection to a blocked address.
func validatedDialContext(
	policy Policy,
	dial func(context.Context, string, string) (net.Conn, error),
) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		addrs, err := policy.ResolveHost(ctx, host)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, addr := range addrs {
			conn, dialErr := dial(ctx, network, net.JoinHostPort(addr.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			return nil, errors.New("no destination address")
		}
		return nil, lastErr
	}
}
