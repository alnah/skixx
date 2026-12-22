package egress

import (
	"errors"
	"fmt"
)

// ErrBlockedDestination reports a destination rejected by policy.
//
// It also covers a rendered fetch that lands on the egress proxy refusal page
// instead of the target.
var ErrBlockedDestination = errors.New("egress destination blocked")

// ErrInvalidDestination reports a URL that cannot be parsed or is incomplete.
var ErrInvalidDestination = errors.New("egress destination invalid")

// ErrUnpinnedTransport reports a guarded client whose base transport cannot
// pin dialing to addresses validated by the egress policy.
var ErrUnpinnedTransport = errors.New("egress transport is not pinned")

func blocked(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBlockedDestination, fmt.Sprintf(format, args...))
}
