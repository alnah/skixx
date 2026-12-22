package egress

import (
	"context"
	"errors"
	"testing"
)

func TestPolicyValidateHostContextAndAllowlistErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := DefaultPolicy().ValidateHost(ctx, "example.test"); !errors.Is(err, context.Canceled) {
		t.Fatalf("ValidateHost(canceled) error = %v, want context.Canceled", err)
	}
	policy := DefaultPolicy()
	policy.Resolver = &fakeResolver{}
	policy.AllowHosts = []string{"allowed.test"}
	if err := policy.ValidateHost(context.Background(), "blocked.test"); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("ValidateHost(disallowed) error = %v, want ErrBlockedDestination", err)
	}
}
