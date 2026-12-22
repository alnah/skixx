package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckTextPassesAndReportsFindings(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.md")
	if err := os.WriteFile(good, []byte("Short sentence.\n"), 0o600); err != nil {
		t.Fatalf("write good file: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if err := run([]string{dir}, &stdout, &stderr); err != nil {
		t.Fatalf("run(good) error = %v, want nil", err)
	}
	if !strings.Contains(stdout.String(), "Text checks passed") {
		t.Fatalf("run(good) stdout = %q, want pass message", stdout.String())
	}

	bad := filepath.Join(dir, "bad.md")
	badContent := []byte("It\u2019s not only fine.\nEm dash \u2014 here.\n")
	if err := os.WriteFile(bad, badContent, 0o600); err != nil {
		t.Fatalf("write bad file: %v", err)
	}
	stderr.Reset()
	stdout.Reset()
	err := run([]string{dir}, &stdout, &stderr)
	if err == nil {
		t.Fatal("run(bad) error = nil, want failure")
	}
	for _, want := range []string{"curly apostrophe", "em dash", "Prose pattern found", "bad.md:1:"} {
		if !strings.Contains(stderr.String(), want) {
			t.Fatalf("run(bad) stderr = %q, want %q", stderr.String(), want)
		}
	}
}

func TestMarkdownFilesSupportsGitAndFallbackWalk(t *testing.T) {
	repo := t.TempDir()
	runGitTest(t, repo, "init", "-q")
	for _, name := range []string{"tracked.md", "untracked.md", "ignored.md"} {
		path := filepath.Join(repo, name)
		if err := os.WriteFile(path, []byte("ok\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	gitignore := filepath.Join(repo, ".gitignore")
	if err := os.WriteFile(gitignore, []byte("ignored.md\n"), 0o600); err != nil {
		t.Fatalf("write gitignore: %v", err)
	}
	files, err := markdownFiles(repo)
	if err != nil {
		t.Fatalf("markdownFiles(git) error = %v", err)
	}
	if strings.Join(files, ",") != "tracked.md,untracked.md" {
		t.Fatalf("markdownFiles(git) = %v, want tracked and untracked only", files)
	}

	plain := t.TempDir()
	if mkdirErr := os.Mkdir(filepath.Join(plain, ".git"), 0o700); mkdirErr != nil {
		t.Fatalf("mkdir .git: %v", mkdirErr)
	}
	if writeErr := os.WriteFile(filepath.Join(plain, "note.md"), []byte("ok\n"), 0o600); writeErr != nil {
		t.Fatalf("write note: %v", writeErr)
	}
	hidden := filepath.Join(plain, ".git", "hidden.md")
	if writeErr := os.WriteFile(hidden, []byte("ok\n"), 0o600); writeErr != nil {
		t.Fatalf("write hidden: %v", writeErr)
	}
	files, err = markdownFiles(plain)
	if err != nil {
		t.Fatalf("markdownFiles(fallback) error = %v", err)
	}
	if len(files) != 1 || files[0] != "note.md" {
		t.Fatalf("markdownFiles(fallback) = %v, want note.md", files)
	}
}

func TestProseRulesMatchFamilies(t *testing.T) {
	tests := []struct {
		name     string
		content  string
		wantRule string
	}{
		{"vocabulary", "We delve into the crucial details.\n", "stretched-vocabulary"},
		{"inflection", "They showcased the result.\n", "stretched-vocabulary"},
		{"importance", "The release marks a shift in design.\n", "importance-puffery"},
		{"superficial", "The change aligns with existing policy.\n", "superficial-analysis"},
		{"promotional", "The tool boasts a simple interface.\n", "promotional-language"},
		{"challenges", "Despite these challenges, it ships.\n", "rigid-conclusion"},
		{"summary", "In summary, it works.\n", "rigid-conclusion"},
		{"attribution", "Experts argue that caching is faster.\n", "vague-attribution"},
		{"chat", "I hope this helps with the release.\n", "chat-artifact"},
		{"parallel", "It is not just fast but reliable.\n", "negative-parallelism"},
		{"not-only", "It is not only fine.\n", "negative-parallelism"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			findings := findProsePatterns(tt.content, proseRules)
			if len(findings) == 0 || findings[0].rule != tt.wantRule {
				t.Fatalf("findProsePatterns(%q) = %#v, want %q", tt.content, findings, tt.wantRule)
			}
		})
	}
}

func TestProseRulesAllowNeutralTechnicalProse(t *testing.T) {
	for _, content := range []string{
		"The key file lives in internal/config.\n",
		"The report reflects the current state.\n",
		"The project documents challenges and future work.\n",
		"Use standard output for JSON responses.\n",
	} {
		if findings := findProsePatterns(content, proseRules); len(findings) != 0 {
			t.Fatalf("findProsePatterns(%q) = %#v, want no findings", content, findings)
		}
	}
}

func TestProseRulesIgnoreFencedCode(t *testing.T) {
	content := "Clean prose.\n\n```go\nnot only does this delve into crucial details\n```\n\n" +
		"~~~\nnot just code but prose\n~~~\n\n````\n```\nnot only nested\n````\n\nStill clean.\n"
	if findings := findProsePatterns(content, proseRules); len(findings) != 0 {
		t.Fatalf("findProsePatterns(fenced) = %#v, want no findings", findings)
	}
	visible := "```\nnot only hidden\n```\nThis is not only visible.\n"
	findings := findProsePatterns(visible, proseRules)
	if len(findings) != 1 || findings[0].line != 4 || findings[0].rule != "negative-parallelism" {
		t.Fatalf("findProsePatterns(visible) = %#v, want line 4", findings)
	}
}

func TestFenceHelpersHandleMarkersAndTrailingText(t *testing.T) {
	if marker, length := fenceMarker("  ```go"); marker != '`' || length != 3 {
		t.Fatalf("fenceMarker(opening) = (%q, %d), want backtick 3", marker, length)
	}
	for _, line := range []string{"~~", "x```", "plain"} {
		if marker, length := fenceMarker(line); marker != 0 || length != 0 {
			t.Fatalf("fenceMarker(%q) = (%q, %d), want none", line, marker, length)
		}
	}
	if !fenceCloses("````  ", '`', 3) {
		t.Fatal("fenceCloses(````) = false, want true")
	}
	if fenceCloses("``` go", '`', 3) {
		t.Fatal("fenceCloses(``` go) = true, want false")
	}
}

func TestReportFindingsHandlesUnreadableRoot(t *testing.T) {
	if _, err := reportFindings(t.TempDir(), []string{"missing.md"}, &bytes.Buffer{}); err != nil {
		t.Fatalf("reportFindings(missing) error = %v, want nil", err)
	}
}

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	//nolint:gosec // Test runs git with controlled arguments in a temporary directory.
	cmd := exec.CommandContext(context.Background(), "git", args...)
	cmd.Dir = dir
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestCheckTextErrorBranches(t *testing.T) {
	var stdout, stderr bytes.Buffer
	missing := filepath.Join(t.TempDir(), "missing")
	if err := run([]string{missing}, &stdout, &stderr); err == nil {
		t.Fatal("run(missing root) error = nil, want walk error")
	}
	if err := run([]string{t.TempDir()}, failingWriter{}, &stderr); err == nil {
		t.Fatal("run(failing stdout) error = nil, want write error")
	}

	dir := t.TempDir()
	pattern := filepath.Join(dir, "pattern.md")
	if err := os.WriteFile(pattern, []byte("not only once\n"), 0o600); err != nil {
		t.Fatalf("write pattern: %v", err)
	}
	if err := run([]string{dir}, &stdout, failingWriter{}); err == nil {
		t.Fatal("run(failing stderr) error = nil, want write error")
	}
	if err := os.Mkdir(filepath.Join(dir, "dir.md"), 0o700); err != nil {
		t.Fatalf("mkdir dir.md: %v", err)
	}
	if _, err := reportFindings(dir, []string{"dir.md"}, &stderr); err == nil {
		t.Fatal("reportFindings(directory) error = nil, want read error")
	}
	curly := filepath.Join(dir, "curly.md")
	if err := os.WriteFile(curly, []byte("It\u2019s fine\n"), 0o600); err != nil {
		t.Fatalf("write curly: %v", err)
	}
	if _, err := reportFindings(dir, []string{"curly.md"}, failingWriter{}); err == nil {
		t.Fatal("reportFindings(failing writer) error = nil, want write error")
	}
}
