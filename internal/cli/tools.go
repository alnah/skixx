package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/tools"
)

type toolsFlags struct {
	ToolsDir string
	Tools    []string
}

func addToolsCommands(root *cobra.Command, rootOptions *rootFlags, deps *Dependencies, catalog *Catalog) {
	options := toolsFlags{}

	toolsCmd := newCommandGroup("tools", "Inspect and manage external tools")

	checkCmd := &cobra.Command{
		Use:   "check",
		Short: "Report external tool status",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return newInvalidArgumentsError(errors.New("tools check accepts no positional arguments"))
			}
			if err := validateToolsDir(options.ToolsDir); err != nil {
				return err
			}
			selectedTools, err := parseSelectedTools(options.Tools)
			if err != nil {
				return err
			}
			ctx, cancel := commandContext(cmd, rootOptions)
			defer cancel()

			explicitPath := ""
			if strings.TrimSpace(rootOptions.Runtime.BrowserEngine) == rootOptions.configuredBrowserEngine() {
				explicitPath = rootOptions.Runtime.BrowserBin
			}
			doctorOptions := tools.DoctorOptions{
				ToolsDir:                   options.ToolsDir,
				RequiredTesseractLanguages: []string{"eng", "fra"},
				OnlyTools:                  selectedTools,
				Platform:                   tools.Platform{OS: runtime.GOOS},
				Browser: tools.BrowserDoctorOptions{
					Engine:                   rootOptions.Runtime.BrowserEngine,
					ExplicitPath:             explicitPath,
					SearchCommonInstallPaths: true,
				},
			}
			report, err := deps.Tools.Doctor(ctx, doctorOptions)
			if err != nil {
				return fmt.Errorf("%w: run tools check: %w", ErrNegativeResult, err)
			}

			// A completed check is a result: one JSON document on stdout and exit
			// code 0, even when the report marks a tool missing. The warning keeps
			// that outcome verifiable.
			report.Warnings = doctorWarnings(report)
			if err := renderResult(cmd, rootOptions.Output, report); err != nil {
				return fmt.Errorf("write tools check JSON: %w", err)
			}
			return nil
		},
	}
	checkCmd.Flags().StringVar(&options.ToolsDir, "tools-dir", "", "directory containing user-local tool binaries")
	checkCmd.Flags().StringArrayVar(&options.Tools, "tool", nil, "external tool to check; repeat for several tools")
	checkCmd.Flags().StringVar(
		&rootOptions.Runtime.BrowserEngine,
		browserEngineFlagName,
		rootOptions.Runtime.BrowserEngine,
		browserEngineFlagUsage,
	)
	attachCommandSpec(catalog, checkCmd, newToolsCheckCommandSpec())

	toolsCmd.AddCommand(checkCmd)
	root.AddCommand(toolsCmd)
}

// doctorWarnings returns a new warning slice: the report warnings plus one
// missing_required_tools warning when a required tool is absent. It never
// mutates report.Warnings and never repeats the code, so exit code 0 stays
// verifiable through a warning without failing a completed check.
func doctorWarnings(report tools.DoctorReport) []content.Warning {
	warnings := make([]content.Warning, 0, len(report.Warnings)+1)
	warnings = append(warnings, report.Warnings...)
	if len(report.MissingRequired()) == 0 || slices.Contains(warnings, content.WarningMissingRequiredTools) {
		return warnings
	}
	return append(warnings, content.WarningMissingRequiredTools)
}

// parseSelectedTools converts repeated --tool values into canonical tool names.
// No value means no filter. An unknown value fails with invalid_arguments and
// lists every accepted name.
func parseSelectedTools(names []string) ([]tools.ToolName, error) {
	if len(names) == 0 {
		return nil, nil
	}

	selected := make([]tools.ToolName, 0, len(names))
	for _, name := range names {
		toolName, ok := tools.ParseToolName(name)
		if !ok {
			return nil, newInvalidArgumentsError(fmt.Errorf(
				"unknown tool %q: valid tools are %s",
				name,
				validToolsText(),
			))
		}
		selected = append(selected, toolName)
	}
	return selected, nil
}

// validToolsText lists accepted tool names for user-facing error messages.
func validToolsText() string {
	names := tools.AllToolNames()
	texts := make([]string, 0, len(names))
	for _, name := range names {
		texts = append(texts, string(name))
	}
	return strings.Join(texts, ", ")
}

// newToolsCheckCommandSpec describes tools check in the catalog.
func newToolsCheckCommandSpec() CommandSpec {
	return CommandSpec{
		ID:      "tools.check",
		Path:    []string{"tools", "check"},
		Summary: "Report external tool status",
		Description: "Inspect external tool availability and report actionable warnings. " +
			"Writes one JSON report to stdout with an ok status and the missing_required list, " +
			"and exits with exit code 0 even when a tool is missing. Only a check that cannot " +
			"complete returns a JSON error document on stderr and exit code 1.",
		Usage: "skixx tools check [flags]",
		Examples: []string{
			"skixx tools check --pretty",
			"skixx tools check --tools-dir ~/.skixx/tools",
			"skixx tools check --tool ffmpeg --tool tesseract",
		},
		Effects:      []Effect{EffectLocalState},
		Idempotent:   true,
		OutputKind:   OutputJSON,
		OutputSchema: "tool_doctor",
		InputSchema:  json.RawMessage(`{"type":"object"}`),
		Flags: []FlagSpec{
			{Name: "tools-dir", Type: "string", Description: "directory containing user-local tool binaries"},
			{Name: "tool", Type: "stringArray", Description: "external tool to check; repeat for several tools"},
			{Name: browserEngineFlagName, Type: "string", Description: browserEngineFlagUsage},
		},
		ExitCodes: standardExitCodes(),
	}
}
