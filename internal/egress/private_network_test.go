package egress_test

import (
	"testing"

	"github.com/alnah/skixx/internal/egress"
)

func TestAllowsPrivateNetworkRequiresTestPolicy(t *testing.T) {
	if egressDefault := egress.DefaultPolicy(); egressDefault.AllowsPrivateNetwork() {
		t.Fatal("DefaultPolicy().AllowsPrivateNetwork() = true, want false")
	}
	if !egress.TestPolicy().AllowsPrivateNetwork() {
		t.Fatal("TestPolicy().AllowsPrivateNetwork() = false, want true")
	}
}
