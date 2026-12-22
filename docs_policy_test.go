package skixx_test

import (
	"os"
	"strings"
	"testing"
)

func TestDocumentationChecksAreWiredIntoChecks(t *testing.T) {
	makefile := readPolicyFile(t, "Makefile")
	var checkPrereqs string
	for line := range strings.SplitSeq(makefile, "\n") {
		if strings.HasPrefix(line, "check:") {
			checkPrereqs = line
			break
		}
	}
	if checkPrereqs == "" {
		t.Fatal("Makefile has no check target")
	}
	if !strings.Contains(checkPrereqs, "docs-check") {
		t.Fatalf("Makefile check target = %q, want docs-check prerequisite", checkPrereqs)
	}

	for _, want := range []string{
		"docs-check:",
		"$(GO) run ./scripts/check-text",
		"$(GO) run ./scripts/check-doc-drift",
		"scripts/doc-drift-pairs.txt",
	} {
		if !strings.Contains(makefile, want) {
			t.Fatalf("Makefile missing documentation check wiring %q", want)
		}
	}

	for _, path := range []string{"scripts/check-text/main.go", "scripts/check-doc-drift/main.go"} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
	}

	workflow := readPolicyFile(t, ".github/workflows/ci.yml")
	if !strings.Contains(workflow, "run: make docs-check") {
		t.Fatal("CI quality job must run make docs-check")
	}

	pairs := readPolicyFile(t, "scripts/doc-drift-pairs.txt")
	entries := 0
	for line := range strings.SplitSeq(pairs, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if fields := strings.Fields(line); len(fields) != 2 {
			t.Fatalf("doc drift pair %q: want exactly two paths", line)
		}
		entries++
	}
	if entries == 0 {
		t.Fatal("scripts/doc-drift-pairs.txt has no pairs")
	}
}
