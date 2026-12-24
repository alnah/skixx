//go:build !windows

package supervisor_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/supervisor"
)

func TestClientRejectsDaemonConfigMismatchAndHealthReportsBrowserMode(t *testing.T) {
	runtimeDir := newRuntimeDir(t)
	daemon, err := launchDaemonWithOptions(runtimeDir, testVersion, supervisor.RunOptions{
		BrowserMode: "interactive",
	})
	if err != nil {
		t.Fatalf("launchDaemonWithOptions() error = %v", err)
	}
	t.Cleanup(func() {
		if stopErr := daemon.stop(); stopErr != nil {
			t.Errorf("stop daemon: %v", stopErr)
		}
	})

	client := supervisor.NewClient(supervisor.ClientOptions{
		RuntimeDir:  runtimeDir,
		Version:     testVersion,
		BrowserMode: "interactive",
	})
	t.Cleanup(func() { _ = client.Close() })
	health, err := client.Health(context.Background())
	if err != nil {
		t.Fatalf("matching Health() error = %v", err)
	}
	modeField := reflect.ValueOf(health).FieldByName("BrowserMode")
	if !modeField.IsValid() {
		t.Fatal("Health has no BrowserMode field")
	}
	if modeField.String() != "interactive" {
		t.Fatalf("health.BrowserMode = %q, want interactive", modeField.String())
	}

	mismatch := supervisor.NewClient(supervisor.ClientOptions{
		RuntimeDir:  runtimeDir,
		Version:     testVersion,
		BrowserMode: "readonly",
	})
	t.Cleanup(func() { _ = mismatch.Close() })
	_, err = mismatch.Health(context.Background())
	if err == nil {
		t.Fatal("mismatched Health() error = nil, want daemon config mismatch")
	}
	if !strings.Contains(err.Error(), "daemon config mismatch") {
		t.Fatalf("mismatched Health() error = %q, want daemon config mismatch", err)
	}
}
