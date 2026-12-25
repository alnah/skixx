package browser

import (
	"fmt"
	"os"
	"path/filepath"
)

// profileOwnershipError reports the other engine that owns the profile in
// service's resolved state scope. Ownership persists after stop through the
// engine data directory, and returns nil for legacy flat state roots.
func (service *PersistentService) profileOwnershipError(scope string) error {
	dir := service.stateDir(scope)
	owner, ok := siblingProfileEngine(dir, service.engine)
	if !ok {
		return nil
	}
	return fmt.Errorf(
		"browser profile state for engine %q belongs to engine %q: %w",
		service.engine,
		owner,
		ErrEngineProfileMismatch,
	)
}

// siblingProfileEngine returns the engine that owns the profile directory when
// engineDir is a per-engine profile state directory and another engine holds
// state for the same profile.
func siblingProfileEngine(engineDir string, engine Engine) (Engine, bool) {
	if filepath.Base(engineDir) != string(engine) {
		return "", false
	}
	profileDir := filepath.Dir(engineDir)
	if filepath.Base(filepath.Dir(profileDir)) != profileRootName {
		return "", false
	}
	for _, candidate := range []Engine{EngineMoli, EngineObscura, EngineChrome} {
		if candidate == engine {
			continue
		}
		if profileEngineOwned(filepath.Join(profileDir, string(candidate)), candidate) {
			return candidate, true
		}
	}
	return "", false
}

// profileEngineOwned reports whether an engine profile directory retains state
// or engine data from an earlier browser instance.
func profileEngineOwned(engineDir string, engine Engine) bool {
	if stateFileExists(engineDir) {
		return true
	}
	if _, err := os.Stat(filepath.Join(engineDir, persistentLifecycleFileName)); err == nil {
		return true
	}
	_, err := os.Stat(filepath.Join(engineDir, profileDataDirName(engine)))
	return err == nil
}
