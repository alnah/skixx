package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/config"
	"github.com/alnah/skixx/internal/limits"
)

// ErrUnknownCommand reports a command name that is not registered.
var ErrUnknownCommand = errors.New("unknown command")

const noDependenciesAnnotation = "skixx.no_dependencies"

type rootFlags struct {
	Output        outputFlags
	Terminal      terminalFlags
	Runtime       config.RuntimeConfig
	ConfigPath    string
	AppliedConfig config.FieldSet
	Verbose       bool

	browserEngineSelected bool
	daemonBrowserEngine   string
}

// terminalFlags holds the global terminal interaction flags shared by every
// command: --no-input disables prompts, and --yes records explicit consent for
// destructive or approval-gated actions.
type terminalFlags struct {
	NoInput bool
	Yes     bool
}

// helpFlagValue records an explicit --help request. Root resolves the
// requested command path itself, so a mistyped path fails as an unknown
// command instead of printing root help. String always reports false because
// Cobra only reads it to decide whether to print help.
type helpFlagValue struct {
	requested bool
}

// String reports false so Cobra keeps executing root and lets root resolve the
// requested help path.
func (value *helpFlagValue) String() string { return "false" }

// Set records one --help value, accepting the bool forms pflag allows.
func (value *helpFlagValue) Set(raw string) error {
	requested, err := strconv.ParseBool(raw)
	if err != nil {
		return err
	}
	value.requested = requested
	return nil
}

// Type names the flag type so pflag renders --help as a bool flag.
func (value *helpFlagValue) Type() string { return "bool" }

// NewRootCommand builds the testable root CLI without exiting the process.
func NewRootCommand(deps Dependencies) *cobra.Command {
	options := newRootFlags()
	var versionFlag versionShortcut
	helpRequest := &helpFlagValue{}
	dependencyRuntime := newDefaultDependencyRuntime(options)
	catalog := NewCatalog()

	cmd := &cobra.Command{
		Use:               "skixx",
		Short:             "Skixx content discovery CLI",
		Args:              cobra.ArbitraryArgs,
		SilenceUsage:      true,
		SilenceErrors:     true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if helpRequest.requested {
				return nil
			}
			if versionFlag.active(cmd) {
				if err := versionFlag.validate(cmd, options.Output); err != nil {
					return renderCommandError(cmd, options.Output, err)
				}
				return nil
			}
			if err := loadConfigBeforeExecution(cmd, options); err != nil {
				return renderCommandError(cmd, options.Output, err)
			}
			options.browserEngineSelected = commandFlagChanged(cmd, browserEngineFlagName) ||
				options.AppliedConfig.BrowserEngine
			if _, err := parseBrowserEngine(options.Runtime.BrowserEngine); err != nil {
				return renderCommandError(cmd, options.Output, err)
			}
			if err := validateGlobalLimits(options); err != nil {
				return renderCommandError(cmd, options.Output, err)
			}
			if err := validateOutputTargets(cmd, options.Output, catalog); err != nil {
				return renderCommandError(cmd, options.Output, err)
			}
			if !commandSkipsDependencies(cmd) {
				dependencyRuntime.fill(&deps)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if helpRequest.requested {
				return renderRequestedHelp(cmd, args)
			}
			if versionFlag.active(cmd) {
				return renderVersion(cmd, options.Output)
			}
			if len(args) > 0 {
				return unknownCommandHelp(cmd, args)
			}
			if err := validateStandaloneOutputTargets(cmd); err != nil {
				return err
			}
			if err := cmd.Help(); err != nil {
				return fmt.Errorf("show root help: %w", err)
			}
			return nil
		},
	}

	cmd.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return renderCommandError(cmd, options.Output, newCommandError(
			codeInvalidArguments,
			err.Error(),
			err,
			"write command parse error",
		))
	})

	cmd.Flags().VarP(helpRequest, "help", "h", "help for skixx")
	cmd.Flags().Lookup("help").NoOptDefVal = "true"

	flags := cmd.PersistentFlags()
	limitOptions := &options.Runtime.Limits
	addBoolFlag(flags, &options.Output.Pretty, prettyFlagSpec)
	flags.DurationVar(&limitOptions.Timeout, "timeout", limitOptions.Timeout, timeoutFlagUsage)
	flags.IntVar(&limitOptions.Limit, limitFlagName, limitOptions.Limit, limitFlagUsage())
	flags.Int64Var(&limitOptions.MaxBytes, "max-bytes", limitOptions.MaxBytes, maxBytesFlagUsage)
	flags.StringVar(&options.Output.OutputPath, "output", "", "output JSON document path")
	flags.StringVar(&options.Output.OutputFile, artifactFlagName(ArtifactFile), "", artifactFlagDescription(ArtifactFile))
	flags.StringVar(
		&options.Output.OutputDir, artifactFlagName(ArtifactDirectory), "", artifactFlagDescription(ArtifactDirectory),
	)
	addBoolFlag(flags, &options.Terminal.NoInput, noInputFlagSpec)
	addBoolFlag(flags, &options.Terminal.Yes, yesFlagSpec)
	flags.StringVar(&options.ConfigPath, "config", "", "config file path; run skixx help config for the file format")
	flags.BoolVar(&options.Verbose, "verbose", false, "enable verbose logs")
	flags.IntVar(&limitOptions.Retries, "retries", limitOptions.Retries, retriesFlagUsage)
	flags.DurationVar(&limitOptions.RetryBase, "retry-base", limitOptions.RetryBase, retryBaseFlagUsage)
	flags.DurationVar(&limitOptions.RetryMax, "retry-max", limitOptions.RetryMax, retryMaxFlagUsage)
	versionFlag.register(cmd)

	addSearchCommands(cmd, options, &deps, catalog)
	addAudioCommands(cmd, options, &deps, catalog)
	addPDFCommands(cmd, options, &deps, catalog)
	addToolsCommands(cmd, options, &deps, catalog)
	addVersionCommand(cmd, options, catalog)
	addBrowserCommand(cmd, options, &deps, catalog)
	addDaemonCommand(cmd, options, catalog)
	addYouTubeCommand(cmd, options, &deps, catalog)
	addPodcastCommand(cmd, options, &deps, catalog)
	addEgressProxyCommand(cmd)
	schemaCmd := newSchemaCommand(catalog)
	// Attach the spec during root wiring so a standalone schema command lists only the catalog it was given.
	attachCommandSpec(catalog, schemaCmd, newCLISchemaCommandSpec())
	cmd.AddCommand(schemaCmd)
	installHelp(cmd, catalog)
	renderCommandErrors(cmd, &options.Output, dependencyRuntime.closeDependencies)
	instrumentCommandLogging(cmd, options)
	mustValidateCatalog(catalog, cmd)

	return cmd
}

func newRootFlags() *rootFlags {
	return &rootFlags{
		Runtime: config.RuntimeConfig{
			BrowserEngine:    string(browser.DefaultEngine),
			BrowserIsolation: string(browser.IsolationContainer),
			Limits:           limits.DefaultOptions(),
		},
		daemonBrowserEngine: string(browser.DefaultEngine),
	}
}

// newCommandGroup builds a command group that prints help without a subcommand
// and rejects unknown subcommands as unknown commands.
func newCommandGroup(use string, short string) *cobra.Command {
	group := &cobra.Command{Use: use, Short: short}
	group.RunE = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return cmd.Help()
		}
		return unknownCommandHelp(cmd, args)
	}
	return group
}

func newUnknownCommandError(commandName string) error {
	return newCommandError(
		codeUnknownCommand,
		fmt.Sprintf("unknown command: %s", commandName),
		fmt.Errorf("%w: %s", ErrUnknownCommand, commandName),
		"write unknown command error",
	)
}

func newInvalidArgumentsError(cause error) error {
	return newCommandError(codeInvalidArguments, cause.Error(), cause, "write command error")
}

func newConfigLoadError(path string, cause error) error {
	code := codeInvalidArguments
	if errors.Is(cause, config.ErrUnknownBrowserEngine) {
		code = codeBrowserEngineUnknown
	}
	return newCommandError(
		code,
		fmt.Sprintf("load config %q: %v", path, cause),
		cause,
		"write config error",
	)
}

func loadConfigBeforeExecution(cmd *cobra.Command, options *rootFlags) error {
	if options.ConfigPath == "" {
		return nil
	}

	fileConfig, err := config.LoadFile(options.ConfigPath)
	if err != nil {
		return newConfigLoadError(options.ConfigPath, err)
	}
	applyConfigSettings(cmd, options, fileConfig)
	return nil
}

func (options *rootFlags) configuredBrowserEngine() string {
	if options == nil {
		return ""
	}
	if engine := strings.TrimSpace(options.daemonBrowserEngine); engine != "" {
		return engine
	}
	return strings.TrimSpace(options.Runtime.BrowserEngine)
}

func applyConfigSettings(cmd *cobra.Command, options *rootFlags, fileConfig config.FileConfig) {
	if fileConfig.Presence.BrowserEngine {
		options.daemonBrowserEngine = fileConfig.Browser.Engine
	}
	merged, applied := config.MergeFileConfig(options.Runtime, fileConfig, changedConfigFields(cmd))
	options.Runtime = merged
	options.AppliedConfig = applied
}

func changedConfigFields(cmd *cobra.Command) config.FieldSet {
	root := cmd.Root()
	return config.FieldSet{
		BrowserEngine: commandFlagChanged(cmd, browserEngineFlagName),
		Timeout:       persistentFlagChanged(root, "timeout"),
		Limit:         persistentFlagChanged(root, limitFlagName),
		MaxBytes:      persistentFlagChanged(root, "max-bytes"),
		Retries:       persistentFlagChanged(root, "retries"),
		RetryBase:     persistentFlagChanged(root, "retry-base"),
		RetryMax:      persistentFlagChanged(root, "retry-max"),
	}
}

func commandFlagChanged(cmd *cobra.Command, name string) bool {
	if cmd == nil {
		return false
	}
	if flag := cmd.Flags().Lookup(name); flag != nil {
		return flag.Changed
	}
	if flag := cmd.InheritedFlags().Lookup(name); flag != nil {
		return flag.Changed
	}
	if flag := cmd.Root().PersistentFlags().Lookup(name); flag != nil {
		return flag.Changed
	}
	return false
}

func persistentFlagChanged(root *cobra.Command, name string) bool {
	flag := root.PersistentFlags().Lookup(name)
	return flag != nil && flag.Changed
}

func commandSkipsDependencies(cmd *cobra.Command) bool {
	return cmd.Annotations[noDependenciesAnnotation] == "true"
}

// markWithoutDependencies marks command as independent from configuration and runtime dependencies.
// Its pre-run shadows inherited hooks so the command stays side-effect free
// while still rejecting artifact flags it cannot honor.
func markWithoutDependencies(command *cobra.Command) {
	annotateCommand(command, noDependenciesAnnotation, "true")
	command.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		err := validateStandaloneOutputTargets(cmd)
		if err != nil {
			return renderCommandError(cmd, outputFlagsFromCommand(cmd), err)
		}
		return nil
	}
}
