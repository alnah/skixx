package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixture = `# Changelog

## [Unreleased]

- Future.

## [0.3.0] - 2026-12-21

### Added

- Read [guide](docs/guide.md#usage) and [docs](docs/).
- Keep [issue](https://example.com/x), [anchor](#top), and [external](//example.com/x).

## [0.2.0] - 2026-05-05

- Older.
`

func TestParseArgs(t *testing.T) {
	args := []string{
		"v0.3.0",
		"--changelog", "CHANGELOG.md",
		"--base-path", "./docs/",
		"--repo", "alnah/skixx",
	}
	opts, help, err := parseArgs(args)
	if err != nil || help {
		t.Fatalf("parseArgs() = (%v, %v, %v), want options", opts, help, err)
	}
	if opts.tag != "v0.3.0" ||
		opts.changelog != "CHANGELOG.md" ||
		opts.basePath != "./docs/" ||
		opts.repo != "alnah/skixx" {
		t.Fatalf("parseArgs() = %#v, want values", opts)
	}
	if _, help, err := parseArgs([]string{"--help"}); err != nil || !help {
		t.Fatalf("parseArgs(help) = (%v, %v), want help", help, err)
	}
	for _, args := range [][]string{{"--changelog"}, {"--bad"}, {"v0.1.0", "extra"}} {
		if _, _, err := parseArgs(args); err == nil {
			t.Fatalf("parseArgs(%v) error = nil, want error", args)
		}
	}
}

func TestExtractSectionAndRewriteLinks(t *testing.T) {
	notes, found := extractSection(fixture, "0.3.0")
	if !found || !strings.Contains(notes, "guide.md") || strings.Contains(notes, "Older") {
		t.Fatalf("extractSection() = (%q, %v), want 0.3.0 only", notes, found)
	}
	missingNotes, missingFound := extractSection(fixture, "9.9.9")
	if missingFound || missingNotes != "" {
		t.Fatalf("extractSection(missing) = (%q, %v), want not found", missingNotes, missingFound)
	}
	got := rewriteLinks(notes, "v0.3.0", "alnah/skixx", "docs")
	for _, want := range []string{
		"https://github.com/alnah/skixx/blob/v0.3.0/docs/docs/guide.md#usage",
		"https://github.com/alnah/skixx/tree/v0.3.0/docs/docs/",
		"[issue](https://example.com/x)",
		"[anchor](#top)",
		"[external](//example.com/x)",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("rewriteLinks() = %q, want %q", got, want)
		}
	}
	got = rewriteTarget("/root/file", "v0.3.0", "o/r", "base")
	if got != "https://github.com/o/r/blob/v0.3.0/root/file" {
		t.Fatalf("rewriteTarget(abs) = %q", got)
	}
	got = rewriteTarget("broken", "v0.3.0", "o/r", "")
	if got != "https://github.com/o/r/blob/v0.3.0/broken" {
		t.Fatalf("rewriteTarget(plain) = %q", got)
	}
	if got := rewriteLine("[broken](", "v0.3.0", "o/r", ""); got != "[broken](" {
		t.Fatalf("rewriteLine(unclosed) = %q", got)
	}
}

func TestRunTagRepoAndChangelogResolution(t *testing.T) {
	dir := t.TempDir()
	changelog := filepath.Join(dir, "CHANGELOG.md")
	if err := os.WriteFile(changelog, []byte(fixture), 0o600); err != nil {
		t.Fatalf("write changelog: %v", err)
	}
	git := func(args ...string) (string, error) {
		switch args[0] {
		case "describe":
			return "v0.3.0", nil
		case "rev-parse":
			return dir, nil
		case "remote":
			return "git@github.com:alnah/skixx.git", nil
		default:
			return "", errors.New("unexpected git command")
		}
	}
	var stdout, stderr bytes.Buffer
	code := run(nil, &stdout, &stderr, git, func(string) string { return "" })
	if code != 0 || !strings.Contains(stdout.String(), "blob/v0.3.0/docs/guide.md#usage") {
		t.Fatalf("run(auto tag) = (%d, %q, %q), want success", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	env := func(string) string { return "v0.3.0" }
	code = run([]string{"--repo", "alnah/skixx"}, &stdout, &stderr, git, env)
	if code != 0 {
		t.Fatalf("run(env tag) = %d, stderr=%q", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	noGit := func(...string) (string, error) { return "", errors.New("no git") }
	args := []string{"v0.3.0", "--changelog", changelog, "--repo", "alnah/skixx"}
	code = run(args, &stdout, &stderr, noGit, func(string) string { return "" })
	if code != 0 {
		t.Fatalf("run(explicit) = %d, stderr=%q", code, stderr.String())
	}
}

func TestRunErrorsAndHiddenBranches(t *testing.T) {
	dir := t.TempDir()
	changelog := filepath.Join(dir, "CHANGELOG.md")
	if err := os.WriteFile(changelog, []byte(fixture), 0o600); err != nil {
		t.Fatalf("write changelog: %v", err)
	}
	missingChangelog := filepath.Join(dir, "missing.md")
	noRemote := func(...string) (string, error) { return "", errors.New("no remote") }
	tests := []struct {
		name string
		args []string
		env  string
		git  gitRunner
		want string
	}{
		{name: "help", args: []string{"--help"}, want: "usage: release-notes"},
		{name: "invalid option", args: []string{"--bad"}, want: "unknown option"},
		{name: "missing tag", want: "no release tag given"},
		{name: "invalid tag", args: []string{"v1.0.0"}, want: "invalid release tag"},
		{
			name: "missing changelog",
			args: []string{"v0.3.0", "--changelog", missingChangelog, "--repo", "o/r"},
			want: "changelog not found",
		},
		{
			name: "missing section",
			args: []string{"v0.9.0", "--changelog", changelog, "--repo", "o/r"},
			want: "no changelog section",
		},
		{
			name: "missing repo",
			args: []string{"v0.3.0", "--changelog", changelog},
			git:  noRemote,
			want: "cannot detect",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			git := tt.git
			if git == nil {
				git = func(...string) (string, error) { return "", errors.New("no git") }
			}
			var stdout, stderr bytes.Buffer
			code := run(tt.args, &stdout, &stderr, git, func(string) string { return tt.env })
			if !strings.Contains(stderr.String(), tt.want) &&
				!strings.Contains(stdout.String(), tt.want) {
				t.Fatalf("run() output = stdout %q, stderr %q; want %q",
					stdout.String(), stderr.String(), tt.want)
			}
			if tt.name != "help" && code != 1 {
				t.Fatalf("run() code = %d, want 1", code)
			}
		})
	}
}

func TestReleaseNotesExtraBranches(t *testing.T) {
	if _, err := execGit("--version"); err != nil {
		t.Fatalf("execGit(--version) error = %v", err)
	}
	dir := t.TempDir()
	changelog := filepath.Join(dir, "CHANGELOG.md")
	if err := os.WriteFile(changelog, []byte(fixture), 0o600); err != nil {
		t.Fatalf("write changelog: %v", err)
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	var stdout, stderr bytes.Buffer
	git := func(args ...string) (string, error) {
		if args[0] == "rev-parse" {
			return "", errors.New("no git root")
		}
		if args[0] == "remote" {
			return "https://github.com/alnah/skixx.git", nil
		}
		return "", errors.New("unexpected")
	}
	env := func(string) string { return "" }
	code := run([]string{"v0.3.0"}, &stdout, &stderr, git, env)
	if code != 0 {
		t.Fatalf("run(cwd fallback) code = %d, stderr=%q", code, stderr.String())
	}
	stderr.Reset()
	stdout.Reset()
	args := []string{"v0.3.0", "--changelog", changelog, "--repo", "alnah/skixx"}
	code = run(args, failingWriter{}, &stderr, git, env)
	if code != 1 {
		t.Fatalf("run(failing stdout) code = %d, want 1", code)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }
