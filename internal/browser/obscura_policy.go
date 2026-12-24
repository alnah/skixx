package browser

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"strings"

	"github.com/alnah/skixx/internal/egress"
)

var privateCGNAT = netip.MustParsePrefix("100.64.0.0/10")

// validateObscuraNavigation validates a stateless Obscura navigation target
// against Skixx engine policy and explicit private-network opt-in.
func validateObscuraNavigation(
	ctx context.Context,
	rawURL string,
	egressPolicy *egress.Policy,
) error {
	if err := ValidateNavigationURL(rawURL); err != nil {
		return err
	}
	if egressPolicy == nil {
		return rejectObscuraPrivateLiteral(rawURL)
	}
	if egressPolicy.AllowsPrivateNetwork() {
		return nil
	}
	_, err := egressPolicy.ValidateURL(ctx, rawURL)
	return err
}

func rejectObscuraPrivateLiteral(rawURL string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil //nolint:nilerr // Non-URL hostnames are handled by URL validation first.
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(parsed.Hostname())), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return fmt.Errorf("%w: host %q is not allowed", egress.ErrBlockedDestination, host)
	}
	address, err := netip.ParseAddr(host)
	if err != nil {
		return nil //nolint:nilerr // Non-IP hostnames are validated by Obscura's resolver.
	}
	address = address.Unmap()
	if !address.IsValid() || address.IsUnspecified() || address.IsLoopback() ||
		address.IsPrivate() || address.IsLinkLocalUnicast() || address.IsLinkLocalMulticast() ||
		address.IsMulticast() || address == netip.MustParseAddr("255.255.255.255") ||
		privateCGNAT.Contains(address) {
		return fmt.Errorf("%w: address %s is not allowed", egress.ErrBlockedDestination, address)
	}
	return nil
}
