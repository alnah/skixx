package config_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/config"
)

func TestLoadFromEnvReadsProviderSecretsWithoutLoggingValues(t *testing.T) {
	secrets := map[string]string{
		"BRAVE_API_KEY":           "brave-secret",
		"YOUTUBE_API_KEY":         "youtube-secret",
		"PODCASTINDEX_API_KEY":    "podcast-key-secret",
		"PODCASTINDEX_API_SECRET": "podcast-secret-secret",
		"OPENAI_API_KEY":          "openai-secret",
		"ROD_BROWSER_BIN":         "/tmp/test-chromium",
	}
	for name, value := range secrets {
		t.Setenv(name, value)
	}

	var logOutput bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logOutput, &slog.HandlerOptions{Level: slog.LevelDebug}))

	credentials, settings, err := config.LoadFromEnv(logger)
	if err != nil {
		t.Fatalf("load settings from env: %v", err)
	}

	got := map[string]string{
		"BRAVE_API_KEY":           credentials.BraveAPIKey,
		"YOUTUBE_API_KEY":         credentials.YouTubeAPIKey,
		"PODCASTINDEX_API_KEY":    credentials.PodcastIndexAPIKey,
		"PODCASTINDEX_API_SECRET": credentials.PodcastIndexAPISecret,
		"OPENAI_API_KEY":          credentials.OpenAIAPIKey,
		"ROD_BROWSER_BIN":         settings.RodBrowserBin,
	}
	for name, want := range secrets {
		if got[name] != want {
			t.Fatalf("%s = %q, want %q", name, got[name], want)
		}
	}

	logs := logOutput.String()
	for name, value := range secrets {
		if name == "ROD_BROWSER_BIN" {
			continue
		}
		if strings.Contains(logs, value) {
			t.Fatalf("logs expose %s value %q in %q", name, value, logs)
		}
	}
}
