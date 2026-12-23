package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/cli"
	"github.com/alnah/skixx/internal/content"
	"github.com/alnah/skixx/internal/pdf2txt"
	"github.com/alnah/skixx/internal/webfetch"
	"github.com/alnah/skixx/internal/websearch"
	"github.com/alnah/skixx/internal/youtube"
	"github.com/alnah/skixx/internal/ytdlp"
)

type rawFetchFake struct {
	body        []byte
	contentType string
	fetchCalls  int
	rawCalls    int
	err         error
}

func (fake *rawFetchFake) Fetch(context.Context, webfetch.Request) (content.Pack, error) {
	fake.fetchCalls++
	return content.Pack{}, errors.New("unexpected normalized fetch")
}

func (fake *rawFetchFake) FetchRaw(context.Context, webfetch.Request) ([]byte, string, error) {
	fake.rawCalls++
	if fake.err != nil {
		return nil, "", fake.err
	}
	return fake.body, fake.contentType, nil
}

type fetchOnlyFake struct{}

func (fetchOnlyFake) Fetch(context.Context, webfetch.Request) (content.Pack, error) {
	return content.Pack{}, nil
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func executeCLI(
	t *testing.T,
	deps cli.Dependencies,
	stdin io.Reader,
	stdout io.Writer,
	stderr io.Writer,
	args ...string,
) error {
	t.Helper()
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	if stdout == nil {
		stdout = &bytes.Buffer{}
	}
	if stderr == nil {
		stderr = &bytes.Buffer{}
	}
	cmd := cli.NewRootCommand(deps)
	cmd.SetContext(context.Background())
	cmd.SetArgs(args)
	cmd.SetIn(stdin)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	return cmd.Execute()
}

func rawFetchCLI(t *testing.T, deps cli.Dependencies, args ...string) error {
	t.Helper()
	return executeCLI(t, deps, nil, io.Discard, io.Discard, args...)
}

func requireOwnerOnlyFileMode(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %q: %v", path, err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("file %q mode = %v, want 0600", path, info.Mode().Perm())
	}
}

func TestRawFetchArtifactsViaCLI(t *testing.T) {
	dir := t.TempDir()
	fake := &rawFetchFake{body: []byte("body"), contentType: "text/plain"}
	var stdout bytes.Buffer
	err := executeCLI(t, cli.Dependencies{WebFetch: fake}, nil, &stdout, io.Discard,
		"--output-dir", dir, "web", "fetch", "--raw", "https://example.test/files/report.pdf")
	if err != nil {
		t.Fatalf("raw fetch output-dir error = %v", err)
	}
	first := filepath.Join(dir, "report.pdf")
	data, readErr := os.ReadFile(first) //nolint:gosec // Test reads a temporary artifact.
	if readErr != nil || string(data) != "body" {
		t.Fatalf("first artifact = (%q, %v), want body", data, readErr)
	}
	requireOwnerOnlyFileMode(t, first)
	if err := rawFetchCLI(t, cli.Dependencies{WebFetch: fake}, "--output-dir", dir,
		"web", "fetch", "--raw", "https://example.test/files/report.pdf"); err != nil {
		t.Fatalf("second raw fetch output-dir error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "report-1.pdf")); err != nil {
		t.Fatalf("second artifact missing: %v", err)
	}
	if err := rawFetchCLI(t, cli.Dependencies{WebFetch: fake}, "--output-dir", dir,
		"web", "fetch", "--raw", "https://example.test/%2e%2e"); err != nil {
		t.Fatalf("fallback raw fetch error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "download")); err != nil {
		t.Fatalf("fallback artifact missing: %v", err)
	}

	loose := filepath.Join(t.TempDir(), "loose.dat")
	//nolint:gosec // Fixture starts with looser mode to verify rewrite tightens it.
	if err := os.WriteFile(loose, []byte("old"), 0o644); err != nil {
		t.Fatalf("write loose fixture: %v", err)
	}
	emptyType := &rawFetchFake{body: []byte("new")}
	if err := rawFetchCLI(t, cli.Dependencies{WebFetch: emptyType}, "--output-file", loose,
		"web", "fetch", "--raw", "https://example.test/data"); err != nil {
		t.Fatalf("raw fetch output-file error = %v", err)
	}
	requireOwnerOnlyFileMode(t, loose)
}

func TestRawFetchErrorsViaCLI(t *testing.T) {
	dir := t.TempDir()
	fake := &rawFetchFake{body: []byte("body"), contentType: "text/plain"}
	if err := rawFetchCLI(t, cli.Dependencies{WebFetch: fake}, "--output-file", dir,
		"web", "fetch", "--raw", "https://example.test/data"); err == nil {
		t.Fatal("raw fetch directory destination error = nil, want error")
	}
	if err := rawFetchCLI(t, cli.Dependencies{WebFetch: &rawFetchFake{err: errors.New("fetch failed")}},
		"--output-dir", dir, "web", "fetch", "--raw", "https://example.test/data"); err == nil {
		t.Fatal("raw fetch producer error = nil, want error")
	}
	if err := executeCLI(t, cli.Dependencies{WebFetch: fake}, nil, failingWriter{}, io.Discard,
		"--output", "-", "web", "fetch", "--raw", "https://example.test/data"); err == nil {
		t.Fatal("raw fetch stdout write error = nil, want error")
	}
	if err := rawFetchCLI(t, cli.Dependencies{WebFetch: fetchOnlyFake{}},
		"web", "fetch", "--raw", "https://example.test/data"); err == nil {
		t.Fatal("raw fetch missing capability error = nil, want error")
	}
	if runtime.GOOS == "windows" {
		return
	}
	readOnly := t.TempDir()
	if err := os.Chmod(readOnly, 0o000); err != nil {
		t.Fatalf("chmod read-only dir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(readOnly, 0o700) }) //nolint:gosec // Restore temporary fixture permissions.
	if err := rawFetchCLI(t, cli.Dependencies{WebFetch: fake}, "--output-dir", readOnly,
		"web", "fetch", "--raw", "https://example.test/data"); err == nil {
		t.Fatal("raw fetch read-only output-dir error = nil, want error")
	}
}

func TestCLIHelperErrorsViaRootCommand(t *testing.T) {
	if err := executeCLI(t, cli.Dependencies{}, nil, io.Discard, io.Discard, "--help=not-a-bool"); err == nil {
		t.Fatal("invalid help flag error = nil, want error")
	}
	if err := executeCLI(t, cli.Dependencies{}, nil, failingWriter{}, io.Discard, "schema"); err == nil {
		t.Fatal("schema failing writer error = nil, want error")
	}
	if err := executeCLI(t, cli.Dependencies{}, nil, io.Discard, io.Discard, "version", "--output-file", "-"); err == nil {
		t.Fatal("version invalid output-file error = nil, want error")
	}
}

type failingSearch struct{ err error }

func (search failingSearch) SearchWeb(context.Context, websearch.Options) (content.Pack, error) {
	return content.Pack{}, search.err
}

func (search failingSearch) SearchImages(context.Context, websearch.Options) (content.Pack, error) {
	return content.Pack{}, search.err
}

func (search failingSearch) SearchVideos(context.Context, websearch.Options) (content.Pack, error) {
	return content.Pack{}, search.err
}

type pdfFake struct {
	input string
}

func (fake *pdfFake) Extract(_ context.Context, input string, _ pdf2txt.Options) (content.Item, error) {
	fake.input = input
	data, err := os.ReadFile(input) //nolint:gosec // Test reads a temporary PDF input.
	if err != nil {
		return content.Item{}, err
	}
	return content.Item{Kind: content.KindPDF, Text: string(data)}, nil
}

func assertAttemptTrace(t *testing.T, trace, message, wantAttempt string) {
	t.Helper()
	for line := range strings.SplitSeq(trace, "\n") {
		if !strings.Contains(line, "command finished") {
			continue
		}
		if strings.Contains(message, "many") && strings.Contains(line, "attempt=") {
			t.Fatalf("many attempts trace = %q, want no attempt attribute", line)
		}
		if strings.Contains(message, "3 attempts") && !strings.Contains(line, "attempt="+wantAttempt) {
			t.Fatalf("attempt trace = %q, want attempt=%s", line, wantAttempt)
		}
	}
}

func TestVerboseTraceRedaction(t *testing.T) {
	var stderr bytes.Buffer
	err := executeCLI(t, cli.Dependencies{WebSearch: failingSearch{
		err: errors.New("request failed after 0 attempts at http://%zz?token=SECRET"),
	}}, nil, io.Discard, &stderr, "--verbose", "web", "search", "query")
	if err == nil {
		t.Fatal("verbose web search error = nil, want error")
	}
	finished := ""
	for line := range strings.SplitSeq(stderr.String(), "\n") {
		if strings.Contains(line, "command finished") {
			finished = line
			break
		}
	}
	if strings.Contains(finished, "SECRET") {
		t.Fatalf("verbose finished trace leaked secret: %s", finished)
	}
	if !strings.Contains(finished, "provider=web") || !strings.Contains(finished, "url=http://%zz") {
		t.Fatalf("verbose finished trace = %q, want provider=web and redacted url", finished)
	}
	for _, message := range []string{"request failed after many attempts", "request failed after 3 attempts"} {
		var trace bytes.Buffer
		runErr := executeCLI(t, cli.Dependencies{WebSearch: failingSearch{err: errors.New(message)}},
			nil, io.Discard, &trace, "--verbose", "web", "search", "query")
		if runErr == nil {
			t.Fatalf("verbose error %q = nil, want error", message)
		}
		assertAttemptTrace(t, trace.String(), message, "3")
	}
}

func TestVerboseConfigAndStdinBranches(t *testing.T) {
	var configStderr bytes.Buffer
	err := executeCLI(t, cli.Dependencies{}, nil, io.Discard, &configStderr,
		"--verbose", "--config", filepath.Join(t.TempDir(), "missing.yaml"), "version")
	if err == nil {
		t.Fatal("verbose missing config error = nil, want error")
	}
	if strings.Contains(configStderr.String(), "provider=") {
		t.Fatalf("non-provider verbose stderr = %q, want no provider attribute", configStderr.String())
	}
	if err := executeCLI(t, cli.Dependencies{}, nil, io.Discard, io.Discard, "web", "fetch", "-"); err == nil {
		t.Fatal("web fetch stdin placeholder error = nil, want invalid argument")
	}
	fake := &pdfFake{}
	if err := executeCLI(t, cli.Dependencies{PDF2Text: fake}, strings.NewReader(""),
		io.Discard, io.Discard, "pdf", "extract-text", "-"); err == nil {
		t.Fatal("pdf empty stdin error = nil, want error")
	}
	if err := executeCLI(t, cli.Dependencies{PDF2Text: fake}, strings.NewReader("12345"),
		io.Discard, io.Discard, "--max-bytes", "2", "pdf", "extract-text", "-"); err == nil {
		t.Fatal("pdf oversized stdin error = nil, want error")
	}
	max := strconv.FormatInt(math.MaxInt64, 10)
	if err := executeCLI(t, cli.Dependencies{PDF2Text: fake}, strings.NewReader("x"),
		io.Discard, io.Discard, "--max-bytes", max, "pdf", "extract-text", "-"); err != nil {
		t.Fatalf("pdf max-bytes stdin error = %v, want nil", err)
	}
}

type metadataYouTube struct {
	pack content.Pack
	err  error
}

func (fake *metadataYouTube) SearchVideos(context.Context, youtube.SearchOptions) (content.Pack, error) {
	return content.Pack{}, nil
}

func (fake *metadataYouTube) VideoDetails(context.Context, youtube.VideoDetailsOptions) (content.Pack, error) {
	return fake.pack, fake.err
}

type metadataYTDLP struct {
	items    []content.Item
	err      error
	requests []ytdlp.MetadataRequest
}

func (fake *metadataYTDLP) Metadata(_ context.Context, request ytdlp.MetadataRequest) (content.Item, error) {
	fake.requests = append(fake.requests, request)
	if fake.err != nil {
		return content.Item{}, fake.err
	}
	if len(fake.items) == 0 {
		return content.Item{}, nil
	}
	index := len(fake.requests) - 1
	if index >= len(fake.items) {
		index = len(fake.items) - 1
	}
	return fake.items[index], nil
}

func (fake *metadataYTDLP) DownloadSubtitles(context.Context, ytdlp.SubtitleRequest) (ytdlp.SubtitleFiles, error) {
	return ytdlp.SubtitleFiles{}, nil
}

func (fake *metadataYTDLP) ExtractAudio(context.Context, ytdlp.AudioRequest) (ytdlp.AudioFile, error) {
	return ytdlp.AudioFile{}, nil
}

func TestYouTubeMetadataMergeViaCLI(t *testing.T) {
	completeItem := content.Item{
		URL: "https://www.youtube.com/watch?v=abc",
		Metadata: map[string]any{
			"duration_seconds": 1,
			"channel":          "Channel",
			"upload_date":      "2009-10-25",
		},
	}
	youtubeFake := &metadataYouTube{pack: content.Pack{Items: []content.Item{completeItem}}}
	ytdlpFake := &metadataYTDLP{}
	if err := executeCLI(t, cli.Dependencies{YouTube: youtubeFake, YTDLP: ytdlpFake},
		nil, io.Discard, io.Discard, "youtube", "metadata", "dQw4w9WgXcQ"); err != nil {
		t.Fatalf("youtube metadata complete error = %v", err)
	}
	if len(ytdlpFake.requests) != 0 {
		t.Fatalf("yt-dlp calls = %d, want none for complete metadata", len(ytdlpFake.requests))
	}

	incomplete := content.Item{
		URL:      "https://www.youtube.com/watch?v=abc",
		Metadata: map[string]any{"duration_seconds": 9},
	}
	youtubeFake = &metadataYouTube{pack: content.Pack{Items: []content.Item{incomplete}}}
	ytdlpFake = &metadataYTDLP{items: []content.Item{{Metadata: map[string]any{
		"duration_seconds": 7,
		"uploader":         "Ch",
		"upload_date":      "20200102",
	}}}}
	var stdout bytes.Buffer
	if err := executeCLI(t, cli.Dependencies{YouTube: youtubeFake, YTDLP: ytdlpFake},
		nil, &stdout, io.Discard, "youtube", "metadata", "dQw4w9WgXcQ"); err != nil {
		t.Fatalf("youtube metadata merge error = %v", err)
	}
	var pack content.Pack
	if err := json.Unmarshal(stdout.Bytes(), &pack); err != nil {
		t.Fatalf("decode metadata pack: %v\n%s", err, stdout.String())
	}
	item := pack.Items[0]
	if item.Metadata["duration_seconds"] != float64(9) || item.Metadata["channel"] != "Ch" ||
		item.Metadata["upload_date"] != "2020-01-02" {
		t.Fatalf("merged metadata = %#v, want API duration and fallback channel/date", item.Metadata)
	}
}

func TestYouTubeMetadataFallbackViaCLI(t *testing.T) {
	videoIDItem := content.Item{Metadata: map[string]any{}}
	youtubeFake := &metadataYouTube{pack: content.Pack{Items: []content.Item{videoIDItem}}}
	// Missing URL and video_id must fail before any fallback call.
	if err := executeCLI(t, cli.Dependencies{YouTube: youtubeFake, YTDLP: &metadataYTDLP{}},
		nil, io.Discard, io.Discard, "youtube", "metadata", "dQw4w9WgXcQ"); err == nil {
		t.Fatal("youtube metadata missing URL error = nil, want error")
	}

	fromID := content.Item{Metadata: map[string]any{"video_id": "abc"}}
	youtubeFake = &metadataYouTube{pack: content.Pack{Items: []content.Item{fromID}}}
	ytdlpFake := &metadataYTDLP{items: []content.Item{{Metadata: map[string]any{
		"duration_seconds": "bad",
		"channel":          "Channel",
		"upload_date":      12,
	}}}}
	if err := executeCLI(t, cli.Dependencies{YouTube: youtubeFake, YTDLP: ytdlpFake},
		nil, io.Discard, io.Discard, "youtube", "metadata", "dQw4w9WgXcQ"); err != nil {
		t.Fatalf("youtube metadata video_id fallback error = %v", err)
	}
	if len(ytdlpFake.requests) != 1 || !strings.Contains(ytdlpFake.requests[0].URL, "watch?v=abc") {
		t.Fatalf("yt-dlp requests = %#v, want rebuilt watch URL", ytdlpFake.requests)
	}

	incomplete := content.Item{
		URL:      "https://www.youtube.com/watch?v=abc",
		Metadata: map[string]any{"duration_seconds": 9},
	}
	youtubeFake = &metadataYouTube{pack: content.Pack{Items: []content.Item{incomplete}}}
	fallbackFake := &metadataYTDLP{err: errors.New("fallback failed")}
	if err := executeCLI(t, cli.Dependencies{YouTube: youtubeFake, YTDLP: fallbackFake},
		nil, io.Discard, io.Discard, "youtube", "metadata", "dQw4w9WgXcQ"); err == nil {
		t.Fatal("youtube metadata fallback error = nil, want error")
	}
}

func TestYouTubeUploadDateMergeViaCLI(t *testing.T) {
	dateCases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{raw: "", want: "", ok: false},
		{raw: " 20091025 ", want: "2009-10-25", ok: true},
		{raw: "2009-10-25", want: "2009-10-25", ok: true},
		{raw: "2009x025", want: "2009x025", ok: true},
	}
	for _, tc := range dateCases {
		youtubeFake := &metadataYouTube{pack: content.Pack{Items: []content.Item{{
			URL:      "https://www.youtube.com/watch?v=abc",
			Metadata: map[string]any{"duration_seconds": 1, "channel": "Ch"},
		}}}}
		ytdlpFake := &metadataYTDLP{items: []content.Item{{
			Metadata: map[string]any{"upload_date": tc.raw},
		}}}
		var out bytes.Buffer
		if err := executeCLI(t, cli.Dependencies{YouTube: youtubeFake, YTDLP: ytdlpFake},
			nil, &out, io.Discard, "youtube", "metadata", "dQw4w9WgXcQ"); err != nil {
			t.Fatalf("youtube metadata date %q error = %v", tc.raw, err)
		}
		var result content.Pack
		if err := json.Unmarshal(out.Bytes(), &result); err != nil {
			t.Fatalf("decode date pack: %v", err)
		}
		got, present := result.Items[0].Metadata["upload_date"]
		if tc.ok && (!present || got != tc.want) {
			t.Fatalf("upload_date(%q) = (%v, %v), want %q", tc.raw, got, present, tc.want)
		}
		if !tc.ok && present {
			t.Fatalf("upload_date(%q) = %v, want absent", tc.raw, got)
		}
	}
}
