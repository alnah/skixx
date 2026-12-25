package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/audit"
	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/config"
	"github.com/alnah/skixx/internal/supervisor"
)

type daemonFlags struct {
	RuntimeDir string
}

var runDaemon = supervisor.Run

// daemonErrorMappings maps daemon sentinels to their stable error document
// code. The first matching sentinel wins, so narrower errors precede broader
// ones.
var daemonErrorMappings = []struct {
	err  error
	code string
}{
	{err: browser.ErrPolicyDenied, code: codePolicyDenied},
	{err: browser.ErrApprovalRequired, code: "approval_required"},
	{err: browser.ErrEngineUnknown, code: codeBrowserEngineUnknown},
	{err: browser.ErrEngineNotInstalled, code: codeBrowserEngineNotInstalled},
	{err: browser.ErrEngineUnavailable, code: codeBrowserEngineUnavailable},
	{err: browser.ErrCapabilityUnsupported, code: codeBrowserCapabilityUnsupported},
	{err: browser.ErrEngineProfileMismatch, code: codeBrowserEngineProfileMismatch},
	{err: audit.ErrApprovalDenied, code: "approval_denied"},
	{err: audit.ErrApprovalNotTTY, code: "approval_required"},
	{err: audit.ErrUnavailable, code: "audit_unavailable"},
	{err: supervisor.ErrBrowserIsolationUnavailable, code: codeBrowserIsolationUnavailable},
	{err: supervisor.ErrDaemonUnavailable, code: "daemon_unavailable"},
	{err: supervisor.ErrDaemonVersion, code: "daemon_version_mismatch"},
	{err: supervisor.ErrDaemonConfig, code: "daemon_config_mismatch"},
	{err: supervisor.ErrDaemonAuth, code: "daemon_unauthorized"},
	{err: supervisor.ErrDaemonProtocol, code: "daemon_protocol_error"},
	{err: supervisor.ErrNavigationFailed, code: "navigation_failed"},
	{err: supervisor.ErrDaemonMethod, code: "daemon_method_failed"},
	{err: supervisor.ErrDaemonAlreadyRunning, code: "daemon_already_running"},
}

func addDaemonCommand(root *cobra.Command, rootOptions *rootFlags, catalog *Catalog) {
	flags := &daemonFlags{}
	daemonCmd := &cobra.Command{
		Use:   "daemon",
		Short: "Manage the local daemon",
	}
	daemonCmd.PersistentFlags().StringVar(&flags.RuntimeDir, "runtime-dir", "", "daemon runtime directory")
	daemonCmd.AddCommand(
		newDaemonRunCommand(rootOptions, flags),
		newDaemonStatusCommand(rootOptions, flags, catalog),
		newDaemonStopCommand(rootOptions, flags, catalog),
	)
	root.AddCommand(daemonCmd)
}

func newDaemonRunCommand(rootOptions *rootFlags, daemonOptions *daemonFlags) *cobra.Command {
	var browserBin string
	cmd := &cobra.Command{
		Use:    "run",
		Short:  "Run the local daemon",
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return newInvalidArgumentsError(errors.New("daemon run accepts no positional arguments"))
			}
			ctx, stop := daemonSignalContext(cmd.Context())
			defer stop()
			spec, err := daemonSpecFromEnvironment()
			if err != nil {
				return err
			}
			isolation := daemonConfigValue(spec.BrowserIsolation, rootOptions.Runtime.BrowserIsolation)
			engine := daemonConfigValue(spec.BrowserEngine, rootOptions.Runtime.BrowserEngine)
			configuredBrowserBin := ""
			if !isContainerIsolation(isolation) {
				configuredBrowserBin = daemonBrowserBinForEngine(engine, browserBin, rootOptions)
			} else if browserBin != "" {
				configuredBrowserBin = browserBin
			}
			return runDaemon(ctx, supervisor.RunOptions{
				RuntimeDir:             daemonOptions.runtimeDir(),
				Version:                version,
				BrowserBin:             configuredBrowserBin,
				BrowserEngine:          engine,
				BrowserBackend:         daemonConfigValue(spec.BrowserBackend, rootOptions.Runtime.BrowserBackend),
				BrowserIsolation:       isolation,
				BrowserMode:            daemonConfigValue(spec.BrowserMode, rootOptions.Runtime.BrowserMode),
				BrowserApprovalHosts:   daemonConfigList(spec.BrowserApprovalHosts, rootOptions.Runtime.BrowserApprovalHosts),
				BrowserCriticalActions: daemonConfigList(spec.BrowserCriticalActions, rootOptions.Runtime.BrowserCriticalActions),
				BrowserAllowHosts:      daemonConfigList(spec.BrowserAllowHosts, rootOptions.Runtime.BrowserAllowHosts),
				BrowserAllowPorts:      daemonConfigIntList(spec.BrowserAllowPorts, rootOptions.Runtime.BrowserAllowPorts),
				BrowserImage:           daemonConfigValue(spec.BrowserImage, rootOptions.Runtime.BrowserImage),
				BrowserSeccompProfile:  daemonConfigValue(spec.BrowserSeccompProfile, rootOptions.Runtime.BrowserSeccompProfile),
				AuditDir:               audit.DefaultDir(),
				LogPath:                supervisor.DefaultLogPath(),
				ProcessGuard:           true,
			})
		},
	}
	cmd.Flags().StringVar(&browserBin, "browser-bin", "", "browser binary path")
	markCommandWithoutDependencies(cmd)
	return cmd
}

func newDaemonStatusCommand(rootOptions *rootFlags, daemonOptions *daemonFlags, catalog *Catalog) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Show the local daemon status",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return newInvalidArgumentsError(errors.New("daemon status accepts no positional arguments"))
			}

			ctx, cancel := commandContext(cmd, rootOptions)
			defer cancel()
			status, health := inspectDaemon(ctx, daemonOptions.runtimeDir())
			return renderResult(cmd, rootOptions.Output, daemonStatusResult(status, health))
		},
	}
	attachCommandSpec(catalog, cmd, newDaemonStatusCommandSpec())
	markCommandWithoutDependencies(cmd)
	return cmd
}

func newDaemonStopCommand(rootOptions *rootFlags, daemonOptions *daemonFlags, catalog *Catalog) *cobra.Command {
	interaction := interactionFlags{}
	cmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop the local daemon",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return newInvalidArgumentsError(errors.New("daemon stop accepts no positional arguments"))
			}
			if err := rootOptions.Terminal.requireApproval(interaction.DryRun, "daemon stop"); err != nil {
				return err
			}

			ctx, cancel := commandContext(cmd, rootOptions)
			defer cancel()

			if interaction.DryRun {
				status, health := inspectDaemon(ctx, daemonOptions.runtimeDir())
				return renderResult(cmd, rootOptions.Output, daemonStatusDryRunResult(status, health))
			}

			client := daemonOptions.client()
			defer func() { _ = client.Close() }()

			if err := client.Shutdown(ctx); err != nil {
				return fmt.Errorf("stop daemon: %w", err)
			}
			return renderResult(cmd, rootOptions.Output, daemonStatusResult("stopped", nil))
		},
	}
	addInteractionFlags(cmd, &interaction)
	attachCommandSpec(catalog, cmd, newDaemonStopCommandSpec())
	markCommandWithoutDependencies(cmd)
	return cmd
}

// inspectDaemon reports missing, stale, or running, and returns health only for
// a running daemon that answered the health call. A missing or unreachable
// runtime yields nil health, so callers never publish stale readiness.
func inspectDaemon(ctx context.Context, runtimeDir string) (string, *supervisor.Health) {
	_, err := supervisor.ReadRuntime(runtimeDir)
	if errors.Is(err, os.ErrNotExist) {
		return "missing", nil
	}
	if err != nil {
		return "stale", nil
	}

	client := supervisor.NewClient(supervisor.ClientOptions{
		RuntimeDir:         runtimeDir,
		Version:            version,
		IgnoreDaemonConfig: true,
	})
	defer func() { _ = client.Close() }()

	health, err := client.Health(ctx)
	if err != nil {
		return "stale", nil
	}
	return "running", &health
}

func (flags *daemonFlags) runtimeDir() string {
	if flags == nil {
		return supervisor.DefaultRuntimeDir()
	}
	if runtimeDir := strings.TrimSpace(flags.RuntimeDir); runtimeDir != "" {
		return runtimeDir
	}
	return supervisor.DefaultRuntimeDir()
}

func (flags *daemonFlags) client() *supervisor.Client {
	return supervisor.NewClient(supervisor.ClientOptions{
		RuntimeDir: flags.runtimeDir(),
		Version:    version,
	})
}

// daemonErrorMapping returns the stable error code for err and the sentinel
// label used to dedupe err's message. It reports false when no sentinel in
// daemonErrorMappings matches err.
func daemonErrorMapping(err error) (string, string, bool) {
	for _, mapping := range daemonErrorMappings {
		if errors.Is(err, mapping.err) {
			return mapping.code, mapping.err.Error(), true
		}
	}
	return "", "", false
}

func daemonSpecFromEnvironment() (supervisor.DaemonSpec, error) {
	raw, ok := os.LookupEnv(supervisor.DaemonSpecEnv)
	if !ok || strings.TrimSpace(raw) == "" {
		return supervisor.DaemonSpec{}, nil
	}
	var spec supervisor.DaemonSpec
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		return supervisor.DaemonSpec{}, fmt.Errorf("decode daemon spec: %w", err)
	}
	return spec, nil
}

func daemonConfigList(configured []string, configValue []string) []string {
	if len(configured) > 0 {
		return configured
	}
	return configValue
}

func daemonConfigIntList(configured []int, configValue []int) []int {
	if len(configured) > 0 {
		return configured
	}
	return configValue
}

func daemonConfigValue(configured string, configValue string) string {
	if configured != "" {
		return configured
	}
	return configValue
}

func daemonBrowserBin(configured string, rootOptions *rootFlags) string {
	return daemonBrowserBinForEngine(rootOptions.Runtime.BrowserEngine, configured, rootOptions)
}

func daemonBrowserBinForEngine(engine string, configured string, rootOptions *rootFlags) string {
	if configured != "" {
		return configured
	}
	_, environmentSettings, _ := config.LoadFromEnv(nil)
	return resolvedBrowserBinForEngine(engine, rootOptions.Runtime.BrowserBin, environmentSettings)
}

func markCommandWithoutDependencies(cmd *cobra.Command) {
	annotateCommand(cmd, noDependenciesAnnotation, "true")
}
