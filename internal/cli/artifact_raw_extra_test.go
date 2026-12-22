package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/content"
)

type coverageErrWriter struct{}

func (coverageErrWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

//nolint:gocyclo // Coverage test keeps branch assertions explicit.
func TestArtifactDestinationEdgeCases(t *testing.T) {
	if got, err := prepareArtifactFile(""); err != nil || got != "" {
		t.Fatalf("prepareArtifactFile(empty) = (%q, %v), want empty nil", got, err)
	}
	if got, err := prepareRawArtifactDestination("https://example.test/a", "", ""); err != nil || got != "" {
		t.Fatalf("prepareRawArtifactDestination(empty) = (%q, %v), want empty nil", got, err)
	}
	dir := t.TempDir()
	first, err := prepareRawArtifactDestination("https://example.test/files/report.pdf", "", dir)
	if err != nil {
		t.Fatalf("prepareRawArtifactDestination() error = %v", err)
	}
	if filepath.Base(first) != "report.pdf" {
		t.Fatalf("first path = %q, want report.pdf", first)
	}
	if writeErr := os.WriteFile(first, []byte("x"), 0o600); writeErr != nil {
		t.Fatalf("write first artifact: %v", writeErr)
	}
	second, err := prepareRawArtifactDestination("https://example.test/files/report.pdf", "", dir)
	if err != nil || filepath.Base(second) != "report-1.pdf" {
		t.Fatalf("second raw path = (%q, %v), want report-1.pdf", second, err)
	}
	if got := generatedArtifactName("http://[::1"); got != rawArtifactNameFallback {
		t.Fatalf("generatedArtifactName(invalid) = %q, want fallback", got)
	}
	if got := generatedArtifactName("https://example.test/%2e%2e"); got != rawArtifactNameFallback {
		t.Fatalf("generatedArtifactName(dots) = %q, want fallback", got)
	}
	if got := sanitizeArtifactName("a b/c"); got != "a-b-c" {
		t.Fatalf("sanitizeArtifactName() = %q, want a-b-c", got)
	}
	if got := isPortableArtifactNameRune('é'); got {
		t.Fatal("isPortableArtifactNameRune(é) = true, want false")
	}

	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	if _, err := prepareArtifactDirectory(filepath.Join(blocker, "child")); err == nil {
		t.Fatal("prepareArtifactDirectory(under file) error = nil, want error")
	}
	if _, err := prepareRawArtifactDestination("u", "", filepath.Join(blocker, "child")); err == nil {
		t.Fatal("prepareRawArtifactDestination(blocked dir) error = nil, want error")
	}
	if runtime.GOOS != "windows" {
		readOnly := t.TempDir()
		if err := os.Chmod(readOnly, 0o500); err != nil { //nolint:gosec // Test fixture intentionally restricts a directory.
			t.Fatalf("chmod read-only dir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(readOnly, 0o700) }) //nolint:gosec // Restore temporary fixture permissions.
		if _, err := prepareArtifactDirectory(filepath.Join(readOnly, "child")); err == nil {
			t.Fatal("prepareArtifactDirectory(read-only parent) error = nil, want error")
		}
	}
}

func TestRawFetchOutputHelpersCoverErrorAndFallbackPaths(t *testing.T) {
	cmd := &cobra.Command{}
	cmd.SetOut(coverageErrWriter{})
	if err := writeRawFetchStdout(cmd, "https://example.test", []byte("body")); err == nil ||
		!strings.Contains(err.Error(), "write raw fetch body to stdout") {
		t.Fatalf("writeRawFetchStdout(failing writer) error = %v, want write error", err)
	}
	if err := runRawFetch(cmd, "https://example.test", &rootFlags{}, &Dependencies{}); err == nil {
		t.Fatal("runRawFetch(missing fetcher) error = nil, want error")
	}
	pack := rawFetchPack("https://example.test", "/tmp/file", "", 4)
	if len(pack.Items) != 1 || pack.Items[0].Metadata == nil {
		t.Fatalf("rawFetchPack(empty type) = %#v, want pack", pack)
	}
	if got := packContentType(pack); got != defaultArtifactContentType {
		t.Fatalf("rawFetchPack content type = %q, want default", got)
	}

	dir := filepath.Join(t.TempDir(), "dir")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatalf("mkdir non-empty target: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write target member: %v", err)
	}
	if err := writeRawFetchBody(dir, []byte("body")); err == nil {
		t.Fatal("writeRawFetchBody(directory) error = nil, want error")
	}
	looseFile := filepath.Join(dir, "file")
	if err := os.WriteFile(looseFile, []byte("old"), 0o644); err != nil { //nolint:gosec // Loose fixture perms.
		t.Fatalf("write raw file: %v", err)
	}
	path := filepath.Join(dir, "file")
	if err := writeOwnerOnlyFile(path, []byte("new")); err != nil {
		t.Fatalf("writeOwnerOnlyFile() error = %v", err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v, err = %v, want 0600", info.Mode().Perm(), err)
	}
}

func packContentType(pack content.Pack) string {
	if len(pack.Items) == 0 || len(pack.Items[0].Metadata) == 0 {
		return ""
	}
	artifacts, _ := pack.Items[0].Metadata["artifacts"].([]artifactFile)
	if len(artifacts) == 0 {
		return ""
	}
	return artifacts[0].ContentType
}
