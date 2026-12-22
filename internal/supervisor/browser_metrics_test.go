//go:build !windows

package supervisor_test

import (
	"context"
	"testing"

	"github.com/alnah/skixx/internal/supervisor"
)

// TestServerMaintenanceReapMetricCountsSuccessfulNonDryCommands pins the
// daemon reaps counter contract for manual maintenance commands.
func TestServerMaintenanceReapMetricCountsSuccessfulNonDryCommands(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	server, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(
			&browserTestLauncher{},
			newBrowserTestConnector(nil),
			nil,
		),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	assertReaps := func(want uint64) {
		t.Helper()
		health := decodeBrowserResult[supervisor.Health](t, callBrowserServer(
			t, httpServer, supervisor.MethodHealth, nil, nil,
		))
		if health.Metrics.Reaps != want {
			t.Fatalf("health.Metrics.Reaps = %d, want %d", health.Metrics.Reaps, want)
		}
	}
	callSucceeded := func(method string, params any) {
		t.Helper()
		reply := callBrowserServer(t, httpServer, method, params, headers)
		if reply.Error != nil {
			t.Fatalf("%s error = %#v, want nil", method, reply.Error)
		}
	}

	assertReaps(0)

	callSucceeded(supervisor.MethodBrowserPrune, supervisor.BrowserMaintenanceParams{DryRun: true})
	assertReaps(0)

	callSucceeded(supervisor.MethodBrowserPrune, supervisor.BrowserMaintenanceParams{})
	assertReaps(1)

	callSucceeded(supervisor.MethodBrowserReap, supervisor.BrowserMaintenanceParams{All: true, DryRun: true})
	assertReaps(1)

	callSucceeded(supervisor.MethodBrowserReap, supervisor.BrowserMaintenanceParams{All: true})
	assertReaps(2)

	failed := callBrowserServer(t, httpServer, supervisor.MethodBrowserPrune, map[string]any{
		"dry_run": "invalid",
	}, headers)
	if failed.Error == nil {
		t.Fatal("browser.prune invalid params error = nil, want error")
	}
	assertReaps(2)

	if _, err := server.Reap(context.Background()); err != nil {
		t.Fatalf("Server.Reap() error = %v, want nil", err)
	}
	assertReaps(2)
}
