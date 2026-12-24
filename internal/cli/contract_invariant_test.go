package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/podcast"
)

// invariantPaths holds the files and directories one invariant command needs.
type invariantPaths struct {
	dir          string
	artifactFile string
	artifactDir  string
	runtimeDir   string
	audioFile    string
	pdfFile      string
}

// newInvariantPaths creates one isolated set of inputs and destinations.
func newInvariantPaths(t *testing.T) invariantPaths {
	t.Helper()

	dir := t.TempDir()
	paths := invariantPaths{
		dir:          dir,
		artifactFile: filepath.Join(dir, "artifact.bin"),
		artifactDir:  filepath.Join(dir, "artifacts"),
		runtimeDir:   filepath.Join(dir, "run"),
		audioFile:    filepath.Join(dir, "input.mp3"),
		pdfFile:      filepath.Join(dir, "input.pdf"),
	}
	if err := os.WriteFile(paths.audioFile, []byte("audio"), 0o600); err != nil {
		t.Fatalf("write audio input: %v", err)
	}
	if err := os.WriteFile(paths.pdfFile, []byte("%PDF-1.4\n"), 0o600); err != nil {
		t.Fatalf("write pdf input: %v", err)
	}
	return paths
}

// invariantCase is one public command invocation used by the success matrix
// and the published-flag audit.
type invariantCase struct {
	id         CommandID
	args       func(invariantPaths) []string
	setup      func(*commandHarness)
	auditSetup func(*commandHarness)
}

// invariantTranscriptPodcast records the transcript request and returns one
// item, so flag routing stays observable.
type invariantTranscriptPodcast struct {
	fakePodcast
	transcript podcast.TranscriptRequest
}

func (fake *invariantTranscriptPodcast) EpisodeTranscript(
	_ context.Context,
	request podcast.TranscriptRequest,
) (podcast.TranscriptDocument, error) {
	fake.transcript = request
	return podcast.TranscriptDocument{
		URL:      "https://example.test/transcript",
		Warnings: []content.Warning{},
	}, nil
}

// invariantCases returns one invocation per public leaf command.
func invariantCases() []invariantCase {
	maintenanceSetup := func(harness *commandHarness) {
		harness.browser.maintenance = browser.ReapReport{Failed: 1}
	}

	return []invariantCase{
		{
			id: "audio.transcribe",
			args: func(paths invariantPaths) []string {
				return []string{"audio", "transcribe", paths.audioFile}
			},
		},
		{
			id: "browser.engines",
			args: func(invariantPaths) []string {
				return []string{"browser", "engines"}
			},
		},
		{
			id: "browser.capture.download",
			args: func(paths invariantPaths) []string {
				return []string{
					"browser", "capture", "download", "a.save",
					"--output-file", paths.artifactFile, "--yes",
				}
			},
		},
		{
			id: "browser.capture.pdf",
			args: func(paths invariantPaths) []string {
				return []string{
					"browser", "capture", "pdf", "https://example.test/page",
					"--output-file", paths.artifactFile, "--yes",
				}
			},
		},
		{
			id: "browser.capture.screenshot",
			args: func(paths invariantPaths) []string {
				return []string{
					"browser", "capture", "screenshot", "https://example.test/page",
					"--output-file", paths.artifactFile, "--yes",
				}
			},
		},
		{
			id:   "browser.inspect.accessibility",
			args: func(invariantPaths) []string { return []string{"browser", "inspect", "accessibility"} },
		},
		{
			id:   "browser.inspect.challenge",
			args: func(invariantPaths) []string { return []string{"browser", "inspect", "challenge"} },
		},
		{
			id: "browser.inspect.metadata",
			args: func(invariantPaths) []string {
				return []string{"browser", "inspect", "metadata", "https://example.test/page"}
			},
		},
		{
			id: "browser.interact.click",
			args: func(invariantPaths) []string {
				return []string{"browser", "interact", "click", "#accept", "--yes"}
			},
		},
		{
			id: "browser.interact.type",
			args: func(invariantPaths) []string {
				return []string{"browser", "interact", "type", "textarea", "hello", "--yes"}
			},
		},
		{
			id: "browser.interact.wait",
			args: func(invariantPaths) []string {
				return []string{"browser", "interact", "wait", ".ready", "--yes"}
			},
		},
		{
			id: "browser.maintenance.prune",
			args: func(invariantPaths) []string {
				return []string{"browser", "maintenance", "prune", "--dry-run", "--yes"}
			},
			setup: maintenanceSetup,
		},
		{
			id: "browser.maintenance.reap",
			args: func(invariantPaths) []string {
				return []string{"browser", "maintenance", "reap", "--all", "--dry-run", "--yes"}
			},
			setup: maintenanceSetup,
		},
		{
			id: "browser.page.close",
			args: func(invariantPaths) []string {
				return []string{"browser", "page", "close", "page-1", "--yes"}
			},
		},
		{
			id:   "browser.page.list",
			args: func(invariantPaths) []string { return []string{"browser", "page", "list"} },
		},
		{
			id: "browser.page.open",
			args: func(invariantPaths) []string {
				return []string{"browser", "page", "open", "https://example.test/page", "--yes"}
			},
		},
		{
			id: "browser.page.select",
			args: func(invariantPaths) []string {
				return []string{"browser", "page", "select", "page-1"}
			},
		},
		{
			id: "browser.session.connect",
			args: func(invariantPaths) []string {
				return []string{"browser", "session", "connect", "127.0.0.1:9222", "--scope", "local"}
			},
		},
		{
			id:   "browser.session.start",
			args: func(invariantPaths) []string { return []string{"browser", "session", "start"} },
		},
		{
			id:   "browser.session.status",
			args: func(invariantPaths) []string { return []string{"browser", "session", "status"} },
		},
		{
			id: "browser.session.stop",
			args: func(invariantPaths) []string {
				return []string{"browser", "session", "stop", "--yes"}
			},
		},
		{
			id: "daemon.status",
			args: func(paths invariantPaths) []string {
				return []string{"daemon", "status", "--runtime-dir", paths.runtimeDir}
			},
		},
		{
			id: "daemon.stop",
			args: func(paths invariantPaths) []string {
				return []string{
					"daemon", "stop", "--dry-run", "--yes", "--runtime-dir", paths.runtimeDir,
				}
			},
		},
		{
			id:   "help",
			args: func(invariantPaths) []string { return []string{"help", "--json"} },
		},
		{
			id: "images.search",
			args: func(invariantPaths) []string {
				return []string{"images", "search", "skixx"}
			},
		},
		{
			id: "pdf.extract-text",
			args: func(paths invariantPaths) []string {
				return []string{"pdf", "extract-text", paths.pdfFile}
			},
		},
		{
			id: "podcast.audio",
			args: func(paths invariantPaths) []string {
				return []string{
					"podcast", "audio", "https://feed.test/rss", "episode-guid",
					"--output-file", paths.artifactFile,
				}
			},
		},
		{
			id: "podcast.episodes",
			args: func(invariantPaths) []string {
				return []string{"podcast", "episodes", "--feed-id", "101"}
			},
		},
		{
			id: "podcast.search",
			args: func(invariantPaths) []string {
				return []string{"podcast", "search", "skixx"}
			},
		},
		{
			id: "podcast.transcribe",
			args: func(invariantPaths) []string {
				return []string{"podcast", "transcribe", "https://feed.test/rss", "episode-guid"}
			},
		},
		{
			id: "podcast.transcript",
			args: func(invariantPaths) []string {
				return []string{"podcast", "transcript", "101", "episode-guid"}
			},
			auditSetup: func(harness *commandHarness) {
				harness.deps.Podcast = &invariantTranscriptPodcast{fakePodcast: *harness.podcast}
			},
		},
		{
			id:   "schema",
			args: func(invariantPaths) []string { return []string{"schema"} },
		},
		{
			id:   "tools.check",
			args: func(invariantPaths) []string { return []string{"tools", "check"} },
		},
		{
			id:   "version",
			args: func(invariantPaths) []string { return []string{"version"} },
		},
		{
			id: "videos.search",
			args: func(invariantPaths) []string {
				return []string{"videos", "search", "skixx"}
			},
		},
		{
			id: "web.fetch",
			args: func(invariantPaths) []string {
				return []string{"web", "fetch", "https://example.test/page"}
			},
		},
		{
			id: "web.search",
			args: func(invariantPaths) []string {
				return []string{"web", "search", "skixx"}
			},
		},
		{
			id: "youtube.audio",
			args: func(paths invariantPaths) []string {
				return []string{
					"youtube", "audio", "https://youtu.be/dQw4w9WgXcQ",
					"--output-dir", paths.artifactDir,
				}
			},
		},
		{
			id: "youtube.metadata",
			args: func(invariantPaths) []string {
				return []string{"youtube", "metadata", "dQw4w9WgXcQ"}
			},
		},
		{
			id: "youtube.search",
			args: func(invariantPaths) []string {
				return []string{"youtube", "search", "skixx"}
			},
		},
		{
			id: "youtube.subtitles",
			args: func(paths invariantPaths) []string {
				return []string{
					"youtube", "subtitles", "https://youtu.be/dQw4w9WgXcQ",
					"--output-dir", paths.artifactDir,
				}
			},
		},
	}
}

// TestEveryCommandSuccessIsVerifiable requires every public command that exits
// 0 to return a typed document, and every content pack to carry items,
// warnings, or one on-disk artifact with path, bytes, and content_type.
func TestEveryCommandSuccessIsVerifiable(t *testing.T) {
	_, document := contractSchemaForRoot(t)
	cases := invariantCases()
	if len(cases) != len(document.Commands) {
		t.Fatalf("invariant cases = %d, want one per public command = %d", len(cases), len(document.Commands))
	}

	covered := make(map[CommandID]bool, len(cases))
	for _, test := range cases {
		covered[test.id] = true
	}
	for _, command := range document.Commands {
		if !covered[CommandID(command.ID)] {
			t.Errorf("command %q has no invariant case", command.ID)
		}
	}

	for _, test := range cases {
		t.Run(string(test.id), func(t *testing.T) {
			paths := newInvariantPaths(t)
			harness := newCommandHarness()
			if test.setup != nil {
				test.setup(harness)
			}

			stdout, stderr, err := harness.execute(test.args(paths)...)
			if err != nil {
				t.Fatalf("execute %s: %v\nstderr: %s", test.id, err, stderr)
			}
			assertInvariantVerifiable(t, test.id, stdout)
		})
	}
}

// assertInvariantVerifiable checks one rc=0 document against the success
// contract. Non-pack documents are self-describing; content packs must prove
// their result through items, warnings, or a valid artifact.
func assertInvariantVerifiable(t *testing.T, id CommandID, payload string) {
	t.Helper()

	if strings.TrimSpace(payload) == "" {
		t.Fatalf("%s returned empty stdout on success", id)
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(payload), &document); err != nil {
		t.Fatalf("%s returned invalid JSON %q: %v", id, payload, err)
	}
	if len(document) == 0 {
		t.Fatalf("%s returned an empty JSON document on success", id)
	}
	documentType, _ := document["type"].(string)
	if documentType == "" {
		t.Fatalf("%s returned a document without type: %s", id, payload)
	}
	if documentType != content.TypeContentPack {
		for key, value := range document {
			if key == "type" || key == "warnings" {
				continue
			}
			if value != nil {
				return
			}
		}
		t.Fatalf("%s returned a document with no payload on success: %s", id, payload)
	}

	items, _ := document["items"].([]any)
	warnings, _ := document["warnings"].([]any)
	if len(items) > 0 || len(warnings) > 0 {
		return
	}
	if len(invariantValidArtifacts(items)) > 0 {
		return
	}
	t.Fatalf("%s returned an empty pack without warnings or a valid artifact: %s", id, payload)
}

// invariantValidArtifacts returns the manifest entries whose path is absolute,
// whose bytes are positive, and whose file is on disk with the recorded size.
func invariantValidArtifacts(items []any) []map[string]any {
	valid := make([]map[string]any, 0)
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		metadata, _ := item["metadata"].(map[string]any)
		artifacts, _ := metadata["artifacts"].([]any)
		for _, rawArtifact := range artifacts {
			artifact, ok := rawArtifact.(map[string]any)
			if !ok {
				continue
			}
			path, _ := artifact["path"].(string)
			bytes, _ := artifact["bytes"].(float64)
			contentType, _ := artifact["content_type"].(string)
			if !filepath.IsAbs(path) || bytes <= 0 || strings.TrimSpace(contentType) == "" {
				continue
			}
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() || info.Size() != int64(bytes) {
				continue
			}
			valid = append(valid, artifact)
		}
	}
	return valid
}

// invariantRun captures one command result and its fake service state.
type invariantRun struct {
	stdout string
	stderr string
	err    string
	state  string
}

// runInvariantCase executes one invocation with a fresh harness.
func runInvariantCase(t *testing.T, test invariantCase, _ invariantPaths, args []string) invariantRun {
	t.Helper()

	harness := newCommandHarness()
	if test.setup != nil {
		test.setup(harness)
	}
	if test.auditSetup != nil {
		test.auditSetup(harness)
	}
	stdout, stderr, err := harness.execute(args...)
	run := invariantRun{
		stdout: stdout,
		stderr: stderr,
		state:  invariantFakeState(harness),
	}
	if err != nil {
		run.err = err.Error()
	}
	return run
}

// invariantFakeState renders every fake service so two runs can be compared
// for an observable request change.
func invariantFakeState(harness *commandHarness) string {
	return fmt.Sprintf(
		"%#v|%#v|%#v|%#v|%#v|%#v|%#v|%#v|%#v|%#v|%#v|%#v",
		harness.webSearch,
		harness.webFetch,
		harness.youtube,
		harness.ytdlp,
		harness.podcast,
		harness.podcastAudio,
		harness.pdf,
		harness.audio,
		harness.transcription,
		harness.tools,
		harness.browser,
		harness.deps.Podcast,
	)
}

// TestPublishedFlagsHaveEffectOrRefusal requires every command-local flag
// published in the schema to change the result, the recorded service request,
// or the exit status, so no flag is silently accepted without effect.
func TestPublishedFlagsHaveEffectOrRefusal(t *testing.T) {
	_, document := contractSchemaForRoot(t)
	commands := make(map[CommandID]contractSchemaCommand, len(document.Commands))
	for _, command := range document.Commands {
		commands[CommandID(command.ID)] = command
	}

	for _, test := range invariantCases() {
		command, found := commands[test.id]
		if !found {
			t.Fatalf("schema has no command %q", test.id)
		}
		for _, flag := range command.Flags {
			// Artifact destinations are proven by the artifact manifest tests.
			if flag.Name == "output-file" || flag.Name == "output-dir" {
				continue
			}
			t.Run(string(test.id)+"/"+flag.Name, func(t *testing.T) {
				paths := newInvariantPaths(t)
				baseArgs := removeInvariantFlag(test.args(paths), flag)
				flaggedArgs := append(append([]string{}, baseArgs...), invariantFlagArgument(flag, paths))

				base := runInvariantCase(t, test, paths, baseArgs)
				flagged := runInvariantCase(t, test, paths, flaggedArgs)
				if base == flagged {
					t.Fatalf(
						"--%s on %s has no effect: base and flagged runs are identical\nstdout: %s\nerr: %s",
						flag.Name,
						test.id,
						base.stdout,
						base.err,
					)
				}
			})
		}
	}
}

// removeInvariantFlag returns args without the flag and its separate value.
// Boolean flags carry no value; other flags use one following argument.
func removeInvariantFlag(args []string, flag contractSchemaFlag) []string {
	prefix := "--" + flag.Name
	result := make([]string, 0, len(args))
	for index := 0; index < len(args); index++ {
		arg := args[index]
		if strings.HasPrefix(arg, prefix+"=") {
			continue
		}
		if arg != prefix {
			result = append(result, arg)
			continue
		}
		if flag.Type != "bool" && index+1 < len(args) {
			index++
		}
	}
	return result
}

// invariantFlagArgument returns one explicit value that differs from the flag
// default, so the audit can observe its effect.
//
//nolint:gocyclo // One branch per flag keeps the audit explicit.
func invariantFlagArgument(flag contractSchemaFlag, paths invariantPaths) string {
	switch flag.Name {
	case "text":
		// --text defaults to true when unset, so only false changes the request.
		return "--text=false"
	case "page":
		return "--page=page-2"
	case "profile":
		return "--profile=invariant-profile"
	case "session":
		return "--session=invariant-session"
	case "host":
		return "--host=127.0.0.1:9222"
	case "state":
		return "--state=hidden"
	case "scope":
		// session start defaults to local, so global proves the flag changes the request.
		return "--scope=global"
	case "format":
		return "--format=vtt"
	case "language":
		return "--language=fr"
	case "lang":
		return "--lang=fr"
	case "country":
		return "--country=FR"
	case "safe":
		return "--safe=strict"
	case "freshness":
		return "--freshness=day"
	case "extractor":
		return "--extractor=trafilatura"
	case "cache-dir":
		return "--cache-dir=" + filepath.Join(paths.dir, "cache")
	case "feed-id":
		return "--feed-id=101"
	case "content-type":
		return "--content-type=audio/mpeg"
	case "tool":
		return "--tool=ffmpeg"
	case "tools-dir":
		return "--tools-dir=" + filepath.Join(paths.dir, "tools")
	case "provider":
		return "--provider=openai"
	case "model":
		return "--model=whisper-1"
	case "response-format":
		return "--response-format=json"
	case "timestamp-granularity":
		return "--timestamp-granularity=word"
	case "speaker-name":
		return "--speaker-name=alice"
	case "ocr-language":
		return "--ocr-language=eng"
	case "max-depth":
		return "--max-depth=3"
	case "max-header-bytes":
		return "--max-header-bytes=1024"
	case "offset":
		return "--offset=1"
	case "scale":
		return "--scale=0.5"
	case "a11y-id":
		return "--a11y-id=42"
	}

	switch flag.Type {
	case "bool":
		return "--" + flag.Name + "=true"
	case "int", "int64":
		return "--" + flag.Name + "=1"
	case "float64":
		return "--" + flag.Name + "=0.5"
	case "duration":
		return "--" + flag.Name + "=3s"
	default:
		return "--" + flag.Name + "=invariant"
	}
}
