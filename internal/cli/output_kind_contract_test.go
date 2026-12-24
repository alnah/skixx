package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

// outputKindSchemaCommand mirrors the output_kind contract of one schema entry.
type outputKindSchemaCommand struct {
	ID           string   `json:"id"`
	Path         []string `json:"path"`
	OutputSchema string   `json:"output_schema"`
	Artifacts    []string `json:"artifacts"`
	OutputKind   string   `json:"output_kind"`
}

// outputKindSchemaDocument mirrors the schema entries carrying output_kind.
type outputKindSchemaDocument struct {
	Commands []outputKindSchemaCommand `json:"commands"`
}

// outputKindCommands returns the published schema entries keyed by command ID.
func outputKindCommands(t *testing.T) map[CommandID]outputKindSchemaCommand {
	t.Helper()

	stdout, stderr, err := executeRootCommand("schema")
	if err != nil {
		t.Fatalf("execute schema: %v\nstderr: %s", err, stderr)
	}
	var document outputKindSchemaDocument
	if err := json.Unmarshal([]byte(stdout), &document); err != nil {
		t.Fatalf("decode schema JSON: %v\n%s", err, stdout)
	}
	commands := make(map[CommandID]outputKindSchemaCommand, len(document.Commands))
	for _, command := range document.Commands {
		commands[CommandID(command.ID)] = command
	}
	return commands
}

// TestSchemaPublishesOutputKindForEveryCommand requires every one of the 41
// public commands to publish output_kind, so callers know whether the success
// invariant applies. Documents such as version, schema, and tools check are
// not data commands, while web search stays a pack.
func TestSchemaPublishesOutputKindForEveryCommand(t *testing.T) {
	commands := outputKindCommands(t)
	if len(commands) != 41 {
		t.Fatalf("schema commands = %d, want 41", len(commands))
	}

	known := map[string]bool{"pack": true, "document": true, "artifact": true}
	for id, command := range commands {
		if !known[command.OutputKind] {
			t.Errorf("command %q output_kind = %q, want one of pack, document, artifact", id, command.OutputKind)
		}
	}

	wantKinds := map[CommandID]string{
		"version":                    "document",
		"schema":                     "document",
		"tools.check":                "document",
		"web.search":                 "pack",
		"browser.capture.screenshot": "artifact",
	}
	for id, want := range wantKinds {
		command, found := commands[id]
		if !found {
			t.Errorf("schema has no command %q", id)
			continue
		}
		if command.OutputKind != want {
			t.Errorf("command %q output_kind = %q, want %q", id, command.OutputKind, want)
		}
	}
}

// TestHelpPublishesSchemaOutputKind requires every command help page to render
// the same kind the schema publishes, so the human and machine contracts agree.
func TestHelpPublishesSchemaOutputKind(t *testing.T) {
	commands := outputKindCommands(t)

	for id, command := range commands {
		t.Run(string(id), func(t *testing.T) {
			stdout, stderr, err := executeRootCommand(append(cloneSlice(command.Path), "--help")...)
			if err != nil {
				t.Fatalf("execute help for %q: %v\nstderr: %s", id, err, stderr)
			}
			if got := helpOutputKind(t, stdout); got != command.OutputKind {
				t.Fatalf("help kind for %q = %q, want schema output_kind %q\n%s",
					id, got, command.OutputKind, stdout)
			}
		})
	}
}

// helpOutputKind returns the kind line of the Output section, or "" when absent.
func helpOutputKind(t *testing.T, help string) string {
	t.Helper()

	inOutput := false
	for line := range strings.SplitSeq(help, "\n") {
		if line == "Output:" {
			inOutput = true
			continue
		}
		if !inOutput {
			continue
		}
		if line == "" || !strings.HasPrefix(line, "  ") {
			break
		}
		if value, found := strings.CutPrefix(line, "  kind: "); found {
			return value
		}
	}
	return ""
}

// TestDocumentCommandsSucceedWithoutPackEvidence requires version, schema, and
// a completed tools check to exit 0 with zero items, warnings, and artifacts,
// because the success invariant applies to data commands only.
func TestDocumentCommandsSucceedWithoutPackEvidence(t *testing.T) {
	commands := outputKindCommands(t)

	cases := []struct {
		id   CommandID
		args []string
	}{
		{id: "version", args: []string{"version"}},
		{id: "schema", args: []string{"schema"}},
		{id: "tools.check", args: []string{"tools", "check", "--tools-dir", t.TempDir()}},
	}
	for _, test := range cases {
		t.Run(string(test.id), func(t *testing.T) {
			if got := commands[test.id].OutputKind; got != "document" {
				t.Fatalf("command %q output_kind = %q, want document", test.id, got)
			}

			stdout, stderr, err := newCommandHarness().execute(test.args...)
			if err != nil {
				t.Fatalf("execute %q: %v\nstderr: %s", test.id, err, stderr)
			}
			if stderr != "" {
				t.Fatalf("stderr = %q, want empty stderr on success", stderr)
			}
			if strings.TrimSpace(stdout) == "" {
				t.Fatalf("%q returned empty stdout on success", test.id)
			}

			var document map[string]any
			if err := json.Unmarshal([]byte(stdout), &document); err != nil {
				t.Fatalf("decode %q stdout: %v\n%s", test.id, err, stdout)
			}
			if items, found := document["items"].([]any); found && len(items) > 0 {
				t.Fatalf("%q returned %d items, want a document without pack evidence", test.id, len(items))
			}
			if warnings, found := document["warnings"].([]any); found && len(warnings) > 0 {
				t.Fatalf("%q returned warnings %v, want none", test.id, warnings)
			}
			if _, found := document["artifacts"]; found {
				t.Fatalf("%q returned artifacts, want a document without artifact evidence", test.id)
			}
		})
	}
}

// TestStreamsInvariantIsScopedToDataCommands requires the published stream
// contract to limit the success invariant to data commands, so document
// commands such as version are not accused of violating it, while packs keep
// their items, warnings, or artifact guarantee.
func TestStreamsInvariantIsScopedToDataCommands(t *testing.T) {
	helpPages := map[string][]string{
		"root":        {"--help"},
		"version":     {"version", "--help"},
		"schema":      {"schema", "--help"},
		"tools check": {"tools", "check", "--help"},
		"web search":  {"web", "search", "--help"},
	}
	for name, args := range helpPages {
		t.Run(name, func(t *testing.T) {
			stdout, stderr, err := executeRootCommand(args...)
			if err != nil {
				t.Fatalf("execute %v: %v\nstderr: %s", args, err, stderr)
			}

			invariant := ""
			for _, entry := range parseHelpStreamsSection(t, stdout) {
				if strings.HasPrefix(entry, "invariant:") {
					invariant = strings.ToLower(entry)
					break
				}
			}
			if invariant == "" {
				t.Fatalf("Streams section has no invariant line:\n%s", stdout)
			}
			if !strings.Contains(invariant, "data command") {
				t.Errorf("invariant line %q does not scope the contract to data commands", invariant)
			}
			if strings.Contains(invariant, "exit code 0 implies items") {
				t.Errorf("invariant line %q still states the global contract", invariant)
			}
			if !strings.Contains(invariant, "items") || !strings.Contains(invariant, "artifact") {
				t.Errorf("invariant line %q dropped the pack guarantee", invariant)
			}
		})
	}
}
