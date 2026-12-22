package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestReleaseTagGuard(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		env      string
		describe string
		descErr  error
		wantCode int
		wantErr  string
	}{
		{name: "snapshot", wantCode: 0},
		{name: "argument", args: []string{"v0.1.0"}, wantCode: 0},
		{name: "env", env: "v0.12.3", wantCode: 0},
		{name: "git tag", describe: "v0.2.0", wantCode: 0},
		{name: "empty argument", args: []string{""}, wantCode: 1, wantErr: "must not be empty"},
		{name: "invalid argument", args: []string{"v1.0.0"}, wantCode: 1, wantErr: "invalid release tag from argument"},
		{name: "prerelease", args: []string{"v0.1.0-rc.1"}, wantCode: 1, wantErr: "invalid release tag"},
		{name: "missing v", args: []string{"0.1.0"}, wantCode: 1, wantErr: "invalid release tag"},
		{name: "invalid env", env: "v2.0.0", wantCode: 1, wantErr: "from GORELEASER_CURRENT_TAG"},
		{name: "too many arguments", args: []string{"v0.1.0", "v0.2.0"}, wantCode: 1, wantErr: "at most one"},
		{name: "describe error", descErr: errors.New("not a tag"), wantCode: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			describe := func() (string, error) { return tt.describe, tt.descErr }
			code := run(tt.args, func(string) string { return tt.env }, describe, &stderr)
			if code != tt.wantCode {
				t.Fatalf("run() code = %d, want %d; stderr=%q", code, tt.wantCode, stderr.String())
			}
			if tt.wantErr != "" && !strings.Contains(stderr.String(), tt.wantErr) {
				t.Fatalf("run() stderr = %q, want %q", stderr.String(), tt.wantErr)
			}
		})
	}
}

func TestDescribeGitTagIsCallable(t *testing.T) {
	t.Helper()
	_, _ = describeGitTag()
}
