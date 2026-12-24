package browser

import (
	"sync"

	"github.com/alnah/skixx/internal/oci"
)

// ProcessGuard records browser processes and containers for daemon-death
// cleanup. Implementations must be safe for concurrent use.
type ProcessGuard interface {
	TrackProcess(pid int)
	UntrackProcess(pid int)
	TrackContainer(containerID string, runtimePath string, backend oci.Backend)
	UntrackContainer(containerID string)
}

func trackBrowserProcess(guard ProcessGuard, pid int) func() {
	if guard == nil || pid <= 0 {
		return func() {}
	}
	guard.TrackProcess(pid)
	var once sync.Once
	return func() {
		once.Do(func() {
			guard.UntrackProcess(pid)
		})
	}
}
