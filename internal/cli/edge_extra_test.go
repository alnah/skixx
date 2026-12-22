package cli

import (
	"errors"
	"os"
	"runtime"
	"testing"

	"github.com/spf13/cobra"
)

func TestMiscCLIHelperBranches(t *testing.T) {
	value := &helpFlagValue{}
	if err := value.Set("not-a-bool"); err == nil {
		t.Fatal("helpFlagValue.Set(invalid) error = nil, want error")
	}
	if got := chainMessage(renderedCommandError{cause: errors.New("x")}); got != "" {
		t.Fatalf("chainMessage(rendered) = %q, want empty", got)
	}
	if got, err := prepareArtifactDirectory(""); err != nil || got != "" {
		t.Fatalf("prepareArtifactDirectory(empty) = (%q, %v), want empty nil", got, err)
	}
	if runtime.GOOS != "windows" {
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o000); err != nil {
			t.Fatalf("chmod temp dir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // Restore temporary fixture permissions.
		if _, err := nextArtifactPath(dir, "report.pdf"); err == nil {
			t.Fatal("nextArtifactPath(unreadable dir) error = nil, want error")
		}
	}
	group := newCommandGroup("group", "short")
	group.SetOut(coverageErrWriter{})
	_ = group.RunE(group, nil)
	cmd := &cobra.Command{Use: "root"}
	markWithoutDependencies(cmd)
	cmd.Flags().String("output-file", "", "")
	if err := cmd.Flags().Set("output-file", "-"); err != nil {
		t.Fatalf("set output-file: %v", err)
	}
	if err := cmd.PersistentPreRunE(cmd, nil); err == nil {
		t.Fatal("markWithoutDependencies(invalid output) error = nil, want error")
	}
	schemaCmd := &cobra.Command{Use: "schema"}
	schemaCmd.SetOut(coverageErrWriter{})
	if err := writeSchemaSelection(schemaCmd, NewCatalog(), nil, false); err == nil {
		t.Fatal("writeSchemaSelection(bad writer) error = nil, want error")
	}
	if got := daemonEnvironment([]string{"NO_EQUALS", "PATH=/bin"}); len(got) != 1 || got[0] != "PATH=/bin" {
		t.Fatalf("daemonEnvironment() = %#v, want filtered PATH", got)
	}
}
