//nolint:gosec,lll // Engine profile fixtures use controlled temporary paths and explicit assertions.
package browser_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alnah/skixx/internal/browser"
)

func TestProfileStateDirsNamespaceByEngine(t *testing.T) {
	base := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	for _, engine := range []browser.Engine{browser.EngineMoli, browser.EngineObscura, browser.EngineChrome} {
		dirs, err := browser.ProfileStateDirs(base, "research", engine)
		if err != nil {
			t.Fatalf("ProfileStateDirs(%q) error = %v", engine, err)
		}
		wantLocal := filepath.Join(base.Local, "profiles", browser.ProfileHash("research"), string(engine))
		wantGlobal := filepath.Join(base.Global, "profiles", browser.ProfileHash("research"), string(engine))
		if dirs.Local != wantLocal || dirs.Global != wantGlobal {
			t.Fatalf("ProfileStateDirs(%q) = %#v, want %q and %q", engine, dirs, wantLocal, wantGlobal)
		}
	}
}

func TestProfileStateDirsRejectsUnknownEngine(t *testing.T) {
	base := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	for _, engine := range []browser.Engine{"", "firefox"} {
		if _, err := browser.ProfileStateDirs(base, "research", engine); !errors.Is(err, browser.ErrEngineUnknown) {
			t.Fatalf("ProfileStateDirs(%q) error = %v, want ErrEngineUnknown", engine, err)
		}
	}
}

func TestMigrateLegacyProfileMovesChromeNamespaceOnly(t *testing.T) {
	base := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	profileDir := filepath.Join(base.Local, "profiles", browser.ProfileHash("research"))
	legacyState := filepath.Join(profileDir, "state.json")
	legacyLifecycle := filepath.Join(profileDir, "lifecycle.json")
	legacyData := filepath.Join(profileDir, "chrome-data", "Default", "Cookies")
	for path, content := range map[string]string{
		legacyState:     `{"debug_url":"ws://legacy"}`,
		legacyLifecycle: `{"version":1,"instance_id":"legacy"}`,
		legacyData:      "cookie-db",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("create legacy parent: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write legacy fixture %s: %v", path, err)
		}
	}

	if err := browser.MigrateLegacyProfile(base); err != nil {
		t.Fatalf("MigrateLegacyProfile() error = %v", err)
	}
	chromeDir := filepath.Join(profileDir, "chrome")
	for source, target := range map[string]string{
		legacyState:     filepath.Join(chromeDir, "state.json"),
		legacyLifecycle: filepath.Join(chromeDir, "lifecycle.json"),
		legacyData:      filepath.Join(chromeDir, "chrome-data", "Default", "Cookies"),
	} {
		content, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("read migrated %s: %v", target, err)
		}
		original, err := os.ReadFile(source)
		if err != nil {
			t.Fatalf("legacy %s removed: %v", source, err)
		}
		if string(content) != string(original) {
			t.Fatalf("migrated %s = %q, want %q", target, content, original)
		}
	}

	migratedState := filepath.Join(chromeDir, "state.json")
	if err := os.WriteFile(migratedState, []byte(`{"debug_url":"ws://keep"}`), 0o600); err != nil {
		t.Fatalf("replace migrated state: %v", err)
	}
	if err := browser.MigrateLegacyProfile(base); err != nil {
		t.Fatalf("MigrateLegacyProfile(idempotent) error = %v", err)
	}
	content, err := os.ReadFile(migratedState)
	if err != nil || string(content) != `{"debug_url":"ws://keep"}` {
		t.Fatalf("idempotent migration overwrote state = %q, %v", content, err)
	}
}

func TestMoliAndObscuraNeverReceiveChromeProfileFiles(t *testing.T) {
	ctx := context.Background()
	base := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	profileDir := filepath.Join(base.Local, "profiles", browser.ProfileHash("research"))
	legacyData := filepath.Join(profileDir, "chrome-data", "Default", "Cookies")
	if err := os.MkdirAll(filepath.Dir(legacyData), 0o750); err != nil {
		t.Fatalf("create legacy chrome data: %v", err)
	}
	if err := os.WriteFile(legacyData, []byte("chrome-secret"), 0o600); err != nil {
		t.Fatalf("write legacy chrome data: %v", err)
	}
	if err := os.WriteFile(filepath.Join(profileDir, "state.json"), []byte(`{"debug_url":"ws://legacy"}`), 0o600); err != nil {
		t.Fatalf("write legacy chrome state: %v", err)
	}
	manager := browser.NewManager(browser.ManagerOptions{
		StateDirs: base,
		Isolation: browser.IsolationHost,
		ServiceOptions: browser.PersistentServiceOptions{
			Launcher:  captureLauncher{},
			Connector: captureConnector{connection: &plainConnection{}},
		},
	})
	t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })

	for _, engine := range []browser.Engine{browser.EngineMoli, browser.EngineObscura} {
		_, ensureErr := manager.Ensure(ctx, browser.InstanceKey{
			Scope: "local", Profile: "research", Engine: engine,
		})
		if engine == browser.EngineObscura {
			if !errors.Is(ensureErr, browser.ErrCapabilityUnsupported) {
				t.Fatalf("Ensure(obscura) error = %v, want ErrCapabilityUnsupported", ensureErr)
			}
			if _, statErr := os.Stat(filepath.Join(profileDir, string(engine), "chrome-data")); !os.IsNotExist(statErr) {
				t.Fatalf("obscura received chrome-data: %v", statErr)
			}
			continue
		}
		if !errors.Is(ensureErr, browser.ErrEngineProfileMismatch) {
			t.Fatalf("Ensure(%q research) error = %v, want ErrEngineProfileMismatch", engine, ensureErr)
		}
		assertFreshEngineProfile(ctx, t, manager, base, engine)
	}
}

func assertFreshEngineProfile(
	ctx context.Context,
	t *testing.T,
	manager *browser.ProfileManager,
	base browser.StateDirs,
	engine browser.Engine,
) {
	t.Helper()
	if _, cleanErr := manager.Ensure(ctx, browser.InstanceKey{
		Scope: "local", Profile: "fresh", Engine: engine,
	}); cleanErr != nil {
		t.Fatalf("Ensure(%q fresh) error = %v", engine, cleanErr)
	}
	freshDir := filepath.Join(base.Local, "profiles", browser.ProfileHash("fresh"))
	engineDir := filepath.Join(freshDir, string(engine))
	data, err := os.ReadFile(filepath.Join(engineDir, "state.json"))
	if err != nil {
		t.Fatalf("read %s state: %v", engine, err)
	}
	var state map[string]any
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("decode %s state: %v", engine, err)
	}
	if state["engine"] != string(engine) {
		t.Fatalf("%s state engine = %#v", engine, state["engine"])
	}
	if state["debug_url"] == "ws://legacy" {
		t.Fatalf("%s reused Chrome legacy state", engine)
	}
	if _, err := os.Stat(filepath.Join(engineDir, "chrome-data")); !os.IsNotExist(err) {
		t.Fatalf("%s received chrome-data: %v", engine, err)
	}
	if _, err := os.Stat(filepath.Join(engineDir, "profile")); err != nil {
		t.Fatalf("moli profile data dir missing: %v", err)
	}
}

func TestPersistentStateWritesEngineAndBrowserPID(t *testing.T) {
	ctx := context.Background()
	dirs := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		StateDirs: dirs,
		Engine:    browser.EngineMoli,
		Launcher:  captureLauncher{},
		Connector: captureConnector{connection: &plainConnection{}},
	})
	t.Cleanup(func() { _ = service.Shutdown(context.Background()) })
	status, err := service.Start(ctx, browser.StartRequest{Scope: "local"})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	if status.Engine != browser.EngineMoli || status.BrowserPID != 4242 {
		t.Fatalf("status = %#v, want moli browser pid 4242", status)
	}
	data, err := os.ReadFile(filepath.Join(dirs.Local, "state.json"))
	if err != nil {
		t.Fatalf("read state: %v", err)
	}
	var stored map[string]any
	if decodeErr := json.Unmarshal(data, &stored); decodeErr != nil {
		t.Fatalf("decode state: %v", decodeErr)
	}
	if stored["engine"] != "moli" || stored["browser_pid"] != float64(4242) {
		t.Fatalf("stored state = %#v, want engine moli and browser_pid 4242", stored)
	}
	if _, found := stored["chrome_pid"]; found {
		t.Fatalf("stored state contains chrome_pid: %#v", stored)
	}
	encoded, err := json.Marshal(status)
	if err != nil {
		t.Fatalf("marshal status: %v", err)
	}
	if !strings.Contains(string(encoded), `"engine":"moli"`) ||
		!strings.Contains(string(encoded), `"browser_pid":4242`) ||
		strings.Contains(string(encoded), "chrome_pid") {
		t.Fatalf("status JSON = %s", encoded)
	}
}

func TestPersistentStateReadsLegacyChromePID(t *testing.T) {
	ctx := context.Background()
	dirs := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	if err := os.MkdirAll(dirs.Local, 0o750); err != nil {
		t.Fatalf("create state dir: %v", err)
	}
	legacy := []byte(`{"debug_url":"ws://legacy","chrome_pid":4242,"owned":true}`)
	if err := os.WriteFile(filepath.Join(dirs.Local, "state.json"), legacy, 0o600); err != nil {
		t.Fatalf("write legacy state: %v", err)
	}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		StateDirs: dirs,
		Engine:    browser.EngineChrome,
		Connector: captureConnector{connection: &plainConnection{}},
	})
	status, err := service.Status(ctx, browser.StatusRequest{Scope: "local"})
	if err != nil {
		t.Fatalf("Status() error = %v", err)
	}
	if status.BrowserPID != 4242 || status.Engine != browser.EngineChrome {
		t.Fatalf("legacy status = %#v, want chrome browser pid 4242", status)
	}
}

func TestPersistentStateRejectsEngineProfileMismatch(t *testing.T) {
	ctx := context.Background()
	dirs := browser.StateDirs{Local: t.TempDir(), Global: t.TempDir()}
	if err := os.MkdirAll(dirs.Local, 0o750); err != nil {
		t.Fatalf("create state dir: %v", err)
	}
	state := []byte(`{"engine":"chrome","debug_url":"ws://legacy","owned":true}`)
	if err := os.WriteFile(filepath.Join(dirs.Local, "state.json"), state, 0o600); err != nil {
		t.Fatalf("write chrome state: %v", err)
	}
	service := browser.NewPersistentService(browser.PersistentServiceOptions{
		StateDirs: dirs,
		Engine:    browser.EngineMoli,
		Launcher:  captureLauncher{},
		Connector: captureConnector{connection: &plainConnection{}},
	})
	if _, err := service.Status(ctx, browser.StatusRequest{Scope: "local"}); !errors.Is(err, browser.ErrEngineProfileMismatch) {
		t.Fatalf("Status() error = %v, want ErrEngineProfileMismatch", err)
	}
	if _, err := service.Start(ctx, browser.StartRequest{Scope: "local"}); !errors.Is(err, browser.ErrEngineProfileMismatch) {
		t.Fatalf("Start() error = %v, want ErrEngineProfileMismatch", err)
	}
}
