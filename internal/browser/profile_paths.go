package browser

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const profileRootName = "profiles"

// ProfileHash returns the stable directory hash for one profile.
func ProfileHash(profile string) string {
	sum := sha256.Sum256([]byte(normalizedBrowserProfile(profile)))
	return hex.EncodeToString(sum[:16])
}

// ProfileStateDirs returns isolated state roots for one profile and engine.
func ProfileStateDirs(base StateDirs, profile string, engine Engine) (StateDirs, error) {
	if _, err := NewEngineRegistry().Descriptor(engine); err != nil {
		return StateDirs{}, fmt.Errorf("resolve profile state dirs for engine %q: %w", engine, err)
	}
	hash := ProfileHash(profile)
	return StateDirs{
		Local:  filepath.Join(base.Local, profileRootName, hash, string(engine)),
		Global: filepath.Join(base.Global, profileRootName, hash, string(engine)),
	}, nil
}

func normalizedProfileEngine(engine Engine) Engine {
	if engine == "" {
		return DefaultEngine
	}
	return engine
}

func profileDataDirName(engine Engine) string {
	switch normalizedProfileEngine(engine) {
	case EngineMoli:
		return "profile"
	case EngineObscura:
		return "storage"
	default:
		return persistentChromeDirName
	}
}

// MigrateLegacyProfile copies legacy Chrome state into the chrome namespace.
//
// It is idempotent, never deletes legacy files, and never copies Chrome data
// into Moli or Obscura profiles.
func MigrateLegacyProfile(base StateDirs) error {
	var errs []error
	for _, root := range []string{base.Local, base.Global} {
		if strings.TrimSpace(root) == "" {
			continue
		}
		defaultTarget := filepath.Join(
			root, profileRootName, ProfileHash("default"), string(EngineChrome),
		)
		if err := migrateChromeArtifacts(root, defaultTarget); err != nil {
			errs = append(errs, fmt.Errorf("migrate default profile chrome state: %w", err))
		}
		profileRoot := filepath.Join(root, profileRootName)
		entries, err := os.ReadDir(profileRoot)
		if err != nil {
			if !os.IsNotExist(err) {
				errs = append(errs, fmt.Errorf("inspect profile root %q: %w", profileRoot, err))
			}
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || !isProfileHashDir(entry.Name()) {
				continue
			}
			source := filepath.Join(profileRoot, entry.Name())
			target := filepath.Join(source, string(EngineChrome))
			if err := migrateChromeArtifacts(source, target); err != nil {
				errs = append(errs, fmt.Errorf("migrate profile %q chrome state: %w", entry.Name(), err))
			}
		}
	}
	return errors.Join(errs...)
}

func isProfileHashDir(name string) bool {
	if len(name) != len(ProfileHash("default")) {
		return false
	}
	_, err := hex.DecodeString(name)
	return err == nil
}

func migrateChromeArtifacts(sourceDir string, targetDir string) error {
	var errs []error
	for _, name := range []string{persistentStateFileName, persistentLifecycleFileName} {
		source := filepath.Join(sourceDir, name)
		target := filepath.Join(targetDir, name)
		info, err := os.Stat(source)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			errs = append(errs, fmt.Errorf("inspect legacy %s: %w", source, err))
			continue
		}
		if info.IsDir() {
			errs = append(errs, fmt.Errorf("read legacy %s: is a directory", source))
			continue
		}
		data, err := os.ReadFile(source) //nolint:gosec // Legacy path is under a configured Skixx state root.
		if err != nil {
			errs = append(errs, fmt.Errorf("read legacy %s: %w", source, err))
			continue
		}
		if targetExists(target) {
			continue
		}
		if err := os.MkdirAll(targetDir, 0o700); err != nil {
			errs = append(errs, fmt.Errorf("create chrome profile dir %q: %w", targetDir, err))
			continue
		}
		if err := writeFileAtomic(target, data, 0o600); err != nil {
			errs = append(errs, fmt.Errorf("migrate %s: %w", source, err))
		}
	}
	sourceData := filepath.Join(sourceDir, persistentChromeDirName)
	targetData := filepath.Join(targetDir, persistentChromeDirName)
	info, err := os.Stat(sourceData)
	if err == nil && info.IsDir() && !targetExists(targetData) {
		if copyErr := copyProfileDir(sourceData, targetData); copyErr != nil {
			errs = append(errs, fmt.Errorf("migrate %s: %w", sourceData, copyErr))
		}
	} else if err != nil && !os.IsNotExist(err) {
		errs = append(errs, fmt.Errorf("inspect legacy %s: %w", sourceData, err))
	}
	return errors.Join(errs...)
}

func targetExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func copyProfileDir(source string, target string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return os.MkdirAll(destination, info.Mode().Perm())
		}
		if entry.Type()&os.ModeSymlink != 0 {
			link, readErr := os.Readlink(path)
			if readErr != nil {
				return readErr
			}
			if mkdirErr := os.MkdirAll(filepath.Dir(destination), 0o700); mkdirErr != nil {
				return mkdirErr
			}
			//nolint:gosec // Profile copy intentionally preserves the legacy symlink target.
			return os.Symlink(link, destination)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path) //nolint:gosec // Profile copy reads under the configured Chrome data tree.
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
			return err
		}
		return writeFileAtomic(destination, data, info.Mode().Perm())
	})
}
