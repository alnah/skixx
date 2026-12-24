package browser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPersistentServiceStatusAutoScopeSelectsTheRunningScope(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cases := []struct {
		name        string
		localKind   string
		globalKind  string
		profile     string
		wantScope   string
		wantStatus  string
		wantProfile string
	}{
		{
			name:        "stale local does not mask running global",
			localKind:   "stale",
			globalKind:  "running",
			profile:     " research ",
			wantScope:   "global",
			wantStatus:  "running",
			wantProfile: "research",
		},
		{
			name:        "missing local falls back to local when global is stale",
			localKind:   "missing",
			globalKind:  "stale",
			profile:     "",
			wantScope:   "local",
			wantStatus:  "missing",
			wantProfile: "default",
		},
		{
			name:        "missing local and missing global resolve to local",
			localKind:   "missing",
			globalKind:  "missing",
			profile:     "research",
			wantScope:   "local",
			wantStatus:  "missing",
			wantProfile: "research",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stateDirs := newTestStateDirs(t)
			connector := newFakePersistentConnector(map[string]*fakePersistentBrowser{
				"ws://local-browser":  newFakePersistentBrowser(),
				"ws://global-browser": newFakePersistentBrowser(),
			})
			writeStatusScopeState(t, stateDirs.Local, tc.localKind, "ws://local-browser", 1111,
				filepath.Join(stateDirs.Local, persistentChromeDirName), "local-profile")
			writeStatusScopeState(t, stateDirs.Global, tc.globalKind, "ws://global-browser", 2222,
				filepath.Join(stateDirs.Global, persistentChromeDirName), "global-profile")
			if tc.localKind == "stale" {
				connector.failures["ws://local-browser"] = errors.New("connection refused")
			}
			if tc.globalKind == "stale" {
				connector.failures["ws://global-browser"] = errors.New("connection refused")
			}

			service := NewPersistentService(PersistentServiceOptions{
				Engine:    EngineChrome,
				StateDirs: stateDirs,
				Connector: connector,
				Clock:     fixedPersistentClock,
			})
			status, err := service.Status(ctx, StatusRequest{Scope: "auto", Profile: tc.profile})
			if err != nil {
				t.Fatalf("Status(auto) error = %v, want nil", err)
			}

			want := BrowserStatus{
				Status:  tc.wantStatus,
				Engine:  EngineChrome,
				Scope:   tc.wantScope,
				Profile: tc.wantProfile,
			}
			if tc.wantStatus == "running" {
				want.DebugURL = "ws://" + tc.wantScope + "-browser"
				want.BrowserPID = map[string]int{"local": 1111, "global": 2222}[tc.wantScope]
				want.Owned = true
				want.DataDir = filepath.Join(statusScopeRoot(stateDirs, tc.wantScope), persistentChromeDirName)
			}
			assertBrowserStatus(t, status, want)
			if status.Profile != want.Profile {
				t.Fatalf("Status(auto).Profile = %q, want %q", status.Profile, want.Profile)
			}
		})
	}
}

func TestPersistentServiceStatusAutoScopeReportsRunningGlobalDespiteCorruptLocal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	stateDirs := newTestStateDirs(t)
	writeStatusScopeState(t, stateDirs.Local, "corrupt", "", 0, "", "")
	writeStatusScopeState(t, stateDirs.Global, "running", "ws://global-browser", 2222,
		filepath.Join(stateDirs.Global, persistentChromeDirName), "global-profile")

	service := NewPersistentService(PersistentServiceOptions{
		Engine:    EngineChrome,
		StateDirs: stateDirs,
		Connector: newFakePersistentConnector(map[string]*fakePersistentBrowser{
			"ws://global-browser": newFakePersistentBrowser(),
		}),
		Clock: fixedPersistentClock,
	})
	status, err := service.Status(ctx, StatusRequest{Scope: "auto", Profile: "research"})
	if err != nil {
		t.Fatalf("Status(auto with running global) error = %v, want nil", err)
	}
	assertBrowserStatus(t, status, BrowserStatus{
		Status:     "running",
		Engine:     EngineChrome,
		Scope:      "global",
		Profile:    "research",
		DebugURL:   "ws://global-browser",
		BrowserPID: 2222,
		Owned:      true,
		DataDir:    filepath.Join(stateDirs.Global, persistentChromeDirName),
	})
	if status.Profile != "research" {
		t.Fatalf("Status(auto).Profile = %q, want %q", status.Profile, "research")
	}
}

func writeStatusScopeState(
	t *testing.T,
	dir string,
	kind string,
	debugURL string,
	chromePID int,
	dataDir string,
	profile string,
) {
	t.Helper()
	switch kind {
	case "missing":
		return
	case "corrupt":
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatalf("create corrupt state dir: %v", err)
		}
		if err := os.WriteFile(
			filepath.Join(dir, persistentStateFileName),
			[]byte("{not-json"),
			0o600,
		); err != nil {
			t.Fatalf("write corrupt state: %v", err)
		}
	case "running", "stale":
		writeTestState(t, dir, map[string]any{
			"debug_url":      debugURL,
			"chrome_pid":     chromePID,
			"owned":          true,
			"data_dir":       dataDir,
			"profile":        profile,
			"active_page_id": "page-1",
		})
	default:
		t.Fatalf("unknown state kind %q", kind)
	}
}

func statusScopeRoot(stateDirs StateDirs, scope string) string {
	if scope == "global" {
		return stateDirs.Global
	}
	return stateDirs.Local
}
