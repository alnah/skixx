package config

// EnvironmentSettings contains non-secret settings loaded from environment variables.
type EnvironmentSettings struct {
	SkixxBrowserBin   string
	RodBrowserBin     string
	TrafilaturaPython string
}

// Credentials contains provider credentials loaded from environment variables only.
type Credentials struct {
	BraveAPIKey           string
	YouTubeAPIKey         string
	PodcastIndexAPIKey    string
	PodcastIndexAPISecret string
	OpenAIAPIKey          string
	AssemblyAIAPIKey      string
}
