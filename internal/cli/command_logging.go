package cli

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/spf13/cobra"
)

// instrumentCommandLogging wraps command execution with debug traces when
// --verbose is set. Traces go to the command error stream, so stdout keeps the
// JSON contract and a quiet run writes nothing. Each run emits exactly one
// started trace and one finished trace: the pre-run wrapper traces only a
// failure raised before the command body, which the run wrapper never observes,
// and leaves a successful run to the run wrapper. Duration is measured from the
// start of the pre-run.
func instrumentCommandLogging(command *cobra.Command, options *rootFlags) {
	if command.PersistentPreRunE != nil {
		preRun := command.PersistentPreRunE
		command.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
			started := time.Now()
			preRunErr := preRun(cmd, args)
			if preRunErr != nil {
				logVerboseStarted(cmd, options)
				logVerboseFinished(cmd, options, started, preRunErr)
			}
			return preRunErr
		}
	}

	if command.RunE != nil {
		run := command.RunE
		command.RunE = func(cmd *cobra.Command, args []string) error {
			logVerboseStarted(cmd, options)
			started := time.Now()
			runErr := run(cmd, args)
			logVerboseFinished(cmd, options, started, runErr)
			return runErr
		}
	}

	for _, child := range command.Commands() {
		instrumentCommandLogging(child, options)
	}
}

// logVerboseStarted writes one started trace for cmd when verbose is set.
func logVerboseStarted(cmd *cobra.Command, options *rootFlags) {
	newVerboseLogger(options.Verbose, cmd.ErrOrStderr()).
		Debug("command started", "command", cmd.CommandPath())
}

// logVerboseFinished writes one finished trace with the command, exit code,
// duration, and, on failure, the failure attributes. A nil command context
// falls back to context.Background, so the trace is always emitted.
func logVerboseFinished(cmd *cobra.Command, options *rootFlags, started time.Time, err error) {
	attributes := []slog.Attr{
		slog.String("command", cmd.CommandPath()),
		slog.Int("exit_code", ExitCode(err)),
		slog.Duration("duration", time.Since(started)),
	}
	if err != nil {
		attributes = append(attributes, verboseFailureAttrs(cmd, err)...)
	}

	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	newVerboseLogger(options.Verbose, cmd.ErrOrStderr()).
		LogAttrs(ctx, slog.LevelDebug, "command finished", attributes...)
}

// verboseFailureAttrs describes one failure for a verbose finished trace, with
// the provider first, then the cause, step, and failure metadata.
func verboseFailureAttrs(cmd *cobra.Command, err error) []slog.Attr {
	failure := verboseErrorAttrs(err)
	provider := commandProvider(cmd.CommandPath())
	if provider == "" {
		return failure
	}

	attributes := make([]slog.Attr, 0, len(failure)+1)
	attributes = append(attributes, slog.String("provider", provider))
	return append(attributes, failure...)
}

// newVerboseLogger returns a text debug logger writing to writer, or a logger
// that discards every record when verbose is false. Logging never touches
// stdout and never changes the bytes a quiet run writes to stderr.
func newVerboseLogger(verbose bool, writer io.Writer) *slog.Logger {
	if !verbose {
		return slog.New(slog.DiscardHandler)
	}
	return slog.New(slog.NewTextHandler(writer, &slog.HandlerOptions{Level: slog.LevelDebug}))
}
