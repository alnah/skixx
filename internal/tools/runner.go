package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const (
	// maxStderrExcerptBytes bounds the stderr excerpt embedded in run errors.
	maxStderrExcerptBytes = 512
	// redactedCommandPart replaces non-path command arguments in errors.
	redactedCommandPart = "[redacted]"
)

// Runner executes one validated external command without shell interpolation.
type Runner interface {
	Run(ctx context.Context, command Command) (Result, error)
}

// LocalRunner runs external commands on the local machine.
type LocalRunner struct{}

// Command describes one external process execution without shell interpolation.
type Command struct {
	Tool             ToolName
	Path             string
	Args             []string
	StdoutLimitBytes int64
	StderrLimitBytes int64
}

// Result captures a completed external process.
type Result struct {
	Stdout          []byte
	Stderr          []byte
	StdoutTruncated bool
	StderrTruncated bool
	ExitCode        int
}

// Run executes a command with the default local runner.
func Run(ctx context.Context, command Command) (Result, error) {
	return LocalRunner{}.Run(ctx, command)
}

// Run executes a command with context cancellation and captured output. Errors
// name the tool and, for failed exits, the exit code plus a bounded stderr
// excerpt. The diagnostic hides the executable directory, URLs, and every
// non-path argument; a path argument keeps only its basename, and a flag in
// readableArgumentFlags keeps its name and value, so argv and filesystem layout
// stay out of user-visible messages while the request stays identifiable.
func (LocalRunner) Run(ctx context.Context, command Command) (Result, error) {
	result := Result{ExitCode: -1}
	toolName := commandToolName(command)

	if err := ctx.Err(); err != nil {
		return result, fmt.Errorf("run %s: %w", toolName, err)
	}
	if err := validateExecutablePath(command.Path); err != nil {
		return result, commandFailure(command, ErrToolMissing, err)
	}

	//nolint:gosec // External tools are explicit executable paths, never shell strings.
	cmd := exec.CommandContext(ctx, command.Path, command.Args...)
	cmd.Env = toolEnvironment(os.Environ())
	stdout := newCapturedOutput(command.StdoutLimitBytes)
	stderr := newCapturedOutput(command.StderrLimitBytes)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err := cmd.Run()
	result.Stdout = stdout.Bytes()
	result.Stderr = stderr.Bytes()
	result.StdoutTruncated = stdout.Truncated()
	result.StderrTruncated = stderr.Truncated()
	if cmd.ProcessState != nil {
		result.ExitCode = cmd.ProcessState.ExitCode()
	}

	if ctxErr := ctx.Err(); ctxErr != nil {
		return result, fmt.Errorf("run %s: %w", toolName, ctxErr)
	}
	if err == nil {
		return result, nil
	}
	if isMissingExecutableError(err) {
		return result, commandFailure(command, ErrToolMissing, err)
	}
	if _, ok := errors.AsType[*exec.ExitError](err); ok {
		return result, fmt.Errorf(
			"run %s exited %d: %w%s",
			toolName,
			result.ExitCode,
			ErrToolFailed,
			stderrExcerpt(command, result.Stderr),
		)
	}

	return result, commandFailure(command, ErrToolFailed, err)
}

func isMissingExecutableError(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, exec.ErrNotFound)
}

// toolEnvironment copies the parent environment without provider or CI credentials.
func toolEnvironment(environment []string) []string {
	filtered := make([]string, 0, len(environment))
	for _, entry := range environment {
		name, _, ok := strings.Cut(entry, "=")
		if !ok || isSensitiveToolEnvironment(name) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func isSensitiveToolEnvironment(name string) bool {
	switch strings.ToUpper(name) {
	case "BRAVE_API_KEY",
		"YOUTUBE_API_KEY",
		"PODCASTINDEX_API_KEY",
		"PODCASTINDEX_API_SECRET",
		"ASSEMBLYAI_API_KEY",
		"OPENAI_API_KEY",
		"GITHUB_TOKEN",
		"GH_TOKEN",
		"CODECOV_TOKEN":
		return true
	default:
		return false
	}
}

type capturedOutput struct {
	buffer    bytes.Buffer
	limit     int64
	truncated bool
}

func newCapturedOutput(limit int64) *capturedOutput {
	return &capturedOutput{limit: limit}
}

func (output *capturedOutput) Write(p []byte) (int, error) {
	if output.limit <= 0 {
		if _, err := output.buffer.Write(p); err != nil {
			return 0, err
		}
		return len(p), nil
	}

	remaining := output.limit - int64(output.buffer.Len())
	if remaining > 0 {
		writeLength := len(p)
		if int64(writeLength) > remaining {
			writeLength = int(remaining)
		}
		if _, err := output.buffer.Write(p[:writeLength]); err != nil {
			return 0, err
		}
	}
	if int64(len(p)) > remaining {
		output.truncated = true
	}

	return len(p), nil
}

func (output *capturedOutput) Bytes() []byte {
	return output.buffer.Bytes()
}

func (output *capturedOutput) Truncated() bool {
	return output.truncated
}
