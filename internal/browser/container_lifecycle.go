package browser

import (
	"context"
	"errors"
	"fmt"

	"github.com/alnah/skixx/internal/oci"
)

func isContainerState(state persistentBrowserState) bool {
	return state.Isolation == IsolationContainer || state.ContainerID != ""
}

func (service *PersistentService) closeContainerBrowser(ctx context.Context, state persistentBrowserState) error {
	connection, ok := service.cachedConnection(state.Scope)
	if ok {
		_ = disconnectConnection(ctx, connection.Connection)
	}
	return service.stopContainerBrowser(ctx, state)
}

func (service *PersistentService) stopContainerBrowser(ctx context.Context, state persistentBrowserState) error {
	if service.runtime == nil {
		return fmt.Errorf("%w: runtime unavailable", ErrContainerLaunch)
	}
	if state.ContainerID == "" {
		return fmt.Errorf("%w: missing container ID", ErrContainerLaunch)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if closer, ok := service.launcher.(interface {
		CloseBrowser(context.Context, string) error
	}); ok {
		if err := closer.CloseBrowser(ctx, state.ContainerID); err != nil {
			return fmt.Errorf("close browser container: %w", err)
		}
		return nil
	}
	stopErr := service.runtime.StopContainer(ctx, state.ContainerID, service.containerStopTimeout)
	removeErr := service.runtime.RemoveContainer(ctx, state.ContainerID)
	if stopErr != nil {
		return errors.Join(fmt.Errorf("stop browser container: %w", stopErr), removeErr)
	}
	if removeErr != nil {
		return fmt.Errorf("remove browser container: %w", removeErr)
	}
	return nil
}

func (service *PersistentService) containerOwned(state persistentBrowserState, container oci.ContainerState) bool {
	if container.ID != state.ContainerID || state.InstanceID == "" {
		return false
	}
	labels := container.Labels
	return labels["skixx.managed"] == "true" &&
		labels["skixx.scope"] == normalizedScope(state.Scope) &&
		labels["skixx.profile"] == normalizedBrowserProfile(state.Profile) &&
		labels["skixx.engine"] == string(normalizedProfileEngine(state.Engine)) &&
		labels["skixx.instance_id"] == state.InstanceID
}
