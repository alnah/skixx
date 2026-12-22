package ytdlp_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/tools"
	"github.com/alnah/skixx/internal/ytdlp"
)

type coverageYtDLPRunner struct {
	result tools.Result
	err    error
}

func (runner coverageYtDLPRunner) Run(context.Context, tools.Command) (tools.Result, error) {
	return runner.result, runner.err
}

func TestExtractAudioValidationAndFailureBranches(t *testing.T) {
	client := ytdlp.New(ytdlp.Config{ToolPath: "yt-dlp", Runner: coverageYtDLPRunner{}})
	if _, err := client.ExtractAudio(context.Background(), ytdlp.AudioRequest{URL: "not-a-url"}); err == nil {
		t.Fatal("ExtractAudio(invalid URL) error = nil, want error")
	}
	invalidRange := ytdlp.TimeRange{Start: 2 * time.Second, End: time.Second}
	if _, err := client.ExtractAudio(
		context.Background(),
		ytdlp.AudioRequest{URL: "https://youtu.be/abc", Section: invalidRange},
	); err == nil {
		t.Fatal("ExtractAudio(invalid section) error = nil, want error")
	}

	client = ytdlp.New(ytdlp.Config{
		ToolPath: "yt-dlp",
		Runner:   coverageYtDLPRunner{err: errors.New("runner failed")},
	})
	if _, err := client.ExtractAudio(context.Background(), ytdlp.AudioRequest{URL: "https://youtu.be/abc"}); err == nil {
		t.Fatal("ExtractAudio(runner error) error = nil, want error")
	}

	client = ytdlp.New(ytdlp.Config{
		ToolPath: "yt-dlp",
		Runner:   coverageYtDLPRunner{result: tools.Result{Stdout: []byte("")}},
	})
	if _, err := client.ExtractAudio(context.Background(), ytdlp.AudioRequest{URL: "https://youtu.be/abc"}); err == nil {
		t.Fatal("ExtractAudio(missing output) error = nil, want error")
	}
}
