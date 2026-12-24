package cli

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/alnah/skixx/internal/processguard"
)

// Execute builds the default CLI, runs args, and returns the command error without exiting.
func Execute(ctx context.Context, args []string, stdout io.Writer, stderr io.Writer) error {
	if processguard.IsGuardInvocation(args) {
		return processguard.Run(os.Stdin)
	}
	cmd := NewRootCommand(Dependencies{})
	cmd.SetContext(ctx)
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	return cmd.Execute()
}

func commandContext(cmd *cobra.Command, options *rootFlags) (context.Context, context.CancelFunc) {
	ctx := cmd.Context()
	if options.Runtime.Limits.Timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, options.Runtime.Limits.Timeout)
}

// requestTimeout returns the merged timeout when flags or config set it, or 0
// for provider defaults.
func requestTimeout(cmd *cobra.Command, options *rootFlags) time.Duration {
	if persistentFlagChanged(cmd.Root(), "timeout") || options.AppliedConfig.Timeout {
		return options.Runtime.Limits.Timeout
	}
	return 0
}
