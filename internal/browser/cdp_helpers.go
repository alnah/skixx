package browser

import (
	"fmt"
	"os"
	"sort"
)

// navigationStatusScript reads the HTTP status the browser recorded for the
// current document navigation.
const navigationStatusScript = `(() => {
	const entry = performance.getEntriesByType("navigation")[0]
	return entry && entry.responseStatus ? entry.responseStatus : 0
})()`

// navigablePages returns the pages a user can navigate, preserving input order.
func navigablePages(pages []PageInfo) []PageInfo {
	filtered := make([]PageInfo, 0, len(pages))
	for _, page := range pages {
		if navigablePageURL(page.URL) {
			filtered = append(filtered, page)
		}
	}
	return filtered
}

// blockedURLPatterns returns URL patterns for the blocked resource classes.
func blockedURLPatterns(resources ResourceSet) []string {
	patterns := []string{}
	if resources.Has(ResourceImages) {
		patterns = append(patterns, "*.avif", "*.gif", "*.jpeg", "*.jpg", "*.png", "*.svg", "*.webp")
	}
	if resources.Has(ResourceFonts) {
		patterns = append(patterns, "*.otf", "*.ttf", "*.woff", "*.woff2")
	}
	if resources.Has(ResourceMedia) {
		patterns = append(patterns, "*.avi", "*.m4a", "*.mp3", "*.mp4", "*.mpeg", "*.ogg", "*.webm")
	}
	return patterns
}

func headerPairs(headers map[string]string) []string {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	pairs := make([]string, 0, len(headers)*2)
	for _, key := range keys {
		pairs = append(pairs, key, headers[key])
	}
	return pairs
}

// screenshotScale returns the accepted capture scale and falls back to 1 for an
// unset or out-of-range value, so a worker never captures a distorted image.
func screenshotScale(scale float64) float64 {
	if !ValidScreenshotScale(scale) {
		return DefaultScreenshotScale
	}
	return scale
}

// resolvedBrowserBin returns the configured host browser path, preferring
// SKIXX_BROWSER_BIN and keeping ROD_BROWSER_BIN as the Chrome-compatible alias.
func resolvedBrowserBin(path string) string {
	if path != "" {
		return path
	}
	if envPath := os.Getenv("SKIXX_BROWSER_BIN"); envPath != "" {
		return envPath
	}
	return os.Getenv("ROD_BROWSER_BIN")
}

func validateBrowserBin(path string) error {
	if path == "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("browser binary %q: %w: %w", path, ErrBrowserMissing, err)
	}
	if info.IsDir() {
		return fmt.Errorf("browser binary %q is a directory: %w", path, ErrBrowserMissing)
	}
	return nil
}

// readOnlyWebSocketBlockScript replaces WebSocket construction in every new
// document because Chrome URL blocking does not apply to WebSocket handshakes.
const readOnlyWebSocketBlockScript = `(() => {
  const OriginalWebSocket = window.WebSocket;
  if (!OriginalWebSocket) {
    return;
  }
  const deny = function () {
    throw new DOMException("WebSocket is blocked by the browser request policy", "SecurityError");
  };
  for (const key of ["CONNECTING", "OPEN", "CLOSING", "CLOSED"]) {
    Object.defineProperty(deny, key, { value: OriginalWebSocket[key] });
  }
  Object.defineProperty(deny, "prototype", { value: OriginalWebSocket.prototype });
  Object.defineProperty(window, "WebSocket", {
    configurable: false,
    writable: false,
    value: deny,
  });
})();`
