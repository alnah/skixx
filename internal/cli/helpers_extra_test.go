//nolint:lll // Test fixtures and table assertions keep explicit one-line cases.
package cli

import (
	"errors"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/alnah/skixx/internal/content"
)

func TestVerboseErrorHelpersCoverEdgeBranches(t *testing.T) {
	if attrs := verboseErrorAttrs(nil); attrs != nil {
		t.Fatalf("verboseErrorAttrs(nil) = %#v, want nil", attrs)
	}
	if attrs := verboseErrorAttrs(errors.New("plain")); len(attrs) < 2 || attrs[0].Key != "cause" {
		t.Fatalf("verboseErrorAttrs(plain) = %#v, want cause and step", attrs)
	}
	if _, ok := verboseAttempt("0 attempts"); ok {
		t.Fatal("verboseAttempt(0 attempts) ok = true, want false")
	}
	if _, ok := verboseAttempt("many attempts"); ok {
		t.Fatal("verboseAttempt(no number) ok = true, want false")
	}
	if got := redactVerboseURL("http://%zz?token=x"); got != "http://%zz" {
		t.Fatalf("redactVerboseURL(malformed query) = %q, want before query", got)
	}
	if got := redactVerboseURL("http://%zz"); got != "http://%zz" {
		t.Fatalf("redactVerboseURL(malformed) = %q, want raw", got)
	}
	if got := redactVerboseURL("https://example.test/path?token=a&keep=b"); strings.Contains(got, "token") || !strings.Contains(got, "keep=b") {
		t.Fatalf("redactVerboseURL(sensitive) = %q, want redacted token and kept keep", got)
	}
	if got := commandProvider("skixx"); got != "" {
		t.Fatalf("commandProvider(short) = %q, want empty", got)
	}
	if got := commandProvider("skixx config"); got != "" {
		t.Fatalf("commandProvider(non-provider) = %q, want empty", got)
	}
	if got := commandProvider("skixx web fetch"); got != "web" {
		t.Fatalf("commandProvider(web) = %q, want web", got)
	}
}

func TestStdinHelpersCoverErrorBranches(t *testing.T) {
	if err := rejectStdinPlaceholder([]string{"-"}, "placeholder"); err == nil {
		t.Fatal("rejectStdinPlaceholder(-) error = nil, want error")
	}
	if err := rejectStdinPlaceholder([]string{"file"}, "placeholder"); err != nil {
		t.Fatalf("rejectStdinPlaceholder(file) error = %v, want nil", err)
	}
	if _, err := bufferStdin(errorReader{}, 10); err == nil {
		t.Fatal("bufferStdin(read error) error = nil, want error")
	}
	if err := copyStdinBounded(io.Discard, strings.NewReader(""), 10); err == nil {
		t.Fatal("copyStdinBounded(empty) error = nil, want error")
	}
	if err := copyStdinBounded(io.Discard, strings.NewReader("12345"), 4); err == nil {
		t.Fatal("copyStdinBounded(oversized) error = nil, want error")
	}
	if got := stdinReadLimit(math.MaxInt64); got != math.MaxInt64 {
		t.Fatalf("stdinReadLimit(max) = %d, want MaxInt64", got)
	}
	cmd := &cobraCommandStdin{reader: strings.NewReader("payload")}
	_ = cmd
	withLocalInputCmd := &cobra.Command{}
	withLocalInputCmd.SetIn(strings.NewReader("payload"))
	gotPath := ""
	err := withLocalInput(withLocalInputCmd, "-", 100, func(path string) error {
		gotPath = path
		return errors.New("run failed")
	})
	if err == nil || gotPath == "" {
		t.Fatalf("withLocalInput() = (%q, %v), want run error and resolved path", gotPath, err)
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("read failed") }

type cobraCommandStdin struct {
	reader io.Reader
}

func (cmd *cobraCommandStdin) InOrStdin() io.Reader { return cmd.reader }

func TestSchemaAndArtifactHelpersCoverFallbackBranches(t *testing.T) {
	if got := newSchemaInput(nil); string(got) != "{}" {
		t.Fatalf("newSchemaInput(nil) = %s, want {}", got)
	}
	if got := newGlobalSchemaFlags(&pflag.FlagSet{}); len(got) != 0 {
		t.Fatalf("newGlobalSchemaFlags(empty) = %#v, want empty", got)
	}
	if got := newGlobalSchemaFlags(nil); len(got) != 0 {
		t.Fatalf("newGlobalSchemaFlags(nil) = %#v, want empty", got)
	}

	dir := t.TempDir()
	if _, ok := describeArtifact(" ", ""); ok {
		t.Fatal("describeArtifact(blank) = true, want false")
	}
	if _, ok := describeArtifact(dir, ""); ok {
		t.Fatal("describeArtifact(directory) = true, want false")
	}
	if _, ok := describeArtifact(strings.Repeat("x", 10)+"\x00", ""); ok {
		t.Fatal("describeArtifact(invalid path) = true, want false")
	}
	empty := content.Pack{}
	if got := withArtifacts(empty, []artifactFile{{Path: "x"}}); len(got.Items) != 0 {
		t.Fatalf("withArtifacts(empty) = %#v, want unchanged", got)
	}
	if got := withArtifactPath(empty, "missing", ""); len(got.Items) != 0 {
		t.Fatalf("withArtifactPath(empty) = %#v, want unchanged", got)
	}
	if got := withArtifactPaths(empty, []string{"missing"}, ""); len(got.Items) != 0 {
		t.Fatalf("withArtifactPaths(empty) = %#v, want unchanged", got)
	}
	if got := artifactContentType("/tmp/file", "not a media type"); got != defaultArtifactContentType {
		t.Fatalf("artifactContentType(bad fallback) = %q, want default", got)
	}
	if got := artifactContentType("/tmp/file", "application/custom"); got != "application/custom" {
		t.Fatalf("artifactContentType(custom) = %q, want custom", got)
	}
}
