//go:build !windows

package supervisor_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/supervisor"
)

func TestServerHostIsolatesProfilesAndEngines(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	launcher := &browserTestLauncher{
		result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242},
	}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{
		"ws://owned": newBrowserTestConnection(),
	})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, func(int) error { return nil }),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	starts := []supervisor.BrowserStartParams{
		{Scope: "local", Profile: "m1", Engine: "moli"},
		{Scope: "local", Profile: "c1", Engine: "chrome"},
		{Scope: "local", Profile: "m2", Engine: "moli"},
	}
	for _, params := range starts {
		reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, params, headers)
		if reply.Error != nil {
			t.Fatalf("browser.start %s/%s error = %#v, want nil", params.Engine, params.Profile, reply.Error)
		}
	}
	if launcher.calls != len(starts) {
		t.Fatalf("launcher calls = %d, want %d; profiles must isolate separate instances", launcher.calls, len(starts))
	}
	wantProfiles := []struct {
		profile string
		engine  browser.Engine
	}{
		{profile: "m1", engine: browser.EngineMoli},
		{profile: "c1", engine: browser.EngineChrome},
		{profile: "m2", engine: browser.EngineMoli},
	}
	for _, want := range wantProfiles {
		profileDirs, err := browser.ProfileStateDirs(dirs, want.profile, want.engine)
		if err != nil {
			t.Fatalf("ProfileStateDirs(%s/%s) error = %v", want.profile, want.engine, err)
		}
		if _, statErr := os.Stat(filepath.Join(profileDirs.Local, "state.json")); statErr != nil {
			t.Fatalf("%s/%s profile state missing: %v", want.profile, want.engine, statErr)
		}
	}
	if _, statErr := os.Stat(filepath.Join(dirs.Local, "state.json")); !os.IsNotExist(statErr) {
		t.Fatalf("flat host state exists after profile starts: %v", statErr)
	}
}

func TestServerHostRetainsProfileOwnershipAfterStop(t *testing.T) {
	cwd, dirs := browserTestStateDirs(t)
	launcher := &browserTestLauncher{
		result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242},
	}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{
		"ws://owned": newBrowserTestConnection(),
	})
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		PersistentServiceFactory: newBrowserTestFactory(launcher, connector, func(int) error { return nil }),
	})
	headers := browserRequestMetadata(t, cwd, dirs.Local, dirs.Global)

	startReply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, supervisor.BrowserStartParams{
		Scope: "local", Profile: "retained", Engine: "moli",
	}, headers)
	if startReply.Error != nil {
		t.Fatalf("browser.start moli error = %#v, want nil", startReply.Error)
	}
	stopReply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStop, supervisor.BrowserStopParams{
		Scope: "local", Profile: "retained", Engine: "moli",
	}, headers)
	if stopReply.Error != nil {
		t.Fatalf("browser.stop moli error = %#v, want nil", stopReply.Error)
	}
	chromeReply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, supervisor.BrowserStartParams{
		Scope: "local", Profile: "retained", Engine: "chrome",
	}, headers)
	if chromeReply.Error == nil ||
		chromeReply.Error.Code != supervisor.CodeBrowserEngineProfileMismatch {
		t.Fatalf("browser.start chrome after stopped moli error = %#v, want %q",
			chromeReply.Error, supervisor.CodeBrowserEngineProfileMismatch)
	}
	if launcher.calls != 1 {
		t.Fatalf("launcher calls = %d, want 1 before refused launch", launcher.calls)
	}
}
