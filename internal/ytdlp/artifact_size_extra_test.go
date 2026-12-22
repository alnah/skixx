//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package ytdlp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMaxFilesizeRefusalUnrepresentableSizeAndRemoveError(t *testing.T) {
	if remoteBytes, refused := maxFilesizeRefusalSize([]byte("larger than max-filesize (999999999999999999999999999999 bytes > 1 bytes)")); !refused || remoteBytes != 0 {
		t.Fatalf("maxFilesizeRefusalSize(overflow) = (%d, %v), want (0, true)", remoteBytes, refused)
	}
	dir := filepath.Join(t.TempDir(), "non-empty")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatalf("mkdir non-empty dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write non-empty member: %v", err)
	}
	if err := removeArtifacts("op", []string{dir}); err == nil {
		t.Fatal("removeArtifacts(non-empty dir) error = nil, want removal error")
	}
}
