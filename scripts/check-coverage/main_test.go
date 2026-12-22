package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const passingProfile = "mode: set\n" +
	"example.test/a.go:1.1,1.2 9001 1\n" +
	"example.test/a.go:2.1,2.2 999 0\n"

func TestCheckProfilePassesAboveThreshold(t *testing.T) {
	path := writeProfile(t, passingProfile)
	var stdout bytes.Buffer
	if err := checkProfile(path, "90", &stdout); err != nil {
		t.Fatalf("checkProfile() error = %v, want nil", err)
	}
	if !strings.Contains(stdout.String(), "90.01%") {
		t.Fatalf("checkProfile() output = %q, want percentage", stdout.String())
	}
}

func TestCheckProfileRejectsFailures(t *testing.T) {
	exact := "mode: set\n" +
		"example.test/a.go:1.1,1.2 9000 1\n" +
		"example.test/a.go:2.1,2.2 1000 0\n"
	below := "mode: set\n" +
		"example.test/a.go:1.1,1.2 8999 1\n" +
		"example.test/a.go:2.1,2.2 1001 0\n"
	tests := []struct {
		name    string
		content string
		minimum string
		want    string
	}{
		{name: "exact threshold", content: exact, minimum: "90", want: "<= 90%"},
		{name: "below threshold", content: below, minimum: "90", want: "<= 90%"},
		{name: "empty profile", content: "mode: set\n", minimum: "90", want: "no statements"},
		{
			name:    "malformed profile",
			content: "mode: set\nbroken\n",
			minimum: "90",
			want:    "malformed profile",
		},
		{
			name:    "malformed count",
			content: "mode: set\nexample.test/a.go:1.1,1.2 x 1\n",
			minimum: "90",
			want:    "malformed profile",
		},
		{name: "invalid minimum", content: "mode: set\n", minimum: "bad", want: "invalid minimum"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeProfile(t, tt.content)
			err := checkProfile(path, tt.minimum, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("checkProfile() error = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestRunDefaultsAndMissingProfile(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })

	var stdout bytes.Buffer
	if err := run(nil, &stdout); err == nil || !strings.Contains(err.Error(), "missing profile") {
		t.Fatalf("run(default missing) error = %v, want missing profile", err)
	}
	profilePath := filepath.Join(dir, "coverage.out")
	if err := os.WriteFile(profilePath, []byte(passingProfile), 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	if err := run(nil, &stdout); err != nil {
		t.Fatalf("run(default profile) error = %v, want nil", err)
	}
	if err := run([]string{"coverage.out", "80"}, &stdout); err != nil {
		t.Fatalf("run(custom threshold) error = %v, want nil", err)
	}
}

func writeProfile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "coverage.out")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write profile: %v", err)
	}
	return path
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

func TestCheckProfileReadAndWriteErrors(t *testing.T) {
	err := checkProfile(t.TempDir(), "90", &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "read profile") {
		t.Fatalf("checkProfile(directory) error = %v, want read profile error", err)
	}
	path := writeProfile(t, passingProfile)
	err = checkProfile(path, "90", failingWriter{})
	if err == nil || !strings.Contains(err.Error(), "write failed") {
		t.Fatalf("checkProfile(failing writer) error = %v, want write failed", err)
	}
}
