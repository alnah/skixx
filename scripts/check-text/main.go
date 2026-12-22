// Command check-text enforces Skixx's Markdown text contract: plain ASCII
// typography and no inflated prose patterns. It checks tracked and
// non-ignored files only so private local notes cannot break the gate.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var errTextFailure = errors.New("text checks failed")

type proseRule struct {
	name    string
	pattern *regexp.Regexp
}

// proseRules keeps only distinctive multiword patterns and explicit vocabulary,
// not broad words that are normal in technical documentation.
var proseRules = []proseRule{
	{
		name: "stretched-vocabulary",
		// Why: these stems cover overused prose vocabulary with inflections,
		// while rejecting common technical words such as key, rich, and robust.
		pattern: regexp.MustCompile(
			`(?i)\b(?:bolster(?:s|ed|ing)?|crucial|deep dive|` +
				`delv(?:e|es|ed|ing)|enduring|enhanc(?:e|es|ed|ing)|` +
				`foster(?:s|ed|ing)?|garner(?:s|ed|ing)?|intricate|` +
				`meticulous|pivotal|seamlessly|showcas(?:e|es|ed|ing)|` +
				`tapestry|testament|underscor(?:e|es|ed|ing)|vibrant)\b`,
		),
	},
	{
		name: "importance-puffery",
		// Why: inflated significance claims use fixed multiword shapes; exact phrases
		// keep normal "reflect" and "mark" uses safe.
		pattern: regexp.MustCompile(
			`(?i)\b(?:evolving landscape|indelible mark|deeply rooted|` +
				`key turning point|setting the stage for|` +
				`mark(?:s|ed|ing)? (?:a|the) (?:shift|turning point)|` +
				`reflect(?:s|ed|ing)? (?:a )?broader|` +
				`symboliz(?:e|es|ed|ing)|(?:stands?|serves?) as)\b`,
		),
	},
	{
		name: "superficial-analysis",
		// Why: manufactured insight uses rare multiword phrases; matching them
		// avoids banning standalone "highlight" or "align".
		pattern: regexp.MustCompile(
			`(?i)\b(?:aligns? with|` +
				`highlight(?:s|ed|ing)? (?:the )?importance|` +
				`resonat(?:e|es|ed|ing) with|valuable insights)\b`,
		),
	},
	{
		name: "promotional-language",
		// Why: press-release tone uses these phrases, while its modifiers are too
		// common individually in product docs to ban as bare words.
		pattern: regexp.MustCompile(
			`(?i)\b(?:boasts?|commitment to|diverse array|` +
				`exemplif(?:y|ies|ied|ying)|groundbreaking|in the heart of|` +
				`natural beauty|nestled|profound|renowned)\b`,
		),
	},
	{
		name: "rigid-conclusion",
		// Why: outline-like conclusions use a fixed closing formula; matching it
		// avoids penalizing factual uses of "challenges".
		pattern: regexp.MustCompile(
			`(?i)\b(?:challenges and (?:future prospects|legacy)|future outlook|` +
				`in conclusion|in summary|` +
				`despite (?:its|these|those)[^.\n]{0,80}\bchallenges)\b`,
		),
	},
	{
		name: "vague-attribution",
		// Why: vague authority is only matched with attribution verbs so docs can
		// still cite one named source normally.
		pattern: regexp.MustCompile(
			`(?i)\b(?:experts? (?:argue|say|note)|industry reports|` +
				`observers have cited|scholars? (?:argue|note)|` +
				`several sources (?:say|argue|claim|report)|` +
				`some critics argue)\b`,
		),
	},
	{
		name: "chat-artifact",
		// Why: pasted assistant prose is unambiguous; these phrases would be
		// noise in repository documentation and catch only clear chat leftovers.
		pattern: regexp.MustCompile(
			`(?i)\b(?:as (?:a|an) (?:ai )?language model|` +
				`as of my last knowledge update|based on available information|` +
				`certainly|here is a|in the available sources|` +
				`in the provided sources|i hope this helps|is there anything else|` +
				`let me know|not widely (?:available|documented|disclosed)|` +
				`while specific details are limited|would you like|` +
				`you(?:'|’)?re absolutely right)\b`,
		),
	},
	{
		name: "negative-parallelism",
		// Why: negative parallelism keeps a bounded shape; bare "not only" stays
		// banned for compatibility with the previous check.
		pattern: regexp.MustCompile(
			`(?i)\b(?:not (?:just|merely)\b[^.\n]{0,100}\bbut\b|not only\b)`,
		),
	},
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if !errors.Is(err, errTextFailure) {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	root := "."
	if len(args) > 0 {
		root = args[0]
	}
	files, err := markdownFiles(root)
	if err != nil {
		return err
	}
	failed, err := reportFindings(root, files, stderr)
	if err != nil {
		return err
	}
	if failed {
		return errTextFailure
	}
	_, err = fmt.Fprintln(stdout, "Text checks passed.")
	return err
}

// markdownFiles lists repository Markdown through Git first so ignored
// working notes stay out of the gate; outside Git it walks the tree.
func markdownFiles(root string) ([]string, error) {
	cmd := exec.CommandContext(
		context.Background(),
		"git", "ls-files", "--cached", "--others", "--exclude-standard", "--", "*.md",
	)
	cmd.Dir = root
	output, err := cmd.Output()
	if err == nil {
		files := make([]string, 0)
		for line := range strings.SplitSeq(string(output), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				files = append(files, line)
			}
		}
		sort.Strings(files)
		return files, nil
	}

	files := make([]string, 0)
	//nolint:gosec // Root is an explicit CLI argument or repository directory.
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() && entry.Name() == ".git" {
			return fs.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			return nil
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		files = append(files, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// reportFindings collects all findings before returning so one run shows every
// text issue instead of stopping at the first match.
func reportFindings(root string, files []string, stderr io.Writer) (bool, error) {
	type forbidden struct {
		label  string
		symbol string
	}
	forbiddenChars := []forbidden{
		{label: "curly apostrophe", symbol: "\u2019"},
		{label: "single-character ellipsis", symbol: "\u2026"},
		{label: "em dash", symbol: "\u2014"},
	}
	contents := make(map[string]string, len(files))
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(root, file)) //nolint:gosec // Files come from repository listing.
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("read %s: %w", file, err)
		}
		contents[file] = string(data)
	}

	failed := false
	for _, item := range forbiddenChars {
		matches := make([]string, 0)
		for _, file := range files {
			if strings.Contains(contents[file], item.symbol) {
				matches = append(matches, file)
			}
		}
		if len(matches) == 0 {
			continue
		}
		failed = true
		if _, err := fmt.Fprintf(stderr, "%s found in:\n%s\n", item.label, strings.Join(matches, "\n")); err != nil {
			return false, err
		}
	}

	matchesByRule := make(map[string][]string, len(proseRules))
	for _, file := range files {
		for _, finding := range findProsePatterns(contents[file], proseRules) {
			matchesByRule[finding.rule] = append(
				matchesByRule[finding.rule],
				fmt.Sprintf("%s:%d:%s", file, finding.line, finding.text),
			)
		}
	}
	for _, rule := range proseRules {
		matches := matchesByRule[rule.name]
		if len(matches) == 0 {
			continue
		}
		failed = true
		if _, err := fmt.Fprintf(
			stderr,
			"Prose pattern found (%s):\n%s\n",
			rule.name,
			strings.Join(matches, "\n"),
		); err != nil {
			return false, err
		}
	}
	return failed, nil
}

type proseFinding struct {
	line int
	rule string
	text string
}

// findProsePatterns skips fenced code blocks because examples and command
// output are not prose; it reports one rule per line to keep output focused.
func findProsePatterns(content string, rules []proseRule) []proseFinding {
	findings := make([]proseFinding, 0)
	inFence := false
	var fenceByte byte
	fenceLen := 0
	for index, line := range strings.Split(content, "\n") {
		if inFence {
			if fenceCloses(line, fenceByte, fenceLen) {
				inFence = false
			}
			continue
		}
		if marker, length := fenceMarker(line); marker != 0 {
			inFence = true
			fenceByte, fenceLen = marker, length
			continue
		}
		for _, rule := range rules {
			if !rule.pattern.MatchString(line) {
				continue
			}
			findings = append(findings, proseFinding{
				line: index + 1,
				rule: rule.name,
				text: line,
			})
			break
		}
	}
	return findings
}

// fenceMarker finds an opening Markdown code fence, including tilde fences.
func fenceMarker(line string) (byte, int) {
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, 0
	}
	marker := trimmed[0]
	count := 0
	for count < len(trimmed) && trimmed[count] == marker {
		count++
	}
	if count < 3 {
		return 0, 0
	}
	return marker, count
}

// fenceCloses requires a matching fence marker and optional trailing whitespace
// so code that starts with backticks does not end the block early.
func fenceCloses(line string, marker byte, openLen int) bool {
	trimmed := strings.TrimLeft(line, " \t")
	count := 0
	for count < len(trimmed) && trimmed[count] == marker {
		count++
	}
	return count >= openLen && strings.TrimSpace(trimmed[count:]) == ""
}
