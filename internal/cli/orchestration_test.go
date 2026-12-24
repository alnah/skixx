package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/extract"
	"github.com/alnah/skixx/internal/limits"
	"github.com/alnah/skixx/internal/pdf2txt"
	"github.com/alnah/skixx/internal/podcast"
	"github.com/alnah/skixx/internal/tools"
	"github.com/alnah/skixx/internal/transcription"
	"github.com/alnah/skixx/internal/webfetch"
	"github.com/alnah/skixx/internal/websearch"
	"github.com/alnah/skixx/internal/youtube"
	"github.com/alnah/skixx/internal/ytdlp"
)

func TestExecuteRendersTopLevelJSONErrorsWithoutProcessExit(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	err := Execute(context.Background(), []string{"missing-command"}, &stdout, &stderr)
	if err == nil {
		t.Fatal("Execute error = nil, want unknown command error")
	}
	if stdout.String() != "" {
		t.Fatalf("stdout = %q, want empty stdout for error", stdout.String())
	}

	document := decodeSingleJSONErrorDocument(t, stderr.String())
	if document.Error.Code != "unknown_command" {
		t.Fatalf("error.code = %q, want unknown_command", document.Error.Code)
	}
}

func TestSearchCommandsRouteTypedOptionsAndRenderContentPack(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantMethod string
		want       websearch.Options
	}{
		{
			name: "web",
			args: []string{
				"--limit", "7",
				"web", "search", "skixx testing",
				"--offset", "3",
				"--country", "FR",
				"--lang", "fr",
				"--safe", "strict",
			},
			wantMethod: "web",
			want: websearch.Options{
				Query:      "skixx testing",
				Count:      7,
				Country:    "FR",
				Language:   "fr",
				SafeSearch: "strict",
				Offset:     3,
			},
		},
		{
			name:       "images use global limit as count",
			args:       []string{"--limit", "5", "images", "search", "wing scales"},
			wantMethod: "images",
			want: websearch.Options{
				Query: "wing scales",
				Count: 5,
			},
		},
		{
			name:       "videos",
			args:       []string{"videos", "search", "nocturnal insects"},
			wantMethod: "videos",
			want: websearch.Options{
				Query: "nocturnal insects",
				Count: limits.DefaultLimit,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()

			stdout, stderr, err := harness.execute(tt.args...)
			if err != nil {
				t.Fatalf("execute search command: %v\nstderr: %s", err, stderr)
			}
			assertContentPackJSON(t, stdout)
			if harness.webSearch.method != tt.wantMethod {
				t.Fatalf("search method = %q, want %q", harness.webSearch.method, tt.wantMethod)
			}
			if !reflect.DeepEqual(harness.webSearch.options, tt.want) {
				t.Fatalf("websearch options = %#v, want %#v", harness.webSearch.options, tt.want)
			}
		})
	}
}

func TestFetchRoutesUseCaseLimitsBrowserModeAndOutputFile(t *testing.T) {
	harness := newCommandHarness()
	outputPath := filepath.Join(t.TempDir(), "fetch.json")

	stdout, stderr, err := harness.execute(
		"--timeout", "2s",
		"--max-bytes", "4096",
		"--output", outputPath,
		"web", "fetch", "--render", "https://example.test/page",
	)
	if err != nil {
		t.Fatalf("execute fetch command: %v\nstderr: %s", err, stderr)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty stdout when --output writes result document", stdout)
	}

	payload, err := os.ReadFile(outputPath) //nolint:gosec // Test reads the command output path under t.TempDir().
	if err != nil {
		t.Fatalf("read output JSON: %v", err)
	}
	assertContentPackJSON(t, string(payload))

	want := webfetch.Request{
		URL:         "https://example.test/page",
		UseBrowser:  true,
		IncludeText: true,
		Extractor:   extract.ModeAuto,
		MaxBytes:    4096,
		Timeout:     2 * time.Second,
	}
	if !reflect.DeepEqual(harness.webFetch.request, want) {
		t.Fatalf("webfetch request = %#v, want %#v", harness.webFetch.request, want)
	}
}

func TestAcquisitionCommandsRouteFakesAndRenderOutputs(t *testing.T) {
	podcastOutputPath := filepath.Join(t.TempDir(), "episode.mp3")
	subtitleOutputDir := t.TempDir()
	audioOutputDir := t.TempDir()
	tests := []struct {
		name     string
		args     []string
		artifact bool
		assert   func(*testing.T, *commandHarness)
	}{
		{
			name: "youtube search",
			args: []string{
				"--limit", "12",
				"youtube", "search", "lofi moths",
				"--region", "CA",
				"--lang", "fr",
				"--safe", "strict",
			},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := youtube.SearchOptions{
					Query:             "lofi moths",
					MaxResults:        12,
					RegionCode:        "CA",
					RelevanceLanguage: "fr",
					SafeSearch:        "strict",
				}
				if !reflect.DeepEqual(harness.youtube.search, want) {
					t.Fatalf("youtube search options = %#v, want %#v", harness.youtube.search, want)
				}
			},
		},
		{
			name: "youtube metadata",
			args: []string{"youtube", "metadata", "dQw4w9WgXcQ"},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := youtube.VideoDetailsOptions{IDs: []string{"dQw4w9WgXcQ"}}
				if !reflect.DeepEqual(harness.youtube.details, want) {
					t.Fatalf("youtube metadata options = %#v, want %#v", harness.youtube.details, want)
				}
			},
		},
		{
			name: "youtube subtitles",
			args: []string{
				"youtube", "subtitles", "https://youtu.be/video123",
				"--output-dir", subtitleOutputDir,
				"--language", "fr",
				"--format", "vtt",
				"--automatic",
			},
			artifact: true,
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := ytdlp.SubtitleRequest{
					URL:              "https://youtu.be/video123",
					OutputDir:        subtitleOutputDir,
					Languages:        []string{"fr"},
					Format:           "vtt",
					IncludeAutomatic: true,
					MaxBytes:         limits.DefaultMaxBytes,
				}
				if !reflect.DeepEqual(harness.ytdlp.subtitles, want) {
					t.Fatalf("youtube subtitles request = %#v, want %#v", harness.ytdlp.subtitles, want)
				}
			},
		},
		{
			name: "youtube audio",
			args: []string{
				"youtube", "audio", "https://youtu.be/video123",
				"--output-dir", audioOutputDir, "--format", "mp3",
			},
			artifact: true,
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := ytdlp.AudioRequest{
					URL:       "https://youtu.be/video123",
					OutputDir: audioOutputDir,
					Format:    "mp3",
					MaxBytes:  limits.DefaultMaxBytes,
				}
				if !reflect.DeepEqual(harness.ytdlp.audio, want) {
					t.Fatalf("youtube audio request = %#v, want %#v", harness.ytdlp.audio, want)
				}
			},
		},
		{
			name: "podcast search",
			args: []string{"--limit", "6", "podcast", "search", "biology", "--clean", "--fulltext"},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := podcast.SearchOptions{Query: "biology", MaxResults: 6, Clean: true, FullText: true}
				if !reflect.DeepEqual(harness.podcast.search, want) {
					t.Fatalf("podcast search options = %#v, want %#v", harness.podcast.search, want)
				}
			},
		},
		{
			name: "podcast episodes",
			args: []string{"podcast", "episodes", "--feed-id", "12345", "--limit", "4", "--fulltext"},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := podcast.EpisodesByFeedIDOptions{FeedID: 12345, MaxResults: 4, FullText: true}
				if !reflect.DeepEqual(harness.podcast.episodes, want) {
					t.Fatalf("podcast episodes options = %#v, want %#v", harness.podcast.episodes, want)
				}
			},
		},
		{
			name: "podcast audio",
			args: []string{
				"--max-bytes", "2048",
				"podcast", "audio", "https://feed.test/rss.xml", "episode-guid",
				"--content-type", "audio/mpeg",
				"--output-file", podcastOutputPath,
			},
			artifact: true,
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				assertPodcastAudioDownload(t, harness, podcast.AudioDownloadOptions{
					FeedURL:             "https://feed.test/rss.xml",
					EpisodeGUID:         "episode-guid",
					AllowedContentTypes: []string{"audio/mpeg"},
					MaxBytes:            2048,
				}, podcastOutputPath)
			},
		},
		{
			name: "pdf extract-text",
			args: []string{"--max-bytes", "8192", "pdf", "extract-text", "paper.pdf", "--ocr", "--ocr-language", "fra"},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				if harness.pdf.input != "paper.pdf" {
					t.Fatalf("pdf input = %q, want paper.pdf", harness.pdf.input)
				}
				want := pdf2txt.Options{OCRAllowed: true, OCRLanguage: "fra", MaxTextBytes: limits.DefaultMaxTextBytes}
				if !reflect.DeepEqual(harness.pdf.options, want) {
					t.Fatalf("pdf options = %#v, want %#v", harness.pdf.options, want)
				}
			},
		},
		{
			name: "audio transcribe",
			args: []string{
				"audio", "transcribe", "voice.mp3",
				"--provider", "openai",
				"--language", "fr",
				"--model", "whisper-1",
				"--response-format", "verbose_json",
				"--timestamp-granularity", "segment",
			},
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := transcription.Request{
					FilePath:               "voice.mp3",
					Language:               "fr",
					Provider:               transcription.ProviderOpenAI,
					Model:                  "whisper-1",
					ResponseFormat:         "verbose_json",
					TimestampGranularities: []string{"segment"},
				}
				if !reflect.DeepEqual(harness.transcription.request, want) {
					t.Fatalf("transcription request = %#v, want %#v", harness.transcription.request, want)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()
			stdout, stderr, err := harness.execute(tt.args...)
			if err != nil {
				t.Fatalf("execute %q: %v\nstderr: %s", strings.Join(tt.args, " "), err, stderr)
			}
			if tt.artifact {
				assertArtifactManifestPresent(t, stdout)
			} else {
				assertContentPackJSON(t, stdout)
			}
			tt.assert(t, harness)
		})
	}
}

func TestToolsDoctorUsesInjectedDependencyAndTimeout(t *testing.T) {
	harness := newCommandHarness()
	toolsDir := t.TempDir()

	stdout, stderr, err := harness.execute("--timeout", "3s", "tools", "check", "--tools-dir", toolsDir)
	if err != nil {
		t.Fatalf("execute tools check: %v\nstderr: %s", err, stderr)
	}
	assertJSONType(t, stdout, "tool_doctor")
	if harness.tools.options.ToolsDir != toolsDir {
		t.Fatalf("tools dir = %q, want %q", harness.tools.options.ToolsDir, toolsDir)
	}
	if !harness.tools.hadDeadline {
		t.Fatal("tools check context had no deadline, want timeout propagated")
	}
}

func TestBrowserCommandsRouteRequestsAndRenderExpectedOutputs(t *testing.T) {
	screenshotPath := filepath.Join(t.TempDir(), "shot.png")
	pdfPath := filepath.Join(t.TempDir(), "page.pdf")
	downloadPath := filepath.Join(t.TempDir(), "file.pdf")
	tests := []struct {
		name     string
		args     []string
		wantType string
		artifact bool
		assert   func(*testing.T, *commandHarness)
	}{
		{
			name: "open",
			args: []string{
				"browser", "page", "open", "https://example.test",
				"--profile", "alexis",
				"--session", "research",
			},
			wantType: "browser_page",
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.OpenPageRequest{URL: "https://example.test", ProfileName: "alexis", SessionName: "research"}
				if !reflect.DeepEqual(harness.browser.open, want) {
					t.Fatalf("open request = %#v, want %#v", harness.browser.open, want)
				}
			},
		},
		{
			name:     "pages",
			args:     []string{"browser", "page", "list", "--profile", "alexis", "--session", "research"},
			wantType: "browser_pages",
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.SessionRequest{ProfileName: "alexis", SessionName: "research"}
				if !reflect.DeepEqual(harness.browser.pages, want) {
					t.Fatalf("pages request = %#v, want %#v", harness.browser.pages, want)
				}
			},
		},
		{
			name:     "page",
			args:     []string{"browser", "page", "select", "page-2", "--profile", "alexis", "--session", "research"},
			wantType: "browser_page",
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				assertPageSelection(t, harness.browser.page, "page-2")
			},
		},
		{
			name:     "close page",
			args:     []string{"browser", "page", "close", "page-2", "--profile", "alexis", "--session", "research", "--yes"},
			wantType: "browser_operation",
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				assertPageSelection(t, harness.browser.closePage, "page-2")
			},
		},
		{
			name: "click",
			args: []string{
				"browser", "interact", "click", "#accept",
				"--page", "page-2",
				"--host", "127.0.0.1:9222",
			},
			wantType: "browser_operation",
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.InteractionRequest{
					PageID:   "page-2",
					Selector: "#accept",
					Host:     "127.0.0.1:9222",
				}
				if !reflect.DeepEqual(harness.browser.click, want) {
					t.Fatalf("click request = %#v, want %#v", harness.browser.click, want)
				}
			},
		},
		{
			name: "input",
			args: []string{
				"browser", "interact", "type", "textarea", "hello",
				"--page", "page-2",
				"--host", "127.0.0.1:9222",
			},
			wantType: "browser_operation",
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.InputRequest{
					PageID:   "page-2",
					Selector: "textarea",
					Text:     "hello",
					Host:     "127.0.0.1:9222",
				}
				if !reflect.DeepEqual(harness.browser.input, want) {
					t.Fatalf("input request = %#v, want %#v", harness.browser.input, want)
				}
			},
		},
		{
			name: "wait",
			args: []string{
				"browser", "interact", "wait", ".ready",
				"--state", "visible",
				"--page", "page-2",
			},
			wantType: "browser_operation",
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.WaitRequest{
					PageID:   "page-2",
					Selector: ".ready",
					State:    browser.WaitVisible,
				}
				if !reflect.DeepEqual(harness.browser.wait, want) {
					t.Fatalf("wait request = %#v, want %#v", harness.browser.wait, want)
				}
			},
		},
		{
			name:     "metadata",
			args:     []string{"browser", "inspect", "metadata", "https://example.test", "--max-header-bytes", "1024"},
			wantType: "browser_response_metadata",
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.ResponseMetadataRequest{URL: "https://example.test", MaxHeaderBytes: 1024}
				if !reflect.DeepEqual(harness.browser.metadata, want) {
					t.Fatalf("metadata request = %#v, want %#v", harness.browser.metadata, want)
				}
			},
		},
		{
			name: "accessibility tree",
			args: []string{
				"browser", "inspect", "accessibility",
				"--max-depth", "3",
				"--profile", "alexis",
				"--session", "research",
				"--page", "page-2",
			},
			wantType: "browser_accessibility_tree",
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.AccessibilityRequest{
					ProfileName: "alexis",
					SessionName: "research",
					PageID:      "page-2",
					MaxDepth:    3,
				}
				if !reflect.DeepEqual(harness.browser.ax, want) {
					t.Fatalf("ax request = %#v, want %#v", harness.browser.ax, want)
				}
			},
		},
		{
			name: "challenge",
			args: []string{
				"browser", "inspect", "challenge",
				"--profile", "alexis",
				"--session", "research",
				"--page", "page-2",
			},
			wantType: "browser_challenge",
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.ManualChallengeRequest{ProfileName: "alexis", SessionName: "research", PageID: "page-2"}
				if !reflect.DeepEqual(harness.browser.challenge, want) {
					t.Fatalf("challenge request = %#v, want %#v", harness.browser.challenge, want)
				}
			},
		},
		{
			name: "screenshot",
			args: []string{
				"--max-bytes", "1000",
				"browser", "capture", "screenshot", "https://example.test",
				"--output-file", screenshotPath,
				"--full-page",
			},
			wantType: content.TypeContentPack,
			artifact: true,
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.ScreenshotRequest{
					URL:      "https://example.test",
					Path:     screenshotPath,
					FullPage: true,
					Scale:    browser.DefaultScreenshotScale,
					MaxBytes: 1000,
				}
				if !reflect.DeepEqual(harness.browser.screenshot, want) {
					t.Fatalf("screenshot request = %#v, want %#v", harness.browser.screenshot, want)
				}
			},
		},
		{
			name: "pdf",
			args: []string{
				"--max-bytes", "2000",
				"browser", "capture", "pdf", "https://example.test",
				"--output-file", pdfPath,
			},
			wantType: content.TypeContentPack,
			artifact: true,
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.PDFRequest{URL: "https://example.test", Path: pdfPath, MaxBytes: 2000}
				if !reflect.DeepEqual(harness.browser.pdf, want) {
					t.Fatalf("pdf request = %#v, want %#v", harness.browser.pdf, want)
				}
			},
		},
		{
			name: "download",
			args: []string{
				"browser", "capture", "download", "a.save",
				"--output-file", downloadPath,
				"--page", "page-2",
				"--host", "127.0.0.1:9222",
			},
			wantType: content.TypeContentPack,
			artifact: true,
			assert: func(t *testing.T, harness *commandHarness) {
				t.Helper()
				want := browser.DownloadRequest{
					PageID:   "page-2",
					Selector: "a.save",
					Path:     downloadPath,
					Host:     "127.0.0.1:9222",
				}
				if !reflect.DeepEqual(harness.browser.download, want) {
					t.Fatalf("download request = %#v, want %#v", harness.browser.download, want)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			harness := newCommandHarness()
			stdout, stderr, err := harness.execute(tt.args...)
			if err != nil {
				t.Fatalf("execute %q: %v\nstderr: %s", strings.Join(tt.args, " "), err, stderr)
			}
			assertBrowserCommandOutput(t, stdout, tt.wantType, tt.artifact)
			tt.assert(t, harness)
		})
	}
}

func TestResultRendererCompactsPrettyPrintsAndWritesOutput(t *testing.T) {
	harness := newCommandHarness()
	stdout, stderr, err := harness.execute("web", "search", "compact")
	if err != nil {
		t.Fatalf("execute compact command: %v\nstderr: %s", err, stderr)
	}
	if strings.Contains(stdout, "\n  \"") {
		t.Fatalf("compact JSON output = %q, want no indentation", stdout)
	}

	harness = newCommandHarness()
	stdout, stderr, err = harness.execute("--pretty", "web", "search", "pretty")
	if err != nil {
		t.Fatalf("execute pretty command: %v\nstderr: %s", err, stderr)
	}
	if !strings.Contains(stdout, "\n  \"type\": \"content_pack\"") {
		t.Fatalf("pretty JSON output = %q, want indented content pack", stdout)
	}
}

func TestProviderFailuresRenderSingleStableJSONError(t *testing.T) {
	harness := newCommandHarness()
	harness.webSearch.err = errors.New("provider exploded")

	stdout, stderr, err := harness.execute("web", "search", "boom")
	if err == nil {
		t.Fatal("execute failing provider error = nil, want command error")
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty stdout on provider error", stdout)
	}

	document := decodeSingleJSONErrorDocument(t, stderr)
	if document.Error.Code != "command_failed" {
		t.Fatalf("error.code = %q, want command_failed", document.Error.Code)
	}
	if !strings.Contains(document.Error.Message, "provider exploded") {
		t.Fatalf("error.message = %q, want provider error context", document.Error.Message)
	}
}

func defaultTestDependencies() Dependencies {
	return newCommandHarness().deps
}

type commandHarness struct {
	deps          Dependencies
	webSearch     *fakeWebSearch
	webFetch      *fakeWebFetch
	youtube       *fakeYouTube
	ytdlp         *fakeYTDLP
	podcast       *fakePodcast
	podcastAudio  *fakePodcastAudio
	pdf           *fakePDF2Text
	audio         *fakeAudio
	transcription *fakeTranscription
	tools         *fakeToolsDoctor
	browser       *fakeBrowser
}

func newCommandHarness() *commandHarness {
	harness := &commandHarness{
		webSearch:    &fakeWebSearch{},
		webFetch:     &fakeWebFetch{},
		youtube:      &fakeYouTube{},
		ytdlp:        &fakeYTDLP{},
		podcast:      &fakePodcast{},
		podcastAudio: &fakePodcastAudio{},
		pdf:          &fakePDF2Text{},
		audio:        &fakeAudio{},
		transcription: &fakeTranscription{
			capabilities: transcription.Capabilities{Diarization: true, SpeakerIdentification: true},
		},
		tools:   &fakeToolsDoctor{},
		browser: &fakeBrowser{},
	}
	harness.deps = Dependencies{
		WebSearch:     harness.webSearch,
		WebFetch:      harness.webFetch,
		YouTube:       harness.youtube,
		YTDLP:         harness.ytdlp,
		Podcast:       harness.podcast,
		PodcastAudio:  harness.podcastAudio,
		PDF2Text:      harness.pdf,
		Audio:         harness.audio,
		Transcription: harness.transcription,
		Tools:         harness.tools,
		Browser:       harness.browser,
	}
	return harness
}

func (harness *commandHarness) execute(args ...string) (string, string, error) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	cmd := NewRootCommand(harness.deps)
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

type fakeWebSearch struct {
	method      string
	options     websearch.Options
	calls       int
	hadDeadline bool
	deadline    time.Time
	err         error
}

func (fake *fakeWebSearch) SearchWeb(ctx context.Context, options websearch.Options) (content.Pack, error) {
	fake.calls++
	fake.method = "web"
	fake.options = options
	fake.recordDeadline(ctx)
	return samplePack(content.KindPage), fake.err
}

func (fake *fakeWebSearch) SearchImages(ctx context.Context, options websearch.Options) (content.Pack, error) {
	fake.calls++
	fake.method = "images"
	fake.options = options
	fake.recordDeadline(ctx)
	return samplePack(content.KindImage), fake.err
}

func (fake *fakeWebSearch) SearchVideos(ctx context.Context, options websearch.Options) (content.Pack, error) {
	fake.calls++
	fake.method = "videos"
	fake.options = options
	fake.recordDeadline(ctx)
	return samplePack(content.KindVideo), fake.err
}

func (fake *fakeWebSearch) recordDeadline(ctx context.Context) {
	fake.deadline, fake.hadDeadline = ctx.Deadline()
}

type fakeWebFetch struct {
	request webfetch.Request
	links   []content.Link
}

func (fake *fakeWebFetch) Fetch(_ context.Context, request webfetch.Request) (content.Pack, error) {
	fake.request = request
	pack := samplePack(content.KindPage)
	pack.Items[0].Links = fake.links
	return pack, nil
}

type fakeYouTube struct {
	search       youtube.SearchOptions
	details      youtube.VideoDetailsOptions
	searchCalls  int
	detailsCalls int
	err          error
}

func (fake *fakeYouTube) SearchVideos(_ context.Context, options youtube.SearchOptions) (content.Pack, error) {
	fake.searchCalls++
	fake.search = options
	if fake.err != nil {
		return content.Pack{}, fake.err
	}
	return samplePack(content.KindVideo), nil
}

func (fake *fakeYouTube) VideoDetails(_ context.Context, options youtube.VideoDetailsOptions) (content.Pack, error) {
	fake.detailsCalls++
	fake.details = options
	if fake.err != nil {
		return content.Pack{}, fake.err
	}
	return samplePack(content.KindVideo), nil
}

type fakeYTDLP struct {
	subtitles     ytdlp.SubtitleRequest
	subtitlePaths []string
	subtitleCalls int
	audio         ytdlp.AudioRequest
	audioPath     string
	audioCalls    int
	err           error
}

func (fake *fakeYTDLP) Metadata(_ context.Context, request ytdlp.MetadataRequest) (content.Item, error) {
	return content.Item{Kind: content.KindVideo, URL: request.URL, Warnings: []content.Warning{}}, nil
}

func (fake *fakeYTDLP) DownloadSubtitles(
	_ context.Context,
	request ytdlp.SubtitleRequest,
) (ytdlp.SubtitleFiles, error) {
	fake.subtitleCalls++
	fake.subtitles = request
	if fake.err != nil {
		return ytdlp.SubtitleFiles{}, fake.err
	}
	paths := fake.subtitlePaths
	if len(paths) == 0 {
		paths = []string{filepath.Join(request.OutputDir, "video.fr.vtt")}
	}
	for _, path := range paths {
		if err := writeTestArtifact(path, fakeSubtitleBytes); err != nil {
			return ytdlp.SubtitleFiles{}, err
		}
	}
	return ytdlp.SubtitleFiles{Paths: paths}, nil
}

func (fake *fakeYTDLP) ExtractAudio(_ context.Context, request ytdlp.AudioRequest) (ytdlp.AudioFile, error) {
	fake.audioCalls++
	fake.audio = request
	if fake.err != nil {
		return ytdlp.AudioFile{}, fake.err
	}
	path := fake.audioPath
	if path == "" {
		path = filepath.Join(request.OutputDir, "video.mp3")
	}
	if err := writeTestArtifact(path, fakeAudioBytes); err != nil {
		return ytdlp.AudioFile{}, err
	}
	return ytdlp.AudioFile{Path: path}, nil
}

type fakePodcast struct {
	search        podcast.SearchOptions
	episodes      podcast.EpisodesByFeedIDOptions
	searchCalls   int
	episodesCalls int
}

func (fake *fakePodcast) Search(_ context.Context, options podcast.SearchOptions) (content.Pack, error) {
	fake.searchCalls++
	fake.search = options
	return samplePack(content.KindPodcast), nil
}

func (fake *fakePodcast) EpisodesByFeedID(
	_ context.Context,
	options podcast.EpisodesByFeedIDOptions,
) (content.Pack, error) {
	fake.episodesCalls++
	fake.episodes = options
	return samplePack(content.KindAudio), nil
}

func (fake *fakePodcast) EpisodeTranscript(
	_ context.Context,
	_ podcast.TranscriptRequest,
) (podcast.TranscriptDocument, error) {
	return podcast.TranscriptDocument{}, nil
}

type fakePodcastAudio struct {
	request       podcast.AudioDownloadOptions
	calls         int
	toFileRequest podcast.AudioDownloadOptions
	toFilePath    string
	toFileCalls   int
	toFileErr     error
	sequence      *[]string
	pathInfo      os.FileInfo
	pathStatErr   error
}

func (fake *fakePodcastAudio) DownloadEpisodeAudio(
	_ context.Context,
	options podcast.AudioDownloadOptions,
) (podcast.AudioFile, error) {
	fake.calls++
	fake.request = options
	return podcast.AudioFile{
		URL:         "https://cdn.test/episode.mp3",
		ContentType: "audio/mpeg",
		Bytes:       []byte("audio"),
	}, nil
}

// DownloadEpisodeAudioToFile records the destination and writes a tiny payload,
// standing in for a bounded streaming download that never holds audio in memory.
func (fake *fakePodcastAudio) DownloadEpisodeAudioToFile(
	_ context.Context,
	options podcast.AudioDownloadOptions,
	path string,
) (podcast.AudioFile, error) {
	fake.toFileCalls++
	fake.toFileRequest = options
	fake.toFilePath = path
	fake.pathInfo, fake.pathStatErr = os.Stat(path)
	fake.record("download")
	if fake.toFileErr != nil {
		return podcast.AudioFile{}, fake.toFileErr
	}
	if err := os.WriteFile(path, []byte("audio"), 0o600); err != nil {
		return podcast.AudioFile{}, err
	}
	return podcast.AudioFile{
		URL:         "https://cdn.test/episode.mp3",
		ContentType: "audio/mpeg",
	}, nil
}

func (fake *fakePodcastAudio) record(event string) {
	if fake.sequence == nil {
		return
	}
	*fake.sequence = append(*fake.sequence, event)
}

type fakePDF2Text struct {
	input   string
	options pdf2txt.Options
}

func (fake *fakePDF2Text) Extract(_ context.Context, inputPDF string, options pdf2txt.Options) (content.Item, error) {
	fake.input = inputPDF
	fake.options = options
	return content.Item{Kind: content.KindPDF, Text: "pdf text", Warnings: []content.Warning{}}, nil
}

type fakeTranscription struct {
	request            transcription.Request
	calls              int
	capabilities       transcription.Capabilities
	capabilityCalls    int
	capabilityProvider transcription.Provider
	err                error
	sequence           *[]string
}

func (fake *fakeTranscription) Transcribe(
	_ context.Context,
	request transcription.Request,
) (transcription.Result, error) {
	fake.calls++
	fake.request = request
	fake.record("transcribe")
	if fake.err != nil {
		return transcription.Result{}, fake.err
	}
	return transcription.Result{Text: "transcript"}, nil
}

func (fake *fakeTranscription) Capabilities(provider transcription.Provider) transcription.Capabilities {
	fake.capabilityCalls++
	fake.capabilityProvider = provider
	return fake.capabilities
}

func (fake *fakeTranscription) record(event string) {
	if fake.sequence == nil {
		return
	}
	*fake.sequence = append(*fake.sequence, event)
}

type fakeToolsDoctor struct {
	options     tools.DoctorOptions
	hadDeadline bool
}

func (fake *fakeToolsDoctor) Doctor(ctx context.Context, options tools.DoctorOptions) (tools.DoctorReport, error) {
	_, fake.hadDeadline = ctx.Deadline()
	fake.options = options
	return tools.DoctorReport{
		Type:     "tool_doctor",
		Tools:    healthyToolStatuses(),
		Warnings: []content.Warning{},
	}, nil
}

// healthyToolStatuses reports every probed tool as present, so the default fake
// models a healthy machine and only explicit tests exercise missing tools.
func healthyToolStatuses() []tools.ToolStatus {
	names := tools.AllToolNames()
	statuses := make([]tools.ToolStatus, 0, len(names))
	for _, name := range names {
		statuses = append(statuses, tools.ToolStatus{Name: name, Status: tools.StatusOK})
	}

	return statuses
}

type fakeBrowser struct {
	start          browser.StartRequest
	stop           browser.StopRequest
	status         browser.StatusRequest
	connect        browser.ConnectRequest
	open           browser.OpenPageRequest
	pages          browser.SessionRequest
	page           browser.PageSelection
	closePage      browser.PageSelection
	click          browser.InteractionRequest
	input          browser.InputRequest
	wait           browser.WaitRequest
	metadata       browser.ResponseMetadataRequest
	ax             browser.AccessibilityRequest
	axCalls        int
	challenge      browser.ManualChallengeRequest
	screenshot     browser.ScreenshotRequest
	pdf            browser.PDFRequest
	download       browser.DownloadRequest
	pruneOptions   browser.MaintenanceOptions
	reapOptions    browser.ReapOptions
	maintenance    browser.ReapReport
	maintenanceErr error
	statusResponse browser.BrowserStatus
	err            error
}

func (fake *fakeBrowser) Start(_ context.Context, request browser.StartRequest) (browser.BrowserStatus, error) {
	fake.start = request
	return fake.browserStatus(request.Scope), fake.err
}

func (fake *fakeBrowser) Stop(_ context.Context, request browser.StopRequest) (browser.BrowserStatus, error) {
	fake.stop = request
	status := fake.browserStatus(request.Scope)
	status.Status = "stopped"
	return status, fake.err
}

func (fake *fakeBrowser) Status(_ context.Context, request browser.StatusRequest) (browser.BrowserStatus, error) {
	fake.status = request
	if fake.statusResponse.Status != "" {
		return fake.statusResponse, fake.err
	}
	return fake.browserStatus(request.Scope), fake.err
}

func (fake *fakeBrowser) Connect(_ context.Context, request browser.ConnectRequest) (browser.BrowserStatus, error) {
	fake.connect = request
	status := fake.browserStatus(request.Scope)
	status.Owned = false
	return status, fake.err
}

func (fake *fakeBrowser) OpenPage(_ context.Context, request browser.OpenPageRequest) (browser.PageInfo, error) {
	fake.open = request
	if fake.err != nil {
		return browser.PageInfo{}, fake.err
	}
	return browser.PageInfo{ID: "page-1", URL: request.URL, Active: true}, nil
}

func (fake *fakeBrowser) ListPages(_ context.Context, request browser.SessionRequest) ([]browser.PageInfo, error) {
	fake.pages = request
	if fake.err != nil {
		return nil, fake.err
	}
	return []browser.PageInfo{{ID: "page-1", Active: true}}, nil
}

func (fake *fakeBrowser) SwitchPage(_ context.Context, request browser.PageSelection) (browser.PageInfo, error) {
	fake.page = request
	if fake.err != nil {
		return browser.PageInfo{}, fake.err
	}
	return browser.PageInfo{ID: request.PageID, Active: true}, nil
}

func (fake *fakeBrowser) ClosePage(_ context.Context, request browser.PageSelection) error {
	fake.closePage = request
	return fake.err
}

func (fake *fakeBrowser) Click(_ context.Context, request browser.InteractionRequest) error {
	fake.click = request
	return fake.err
}

func (fake *fakeBrowser) Input(_ context.Context, request browser.InputRequest) error {
	fake.input = request
	return fake.err
}

func (fake *fakeBrowser) Wait(_ context.Context, request browser.WaitRequest) error {
	fake.wait = request
	return fake.err
}

func (fake *fakeBrowser) ResponseMetadata(
	_ context.Context,
	request browser.ResponseMetadataRequest,
) (browser.ResponseMetadata, error) {
	fake.metadata = request
	if fake.err != nil {
		return browser.ResponseMetadata{}, fake.err
	}
	return browser.ResponseMetadata{URL: request.URL, Status: 200, ContentType: "text/html"}, nil
}

func (fake *fakeBrowser) AccessibilityTree(
	_ context.Context,
	request browser.AccessibilityRequest,
) (browser.AccessibilityTree, error) {
	fake.ax = request
	fake.axCalls++
	if fake.err != nil {
		return browser.AccessibilityTree{}, fake.err
	}
	return browser.AccessibilityTree{Nodes: []browser.AccessibilityNode{{Role: "button", Name: "Accept"}}}, nil
}

func (fake *fakeBrowser) DetectManualChallenge(
	_ context.Context,
	request browser.ManualChallengeRequest,
) (browser.ManualChallengeResult, error) {
	fake.challenge = request
	if fake.err != nil {
		return browser.ManualChallengeResult{}, fake.err
	}
	return browser.ManualChallengeResult{
		ManualRequired: true,
		Kind:           "captcha",
		Warnings:       []content.Warning{"captcha_possible"},
	}, nil
}

func (fake *fakeBrowser) Screenshot(_ context.Context, request browser.ScreenshotRequest) error {
	fake.screenshot = request
	if fake.err != nil {
		return fake.err
	}
	return writeTestArtifact(request.Path, fakeScreenshotBytes)
}

func (fake *fakeBrowser) PDF(_ context.Context, request browser.PDFRequest) error {
	fake.pdf = request
	if fake.err != nil {
		return fake.err
	}
	return writeTestArtifact(request.Path, fakePDFBytes)
}

func (fake *fakeBrowser) Download(
	_ context.Context,
	request browser.DownloadRequest,
) (browser.CapturedDownload, error) {
	fake.download = request
	if fake.err != nil {
		return browser.CapturedDownload{}, fake.err
	}
	if err := writeTestArtifact(request.Path, fakeDownloadBytes); err != nil {
		return browser.CapturedDownload{}, err
	}
	info, err := os.Stat(request.Path)
	if err != nil {
		return browser.CapturedDownload{}, err
	}
	return browser.CapturedDownload{
		Path:        request.Path,
		Bytes:       info.Size(),
		ContentType: "application/pdf",
	}, nil
}

func (fake *fakeBrowser) browserStatus(scope string) browser.BrowserStatus {
	if scope == "" {
		scope = "auto"
	}
	return browser.BrowserStatus{
		Status:       "running",
		Scope:        scope,
		DebugURL:     "ws://fake-browser",
		BrowserPID:   4242,
		Owned:        true,
		ActivePageID: "page-1",
	}
}

func assertPodcastAudioDownload(
	t *testing.T,
	harness *commandHarness,
	want podcast.AudioDownloadOptions,
	path string,
) {
	t.Helper()
	if harness.podcastAudio.calls != 0 {
		t.Fatalf("DownloadEpisodeAudio calls = %d, want 0 in-memory download", harness.podcastAudio.calls)
	}
	if harness.podcastAudio.toFileCalls != 1 {
		t.Fatalf("DownloadEpisodeAudioToFile calls = %d, want 1", harness.podcastAudio.toFileCalls)
	}
	if harness.podcastAudio.toFilePath != path {
		t.Fatalf("download destination = %q, want %q", harness.podcastAudio.toFilePath, path)
	}
	if !reflect.DeepEqual(harness.podcastAudio.toFileRequest, want) {
		t.Fatalf("podcast audio request = %#v, want %#v", harness.podcastAudio.toFileRequest, want)
	}
}

func samplePack(kind content.Kind) content.Pack {
	return content.Pack{
		Type: content.TypeContentPack,
		Items: []content.Item{{
			Kind:     kind,
			URL:      "https://example.test/item",
			Title:    "fake item",
			Warnings: []content.Warning{},
		}},
		Warnings: []content.Warning{},
	}
}

func assertContentPackJSON(t *testing.T, payload string) {
	t.Helper()
	assertJSONType(t, payload, content.TypeContentPack)
}

func assertBrowserCommandOutput(t *testing.T, payload string, wantType string, artifact bool) {
	t.Helper()
	if artifact {
		assertArtifactManifestPresent(t, payload)
		return
	}
	assertJSONType(t, payload, wantType)
}

func assertJSONType(t *testing.T, payload string, want string) {
	t.Helper()
	if strings.TrimSpace(payload) == "" {
		t.Fatal("JSON payload is empty")
	}
	var document struct {
		Type string `json:"type"`
	}
	decoder := json.NewDecoder(strings.NewReader(payload))
	if err := decoder.Decode(&document); err != nil {
		t.Fatalf("decode JSON payload %q: %v", payload, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		t.Fatalf("JSON payload %q contains extra document", payload)
	}
	if document.Type != want {
		t.Fatalf("JSON type = %q, want %q; payload: %s", document.Type, want, payload)
	}
}

//nolint:unparam // Page IDs stay explicit at call sites even when fixtures reuse one.
func assertPageSelection(t *testing.T, got browser.PageSelection, wantPageID string) {
	t.Helper()
	want := browser.PageSelection{ProfileName: "alexis", SessionName: "research", PageID: wantPageID}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("page selection = %#v, want %#v", got, want)
	}
}
