package pdf2txt

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkDirErrorAndEmptyCloseBranches(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write temp dir blocker: %v", err)
	}
	if _, err := (&Extractor{tempDir: file}).createWorkDir(); err == nil {
		t.Fatal("createWorkDir(file root) error = nil, want error")
	}
	ownedWorkDir{}.close()
}
