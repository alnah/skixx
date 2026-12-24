package supervisor_test

import (
	"fmt"
	"os"
	"testing"

	"github.com/alnah/skixx/internal/processguard"
)

func TestMain(m *testing.M) {
	if processguard.IsGuardInvocation(os.Args[1:]) {
		if err := processguard.Run(os.Stdin); err != nil {
			_, _ = fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}
