package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// contractSchemaDocument mirrors the public cli_schema JSON contract.
type contractSchemaDocument struct {
	Type          string                  `json:"type"`
	SchemaVersion string                  `json:"schema_version"`
	GlobalFlags   []contractSchemaFlag    `json:"global_flags"`
	Commands      []contractSchemaCommand `json:"commands"`
}

// contractSchemaCommand mirrors one command entry of the public schema.
type contractSchemaCommand struct {
	ID           string                   `json:"id"`
	Path         []string                 `json:"path"`
	Description  string                   `json:"description"`
	Usage        string                   `json:"usage"`
	Effects      []string                 `json:"effects"`
	InputSchema  json.RawMessage          `json:"input_schema"`
	OutputSchema string                   `json:"output_schema"`
	Artifacts    []string                 `json:"artifacts"`
	OutputModes  []string                 `json:"output_modes"`
	Flags        []contractSchemaFlag     `json:"flags"`
	ExitCodes    []contractSchemaExitCode `json:"exit_codes"`
	Examples     []string                 `json:"examples"`
}

// contractSchemaFlag mirrors one flag entry of the public schema.
type contractSchemaFlag struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Required    bool   `json:"required"`
	Description string `json:"description"`
}

// contractSchemaExitCode mirrors one exit status entry of the public schema.
type contractSchemaExitCode struct {
	Code    int    `json:"code"`
	Meaning string `json:"meaning"`
}

// TestContractRootCatalogValidates requires every public command to be backed
// by a catalog spec whose path and flags match the Cobra tree. NewRootCommand
// must enforce this same validation at startup.
func TestContractRootCatalogValidates(t *testing.T) {
	root, document := contractSchemaForRoot(t)
	catalog := contractCatalog(t, document)

	if err := catalog.Validate(root); err != nil {
		t.Fatalf("validate root command catalog: %v", err)
	}
}

// TestContractPublicCommandsHaveCompleteSpecs requires one complete spec per
// executable non-hidden leaf command, with flags matching the Cobra tree.
func TestContractPublicCommandsHaveCompleteSpecs(t *testing.T) {
	root, document := contractSchemaForRoot(t)
	catalog := contractCatalog(t, document)

	for _, command := range document.Commands {
		for _, problem := range contractSpecProblems(command) {
			t.Errorf("schema %q: %s", command.ID, problem)
		}
	}

	for _, command := range contractPublicLeaves(root) {
		id := CommandID(command.Annotations[commandIDAnnotation])
		if id == "" {
			t.Errorf("command %q: missing catalog spec annotation", command.CommandPath())
			continue
		}
		spec, found := catalog.Lookup(id)
		if !found {
			t.Errorf("command %q: catalog spec %q not exposed in schema", command.CommandPath(), id)
			continue
		}
		if len(spec.Examples) == 0 {
			t.Errorf("command %q: catalog spec has no examples", command.CommandPath())
		}
		if err := catalog.validateExecutableCommand(command, root); err != nil {
			t.Errorf("command %q: %v", command.CommandPath(), err)
		}
	}
}

// TestContractSchemaExposesPublicSurface pins the stable public command IDs,
// including the daemon, schema, and help commands.
func TestContractSchemaExposesPublicSurface(t *testing.T) {
	_, document := contractSchemaForRoot(t)

	got := make([]CommandID, 0, len(document.Commands))
	for _, command := range document.Commands {
		got = append(got, CommandID(command.ID))
	}
	want := []CommandID{
		"audio.transcribe",
		"browser.capture.download",
		"browser.capture.pdf",
		"browser.capture.screenshot",
		"browser.engines",
		"browser.inspect.accessibility",
		"browser.inspect.challenge",
		"browser.inspect.metadata",
		"browser.interact.click",
		"browser.interact.type",
		"browser.interact.wait",
		"browser.maintenance.prune",
		"browser.maintenance.reap",
		"browser.page.close",
		"browser.page.list",
		"browser.page.open",
		"browser.page.select",
		"browser.session.connect",
		"browser.session.start",
		"browser.session.status",
		"browser.session.stop",
		"daemon.status",
		"daemon.stop",
		"help",
		"images.search",
		"pdf.extract-text",
		"podcast.audio",
		"podcast.episodes",
		"podcast.search",
		"podcast.transcribe",
		"podcast.transcript",
		"schema",
		"tools.check",
		"version",
		"videos.search",
		"web.fetch",
		"web.search",
		"youtube.audio",
		"youtube.metadata",
		"youtube.search",
		"youtube.subtitles",
	}
	if !slices.Equal(got, want) {
		t.Fatalf(
			"schema command IDs: missing %v, unexpected %v",
			contractDifference(want, got),
			contractDifference(got, want),
		)
	}
}

// TestContractLegacyPublicPathsAreAbsent rejects every superseded command path
// and the retired counting flags on the whole tree.
func TestContractLegacyPublicPathsAreAbsent(t *testing.T) {
	root, _ := contractSchemaForRoot(t)

	legacyPaths := [][]string{
		{"search"},
		{"fetch"},
		{"transcribe"},
		{"pdf2txt"},
		{"tools", "doctor"},
		{"browser", "start"},
		{"browser", "open"},
		{"browser", "pages"},
		{"browser", "close-page"},
		{"browser", "click"},
		{"browser", "input"},
		{"browser", "wait"},
		{"browser", "screenshot"},
		{"browser", "pdf"},
		{"browser", "download"},
		{"browser", "metadata"},
		{"browser", "ax-tree"},
		{"browser", "challenge"},
		{"browser", "prune"},
		{"browser", "reap"},
	}
	for _, path := range legacyPaths {
		if command := contractFindCommand(root, path); command != nil {
			t.Errorf("legacy command path %q still registered at %q", strings.Join(path, " "), command.CommandPath())
		}
	}

	legacyFlags := []string{"max-results", "count"}
	for _, command := range contractAllCommands(root) {
		for _, name := range legacyFlags {
			if commandFlagExists(command, name) {
				t.Errorf("command %q still exposes --%s", command.CommandPath(), name)
			}
		}
	}

	episodes := contractFindCommand(root, []string{"podcast", "episodes"})
	if episodes == nil {
		t.Fatal("command podcast episodes is not registered")
	}
	if episodes.Use != "episodes" {
		t.Fatalf("podcast episodes use = %q, want positional-free %q", episodes.Use, "episodes")
	}
}

// TestContractVersionHelpGolden keeps the rendered catalog help stable.
func TestContractVersionHelpGolden(t *testing.T) {
	stdout, stderr, err := executeRootCommand("version", "--help")
	if err != nil {
		t.Fatalf("execute version --help: %v\nstderr: %s", err, stderr)
	}
	if stderr != "" {
		t.Fatalf("version --help stderr = %q, want empty stderr", stderr)
	}
	if stdout != contractVersionHelpGolden {
		t.Fatalf("version --help output changed:\n--- got ---\n%s\n--- want ---\n%s", stdout, contractVersionHelpGolden)
	}
}

// TestContractVersionSchemaGolden keeps the machine-readable schema stable.
func TestContractVersionSchemaGolden(t *testing.T) {
	stdout, stderr, err := executeRootCommand("schema", "version")
	if err != nil {
		t.Fatalf("execute schema version: %v\nstderr: %s", err, stderr)
	}
	if stderr != "" {
		t.Fatalf("schema version stderr = %q, want empty stderr", stderr)
	}
	if stdout != contractVersionSchemaGolden {
		t.Fatalf("schema version output changed:\n--- got ---\n%s\n--- want ---\n%s", stdout, contractVersionSchemaGolden)
	}
}

// TestContractInvalidCatalogFailsValidation proves the startup gate rejects an
// executable public command that has no catalog spec.
func TestContractInvalidCatalogFailsValidation(t *testing.T) {
	root := &cobra.Command{Use: "skixx"}
	root.AddCommand(&cobra.Command{
		Use:  "orphan",
		RunE: func(*cobra.Command, []string) error { return nil },
	})

	if err := NewCatalog().Validate(root); err == nil {
		t.Fatal("validate executable command without catalog spec: error = nil, want error")
	}
}

// contractSchemaForRoot executes the schema command on a probe tree and returns
// a fresh, unexecuted root tree together with the decoded schema document.
func contractSchemaForRoot(t *testing.T) (*cobra.Command, contractSchemaDocument) {
	t.Helper()

	probe := NewRootCommand(defaultTestDependencies())
	var stdout bytes.Buffer
	probe.SetOut(&stdout)
	probe.SetErr(io.Discard)
	probe.SetArgs([]string{"schema"})
	if err := probe.Execute(); err != nil {
		t.Fatalf("execute schema: %v", err)
	}

	var document contractSchemaDocument
	if err := json.Unmarshal(stdout.Bytes(), &document); err != nil {
		t.Fatalf("decode schema JSON: %v\n%s", err, stdout.String())
	}
	if document.Type != "cli_schema" {
		t.Fatalf("schema type = %q, want cli_schema", document.Type)
	}
	if document.SchemaVersion != "1" {
		t.Fatalf("schema version = %q, want 1", document.SchemaVersion)
	}
	return NewRootCommand(defaultTestDependencies()), document
}

// contractCatalog rebuilds a catalog from the schema document for validation.
func contractCatalog(t *testing.T, document contractSchemaDocument) *Catalog {
	t.Helper()

	catalog := NewCatalog()
	for _, command := range document.Commands {
		spec := CommandSpec{
			ID:           CommandID(command.ID),
			Path:         slices.Clone(command.Path),
			Summary:      command.Description,
			Description:  command.Description,
			Usage:        command.Usage,
			Examples:     slices.Clone(command.Examples),
			Effects:      contractEffects(command.Effects),
			OutputSchema: command.OutputSchema,
			Artifacts:    contractArtifacts(command.Artifacts),
			InputSchema:  slices.Clone(command.InputSchema),
			Flags:        contractFlags(command.Flags),
			ExitCodes:    contractExitCodes(command.ExitCodes),
		}
		if err := catalog.Register(spec); err != nil {
			t.Fatalf("register schema spec %q: %v", command.ID, err)
		}
	}
	return catalog
}

// contractSpecProblems lists the mandatory fields missing from one schema spec.
func contractSpecProblems(command contractSchemaCommand) []string {
	var problems []string
	if strings.TrimSpace(command.Description) == "" {
		problems = append(problems, "description is required")
	}
	if strings.TrimSpace(command.Usage) == "" {
		problems = append(problems, "usage is required")
	}
	if strings.TrimSpace(command.OutputSchema) == "" {
		problems = append(problems, "output_schema is required")
	}
	if len(command.Effects) == 0 {
		problems = append(problems, "effects are required")
	}
	if len(command.Examples) == 0 {
		problems = append(problems, "examples are required")
	}
	return problems
}

// contractEffects converts schema effect names to catalog effects.
func contractEffects(names []string) []Effect {
	effects := make([]Effect, 0, len(names))
	for _, name := range names {
		effects = append(effects, Effect(name))
	}
	return effects
}

// contractArtifacts converts schema artifact names to catalog artifact kinds.
func contractArtifacts(names []string) []ArtifactKind {
	kinds := make([]ArtifactKind, 0, len(names))
	for _, name := range names {
		kinds = append(kinds, ArtifactKind(name))
	}
	return kinds
}

// contractFlags converts schema flags to catalog flags.
// Struct tags are ignored by conversion, so the shared field layout converts directly.
func contractFlags(flags []contractSchemaFlag) []FlagSpec {
	specs := make([]FlagSpec, 0, len(flags))
	for _, flag := range flags {
		specs = append(specs, FlagSpec(flag))
	}
	return specs
}

// contractExitCodes converts schema exit codes to catalog exit codes.
// Struct tags are ignored by conversion, so the shared field layout converts directly.
func contractExitCodes(exitCodes []contractSchemaExitCode) []ExitCodeSpec {
	specs := make([]ExitCodeSpec, 0, len(exitCodes))
	for _, exitCode := range exitCodes {
		specs = append(specs, ExitCodeSpec(exitCode))
	}
	return specs
}

// contractPublicLeaves returns executable, non-hidden leaf commands.
// Command groups render help but are not part of the public schema.
func contractPublicLeaves(root *cobra.Command) []*cobra.Command {
	var leaves []*cobra.Command
	var walk func(*cobra.Command)
	walk = func(command *cobra.Command) {
		if command.Hidden {
			return
		}
		children := command.Commands()
		if len(children) == 0 {
			if command.RunE != nil {
				leaves = append(leaves, command)
			}
			return
		}
		for _, child := range children {
			walk(child)
		}
	}
	walk(root)
	return leaves
}

// contractAllCommands returns root and every descendant, including hidden ones.
func contractAllCommands(root *cobra.Command) []*cobra.Command {
	commands := []*cobra.Command{root}
	for _, child := range root.Commands() {
		commands = append(commands, contractAllCommands(child)...)
	}
	return commands
}

// contractFindCommand returns the exact command path, or nil when absent.
func contractFindCommand(root *cobra.Command, path []string) *cobra.Command {
	current := root
	for _, name := range path {
		var next *cobra.Command
		for _, child := range current.Commands() {
			if child.Name() == name {
				next = child
				break
			}
		}
		if next == nil {
			return nil
		}
		current = next
	}
	return current
}

// contractDifference returns the items of want that are absent from got.
func contractDifference(want []CommandID, got []CommandID) []CommandID {
	var difference []CommandID
	for _, id := range want {
		if !slices.Contains(got, id) {
			difference = append(difference, id)
		}
	}
	return difference
}

// contractVersionHelpGolden is the stable catalog help for version.
const contractVersionHelpGolden = `skixx version - Print Skixx version

Summary:
  Print Skixx version

Usage:
  skixx version

When to use:
  Print the build version as a stable JSON document.

Output:
  schema: version
  kind: document
  modes: json
  flag --output string: accepted, writes the JSON document to a file; standard output by default
  flag --output-file string: rejected, this command writes no file artifact
  flag --output-dir string: rejected, this command writes no directory artifact

Streams:
  stdout: one JSON document on success; stderr stays empty
  stderr: one JSON error document and a non-zero exit code on failure
  warnings: always present in the JSON document; read them even when the exit code is 0
  invariant: data commands exiting 0 imply items, warnings, or one artifact on disk
  documents: version, schema, and tools check exit 0 without pack evidence

Effects:
  read_only

Flags:
  (none)

Examples:
  skixx version
  skixx version --pretty

Exit codes:
  0	success
  1	negative result
  2	invalid arguments
  3	local failure
  4	remote failure
  5	policy refusal

See also:
  skixx audio
  skixx browser
  skixx daemon
  skixx help
  skixx images
  skixx pdf
  skixx podcast
  skixx schema
  skixx tools
  skixx videos
  skixx web
  skixx youtube
`

// contractVersionSchemaGolden is the stable machine schema for version.
// It is split into concatenated literals only to keep every line short;
// the golden content is one compact JSON document followed by a newline.
const contractVersionSchemaGolden = `{"type":"cli_schema","schema_version":"1","global_flags":[` +
	`{"name":"config","type":"string","required":false,"description":` +
	`"config file path; run skixx help config for the file format"},` +
	`{"name":"limit","type":"int","required":false,"description":"maximum result count (1-20 inclusive, default 10)"},` +
	`{"name":"max-bytes","type":"int64","required":false,"description":` +
	`"maximum downloaded bytes (--max-bytes must be greater than 0)"},` +
	`{"name":"no-input","type":"bool","required":false,"description":"disable interactive approval prompts"},` +
	`{"name":"output","type":"string","required":false,"description":"output JSON document path"},` +
	`{"name":"pretty","type":"bool","required":false,"description":"pretty-print JSON output"},` +
	`{"name":"retries","type":"int","required":false,"description":` +
	`"retry count (--retries must be at least 0)"},` +
	`{"name":"retry-base","type":"duration","required":false,"description":` +
	`"base retry delay (--retry-base must be greater than 0 and must not exceed --retry-max)"},` +
	`{"name":"retry-max","type":"duration","required":false,"description":` +
	`"maximum retry delay (--retry-max must be greater than 0 and must be at least --retry-base)"},` +
	`{"name":"timeout","type":"duration","required":false,"description":` +
	`"command timeout (--timeout must be non-negative; 0 disables the timeout)"},` +
	`{"name":"verbose","type":"bool","required":false,"description":"enable verbose logs"},` +
	`{"name":"yes","type":"bool","required":false,"description":"approve the action without prompting"}],` +
	`"warning_codes":[` +
	`{"code":"automatic_fallback","description":` +
	`"Automatic captions were used because no published subtitle was written."},` +
	`{"code":"captcha_possible","description":"The page may be gated by a CAPTCHA challenge."},` +
	`{"code":"empty_page","description":"The page returned no visible text."},` +
	`{"code":"empty_result","description":"The command returned no items and no other warning."},` +
	`{"code":"fetch_failed","description":"At least one URL in a batch failed to fetch."},` +
	`{"code":"file_too_large","description":"A downloaded or extracted file exceeded the configured size limit."},` +
	`{"code":"language_unavailable","description":` +
	`"At least one requested language has no matching subtitle, or the run produced no subtitle."},` +
	`{"code":"login_required","description":` +
	`"The site requires authentication before it returns the requested content."},` +
	`{"code":"login_wall","description":` +
	`"The page body carries a password field, so content may be gated behind a login."},` +
	`{"code":"low_relevance","description":"No returned item carries every query term."},` +
	`{"code":"missing_artifact","description":"An artifact manifest was published without a file entry."},` +
	`{"code":"missing_required_tools","description":` +
	`"One or more required external tools are missing; the command still exits 0."},` +
	`{"code":"no_results","description":"The result list is empty."},` +
	`{"code":"no_text","description":"No text could be extracted from the source."},` +
	`{"code":"no_transcript_found","description":"No transcript matches the requested source."},` +
	`{"code":"ocr_failed","description":"The OCR pass failed to extract text."},` +
	`{"code":"ocr_used","description":"Text was recovered by an OCR pass."},` +
	`{"code":"partial_content","description":"Only part of the requested content was retrieved."},` +
	`{"code":"provider_rate_limited","description":"The provider refused or throttled the request."},` +
	`{"code":"text_unsupported","description":"Text extraction targets a file type it does not support."},` +
	`{"code":"timeout","description":"An operation exceeded its deadline."},` +
	`{"code":"tool_missing","description":"An external tool is missing; the affected check or command stays usable."},` +
	`{"code":"truncated","description":"Text or content reached the configured size budget and was cut."}],` +
	`"error_codes":[` +
	`{"code":"approval_denied","description":"An interactive approval was denied."},` +
	`{"code":"approval_required","description":"The command needs explicit approval."},` +
	`{"code":"audit_unavailable","description":"The audit recorder is unavailable."},` +
	`{"code":"browser_capability_unsupported","description":` +
	`"The browser engine does not support the requested capability."},` +
	`{"code":"browser_engine_not_installed","description":"The browser engine binary is not installed."},` +
	`{"code":"browser_engine_profile_mismatch","description":"The browser profile state belongs to another engine."},` +
	`{"code":"browser_engine_unavailable","description":"The browser engine failed to start."},` +
	`{"code":"browser_engine_unknown","description":"The browser engine name is unknown."},` +
	`{"code":"browser_isolation_unavailable","description":"The browser container runtime is unavailable."},` +
	`{"code":"browser_lifecycle_corrupt","description":"The persistent browser lifecycle is corrupt."},` +
	`{"code":"browser_lifecycle_unsupported","description":"The persistent browser lifecycle version is unsupported."},` +
	`{"code":"browser_state_corrupt","description":"The persistent browser state is corrupt."},` +
	`{"code":"browser_state_unavailable","description":"The persistent browser state is unavailable."},` +
	`{"code":"command_failed","description":"The command failed without a more specific code."},` +
	`{"code":"daemon_already_running","description":"A daemon is already running for this runtime directory."},` +
	`{"code":"daemon_config_mismatch","description":"The daemon configuration does not match the client."},` +
	`{"code":"daemon_method_failed","description":"The daemon rejected or failed a method call."},` +
	`{"code":"daemon_protocol_error","description":"The daemon protocol response is invalid."},` +
	`{"code":"daemon_unauthorized","description":"The daemon rejected the bearer token."},` +
	`{"code":"daemon_unavailable","description":"The local daemon is unavailable."},` +
	`{"code":"daemon_version_mismatch","description":"The daemon version does not match the client."},` +
	`{"code":"download_timeout","description":"A browser download timed out."},` +
	`{"code":"egress_blocked","description":"The destination is blocked by the egress policy."},` +
	`{"code":"element_not_interactive","description":"The selected element cannot receive the interaction."},` +
	`{"code":"file_too_large","description":"The file or response exceeds the byte limit."},` +
	`{"code":"format_unavailable","description":"The requested media format is unavailable."},` +
	`{"code":"invalid_arguments","description":"The command arguments are invalid."},` +
	`{"code":"navigation_failed","description":"The browser navigation failed."},` +
	`{"code":"page_limit_reached","description":"The persistent browser page limit was reached."},` +
	`{"code":"page_not_found","description":"The requested browser page does not exist."},` +
	`{"code":"policy_denied","description":"The browser policy denied the action."},` +
	`{"code":"rate_limited","description":"The upstream provider is rate limiting requests."},` +
	`{"code":"selector_not_found","description":"The selector or accessibility id was not found."},` +
	`{"code":"subtitles_missing","description":"No subtitle file was produced for the request."},` +
	`{"code":"unknown_command","description":"The command name is unknown."},` +
	`{"code":"video_unavailable","description":"The requested video is unavailable."}],` +
	`"commands":[` +
	`{"id":"version","path":["version"],"description":"Print Skixx version",` +
	`"usage":"skixx version","effects":["read_only"],` +
	`"input_schema":{"type":"object"},"output_schema":"version","output_kind":"document","artifacts":[],` +
	`"output_modes":["json"],"flags":[],` +
	`"exit_codes":[{"code":0,"meaning":"success"},{"code":1,"meaning":"negative result"},` +
	`{"code":2,"meaning":"invalid arguments"},{"code":3,"meaning":"local failure"},` +
	`{"code":4,"meaning":"remote failure"},{"code":5,"meaning":"policy refusal"}],` +
	`"examples":["skixx version","skixx version --pretty"]}],"next":{"version":[]},` +
	`"recipes":[{"id":"triage-environment","goal":"Check the binary, tools, daemon,` +
	` and browser before a browser run.","steps":[{"command":"tools.check"},{"command":"daemon.status"},` +
	`{"command":"browser.session.status"},{"command":"version"}],"signals":["missing_required_tools",` +
	`"tool_missing"],"cost":"4 calls","failure":"Fix missing tools before starting the browser."}]}` + "\n"
