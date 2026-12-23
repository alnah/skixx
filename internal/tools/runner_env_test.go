package tools_test

import (
	"context"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/tools"
)

func TestRunStripsProviderCredentialsFromExternalTools(t *testing.T) {
	programPath := buildFakeToolProgram(t)

	credentials := []string{
		"BRAVE_API_KEY",
		"YOUTUBE_API_KEY",
		"PODCASTINDEX_API_KEY",
		"PODCASTINDEX_API_SECRET",
		"ASSEMBLYAI_API_KEY",
		"OPENAI_API_KEY",
		"GITHUB_TOKEN",
		"GH_TOKEN",
		"CODECOV_TOKEN",
	}
	for _, name := range credentials {
		t.Setenv(name, "test-secret-value")
	}
	t.Setenv("SKIXX_TOOL_ENV_VISIBLE", "visible-value")

	for _, name := range credentials {
		result, err := tools.Run(context.Background(), tools.Command{
			Path: programPath,
			Args: []string{"print-env", name},
		})
		if err != nil {
			t.Fatalf("run print-env %s: %v", name, err)
		}
		if got := strings.TrimSpace(string(result.Stdout)); got != "" {
			t.Fatalf("external tool received %s = %q, want filtered", name, got)
		}
	}

	result, err := tools.Run(context.Background(), tools.Command{
		Path: programPath,
		Args: []string{"print-env", "SKIXX_TOOL_ENV_VISIBLE"},
	})
	if err != nil {
		t.Fatalf("run print-env visible setting: %v", err)
	}
	if got := strings.TrimSpace(string(result.Stdout)); got != "visible-value" {
		t.Fatalf("visible environment value = %q, want visible-value", got)
	}
}
