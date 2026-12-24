package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/alnah/skixx/internal/content"
)

func checkBrowser(
	ctx context.Context,
	options BrowserDoctorOptions,
	discoveryPlatform Platform,
	hintPlatform Platform,
	runner Runner,
	cache *probeCache,
) ToolStatus {
	engine := browserDoctorEngine(options)
	resolved, err := ResolveBrowser(ctx, options, discoveryPlatform)
	if err != nil {
		return missingStatus(ToolBrowser, installHints(ToolBrowser, hintPlatform, engine, nil))
	}

	status := okStatus(resolved)
	status.Version = cache.version(ctx, runner, resolved, []string{"--version"})

	if options.DeepLaunch {
		status = deepLaunchBrowser(ctx, status, options.Launcher)
	}
	return status
}

func browserDoctorEngine(options BrowserDoctorOptions) string {
	if options.Engine == "" {
		return "chrome"
	}
	return options.Engine
}

// ResolveBrowser finds a browser executable for the configured engine without launching it.
func ResolveBrowser(ctx context.Context, options BrowserDoctorOptions, platform Platform) (ResolvedTool, error) {
	if err := ctx.Err(); err != nil {
		return ResolvedTool{}, fmt.Errorf("resolve browser: %w", err)
	}
	engine := browserDoctorEngine(options)
	if err := validateBrowserEngine(engine); err != nil {
		return ResolvedTool{}, err
	}
	platform = normalizeBrowserPlatform(platform)
	executableExists := browserExecutableExists(options)
	if options.ExplicitPath != "" {
		if executableExists(options.ExplicitPath) {
			return resolvedTool(ToolBrowser, options.ExplicitPath, SourceExplicitPath), nil
		}
		return ResolvedTool{}, fmt.Errorf("resolve explicit browser path %q: %w", options.ExplicitPath, ErrToolMissing)
	}
	if resolved, found, err := resolveBrowserEnv(executableExists, engine); found {
		return resolved, err
	}
	if engine == "chrome" {
		resolved, found, err := resolveCommonBrowserPath(ctx, options, platform, executableExists)
		if found || err != nil {
			return resolved, err
		}
	}
	if resolved, found := resolveBrowserOnPath(ctx, engine); found {
		return resolved, nil
	}
	if engine == "chrome" {
		return resolveManagedBrowser(options, executableExists)
	}
	return ResolvedTool{}, fmt.Errorf("resolve browser: %w", ErrToolMissing)
}

func validateBrowserEngine(engine string) error {
	switch engine {
	case "moli", "obscura", "chrome":
		return nil
	default:
		return fmt.Errorf("resolve browser engine %q: %w", engine, ErrToolMissing)
	}
}

func resolveCommonBrowserPath(
	ctx context.Context,
	options BrowserDoctorOptions,
	platform Platform,
	executableExists func(string) bool,
) (ResolvedTool, bool, error) {
	if !options.SearchCommonInstallPaths && options.ExecutableExists == nil {
		return ResolvedTool{}, false, nil
	}
	for _, path := range commonBrowserInstallPaths(platform) {
		if err := ctx.Err(); err != nil {
			return ResolvedTool{}, false, fmt.Errorf("resolve browser: %w", err)
		}
		if executableExists(path) {
			return resolvedTool(ToolBrowser, path, SourceCommonInstallPath), true, nil
		}
	}
	return ResolvedTool{}, false, nil
}

func resolveBrowserOnPath(ctx context.Context, engine string) (ResolvedTool, bool) {
	for _, name := range browserExecutableNames(engine) {
		resolved, err := Resolve(ctx, ResolveOptions{Name: ToolName(name)})
		if err == nil {
			resolved.Name = ToolBrowser
			return resolved, true
		}
	}
	return ResolvedTool{}, false
}

func resolveManagedBrowser(
	options BrowserDoctorOptions,
	executableExists func(string) bool,
) (ResolvedTool, error) {
	if options.ManagedBrowserPath == "" {
		return ResolvedTool{}, fmt.Errorf("resolve browser: %w", ErrToolMissing)
	}
	if executableExists(options.ManagedBrowserPath) {
		return resolvedTool(ToolBrowser, options.ManagedBrowserPath, SourceRodManagedCache), nil
	}
	return ResolvedTool{}, fmt.Errorf(
		"resolve Rod managed browser %q: %w",
		options.ManagedBrowserPath,
		ErrToolMissing,
	)
}

func resolveBrowserEnv(
	executableExists func(string) bool,
	engine string,
) (ResolvedTool, bool, error) {
	envVars := []string{"SKIXX_BROWSER_BIN"}
	if engine == "chrome" {
		envVars = append(envVars, "ROD_BROWSER_BIN")
	}
	for _, envName := range envVars {
		envPath := os.Getenv(envName)
		if envPath == "" {
			continue
		}
		if executableExists(envPath) {
			return resolvedTool(ToolBrowser, envPath, SourceEnvPath), true, nil
		}
		return ResolvedTool{}, true, fmt.Errorf(
			"resolve browser from %s=%q: %w",
			envName,
			envPath,
			ErrToolMissing,
		)
	}
	return ResolvedTool{}, false, nil
}

func normalizeBrowserPlatform(platform Platform) Platform {
	if platform.OS == "" {
		platform.OS = runtime.GOOS
	}
	return platform
}

func browserExecutableExists(options BrowserDoctorOptions) func(string) bool {
	if options.ExecutableExists != nil {
		return options.ExecutableExists
	}
	return isExistingExecutable
}

func browserExecutableNames(engine string) []string {
	switch engine {
	case "moli":
		return []string{"moli"}
	case "obscura":
		return []string{"obscura"}
	default:
		return []string{"chromium", "chromium-browser", "google-chrome", "chrome", "msedge", "microsoft-edge"}
	}
}

func commonBrowserInstallPaths(platform Platform) []string {
	switch platform.OS {
	case "darwin":
		return []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
		}
	case "windows":
		return windowsBrowserInstallPaths()
	default:
		return []string{
			"/usr/bin/google-chrome",
			"/usr/bin/google-chrome-stable",
			"/usr/bin/chromium",
			"/usr/bin/chromium-browser",
			"/usr/bin/microsoft-edge",
			"/snap/bin/chromium",
		}
	}
}

func windowsBrowserInstallPaths() []string {
	paths := make([]string, 0, 6)
	for _, root := range []string{os.Getenv("PROGRAMFILES"), os.Getenv("PROGRAMFILES(X86)"), os.Getenv("LOCALAPPDATA")} {
		if root == "" {
			continue
		}
		paths = append(paths,
			filepath.Join(root, "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(root, "Chromium", "Application", "chrome.exe"),
			filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"),
		)
	}
	return paths
}

func deepLaunchBrowser(ctx context.Context, status ToolStatus, launcher BrowserLauncher) ToolStatus {
	if launcher == nil {
		return status
	}

	launchCtx, cancel := context.WithTimeout(ctx, defaultBrowserLaunchTimeout)
	defer cancel()

	err := launcher.Launch(launchCtx, status.Path)
	if err == nil {
		return status
	}

	status.Status = StatusWarning
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		status.Warnings = append(status.Warnings, content.WarningTimeout)
		return status
	}
	status.Warnings = append(status.Warnings, content.Warning("browser_launch_failed"))
	return status
}
