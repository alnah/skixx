package audit

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDefaultDirFallsBackWhenHomeMissing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME fallback is Unix-specific")
	}
	t.Setenv("HOME", "")
	got := DefaultDir()
	wantPrefix := filepath.Join(os.TempDir(), ".skixx", "audit")
	if !strings.HasPrefix(got, strings.TrimSuffix(wantPrefix, "/audit")) {
		t.Fatalf("DefaultDir(no home) = %q, want prefix %q", got, wantPrefix)
	}
}
