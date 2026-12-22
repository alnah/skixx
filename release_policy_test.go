package skixx_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const releaseGuardScriptPath = "scripts/ensure-v0-release-tag"

func buildReleaseGuard(t *testing.T) string {
	t.Helper()
	name := "ensure-v0-release-tag"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(t.TempDir(), name)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	//nolint:gosec // Test builds a repository-local command with controlled arguments.
	cmd := exec.CommandContext(ctx, "go", "build", "-o", binary, "./"+releaseGuardScriptPath)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build release tag guard: %v\n%s", err, output)
	}
	return binary
}

func TestReleaseTagGuardAllowsOnlyV0SemverTags(t *testing.T) {
	guard := buildReleaseGuard(t)

	tests := []struct {
		name                 string
		args                 []string
		goreleaserCurrentTag string
		wantSuccess          bool
	}{
		{name: "snapshot without explicit tag", wantSuccess: true},
		{name: "v0.1.0", args: []string{"v0.1.0"}, wantSuccess: true},
		{name: "v0.12.3", args: []string{"v0.12.3"}, wantSuccess: true},
		{name: "empty explicit tag", args: []string{""}},
		{name: "v1.0.0", args: []string{"v1.0.0"}},
		{name: "v2.0.0", args: []string{"v2.0.0"}},
		{name: "prerelease", args: []string{"v0.1.0-rc.1"}},
		{name: "missing v prefix", args: []string{"0.1.0"}},
		{name: "not semver", args: []string{"foo"}},
		{name: "env GORELEASER_CURRENT_TAG v0.1.0", goreleaserCurrentTag: "v0.1.0", wantSuccess: true},
		{name: "env GORELEASER_CURRENT_TAG v1.0.0", goreleaserCurrentTag: "v1.0.0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			//nolint:gosec // Test executes the repository-local release guard with controlled table inputs.
			cmd := exec.CommandContext(ctx, guard, tt.args...)
			cmd.Dir = t.TempDir()
			cmd.Env = append(os.Environ(), "GITHUB_REF_NAME=", "GORELEASER_CURRENT_TAG="+tt.goreleaserCurrentTag)
			output, err := cmd.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatalf("release tag guard timed out: %v; combined output:\n%s", ctx.Err(), output)
			}
			if tt.wantSuccess && err != nil {
				t.Fatalf("release tag guard error = %v, want success; combined output:\n%s", err, output)
			}
			if !tt.wantSuccess && err == nil {
				t.Fatalf("release tag guard succeeded for args %q, want rejection; combined output:\n%s", tt.args, output)
			}
			if !tt.wantSuccess && !failedWithExitCode(err) {
				t.Fatalf("release tag guard error = %v, want non-zero exit; combined output:\n%s", err, output)
			}
		})
	}
}

func TestReleaseWorkflowRestrictsAndGuardsTags(t *testing.T) {
	workflowPath := filepath.Join(".github", "workflows", "release.yml")
	//nolint:gosec // Test reads a fixed repository workflow path.
	content, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%s) error = %v", workflowPath, err)
	}
	text := string(content)

	if message := releaseWorkflowPolicyError(text); message != "" {
		t.Fatalf("%s %s; content:\n%s", workflowPath, message, text)
	}
}

func TestReleaseWorkflowRequiresGatesBeforePublishing(t *testing.T) {
	workflowPath := filepath.Join(".github", "workflows", "release.yml")
	//nolint:gosec // Test reads a fixed repository workflow path.
	content, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%s) error = %v", workflowPath, err)
	}
	text := string(content)

	releaseBlock := releaseWorkflowJobBlock(text, "release")
	if releaseBlock == "" {
		t.Fatalf("%s must define a release job", workflowPath)
	}
	needs := releaseWorkflowNeeds(releaseBlock)
	if len(needs) == 0 {
		t.Fatalf("%s release job must depend on a gate job; content:\n%s", workflowPath, text)
	}

	var gateText strings.Builder
	for _, need := range needs {
		gateText.WriteString(releaseWorkflowJobBlock(text, need))
	}
	gates := gateText.String()
	for _, command := range []string{
		"make cover",
		"go test -race ./...",
		"go vet ./...",
		"go build ./...",
		"go tool golangci-lint run",
		"go tool govulncheck ./...",
	} {
		if !strings.Contains(gates, command) {
			t.Fatalf("%s gate job must run %q; gate content:\n%s", workflowPath, command, gates)
		}
	}
}

func TestReleaseWorkflowPassesUntrustedInputsThroughEnv(t *testing.T) {
	workflowPath := filepath.Join(".github", "workflows", "release.yml")
	//nolint:gosec // Test reads a fixed repository workflow path.
	content, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatalf("os.ReadFile(%s) error = %v", workflowPath, err)
	}
	text := string(content)

	if hits := releaseWorkflowRunInterpolationLines(text); len(hits) > 0 {
		t.Fatalf(
			"%s must pass expressions to shell steps through env; interpolations:\n%s",
			workflowPath,
			strings.Join(hits, "\n"),
		)
	}
	for line := range strings.SplitSeq(text, "\n") {
		trimmedLine := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmedLine, "ref:") || !strings.Contains(trimmedLine, "inputs.tag") {
			continue
		}
		if !strings.Contains(trimmedLine, "refs/tags/") {
			t.Fatalf("%s checkout ref must restrict inputs.tag to tag refs: %s", workflowPath, trimmedLine)
		}
	}
}

func TestReleaseWorkflowRejectsNonV0TagPatterns(t *testing.T) {
	for _, pattern := range []string{"v1.*.*", "v2.*.*", "v[1-9]*.*.*"} {
		t.Run(pattern, func(t *testing.T) {
			workflow := strings.Join([]string{
				"on:",
				"  push:",
				"    tags:",
				"      - v0.*.*",
				"      - " + pattern,
				"jobs:",
				"  release:",
				"    steps:",
				"      - run: " + releaseGuardScriptPath,
				"",
			}, "\n")
			if message := releaseWorkflowPolicyError(workflow); message == "" {
				t.Fatalf("release workflow policy accepted tag pattern %q, want rejection", pattern)
			}
		})
	}
}

func releaseWorkflowPolicyError(text string) string {
	patterns := releaseWorkflowTagPatterns(text)
	if len(patterns) == 0 {
		return "must define push tag filters"
	}

	hasV0ReleaseTag := false
	for _, pattern := range patterns {
		if pattern == "v0.*.*" {
			hasV0ReleaseTag = true
			continue
		}
		if strings.HasPrefix(pattern, "v") {
			return "tag pattern " + strconv.Quote(pattern) + " must be exactly v0.*.*"
		}
	}
	if !hasV0ReleaseTag {
		return "push tag filter must include v0.*.*"
	}
	if !strings.Contains(text, releaseGuardScriptPath) {
		return "must run " + releaseGuardScriptPath + " before release publishing"
	}
	return ""
}

func releaseWorkflowRunInterpolationLines(text string) []string {
	var hits []string
	runIndent := -1

	for line := range strings.SplitSeq(text, "\n") {
		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "" || strings.HasPrefix(trimmedLine, "#") {
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " "))
		if runIndent >= 0 {
			if indent > runIndent {
				if strings.Contains(trimmedLine, "${{ ") {
					hits = append(hits, trimmedLine)
				}
				continue
			}
			runIndent = -1
		}

		after, ok := strings.CutPrefix(trimmedLine, "run:")
		if !ok {
			continue
		}
		value := strings.TrimSpace(after)
		if strings.Contains(value, "${{ ") {
			hits = append(hits, trimmedLine)
		}
		if strings.HasPrefix(value, "|") || strings.HasPrefix(value, ">") {
			runIndent = indent
		}
	}
	return hits
}

func releaseWorkflowJobBlock(text, name string) string {
	inJobs := false
	jobsIndent := -1
	jobIndent := -1
	current := ""
	var block strings.Builder

	for line := range strings.SplitSeq(text, "\n") {
		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "" || strings.HasPrefix(trimmedLine, "#") {
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " "))
		if !inJobs {
			if trimmedLine == "jobs:" {
				inJobs = true
				jobsIndent = indent
			}
			continue
		}
		if indent <= jobsIndent {
			break
		}
		if jobIndent == -1 {
			jobIndent = indent
		}
		if indent == jobIndent && strings.HasSuffix(trimmedLine, ":") {
			if current == name {
				break
			}
			current = strings.TrimSuffix(trimmedLine, ":")
			continue
		}
		if current == name {
			block.WriteString(line)
			block.WriteString("\n")
		}
	}
	return block.String()
}

func releaseWorkflowNeeds(block string) []string {
	var needs []string
	inNeeds := false
	for line := range strings.SplitSeq(block, "\n") {
		trimmedLine := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmedLine, "needs:"); ok {
			inNeeds = true
			raw := strings.TrimSpace(after)
			if raw != "" {
				for value := range strings.SplitSeq(strings.Trim(raw, "[]"), ",") {
					if value = strings.Trim(strings.TrimSpace(value), "'\""); value != "" {
						needs = append(needs, value)
					}
				}
			}
			continue
		}
		if inNeeds {
			if value, ok := strings.CutPrefix(trimmedLine, "- "); ok {
				needs = append(needs, strings.Trim(strings.TrimSpace(value), "'\""))
				continue
			}
			inNeeds = false
		}
	}
	return needs
}

func releaseWorkflowTagPatterns(text string) []string {
	var patterns []string
	inTags := false
	tagsIndent := -1

	for line := range strings.SplitSeq(text, "\n") {
		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "" || strings.HasPrefix(trimmedLine, "#") {
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " "))
		if inTags {
			if indent <= tagsIndent && !strings.HasPrefix(trimmedLine, "- ") {
				inTags = false
			} else if after, ok := strings.CutPrefix(trimmedLine, "- "); ok {
				patterns = append(patterns, unquoteYAMLListValue(after))
				continue
			}
		}
		if trimmedLine == "tags:" {
			inTags = true
			tagsIndent = indent
		}
	}
	return patterns
}

func unquoteYAMLListValue(value string) string {
	return strings.Trim(strings.TrimSpace(value), "'\"")
}

func failedWithExitCode(err error) bool {
	var exitError *exec.ExitError
	return errors.As(err, &exitError)
}
