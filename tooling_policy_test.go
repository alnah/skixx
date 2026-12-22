package skixx_test

import (
	"os"
	"regexp"
	"testing"
)

func TestGoReleaserVersionMatchesMakefile(t *testing.T) {
	makefile, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	pattern := regexp.MustCompile(
		`(?m)^GORELEASER \?= \$\(GO\) run github\.com/goreleaser/goreleaser/v2@(\S+)$`,
	)
	pin := pattern.FindSubmatch(makefile)
	if len(pin) != 2 {
		t.Fatal("Makefile has no pinned GoReleaser version")
	}

	for _, path := range []string{".github/workflows/ci.yml", ".github/workflows/release.yml"} {
		workflow, err := os.ReadFile(path) //nolint:gosec // Test reads fixed repository workflow files.
		if err != nil {
			t.Fatalf("read workflow %s: %v", path, err)
		}
		versions := regexp.MustCompile(`(?m)^[ \t]+version:[ \t]*"([^"]+)"[ \t]*$`).FindAllSubmatch(workflow, -1)
		if len(versions) == 0 {
			t.Fatalf("%s has no GoReleaser version", path)
		}
		for _, match := range versions {
			if string(match[1]) != string(pin[1]) {
				t.Fatalf("%s GoReleaser version = %q, want Makefile pin %q", path, match[1], pin[1])
			}
		}
	}
}

func TestGolangciConfigGoVersionMatchesGoMod(t *testing.T) {
	module, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	goVersion := regexp.MustCompile(`(?m)^toolchain[ \t]+go([0-9]+\.[0-9]+)`).FindSubmatch(module)
	if len(goVersion) != 2 {
		goVersion = regexp.MustCompile(`(?m)^go[ \t]+([0-9]+\.[0-9]+)`).FindSubmatch(module)
	}
	if len(goVersion) != 2 {
		t.Fatal("go.mod has no go directive")
	}

	config, err := os.ReadFile(".golangci.yml")
	if err != nil {
		t.Fatalf("read .golangci.yml: %v", err)
	}
	configVersion := regexp.MustCompile(`(?m)^[ \t]+go:[ \t]*"([^"]+)"[ \t]*$`).FindSubmatch(config)
	if len(configVersion) == 0 {
		return
	}
	if len(configVersion) != 2 {
		t.Fatal(".golangci.yml has malformed run.go version")
	}

	if string(configVersion[1]) != string(goVersion[1]) {
		t.Fatalf(".golangci.yml run.go = %q, want go.mod version %q", configVersion[1], goVersion[1])
	}
}
