package cli

// Cache, text budget, render, and strict search flag descriptions are shared by
// command help and schema output so both surfaces never drift.
const (
	fetchCacheDirFlagDescription = "reuse HTTP responses stored in this directory across runs"
	fetchNoCacheFlagDescription  = "disable HTTP response caching; excludes --cache-dir"
	fetchMaxTextBytesFlagUsage   = "maximum extracted text bytes per item"
	fetchRenderFlagDescription   = "fetch with browser rendering; follows browser isolation, so " +
		"browser.isolation=host is the explicit fallback when no container runtime is available"
	searchStrictFlagDescription = "keep only items whose title or text matches every query term"
)
