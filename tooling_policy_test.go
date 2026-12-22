package skixx_test

import (
	"os"
	"regexp"
	"testing"
)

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
