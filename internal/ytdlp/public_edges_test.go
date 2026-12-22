package ytdlp_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alnah/skixx/internal/tools"
	"github.com/alnah/skixx/internal/ytdlp"
)

type publicYtDLPRunner struct {
	handler func(tools.Command) (tools.Result, error)
}

func (runner publicYtDLPRunner) Run(_ context.Context, command tools.Command) (tools.Result, error) {
	return runner.handler(command)
}

func newPublicYtDLPClient(handler func(tools.Command) (tools.Result, error)) *ytdlp.Client {
	return ytdlp.New(ytdlp.Config{ToolPath: "yt-dlp", Runner: publicYtDLPRunner{handler: handler}})
}

func TestExtractAudioRefusalAndCleanupErrors(t *testing.T) {
	client := newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
		return tools.Result{
			Stderr: []byte("larger than max-filesize (999999999999999999999999999999 bytes > 1 bytes)"),
		}, errors.New("exit failed")
	})
	_, err := client.ExtractAudio(context.Background(), ytdlp.AudioRequest{
		URL:       "https://youtu.be/abc",
		OutputDir: t.TempDir(),
		MaxBytes:  1,
	})
	if !errors.Is(err, ytdlp.ErrFileTooLarge) {
		t.Fatalf("ExtractAudio(overflow refusal) error = %v, want ErrFileTooLarge", err)
	}

	outputDir := t.TempDir()
	file := filepath.Join(outputDir, "audio.m4a")
	if err = os.WriteFile(file, []byte("0123456789"), 0o600); err != nil {
		t.Fatalf("write oversized audio fixture: %v", err)
	}
	nonEmptyDir := filepath.Join(outputDir, "non-empty")
	if err = os.Mkdir(nonEmptyDir, 0o700); err != nil {
		t.Fatalf("mkdir non-empty artifact dir: %v", err)
	}
	if err = os.WriteFile(filepath.Join(nonEmptyDir, "keep"), []byte("x"), 0o600); err != nil {
		t.Fatalf("write non-empty member: %v", err)
	}
	client = newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(file + "\n" + nonEmptyDir + "\n")}, nil
	})
	_, err = client.ExtractAudio(context.Background(), ytdlp.AudioRequest{
		URL:       "https://youtu.be/abc",
		OutputDir: outputDir,
		MaxBytes:  3,
	})
	if !errors.Is(err, ytdlp.ErrFileTooLarge) {
		t.Fatalf("ExtractAudio(cleanup error) error = %v, want ErrFileTooLarge", err)
	}
}

func TestExtractAudioOutputPathBranches(t *testing.T) {
	outputDir := t.TempDir()
	client := newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
		return tools.Result{}, nil
	})
	if _, err := client.ExtractAudio(context.Background(), ytdlp.AudioRequest{
		URL:       "https://youtu.be/abc",
		OutputDir: outputDir,
	}); err == nil {
		t.Fatal("ExtractAudio(empty output) error = nil, want missing path error")
	}

	file := filepath.Join(outputDir, "audio.m4a")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write audio fixture: %v", err)
	}
	client = newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte("  " + file + " \n\n")}, nil
	})
	audio, err := client.ExtractAudio(context.Background(), ytdlp.AudioRequest{
		URL:       "https://youtu.be/abc",
		OutputDir: outputDir,
	})
	if err != nil || audio.Path != file {
		t.Fatalf("ExtractAudio() = (%#v, %v), want %q", audio, err, file)
	}
}

func TestDownloadSubtitlesDiscoveryBranches(t *testing.T) {
	outputDir := t.TempDir()
	for _, name := range []string{"abc.fr.vtt", "abc.fr.fr.vtt", "abc.en.srt", "other.fr.vtt", "abc.fr"} {
		if err := os.WriteFile(filepath.Join(outputDir, name), []byte("x"), 0o600); err != nil {
			t.Fatalf("write subtitle fixture: %v", err)
		}
	}
	if err := os.Mkdir(filepath.Join(outputDir, "abc.de.vtt"), 0o700); err != nil {
		t.Fatalf("mkdir subtitle fixture directory: %v", err)
	}

	client := newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
		return tools.Result{}, nil
	})
	paths, err := client.DownloadSubtitles(context.Background(), ytdlp.SubtitleRequest{
		OutputDir: outputDir,
		URL:       "https://youtu.be/abc",
		Languages: []string{"FR", "fr", "en"},
		Format:    ".vtt/srt,best",
	})
	if err != nil {
		t.Fatalf("DownloadSubtitles() error = %v", err)
	}
	want := []string{
		filepath.Join(outputDir, "abc.fr.fr.vtt"),
		filepath.Join(outputDir, "abc.en.srt"),
	}
	if !slices.Equal(paths.Paths, want) {
		t.Fatalf("DownloadSubtitles() = %#v, want %#v", paths.Paths, want)
	}

	all, err := client.DownloadSubtitles(context.Background(), ytdlp.SubtitleRequest{
		OutputDir: outputDir,
		URL:       "https://youtu.be/abc",
		Format:    "best/worst",
	})
	if err != nil {
		t.Fatalf("DownloadSubtitles(all) error = %v", err)
	}
	if len(all.Paths) < 3 {
		t.Fatalf("DownloadSubtitles(all) = %#v, want matching regular files", all.Paths)
	}

	dedupDir := t.TempDir()
	dedupFile := filepath.Join(dedupDir, "abc.fr.vtt")
	if err = os.WriteFile(dedupFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write dedup fixture: %v", err)
	}
	client = newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(dedupFile + "\n")}, nil
	})
	dedup, err := client.DownloadSubtitles(context.Background(), ytdlp.SubtitleRequest{
		OutputDir: dedupDir,
		URL:       "https://youtu.be/abc",
		Languages: []string{"fr"},
	})
	if err != nil || len(dedup.Paths) != 1 || dedup.Paths[0] != dedupFile {
		t.Fatalf("DownloadSubtitles(dedup) = (%#v, %v), want one %q", dedup, err, dedupFile)
	}
}

func TestDownloadSubtitlesPrintedPathAndErrorBranches(t *testing.T) {
	outputDir := t.TempDir()
	file := filepath.Join(outputDir, "abc.fr.vtt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("write subtitle fixture: %v", err)
	}
	outside := filepath.Join(t.TempDir(), "outside.vtt")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatalf("write outside fixture: %v", err)
	}
	client := newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
		stdout := "\n " + file + " \n\n" + outside + "\n" +
			filepath.Join(outputDir, "missing.vtt") + "\n"
		return tools.Result{Stdout: []byte(stdout)}, nil
	})
	paths, err := client.DownloadSubtitles(context.Background(), ytdlp.SubtitleRequest{
		OutputDir:        outputDir,
		URL:              "https://example.test/no-video",
		Languages:        []string{"fr"},
		IncludeAutomatic: true,
	})
	if err != nil || len(paths.Paths) != 1 || paths.Paths[0] != file {
		t.Fatalf("DownloadSubtitles(printed paths) = (%#v, %v), want only %q", paths, err, file)
	}

	blankClient := newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(file + "\n")}, nil
	})
	blank, err := blankClient.DownloadSubtitles(context.Background(), ytdlp.SubtitleRequest{
		URL: "https://example.test/no-video", OutputDir: "   ", IncludeAutomatic: true,
	})
	if err != nil || len(blank.Paths) != 1 || blank.Paths[0] != file {
		t.Fatalf("DownloadSubtitles(blank output dir) = (%#v, %v), want %q", blank, err, file)
	}
	if _, err = blankClient.DownloadSubtitles(context.Background(), ytdlp.SubtitleRequest{
		URL: "https://youtu.be/abc", OutputDir: filepath.Join(t.TempDir(), "missing"), IncludeAutomatic: true,
	}); !errors.Is(err, ytdlp.ErrSubtitlesMissing) {
		t.Fatalf("DownloadSubtitles(missing output dir) error = %v, want ErrSubtitlesMissing", err)
	}

	withDir := newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
		return tools.Result{Stdout: []byte(file + "\n")}, nil
	})
	got, err := withDir.DownloadSubtitles(context.Background(), ytdlp.SubtitleRequest{
		URL:              "https://example.test/no-video",
		IncludeAutomatic: true,
	})
	if err != nil || len(got.Paths) != 1 || got.Paths[0] != file {
		t.Fatalf("DownloadSubtitles(no output dir) = (%#v, %v), want %q", got, err, file)
	}

	errorCases := []struct {
		stderr string
		want   error
	}{
		{stderr: "No Subtitles found", want: ytdlp.ErrSubtitlesMissing},
		{stderr: "HTTP Error 429", want: ytdlp.ErrRateLimited},
		{stderr: "Requested format is not available", want: ytdlp.ErrFormatUnavailable},
		{stderr: "Private video", want: ytdlp.ErrVideoUnavailable},
	}
	for _, tc := range errorCases {
		errClient := newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
			return tools.Result{Stderr: []byte(tc.stderr)}, errors.New("exit failed")
		})
		_, err := errClient.DownloadSubtitles(context.Background(), ytdlp.SubtitleRequest{
			URL:              "https://youtu.be/abc",
			OutputDir:        t.TempDir(),
			IncludeAutomatic: true,
		})
		if !errors.Is(err, tc.want) {
			t.Errorf("DownloadSubtitles(%q) error = %v, want %v", tc.stderr, err, tc.want)
		}
	}
}

func TestVideoIDsAreExtractedFromSupportedURLShapes(t *testing.T) {
	tests := map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":               "dQw4w9WgXcQ",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ":                 "dQw4w9WgXcQ",
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ":             "dQw4w9WgXcQ",
		"https://youtube-nocookie.com/embed/dQw4w9WgXcQ":            "dQw4w9WgXcQ",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":                "dQw4w9WgXcQ",
		"https://www.youtube.com/live/dQw4w9WgXcQ":                  "dQw4w9WgXcQ",
		"https://www.youtube.com/v/dQw4w9WgXcQ":                     "dQw4w9WgXcQ",
		"https://www.youtu.be/dQw4w9WgXcQ?t=10":                     "dQw4w9WgXcQ",
		"https://YOUTU.BE/dQw4w9WgXcQ":                              "dQw4w9WgXcQ",
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&list=playlist": "dQw4w9WgXcQ",
		"https://youtu.be//dQw4w9WgXcQ":                             "dQw4w9WgXcQ",
	}
	for rawURL, wantID := range tests {
		outputDir := t.TempDir()
		wantFile := filepath.Join(outputDir, wantID+".fr.vtt")
		if err := os.WriteFile(wantFile, []byte("x"), 0o600); err != nil {
			t.Fatalf("write subtitle fixture: %v", err)
		}
		client := newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
			return tools.Result{}, nil
		})
		got, err := client.DownloadSubtitles(context.Background(), ytdlp.SubtitleRequest{
			OutputDir: outputDir,
			URL:       rawURL,
			Languages: []string{"fr"},
		})
		if err != nil || len(got.Paths) != 1 || got.Paths[0] != wantFile {
			t.Fatalf("DownloadSubtitles(%q) = (%#v, %v), want %q", rawURL, got, err, wantFile)
		}
	}

	invalid := []string{
		"https://www.youtube.com/channel/UC123",
		"https://www.youtube.com/watch?v=",
		"https://example.test/watch?v=dQw4w9WgXcQ",
		"https://youtu.be/",
		"https://www.youtube.com/shorts/",
		"https://www.youtube.com/shorts/../etc",
		"https://www.youtube.com/shorts/a..b",
		"https://www.youtube.com/watch?v=.",
		"https://www.youtube.com/watch?v=..",
		"https://www.youtube.com/watch?v=a..b",
		"https://youtu.be/a%2Fb",
		"https://youtu.be/a%5Cb",
	}
	for _, rawURL := range invalid {
		client := newPublicYtDLPClient(func(tools.Command) (tools.Result, error) {
			return tools.Result{}, nil
		})
		_, err := client.DownloadSubtitles(context.Background(), ytdlp.SubtitleRequest{
			URL:              rawURL,
			OutputDir:        t.TempDir(),
			IncludeAutomatic: true,
		})
		if !errors.Is(err, ytdlp.ErrSubtitlesMissing) {
			t.Fatalf("DownloadSubtitles(%q) error = %v, want ErrSubtitlesMissing", rawURL, err)
		}
	}
}
