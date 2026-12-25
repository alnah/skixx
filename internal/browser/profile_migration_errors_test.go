//go:build !windows

//nolint:gosec // Tests intentionally exercise read-only state directories.
package browser

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateLegacyProfileReportsFilesystemErrors(t *testing.T) {
	t.Run("profile target creation error", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		if err := os.MkdirAll(dirs.Local, 0o750); err != nil {
			t.Fatalf("create legacy state dir: %v", err)
		}
		legacyData := []byte(`{"debug_url":"ws://legacy"}`)
		if err := os.WriteFile(filepath.Join(dirs.Local, persistentStateFileName), legacyData, 0o600); err != nil {
			t.Fatalf("write legacy state: %v", err)
		}
		target := filepath.Join(dirs.Local, profileRootName, ProfileHash("default"), string(EngineChrome))
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			t.Fatalf("create profile root: %v", err)
		}
		if err := os.WriteFile(target, []byte("file"), 0o600); err != nil {
			t.Fatalf("write blocking profile target: %v", err)
		}
		if err := MigrateLegacyProfile(dirs); err == nil {
			t.Fatal("MigrateLegacyProfile(blocked target) error = nil, want create error")
		}
	})
	t.Run("legacy read error", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		stateDirectory := filepath.Join(dirs.Local, persistentStateFileName)
		if err := os.MkdirAll(stateDirectory, 0o750); err != nil {
			t.Fatalf("create legacy state directory: %v", err)
		}
		if err := os.WriteFile(filepath.Join(stateDirectory, "keep"), []byte("keep"), 0o600); err != nil {
			t.Fatalf("write legacy state marker: %v", err)
		}
		if err := MigrateLegacyProfile(dirs); err == nil {
			t.Fatal("MigrateLegacyProfile(directory state) error = nil, want read error")
		}
	})
	t.Run("migrated write error", func(t *testing.T) {
		dirs := newTestStateDirs(t)
		if err := os.MkdirAll(dirs.Local, 0o750); err != nil {
			t.Fatalf("create legacy state dir: %v", err)
		}
		legacyData := []byte(`{"debug_url":"ws://legacy"}`)
		if err := os.WriteFile(filepath.Join(dirs.Local, persistentStateFileName), legacyData, 0o600); err != nil {
			t.Fatalf("write legacy state: %v", err)
		}
		target := filepath.Join(dirs.Local, profileRootName, ProfileHash("default"), string(EngineChrome))
		if err := os.MkdirAll(target, 0o750); err != nil {
			t.Fatalf("create target: %v", err)
		}
		if err := os.Chmod(target, 0o500); err != nil {
			t.Fatalf("make target read-only: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(target, 0o750) })
		if err := MigrateLegacyProfile(dirs); err == nil {
			t.Fatal("MigrateLegacyProfile(read-only target) error = nil, want write error")
		}
	})
}
