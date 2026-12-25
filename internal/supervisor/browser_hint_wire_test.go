//go:build !windows

package supervisor_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/supervisor"
)

const structuredChromeHint = "if Chrome runs in a confined sandbox or container, set ROD_NO_SANDBOX=1; " +
	"inspect the daemon log for launch stderr"

type hintedBrowserFailure struct {
	cause error
	hint  string
}

func (err *hintedBrowserFailure) Error() string {
	return err.cause.Error()
}

func (err *hintedBrowserFailure) Unwrap() error {
	return err.cause
}

func (err *hintedBrowserFailure) Hint() string {
	return err.hint
}

func setCallErrorHint(callErr *supervisor.CallError, hint string) {
	field := reflect.ValueOf(callErr).Elem().FieldByName("Hint")
	if field.IsValid() && field.CanSet() {
		field.SetString(hint)
	}
}

func TestClientPreservesDaemonErrorHint(t *testing.T) {
	const message = "connect Chrome CDP: read cdp message: unexpected EOF"
	client, _ := newBrowserClient(t, func(browserClientCall) supervisor.Reply {
		callErr := &supervisor.CallError{
			Code:    supervisor.CodeBrowserEngineUnavailable,
			Message: message,
		}
		setCallErrorHint(callErr, structuredChromeHint)
		return supervisor.Reply{Error: callErr}
	})
	_, err := client.OpenPage(context.Background(), browser.OpenPageRequest{
		URL: "https://example.test/page",
	})
	if !errors.Is(err, browser.ErrEngineUnavailable) {
		t.Fatalf("OpenPage() error = %v, want ErrEngineUnavailable", err)
	}
	if strings.Contains(err.Error(), "ROD_NO_SANDBOX=1") {
		t.Fatalf("OpenPage() error = %q, want hint outside message", err)
	}
	var provider interface{ Hint() string }
	if !errors.As(err, &provider) {
		t.Fatalf("OpenPage() error %T does not carry a hint", err)
	}
	if provider.Hint() != structuredChromeHint {
		t.Fatalf("OpenPage() hint = %q, want %q", provider.Hint(), structuredChromeHint)
	}
}

func TestServerBrowserOpenIncludesStructuredHint(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	launcher := &browserTestLauncher{
		result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242},
	}
	connection := newBrowserTestConnection()
	connection.openErr = &hintedBrowserFailure{
		cause: fmt.Errorf(
			"%w: connect Chrome CDP: read cdp message: unexpected EOF",
			browser.ErrEngineUnavailable,
		),
		hint: structuredChromeHint,
	}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": connection})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	startReply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, map[string]any{
		"scope": "local",
	}, headers)
	if startReply.Error != nil {
		t.Fatalf("browser.start error = %#v, want nil", startReply.Error)
	}
	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserOpen, map[string]any{
		"url": "https://example.test/page",
	}, headers)
	if reply.Error == nil {
		t.Fatal("browser.open error = nil, want engine unavailable")
	}
	if reply.Error.Code != supervisor.CodeBrowserEngineUnavailable {
		t.Fatalf("browser.open error code = %q, want %q", reply.Error.Code, supervisor.CodeBrowserEngineUnavailable)
	}
	if strings.Contains(reply.Error.Message, "ROD_NO_SANDBOX=1") {
		t.Fatalf("browser.open error message = %q, want hint outside message", reply.Error.Message)
	}
	field := reflect.ValueOf(reply.Error).Elem().FieldByName("Hint")
	if !field.IsValid() {
		t.Fatal("CallError has no Hint field")
	}
	if field.String() != structuredChromeHint {
		t.Fatalf("browser.open error hint = %q, want %q", field.String(), structuredChromeHint)
	}
}
