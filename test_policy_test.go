package skixx_test

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const internalTestAllowlistPath = "testdata/internal-test-allowlist.txt"

func TestNewTestsUseExternalPackage(t *testing.T) {
	allowed := loadInternalTestAllowlist(t, internalTestAllowlistPath)
	got := internalTestFiles(t)
	var problems []string
	for path := range got {
		if _, ok := allowed[path]; !ok {
			problems = append(problems, path+": new same-package test; use package "+filepath.Base(filepath.Dir(path))+"_test")
		}
	}
	for path := range allowed {
		if _, ok := got[path]; !ok {
			problems = append(problems, path+": stale allowlist entry; remove it from "+internalTestAllowlistPath)
		}
	}
	sort.Strings(problems)
	if len(problems) > 0 {
		t.Fatalf("same-package test policy changed:\n%s", strings.Join(problems, "\n"))
	}
}

func loadInternalTestAllowlist(t *testing.T, path string) map[string]string {
	t.Helper()

	content, err := os.ReadFile(path) //nolint:gosec // Test reads the fixed repository allowlist.
	if err != nil {
		t.Fatalf("read internal test allowlist: %v", err)
	}
	allowed := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(content))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		filePath, reason, ok := strings.Cut(line, "|")
		if !ok {
			t.Fatalf("malformed allowlist line %q: want path | reason", line)
		}
		filePath = strings.TrimSpace(filePath)
		reason = strings.TrimSpace(reason)
		if filePath == "" || reason == "" {
			t.Fatalf("allowlist line %q: path and reason required", line)
		}
		if !strings.HasPrefix(filePath, "internal/") || strings.Contains(filePath, "..") {
			t.Fatalf("allowlist path %q must stay under internal/", filePath)
		}
		if _, duplicate := allowed[filePath]; duplicate {
			t.Fatalf("duplicate allowlist entry %q", filePath)
		}
		allowed[filePath] = reason
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scan internal test allowlist: %v", err)
	}
	return allowed
}

func internalTestFiles(t *testing.T) map[string]struct{} {
	t.Helper()

	files := map[string]struct{}{}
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
			files[filepath.ToSlash(path)] = struct{}{}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk internal tests: %v", err)
	}
	return files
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
