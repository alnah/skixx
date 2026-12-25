//go:build !windows

package supervisor_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/supervisor"
)

func setCallErrorStringField(t *testing.T, callErr *supervisor.CallError, name string, value string) {
	t.Helper()
	field := reflect.ValueOf(callErr).Elem().FieldByName(name)
	if !field.IsValid() || !field.CanSet() {
		t.Fatalf("CallError has no settable %s field", name)
	}
	field.SetString(value)
}

func TestClientPreservesCapabilityDetailsFromDaemonError(t *testing.T) {
	client, _ := newBrowserClient(t, func(browserClientCall) supervisor.Reply {
		callErr := &supervisor.CallError{
			Code:    supervisor.CodeBrowserCapabilityUnsupported,
			Message: "engine obscura does not support capability persistent_sessions",
		}
		setCallErrorStringField(t, callErr, "Engine", "obscura")
		setCallErrorStringField(t, callErr, "Capability", "persistent_sessions")
		return supervisor.Reply{Error: callErr}
	})
	_, err := client.Start(context.Background(), browser.StartRequest{Scope: "local"})
	if !errors.Is(err, browser.ErrCapabilityUnsupported) {
		t.Fatalf("Start() error = %v, want ErrCapabilityUnsupported", err)
	}
	capabilityErr, ok := errors.AsType[*browser.CapabilityUnsupportedError](err)
	if !ok {
		t.Fatalf("Start() error type = %T, want *browser.CapabilityUnsupportedError", err)
	}
	if capabilityErr.Engine != browser.EngineObscura ||
		capabilityErr.Capability != browser.CapabilityPersistentSessions {
		t.Fatalf("capability error = %#v, want obscura persistent_sessions", capabilityErr)
	}
}
