package skixx_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const coverageGuardScriptPath = "scripts/check-coverage.sh"

func TestCoverageGuardEnforcesStrictThreshold(t *testing.T) {
	script, err := filepath.Abs(coverageGuardScriptPath)
	if err != nil {
		t.Fatalf("filepath.Abs(coverage guard) error = %v", err)
	}

	tests := []struct {
		name      string
		covered   int
		uncovered int
		minimum   string
		wantPass  bool
	}{
		{name: "above threshold", covered: 9001, uncovered: 999, minimum: "90", wantPass: true},
		{name: "exactly threshold", covered: 9000, uncovered: 1000, minimum: "90"},
		{name: "below threshold", covered: 8999, uncovered: 1001, minimum: "90"},
		{name: "custom threshold", covered: 8001, uncovered: 1999, minimum: "80", wantPass: true},
		{name: "all covered", covered: 100, uncovered: 0, minimum: "90", wantPass: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			profile := writeCoverageProfile(t, tt.covered, tt.uncovered)
			output, err := runCoverageGuard(t, script, profile, tt.minimum)
			if tt.wantPass && err != nil {
				t.Fatalf("coverage guard error = %v, want success; output:\n%s", err, output)
			}
			if !tt.wantPass && err == nil {
				t.Fatalf("coverage guard succeeded, want failure; output:\n%s", output)
			}
			if !strings.Contains(output, "coverage:") {
				t.Fatalf("coverage guard output = %q, want coverage summary", output)
			}
		})
	}
}

func TestCoverageGuardRejectsMissingEmptyAndMalformedProfiles(t *testing.T) {
	script, err := filepath.Abs(coverageGuardScriptPath)
	if err != nil {
		t.Fatalf("filepath.Abs(coverage guard) error = %v", err)
	}

	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.out")
	if output, err := runCoverageGuard(t, script, missing, "90"); err == nil {
		t.Fatalf("coverage guard(missing) succeeded, want failure; output:\n%s", output)
	}

	empty := filepath.Join(dir, "empty.out")
	if err := os.WriteFile(empty, []byte("mode: set\n"), 0o600); err != nil {
		t.Fatalf("write empty coverage profile: %v", err)
	}
	if output, err := runCoverageGuard(t, script, empty, "90"); err == nil {
		t.Fatalf("coverage guard(empty) succeeded, want failure; output:\n%s", output)
	}

	malformed := filepath.Join(dir, "malformed.out")
	if err := os.WriteFile(malformed, []byte("mode: set\nbroken\n"), 0o600); err != nil {
		t.Fatalf("write malformed coverage profile: %v", err)
	}
	if output, err := runCoverageGuard(t, script, malformed, "90"); err == nil {
		t.Fatalf("coverage guard(malformed) succeeded, want failure; output:\n%s", output)
	}
}

func TestCoverageGateIsWiredIntoChecks(t *testing.T) {
	makefile := readPolicyFile(t, "Makefile")
	for _, want := range []string{
		"COVERAGE_MIN ?= 90",
		"./scripts/check-coverage.sh coverage.out $(COVERAGE_MIN)",
	} {
		if !strings.Contains(makefile, want) {
			t.Fatalf("Makefile missing coverage gate wiring %q", want)
		}
	}

	for _, path := range []string{
		".github/workflows/ci.yml",
		".github/workflows/release.yml",
	} {
		workflow := readPolicyFile(t, path)
		if !strings.Contains(workflow, "run: make cover") {
			t.Fatalf("%s must run the coverage gate through make cover", path)
		}
	}

	codecov := readPolicyFile(t, "codecov.yml")
	if got := strings.Count(codecov, `target: "90%"`); got < 2 {
		t.Fatalf("codecov.yml target 90%% count = %d, want project and patch targets", got)
	}
	if got := strings.Count(codecov, `threshold: "0%"`); got < 2 {
		t.Fatalf("codecov.yml threshold 0%% count = %d, want project and patch thresholds", got)
	}
}

func writeCoverageProfile(t *testing.T, covered, uncovered int) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "coverage.out")
	content := fmt.Sprintf(
		"mode: set\nexample.test/pkg/file.go:1.1,1.2 %d 1\nexample.test/pkg/file.go:2.1,2.2 %d 0\n",
		covered,
		uncovered,
	)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write coverage profile: %v", err)
	}
	return path
}

func runCoverageGuard(t *testing.T, script, profile, minimum string) (string, error) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	//nolint:gosec // Test executes a repository-local script with controlled inputs.
	cmd := exec.CommandContext(ctx, "sh", script, profile, minimum)
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("coverage guard timed out: %v; output:\n%s", ctx.Err(), output)
	}
	return string(output), err
}

func readPolicyFile(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path) //nolint:gosec // Test reads fixed repository policy files.
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(content)
}
