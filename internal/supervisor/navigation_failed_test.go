//go:build !windows

package supervisor_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/supervisor"
)

const navigationDumpMarker = "CDP_DUMP_MARKER"

// TestClientBrowserRestitutesNavigationFailure requires the client to keep a
// navigation_failed wire code distinct from the generic method and transport
// failures and to preserve the short daemon message.
func TestClientBrowserRestitutesNavigationFailure(t *testing.T) {
	const wireMessage = "navigate persistent page: net::ERR_TUNNEL_CONNECTION_FAILED"
	client, _ := newBrowserClient(t, func(browserClientCall) supervisor.Reply {
		return browserClientError("navigation_failed", wireMessage)
	})

	_, err := client.OpenPage(context.Background(), browser.OpenPageRequest{
		URL: "https://example.com:8443",
	})
	if err == nil {
		t.Fatal("OpenPage() error = nil, want navigation failure")
	}
	if errors.Is(err, supervisor.ErrDaemonMethod) {
		t.Fatalf("OpenPage() error = %v, must not be the generic daemon method failure", err)
	}
	if errors.Is(err, supervisor.ErrDaemonUnavailable) {
		t.Fatalf("OpenPage() error = %v, must not be a transport failure", err)
	}
	if !strings.Contains(err.Error(), wireMessage) {
		t.Fatalf("OpenPage() error = %v, want wire message %q preserved", err, wireMessage)
	}
}

// TestServerBrowserOpenReportsShortNavigationFailure requires the daemon to
// classify a Chromium navigation failure and to send a short message without
// the raw CDP dump.
func TestServerBrowserOpenReportsShortNavigationFailure(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connection := newBrowserTestConnection()
	connection.openErr = fmt.Errorf(
		"navigate persistent page: net::ERR_TUNNEL_CONNECTION_FAILED: %s%s",
		navigationDumpMarker,
		strings.Repeat("x", 4096),
	)
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": connection})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	startReply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, supervisor.BrowserStartParams{
		Scope: "local",
	}, headers)
	if startReply.Error != nil {
		t.Fatalf("browser.start error = %#v, want nil", startReply.Error)
	}
	decodeBrowserResult[supervisor.BrowserStatusResult](t, startReply)

	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserOpen, supervisor.BrowserOpenParams{
		URL: "https://example.com:8443",
	}, headers)
	if reply.Error == nil {
		t.Fatal("browser.open error = nil, want navigation failure")
	}
	if reply.Error.Code != "navigation_failed" {
		t.Fatalf("browser.open error code = %q, want navigation_failed", reply.Error.Code)
	}
	if !strings.Contains(reply.Error.Message, "net::ERR_TUNNEL_CONNECTION_FAILED") {
		t.Fatalf("browser.open error message = %q, want the Chromium code", reply.Error.Message)
	}
	if strings.Contains(reply.Error.Message, navigationDumpMarker) {
		t.Fatalf("browser.open error message = %q, must not carry the CDP dump", reply.Error.Message)
	}
	if len(reply.Error.Message) > 200 {
		t.Fatalf("browser.open error message length = %d, want a short message: %q",
			len(reply.Error.Message), reply.Error.Message)
	}
}

// TestServerBrowserOpenKeepsOtherFailuresGeneric requires non-navigation
// failures to keep the generic daemon method failure code and message.
func TestServerBrowserOpenKeepsOtherFailuresGeneric(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connection := newBrowserTestConnection()
	connection.openErr = errors.New("worker exploded")
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": connection})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, nil),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	startReply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, supervisor.BrowserStartParams{
		Scope: "local",
	}, headers)
	if startReply.Error != nil {
		t.Fatalf("browser.start error = %#v, want nil", startReply.Error)
	}
	decodeBrowserResult[supervisor.BrowserStatusResult](t, startReply)

	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserOpen, supervisor.BrowserOpenParams{
		URL: "https://example.test/page",
	}, headers)
	if reply.Error == nil {
		t.Fatal("browser.open error = nil, want method failure")
	}
	if reply.Error.Code != supervisor.CodeMethodFailed {
		t.Fatalf("browser.open error code = %q, want %q", reply.Error.Code, supervisor.CodeMethodFailed)
	}
	if !strings.Contains(reply.Error.Message, "worker exploded") {
		t.Fatalf("browser.open error message = %q, want the cause preserved", reply.Error.Message)
	}
}
