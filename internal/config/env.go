package config

import (
	"log/slog"
	"os"
)

const (
	braveAPIKeyEnv           = "BRAVE_API_KEY"           //nolint:gosec // Environment variable name, not credential value.
	youTubeAPIKeyEnv         = "YOUTUBE_API_KEY"         //nolint:gosec // Environment variable name, not credential value.
	podcastIndexAPIKeyEnv    = "PODCASTINDEX_API_KEY"    //nolint:gosec // Environment variable name, not credential value.
	podcastIndexAPISecretEnv = "PODCASTINDEX_API_SECRET" //nolint:gosec // Environment variable name, not credential value.
	skixxBrowserBinEnv       = "SKIXX_BROWSER_BIN"
	rodBrowserBinEnv         = "ROD_BROWSER_BIN"
	trafilaturaPythonEnv     = "SKIXX_TRAFILATURA_PYTHON"

	// OpenAIAPIKeyEnv names the environment variable that supplies the OpenAI key.
	OpenAIAPIKeyEnv = "OPENAI_API_KEY" //nolint:gosec // Environment variable name, not credential value.

	// AssemblyAIAPIKeyEnv names the environment variable that supplies the AssemblyAI key.
	AssemblyAIAPIKeyEnv = "ASSEMBLYAI_API_KEY"
)

// LoadFromEnv reads environment variables and logs only presence flags.
func LoadFromEnv(logger *slog.Logger) (Credentials, EnvironmentSettings, error) {
	credentials := Credentials{
		BraveAPIKey:           os.Getenv(braveAPIKeyEnv),
		YouTubeAPIKey:         os.Getenv(youTubeAPIKeyEnv),
		PodcastIndexAPIKey:    os.Getenv(podcastIndexAPIKeyEnv),
		PodcastIndexAPISecret: os.Getenv(podcastIndexAPISecretEnv),
		OpenAIAPIKey:          os.Getenv(OpenAIAPIKeyEnv),
		AssemblyAIAPIKey:      os.Getenv(AssemblyAIAPIKeyEnv),
	}
	settings := EnvironmentSettings{
		SkixxBrowserBin:   os.Getenv(skixxBrowserBinEnv),
		RodBrowserBin:     os.Getenv(rodBrowserBinEnv),
		TrafilaturaPython: os.Getenv(trafilaturaPythonEnv),
	}

	logEnvironmentPresence(logger, credentials, settings)

	return credentials, settings, nil
}

func logEnvironmentPresence(logger *slog.Logger, credentials Credentials, settings EnvironmentSettings) {
	if logger != nil {
		logger.Debug("loaded settings from environment",
			"brave_api_key_set", credentials.BraveAPIKey != "",
			"youtube_api_key_set", credentials.YouTubeAPIKey != "",
			"podcastindex_api_key_set", credentials.PodcastIndexAPIKey != "",
			"podcastindex_api_secret_set", credentials.PodcastIndexAPISecret != "",
			"openai_api_key_set", credentials.OpenAIAPIKey != "",
			"assemblyai_api_key_set", credentials.AssemblyAIAPIKey != "",
			"skixx_browser_bin_set", settings.SkixxBrowserBin != "",
			"rod_browser_bin_set", settings.RodBrowserBin != "",
			"trafilatura_python_set", settings.TrafilaturaPython != "",
		)
	}
}
