package atomicfile_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/alnah/skixx/internal/browser/atomicfile"
)

func TestWriteFileReplacesExistingFileWithOwnerOnlyMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "state.json")
	if err := atomicfile.WriteFile(path, []byte("first"), 0o600); err != nil {
		t.Fatalf("WriteFile(first) error = %v, want nil", err)
	}
	if err := atomicfile.WriteFile(path, []byte("second"), 0o600); err != nil {
		t.Fatalf("WriteFile(second) error = %v, want nil", err)
	}

	data, err := os.ReadFile(path) //nolint:gosec // Test reads a temporary file.
	if err != nil {
		t.Fatalf("read replaced file: %v", err)
	}
	if string(data) != "second" {
		t.Fatalf("replaced content = %q, want second", data)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat replaced file: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("replaced mode = %o, want 600", info.Mode().Perm())
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("read directory: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.json" {
		t.Fatalf("directory entries = %#v, want only state.json", entries)
	}
}

func TestWriteFileReportsDirectoryAndReplaceErrors(t *testing.T) {
	base := t.TempDir()
	blocker := filepath.Join(base, "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if err := atomicfile.WriteFile(filepath.Join(blocker, "state.json"), []byte("x"), 0o600); err == nil {
		t.Fatal("WriteFile(parent is file) error = nil, want error")
	}

	dir := filepath.Join(base, "target")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}
	if err := atomicfile.WriteFile(dir, []byte("x"), 0o600); err == nil {
		t.Fatal("WriteFile(target is directory) error = nil, want error")
	}
}
