package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTarFile(t *testing.T, writer *tar.Writer, name string, content []byte) {
	t.Helper()
	header := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(content))}
	if err := writer.WriteHeader(header); err != nil {
		t.Fatalf("write tar header: %v", err)
	}
	if _, err := writer.Write(content); err != nil {
		t.Fatalf("write tar content: %v", err)
	}
}

func closeTarWriter(t *testing.T, writer *tar.Writer) {
	t.Helper()
	if err := writer.Close(); err != nil {
		t.Fatalf("close tar writer: %v", err)
	}
}

func closeGzipWriter(t *testing.T, writer *gzip.Writer) {
	t.Helper()
	if err := writer.Close(); err != nil {
		t.Fatalf("close gzip writer: %v", err)
	}
}

func newGzipWriter(buffer *bytes.Buffer) *gzip.Writer {
	return gzip.NewWriter(buffer)
}

func newTarWriter(writer *gzip.Writer) *tar.Writer {
	return tar.NewWriter(writer)
}

func makeEmptyGzip(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if err := writer.Close(); err != nil {
		t.Fatalf("close empty gzip: %v", err)
	}
	return buffer.Bytes()
}

func TestUpdateHelpersRejectMalformedInputs(t *testing.T) {
	validMoli := containerfileFixture("MOLI", testOldMoliVersion, testOldMoliSHA)
	if _, err := updateContainerfile(validMoli, moliSpec, testNewMoliVersion, testNewMoliSHA); err != nil {
		t.Fatalf("updateContainerfile(valid) error = %v", err)
	}
	for _, testCase := range []struct {
		name    string
		content string
	}{
		{name: "missing version", content: "ARG MOLI_SHA256=" + testOldMoliSHA + "\n"},
		{name: "missing checksum", content: "ARG MOLI_VERSION=" + testOldMoliVersion + "\n"},
		{
			name: "duplicate version",
			content: "ARG MOLI_VERSION=" + testOldMoliVersion + "\nARG MOLI_VERSION=" +
				testOldMoliVersion + "\nARG MOLI_SHA256=" + testOldMoliSHA + "\n",
		},
		{
			name: "duplicate checksum",
			content: "ARG MOLI_VERSION=" + testOldMoliVersion + "\nARG MOLI_SHA256=" +
				testOldMoliSHA + "\nARG MOLI_SHA256=" + testOldMoliSHA + "\n",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := updateContainerfile(
				testCase.content, moliSpec, testNewMoliVersion, testNewMoliSHA,
			); err == nil {
				t.Fatal("updateContainerfile() error = nil, want error")
			}
		})
	}
	validNotices := noticesFixture(
		testOldMoliVersion, testOldMoliSHA, testOldObscuraVersion, testOldObscuraSHA,
	)
	if _, err := updateNotices(
		validNotices, testNewMoliVersion, testNewMoliSHA, testNewObscuraVersion, testNewObscuraSHA,
	); err != nil {
		t.Fatalf("updateNotices(valid) error = %v", err)
	}
	for _, testCase := range []struct {
		name    string
		content string
	}{
		{name: "missing section", content: "## Chromium\n- Release pinned: `v1`\n"},
		{name: "duplicate section", content: "## Moli\n## Moli\n## Obscura\n"},
		{name: "missing field", content: "## Moli\n- Release pinned: `v1`\n## Obscura\n"},
		{
			name: "duplicate field",
			content: "## Moli\n- Release pinned: `v1`\n- Release pinned: `v2`\n" +
				"- Archive SHA-256: `" + testOldMoliSHA + "`\n## Obscura\n" +
				"- Release pinned: `v1`\n- Archive SHA-256: `" + testOldObscuraSHA + "`\n",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := updateNotices(
				testCase.content, testNewMoliVersion, testNewMoliSHA,
				testNewObscuraVersion, testNewObscuraSHA,
			); err == nil {
				t.Fatal("updateNotices() error = nil, want error")
			}
		})
	}
}

func TestApplyUpdatesWritesAtomicallyAndRollsBack(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "first.txt")
	second := filepath.Join(root, "second.txt")
	if err := os.WriteFile(first, []byte("old-first"), 0o600); err != nil {
		t.Fatalf("write first: %v", err)
	}
	if err := os.Chmod(first, 0o640); err != nil { //nolint:gosec // Test preserves an owner-writable fixture mode.
		t.Fatalf("chmod first: %v", err)
	}
	if err := os.WriteFile(second, []byte("old-second"), 0o600); err != nil {
		t.Fatalf("write second: %v", err)
	}
	err := applyUpdates([]fileUpdate{
		{path: first, content: []byte("new-first"), mode: 0o640},
		{path: second, content: []byte("new-second"), mode: 0o600},
	})
	if err != nil {
		t.Fatalf("applyUpdates() error = %v", err)
	}
	if got := readFixtureFile(t, root, "first.txt"); got != "new-first" {
		t.Fatalf("first = %q", got)
	}
	if got := readFixtureFile(t, root, "second.txt"); got != "new-second" {
		t.Fatalf("second = %q", got)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("temp files left behind: %#v", entries)
	}

	// A rename failure after the first update must restore the first file.
	directoryTarget := filepath.Join(root, "target-dir")
	if mkdirErr := os.Mkdir(directoryTarget, 0o700); mkdirErr != nil {
		t.Fatalf("mkdir target dir: %v", err)
	}
	err = applyUpdates([]fileUpdate{
		{path: first, content: []byte("rolled-first"), mode: 0o640},
		{path: directoryTarget, content: []byte("cannot-replace-dir"), mode: 0o700},
	})
	if err == nil {
		t.Fatal("applyUpdates(directory target) error = nil, want error")
	}
	if got := readFixtureFile(t, root, "first.txt"); got != "new-first" {
		t.Fatalf("first after rollback = %q, want new-first", got)
	}
	entries, err = os.ReadDir(root)
	if err != nil {
		t.Fatalf("read dir after rollback: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".refresh-browser-images-") {
			t.Fatalf("temp file left after rollback: %s", entry.Name())
		}
	}
}

func TestApplyUpdatesReportsStagingErrors(t *testing.T) {
	root := t.TempDir()
	missing := filepath.Join(root, "missing", "file.txt")
	if err := applyUpdates([]fileUpdate{{path: missing, content: []byte("x"), mode: 0o600}}); err == nil {
		t.Fatal("applyUpdates(missing dir) error = nil, want error")
	}
}
