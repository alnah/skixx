//go:build !windows

package supervisor_test

import (
	"testing"

	"github.com/alnah/skixx/internal/browser"
	"github.com/alnah/skixx/internal/oci"
	"github.com/alnah/skixx/internal/supervisor"
)

type supervisorGuardRecorder struct {
	trackedPIDs   []int
	untrackedPIDs []int
	containers    map[string]string
}

func (guard *supervisorGuardRecorder) TrackProcess(pid int) {
	guard.trackedPIDs = append(guard.trackedPIDs, pid)
}

func (guard *supervisorGuardRecorder) UntrackProcess(pid int) {
	guard.untrackedPIDs = append(guard.untrackedPIDs, pid)
}

func (guard *supervisorGuardRecorder) TrackContainer(id, runtimePath string, backend oci.Backend) {
	if guard.containers == nil {
		guard.containers = make(map[string]string)
	}
	guard.containers[id] = runtimePath + ":" + string(backend)
}

func (guard *supervisorGuardRecorder) UntrackContainer(id string) {
	delete(guard.containers, id)
}

func TestServerPropagatesProcessGuardToBrowserServices(t *testing.T) {
	guard := &supervisorGuardRecorder{}
	cwd, dirs := browserTestStateDirs(t)
	launcher := &browserTestLauncher{result: browser.LaunchResult{DebugURL: "ws://owned", BrowserPID: 4242}}
	connector := newBrowserTestConnector(map[string]*browserTestConnection{
		"ws://owned": newBrowserTestConnection(),
	})
	var gotOptions browser.PersistentServiceOptions
	factory := func(options browser.PersistentServiceOptions) *browser.PersistentService {
		gotOptions = options
		options.Launcher = launcher
		options.Connector = connector
		return browser.NewPersistentService(options)
	}
	_, httpServer := newBrowserTestServer(t, supervisor.ServerOptions{
		ProcessGuard:             guard,
		PersistentServiceFactory: factory,
	})
	reply := callBrowserServer(t, httpServer, supervisor.MethodBrowserStart, map[string]any{
		"scope":  "local",
		"engine": "chrome",
	}, browserRequestMetadata(t, cwd, dirs.Local, dirs.Global))
	if reply.Error != nil {
		t.Fatalf("browser.start error = %#v, want nil", reply.Error)
	}
	if gotOptions.ProcessGuard != guard {
		t.Fatalf("service ProcessGuard = %#v, want server guard", gotOptions.ProcessGuard)
	}
}

func TestDaemonStartsWithProcessGuard(t *testing.T) {
	runtimeDir := newRuntimeDir(t)
	startDaemonWithOptions(t, runtimeDir, supervisor.RunOptions{ProcessGuard: true})
}
