package egress_test

import (
	"context"
	"errors"
	"testing"

	"github.com/alnah/skixx/internal/egress"
)

func TestPolicyValidateHostContextAndAllowlistErrors(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := egress.DefaultPolicy().ValidateHost(ctx, "example.test"); !errors.Is(err, context.Canceled) {
		t.Fatalf("ValidateHost(canceled) error = %v, want context.Canceled", err)
	}
	policy := egress.DefaultPolicy()
	policy.AllowHosts = []string{"allowed.test"}
	if err := policy.ValidateHost(context.Background(), "blocked.test"); !errors.Is(err, egress.ErrBlockedDestination) {
		t.Fatalf("ValidateHost(disallowed) error = %v, want ErrBlockedDestination", err)
	}
}
