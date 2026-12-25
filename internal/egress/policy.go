// Package egress validates outbound destinations before network use.
package egress

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
)

// Policy validates URL schemes, hosts, ports, and destination addresses.
//
// The zero value is restrictive: callers should use DefaultPolicy unless they
// explicitly need a test policy.
type Policy struct {
	AllowHosts []string
	AllowPorts []int
	Resolver   Resolver

	// allowAll is reserved for deterministic tests. It still enforces scheme,
	// userinfo, host, and port checks, but skips host allowlists and IP checks.
	allowAll bool
}

// DefaultPolicy returns the production destination policy.
func DefaultPolicy() Policy {
	return Policy{
		AllowPorts: []int{80, 443},
		Resolver:   net.DefaultResolver,
	}
}

// TestPolicy returns an explicit policy for httptest loopback fixtures.
//
// It must only be used by tests. Production configuration must never expose it.
func TestPolicy() *Policy {
	policy := DefaultPolicy()
	policy.allowAll = true
	return &policy
}

// AllowsPrivateNetwork reports whether the policy explicitly permits loopback
// and private destinations. Only the test policy opts in.
func (policy Policy) AllowsPrivateNetwork() bool {
	return policy.allowAll
}

// PolicyOrDefault returns the supplied policy or the production default.
func PolicyOrDefault(policy *Policy) Policy {
	if policy == nil {
		return DefaultPolicy()
	}
	return *policy
}

// ValidateURL parses raw and validates its scheme, host, port, and addresses.
func (policy Policy) ValidateURL(ctx context.Context, raw string) (*url.URL, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: parse URL: %w", ErrInvalidDestination, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, blocked("scheme %q is not allowed", parsed.Scheme)
	}
	if parsed.User != nil {
		return nil, blocked("userinfo is not allowed")
	}
	host := normalizeHost(parsed.Hostname())
	if host == "" {
		return nil, blocked("host is empty")
	}
	if allowErr := policy.validateHostAllowlist(host); allowErr != nil {
		return nil, allowErr
	}
	port, err := policy.urlPort(parsed)
	if err != nil {
		return nil, err
	}
	if !policy.allowAll && !policy.portAllowed(port) {
		return nil, blocked("port %d is not allowed", port)
	}
	if policy.allowAll {
		return parsed, nil
	}
	if err := policy.validateAddress(ctx, host); err != nil {
		return nil, err
	}
	return parsed, nil
}

// ValidateHost validates host and any addresses it resolves to.
func (policy Policy) ValidateHost(ctx context.Context, host string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	host = normalizeHost(host)
	if host == "" {
		return blocked("host is empty")
	}
	if err := policy.validateHostAllowlist(host); err != nil {
		return err
	}
	if policy.allowAll {
		return nil
	}
	return policy.validateAddress(ctx, host)
}

func (policy Policy) validateHostAllowlist(host string) error {
	if len(policy.AllowHosts) == 0 {
		return nil
	}
	for _, allowed := range policy.AllowHosts {
		if normalizeHost(allowed) == host {
			return nil
		}
	}
	return blocked("host %q is not allowed", host)
}

func (policy Policy) urlPort(parsed *url.URL) (int, error) {
	rawPort := parsed.Port()
	if rawPort == "" {
		if parsed.Scheme == "https" {
			return 443, nil
		}
		return 80, nil
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("%w: invalid port %q", ErrInvalidDestination, rawPort)
	}
	return port, nil
}

func (policy Policy) portAllowed(port int) bool {
	allowed := policy.AllowPorts
	if len(allowed) == 0 {
		allowed = []int{80, 443}
	}
	return slices.Contains(allowed, port)
}
