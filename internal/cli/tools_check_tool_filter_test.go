package cli

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// toolsCheckToolNames lists every external tool accepted by --tool.
var toolsCheckToolNames = []string{
	"yt-dlp",
	"ffmpeg",
	"ffprobe",
	"pdftotext",
	"ocrmypdf",
	"tesseract",
	"trafilatura",
	"browser",
}

func TestToolsCheckToolFlagSelectsOnlyNamedTool(t *testing.T) {
	for _, name := range toolsCheckToolNames {
		t.Run(name, func(t *testing.T) {
			names := runToolsCheckWithRealDoctor(t, "--tool", name)

			want := []string{name}
			if !slices.Equal(names, want) {
				t.Fatalf("tools = %v, want only %v", names, want)
			}
		})
	}
}

func TestToolsCheckRepeatedToolFlagsSelectOnlyNamedTools(t *testing.T) {
	names := runToolsCheckWithRealDoctor(t, "--tool", "yt-dlp", "--tool", "tesseract")

	want := []string{"tesseract", "yt-dlp"}
	if !slices.Equal(names, want) {
		t.Fatalf("tools = %v, want only %v", names, want)
	}
}

func TestToolsCheckRejectsUnknownToolNameBeforeDoctor(t *testing.T) {
	harness := newCommandHarness()
	recorder := &recordingToolsDoctor{}
	harness.deps.Tools = recorder

	stdout, stderr, err := harness.execute(
		"tools", "check",
		"--tool", "not-a-tool",
		"--tools-dir", t.TempDir(),
	)
	if err == nil {
		t.Fatal("execute tools check with unknown --tool: error = nil, want invalid_arguments")
	}
	if got := ExitCode(err); got != exitInvalidArgument {
		t.Fatalf("ExitCode(%v) = %d, want %d", err, got, exitInvalidArgument)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty stdout for invalid arguments", stdout)
	}
	if recorder.calls != 0 {
		t.Fatalf("Doctor calls = %d, want 0 before tool name validation", recorder.calls)
	}

	document := decodeSingleJSONErrorDocument(t, stderr)
	if document.Type != "error" {
		t.Fatalf("type = %q, want error", document.Type)
	}
	if document.Error.Code != codeInvalidArguments {
		t.Fatalf("error.code = %q, want %q", document.Error.Code, codeInvalidArguments)
	}
	if !strings.Contains(document.Error.Message, "not-a-tool") {
		t.Fatalf("error.message = %q, want it to name %q", document.Error.Message, "not-a-tool")
	}
	for _, name := range toolsCheckToolNames {
		if !strings.Contains(document.Error.Message, name) {
			t.Errorf("error.message = %q, want it to name valid tool %q", document.Error.Message, name)
		}
	}
}

// runToolsCheckWithRealDoctor executes tools check against the real doctor and
// returns the sorted tool names rendered in its JSON document.
func runToolsCheckWithRealDoctor(t *testing.T, extraArgs ...string) []string {
	t.Helper()

	t.Setenv("PATH", t.TempDir())
	t.Setenv("ROD_BROWSER_BIN", filepath.Join(t.TempDir(), "missing-chromium"))
	t.Setenv("SKIXX_TRAFILATURA_PYTHON", filepath.Join(t.TempDir(), "missing-python"))

	harness := newCommandHarness()
	harness.deps.Tools = toolsAdapter{}

	args := append([]string{"tools", "check", "--tools-dir", t.TempDir()}, extraArgs...)
	stdout, stderr, err := harness.execute(args...)
	if err != nil {
		t.Fatalf("execute %q: %v, want a completed check\nstdout: %s\nstderr: %s",
			strings.Join(args, " "), err, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("execute %q stderr = %q, want empty stderr", strings.Join(args, " "), stderr)
	}

	if strings.TrimSpace(stdout) == "" {
		t.Fatal("tools check JSON payload is empty")
	}

	return decodeToolDoctorToolNames(t, stdout)
}

func decodeToolDoctorToolNames(t *testing.T, payload string) []string {
	t.Helper()

	var document struct {
		Type  string `json:"type"`
		Tools []struct {
			Tool string `json:"tool"`
		} `json:"tools"`
	}
	if err := json.Unmarshal([]byte(payload), &document); err != nil {
		t.Fatalf("decode tools doctor JSON %q: %v", payload, err)
	}
	if document.Type != "tool_doctor" {
		t.Fatalf("type = %q, want tool_doctor", document.Type)
	}

	names := make([]string, 0, len(document.Tools))
	for _, status := range document.Tools {
		names = append(names, status.Tool)
	}
	slices.Sort(names)
	return names
}
