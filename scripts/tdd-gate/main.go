// Command tdd-gate enforces the red, green, and refactor phases of one local
// TDD session. It records file hashes and command evidence under .tdd/ so a
// later session can review the cycle without trusting chat history.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	stateDir           = ".tdd"
	stateFileName      = "state.json"
	evidenceDir        = ".tdd/evidence"
	defaultCheckCmd    = "make check"
	defaultMaxAttempts = 3
)

const usageText = `usage: tdd-gate <start|red|green|refactor|review|status> [options]

Deterministic local TDD phase gate for one implementation session. State and
evidence live under .tdd/ and must not be committed.

start options:
  --feature ID
  --tests GLOB            repeatable; matches repository paths
  --test-cmd COMMAND
  --check-cmd COMMAND     default: make check
  --red-failure-regex RE  optional failure marker required for red
  --max-attempts N        default: 3
`

var ignoredDirs = map[string]struct{}{
	".git":         {},
	".tdd":         {},
	"node_modules": {},
	".venv":        {},
	"venv":         {},
	"dist":         {},
	"build":        {},
	"target":       {},
}

type gitRunner func(args ...string) (string, error)

type commandResult struct {
	command  string
	exitCode int
	stdout   string
	stderr   string
}

type commandRunner func(dir, command string) commandResult

type startOptions struct {
	feature         string
	tests           []string
	testCmd         string
	checkCmd        string
	redFailureRegex string
	maxAttempts     int
}

type state struct {
	Feature         string            `json:"feature"`
	Base            string            `json:"base"`
	Tests           []string          `json:"tests"`
	TestCmd         string            `json:"test_cmd"`
	CheckCmd        string            `json:"check_cmd"`
	RedFailureRegex string            `json:"red_failure_regex"`
	MaxAttempts     int               `json:"max_attempts"`
	Phase           string            `json:"phase"`
	Attempts        int               `json:"attempts"`
	TestHashes      map[string]string `json:"test_hashes"`
	RedTests        []string          `json:"red_tests,omitempty"`
	RedLog          string            `json:"red_log,omitempty"`
	GreenLog        string            `json:"green_log,omitempty"`
	GreenCheckLog   string            `json:"green_check_log,omitempty"`
	RefactorLog     string            `json:"refactor_log,omitempty"`
	Updated         string            `json:"updated,omitempty"`
}

type statusView struct {
	Feature      string   `json:"feature"`
	Phase        string   `json:"phase"`
	Base         string   `json:"base"`
	Attempts     int      `json:"attempts"`
	ChangedFiles []string `json:"changed_files"`
}

type gate struct {
	base   string
	git    gitRunner
	run    commandRunner
	now    func() time.Time
	stdout io.Writer
	stderr io.Writer
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, execGit, runShell, time.Now))
}

func execGit(args ...string) (string, error) {
	//nolint:gosec // Git executable is fixed; arguments come from repository state.
	cmd := exec.CommandContext(context.Background(), "git", args...)
	output, err := cmd.Output()
	return string(output), err
}

func runShell(dir, command string) commandResult {
	//nolint:gosec // Session commands are configured by the local developer.
	cmd := exec.CommandContext(context.Background(), "sh", "-c", command)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
			code = exitErr.ExitCode()
		} else {
			code = 1
			_, _ = fmt.Fprintln(&stderr, err)
		}
	}
	return commandResult{
		command:  command,
		exitCode: code,
		stdout:   stdout.String(),
		stderr:   stderr.String(),
	}
}

func run(
	args []string,
	stdout, stderr io.Writer,
	git gitRunner,
	runCommand commandRunner,
	now func() time.Time,
) int {
	commandName, opts, help, err := parseArgs(args)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	if help {
		_, _ = fmt.Fprint(stdout, usageText)
		return 0
	}
	base, err := resolveRoot(git)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}
	session := gate{
		base:   base,
		git:    git,
		run:    runCommand,
		now:    now,
		stdout: stdout,
		stderr: stderr,
	}
	switch commandName {
	case "start":
		return session.start(opts)
	case "red":
		return session.red()
	case "green":
		return session.green()
	case "refactor":
		return session.refactor()
	case "review":
		return session.review()
	case "status":
		return session.status()
	default:
		return session.fail("unknown command: "+commandName, 2)
	}
}

func parseArgs(args []string) (string, startOptions, bool, error) {
	if len(args) == 0 {
		return "", startOptions{}, false, errors.New("missing command; run with --help for usage")
	}
	switch args[0] {
	case "-h", "--help":
		return "", startOptions{}, true, nil
	case "start":
		opts, help, err := parseStart(args[1:])
		return "start", opts, help, err
	case "red", "green", "refactor", "review", "status":
		if len(args) > 1 {
			return "", startOptions{}, false, fmt.Errorf("%s takes no arguments", args[0])
		}
		return args[0], startOptions{}, false, nil
	default:
		return "", startOptions{}, false, fmt.Errorf("unknown command: %s", args[0])
	}
}

func parseStart(args []string) (startOptions, bool, error) {
	opts := startOptions{
		checkCmd:    defaultCheckCmd,
		maxAttempts: defaultMaxAttempts,
	}
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		if arg == "-h" || arg == "--help" {
			return opts, true, nil
		}
		if !strings.HasPrefix(arg, "--") {
			return opts, false, fmt.Errorf("unexpected argument: %s", arg)
		}
		name, value, hasValue := strings.Cut(arg, "=")
		if !hasValue {
			if len(args) == 0 {
				return opts, false, fmt.Errorf("%s requires a value", name)
			}
			value = args[0]
			args = args[1:]
		}
		if err := setStartOption(&opts, name, value); err != nil {
			return opts, false, err
		}
	}
	if opts.feature == "" {
		return opts, false, errors.New("--feature is required")
	}
	if len(opts.tests) == 0 {
		return opts, false, errors.New("--tests is required")
	}
	if opts.testCmd == "" {
		return opts, false, errors.New("--test-cmd is required")
	}
	if opts.checkCmd == "" {
		return opts, false, errors.New("--check-cmd must not be empty")
	}
	return opts, false, nil
}

func setStartOption(opts *startOptions, name, value string) error {
	switch name {
	case "--feature":
		opts.feature = value
	case "--tests":
		if value == "" {
			return errors.New("--tests must not be empty")
		}
		opts.tests = append(opts.tests, value)
	case "--test-cmd":
		opts.testCmd = value
	case "--check-cmd":
		opts.checkCmd = value
	case "--red-failure-regex":
		opts.redFailureRegex = value
	case "--max-attempts":
		attempts, err := strconv.Atoi(value)
		if err != nil || attempts <= 0 {
			return fmt.Errorf("invalid --max-attempts: %s", value)
		}
		opts.maxAttempts = attempts
	default:
		return fmt.Errorf("unknown option: %s", name)
	}
	return nil
}

func resolveRoot(git gitRunner) (string, error) {
	output, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		return "", errors.New("not a git repository")
	}
	root := strings.TrimSpace(output)
	if root == "" {
		return "", errors.New("not a git repository")
	}
	return root, nil
}

func (g *gate) fail(message string, code int) int {
	_, _ = fmt.Fprintln(g.stderr, message)
	return code
}

func (g *gate) statePath() string {
	return filepath.Join(g.base, stateDir, stateFileName)
}

func (g *gate) loadState() (*state, error) {
	data, err := os.ReadFile(g.statePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("no TDD session; run start first")
	}
	if err != nil {
		return nil, fmt.Errorf("read state: %w", err)
	}
	var current state
	if unmarshalErr := json.Unmarshal(data, &current); unmarshalErr != nil {
		return nil, fmt.Errorf("parse state: %w", unmarshalErr)
	}
	return &current, nil
}

func (g *gate) saveState(current *state) error {
	if err := os.MkdirAll(filepath.Join(g.base, stateDir), 0o700); err != nil {
		return fmt.Errorf("create state dir: %w", err)
	}
	current.Updated = g.now().UTC().Format(time.RFC3339)
	data, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	data = append(data, '\n')
	if writeErr := os.WriteFile(g.statePath(), data, 0o600); writeErr != nil {
		return fmt.Errorf("write state: %w", writeErr)
	}
	return nil
}

func (g *gate) start(opts startOptions) int {
	status, err := g.git("status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return g.fail("git status failed: "+err.Error(), 1)
	}
	if strings.TrimSpace(status) != "" {
		return g.fail("working tree not clean. Commit or stash changes before start.", 1)
	}
	head, err := g.git("rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(head) == "" {
		return g.fail("repository has no commit. Create an initial commit before start.", 1)
	}
	current := &state{
		Feature:         opts.feature,
		Base:            strings.TrimSpace(head),
		Tests:           opts.tests,
		TestCmd:         opts.testCmd,
		CheckCmd:        opts.checkCmd,
		RedFailureRegex: opts.redFailureRegex,
		MaxAttempts:     opts.maxAttempts,
		Phase:           "red",
		Attempts:        0,
		TestHashes:      map[string]string{},
	}
	if err := g.saveState(current); err != nil {
		return g.fail(err.Error(), 1)
	}
	_, _ = fmt.Fprintln(g.stdout, "TDD started in red phase.")
	_, _ = fmt.Fprintln(g.stdout, "Allowed changes in red: tests only.")
	return 0
}

func (g *gate) red() int {
	current, err := g.loadState()
	if err != nil {
		return g.fail(err.Error(), 2)
	}
	if current.Phase != "red" {
		return g.fail(fmt.Sprintf("phase is %s, expected red", current.Phase), 1)
	}
	changed, err := g.changedFiles(current.Base)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	testsChanged := make([]string, 0)
	prodChanged := make([]string, 0)
	for _, file := range changed {
		if isTest(file, current.Tests) {
			testsChanged = append(testsChanged, file)
		} else {
			prodChanged = append(prodChanged, file)
		}
	}
	if len(prodChanged) > 0 {
		return g.fail("production files changed during red: "+strings.Join(prodChanged, ", "), 1)
	}
	if len(testsChanged) == 0 {
		return g.fail("no test file changed during red", 1)
	}
	result := g.run(g.base, current.TestCmd)
	log, err := g.writeLog("red.log", result)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	if result.exitCode == 0 {
		return g.fail("test passed during red. A red test must fail before implementation.", 1)
	}
	if current.RedFailureRegex != "" {
		if failureErr := matchFailure(current.RedFailureRegex, result); failureErr != nil {
			return g.fail(failureErr.Error(), 1)
		}
	}
	hashes, err := g.testHashes(current.Tests)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	current.TestHashes = hashes
	current.RedTests = testsChanged
	current.RedLog = log
	current.Phase = "green"
	if err := g.saveState(current); err != nil {
		return g.fail(err.Error(), 1)
	}
	_, _ = fmt.Fprintln(g.stdout, "Red confirmed: test failed.")
	_, _ = fmt.Fprintln(g.stdout, "Evidence: "+log)
	_, _ = fmt.Fprintln(g.stdout, "Next: green phase, tests are read-only.")
	return 0
}

func matchFailure(pattern string, result commandResult) error {
	failurePattern, err := regexp.Compile(pattern)
	if err != nil {
		return fmt.Errorf("invalid red_failure_regex: %w", err)
	}
	output := result.stdout + "\n" + result.stderr
	if !failurePattern.MatchString(output) {
		return errors.New("red output does not match red_failure_regex")
	}
	return nil
}

func (g *gate) green() int {
	current, err := g.loadState()
	if err != nil {
		return g.fail(err.Error(), 2)
	}
	if current.Phase != "green" {
		return g.fail(fmt.Sprintf("phase is %s, expected green", current.Phase), 1)
	}
	hashes, err := g.testHashes(current.Tests)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	if !maps.Equal(hashes, current.TestHashes) {
		return g.fail("test files changed since red. Restore them or return to red.", 1)
	}
	changed, err := g.changedFiles(current.Base)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	prodChanged := make([]string, 0)
	for _, file := range changed {
		if !isTest(file, current.Tests) {
			prodChanged = append(prodChanged, file)
		}
	}
	if len(prodChanged) == 0 {
		return g.fail("no production file changed during green", 1)
	}
	result := g.run(g.base, current.TestCmd)
	log, err := g.writeLog("green.log", result)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	if result.exitCode != 0 {
		return g.greenFailed(current, log)
	}
	check := g.run(g.base, current.CheckCmd)
	checkLog, err := g.writeLog("green-check.log", check)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	if check.exitCode != 0 {
		return g.fail("project check failed during green. Evidence: "+checkLog, 1)
	}
	current.Phase = "refactor"
	current.GreenLog = log
	current.GreenCheckLog = checkLog
	if err := g.saveState(current); err != nil {
		return g.fail(err.Error(), 1)
	}
	_, _ = fmt.Fprintln(g.stdout, "Green confirmed: focused test and project check passed.")
	_, _ = fmt.Fprintln(g.stdout, "Next: refactor phase, tests remain read-only.")
	return 0
}

func (g *gate) greenFailed(current *state, log string) int {
	current.Attempts++
	if err := g.saveState(current); err != nil {
		return g.fail(err.Error(), 1)
	}
	left := current.MaxAttempts - current.Attempts
	if left <= 0 {
		return g.fail("green failed and repair budget is exhausted. Stop and escalate to a human.", 1)
	}
	return g.fail(fmt.Sprintf("green test failed. %d attempt(s) left. Evidence: %s", left, log), 1)
}

func (g *gate) refactor() int {
	current, err := g.loadState()
	if err != nil {
		return g.fail(err.Error(), 2)
	}
	if current.Phase != "refactor" {
		return g.fail(fmt.Sprintf("phase is %s, expected refactor", current.Phase), 1)
	}
	hashes, err := g.testHashes(current.Tests)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	if !maps.Equal(hashes, current.TestHashes) {
		return g.fail("test files changed during refactor. Restore them.", 1)
	}
	check := g.run(g.base, current.CheckCmd)
	log, err := g.writeLog("refactor-check.log", check)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	if check.exitCode != 0 {
		return g.fail("project check failed during refactor. Evidence: "+log, 1)
	}
	current.RefactorLog = log
	current.Phase = "review"
	if err := g.saveState(current); err != nil {
		return g.fail(err.Error(), 1)
	}
	_, _ = fmt.Fprintln(g.stdout, "Refactor check passed. Ready for fresh review.")
	_, _ = fmt.Fprintln(g.stdout, "No test file changed during the cycle.")
	return 0
}

func (g *gate) review() int {
	current, err := g.loadState()
	if err != nil {
		return g.fail(err.Error(), 2)
	}
	if mkdirErr := os.MkdirAll(filepath.Join(g.base, evidenceDir), 0o700); mkdirErr != nil {
		return g.fail("create evidence dir: "+mkdirErr.Error(), 1)
	}
	changed, err := g.changedFiles(current.Base)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	diff, err := g.git("diff", current.Base, "--")
	if err != nil {
		return g.fail("git diff failed: "+err.Error(), 1)
	}
	diffPath := filepath.Join(g.base, evidenceDir, "review.diff")
	if err := os.WriteFile(diffPath, []byte(diff), 0o600); err != nil {
		return g.fail("write review diff: "+err.Error(), 1)
	}
	lines := reviewLines(current, changed)
	mdPath := filepath.Join(g.base, evidenceDir, "review.md")
	if err := os.WriteFile(mdPath, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		return g.fail("write review handoff: "+err.Error(), 1)
	}
	_, _ = fmt.Fprintln(g.stdout, "Review handoff written:")
	_, _ = fmt.Fprintln(g.stdout, relPath(g.base, mdPath))
	_, _ = fmt.Fprintln(g.stdout, relPath(g.base, diffPath))
	return 0
}

func reviewLines(current *state, changed []string) []string {
	lines := []string{
		"# TDD review handoff: " + current.Feature,
		"",
		"- Phase: " + current.Phase,
		"- Base: `" + current.Base + "`",
		"- Test command: `" + current.TestCmd + "`",
		"- Check command: `" + current.CheckCmd + "`",
		"- Red evidence: `" + evidenceRef(current.RedLog) + "`",
		"- Green evidence: `" + evidenceRef(current.GreenLog) + "`",
		"- Refactor evidence: `" + evidenceRef(current.RefactorLog) + "`",
		"",
		"## Changed files",
		"",
	}
	for _, file := range changed {
		lines = append(lines, "- `"+file+"`")
	}
	lines = append(lines, "",
		"## Fresh review rule",
		"",
		"Give this file, the diff, the tests, the contracts, and the repository "+
			"rules to a fresh session. Do not give it the author's chat history. "+
			"The reviewer reports findings; a human decides and merges.",
	)
	return lines
}

func evidenceRef(value string) string {
	if value == "" {
		return "none"
	}
	return value
}

func (g *gate) status() int {
	current, err := g.loadState()
	if err != nil {
		return g.fail(err.Error(), 2)
	}
	changed, err := g.changedFiles(current.Base)
	if err != nil {
		return g.fail(err.Error(), 1)
	}
	view := statusView{
		Feature:      current.Feature,
		Phase:        current.Phase,
		Base:         current.Base,
		Attempts:     current.Attempts,
		ChangedFiles: changed,
	}
	encoder := json.NewEncoder(g.stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(view); err != nil {
		return g.fail(err.Error(), 1)
	}
	return 0
}

func (g *gate) changedFiles(baseRef string) ([]string, error) {
	diff, err := g.git("diff", "--name-only", "--diff-filter=ACMRD", baseRef, "--")
	if err != nil {
		return nil, fmt.Errorf("git diff: %w", err)
	}
	untracked, err := g.git("ls-files", "--others", "--exclude-standard")
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	set := make(map[string]struct{})
	for line := range strings.SplitSeq(diff, "\n") {
		addChangedPath(set, line)
	}
	for line := range strings.SplitSeq(untracked, "\n") {
		addChangedPath(set, line)
	}
	files := make([]string, 0, len(set))
	for file := range set {
		files = append(files, file)
	}
	sort.Strings(files)
	return files, nil
}

func addChangedPath(set map[string]struct{}, line string) {
	file := strings.TrimSpace(line)
	if file == "" || strings.HasPrefix(file, ".tdd/") {
		return
	}
	set[file] = struct{}{}
}

func isTest(file string, patterns []string) bool {
	normalized := filepath.ToSlash(file)
	for _, raw := range patterns {
		pattern := filepath.ToSlash(raw)
		matcher := patternRegexp(pattern)
		if matcher.MatchString(normalized) {
			return true
		}
		if !strings.Contains(pattern, "/") && matcher.MatchString(path.Base(normalized)) {
			return true
		}
	}
	return false
}

func patternRegexp(pattern string) *regexp.Regexp {
	var expression strings.Builder
	expression.WriteString("^")
	for index := 0; index < len(pattern); {
		switch pattern[index] {
		case '*':
			if index+1 < len(pattern) && pattern[index+1] == '*' {
				expression.WriteString(".*")
				index += 2
				if index < len(pattern) && pattern[index] == '/' {
					expression.WriteString("/?")
					index++
				}
				continue
			}
			expression.WriteString("[^/]*")
			index++
		case '?':
			expression.WriteString("[^/]")
			index++
		default:
			r, size := utf8.DecodeRuneInString(pattern[index:])
			expression.WriteString(regexp.QuoteMeta(string(r)))
			index += size
		}
	}
	expression.WriteString("$")
	return regexp.MustCompile(expression.String())
}

func (g *gate) testHashes(patterns []string) (map[string]string, error) {
	hashes := make(map[string]string)
	err := filepath.WalkDir(g.base, func(filePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if filePath != g.base && isIgnoredDir(entry.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		relative, relErr := filepath.Rel(g.base, filePath)
		if relErr != nil {
			return relErr
		}
		relative = filepath.ToSlash(relative)
		if !isTest(relative, patterns) {
			return nil
		}
		data, readErr := os.ReadFile(filePath) //nolint:gosec // Path comes from walking the repository root.
		if readErr != nil {
			return readErr
		}
		sum := sha256.Sum256(data)
		hashes[relative] = hex.EncodeToString(sum[:])
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("hash tests: %w", err)
	}
	return hashes, nil
}

func isIgnoredDir(name string) bool {
	_, ignored := ignoredDirs[name]
	return ignored
}

func (g *gate) writeLog(name string, result commandResult) (string, error) {
	dir := filepath.Join(g.base, evidenceDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create evidence dir: %w", err)
	}
	logPath := filepath.Join(dir, name)
	content := fmt.Sprintf(
		"command: %s\nexit: %d\n--- stdout ---\n%s\n--- stderr ---\n%s",
		result.command,
		result.exitCode,
		result.stdout,
		result.stderr,
	)
	if err := os.WriteFile(logPath, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("write evidence: %w", err)
	}
	if err := os.Chmod(logPath, 0o600); err != nil {
		return "", fmt.Errorf("protect evidence: %w", err)
	}
	return relPath(g.base, logPath), nil
}

func relPath(base, target string) string {
	relative, err := filepath.Rel(base, target)
	if err != nil {
		return target
	}
	return filepath.ToSlash(relative)
}
