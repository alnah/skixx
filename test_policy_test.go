package skixx_test

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// legacyInternalTestFiles freezes the existing same-package test files.
// New tests belong in an external _test package. Reduce a count when an
// internal test moves to the public boundary; do not increase it without an
// explicit review rationale.
var legacyInternalTestFiles = map[string]int{
	"internal/audit":         5,
	"internal/browser":       95,
	"internal/cli":           180,
	"internal/config":        8,
	"internal/content":       2,
	"internal/egress":        5,
	"internal/extract":       1,
	"internal/htmltext":      1,
	"internal/httpdownload":  4,
	"internal/limits":        1,
	"internal/oci":           5,
	"internal/pagewarn":      1,
	"internal/pdf2txt":       10,
	"internal/podcast":       10,
	"internal/rssfeed":       1,
	"internal/supervisor":    18,
	"internal/tools":         1,
	"internal/transcription": 11,
	"internal/webfetch":      1,
	"internal/websearch":     11,
	"internal/youtube":       3,
	"internal/ytdlp":         12,
}

func TestNewTestsUseExternalPackage(t *testing.T) {
	got := countInternalTestFiles(t)
	var problems []string
	for dir, want := range legacyInternalTestFiles {
		if have := got[dir]; have != want {
			problems = append(problems, dir+": have "+strconv.Itoa(have)+" internal test files, want "+strconv.Itoa(want))
		}
		delete(got, dir)
	}
	for dir, have := range got {
		problems = append(problems, dir+": unexpected internal test package with "+strconv.Itoa(have)+" file(s)")
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		t.Fatalf("same-package test policy changed:\n%s", strings.Join(problems, "\n"))
	}
}

func countInternalTestFiles(t *testing.T) map[string]int {
	t.Helper()

	counts := map[string]int{}
	err := filepath.WalkDir("internal", func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, "_test.go") {
			return nil
		}
		pkg := testPackageName(t, path)
		dir := filepath.Dir(path)
		if pkg != filepath.Base(dir)+"_test" {
			counts[dir]++
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal tests: %v", err)
	}
	return counts
}

func testPackageName(t *testing.T, path string) string {
	t.Helper()

	file, err := os.Open(path) //nolint:gosec // Test reads repository test files.
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Fatalf("close %s: %v", path, closeErr)
		}
	}()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if name, ok := strings.CutPrefix(line, "package "); ok {
			fields := strings.Fields(name)
			if len(fields) > 0 {
				return fields[0]
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan %s: %v", path, err)
	}
	t.Fatalf("%s has no package clause", path)
	return ""
}
