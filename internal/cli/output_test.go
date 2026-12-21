package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOutputPathWriteFailureRendersStableJSONError(t *testing.T) {
	harness := newCommandHarness()
	outputPath := t.TempDir()

	stdout, stderr, err := harness.execute("--output", outputPath, "web", "search", "skixx")
	if err == nil {
		t.Fatal("execute command with directory output path error = nil, want write error")
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty stdout when output path write fails", stdout)
	}

	document := decodeSingleJSONErrorDocument(t, stderr)
	if document.Error.Code != "command_failed" {
		t.Fatalf("error.code = %q, want command_failed", document.Error.Code)
	}
	if !strings.Contains(document.Error.Message, "write output JSON") {
		t.Fatalf("error.message = %q, want output write context", document.Error.Message)
	}
}

func TestOutputPathCreatesParentDirectoriesAndSuppressesStdout(t *testing.T) {
	harness := newCommandHarness()
	outputPath := filepath.Join(t.TempDir(), "nested", "result.json")

	stdout, stderr, err := harness.execute("--output", outputPath, "web", "search", "skixx")
	if err != nil {
		t.Fatalf("execute command with nested output path: %v\nstderr: %s", err, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty stdout when --output writes JSON", stdout)
	}

	assertContentPackFile(t, outputPath)
}

func TestOutputPathTightensExistingFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits are not enforced on Windows")
	}

	outputPath := filepath.Join(t.TempDir(), "result.json")
	createLooseOutputFile(t, outputPath)
	harness := newCommandHarness()

	stdout, stderr, err := harness.execute("--output", outputPath, "web", "search", "skixx")
	if err != nil {
		t.Fatalf("execute command with loose output file: %v\nstderr: %s", err, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty stdout when --output writes JSON", stdout)
	}
	requirePathMode(t, outputPath, 0o600)
}

func TestArtifactOutputFileTightensExistingFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits are not enforced on Windows")
	}

	outputPath := filepath.Join(t.TempDir(), "document.txt")
	createLooseOutputFile(t, outputPath)
	harness := newCommandHarness()

	_, stderr, err := harness.execute(
		"pdf", "extract-text", "document.pdf", "--output-file", outputPath,
	)
	if err != nil {
		t.Fatalf("execute pdf extract-text with loose output file: %v\nstderr: %s", err, stderr)
	}
	requirePathMode(t, outputPath, 0o600)
}

func createLooseOutputFile(t *testing.T, path string) {
	t.Helper()

	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil { //nolint:gosec // loose test fixture
		t.Fatalf("create loose output file: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil { //nolint:gosec // loose test fixture
		t.Fatalf("chmod loose output file: %v", err)
	}
}

func assertContentPackFile(t *testing.T, path string) {
	t.Helper()

	payload, err := os.ReadFile(path) //nolint:gosec // Test reads the command output path under t.TempDir().
	if err != nil {
		t.Fatalf("read output JSON: %v", err)
	}
	assertContentPackJSON(t, string(payload))
}
