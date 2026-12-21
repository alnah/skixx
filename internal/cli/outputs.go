package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// outputFlags holds the global JSON document and artifact destinations.
type outputFlags struct {
	Pretty     bool
	OutputPath string
	OutputFile string
	OutputDir  string
}

// artifactKinds lists artifact destinations in flag declaration order.
var artifactKinds = []ArtifactKind{ArtifactFile, ArtifactDirectory}

// OutputMode names one output destination a command honors.
type OutputMode string

const (
	// OutputModeJSON reports --output, the JSON document destination every
	// command honors: a file, or standard output by default.
	OutputModeJSON OutputMode = "json"
	// OutputModeArtifactFile reports --output-file, which writes one file artifact.
	OutputModeArtifactFile OutputMode = "artifact_file"
	// OutputModeArtifactDir reports --output-dir, which writes directory artifacts.
	OutputModeArtifactDir OutputMode = "artifact_dir"
)

// outputModes returns the destinations spec honors: json always, then each
// declared artifact mode in artifactKinds order. The order is stable so help
// and schema publish the same sequence.
func outputModes(spec CommandSpec) []OutputMode {
	modes := []OutputMode{OutputModeJSON}
	for _, kind := range artifactKinds {
		if declaresArtifact(spec, kind) {
			modes = append(modes, artifactOutputMode(kind))
		}
	}
	return modes
}

// artifactOutputMode maps kind to its output mode. An unknown kind yields the
// empty mode, which no declared artifact produces.
func artifactOutputMode(kind ArtifactKind) OutputMode {
	switch kind {
	case ArtifactFile:
		return OutputModeArtifactFile
	case ArtifactDirectory:
		return OutputModeArtifactDir
	default:
		return ""
	}
}

// outputModeNames returns outputModes(spec) as plain strings for help and
// schema rendering.
func outputModeNames(spec CommandSpec) []string {
	modes := outputModes(spec)
	names := make([]string, 0, len(modes))
	for _, mode := range modes {
		names = append(names, string(mode))
	}
	return names
}

// stdoutOutputPath is the --output value that selects standard output.
// Artifact flags reject it: only --output can select standard output.
const stdoutOutputPath = "-"

// sortedArtifactKinds returns a sorted copy of artifacts for help and schema.
// Sorting keeps both surfaces stable and places directory before file.
func sortedArtifactKinds(artifacts []ArtifactKind) []ArtifactKind {
	sorted := append(make([]ArtifactKind, 0, len(artifacts)), artifacts...)
	slices.Sort(sorted)
	return sorted
}

// artifactValue returns the destination selected by output for kind.
func artifactValue(output outputFlags, kind ArtifactKind) string {
	switch kind {
	case ArtifactFile:
		return output.OutputFile
	case ArtifactDirectory:
		return output.OutputDir
	default:
		return ""
	}
}

// artifactFlagName returns the global flag that selects kind.
func artifactFlagName(kind ArtifactKind) string {
	switch kind {
	case ArtifactFile:
		return "output-file"
	case ArtifactDirectory:
		return "output-dir"
	default:
		return ""
	}
}

// isArtifactDestinationFlag reports whether name selects an artifact
// destination. The schema publishes these flags per command, never as global
// flags, so a command that writes no artifact is never promised one.
func isArtifactDestinationFlag(name string) bool {
	for _, kind := range artifactKinds {
		if artifactFlagName(kind) == name {
			return true
		}
	}
	return false
}

// artifactFlagSpec returns the catalog flag that selects kind.
// required reports whether the command refuses to run without the destination.
func artifactFlagSpec(kind ArtifactKind, required bool) FlagSpec {
	return FlagSpec{
		Name:        artifactFlagName(kind),
		Type:        "string",
		Required:    required,
		Description: artifactFlagDescription(kind),
	}
}

// artifactFlagDescription documents the artifact flag that selects kind.
func artifactFlagDescription(kind ArtifactKind) string {
	switch kind {
	case ArtifactFile:
		return "write the command artifact to a file"
	case ArtifactDirectory:
		return "write the command artifacts to a directory"
	default:
		return ""
	}
}

// artifactOutputHelpLine renders the Output line for the artifact flag that
// selects kind. A rejected flag is named explicitly so help never promises a
// destination the command refuses.
func artifactOutputHelpLine(kind ArtifactKind, accepted bool) string {
	line := "flag --" + artifactFlagName(kind) + " string: "
	if accepted {
		return line + "accepted, writes the " + string(kind) + " artifact"
	}
	return line + "rejected, this command writes no " + string(kind) + " artifact"
}

// declaresArtifact reports whether spec declares the artifact destination kind.
func declaresArtifact(spec CommandSpec, kind ArtifactKind) bool {
	return slices.Contains(spec.Artifacts, kind)
}

// commandArtifacts returns the artifact destinations declared by command.
func commandArtifacts(cmd *cobra.Command, catalog *Catalog) []ArtifactKind {
	spec, found := lookupCommandSpec(cmd, catalog)
	if !found {
		return nil
	}
	return spec.Artifacts
}

// validateOutputTargets rejects conflicting or unsupported artifact destinations
// before any command handler runs. A nil catalog accepts no artifact destination,
// which is the contract of commands that write no artifacts.
func validateOutputTargets(cmd *cobra.Command, output outputFlags, catalog *Catalog) error {
	if err := validateArtifactDestinations(output); err != nil {
		return err
	}
	if cmd == cmd.Root() {
		return nil
	}
	return validateArtifactTargets(cmd, output, commandArtifacts(cmd, catalog))
}

// validateStandaloneOutputTargets rejects every artifact flag on commands that
// write no artifacts and never load global configuration.
func validateStandaloneOutputTargets(cmd *cobra.Command) error {
	return validateOutputTargets(cmd, outputFlagsFromCommand(cmd), nil)
}

// validateArtifactDestinations rejects artifact destinations that no command can
// honor: mutually exclusive flags and the stdout path reserved by --output.
// Rejecting the dash keeps producers from creating a literal "-" file or directory.
func validateArtifactDestinations(output outputFlags) error {
	if output.OutputFile != "" && output.OutputDir != "" {
		return newInvalidArgumentsError(
			errors.New("--output-file and --output-dir are mutually exclusive"),
		)
	}
	for _, kind := range artifactKinds {
		if artifactValue(output, kind) != stdoutOutputPath {
			continue
		}
		return newInvalidArgumentsError(fmt.Errorf(
			"--%s does not accept %q: standard output is selected by --output %s",
			artifactFlagName(kind),
			stdoutOutputPath,
			stdoutOutputPath,
		))
	}
	return nil
}

// validateArtifactTargets rejects artifact destinations the command does not
// accept and names the accepted output flags in the hint.
func validateArtifactTargets(cmd *cobra.Command, output outputFlags, accepted []ArtifactKind) error {
	for _, kind := range artifactKinds {
		if artifactValue(output, kind) == "" || slices.Contains(accepted, kind) {
			continue
		}
		return outputFlagHint(cmd, artifactFlagName(kind), accepted)
	}
	return nil
}

// acceptedOutputHint returns one hint sentence naming --output and every
// artifact flag in accepted. It never names a flag the command rejects, so a
// refusal teaches the valid destinations instead of leaving a bare error.
func acceptedOutputHint(accepted []ArtifactKind) string {
	var hint strings.Builder
	hint.WriteString("write the JSON document with --output")
	for _, kind := range artifactKinds {
		if slices.Contains(accepted, kind) {
			hint.WriteString(", or write the " + string(kind) + " artifact with --" + artifactFlagName(kind))
		}
	}
	return hint.String()
}

// outputFlagHint returns an invalid_arguments command error naming --name as
// refused by cmd. The hint lists the output flags cmd accepts.
func outputFlagHint(cmd *cobra.Command, name string, accepted []ArtifactKind) error {
	message := fmt.Sprintf("%s does not accept --%s", cmd.CommandPath(), name)
	return &commandError{
		cause:        errors.New(message),
		code:         codeInvalidArguments,
		message:      message,
		hint:         acceptedOutputHint(accepted),
		docs:         "skixx help",
		writeContext: "write command error",
	}
}

// outputFlagsFromCommand returns the global output flags already parsed on cmd.
func outputFlagsFromCommand(cmd *cobra.Command) outputFlags {
	pretty, _ := cmd.Flags().GetBool("pretty")
	outputPath, _ := cmd.Flags().GetString("output")
	outputFile, _ := cmd.Flags().GetString("output-file")
	outputDir, _ := cmd.Flags().GetString("output-dir")
	return outputFlags{
		Pretty:     pretty,
		OutputPath: outputPath,
		OutputFile: outputFile,
		OutputDir:  outputDir,
	}
}

// renderResult writes one command JSON document to stdout or --output.
// Artifact commands pass their manifest through the same destination contract.
// Item warnings are aggregated first so the success invariant reads the final
// warning list and every rendered pack is verifiable.
func renderResult(cmd *cobra.Command, output outputFlags, value any) error {
	return renderDocument(cmd.OutOrStdout(), output, ensureVerifiableResult(aggregateItemWarnings(value)))
}

// renderDocument writes value as one JSON document. An empty OutputPath and the
// stdoutOutputPath dash both select stdout; any other path selects a file.
func renderDocument(stdout io.Writer, output outputFlags, value any) error {
	if output.OutputPath != "" && output.OutputPath != stdoutOutputPath {
		return writeResultDocument(output, value)
	}
	if err := writeJSON(stdout, output.Pretty, value); err != nil {
		return fmt.Errorf("write command JSON: %w", err)
	}
	return nil
}

// writeResultDocument encodes value into output.OutputPath and creates the private
// parent directories of that document.
func writeResultDocument(output outputFlags, value any) error {
	var data bytes.Buffer
	if err := writeJSON(&data, output.Pretty, value); err != nil {
		return fmt.Errorf("encode output JSON: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(output.OutputPath), artifactDirectoryMode); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	if err := writeOutputFile(output.OutputPath, data.Bytes()); err != nil {
		return fmt.Errorf("write output JSON: %w", err)
	}
	return nil
}

// writeOutputFile writes one artifact file with owner-only permissions.
// It creates no directory: callers prepare the destination with prepareArtifactFile.
// It forces the mode after the write because truncating an existing file keeps
// its earlier permissions.
func writeOutputFile(path string, data []byte) error {
	if err := os.WriteFile(path, data, artifactFileMode); err != nil {
		return err
	}
	if err := os.Chmod(path, artifactFileMode); err != nil {
		return fmt.Errorf("secure artifact permissions: %w", err)
	}
	return nil
}
