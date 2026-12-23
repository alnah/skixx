package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fixedNow() time.Time {
	return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
}

func runGate(
	t *testing.T,
	args []string,
	git gitRunner,
	runner *scriptedRunner,
) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr, git, runner.run, fixedNow)
	return code, stdout.String(), stderr.String()
}

func mustRunGate(
	t *testing.T,
	repo string,
	runner *scriptedRunner,
	args ...string,
) string {
	t.Helper()
	code, stdout, stderr := runGate(t, args, gitInDir(repo), runner)
	if code != 0 {
		t.Fatalf("run(%v) = (%d, %q)", args, code, stderr)
	}
	return stdout
}

func expectGateFailure(
	t *testing.T,
	args []string,
	git gitRunner,
	runner *scriptedRunner,
	wantCode int,
	wantText string,
) string {
	t.Helper()
	code, _, stderr := runGate(t, args, git, runner)
	if code != wantCode || !strings.Contains(stderr, wantText) {
		t.Fatalf("run(%v) = (%d, %q), want %d and %q",
			args, code, stderr, wantCode, wantText)
	}
	return stderr
}

func defaultStartArgs(extra ...string) []string {
	args := []string{
		"start",
		"--feature", "demo",
		"--tests", "**/*_test.go",
		"--test-cmd", "go test ./...",
		"--check-cmd", "make check",
	}
	return append(args, extra...)
}

func writeTestFile(t *testing.T, dir, name, content string) {
	t.Helper()
	filePath := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(filePath), 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", name, err)
	}
	if err := os.WriteFile(filePath, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	//nolint:gosec // Test runs git with controlled arguments in a temporary repository.
	cmd := exec.CommandContext(context.Background(), "git", args...)
	cmd.Dir = dir
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
}

func gitInDir(dir string) gitRunner {
	return func(args ...string) (string, error) {
		//nolint:gosec // Test runs git with controlled arguments in a temporary repository.
		cmd := exec.CommandContext(context.Background(), "git", args...)
		cmd.Dir = dir
		output, err := cmd.Output()
		return string(output), err
	}
}

func initGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.email", "tdd@example.com")
	runGit(t, dir, "config", "user.name", "TDD Test")
	writeTestFile(t, dir, ".gitignore", ".tdd/\n")
	writeTestFile(t, dir, "README.md", "base\n")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-q", "-m", "init")
	return dir
}

func startSession(t *testing.T, repo string, runner *scriptedRunner, extra ...string) {
	t.Helper()
	code, _, stderr := runGate(t, defaultStartArgs(extra...), gitInDir(repo), runner)
	if code != 0 {
		t.Fatalf("start code = %d, stderr = %q", code, stderr)
	}
}

type scriptedRunner struct {
	calls     []string
	responses map[string][]commandResult
}

func (r *scriptedRunner) run(_ string, command string) commandResult {
	r.calls = append(r.calls, command)
	queue := r.responses[command]
	if len(queue) == 0 {
		return commandResult{command: command}
	}
	result := queue[0]
	r.responses[command] = queue[1:]
	result.command = command
	return result
}

func readState(t *testing.T, repo string) state {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, ".tdd", "state.json")) //nolint:gosec // Test reads fixture path.
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	var current state
	if err := json.Unmarshal(data, &current); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	return current
}

func writeState(t *testing.T, repo string, current state) {
	t.Helper()
	data, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		t.Fatalf("encode state: %v", err)
	}
	data = append(data, '\n')
	writeTestFile(t, repo, ".tdd/state.json", string(data))
}

func mustContain(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func assertStartState(t *testing.T, repo string) {
	t.Helper()
	current := readState(t, repo)
	if current.Phase != "red" || current.Feature != "demo" {
		t.Fatalf("state after start = %#v", current)
	}
}

func assertReviewHandoff(t *testing.T, repo string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, ".tdd", "evidence", "review.md")) //nolint:gosec // Test fixture.
	if err != nil {
		t.Fatalf("read review.md: %v", err)
	}
	for _, want := range []string{
		"# TDD review handoff: demo",
		"- Phase: review",
		"- Red evidence: `.tdd/evidence/red.log`",
		"- Green evidence: `.tdd/evidence/green.log`",
		"- Refactor evidence: `.tdd/evidence/refactor-check.log`",
		"- `sample.go`",
		"- `sample_test.go`",
	} {
		mustContain(t, string(data), want)
	}
	diff, readErr := os.ReadFile(filepath.Join(repo, ".tdd", "evidence", "review.diff")) //nolint:gosec // Test fixture.
	if readErr != nil || !strings.Contains(string(diff), "sample.go") {
		t.Fatalf("review.diff = %q, err = %v", diff, readErr)
	}
}

func assertStatusOutput(t *testing.T, stdout string) {
	t.Helper()
	var view statusView
	if err := json.Unmarshal([]byte(stdout), &view); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if view.Feature != "demo" || len(view.ChangedFiles) != 2 {
		t.Fatalf("status view = %#v", view)
	}
}

func assertRedLog(t *testing.T, repo string) {
	t.Helper()
	logData, err := os.ReadFile(filepath.Join(repo, ".tdd", "evidence", "red.log")) //nolint:gosec // Test fixture.
	if err != nil || !strings.Contains(string(logData), "command: go test ./...") {
		t.Fatalf("red.log = %q, err = %v", logData, err)
	}
	info, statErr := os.Stat(filepath.Join(repo, ".tdd", "evidence", "red.log"))
	if statErr != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("red.log mode = %v, err = %v", info.Mode().Perm(), statErr)
	}
}

func TestTDDHappyPath(t *testing.T) {
	repo := initGitRepo(t)
	runner := &scriptedRunner{responses: map[string][]commandResult{
		"go test ./...": {
			{exitCode: 1, stdout: "--- FAIL: TestDemo\n"},
			{exitCode: 0},
		},
		"make check": {{exitCode: 0}, {exitCode: 0}},
	}}
	startSession(t, repo, runner)
	assertStartState(t, repo)
	writeTestFile(t, repo, "sample_test.go", "package demo\n")
	mustContain(t, mustRunGate(t, repo, runner, "red"), "Red confirmed")
	writeTestFile(t, repo, "sample.go", "package demo\n")
	mustContain(t, mustRunGate(t, repo, runner, "green"), "Green confirmed")
	mustContain(t, mustRunGate(t, repo, runner, "refactor"), "Refactor check passed")
	runGit(t, repo, "add", "sample_test.go", "sample.go")
	mustContain(t, mustRunGate(t, repo, runner, "review"), "Review handoff written")
	assertReviewHandoff(t, repo)
	stdout := mustRunGate(t, repo, runner, "status")
	mustContain(t, stdout, `"phase": "review"`)
	assertStatusOutput(t, stdout)
	assertRedLog(t, repo)
}

func TestParseStartOptions(t *testing.T) {
	opts, help, err := parseStart([]string{
		"--feature=orders",
		"--tests", "tests/**",
		"--tests=**/*_test.go",
		"--test-cmd", "go test ./...",
		"--check-cmd=make check",
		"--red-failure-regex", "FAIL",
		"--max-attempts", "5",
	})
	if err != nil || help || opts.feature != "orders" || len(opts.tests) != 2 ||
		opts.maxAttempts != 5 {
		t.Fatalf("parseStart() = (%#v, %v, %v)", opts, help, err)
	}
	opts, help, err = parseStart([]string{
		"--feature", "x", "--tests", "*_test.go", "--test-cmd", "go test",
	})
	if err != nil || help || opts.checkCmd != defaultCheckCmd ||
		opts.maxAttempts != defaultMaxAttempts {
		t.Fatalf("parseStart(defaults) = (%#v, %v, %v)", opts, help, err)
	}
	if _, help, err = parseStart([]string{"--help"}); err != nil || !help {
		t.Fatalf("parseStart(--help) = (%v, %v), want help", help, err)
	}
}

func TestParseStartErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"missing feature", []string{"--tests", "x", "--test-cmd", "x"}},
		{"missing tests", []string{"--feature", "x", "--test-cmd", "x"}},
		{"missing test-cmd", []string{"--feature", "x", "--tests", "x"}},
		{"empty check-cmd", []string{
			"--feature", "x", "--tests", "x", "--test-cmd", "x", "--check-cmd",
		}},
		{"empty test glob", []string{"--feature", "x", "--tests", "", "--test-cmd", "x"}},
		{"unknown option", []string{"--feature", "x", "--tests", "x", "--bad", "y"}},
		{"missing value", []string{"--feature"}},
		{"unexpected arg", []string{"--feature", "x", "--tests", "x", "extra"}},
		{"bad attempts", []string{
			"--feature", "x", "--tests", "x", "--max-attempts", "0",
		}},
		{"non-numeric attempts", []string{
			"--feature", "x", "--tests", "x", "--max-attempts", "many",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, _, parseErr := parseStart(tt.args); parseErr == nil {
				t.Fatalf("parseStart(%v) error = nil, want error", tt.args)
			}
		})
	}
}

func TestParseCommand(t *testing.T) {
	command, _, help, err := parseArgs([]string{"--help"})
	if err != nil || !help || command != "" {
		t.Fatalf("parseArgs(--help) = (%q, %v, %v)", command, help, err)
	}
	command, _, _, err = parseArgs([]string{"red"})
	if err != nil || command != "red" {
		t.Fatalf("parseArgs(red) = (%q, %v)", command, err)
	}
	for _, args := range [][]string{nil, {"bad"}, {"red", "extra"}} {
		if _, _, _, parseErr := parseArgs(args); parseErr == nil {
			t.Fatalf("parseArgs(%v) error = nil, want error", args)
		}
	}
}

func TestPatternMatching(t *testing.T) {
	tests := []struct {
		name    string
		file    string
		pattern string
		want    bool
	}{
		{"double star root", "sample_test.go", "**/*_test.go", true},
		{"double star nested", "internal/cli/sample_test.go", "**/*_test.go", true},
		{"single star segment", "a/b.go", "a/*.go", true},
		{"single star no slash", "a/b/c.go", "a/*.go", false},
		{"question mark rune", "café.go", "caf?.go", true},
		{"basename fallback", "internal/cli/x_test.go", "*_test.go", true},
		{"no match", "internal/cli/x.go", "**/*_test.go", false},
		{"prefix", "internal/x.go", "internal/**", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isTest(tt.file, []string{tt.pattern}); got != tt.want {
				t.Fatalf("isTest(%q, %q) = %v, want %v",
					tt.file, tt.pattern, got, tt.want)
			}
		})
	}
}

func TestStateRoundTrip(t *testing.T) {
	base := t.TempDir()
	session := &gate{base: base, now: fixedNow}
	current := &state{
		Feature:     "demo",
		Base:        "abc",
		Tests:       []string{"**/*_test.go"},
		TestCmd:     "go test ./...",
		CheckCmd:    "make check",
		MaxAttempts: 3,
		Phase:       "red",
		TestHashes:  map[string]string{},
	}
	if err := session.saveState(current); err != nil {
		t.Fatalf("saveState() error = %v", err)
	}
	loaded, err := session.loadState()
	if err != nil || loaded.Feature != "demo" || loaded.Updated != "2026-01-02T03:04:05Z" {
		t.Fatalf("loadState() = (%#v, %v)", loaded, err)
	}
}

func TestStateLoadErrors(t *testing.T) {
	base := t.TempDir()
	session := &gate{base: base}
	missing := &gate{base: t.TempDir()}
	if _, err := missing.loadState(); err == nil ||
		!strings.Contains(err.Error(), "no TDD session") {
		t.Fatalf("loadState(missing) error = %v", err)
	}
	writeTestFile(t, base, ".tdd/state.json", "{")
	if _, err := session.loadState(); err == nil ||
		!strings.Contains(err.Error(), "parse state") {
		t.Fatalf("loadState(invalid) error = %v", err)
	}
	if err := os.Remove(filepath.Join(base, ".tdd", "state.json")); err != nil {
		t.Fatalf("remove state: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(base, ".tdd", "state.json"), 0o700); err != nil {
		t.Fatalf("mkdir state.json: %v", err)
	}
	if _, err := session.loadState(); err == nil ||
		!strings.Contains(err.Error(), "read state") {
		t.Fatalf("loadState(directory) error = %v", err)
	}
}

func TestStateSaveErrors(t *testing.T) {
	blocked := &gate{base: filepath.Join(t.TempDir(), "file"), now: fixedNow}
	writeTestFile(t, filepath.Dir(blocked.base), "file", "x")
	if err := blocked.saveState(&state{}); err == nil ||
		!strings.Contains(err.Error(), "create state dir") {
		t.Fatalf("saveState(blocked) error = %v", err)
	}
	base := t.TempDir()
	writeTestFile(t, base, ".tdd/state.json/blocked", "x")
	session := &gate{base: base, now: fixedNow}
	if err := session.saveState(&state{}); err == nil ||
		!strings.Contains(err.Error(), "write state") {
		t.Fatalf("saveState(directory) error = %v", err)
	}
}

func TestWriteLog(t *testing.T) {
	base := t.TempDir()
	session := &gate{base: base}
	result := commandResult{
		command:  "go test ./...",
		exitCode: 2,
		stdout:   "out",
		stderr:   "err",
	}
	logPath, err := session.writeLog("red.log", result)
	if err != nil || logPath != ".tdd/evidence/red.log" {
		t.Fatalf("writeLog() = (%q, %v)", logPath, err)
	}
	data, readErr := os.ReadFile(filepath.Join(base, logPath)) //nolint:gosec // Test fixture.
	if readErr != nil || !strings.Contains(string(data), "exit: 2") {
		t.Fatalf("log = %q, err = %v", data, readErr)
	}
	if runtime.GOOS != "windows" {
		//nolint:gosec // Test widens mode to verify writeLog restores owner-only permissions.
		if chmodErr := os.Chmod(filepath.Join(base, logPath), 0o644); chmodErr != nil {
			t.Fatalf("chmod log: %v", chmodErr)
		}
	}
	if _, err := session.writeLog("red.log", result); err != nil {
		t.Fatalf("writeLog(rewrite) error = %v", err)
	}
	info, statErr := os.Stat(filepath.Join(base, logPath))
	if statErr != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("log mode = %v, err = %v", info.Mode().Perm(), statErr)
	}
}

func TestWriteLogErrors(t *testing.T) {
	result := commandResult{command: "go test ./..."}
	blocked := &gate{base: t.TempDir()}
	writeTestFile(t, blocked.base, ".tdd", "not a dir")
	if _, err := blocked.writeLog("red.log", result); err == nil ||
		!strings.Contains(err.Error(), "create evidence dir") {
		t.Fatalf("writeLog(blocked) error = %v", err)
	}
	base := t.TempDir()
	writeTestFile(t, base, ".tdd/evidence/red.log/blocked", "x")
	session := &gate{base: base}
	if _, err := session.writeLog("red.log", result); err == nil ||
		!strings.Contains(err.Error(), "write evidence") {
		t.Fatalf("writeLog(directory) error = %v", err)
	}
}

func TestEvidenceHelpers(t *testing.T) {
	if evidenceRef("") != "none" || evidenceRef("x") != "x" {
		t.Fatal("evidenceRef() returned unexpected value")
	}
	if got := relPath("/a", "/a/b"); got != "b" {
		t.Fatalf("relPath() = %q, want b", got)
	}
}

func fakeStartGit(root, status, head string, headErr error) gitRunner {
	return func(args ...string) (string, error) {
		switch args[0] {
		case "rev-parse":
			if args[1] == "--show-toplevel" {
				return root, nil
			}
			return head, headErr
		case "status":
			return status, nil
		default:
			return "", nil
		}
	}
}

func TestStartRootErrors(t *testing.T) {
	args := defaultStartArgs()
	root := t.TempDir()
	tests := []struct {
		name   string
		git    gitRunner
		want   int
		stderr string
	}{
		{
			name: "not repository",
			git: func(...string) (string, error) {
				return "", errors.New("no git")
			},
			want:   2,
			stderr: "not a git repository",
		},
		{
			name: "empty root",
			git: func(...string) (string, error) {
				return "", nil
			},
			want:   2,
			stderr: "not a git repository",
		},
		{
			name: "status error",
			git: func(gitArgs ...string) (string, error) {
				if gitArgs[0] == "rev-parse" && gitArgs[1] == "--show-toplevel" {
					return root, nil
				}
				return "", errors.New("boom")
			},
			want:   1,
			stderr: "git status failed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expectGateFailure(t, args, tt.git, &scriptedRunner{}, tt.want, tt.stderr)
		})
	}
}

func TestStartTreeErrors(t *testing.T) {
	args := defaultStartArgs()
	root := t.TempDir()
	blockedRoot := t.TempDir()
	writeTestFile(t, blockedRoot, ".tdd", "not a dir")
	tests := []struct {
		name   string
		git    gitRunner
		stderr string
	}{
		{
			name:   "dirty tree",
			git:    fakeStartGit(root, " M README.md\n", "", nil),
			stderr: "working tree not clean",
		},
		{
			name:   "no commit",
			git:    fakeStartGit(root, "", "", errors.New("no head")),
			stderr: "has no commit",
		},
		{
			name:   "empty head",
			git:    fakeStartGit(root, "", "\n", nil),
			stderr: "has no commit",
		},
		{
			name:   "save error",
			git:    fakeStartGit(blockedRoot, "", "abc\n", nil),
			stderr: "create state dir",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expectGateFailure(t, args, tt.git, &scriptedRunner{}, 1, tt.stderr)
		})
	}
}

func TestRunUsageAndHelpWithoutGit(t *testing.T) {
	failingGit := func(...string) (string, error) {
		t.Fatal("git must not run for usage or help")
		return "", nil
	}
	code, _, stderr := runGate(t, nil, failingGit, &scriptedRunner{})
	if code != 2 || !strings.Contains(stderr, "missing command") {
		t.Fatalf("run(empty) = (%d, %q)", code, stderr)
	}
	code, _, stderr = runGate(t, []string{"bad"}, failingGit, &scriptedRunner{})
	if code != 2 || !strings.Contains(stderr, "unknown command") {
		t.Fatalf("run(bad) = (%d, %q)", code, stderr)
	}
	code, _, stderr = runGate(t, []string{"red", "extra"}, failingGit, &scriptedRunner{})
	if code != 2 || !strings.Contains(stderr, "takes no arguments") {
		t.Fatalf("run(extra) = (%d, %q)", code, stderr)
	}
	code, stdout, stderr := runGate(t, []string{"--help"}, failingGit, &scriptedRunner{})
	if code != 0 || !strings.Contains(stdout, "usage: tdd-gate") {
		t.Fatalf("run(--help) = (%d, %q, %q)", code, stdout, stderr)
	}
	code, stdout, stderr = runGate(t, []string{"start", "--help"}, failingGit, &scriptedRunner{})
	if code != 0 || !strings.Contains(stdout, "usage: tdd-gate") {
		t.Fatalf("run(start --help) = (%d, %q, %q)", code, stdout, stderr)
	}
}

func TestMissingSessionCommands(t *testing.T) {
	repo := initGitRepo(t)
	for _, command := range []string{"red", "green", "refactor", "review", "status"} {
		t.Run(command, func(t *testing.T) {
			code, _, stderr := runGate(t, []string{command}, gitInDir(repo), &scriptedRunner{})
			if code != 2 || !strings.Contains(stderr, "no TDD session") {
				t.Fatalf("run(%s) = (%d, %q)", command, code, stderr)
			}
		})
	}
}

func TestRedFailures(t *testing.T) {
	t.Run("wrong phase", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{}
		startSession(t, repo, runner)
		current := readState(t, repo)
		current.Phase = "green"
		writeState(t, repo, current)
		code, _, stderr := runGate(t, []string{"red"}, gitInDir(repo), runner)
		if code != 1 || !strings.Contains(stderr, "expected red") {
			t.Fatalf("red = (%d, %q)", code, stderr)
		}
	})
	t.Run("production changed", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{}
		startSession(t, repo, runner)
		writeTestFile(t, repo, "prod.go", "package demo\n")
		code, _, stderr := runGate(t, []string{"red"}, gitInDir(repo), runner)
		if code != 1 || !strings.Contains(stderr, "production files changed") {
			t.Fatalf("red = (%d, %q)", code, stderr)
		}
	})
	t.Run("no test changed", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{}
		startSession(t, repo, runner)
		code, _, stderr := runGate(t, []string{"red"}, gitInDir(repo), runner)
		if code != 1 || !strings.Contains(stderr, "no test file changed") {
			t.Fatalf("red = (%d, %q)", code, stderr)
		}
	})
	t.Run("test passes", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{responses: map[string][]commandResult{
			"go test ./...": {{exitCode: 0}},
		}}
		startSession(t, repo, runner)
		writeTestFile(t, repo, "sample_test.go", "package demo\n")
		code, _, stderr := runGate(t, []string{"red"}, gitInDir(repo), runner)
		if code != 1 || !strings.Contains(stderr, "test passed during red") {
			t.Fatalf("red = (%d, %q)", code, stderr)
		}
	})
	t.Run("invalid regex", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{responses: map[string][]commandResult{
			"go test ./...": {{exitCode: 1, stdout: "FAIL"}},
		}}
		startSession(t, repo, runner, "--red-failure-regex", "[")
		writeTestFile(t, repo, "sample_test.go", "package demo\n")
		code, _, stderr := runGate(t, []string{"red"}, gitInDir(repo), runner)
		if code != 1 || !strings.Contains(stderr, "invalid red_failure_regex") {
			t.Fatalf("red = (%d, %q)", code, stderr)
		}
	})
	t.Run("regex mismatch", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{responses: map[string][]commandResult{
			"go test ./...": {{exitCode: 1, stdout: "boom"}},
		}}
		startSession(t, repo, runner, "--red-failure-regex", "--- FAIL:")
		writeTestFile(t, repo, "sample_test.go", "package demo\n")
		code, _, stderr := runGate(t, []string{"red"}, gitInDir(repo), runner)
		if code != 1 || !strings.Contains(stderr, "does not match") {
			t.Fatalf("red = (%d, %q)", code, stderr)
		}
	})
}

func TestGreenGuards(t *testing.T) {
	t.Run("wrong phase", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{}
		startSession(t, repo, runner)
		expectGateFailure(t, []string{"green"}, gitInDir(repo), runner, 1, "expected green")
	})
	t.Run("test changed", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{responses: map[string][]commandResult{
			"go test ./...": {{exitCode: 1}, {exitCode: 0}},
		}}
		startSession(t, repo, runner)
		writeTestFile(t, repo, "sample_test.go", "package demo\n")
		mustRunGate(t, repo, runner, "red")
		writeTestFile(t, repo, "sample_test.go", "package demo // changed\n")
		writeTestFile(t, repo, "sample.go", "package demo\n")
		expectGateFailure(t, []string{"green"}, gitInDir(repo), runner, 1,
			"test files changed since red")
	})
	t.Run("no production changed", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{responses: map[string][]commandResult{
			"go test ./...": {{exitCode: 1}, {exitCode: 0}},
		}}
		startSession(t, repo, runner)
		writeTestFile(t, repo, "sample_test.go", "package demo\n")
		mustRunGate(t, repo, runner, "red")
		expectGateFailure(t, []string{"green"}, gitInDir(repo), runner, 1,
			"no production file changed")
	})
}

func TestGreenAttemptsAndCheck(t *testing.T) {
	t.Run("attempts exhausted", func(t *testing.T) {
		repo := initGitRepo(t)
		failure := commandResult{exitCode: 1, stdout: "fail"}
		runner := &scriptedRunner{responses: map[string][]commandResult{
			"go test ./...": {failure, failure, failure},
		}}
		startSession(t, repo, runner, "--max-attempts", "2")
		writeTestFile(t, repo, "sample_test.go", "package demo\n")
		mustRunGate(t, repo, runner, "red")
		writeTestFile(t, repo, "sample.go", "package demo\n")
		expectGateFailure(t, []string{"green"}, gitInDir(repo), runner, 1,
			"1 attempt(s) left")
		expectGateFailure(t, []string{"green"}, gitInDir(repo), runner, 1,
			"budget is exhausted")
		if current := readState(t, repo); current.Attempts != 2 {
			t.Fatalf("attempts = %d, want 2", current.Attempts)
		}
	})
	t.Run("check fails", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{responses: map[string][]commandResult{
			"go test ./...": {{exitCode: 1}, {exitCode: 0}},
			"make check":    {{exitCode: 1}},
		}}
		startSession(t, repo, runner)
		writeTestFile(t, repo, "sample_test.go", "package demo\n")
		mustRunGate(t, repo, runner, "red")
		writeTestFile(t, repo, "sample.go", "package demo\n")
		expectGateFailure(t, []string{"green"}, gitInDir(repo), runner, 1,
			"project check failed during green")
	})
}

func reachRefactor(t *testing.T, repo string, runner *scriptedRunner) {
	t.Helper()
	startSession(t, repo, runner)
	writeTestFile(t, repo, "sample_test.go", "package demo\n")
	mustRunGate(t, repo, runner, "red")
	writeTestFile(t, repo, "sample.go", "package demo\n")
	mustRunGate(t, repo, runner, "green")
}

func TestRefactorFailures(t *testing.T) {
	t.Run("wrong phase", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{}
		startSession(t, repo, runner)
		expectGateFailure(t, []string{"refactor"}, gitInDir(repo), runner, 1,
			"expected refactor")
	})
	t.Run("test changed", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{responses: map[string][]commandResult{
			"go test ./...": {{exitCode: 1}, {exitCode: 0}},
			"make check":    {{exitCode: 0}},
		}}
		reachRefactor(t, repo, runner)
		writeTestFile(t, repo, "sample_test.go", "package demo // changed\n")
		expectGateFailure(t, []string{"refactor"}, gitInDir(repo), runner, 1,
			"test files changed during refactor")
	})
	t.Run("check fails", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{responses: map[string][]commandResult{
			"go test ./...": {{exitCode: 1}, {exitCode: 0}},
			"make check":    {{exitCode: 0}, {exitCode: 1}},
		}}
		reachRefactor(t, repo, runner)
		expectGateFailure(t, []string{"refactor"}, gitInDir(repo), runner, 1,
			"project check failed during refactor")
	})
}

func TestReviewWithoutEvidence(t *testing.T) {
	repo := initGitRepo(t)
	runner := &scriptedRunner{}
	startSession(t, repo, runner)
	mustRunGate(t, repo, runner, "review")
	data, err := os.ReadFile(filepath.Join(repo, ".tdd", "evidence", "review.md")) //nolint:gosec // Test fixture.
	if err != nil || !strings.Contains(string(data), "- Red evidence: `none`") {
		t.Fatalf("review.md = %q, err = %v", data, err)
	}
}

func TestReviewFailures(t *testing.T) {
	t.Run("evidence dir blocked", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{}
		startSession(t, repo, runner)
		writeTestFile(t, repo, ".tdd/evidence", "not a dir")
		expectGateFailure(t, []string{"review"}, gitInDir(repo), runner, 1,
			"create evidence dir")
	})
	t.Run("changed files error", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{}
		startSession(t, repo, runner)
		baseGit := gitInDir(repo)
		git := func(args ...string) (string, error) {
			if args[0] == "diff" {
				return "", errors.New("diff failed")
			}
			return baseGit(args...)
		}
		expectGateFailure(t, []string{"review"}, git, runner, 1, "git diff:")
	})
	t.Run("review diff error", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{}
		startSession(t, repo, runner)
		baseGit := gitInDir(repo)
		git := func(args ...string) (string, error) {
			if len(args) == 3 && args[0] == "diff" {
				return "", errors.New("diff failed")
			}
			return baseGit(args...)
		}
		expectGateFailure(t, []string{"review"}, git, runner, 1, "git diff failed")
	})
	t.Run("write diff blocked", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{}
		startSession(t, repo, runner)
		writeTestFile(t, repo, ".tdd/evidence/review.diff/blocked", "x")
		expectGateFailure(t, []string{"review"}, gitInDir(repo), runner, 1,
			"write review diff")
	})
	t.Run("write handoff blocked", func(t *testing.T) {
		repo := initGitRepo(t)
		runner := &scriptedRunner{}
		startSession(t, repo, runner)
		writeTestFile(t, repo, ".tdd/evidence/review.md/blocked", "x")
		expectGateFailure(t, []string{"review"}, gitInDir(repo), runner, 1,
			"write review handoff")
	})
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

func TestChangedFilesAndStatusErrors(t *testing.T) {
	session := &gate{
		base: t.TempDir(),
		git: func(args ...string) (string, error) {
			if args[0] == "diff" {
				return "\n.tdd/state.json\na.go\na.go\n", nil
			}
			return "b.go\n", nil
		},
	}
	files, err := session.changedFiles("base")
	if err != nil || strings.Join(files, ",") != "a.go,b.go" {
		t.Fatalf("changedFiles() = (%v, %v)", files, err)
	}
	session.git = func(...string) (string, error) {
		return "", errors.New("boom")
	}
	if _, err := session.changedFiles("base"); err == nil ||
		!strings.Contains(err.Error(), "git diff") {
		t.Fatalf("changedFiles(diff error) = %v", err)
	}
	session.git = func(args ...string) (string, error) {
		if args[0] == "diff" {
			return "", nil
		}
		return "", errors.New("boom")
	}
	if _, err := session.changedFiles("base"); err == nil ||
		!strings.Contains(err.Error(), "git ls-files") {
		t.Fatalf("changedFiles(untracked error) = %v", err)
	}

	stateSession := &gate{base: t.TempDir(), now: fixedNow}
	if err := stateSession.saveState(&state{
		Feature: "demo", Base: "abc", Tests: []string{"**/*_test.go"},
		TestCmd: "go test ./...", CheckCmd: "make check", Phase: "red",
		TestHashes: map[string]string{},
	}); err != nil {
		t.Fatalf("saveState: %v", err)
	}
	stateSession.git = func(...string) (string, error) {
		return "", nil
	}
	var stderr bytes.Buffer
	stateSession.stdout = failingWriter{}
	stateSession.stderr = &stderr
	if code := stateSession.status(); code != 1 ||
		!strings.Contains(stderr.String(), "write failed") {
		t.Fatalf("status(failing writer) = %d, %q", code, stderr.String())
	}
	stateSession.git = func(...string) (string, error) {
		return "", errors.New("git broken")
	}
	stderr.Reset()
	if code := stateSession.status(); code != 1 ||
		!strings.Contains(stderr.String(), "git diff") {
		t.Fatalf("status(git error) = %d, %q", code, stderr.String())
	}
}

func TestTestHashesErrorsAndIgnoredDirs(t *testing.T) {
	missing := &gate{base: filepath.Join(t.TempDir(), "missing")}
	if hashes, err := missing.testHashes([]string{"**/*_test.go"}); err == nil ||
		hashes != nil {
		t.Fatalf("testHashes(missing) = (%v, %v)", hashes, err)
	}
	base := t.TempDir()
	writeTestFile(t, base, "src/sample_test.go", "package demo\n")
	writeTestFile(t, base, "src/sample.go", "package demo\n")
	writeTestFile(t, base, "dist/ignored_test.go", "package demo\n")
	hashes, err := (&gate{base: base}).testHashes([]string{"**/*_test.go"})
	if err != nil || len(hashes) != 1 || hashes["src/sample_test.go"] == "" {
		t.Fatalf("testHashes() = (%v, %v)", hashes, err)
	}
}

func TestRunShellAndExecGit(t *testing.T) {
	result := runShell(t.TempDir(), "printf out; printf err >&2; exit 3")
	if result.exitCode != 3 || result.stdout != "out" || result.stderr != "err" {
		t.Fatalf("runShell() = %#v", result)
	}
	result = runShell(t.TempDir(), "true")
	if result.exitCode != 0 {
		t.Fatalf("runShell(true) exit = %d", result.exitCode)
	}
	result = runShell(filepath.Join(t.TempDir(), "missing"), "true")
	if result.exitCode != 1 || result.stderr == "" {
		t.Fatalf("runShell(missing dir) = %#v", result)
	}
	output, err := execGit("--version")
	if err != nil || !strings.Contains(output, "git version") {
		t.Fatalf("execGit(--version) = (%q, %v)", output, err)
	}
}
