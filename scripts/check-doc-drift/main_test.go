package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type driftCase struct {
	name       string
	codeRev    string
	docRev     string
	shallow    string
	docAncCode bool
	codeAncDoc bool
	wantStatus int
	want       string
}

func (tt driftCase) git(args ...string) (string, error) {
	switch args[0] {
	case "log":
		if args[len(args)-1] == "code.go" {
			if tt.codeRev == "" {
				return "", errors.New("no history")
			}
			return tt.codeRev, nil
		}
		if tt.docRev == "" {
			return "", errors.New("no history")
		}
		return tt.docRev, nil
	case "rev-parse":
		return tt.shallow, nil
	case "merge-base":
		if args[2] == tt.docRev && args[3] == tt.codeRev && tt.docAncCode {
			return "", nil
		}
		if args[2] == tt.codeRev && args[3] == tt.docRev && tt.codeAncDoc {
			return "", nil
		}
		return "", errors.New("not ancestor")
	default:
		return "", errors.New("unexpected git command")
	}
}

func TestCheckDocDriftStatuses(t *testing.T) {
	shallow := filepath.Join(t.TempDir(), "shallow")
	if err := os.WriteFile(shallow, []byte("rev-known\n"), 0o600); err != nil {
		t.Fatalf("write shallow: %v", err)
	}
	tests := []driftCase{
		{name: "no commits", want: "can't tell: no commit touches"},
		{
			name: "changed together", codeRev: "same", docRev: "same",
			want: "current: changed together",
		},
		{
			name: "stale", codeRev: "new", docRev: "old", docAncCode: true,
			wantStatus: 1, want: "stale: code changed after doc",
		},
		{
			name: "doc changed after code", codeRev: "old", docRev: "new", codeAncDoc: true,
			want: "current: doc changed after code",
		},
		{
			name: "unrelated", codeRev: "a", docRev: "b",
			want: "can't tell: unrelated history",
		},
		{
			name: "shallow", codeRev: "rev-known", docRev: "other", shallow: shallow,
			want: "can't tell: shallow history",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			status := run([]string{"code.go", "doc.md"}, &stdout, &stderr, tt.git)
			if status != tt.wantStatus {
				t.Fatalf("run() status = %d, want %d; stdout=%q", status, tt.wantStatus, stdout.String())
			}
			if !strings.Contains(stdout.String(), tt.want) {
				t.Fatalf("run() stdout = %q, want %q", stdout.String(), tt.want)
			}
		})
	}
}

func TestCheckDocDriftRejectsInvalidArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"only-one"}, {"a", "b", "c"}} {
		var stdout, stderr bytes.Buffer
		status := run(args, &stdout, &stderr, func(...string) (string, error) {
			t.Fatal("git must not run for invalid arguments")
			return "", nil
		})
		if status != 2 || !strings.Contains(stderr.String(), "usage:") {
			t.Fatalf("run(%v) = (%d, %q), want usage error", args, status, stderr.String())
		}
	}
}

func TestShallowContainsHandlesMissingPath(t *testing.T) {
	if shallowContains("", "a", "b") {
		t.Fatal("shallowContains(empty) = true, want false")
	}
	if shallowContains(filepath.Join(t.TempDir(), "missing"), "a", "b") {
		t.Fatal("shallowContains(missing) = true, want false")
	}
}

func TestExecGitAndShallowNoMatch(t *testing.T) {
	if _, err := execGit("--version"); err != nil {
		t.Fatalf("execGit(--version) error = %v", err)
	}
	path := filepath.Join(t.TempDir(), "shallow")
	if err := os.WriteFile(path, []byte("other\n"), 0o600); err != nil {
		t.Fatalf("write shallow: %v", err)
	}
	if shallowContains(path, "a", "b") {
		t.Fatal("shallowContains(other) = true, want false")
	}
}
