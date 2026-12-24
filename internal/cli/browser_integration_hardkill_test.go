//go:build browser

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func TestFetchBrowserSurvivesCLIHardKill(t *testing.T) {
	env := newBrowserIntegrationEnv(t)
	env.requireBrowser(t)
	server := newSlowPageServer(t)

	process := env.start(t, "web", "fetch", "--render", "--timeout", "30s", server.Server.URL+"/slow")
	t.Cleanup(server.close)

	runtimeState := env.waitRuntime(t)
	if runtimeState.PID == os.Getpid() {
		t.Fatal("daemon pid equals test pid, want detached child")
	}
	select {
	case <-process.done:
		t.Fatalf("fetch exited before pool Chrome started: %v\nstdout: %s\nstderr: %s", process.waitErr, process.Stdout, process.Stderr)
	default:
	}
	tree := env.waitPoolTree(t, runtimeState.PID)
	if !processAlive(tree.Chrome.PID) {
		t.Fatalf("pool Chrome is not alive: chrome=%d", tree.Chrome.PID)
	}

	process.kill(t)
	if err := process.wait(t, browserIntegrationStop); err == nil {
		t.Fatal("CLI exited cleanly after hard kill, want killed")
	}
	if !processAlive(runtimeState.PID) {
		t.Fatal("daemon died after CLI hard kill")
	}
	if !processAlive(tree.Chrome.PID) {
		t.Fatal("pool Chrome died after CLI hard kill")
	}

	stopDaemonAndWait(t, env, tree)
}

func TestDaemonHardKillPreservesStateForRecovery(t *testing.T) {
	env := newBrowserIntegrationEnv(t)
	env.requireBrowser(t)
	oldBrowser := startRealBrowser(t, env)

	hardKillDaemon(t, oldBrowser.Runtime.PID)
	waitProcessGone(t, oldBrowser.Tree.Chrome.PID)
	env.assertNoTestChrome(t)
	if _, err := os.Stat(env.localStatePath()); err != nil {
		t.Fatalf("state after daemon hard kill error = %v, want preserved", err)
	}

	status := env.run(t, "browser", "session", "status", "--scope", "local", "--pretty")
	requireCommandSuccess(t, "browser status after hard kill", status)
	statusDocument := decodeJSON[browserStatusEnvelope](t, status.Stdout)
	if statusDocument.Status.Status != "stale" {
		t.Fatalf("browser status after hard kill = %q, want stale", statusDocument.Status.Status)
	}

	restarted := startRealBrowser(t, env)
	if restarted.Status.Status.BrowserPID == oldBrowser.State.BrowserPID {
		t.Fatalf("restarted browser = %#v, want new running Chrome", restarted.Status.Status)
	}
	wantDataSuffix := filepath.Join(
		".skixx", "browser", "profiles", browser.ProfileHash("default"),
		string(browser.EngineChrome), "chrome-data",
	)
	if !strings.HasSuffix(restarted.State.DataDir, wantDataSuffix) {
		t.Fatalf("new data dir = %q, want suffix %q", restarted.State.DataDir, wantDataSuffix)
	}

	stopDaemonAndWait(t, env, restarted.Tree)
}

// TestDaemonHardKillKillsOwnedChromeAndStopClearsState opens eight logical
// sessions on one real browser, hard-kills the daemon, and requires the guard
// to kill the owned Chrome tree before the next stop clears stored state.
func TestDaemonHardKillKillsOwnedChromeAndStopClearsState(t *testing.T) {
	env := newBrowserIntegrationEnv(t)
	env.requireBrowser(t)
	browser := startRealBrowser(t, env)
	server := newIntegrationPageServer(t)
	t.Cleanup(server.Close)

	for index := range 8 {
		session := fmt.Sprintf("session-%d", index+1)
		opened := env.run(
			t,
			"browser", "page", "open",
			fmt.Sprintf("%s/page?session=%d", server.URL, index+1),
			"--session", session,
			"--pretty",
		)
		requireCommandSuccess(t, "browser open session "+session, opened)
	}

	hardKillDaemon(t, browser.Runtime.PID)
	waitProcessGone(t, browser.Tree.Chrome.PID)
	env.assertNoTestChrome(t)
	stopped := env.run(t, "browser", "session", "stop", "--scope", "local", "--yes", "--pretty")
	requireCommandSuccess(t, "browser stop after hard kill", stopped)
	env.waitStateGone(t)
}

func TestDaemonHardKillKillsPoolChrome(t *testing.T) {
	env := newBrowserIntegrationEnv(t)
	env.requireBrowser(t)
	server := newSlowPageServer(t)
	t.Cleanup(server.close)

	process := env.start(t, "web", "fetch", "--render", "--timeout", "30s", server.Server.URL+"/slow")
	runtimeState := env.waitRuntime(t)
	tree := env.waitPoolTree(t, runtimeState.PID)

	hardKillDaemon(t, runtimeState.PID)
	waitProcessGone(t, tree.Chrome.PID)
	env.assertNoTestChrome(t)
	_ = process.wait(t, browserIntegrationStop)
}
