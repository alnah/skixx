package browser

import (
	"strings"

	"github.com/alnah/skixx/internal/oci"
)

func (launcher *ContainerLauncher) trackContainer(containerID string) {
	if launcher == nil || launcher.guard == nil || strings.TrimSpace(containerID) == "" {
		return
	}
	launcher.trackMu.Lock()
	defer launcher.trackMu.Unlock()
	if _, ok := launcher.tracked[containerID]; ok {
		return
	}
	provider, ok := launcher.runtime.(oci.CleanupProvider)
	if !ok {
		return
	}
	runtimePath, backend, ok := provider.ContainerCleanupInfo()
	if !ok || strings.TrimSpace(runtimePath) == "" {
		return
	}
	if launcher.tracked == nil {
		launcher.tracked = make(map[string]struct{})
	}
	launcher.tracked[containerID] = struct{}{}
	launcher.guard.TrackContainer(containerID, runtimePath, backend)
}

func (launcher *ContainerLauncher) untrackContainer(containerID string) {
	if launcher == nil || launcher.guard == nil || strings.TrimSpace(containerID) == "" {
		return
	}
	launcher.trackMu.Lock()
	defer launcher.trackMu.Unlock()
	if _, ok := launcher.tracked[containerID]; !ok {
		return
	}
	delete(launcher.tracked, containerID)
	launcher.guard.UntrackContainer(containerID)
}
