// Command ensure-v0-release-tag protects the pre-1.0 release contract. It
// accepts only exact v0.Y.Z tags and allows snapshot runs when no tag exists,
// preventing accidental prerelease or major-version publication.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

var validReleaseTag = regexp.MustCompile(`^v0\.[0-9]+\.[0-9]+$`)

type describeFunc func() (string, error)

func main() {
	os.Exit(run(os.Args[1:], os.Getenv, describeGitTag, os.Stderr))
}

func describeGitTag() (string, error) {
	output, err := exec.CommandContext(context.Background(), "git", "describe", "--tags", "--exact-match", "HEAD").Output()
	return strings.TrimSpace(string(output)), err
}

func run(args []string, getenv func(string) string, describe describeFunc, stderr io.Writer) int {
	if len(args) > 1 {
		_, _ = fmt.Fprintln(stderr, "expected at most one release tag argument")
		return 1
	}
	var tag, source string
	switch {
	case len(args) == 1:
		tag, source = args[0], "argument"
		if tag == "" {
			_, _ = fmt.Fprintln(stderr, "release tag argument must not be empty; expected v0.Y.Z")
			return 1
		}
	default:
		if value := getenv("GORELEASER_CURRENT_TAG"); value != "" {
			tag, source = value, "GORELEASER_CURRENT_TAG"
		} else {
			tag, _ = describe()
			source = "current git tag"
			if tag == "" {
				return 0
			}
		}
	}
	if validReleaseTag.MatchString(tag) {
		return 0
	}
	_, _ = fmt.Fprintf(stderr, "invalid release tag from %s: %s; expected v0.Y.Z, for example v0.1.0\n", source, tag)
	return 1
}
