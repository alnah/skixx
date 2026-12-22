package cli_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/alnah/skixx/internal/cli"
)

func TestCommandGroupWithoutSubcommandPrintsHelp(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := cli.NewRootCommand(cli.Dependencies{})
	cmd.SetContext(context.Background())
	cmd.SetArgs([]string{"browser"})
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("browser group error = %v, want help output; stderr: %s", err, stderr.String())
	}
	if stdout.Len() == 0 {
		t.Fatal("browser group stdout = empty, want help output")
	}
}

func TestCommandGroupRejectsUnknownSubcommand(t *testing.T) {
	cmd := cli.NewRootCommand(cli.Dependencies{})
	cmd.SetContext(context.Background())
	cmd.SetArgs([]string{"browser", "missing"})
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("browser unknown subcommand error = nil, want unknown command")
	}
	if got := cli.ExitCode(err); got != 2 {
		t.Fatalf("ExitCode(%v) = %d, want 2", err, got)
	}
}
