package skixx_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const releaseNotesScriptPath = "scripts/release-notes.sh"

const releaseNotesFixture = `# Changelog

## [Unreleased]

- Future change.

## [0.3.0] - 2026-12-21

### Added

- Read [guide](docs/guide.md#usage) and [docs](docs/).
- Keep [issue](https://example.com/x), [anchor](#top), and [external](//example.com/x).

## [0.2.0] - 2026-05-05

- Older change.
`

func runReleaseNotes(t *testing.T, changelog string, args ...string) (string, error) {
	t.Helper()
	script, err := filepath.Abs(releaseNotesScriptPath)
	if err != nil {
		t.Fatalf("filepath.Abs(release notes script) error = %v", err)
	}
	changelogPath := filepath.Join(t.TempDir(), "CHANGELOG.md")
	if writeErr := os.WriteFile(changelogPath, []byte(changelog), 0o600); writeErr != nil {
		t.Fatalf("write changelog fixture: %v", writeErr)
	}
	commandArgs := append([]string{script, "--changelog", changelogPath, "--repo", "alnah/skixx"}, args...)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	//nolint:gosec // Test executes the repository release notes script with controlled arguments.
	cmd := exec.CommandContext(ctx, "sh", commandArgs...)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("release notes script timed out: %v; output:\n%s", ctx.Err(), output)
	}
	return string(output), err
}

func TestReleaseNotesExtractsSectionAndRewritesLinks(t *testing.T) {
	output, err := runReleaseNotes(t, releaseNotesFixture, "v0.3.0")
	if err != nil {
		t.Fatalf("release notes error = %v; output:\n%s", err, output)
	}
	for _, want := range []string{
		"### Added",
		"- Read [guide](https://github.com/alnah/skixx/blob/v0.3.0/docs/guide.md#usage) " +
			"and [docs](https://github.com/alnah/skixx/tree/v0.3.0/docs/).",
		"Keep [issue](https://example.com/x), [anchor](#top), and [external](//example.com/x).",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("release notes missing %q; output:\n%s", want, output)
		}
	}
	for _, unwanted := range []string{"Future change.", "Older change.", "## [0.3.0]"} {
		if strings.Contains(output, unwanted) {
			t.Fatalf("release notes leak %q; output:\n%s", unwanted, output)
		}
	}
}

func TestReleaseNotesRejectsMissingEmptyOrInvalidSection(t *testing.T) {
	tests := []struct {
		name      string
		changelog string
		tag       string
	}{
		{name: "missing section", changelog: "# Changelog\n\n## [Unreleased]\n\n- Change.\n", tag: "v0.3.0"},
		{name: "empty section", changelog: "# Changelog\n\n## [0.3.0] - 2026-12-21\n\n" +
			"## [0.2.0] - 2026-05-05\n\n- Old.\n", tag: "v0.3.0"},
		{name: "invalid tag", changelog: releaseNotesFixture, tag: "0.3.0"},
		{name: "prerelease tag", changelog: releaseNotesFixture, tag: "v0.1.0-rc.1"},
		{name: "major tag", changelog: releaseNotesFixture, tag: "v1.0.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			output, err := runReleaseNotes(t, tt.changelog, tt.tag)
			if err == nil {
				t.Fatalf("release notes succeeded, want failure; output:\n%s", output)
			}
			if strings.TrimSpace(output) == "" {
				t.Fatal("release notes failure has no diagnostic output")
			}
		})
	}
}
