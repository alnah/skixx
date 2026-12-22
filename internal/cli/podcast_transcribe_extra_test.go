package cli

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestRunPodcastTranscribeArgumentValidation(t *testing.T) {
	cmd := &cobra.Command{Use: "podcast transcribe"}
	root := &rootFlags{}
	deps := &Dependencies{}
	if err := runPodcastTranscribe(cmd, root, deps, &transcribeOptions{Capabilities: true}, []string{"feed"}); err == nil {
		t.Fatal("runPodcastTranscribe(capabilities with args) error = nil, want error")
	}
	if err := runPodcastTranscribe(cmd, root, deps, &transcribeOptions{}, nil); err == nil {
		t.Fatal("runPodcastTranscribe(missing args) error = nil, want error")
	}
}
