package browser

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/alnah/skixx/internal/oci"
)

// ManagerOptions configures the profile-scoped persistent browser manager.
type ManagerOptions struct {
	StateDirs           StateDirs
	Isolation           Isolation
	Runtime             oci.Runtime
	Image               string
	NetworkName         string
	SeccompProfile      string
	ProxyImage          string
	ProxyNetworkName    string
	ProxySeccompProfile string
	ProxyEnv            map[string]string
	BrowserBinForEngine func(Engine) string
	ServiceOptions      PersistentServiceOptions
	ServiceFactory      func(PersistentServiceOptions) *PersistentService
	ProcessGuard        ProcessGuard
}

// ProfileManager owns one PersistentService and state directory per profile.
type ProfileManager struct {
	stateDirs StateDirs
	options   ManagerOptions

	mu       sync.Mutex
	migrated bool
	services map[InstanceKey]*PersistentService
}

// NewManager creates a profile-scoped browser manager.
func NewManager(options ManagerOptions) *ProfileManager {
	if options.StateDirs.Local == "" || options.StateDirs.Global == "" {
		options.StateDirs = defaultStateDirs()
	}
	if options.Isolation == "" {
		options.Isolation = IsolationContainer
	}
	return &ProfileManager{
		stateDirs: options.StateDirs,
		options:   options,
		services:  make(map[InstanceKey]*PersistentService),
	}
}

// Ensure starts or reuses the browser for key.
func (manager *ProfileManager) Ensure(ctx context.Context, key InstanceKey) (Instance, error) {
	key = normalizeInstanceKey(key)
	if _, err := ProfileStateDirs(manager.stateDirs, key.Profile, key.Engine); err != nil {
		return Instance{}, err
	}
	manager.mu.Lock()
	defer manager.mu.Unlock()
	if err := manager.migrateLocked(); err != nil {
		return Instance{}, err
	}
	service := manager.serviceLocked(key)
	if service == nil {
		return Instance{}, ErrEngineUnavailable
	}
	status, err := service.Start(ctx, StartRequest{Scope: key.Scope, Profile: key.Profile})
	if err != nil {
		return Instance{}, err
	}
	return manager.instanceLocked(ctx, key, status), nil
}

// Stop stops and removes the browser for key.
func (manager *ProfileManager) Stop(ctx context.Context, key InstanceKey) error {
	key = normalizeInstanceKey(key)
	manager.mu.Lock()
	defer manager.mu.Unlock()
	service := manager.services[key]
	if service == nil {
		return nil
	}
	_, err := service.Stop(ctx, StopRequest{Scope: key.Scope, Profile: key.Profile})
	if err == nil {
		delete(manager.services, key)
	}
	return err
}

// List returns tracked instances for one scope.
func (manager *ProfileManager) List(ctx context.Context, scope string) ([]Instance, error) {
	scope = normalizedScope(scope)
	if scope == "auto" {
		scope = "local"
	}
	manager.mu.Lock()
	defer manager.mu.Unlock()
	instances := []Instance{}
	for key, service := range manager.services {
		if key.Scope != scope {
			continue
		}
		status, err := service.Status(ctx, StatusRequest{Scope: key.Scope, Profile: key.Profile})
		if err != nil {
			return nil, err
		}
		instances = append(instances, manager.instanceLocked(ctx, key, status))
	}
	return instances, nil
}

// ServiceForProfile returns the service for an existing profile or creates one.
func (manager *ProfileManager) ServiceForProfile(profile string, engines ...Engine) *PersistentService {
	profile = normalizedBrowserProfile(profile)
	engine := DefaultEngine
	if len(engines) > 0 {
		engine = normalizedProfileEngine(engines[0])
	}
	manager.mu.Lock()
	defer manager.mu.Unlock()
	if err := manager.migrateLocked(); err != nil {
		return nil
	}
	for key, service := range manager.services {
		if key.Profile == profile && key.Engine == engine {
			return service
		}
	}
	dirs, err := ProfileStateDirs(manager.stateDirs, profile, engine)
	if err != nil {
		return nil
	}
	scope := "local"
	if !stateFileExists(dirs.Local) && stateFileExists(dirs.Global) {
		scope = "global"
	}
	return manager.serviceLocked(InstanceKey{Scope: scope, Profile: profile, Engine: engine})
}

// ActiveBrowsers returns the number of tracked profile browsers.
func (manager *ProfileManager) ActiveBrowsers() int {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	active := 0
	for _, service := range manager.services {
		active += service.ActiveBrowsers()
	}
	return active
}

// Shutdown stops every tracked profile browser.
func (manager *ProfileManager) Shutdown(ctx context.Context) error {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	var errs []error
	for key, service := range manager.services {
		if err := service.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown profile %q: %w", key.Profile, err))
		}
	}
	manager.services = make(map[InstanceKey]*PersistentService)
	return errors.Join(errs...)
}

func (manager *ProfileManager) migrateLocked() error {
	if manager.migrated {
		return nil
	}
	if err := MigrateLegacyProfile(manager.stateDirs); err != nil {
		return err
	}
	manager.migrated = true
	return nil
}

func (manager *ProfileManager) serviceLocked(key InstanceKey) *PersistentService {
	if service := manager.services[key]; service != nil {
		return service
	}
	dirs, err := ProfileStateDirs(manager.stateDirs, key.Profile, key.Engine)
	if err != nil {
		return nil
	}
	options := manager.options.ServiceOptions
	options.Engine = key.Engine
	options.StateDirs = dirs
	if manager.options.BrowserBinForEngine != nil {
		options.BrowserBin = manager.options.BrowserBinForEngine(key.Engine)
	}
	options.Runtime = manager.options.Runtime
	options.Isolation = manager.options.Isolation
	options.ProcessGuard = manager.options.ProcessGuard
	if manager.options.Isolation == IsolationContainer && options.Launcher == nil {
		options.Launcher = NewContainerLauncher(ContainerLauncherOptions{
			Runtime:             manager.options.Runtime,
			Image:               manager.options.Image,
			NetworkName:         manager.options.NetworkName,
			SeccompProfile:      manager.options.SeccompProfile,
			ProxyImage:          manager.options.ProxyImage,
			ProxyNetworkName:    manager.options.ProxyNetworkName,
			ProxySeccompProfile: manager.options.ProxySeccompProfile,
			ProxyEnv:            manager.options.ProxyEnv,
			ProcessGuard:        manager.options.ProcessGuard,
		})
	}
	var service *PersistentService
	if manager.options.ServiceFactory != nil {
		service = manager.options.ServiceFactory(options)
	} else {
		service = NewPersistentService(options)
	}
	if service == nil {
		return nil
	}
	manager.services[key] = service
	return service
}

func (manager *ProfileManager) instanceLocked(
	ctx context.Context,
	key InstanceKey,
	status BrowserStatus,
) Instance {
	instance := Instance{
		Key:         key,
		ContainerID: status.ContainerID,
		DebugURL:    status.DebugURL,
		Isolation:   status.Isolation,
		DownloadDir: DownloadDir{Host: status.DataDir, Container: "/home/skixx/downloads"},
	}
	if manager.options.Runtime != nil {
		if info, err := manager.options.Runtime.Info(ctx); err == nil {
			instance.Runtime = info
		}
	}
	return instance
}

func normalizeInstanceKey(key InstanceKey) InstanceKey {
	scope := normalizedScope(key.Scope)
	if scope == "auto" {
		scope = "local"
	}
	return InstanceKey{
		Scope:   scope,
		Profile: normalizedBrowserProfile(key.Profile),
		Engine:  normalizedProfileEngine(key.Engine),
	}
}
