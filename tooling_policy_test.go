package skixx_test

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestGoReleaserVersionMatchesMakefile(t *testing.T) {
	data, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	makefile := strings.ReplaceAll(string(data), "\r\n", "\n")
	pattern := regexp.MustCompile(
		`(?m)^GORELEASER \?= \$\(GO\) run github\.com/goreleaser/goreleaser/v2@(\S+)$`,
	)
	pin := pattern.FindStringSubmatch(makefile)
	if len(pin) != 2 {
		t.Fatal("Makefile has no pinned GoReleaser version")
	}

	for _, path := range []string{".github/workflows/ci.yml", ".github/workflows/release.yml"} {
		data, err := os.ReadFile(path) //nolint:gosec // Test reads fixed repository workflow files.
		if err != nil {
			t.Fatalf("read workflow %s: %v", path, err)
		}
		workflow := strings.ReplaceAll(string(data), "\r\n", "\n")
		versions := regexp.MustCompile(`(?m)^[ \t]+version:[ \t]*"([^"]+)"[ \t]*$`).FindAllStringSubmatch(workflow, -1)
		if len(versions) == 0 {
			t.Fatalf("%s has no GoReleaser version", path)
		}
		for _, match := range versions {
			if match[1] != pin[1] {
				t.Fatalf("%s GoReleaser version = %q, want Makefile pin %q", path, match[1], pin[1])
			}
		}
	}
}

func TestGoLicensesCheckIsPinnedAndRunsInCI(t *testing.T) {
	data, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	makefile := strings.ReplaceAll(string(data), "\r\n", "\n")
	version := regexp.MustCompile(`(?m)^GO_LICENSES_VERSION \?= (v[0-9]+\.[0-9]+\.[0-9]+)$`).FindStringSubmatch(makefile)
	if len(version) != 2 {
		t.Fatal("Makefile has no pinned go-licenses version")
	}
	command := regexp.MustCompile(
		`(?m)^\t\$\(GO\) run github\.com/google/go-licenses@\$\(GO_LICENSES_VERSION\) check \./\.\.\.$`,
	)
	if !command.MatchString(makefile) {
		t.Fatal("Makefile license-check does not run the pinned go-licenses command")
	}
	check := regexp.MustCompile(`(?m)^check: .*\blicense-check\b.*$`).FindString(makefile)
	if check == "" {
		t.Fatal("Makefile check target does not include license-check")
	}

	for _, path := range []string{".github/workflows/ci.yml", ".github/workflows/release.yml"} {
		data, err := os.ReadFile(path) //nolint:gosec // Test reads fixed repository workflow files.
		if err != nil {
			t.Fatalf("read workflow %s: %v", path, err)
		}
		if !strings.Contains(string(data), "run: make license-check") {
			t.Fatalf("%s does not run make license-check", path)
		}
	}
}

func TestGolangciConfigGoVersionMatchesGoMod(t *testing.T) {
	data, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	module := strings.ReplaceAll(string(data), "\r\n", "\n")
	goVersion := regexp.MustCompile(`(?m)^toolchain[ \t]+go([0-9]+\.[0-9]+)`).FindStringSubmatch(module)
	if len(goVersion) != 2 {
		goVersion = regexp.MustCompile(`(?m)^go[ \t]+([0-9]+\.[0-9]+)`).FindStringSubmatch(module)
	}
	if len(goVersion) != 2 {
		t.Fatal("go.mod has no go directive")
	}

	data, err = os.ReadFile(".golangci.yml")
	if err != nil {
		t.Fatalf("read .golangci.yml: %v", err)
	}
	config := strings.ReplaceAll(string(data), "\r\n", "\n")
	configVersion := regexp.MustCompile(`(?m)^[ \t]+go:[ \t]*"([^"]+)"[ \t]*$`).FindStringSubmatch(config)
	if len(configVersion) == 0 {
		return
	}
	if len(configVersion) != 2 {
		t.Fatal(".golangci.yml has malformed run.go version")
	}

	if configVersion[1] != goVersion[1] {
		t.Fatalf(".golangci.yml run.go = %q, want go.mod version %q", configVersion[1], goVersion[1])
	}
}
