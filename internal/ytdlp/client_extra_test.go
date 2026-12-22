//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package ytdlp

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alnah/skixx/internal/tools"
)

type coverageYtDLPRunner struct {
	result tools.Result
	err    error
}

func (runner coverageYtDLPRunner) Run(context.Context, tools.Command) (tools.Result, error) {
	return runner.result, runner.err
}

func TestExtractAudioValidationAndFailureBranches(t *testing.T) {
	client := New(Config{ToolPath: "yt-dlp", Runner: coverageYtDLPRunner{}})
	if _, err := client.ExtractAudio(context.Background(), AudioRequest{URL: "not-a-url"}); err == nil {
		t.Fatal("ExtractAudio(invalid URL) error = nil, want error")
	}
	if _, err := client.ExtractAudio(context.Background(), AudioRequest{URL: "https://youtu.be/abc", Section: TimeRange{Start: 2 * time.Second, End: time.Second}}); err == nil {
		t.Fatal("ExtractAudio(invalid section) error = nil, want error")
	}

	client = New(Config{ToolPath: "yt-dlp", Runner: coverageYtDLPRunner{err: errors.New("runner failed")}})
	if _, err := client.ExtractAudio(context.Background(), AudioRequest{URL: "https://youtu.be/abc"}); err == nil {
		t.Fatal("ExtractAudio(runner error) error = nil, want error")
	}

	client = New(Config{ToolPath: "yt-dlp", Runner: coverageYtDLPRunner{result: tools.Result{Stdout: []byte("")}}})
	if _, err := client.ExtractAudio(context.Background(), AudioRequest{URL: "https://youtu.be/abc"}); err == nil {
		t.Fatal("ExtractAudio(missing output) error = nil, want error")
	}
}
