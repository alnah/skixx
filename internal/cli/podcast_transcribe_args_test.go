package cli_test

import (
	"context"
	"io"
	"testing"

	"github.com/alnah/skixx/internal/cli"
)

func TestPodcastTranscribeRejectsInvalidArguments(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{name: "capabilities with feed", args: []string{"podcast", "transcribe", "--capabilities", "feed"}},
		{name: "missing episode", args: []string{"podcast", "transcribe", "feed"}},
		{name: "missing arguments", args: []string{"podcast", "transcribe"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := cli.NewRootCommand(cli.Dependencies{})
			cmd.SetContext(context.Background())
			cmd.SetArgs(tt.args)
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			err := cmd.Execute()
			if err == nil {
				t.Fatal("podcast transcribe error = nil, want invalid arguments")
			}
			if got := cli.ExitCode(err); got != 2 {
				t.Fatalf("ExitCode(%v) = %d, want 2", err, got)
			}
		})
	}
}
