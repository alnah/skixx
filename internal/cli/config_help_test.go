package cli

import (
	"strings"
	"testing"
)

// TestHelpConfigDocumentsConfigFileFormat pins the config help topic: an agent
// must learn the JSON file shape, where browser.mode goes, and its accepted
// values without reading the implementation.
func TestHelpConfigDocumentsConfigFileFormat(t *testing.T) {
	stdout, stderr, err := executeRootCommand("help", "config")
	if err != nil {
		t.Fatalf("execute help config: %v\nstderr: %s", err, stderr)
	}
	if stderr != "" {
		t.Fatalf("execute help config stderr = %q, want empty stderr", stderr)
	}

	lowered := strings.ToLower(stdout)
	for _, want := range []string{
		"--config",
		"json",
		"browser.engine",
		"moli",
		"obscura",
		"chrome",
		"browser.mode",
		"readonly",
		"interactive",
		"approval",
		"browser.approval_hosts",
		"limits.timeout",
		"limits.limit",
		"limits.max_bytes",
		"limits.retries",
		"limits.retry_base",
		"limits.retry_max",
	} {
		if !strings.Contains(lowered, want) {
			t.Errorf("help config missing %q:\n%s", want, stdout)
		}
	}
}

// TestSchemaConfigFlagPointsToConfigHelp requires the schema's --config flag
// to send an agent to the config help topic instead of leaving the file format
// discoverable only from source or config help.
func TestSchemaConfigFlagPointsToConfigHelp(t *testing.T) {
	_, document := contractSchemaForRoot(t)

	flag, found := findSchemaGlobalFlag(document.GlobalFlags, "config")
	if !found {
		t.Fatalf("schema global_flags missing config: %+v", document.GlobalFlags)
	}

	description := strings.ToLower(flag.Description)
	if !strings.Contains(description, "help config") {
		t.Fatalf(
			"schema --config description = %q, want it to point to skixx help config",
			flag.Description,
		)
	}
}
