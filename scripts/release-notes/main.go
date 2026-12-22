// Command release-notes extracts one Keep a Changelog section and pins
// relative links to the release tag. It stays asset-agnostic so any release
// tool can consume the generated notes file.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const usageText = `usage: release-notes [TAG] [--changelog PATH] [--base-path DIR] [--repo OWNER/REPO]

Extracts the section for TAG from CHANGELOG.md and rewrites relative Markdown
links to https://github.com/OWNER/REPO/blob|tree/TAG/PATH.

Defaults:
  TAG        argument, else GORELEASER_CURRENT_TAG, else exact tag on HEAD
  changelog  CHANGELOG.md at the repository root
  base-path  empty
  repo       parsed from the origin remote
`

var (
	schemePattern   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*:`)
	validReleaseTag = regexp.MustCompile(`^v0\.[0-9]+\.[0-9]+$`)
	sectionHeading  = regexp.MustCompile(`^## \[`)
	sectionDatePart = `([[:space:]]+-[[:space:]]+[0-9]{4}-[0-9]{2}-[0-9]{2})?[[:space:]]*$`
)

type gitRunner func(args ...string) (string, error)

type options struct {
	tag       string
	changelog string
	basePath  string
	repo      string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, execGit, os.Getenv))
}

func execGit(args ...string) (string, error) {
	//nolint:gosec // Git executable is fixed; arguments come from release metadata.
	output, err := exec.CommandContext(context.Background(), "git", args...).Output()
	return strings.TrimSpace(string(output)), err
}

func run(args []string, stdout, stderr io.Writer, git gitRunner, getenv func(string) string) int {
	opts, help, err := parseArgs(args)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if help {
		_, _ = fmt.Fprint(stderr, usageText)
		return 0
	}

	tag, err := resolveTag(opts.tag, git, getenv)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	changelog := resolveChangelog(opts.changelog, git)
	repo, err := resolveRepo(opts.repo, git)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}

	basePath := strings.TrimPrefix(opts.basePath, "./")
	basePath = strings.TrimSuffix(basePath, "/")
	version := strings.TrimPrefix(tag, "v")

	data, err := os.ReadFile(changelog) //nolint:gosec // Changelog path is an explicit CLI input.
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "changelog not found: %s\n", changelog)
		return 1
	}
	notes, found := extractSection(string(data), version)
	if !found || strings.TrimSpace(notes) == "" {
		_, _ = fmt.Fprintf(stderr, "no changelog section found for %s\n", tag)
		return 1
	}
	if _, err := fmt.Fprintln(stdout, rewriteLinks(notes, tag, repo, basePath)); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// resolveTag follows release precedence: argument, GoReleaser env, exact Git
// tag. Invalid tags fail before changelog output is produced.
func resolveTag(explicit string, git gitRunner, getenv func(string) string) (string, error) {
	tag := explicit
	if tag == "" {
		if value := getenv("GORELEASER_CURRENT_TAG"); value != "" {
			tag = value
		} else {
			tag, _ = git("describe", "--tags", "--exact-match", "HEAD")
		}
		if tag == "" {
			return "", errors.New("no release tag given and HEAD is not tagged; expected v0.Y.Z")
		}
	}
	if !validReleaseTag.MatchString(tag) {
		return "", fmt.Errorf(
			"invalid release tag from argument: %s; expected v0.Y.Z, for example v0.1.0",
			tag,
		)
	}
	return tag, nil
}

// resolveChangelog keeps the default tied to the repository root so release
// jobs can run from any checkout directory.
func resolveChangelog(explicit string, git gitRunner) string {
	if explicit != "" {
		return explicit
	}
	root, _ := git("rev-parse", "--show-toplevel")
	if root == "" {
		root, _ = os.Getwd()
	}
	return filepath.Join(root, "CHANGELOG.md")
}

// resolveRepo derives OWNER/REPO from origin when omitted and rejects hosts
// that cannot form a GitHub release link.
func resolveRepo(explicit string, git gitRunner) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	origin, _ := git("remote", "get-url", "origin")
	switch {
	case strings.HasPrefix(origin, "https://github.com/"):
		return strings.TrimSuffix(strings.TrimPrefix(origin, "https://github.com/"), ".git"), nil
	case strings.HasPrefix(origin, "git@github.com:"):
		return strings.TrimSuffix(strings.TrimPrefix(origin, "git@github.com:"), ".git"), nil
	default:
		return "", errors.New("cannot detect a GitHub repository from origin; pass --repo OWNER/REPO")
	}
}

func parseArgs(args []string) (options, bool, error) {
	var opts options
	for len(args) > 0 {
		switch args[0] {
		case "--changelog", "--base-path", "--repo":
			if len(args) < 2 {
				return opts, false, fmt.Errorf("%s requires a value", args[0])
			}
			value := args[1]
			switch args[0] {
			case "--changelog":
				opts.changelog = value
			case "--base-path":
				opts.basePath = value
			case "--repo":
				opts.repo = value
			}
			args = args[2:]
		case "-h", "--help":
			return opts, true, nil
		default:
			if strings.HasPrefix(args[0], "-") {
				return opts, false, fmt.Errorf("unknown option: %s", args[0])
			}
			if opts.tag != "" {
				return opts, false, fmt.Errorf("unexpected argument: %s", args[0])
			}
			opts.tag = args[0]
			args = args[1:]
		}
	}
	return opts, false, nil
}

// extractSection stops at the next release heading so notes never leak older
// changelog entries into a new tag.
func extractSection(content, version string) (string, bool) {
	heading := regexp.MustCompile(`^## \[` + regexp.QuoteMeta(version) + `\]` + sectionDatePart)
	notes := make([]string, 0)
	found := false
	scanner := bufio.NewScanner(strings.NewReader(content))
	for scanner.Scan() {
		line := scanner.Text()
		if !found {
			if heading.MatchString(line) {
				found = true
			}
			continue
		}
		if sectionHeading.MatchString(line) {
			break
		}
		notes = append(notes, line)
	}
	return strings.Join(notes, "\n"), found
}

func rewriteLinks(notes, tag, repo, basePath string) string {
	lines := strings.Split(notes, "\n")
	for index, line := range lines {
		lines[index] = rewriteLine(line, tag, repo, basePath)
	}
	return strings.Join(lines, "\n")
}

func rewriteLine(line, tag, repo, basePath string) string {
	var out strings.Builder
	for {
		start := strings.Index(line, "](")
		if start < 0 {
			out.WriteString(line)
			return out.String()
		}
		out.WriteString(line[:start+2])
		rest := line[start+2:]
		end := strings.IndexByte(rest, ')')
		if end < 0 {
			out.WriteString(rest)
			return out.String()
		}
		out.WriteString(rewriteTarget(rest[:end], tag, repo, basePath))
		line = rest[end:]
	}
}

// rewriteTarget rewrites only relative links; external URLs, anchors, and
// protocol-relative links already work outside the release page.
func rewriteTarget(target, tag, repo, basePath string) string {
	if schemePattern.MatchString(target) || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "//") {
		return target
	}
	fragment := ""
	path := target
	if hash := strings.IndexByte(path, '#'); hash >= 0 {
		fragment = path[hash:]
		path = path[:hash]
	}
	route := "blob"
	if strings.HasSuffix(path, "/") {
		route = "tree"
	}
	if strings.HasPrefix(path, "/") {
		path = strings.TrimLeft(path, "/")
	} else if basePath != "" {
		path = basePath + "/" + path
	}
	return "https://github.com/" + repo + "/" + route + "/" + tag + "/" + path + fragment
}
