//go:build !windows

package supervisor_test

import (
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/supervisor"
)

func TestServerBrowserServiceScopesConfiguredBinaryToDaemonEngine(t *testing.T) {
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{"ws://owned": newBrowserTestConnection()})
	var captured []browser.PersistentServiceOptions
	factory := func(options browser.PersistentServiceOptions) *browser.PersistentService {
		captured = append(captured, options)
		options.Launcher = launcher
		options.Connector = connector
		return browser.NewPersistentService(options)
	}
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		BrowserEngine:            "moli",
		BrowserBin:               "/opt/moli",
		PersistentServiceFactory: factory,
	})

	for _, test := range []struct {
		engine  string
		profile string
		wantBin string
	}{
		{engine: "moli", profile: "moli-profile", wantBin: "/opt/moli"},
		{engine: "chrome", profile: "chrome-profile", wantBin: ""},
	} {
		cwd, dirs := browserTestStateDirs(t)
		reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, map[string]any{
			"scope":   "local",
			"engine":  test.engine,
			"profile": test.profile,
		}, browserRequestMetadata(t, cwd, dirs.Local, dirs.Global))
		if reply.Error != nil {
			t.Fatalf("browser.start %s error = %#v, want nil", test.engine, reply.Error)
		}
	}
	if len(captured) != 2 {
		t.Fatalf("factory calls = %d, want 2", len(captured))
	}
	if captured[0].Engine != browser.EngineMoli || captured[0].BrowserBin != "/opt/moli" {
		t.Fatalf("Moli service options = %#v, want engine moli and /opt/moli", captured[0])
	}
	if captured[1].Engine != browser.EngineChrome || captured[1].BrowserBin != "" {
		t.Fatalf("Chrome service options = %#v, want engine chrome and empty binary", captured[1])
	}
}
