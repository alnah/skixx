// Command check-doc-drift reports when code changed after the document that
// describes it. It reads Git history, so pairs stay explicit and stable; it
// never edits documents or treats unknown history as stale.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

type gitRunner func(args ...string) (string, error)

func main() {
	code := run(os.Args[1:], os.Stdout, os.Stderr, execGit)
	os.Exit(code)
}

func execGit(args ...string) (string, error) {
	//nolint:gosec // Git executable is fixed; arguments come from repository paths.
	output, err := exec.CommandContext(context.Background(), "git", args...).Output()
	return strings.TrimSpace(string(output)), err
}

func run(args []string, stdout, stderr io.Writer, git gitRunner) int {
	if len(args) < 2 || len(args)%2 != 0 {
		_, _ = fmt.Fprintln(stderr, "usage: check-doc-drift <code_path> <doc_path> [<code_path> <doc_path> ...]")
		return 2
	}
	status := 0
	for len(args) >= 2 {
		codePath, docPath := args[0], args[1]
		args = args[2:]
		codeRev, _ := git("log", "-1", "--format=%H", "--", codePath)
		docRev, _ := git("log", "-1", "--format=%H", "--", docPath)
		shallowPath, _ := git("rev-parse", "--git-path", "shallow")
		if codeRev == "" || docRev == "" {
			_, _ = fmt.Fprintf(stdout, "can't tell: no commit touches %s or %s\n", codePath, docPath)
			continue
		}
		if shallowContains(shallowPath, codeRev, docRev) {
			_, _ = fmt.Fprintf(stdout, "can't tell: shallow history for %s or %s\n", codePath, docPath)
			continue
		}
		if codeRev == docRev {
			_, _ = fmt.Fprintf(stdout, "current: changed together: %s\n", docPath)
			continue
		}
		if _, err := git("merge-base", "--is-ancestor", docRev, codeRev); err == nil {
			_, _ = fmt.Fprintf(stdout, "stale: code changed after doc: %s -> %s\n", codePath, docPath)
			status = 1
			continue
		}
		if _, err := git("merge-base", "--is-ancestor", codeRev, docRev); err == nil {
			_, _ = fmt.Fprintf(stdout, "current: doc changed after code: %s\n", docPath)
			continue
		}
		_, _ = fmt.Fprintf(stdout, "can't tell: unrelated history for %s and %s\n", codePath, docPath)
	}
	return status
}

// shallowContains detects commits hidden by a shallow clone; history is
// incomplete there, so callers report "can't tell" instead of guessing.
func shallowContains(path, codeRev, docRev string) bool {
	if path == "" {
		return false
	}
	data, err := os.ReadFile(path) //nolint:gosec // Path comes from git rev-parse --git-path.
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == codeRev || line == docRev {
			return true
		}
	}
	return false
}
