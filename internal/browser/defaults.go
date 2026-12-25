package browser

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Hardened container images for each supported browser engine.
const (
	DefaultMoliImage    = "localhost/skixx/browser-moli:latest"
	DefaultObscuraImage = "localhost/skixx/browser-obscura:latest"
	DefaultChromeImage  = "localhost/skixx/browser-chrome:latest"
)

// DefaultBrowserImage aliases the default engine image for container mode.
const DefaultBrowserImage = DefaultMoliImage

// DefaultImageForEngine returns the hardened image for engine.
func DefaultImageForEngine(engine Engine) string {
	switch normalizedProfileEngine(engine) {
	case EngineObscura:
		return DefaultObscuraImage
	case EngineChrome:
		return DefaultChromeImage
	default:
		return DefaultMoliImage
	}
}

const defaultSeccompFileName = "seccomp.json"

//go:embed seccomp.json
var defaultSeccompProfile []byte

// DefaultSeccompProfile writes the embedded hardened profile in stateDir and
// returns its stable path. The file is owner-only and overwritten on each call.
func DefaultSeccompProfile(stateDir string) (string, error) {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return "", fmt.Errorf("%w: seccomp state directory is empty", ErrContainerLaunch)
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return "", fmt.Errorf("%w: create seccomp state directory: %w", ErrContainerLaunch, err)
	}
	path := filepath.Join(stateDir, defaultSeccompFileName)
	if err := os.WriteFile(path, defaultSeccompProfile, 0o600); err != nil {
		return "", fmt.Errorf("%w: write seccomp profile: %w", ErrContainerLaunch, err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", fmt.Errorf("%w: chmod seccomp profile: %w", ErrContainerLaunch, err)
	}
	return path, nil
}
